package jump

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"

	"github.com/danielbodart/mosey/internal/agent"
	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/wire"
)

// MaxFlows is how many direct-udp flows may be open, or opening, on one
// connection; another OPEN gets RESET limit (jump.md §6.4) [choice: one
// for each B, and a margin].
const MaxFlows = 4

// flowReadBuffer is what a flow's socket is read with: one byte more than
// the largest legal datagram, so that a datagram over MaxDatagramBody is
// seen as too large, not cut short (jump.md §4.5, transport.md §2)
// [derived: wire.MaxDatagram + 1 = 1233].
const flowReadBuffer = wire.MaxDatagram + 1

// Datagrams is the datagram half of a carrier, which *transport.Conn
// satisfies (transport.md §4.5).
type Datagrams interface {
	SendDatagram(flow uint16, payload []byte) error
	RecvDatagram(ctx context.Context) (flow uint16, payload []byte, err error)
}

// Dialed is one socket connected to the destination of a request, and the
// address it was connected to, which the ACCEPT carries (jump.md §4.3).
//
// For direct-tcp, Conn is the TCP connection. If it has a CloseWrite, the
// client's FIN becomes a half-close of it (jump.md §4.4).
//
// For direct-udp, Conn is a connected UDP socket. Each Read returns one
// datagram, of 0 bytes or more, and Write sends one. Write must not wait
// for room: a datagram that does not fit in the socket's buffer is
// dropped (jump.md §4.5), since one flow must not hold up the others, and
// B's transport repairs a loss.
type Dialed struct {
	Conn    io.ReadWriteCloser
	Reached netip.Addr
}

// Dial connects one socket to the destination of r, of r's kind, and
// returns only once it is connected: an ACCEPT means "connected" (jump.md
// §4.3). Its error is the stream's RESET reason, as for a channel.Accept.
type Dial func(ctx context.Context, r channel.Request) (Dialed, error)

// Server is proto's side of direct-tcp and direct-udp for one connection
// (jump.md §4.3–§4.5). Its Accept is a channel.Accept for the two types,
// and Run hands the connection's datagrams to their flows. The zero value
// plus the exported fields is ready to use.
type Server struct {
	// Datagrams is the connection's datagram half, or nil when it did not
	// negotiate direct-udp: then every direct-udp OPEN is refused.
	Datagrams Datagrams
	// Dial connects a socket for each OPEN. With none, every OPEN is
	// refused.
	Dial Dial
	Log  *slog.Logger

	mu sync.Mutex
	// flows maps a flow id, the low 16 bits of the stream id, to its
	// socket. The mux refuses a second live direct-udp stream with the
	// same bits (jump.md §4.5), so an id names one flow.
	flows map[uint16]*flow
	// flowsUsed is the flows open and those being dialed, which together
	// MaxFlows bounds.
	flowsUsed int
	stopped   bool
	stats     Stats
}

// Stats counts the datagrams a Server dropped.
type Stats struct {
	// NoFlow is datagrams from the client for a flow that is not open
	// (jump.md §4.5).
	NoFlow uint64
	// TooLarge is datagrams from a destination over MaxDatagramBody.
	TooLarge uint64
	// ToDestination is datagrams the flow's socket did not take, and
	// ToClient those the carrier held back or could not send.
	ToDestination, ToClient uint64
}

type flow struct {
	sock io.ReadWriteCloser
}

func (sv *Server) log() *slog.Logger {
	if sv.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return sv.Log
}

// Stats returns what the Server has dropped so far.
func (sv *Server) Stats() Stats {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.stats
}

// Accept takes a direct-tcp or direct-udp OPEN: it dials the destination,
// and says yes with the address reached only once the socket is connected
// (jump.md §4.3). Any other type is refused.
func (sv *Server) Accept(ctx context.Context, r channel.Request) (channel.Accepted, error) {
	if sv.Dial == nil {
		return channel.Accepted{}, channel.ErrRefused
	}
	switch r.Type {
	case channel.TypeDirectTCP:
		d, err := sv.Dial(ctx, r)
		if err != nil {
			return channel.Accepted{}, err
		}
		// The stream is the TCP connection: relayed as an agent
		// connection is (agent.md §4.2), the client's FIN a half-close of
		// the socket, and the destination's EOF a FIN to the client
		// (jump.md §4.4, RFC 4254 §5.3).
		return channel.Accepted{Serve: func(s *channel.Stream) { agent.Relay(d.Conn, s) }, Reached: d.Reached}, nil
	case channel.TypeDirectUDP:
		if sv.Datagrams == nil {
			return channel.Accepted{}, channel.ErrRefused
		}
		if !sv.reserveFlow() {
			sv.log().Info("refusing a flow: too many are open", "max", MaxFlows)
			return channel.Accepted{}, channel.ErrLimit
		}
		d, err := sv.Dial(ctx, r)
		if err != nil {
			sv.releaseFlow()
			return channel.Accepted{}, err
		}
		// The flow is open from the ACCEPT on (jump.md §4.5), and the
		// mux sends the ACCEPT before Serve runs: the client may send a
		// datagram at once, and Run must find the flow when it comes.
		id := uint16(r.Stream)
		f := &flow{sock: d.Conn}
		if !sv.openFlow(id, f) {
			return channel.Accepted{}, channel.ErrRefused
		}
		return channel.Accepted{Serve: func(s *channel.Stream) { sv.serveFlow(s, id, f) }, Reached: d.Reached}, nil
	}
	return channel.Accepted{}, channel.ErrRefused
}

// openFlow puts f in the map under id, where Run finds it. Once the
// carrier has ended it closes f's socket and gives back its place instead,
// and says no. A flow already under id is one whose stream has ended but
// whose serveFlow has not yet taken it out: the mux refuses an OPEN with
// the bits of a live flow (jump.md §4.5), so f replaces it, and that
// serveFlow takes out only its own.
func (sv *Server) openFlow(id uint16, f *flow) bool {
	sv.mu.Lock()
	if sv.stopped {
		sv.flowsUsed--
		sv.mu.Unlock()
		f.sock.Close()
		return false
	}
	if sv.flows == nil {
		sv.flows = map[uint16]*flow{}
	}
	sv.flows[id] = f
	sv.mu.Unlock()
	return true
}

func (sv *Server) reserveFlow() bool {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.stopped || sv.flowsUsed >= MaxFlows {
		return false
	}
	sv.flowsUsed++
	return true
}

func (sv *Server) releaseFlow() {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	sv.flowsUsed--
}

// serveFlow runs one flow, which Accept opened, for its stream's life
// (jump.md §4.5): until a FIN or a RESET from either side, or the end of
// the carrier, and then its socket is closed. The stream itself carries no
// bytes.
func (sv *Server) serveFlow(s *channel.Stream, id uint16, f *flow) {
	sock := f.sock
	sv.mu.Lock()
	if sv.flows[id] != f {
		// The carrier ended after Accept, and stop closed the socket; a
		// later flow with the same id cannot replace this one while its
		// stream is live.
		sv.flowsUsed--
		sv.mu.Unlock()
		sock.Close()
		s.Close()
		return
	}
	sv.mu.Unlock()
	sv.log().Info("a flow is open", "flow", id, "to", s.Reached())

	reader := make(chan struct{})
	go func() {
		defer close(reader)
		sv.fromDestination(s, id, sock)
	}()
	// A Read returns only at the stream's end: the mux resets a direct-udp
	// stream that carries bytes.
	_, err := io.Copy(io.Discard, s)
	if err == nil {
		// The client's FIN: answer with ours, so that the stream ends
		// cleanly rather than with a RESET (agent.md §5.6).
		s.CloseWrite()
	}
	sv.mu.Lock()
	if sv.flows[id] == f {
		delete(sv.flows, id)
	}
	sv.flowsUsed--
	sv.mu.Unlock()
	sock.Close()
	<-reader
	s.Close()
	sv.log().Info("a flow is closed", "flow", id, "err", err)
}

// fromDestination sends each datagram the flow's socket reads to the
// client in a DATAGRAM frame, until the socket is closed or fails. A
// datagram too large for a frame, or one the carrier holds back, is
// dropped (jump.md §4.5).
func (sv *Server) fromDestination(s *channel.Stream, id uint16, sock io.Reader) {
	buf := make([]byte, flowReadBuffer)
	for {
		n, err := sock.Read(buf)
		switch {
		case err == nil:
		case errors.Is(err, syscall.ECONNREFUSED):
			// An ICMP port unreachable for a datagram sent earlier
			// [RFC 1122 §4.1.3.3]: as on any UDP path, a loss, not the
			// end of the flow.
			continue
		case errors.Is(err, net.ErrClosed), errors.Is(err, os.ErrClosed):
			return
		default:
			sv.log().Info("reading a flow's socket", "flow", id, "err", err)
			s.Close() // RESET aborted: the flow has failed
			return
		}
		if n > transport.MaxDatagramBody {
			sv.count(func(st *Stats) { st.TooLarge++ })
			continue
		}
		if err := sv.Datagrams.SendDatagram(id, buf[:n]); err != nil {
			sv.count(func(st *Stats) { st.ToClient++ })
		}
	}
}

func (sv *Server) count(f func(*Stats)) {
	sv.mu.Lock()
	f(&sv.stats)
	sv.mu.Unlock()
}

// Run hands each datagram from the client to its flow's socket until ctx
// is done or the carrier fails, and then closes every flow: when the
// carrier ends, every flow on it ends (jump.md §4.5). A datagram for a
// flow that is not open is dropped and counted.
func (sv *Server) Run(ctx context.Context) error {
	defer sv.stop()
	for {
		id, p, err := sv.Datagrams.RecvDatagram(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		sv.mu.Lock()
		f := sv.flows[id]
		if f == nil {
			sv.stats.NoFlow++
		}
		sv.mu.Unlock()
		if f == nil {
			continue
		}
		if _, err := f.sock.Write(p); err != nil {
			sv.count(func(st *Stats) { st.ToDestination++ })
		}
	}
}

// stop closes every flow's socket and refuses new flows. Each flow's
// stream ends with the carrier's mux.
func (sv *Server) stop() {
	sv.mu.Lock()
	sv.stopped = true
	flows := sv.flows
	sv.flows = nil
	sv.mu.Unlock()
	for _, f := range flows {
		f.sock.Close()
	}
}
