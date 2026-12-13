package handshake

import (
	"fmt"
	"slices"
)

// Hello is what each side says about itself inside the encrypted part of
// msg1 and msg2 (transport.md §3.6). Its parser is strict about what it
// knows: the known elements of anything it accepts survive a round trip
// unchanged, which its fuzz target checks.
//
// After the protocol byte it is a list of elements, each a type, a length
// and a value, so a peer can step over an element it does not know
// (versioning.md §2), and bit 7 of the type says whether it may:
//
//	protocol(1) | type(1) len(1) value(len) | ...   types strictly increasing
//
// The whole hello is at most MaxHello bytes, so that msg1 fits D5's 1200
// (S1's 42-byte hello put it at 1208). The protocol byte comes first and
// stays first under every number, so a peer of any number can read it
// before the rest and say why it cannot go on (D8 V1).
type Hello struct {
	// Protocol is the one protocol number this side speaks (D8 V1,
	// transport.md §2.3): the two sides' must be equal. 0 is invalid.
	Protocol uint8
	// Channels are the channel types this side supports (D15): the
	// terminal, the agent, the jump host's forwarding and hand-up (G21),
	// and the UI (G20). Strictly
	// increasing. The channels element: mandatory and critical. Whether
	// the terminal is in it is what makes a hello a terminal hello or a
	// jump hello (transport.md §3.6, jump.md §4.1).
	Channels []ChannelType
	// Attach is how a client attaches to the session (D26). Only exclusive
	// exists; the element is there so a shared mode can come later. The
	// attach element: mandatory and critical.
	Attach AttachMode
	// Features are the features this side understands, by their codes in
	// versioning.md §4's registry, strictly increasing: FeatureJumped is
	// the first. The features element: optional, and not critical, since a peer
	// that does not know it advertises nothing and so is sent nothing that
	// needs a feature.
	Features []Feature
}

// ChannelType is a kind of channel, negotiated in Hello (D15).
type ChannelType uint8

// The channel types of transport.md §3.6's registry.
const (
	ChannelTerminal ChannelType = 0x00
	// ChannelAgent is the agent's channel (D25, agent.md).
	ChannelAgent ChannelType = 0x01
	// ChannelDirectTCP is a stream to a TCP host and port that the client
	// names, as SSH's direct-tcpip (G21 (3), jump.md §4.4).
	ChannelDirectTCP ChannelType = 0x02
	// ChannelDirectUDP is a flow of datagrams to a UDP host and port that
	// the client names (G21 (3), jump.md §4.5). Its datagrams go in
	// DATAGRAM frames, not CHANNEL frames (transport.md §4.5).
	ChannelDirectUDP ChannelType = 0x03
	// ChannelHandup is the server's request that the client hand up
	// (G21 (6), jump.md §13): slice 2.
	ChannelHandup ChannelType = 0x04
	// ChannelUI is the UI's own SSP instance, in UI frames (G20 (2),
	// transport.md §4.2, ui.md §3). Only a client with a renderer offers
	// it (ui.md §3.4). It is an addition inside protocol 1, so no number
	// changes (versioning.md §5).
	ChannelUI ChannelType = 0x05
)

// AttachMode is how a new client treats the others attached to a session.
type AttachMode uint8

const (
	// Exclusive revokes every other transport and wipes its keys (D26).
	Exclusive AttachMode = iota
)

// Feature is a named capability a peer advertises (versioning.md §4), by
// its one-byte registry code: a sender sends what belongs to a feature only
// to a peer whose hello lists it.
type Feature uint8

// FeatureJumped, "jumped", says that the client reaches the server through
// a jump host (versioning.md §4, jump.md §7.3). When both hellos have it,
// both ends send data packets of at most wire.MaxHandshake bytes, so that
// each fits in the jump host's DATAGRAM frame, and neither end counts the
// path as local.
const FeatureJumped Feature = 0x01

// The hello's element types (transport.md §3.6). Bit 7 clear is critical:
// a hello with such an element this build does not know is refused.
const (
	helloAttach    = 0x01
	helloChannels  = 0x02
	helloFeatures  = 0x81
	helloIgnorable = 0x80
)

const (
	// ProtocolVersion is the one protocol number this build speaks (D8
	// V1): protocol 1 is transport.md as it stands, and the number names
	// only the envelope of the connection (versioning.md §5). An element,
	// a frame kind or an op is added without changing it; there is no
	// range and no negotiation (Dan, 2026-11-15, 2026-11-17).
	ProtocolVersion = 1
	// MaxHello bounds a hello: msg1 is 1166 bytes besides it, and must
	// stay within wire.MaxHandshake, 1200 (transport.md §3.6).
	MaxHello = 34
	// MaxChannels and MaxFeatures bound the two lists.
	MaxChannels = 16
	MaxFeatures = 16
	// minHello is the shortest hello this build sends: the protocol byte,
	// attach and one channel type.
	minHello = 1 + 3 + 3
)

// IncompatibleVersionError is an authentic peer of another protocol
// version (D8 V1): the error names both numbers, so a user can tell which
// end to change. errors.Is(err, ErrIncompatible).
type IncompatibleVersionError struct {
	// Local and Remote are this side's protocol and the peer's.
	Local, Remote uint8
	// Client says whether this side is the client, for the wording.
	Client bool
}

func (e *IncompatibleVersionError) Error() string {
	me, peer := "server", "client"
	if e.Client {
		me, peer = "client", "server"
	}
	return fmt.Sprintf("the %s speaks protocol %d; this %s speaks %d", peer, e.Remote, me, e.Local)
}

func (e *IncompatibleVersionError) Unwrap() error { return ErrIncompatible }

// CriticalElementError is a hello with a critical element this build does
// not know (transport.md §3.6): a peer of this protocol number, of a later
// release, asking for something this build cannot do. errors.Is(err,
// ErrIncompatible).
type CriticalElementError struct{ Type byte }

func (e *CriticalElementError) Error() string {
	return fmt.Sprintf("%v: the hello has critical element %#02x, which this mosey does not know", ErrIncompatible, e.Type)
}

func (e *CriticalElementError) Unwrap() error { return ErrIncompatible }

// ErrHelloRefused is a server's refusal hello, its protocol byte alone:
// the client's hello had a critical element the server does not know
// (transport.md §3.6). errors.Is(err, ErrIncompatible).
var ErrHelloRefused = fmt.Errorf("%w: the server refused this client's hello: it is older and cannot do what was asked", ErrIncompatible)

// refusal is the hello a server answers an unknown critical element with:
// its protocol byte and no element, which no hello it otherwise sends can
// be, since attach and channels are mandatory.
func refusal(protocol uint8) []byte { return []byte{protocol} }

// otherProtocol is the protocol byte of an encoded hello when it names a
// version other than mine, read before anything else so a hello of
// another version is named as such however the rest of it looks
// (transport.md §3.6). An empty hello, or protocol 0, is not another
// version but a malformed hello, which ParseHello refuses.
func otherProtocol(b []byte, mine uint8) (uint8, bool) {
	if len(b) == 0 || b[0] == 0 || b[0] == mine {
		return 0, false
	}
	return b[0], true
}

// Supports says whether h lists channel type c.
func (h Hello) Supports(c ChannelType) bool {
	_, found := slices.BinarySearch(h.Channels, c)
	return found
}

// Understands says whether h lists feature f.
func (h Hello) Understands(f Feature) bool {
	_, found := slices.BinarySearch(h.Features, f)
	return found
}

// strictlyIncreasing says whether s has no repeat and no step down.
func strictlyIncreasing[T ~uint8](s []T) bool {
	for i := 1; i < len(s); i++ {
		if s[i] <= s[i-1] {
			return false
		}
	}
	return true
}

// check refuses what ParseHello would refuse, so the encoder and the parser
// accept the same language.
func (h Hello) check() error {
	if h.Protocol == 0 {
		return fmt.Errorf("%w: hello protocol 0", ErrMalformed)
	}
	if len(h.Channels) == 0 || len(h.Channels) > MaxChannels || !strictlyIncreasing(h.Channels) {
		return fmt.Errorf("%w: hello channel types %v", ErrMalformed, h.Channels)
	}
	if len(h.Features) > MaxFeatures || !strictlyIncreasing(h.Features) {
		return fmt.Errorf("%w: hello features %v", ErrMalformed, h.Features)
	}
	if n := h.size(); n > MaxHello {
		return fmt.Errorf("%w: a hello of %d bytes, over %d", ErrMalformed, n, MaxHello)
	}
	return nil
}

// size is h's encoded length.
func (h Hello) size() int {
	n := 1 + 3 + 2 + len(h.Channels)
	if len(h.Features) > 0 {
		n += 2 + len(h.Features)
	}
	return n
}

// MarshalHello encodes h canonically, its elements in type order. h must
// be valid (check); the handshake constructors check that before they get
// here.
func MarshalHello(h Hello) []byte {
	b := make([]byte, 0, h.size())
	b = append(b, h.Protocol, helloAttach, 1, byte(h.Attach), helloChannels, byte(len(h.Channels)))
	for _, c := range h.Channels {
		b = append(b, byte(c))
	}
	if len(h.Features) > 0 {
		b = append(b, helloFeatures, byte(len(h.Features)))
		for _, f := range h.Features {
			b = append(b, byte(f))
		}
	}
	return b
}

// ParseHello decodes a hello. It refuses anything over MaxHello, an element
// that overruns it, types out of order or repeated, an empty element, a
// missing attach or channels, and a known element not in its canonical
// form; it skips an element it does not know whose type has bit 7 set, and
// refuses one whose type has it clear with a *CriticalElementError. It
// skips the tail after attach's mode, the fields of a later release
// (versioning.md §8). What it accepts re-encodes to the same bytes less
// its unknown elements and that tail. It
// does not refuse unknown channel types, feature codes or attach modes:
// those are policy, checked by the handshake, so the parser stays the
// same as the registries grow.
func ParseHello(b []byte) (Hello, error) {
	if len(b) < 1 || len(b) > MaxHello {
		return Hello{}, fmt.Errorf("%w: hello of %d bytes", ErrMalformed, len(b))
	}
	h := Hello{Protocol: b[0]}
	var attach, channels bool
	last := 0
	var critical error
	for rest := b[1:]; len(rest) > 0; {
		if len(rest) < 2 || int(rest[1]) > len(rest)-2 || rest[1] == 0 {
			return Hello{}, fmt.Errorf("%w: a hello element overruns the hello", ErrMalformed)
		}
		t, v := int(rest[0]), rest[2:2+int(rest[1])]
		rest = rest[2+len(v):]
		if t <= last {
			return Hello{}, fmt.Errorf("%w: hello element %#02x out of order", ErrMalformed, t)
		}
		last = t
		switch t {
		case helloAttach:
			// The mode, then a tail of fields from a later release,
			// skipped (transport.md §3.6, versioning.md §8). The element
			// is never empty, as the check above says.
			h.Attach, attach = AttachMode(v[0]), true
		case helloChannels:
			channels = true
			for _, c := range v {
				h.Channels = append(h.Channels, ChannelType(c))
			}
		case helloFeatures:
			for _, f := range v {
				h.Features = append(h.Features, Feature(f))
			}
		default:
			if t&helloIgnorable == 0 && critical == nil {
				critical = &CriticalElementError{Type: byte(t)}
			}
		}
	}
	if !attach || !channels {
		return Hello{}, fmt.Errorf("%w: a hello without attach or channels", ErrMalformed)
	}
	if err := h.check(); err != nil {
		return Hello{}, err
	}
	if critical != nil {
		return Hello{}, critical
	}
	return h, nil
}

// answer is the server's hello for a client's: its own protocol, the
// client's attach mode, and the channel types and features both support,
// in order. It has no element the client's lacked, so it is never longer
// than the client's (transport.md §3.6).
func (h Hello) answer(client Hello) Hello {
	out := Hello{Protocol: h.Protocol, Attach: client.Attach}
	for _, c := range client.Channels {
		if h.Supports(c) {
			out.Channels = append(out.Channels, c)
		}
	}
	for _, f := range client.Features {
		if h.Understands(f) {
			out.Features = append(out.Features, f)
		}
	}
	return out
}

// ErrNoForwarding is a jump connection's msg2 whose hello lacks
// direct-tcp or direct-udp: the server is a mosey that cannot forward
// (transport.md §3.6, jump.md §9). errors.Is(err, ErrIncompatible).
var ErrNoForwarding = fmt.Errorf("%w: the server does not offer forwarding", ErrIncompatible)

// ErrNotJumped is the msg2 of a connection through a jump host whose hello
// lacks the feature jumped: the server is older, and would send packets
// that do not fit in the jump host's DATAGRAM frame (jump.md §7.3).
// errors.Is(err, ErrIncompatible).
var ErrNotJumped = fmt.Errorf("%w: the server is older and cannot be reached through a jump host", ErrIncompatible)

// forwards says whether h has both forwarding types, which a jump
// connection is made of (jump.md §4.1, §5).
func (h Hello) forwards() bool {
	return h.Supports(ChannelDirectTCP) && h.Supports(ChannelDirectUDP)
}

// jump says whether h is a hello with no terminal (G20 item 2): a jump
// hello or a sessions hello. Its own hello is how each side knows which
// mode it is in, so the mode needs no field of its own and no element on
// the wire (transport.md §3.6).
func (h Hello) jump() bool { return !h.Supports(ChannelTerminal) }

// sessions says whether h is a sessions hello: no terminal, the UI
// channel, and neither forwarding type (transport.md §3.6, ui.md §7.1,
// server.md §2.16) [D: Dan, 2026-12-13]. A sessions connection carries a
// host's sessions list and gives no forwarding power.
func (h Hello) sessions() bool {
	return h.jump() && h.Supports(ChannelUI) &&
		!h.Supports(ChannelDirectTCP) && !h.Supports(ChannelDirectUDP)
}

// own checks a side's own hello, beyond what the parser checks: it is a
// terminal hello, a jump hello with both forwarding types, or a sessions
// hello. A side with none of these would make a connection that carries
// nothing it serves.
func (h Hello) own() error {
	if err := h.check(); err != nil {
		return err
	}
	if h.jump() && !h.forwards() && !h.sessions() {
		return fmt.Errorf("%w: a hello with no terminal, no forwarding and no sessions list: %v", ErrMalformed, h.Channels)
	}
	return nil
}

// admits is the server's policy for a client's hello (transport.md
// §3.6), by the mode of its own hello h: a terminal server needs the
// terminal; a jump server needs direct-tcp and direct-udp and refuses the
// terminal (jump.md §4.1); a sessions server needs a sessions hello, so
// it refuses the terminal and the forwarding types (server.md §2.16).
// Either way the attach mode must be one this build has.
func (h Hello) admits(client Hello) error {
	switch {
	case h.sessions():
		if !client.sessions() {
			return fmt.Errorf("%w: a sessions server was offered more or less than a sessions list: %v", ErrIncompatible, client.Channels)
		}
	case h.jump():
		if !client.jump() {
			return fmt.Errorf("%w: a jump server was offered the terminal", ErrIncompatible)
		}
		if !client.forwards() {
			return fmt.Errorf("%w: the client's hello lacks direct-tcp or direct-udp", ErrIncompatible)
		}
	case client.jump():
		return fmt.Errorf("%w: the client's hello has no terminal channel", ErrIncompatible)
	}
	if client.Attach != Exclusive {
		return fmt.Errorf("%w: the client asked for attach mode %d", ErrIncompatible, client.Attach)
	}
	return nil
}

// ErrNoSessions is a sessions connection's msg2 whose hello lacks ui: the
// server cannot send a sessions list (server.md §2.16).
// errors.Is(err, ErrIncompatible).
var ErrNoSessions = fmt.Errorf("%w: the server does not send a sessions list", ErrIncompatible)

// agrees is the client's policy for the server's answer (transport.md
// §3.6): a subset of what it offered, channels and features both, with
// its own attach mode, and with what the connection's mode needs: the
// terminal on a terminal connection, direct-tcp and direct-udp on a jump
// connection, ui on a sessions connection, and jumped when the client offered it. The protocol is
// checked before the hello is parsed (ReadMsg2).
func (server Hello) agrees(offered Hello) error {
	for _, c := range server.Channels {
		if !offered.Supports(c) {
			return fmt.Errorf("%w: the server chose channel type %d, which was not offered", ErrIncompatible, c)
		}
	}
	for _, f := range server.Features {
		if !offered.Understands(f) {
			return fmt.Errorf("%w: the server chose feature %d, which was not offered", ErrIncompatible, f)
		}
	}
	if offered.sessions() {
		if !server.Supports(ChannelUI) {
			return ErrNoSessions
		}
	} else if offered.jump() {
		if !server.forwards() {
			return ErrNoForwarding
		}
	} else if !server.Supports(ChannelTerminal) {
		return fmt.Errorf("%w: the server's hello has no terminal channel", ErrIncompatible)
	}
	if server.Attach != offered.Attach {
		return fmt.Errorf("%w: the server answered attach mode %d to %d", ErrIncompatible, server.Attach, offered.Attach)
	}
	if offered.Understands(FeatureJumped) && !server.Understands(FeatureJumped) {
		return ErrNotJumped
	}
	return nil
}
