package ssp

import (
	"context"
	"errors"
	"fmt"
)

// State is an object SSP can synchronise. S is the concrete type, so an
// implementation's methods take and return itself:
//
//	func (g *Grid) Diff(from *Grid) []byte
//
// Diff and Apply define the object's own diff format; SSP carries the bytes
// without looking inside.
type State[S any] interface {
	// Clone is a deep copy that later changes to either do not affect.
	Clone() S
	// Equal says whether two versions hold the same content.
	Equal(other S) bool
	// Diff is what turns from into the receiver. It may be empty.
	Diff(from S) []byte
	// Apply turns the receiver into the version a Diff was made towards.
	// The diff is the peer's and so hostile: Apply validates all of it
	// before changing anything, and on error leaves the receiver exactly as
	// it was.
	Apply(diff []byte) error
}

// Datagrams is the path SSP sends over: in production a transport.Conn.
type Datagrams interface {
	// Send sends one payload of at most the Config's MaxPayload bytes. An
	// error is not fatal: SSP treats the payload as lost. Send must not
	// block: on a shared grid, another endpoint's Run may call it to send
	// a tick's datagram (§9.1.4), and a block there stalls that channel.
	Send(payload []byte) error
	// Recv blocks for the next payload, and returns when ctx is done. SSP
	// keeps the payload, so it must not be reused.
	Recv(ctx context.Context) ([]byte, error)
}

// Role is which end an Endpoint is, because the two ends time their frames
// differently (D11): the server waits to collect output, the client sends
// every keystroke.
type Role uint8

const (
	Client Role = iota
	Server
)

// Config sets an Endpoint up. The timing constants are not here: they are
// D11's, fixed in the spec, and a test that wants others is testing
// something other than mosey. Local picks between D11's and the local
// timing the spec fixes beside it.
type Config struct {
	Role Role
	// MaxPayload is the largest payload Datagrams accepts: in production
	// the connection's transport.Conn.MaxPayload, which is
	// transport.MaxPayload, or transport.JumpedMaxPayload through a jump
	// host (ssp.md §3). Both ends must use the same value, since the size
	// of a fragment (Chunk) and the padding cap follow from it; the
	// handshake makes both ends agree on jumped.
	MaxPayload int
	// FrameOverhead is how many bytes the layer below seals in front of
	// each payload: in production transport.FrameOverhead, the frame kind.
	// Padding sizes the whole sealed plaintext, since that is the length an
	// observer sees (docs/spec/ssp.md §9.2); 0 pads the payload alone.
	FrameOverhead int
	// MaxRemoteBytes bounds the size of one diff from the peer, after
	// decompression (D24): the peer object's largest diff. A bigger one
	// ends Run with ErrProtocol; it is never truncated or applied.
	MaxRemoteBytes int
	// Local says that the peer's address is a loopback address, so the
	// path never leaves this machine: the endpoint then takes the local
	// timing of docs/spec/ssp.md §6.2.1 in place of D11's network timing
	// [D: Dan, 2026-11-27]. It is a fact of the connection that each end
	// reads from its own transport (the client the server address it
	// dials, the server the client's address it accepted), never
	// something the peer says, so a session over a network cannot be
	// talked into it. A connection through a jump host is never local
	// (ssp.md §6.2.1): the server sees the jump host's address.
	Local bool
	// Grid is the connection's chaff grid, which its SSP endpoints share
	// (ssp.md §9.1.4). If it is nil, the endpoint makes a grid of its own
	// when its Datagrams is a Chaffer, and else it never chaffs.
	Grid *Grid
	// Channel is the endpoint's place on the Grid: on each tick the
	// terminal goes first, then the UI (ssp.md §9.1.1). The zero value is
	// Terminal.
	Channel Channel
	// Secret says that the local object can hold a secret: the client's
	// UI event stream, whose events can carry an obscured TextField's
	// value (ui.md §5.6). The endpoint then compresses each instruction
	// with a compressor of its own that it lets go of, not a pooled one
	// whose window keeps the last input, and it zeroes the diff, the
	// compressed body and the instruction once it is done with each: the
	// instruction when the peer acknowledges it. Diff must then give a
	// new array that nothing else holds [D: Claude, 2026-12-26].
	Secret bool
}

// ErrProtocol is what Run's error wraps when the peer broke a rule of the
// protocol. Every payload SSP sees is authentic, so the peer holds the
// session's keys and is broken or hostile; rather than drop the payload and
// stall waiting for a retransmission that would fail the same way, the
// endpoint stops (docs/spec/ssp.md §8).
var ErrProtocol = errors.New("ssp: protocol error")

func protocolError(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrProtocol}, args...)...)
}
