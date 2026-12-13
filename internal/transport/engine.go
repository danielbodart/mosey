package transport

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"
)

// engine is what one socket's connections share: the lock that orders
// everything that happens to them, the receiver-index table, and the
// packets waiting to be written once the lock is let go.
//
// On the server one engine serves the listener and every connection it
// makes, so a packet is routed, opened and acted on under one lock and the
// index table needs no lock of its own. Writes happen after the lock is
// released, so no goroutine holds it across a system call.
type engine struct {
	mu    sync.Mutex
	sock  *socket
	log   *slog.Logger
	table indexTable
	out   []outgoing
	drops dropLog
}

type outgoing struct {
	pkt []byte
	to  path
}

// path is where a datagram came from and which of this host's addresses
// it was sent to: a path is the 4-tuple, as in QUIC [RFC 9000 §9]. The
// server answers from the address the client sent to, so a reply leaves
// by the route the client chose and passes the client's NAT and firewall
// (server.md §2.2) [D: Dan, 2026-12-13]. local is the zero Addr where the
// socket does not say (a client's socket, a test network), and the kernel
// then chooses the source.
type path struct {
	remote netip.AddrPort
	local  netip.Addr
}

func (p path) String() string {
	if !p.local.IsValid() {
		return p.remote.String()
	}
	return p.remote.String() + " to " + p.local.String()
}

func newEngine(pc net.PacketConn, log *slog.Logger) *engine {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	sock := newSocket(pc)
	sock.log = log
	return &engine{sock: sock, log: log, table: indexTable{m: map[uint32]any{}}}
}

func (e *engine) lock() { e.mu.Lock() }

// unlock releases the lock and then writes what was queued under it. A
// failed write is a lost datagram, which SSP and the transport's own
// timers already expect.
func (e *engine) unlock() {
	out := e.out
	e.out = nil
	e.mu.Unlock()
	for _, o := range out {
		if err := e.sock.write(o.pkt, o.to.remote, o.to.local); err != nil && !errors.Is(err, net.ErrClosed) {
			e.log.Debug("writing a datagram", "to", o.to, "err", err)
		}
	}
}

// send queues pkt for to, from the address to names. The caller holds
// the lock.
func (e *engine) send(pkt []byte, to path) {
	if len(pkt) > maxDatagram {
		// Every message is built to fit; one that doesn't is a bug, and
		// sending it would be dropped on a minimum-MTU path anyway (D5).
		panic(fmt.Sprintf("transport: a %d-byte datagram", len(pkt)))
	}
	e.out = append(e.out, outgoing{pkt: pkt, to: to})
}

// indexTable maps each receiver index this side has handed out to what it
// names (transport.md §4.3): reserved while the keys it is for do not
// exist yet, then a pending handshake, a connection, or a revoked
// connection's tombstone.
type indexTable struct {
	m map[uint32]any
}

// reservation marks an index drawn for keys that do not exist yet. A
// packet for it is dropped as an unknown index.
type reservation struct{}

// reserve draws a random nonzero index not already in the table, as
// WireGuard does [WG §5.4], and reserves it.
func (t *indexTable) reserve() uint32 {
	var b [4]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			// crypto/rand does not fail on any platform mosey runs on (Go
			// 1.24+ crashes the program rather than return an error).
			panic(err)
		}
		if idx := binary.LittleEndian.Uint32(b[:]); idx != 0 && t.m[idx] == nil {
			t.m[idx] = reservation{}
			return idx
		}
	}
}

func (t *indexTable) set(idx uint32, v any) { t.m[idx] = v }
func (t *indexTable) get(idx uint32) any    { return t.m[idx] }
func (t *indexTable) free(idx uint32)       { delete(t.m, idx) }

// Reason is why a datagram was dropped.
type Reason uint8

const (
	// Malformed is the wrong size or type, or a bad header.
	Malformed Reason = iota
	// UnknownIndex is a data packet for no live key set.
	UnknownIndex
	// UnknownCredential is a msg1 naming no live credential.
	UnknownCredential
	// Replay is a counter seen before, too old to judge, or past the limit.
	Replay
	// Auth is a datagram that failed mac1, the KEM or the AEAD.
	Auth
	// State is a datagram the receiver's state has no use for: a spent
	// credential, an incompatible hello, a fifth address for a pending.
	State
	reasons
)

var reasonNames = [reasons]string{"malformed", "unknown index", "unknown credential", "replay", "authentication", "wrong state"}

func (r Reason) String() string {
	if r < reasons {
		return reasonNames[r]
	}
	return fmt.Sprintf("reason %d", r)
}

// dropLog counts drops by reason and logs each reason at Debug at most once
// a second, so a flood cannot fill the log (transport.md §10.3).
type dropLog struct {
	count  [reasons]uint64
	logged [reasons]time.Time
}

func (e *engine) drop(r Reason, from path, detail string) {
	e.drops.count[r]++
	now := time.Now()
	if now.Sub(e.drops.logged[r]) < time.Second {
		return
	}
	e.drops.logged[r] = now
	e.log.Debug("dropped a datagram", "reason", r.String(), "from", from.String(), "detail", detail, "so far", e.drops.count[r])
}

// Drops is how many datagrams were dropped for each reason.
type Drops [reasons]uint64

// socket reads and writes datagrams with netip addresses, whatever kind of
// net.PacketConn it was given, and unmaps IPv4-mapped IPv6 addresses so an
// address compares equal however it arrived. On a UDP socket it also reads
// each datagram's destination address, where ReportDestinations turned
// that on, and sends from a chosen address.
type socket struct {
	pc  net.PacketConn
	udp *net.UDPConn
	// oob is the UDP socket's control buffer. Only the one goroutine that
	// reads the socket uses it.
	oob []byte
	lc  localConn
	ap  addrPortConn

	// log is the engine's, for the first fallback below; nil logs
	// nothing.
	log *slog.Logger
	// mu guards sources, the control message that sends from each local
	// address, built once so that a send allocates nothing. Its keys are
	// this host's own addresses, which the kernel reported, so it stays
	// small. fellBack is set at the first send the kernel would not make
	// from its source.
	mu       sync.Mutex
	sources  map[netip.Addr][]byte
	fellBack bool
}

// addrPortConn is the allocation-free interface netsim's sockets have.
type addrPortConn interface {
	ReadFromAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToAddrPort(b []byte, addr netip.AddrPort) (int, error)
}

// localConn is a socket that says which of its addresses a datagram came
// to and sends from a chosen one, as a UDP socket does with
// ReportDestinations: the package's test network, with a server on
// several addresses.
type localConn interface {
	ReadFromLocal(b []byte) (int, netip.AddrPort, netip.Addr, error)
	WriteFromLocal(b []byte, to netip.AddrPort, from netip.Addr) (int, error)
}

func newSocket(pc net.PacketConn) *socket {
	s := &socket{pc: pc}
	if u, ok := pc.(*net.UDPConn); ok {
		s.udp = u
		s.oob = make([]byte, oobSize)
	} else if lc, ok := pc.(localConn); ok {
		s.lc = lc
	} else if ap, ok := pc.(addrPortConn); ok {
		s.ap = ap
	}
	return s
}

// read reads one datagram: who sent it, and to which of this host's
// addresses, the zero Addr if the socket does not say.
func (s *socket) read(b []byte) (int, path, error) {
	var n int
	var from netip.AddrPort
	var local netip.Addr
	var err error
	switch {
	case s.udp != nil:
		var oobn int
		n, oobn, _, from, err = s.udp.ReadMsgUDPAddrPort(b, s.oob)
		local = destination(s.oob[:oobn])
	case s.lc != nil:
		n, from, local, err = s.lc.ReadFromLocal(b)
	case s.ap != nil:
		n, from, err = s.ap.ReadFromAddrPort(b)
	default:
		var a net.Addr
		n, a, err = s.pc.ReadFrom(b)
		if u, ok := a.(*net.UDPAddr); ok {
			from = u.AddrPort()
		}
	}
	return n, path{remote: unmap(from), local: local.Unmap()}, err
}

// write sends b to to, from the address src if it is valid. If the kernel
// will not send from src (the address is gone), it sends from where the
// kernel chooses: the client may still get it, and is told nothing worse.
// The first such fallback on a socket is logged, so a session that seems
// dead on a multi-homed host can be diagnosed.
func (s *socket) write(b []byte, to netip.AddrPort, src netip.Addr) error {
	var err error
	switch {
	case s.udp != nil:
		if src.IsValid() {
			if _, _, err = s.udp.WriteMsgUDPAddrPort(b, s.source(src), to); err == nil || errors.Is(err, net.ErrClosed) {
				return err
			}
			s.noteFallback(src, to, err)
		}
		_, err = s.udp.WriteToUDPAddrPort(b, to)
	case s.lc != nil:
		_, err = s.lc.WriteFromLocal(b, to, src)
	case s.ap != nil:
		_, err = s.ap.WriteToAddrPort(b, to)
	default:
		_, err = s.pc.WriteTo(b, net.UDPAddrFromAddrPort(to))
	}
	return err
}

// source is the control message that sends from src, built at its first
// use.
func (s *socket) source(src netip.Addr) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	oob, ok := s.sources[src]
	if !ok {
		if s.sources == nil {
			s.sources = map[netip.Addr][]byte{}
		}
		oob = source(src)
		s.sources[src] = oob
	}
	return oob
}

func (s *socket) noteFallback(src netip.Addr, to netip.AddrPort, err error) {
	s.mu.Lock()
	first := !s.fellBack
	s.fellBack = true
	s.mu.Unlock()
	if first && s.log != nil {
		s.log.Debug("the kernel would not send from the address the client sent to; sending from its own choice (logged once)",
			"from", src, "to", to, "err", err)
	}
}

func (s *socket) close() error { return s.pc.Close() }

func unmap(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}
