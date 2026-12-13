package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/wire"
)

// Timers and limits, each from transport.md §12, which says where it comes
// from.
const (
	// RekeyAfter is how long an epoch's keys are used before the client
	// starts a rekey (D20; WireGuard's REKEY_AFTER_TIME).
	RekeyAfter = 120 * time.Second
	// serverRekeyAfter is the server's backstop, 10 s later so the two
	// rarely collide, for a client that never rekeys [D].
	serverRekeyAfter = RekeyAfter + 10*time.Second
	// RekeyAfterMessages is D20's "N packets" (WireGuard's
	// REKEY_AFTER_MESSAGES).
	RekeyAfterMessages = 1 << 60
	// RejectAfterMessages is the counter a sender never seals at and a
	// receiver drops at, leaving room above the replay window so a counter
	// never wraps (WireGuard's REJECT_AFTER_MESSAGES).
	RejectAfterMessages = 1<<64 - 1<<13 - 1
	// RejectAfterTime is the age past which a side seals no terminal frame
	// under its current keys, so blocking only the rekey frames stalls the
	// session rather than stretching one epoch, and what a memory compromise
	// exposes, without bound (WireGuard's REJECT_AFTER_TIME; transport.md
	// §6.2).
	RejectAfterTime = 180 * time.Second
	// RekeyRetry is how often REKEY_INIT and the rekey confirmation are
	// resent until answered (S1, untuned).
	RekeyRetry = time.Second
	// RekeyMinEpochAge is how young a current epoch may be for a responder
	// to ignore an INIT, so a hostile peer can force at most one KEM answer
	// a second (threat-model.md §4.3's floor).
	RekeyMinEpochAge = time.Second
	// KeepPrevFor is how long the previous epoch's keys still receive after
	// a rotation, for packets in flight (S1, untuned).
	KeepPrevFor = 10 * time.Second
	// MaxFailedOpens is how many forgeries one receive key survives:
	// ChaCha20-Poly1305's integrity limit (RFC 9001 §6.6). Unreachable in a
	// 120 s epoch, but counting is cheap and makes the bound hold whatever
	// the rekey does.
	MaxFailedOpens = 1 << 36

	// AmplificationFactor bounds what an unvalidated address may be sent:
	// this many times what came from it (RFC 9000 §8.1).
	AmplificationFactor = 3
	// challengeFirst, challengeCap and candidateLife time a path challenge:
	// resent after 250 ms, doubling to 1 s, abandoned after 10 s (ours; the
	// floor is above D11's effective RTO floor and the cap is its RTO cap).
	challengeFirst = 250 * time.Millisecond
	challengeCap   = time.Second
	candidateLife  = 10 * time.Second

	// handshakeFirst and handshakeCap time msg1 and confirmation resends:
	// RFC 6298 §2.1's initial RTO, doubling to 4 s [D].
	handshakeFirst = time.Second
	handshakeCap   = 4 * time.Second

	// revokedCopies is how many REVOKED frames a revocation seals, and
	// tombstoneLife how long the revoked indices answer with them [D].
	revokedCopies  = 4
	tombstoneLife  = 60 * time.Second
	tombstoneEvery = 250 * time.Millisecond

	// endCopies and endSpacing are how End repeats its END frame: three
	// copies 100 ms apart, so one loss, or a burst of loss shorter than
	// 100 ms, still gets one through, and a quitting client is held up
	// 200 ms at most [D]. The peer may be gone a moment later, so
	// nothing waits for an answer.
	endCopies  = 3
	endSpacing = 100 * time.Millisecond

	// recvQueue is how many terminal payloads wait for Recv, and how many
	// UI payloads wait for RecvUI, before more are dropped. SSP treats a
	// drop as loss and sends its state again, so the
	// queue only has to ride out a scheduling hiccup: 256 payloads is a
	// full 16-fragment burst sixteen times over, about 300 KiB [D].
	recvQueue = 256
	// datagramQueue is how many DATAGRAM bodies wait for RecvDatagram
	// before more are dropped (transport.md §4.5): its own queue, so a full
	// CHANNEL queue does not stop datagrams, nor the reverse. 64 is as
	// recvQueue's reasoning, sized for 1200-byte bodies: the flow's own
	// SSP treats a drop as loss [D].
	datagramQueue = 64
	// eventQueue is how many events wait for a reader before the oldest go.
	// Events are rare (a rekey every 120 s, a path change, the end) and
	// only logged or acted on once, so a short queue loses nothing a
	// reader that keeps up would see [D].
	eventQueue = 16

	maxDatagram = wire.MaxDatagram
)

// FrameOverhead is what the transport seals in front of a payload: the
// 1-byte frame kind. SSP pads the whole sealed plaintext, the length an
// observer sees, so it needs to know this byte is there (ssp.md §9.2).
const FrameOverhead = 1

// Overhead is what the transport adds to a payload: a 13-byte clear header
// (type, receiver index, counter), the frame kind and the 16-byte Poly1305
// tag.
const Overhead = headerSize + FrameOverhead + 16

// MaxPayload is the largest payload Send accepts: what is left of a
// datagram (D5) once the transport has framed and sealed it. A connection
// through a jump host has less: Conn.MaxPayload says which.
const MaxPayload = wire.MaxDatagram - Overhead

// JumpedMaxPayload is the largest payload on a connection that negotiated
// the feature jumped (transport.md §4.5, jump.md §7.3): every data packet
// is then at most wire.MaxHandshake, 1200 bytes, so that it fits in one
// DATAGRAM frame of the jump host's connection [derived: 1200 − 30].
const JumpedMaxPayload = wire.MaxHandshake - Overhead

// flowIDSize is the DATAGRAM frame's flow id, a u16 (transport.md §4.5).
const flowIDSize = 2

// MaxDatagramBody is the largest UDP payload one DATAGRAM frame carries
// (transport.md §4.5) [derived: MaxPayload 1202 less the 2-byte flow id].
// It equals wire.MaxHandshake, so every handshake and rekey message, and
// every data packet with jumped, of the connection inside fits.
const MaxDatagramBody = MaxPayload - flowIDSize

var (
	// ErrBlocked is Send's report that a payload was held back: by the
	// anti-amplification limit, or because the keys are past
	// RejectAfterTime and the rekey has not got through. SSP treats it as a
	// loss and sends again, which is what both limits want.
	ErrBlocked = errors.New("transport: payload held back")
	// ErrRevoked is what a connection fails with once another client has
	// taken the session over (D26). It is a net.ErrClosed.
	ErrRevoked = fmt.Errorf("transport: session taken over: %w", net.ErrClosed)
	// ErrEnded is what a connection fails with once the peer has said the
	// session is over with an END frame (transport.md §8.4). It is a
	// net.ErrClosed.
	ErrEnded = fmt.Errorf("transport: the peer ended the session: %w", net.ErrClosed)
	// ErrNoDatagrams is SendDatagram on a connection that did not
	// negotiate direct-udp: the peer would drop the frame (transport.md
	// §4.5).
	ErrNoDatagrams = errors.New("transport: the connection did not negotiate direct-udp")

	errOverdue   = fmt.Errorf("%w (the keys are past RejectAfterTime; waiting for the rekey)", ErrBlocked)
	errWiped     = errors.New("transport: keys wiped")
	errExhausted = fmt.Errorf("transport: a key reached RejectAfterMessages: %w", net.ErrClosed)
	errForgeries = fmt.Errorf("transport: a key reached its limit of failed opens: %w", net.ErrClosed)
)

// Event is something that happened to a connection.
type Event interface{ event() }

// PeerChanged says the server now sends to a new, validated address. From
// is invalid if there was no validated address before.
type PeerChanged struct{ From, To netip.AddrPort }

// Rekeyed says a new epoch's keys are confirmed. Epoch counts rotations
// from 0, the handshake's; it is local and never sent.
type Rekeyed struct{ Epoch uint64 }

// RekeyOverdue says the current keys reached RejectAfterTime without a
// rekey completing, so terminal frames are held back until one does
// (transport.md §6.2). It is reported once per epoch.
type RekeyOverdue struct{ Age time.Duration }

// Revoked says another client took the session over (D26): the client says
// "session taken over from <By's address> at <At>", or "from <Host>
// (<By's address>)" when Host is not "", and exits. Host is the name the new
// client claimed for its machine (§8.3): a claim, never shown without By.
type Revoked struct {
	By   netip.AddrPort
	Host string
	At   time.Time
}

// Ended says the peer ended the session with an END frame (transport.md
// §8.4), for Reason. The connection is closed with ErrEnded.
type Ended struct{ Reason EndReason }

// EndReason is why a session ended: the one byte of an END frame's body.
// A reason this build does not know still ends the session.
type EndReason uint8

const (
	// EndShellExited: the server's login shell exited.
	EndShellExited EndReason = 0x01
	// EndDetached: the client is going away, by a signal or the end of
	// its terminal, and the session stays for a resume (D8; bootstrap.md
	// §9.3). Before the resume slice it meant "the client quit"; the wire
	// is the same.
	EndDetached EndReason = 0x02
)

func (r EndReason) String() string {
	switch r {
	case EndShellExited:
		return "the shell exited"
	case EndDetached:
		return "the client detached"
	}
	return fmt.Sprintf("reason %#02x", uint8(r))
}

func (PeerChanged) event()  {}
func (Rekeyed) event()      {}
func (RekeyOverdue) event() {}
func (Revoked) event()      {}
func (Ended) event()        {}

// Stats is what a connection or listener has counted.
type Stats struct {
	// Dropped is datagrams dropped, by reason.
	Dropped Drops
	// Blocked is sends held back by the anti-amplification limit.
	Blocked uint64
	// QueueFull is terminal payloads dropped because Recv was not keeping up.
	QueueFull uint64
	// UIQueueFull is UI frames dropped because RecvUI was not keeping up;
	// UIRefused is UI frames on a connection that did not negotiate ui
	// (transport.md §4.4, ui.md §3.2).
	UIQueueFull uint64
	UIRefused   uint64
	// ChannelQueueFull is CHANNEL frames dropped because RecvChannel was
	// not keeping up; ChannelRefused is CHANNEL frames on a connection
	// that negotiated no channel besides the terminal (transport.md §4.4).
	ChannelQueueFull uint64
	ChannelRefused   uint64
	// DatagramQueueFull is DATAGRAM frames dropped because RecvDatagram
	// was not keeping up; DatagramRefused is DATAGRAM frames on a
	// connection that did not negotiate direct-udp (transport.md §4.5).
	DatagramQueueFull uint64
	DatagramRefused   uint64
}

// clientHello is what Dial offers: the terminal channel and exclusive
// attach (D15, D26). DialOffering adds the channels the client can serve,
// and DialWith sets them all. serverChannels is what Listen's server
// supports: the terminal and the agent (agent.md §4); a connection carries
// what both offered (transport.md §4.4). The forwarding types join it when
// the server has the forward role (jump.md §4.1, §6.5); ListenOffering
// sets them for a server that has.
//
// serverHello is a server's own hello less its channels. Every server of
// this build understands jumped: it caps its data packets at
// JumpedMaxPayload when the client offers it (transport.md §4.5).
var (
	clientHello    = handshake.Hello{Protocol: handshake.ProtocolVersion, Channels: []handshake.ChannelType{handshake.ChannelTerminal}, Attach: handshake.Exclusive}
	serverChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent}
	serverHello    = handshake.Hello{Protocol: handshake.ProtocolVersion, Attach: handshake.Exclusive,
		Features: []handshake.Feature{handshake.FeatureJumped}}
)

// Recv returns the next authentic terminal payload, handling every other
// kind of frame (rekeys, keepalives, path validation) itself. The returned
// slice is the caller's.
func (c *Conn) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-c.recvq:
		return p, nil
	default:
	}
	select {
	case p := <-c.recvq:
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.err
	}
}

// Events reports what happened to the connection that the layers above may
// want to show or act on. It is buffered, and a slow reader loses the
// oldest.
func (c *Conn) Events() <-chan Event { return c.events }

// CredentialID is the id of the credential this connection was made
// with, which the session's greeting names as its holder and R3's
// reconnect names as its own (bootstrap.md §9.2). It is not secret: it is
// in the clear in msg1 (transport.md §3.4).
func (c *Conn) CredentialID() [8]byte { return c.cred }

// ClientHost is, on the server, the name the client claimed for its
// machine when its credential was minted (handshake.Credentials.Mint), or
// "" for none. It is a claim: show it only beside Peer.
func (c *Conn) ClientHost() string { return c.clientHost }

// Peer is the validated address packets go to: on the client, the
// server's; on the server, the client's, or the zero AddrPort while none is
// validated.
func (c *Conn) Peer() netip.AddrPort {
	c.e.lock()
	defer c.e.unlock()
	if c.server {
		return c.peer.remote
	}
	return c.serverAddr
}

// Stats is what the connection has counted.
func (c *Conn) Stats() Stats {
	c.e.lock()
	defer c.e.unlock()
	s := c.stats
	s.Dropped = c.e.drops.count
	return s
}

// LastHeard is when the last authentic packet of any kind arrived on the
// connection, a keepalive included, or the zero Time before any. A jump
// session, which has no SSP to count it, ends on it (jump.md §5.3).
func (c *Conn) LastHeard() time.Time {
	c.e.lock()
	defer c.e.unlock()
	return c.heard
}

// LocalAddressChanged tells the client's transport that its own address
// changed (netlink on Linux, D21), so it sends at once rather than waiting
// for SSP's next datagram, and the server starts validating the new path
// sooner (transport.md §7.4).
func (c *Conn) LocalAddressChanged() {
	c.Keepalive()
}

// Keepalive sends one KEEPALIVE that asks for an answer. A jump
// connection has no SSP heartbeat, so its client sends one when it has
// sent nothing for jump.JumpKeepalive (jump.md §5.3). The answer is one
// KEEPALIVE with none asked, so it amplifies nothing (§4.2).
func (c *Conn) Keepalive() {
	c.e.lock()
	defer c.e.unlock()
	if !c.closed {
		c.sendFrame(KindKeepalive, keepaliveAnswer)
	}
}

// Close wipes the connection's keys. Recv returns net.ErrClosed after it.
// On the client it also closes the socket Dial was given.
func (c *Conn) Close() error {
	c.e.lock()
	defer c.e.unlock()
	c.shutdown(net.ErrClosed)
	return nil
}

// End tells the peer the session is over, for reason, and then closes the
// connection as Close does. It sends endCopies END frames endSpacing apart,
// so it blocks for up to 200 ms; there is no answer to wait for
// (transport.md §8.4). Once the connection is closed it does nothing more.
func (c *Conn) End(reason EndReason) error {
	for i := range endCopies {
		if i > 0 {
			time.Sleep(endSpacing)
		}
		c.e.lock()
		if c.closed {
			c.e.unlock()
			return nil
		}
		c.sendFrame(KindEnd, []byte{byte(reason)})
		c.e.unlock()
	}
	return c.Close()
}

// Protocol is the protocol version the handshake agreed on: the highest
// version both sides speak (D8 V1, transport.md §2.3, §3.6).
func (c *Conn) Protocol() uint8 { return c.version }

// Channels is the channel types this connection carries: what both sides
// offered in the handshake (transport.md §3.6, §4.4), in increasing order.
func (c *Conn) Channels() []handshake.ChannelType {
	c.e.lock()
	defer c.e.unlock()
	return append([]handshake.ChannelType(nil), c.channels...)
}

// Carries says whether the connection negotiated channel type ch.
func (c *Conn) Carries(ch handshake.ChannelType) bool {
	return slices.Contains(c.Channels(), ch)
}

// Jumped says whether the connection negotiated the feature jumped: the
// client reaches the server through a jump host (jump.md §7.3). Then
// MaxPayload is JumpedMaxPayload, and SSP never counts the path as local
// (ssp.md §6.2.1), whatever the peer's address is.
func (c *Conn) Jumped() bool {
	c.e.lock()
	defer c.e.unlock()
	return c.jumped
}

// MaxPayload is the largest payload Send, SendChannel and the stream
// layer may use on this connection, and what SSP is configured with
// (ssp.md §3): JumpedMaxPayload with jumped, otherwise MaxPayload
// (transport.md §4.5).
func (c *Conn) MaxPayload() int {
	c.e.lock()
	defer c.e.unlock()
	return c.maxPayload()
}

// maxPayload is MaxPayload for a caller that holds the lock.
func (c *Conn) maxPayload() int {
	if c.jumped {
		return JumpedMaxPayload
	}
	return MaxPayload
}

// RecvChannel returns the body of the next authentic CHANNEL frame
// (transport.md §4.4). Only a connection that negotiated a channel type
// that uses CHANNEL frames ever has one. The returned slice is the
// caller's.
func (c *Conn) RecvChannel(ctx context.Context) ([]byte, error) {
	select {
	case p := <-c.chanq:
		return p, nil
	default:
	}
	select {
	case p := <-c.chanq:
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.err
	}
}

// SendChannel seals body as a CHANNEL frame and sends it, under the same
// rules as Send: a body over MaxPayload is an error, and one held back is
// ErrBlocked, which the stream layer treats as a loss.
func (c *Conn) SendChannel(body []byte) error {
	return c.sendData(KindChannel, body)
}

// RecvDatagram returns the flow id and the payload of the next authentic
// DATAGRAM frame (transport.md §4.5). Only a connection that negotiated
// direct-udp ever has one. The transport does not route by the flow id:
// the jump layer gives each datagram to its flow, and drops one for a flow
// that is not open. The payload is the caller's.
func (c *Conn) RecvDatagram(ctx context.Context) (flow uint16, payload []byte, err error) {
	var body []byte
	select {
	case body = <-c.dgramq:
	default:
		select {
		case body = <-c.dgramq:
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		case <-c.done:
			return 0, nil, c.err
		}
	}
	return binary.LittleEndian.Uint16(body), body[flowIDSize:], nil
}

// SendDatagram seals one DATAGRAM frame for flow, carrying payload, under
// the rules of Send (transport.md §4.5): a payload over MaxDatagramBody,
// or a frame over the connection's MaxPayload, is an error, and one held
// back is ErrBlocked, which the jump layer drops, as a full socket buffer
// would. A connection that did not negotiate direct-udp sends none
// (ErrNoDatagrams). No padding: the payload is a packet of another
// connection, which pads its own (ssp.md §9.2).
func (c *Conn) SendDatagram(flow uint16, payload []byte) error {
	if len(payload) > MaxDatagramBody {
		return fmt.Errorf("transport: a datagram of %d bytes, over %d", len(payload), MaxDatagramBody)
	}
	if !c.Carries(handshake.ChannelDirectUDP) {
		return ErrNoDatagrams
	}
	body := make([]byte, flowIDSize, flowIDSize+len(payload))
	binary.LittleEndian.PutUint16(body, flow)
	return c.sendData(KindDatagram, append(body, payload...))
}

// RecvUI returns the next authentic UI payload, for the UI's own SSP
// endpoint (transport.md §4.4, ui.md §3.2). Only a connection that
// negotiated ui ever has one. The returned slice is the caller's.
func (c *Conn) RecvUI(ctx context.Context) ([]byte, error) {
	select {
	case p := <-c.uiq:
		return p, nil
	default:
	}
	select {
	case p := <-c.uiq:
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.err
	}
}

// SendUI seals payload as a UI frame and sends it, under the rules of
// Send (transport.md §4.4): a payload over MaxPayload is an error, and
// one held back is ErrBlocked, which the UI's SSP treats as lost. It
// shares the connection's keys, counter and path with the terminal
// (ui.md §3.2).
func (c *Conn) SendUI(payload []byte) error {
	return c.sendData(KindUI, payload)
}

// UI is the UI channel as SSP's Datagrams (ui.md §3.2): Send is SendUI
// and Recv is RecvUI, so the UI's endpoint has a path of its own on the
// same connection.
func (c *Conn) UI() UIDatagrams { return UIDatagrams{c} }

// UIDatagrams is a connection's UI channel, with the method set of
// ssp.Datagrams. Make one with Conn.UI. The zero value has no connection:
// its Send and Recv return errNoUIConn rather than panic.
type UIDatagrams struct{ c *Conn }

// errNoUIConn is a UIDatagrams that Conn.UI did not make.
var errNoUIConn = errors.New("transport: a UIDatagrams with no connection: make it with Conn.UI")

// Send is Conn.SendUI.
func (u UIDatagrams) Send(payload []byte) error {
	if u.c == nil {
		return errNoUIConn
	}
	return u.c.SendUI(payload)
}

// Recv is Conn.RecvUI.
func (u UIDatagrams) Recv(ctx context.Context) ([]byte, error) {
	if u.c == nil {
		return nil, errNoUIConn
	}
	return u.c.RecvUI(ctx)
}

// Send seals payload as a terminal frame and sends it to the peer. A payload
// over MaxPayload is an error. A send held back is dropped and reported as
// ErrBlocked: SSP treats it as lost and sends again.
func (c *Conn) Send(payload []byte) error {
	return c.sendData(KindTerminal, payload)
}

// SendChaff sends one CHAFF frame whose sealed plaintext, frame kind
// included, is size bytes, so that SSP can make it exactly as long as its
// own padded datagrams (ssp.md §9.1, §9.2). The body is zeros: the AEAD
// hides it and nothing reads it. It goes under the same rules as Send.
func (c *Conn) SendChaff(size int) error {
	// Bound the size before the allocation, so a wrong size from SSP's
	// padding arithmetic is refused, not allocated. sendData checks again
	// under the lock it seals under.
	if limit := c.MaxPayload(); size < FrameOverhead || size > FrameOverhead+limit {
		return fmt.Errorf("transport: a chaff frame of %d bytes, not %d to %d", size, FrameOverhead, FrameOverhead+limit)
	}
	return c.sendData(KindChaff, make([]byte, size-FrameOverhead))
}

// ChaffArrived is signalled, without blocking, whenever a CHAFF frame from
// the peer authenticates. One signal may stand for several. The frame
// itself is dropped; this is all it does (ssp.md §9.1.4).
func (c *Conn) ChaffArrived() <-chan struct{} { return c.chaffed }

// sendData seals one data frame, terminal, UI, channel, datagram or chaff,
// which the rekey schedule and the key-age limit hold back alike, so chaff
// never goes when data could not. A body over the connection's MaxPayload
// is an error, so a connection with jumped never sends a data packet over
// 1200 bytes (transport.md §4.5).
func (c *Conn) sendData(kind Kind, payload []byte) error {
	c.e.lock()
	defer c.e.unlock()
	if limit := c.maxPayload(); len(payload) > limit {
		return fmt.Errorf("transport: a payload of %d bytes, over %d", len(payload), limit)
	}
	if c.closed {
		return c.err
	}
	now := time.Now()
	c.maybeRekey(now)
	if age := now.Sub(c.cur.installed); age >= RejectAfterTime {
		if !c.overdue {
			c.overdue = true
			c.e.log.Warn("the session keys are past their limit and no rekey has got through; holding the terminal back",
				"age", age.Round(time.Second))
			c.emit(RekeyOverdue{Age: age})
		}
		return errOverdue
	}
	pkt, err := c.cur.seal(kind, payload)
	if err != nil {
		c.shutdown(err)
		return err
	}
	if !c.route(pkt) {
		c.stats.Blocked++
		return ErrBlocked
	}
	return nil
}
