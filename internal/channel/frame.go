package channel

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/danielbodart/mosey/internal/wire"
)

// Sizes and bounds of agent.md §5 and §6.
const (
	// MaxBody is the largest frame body: transport.MaxPayload, the most a
	// CHANNEL frame carries (a test in internal/client checks the two
	// agree; channel never imports transport).
	MaxBody = wire.MaxDatagram - 30
	// dataHeader is DATA's fixed part: id, op, flags, offset, length.
	dataHeader = 4 + 1 + 1 + 8 + 2
	// MaxData is the most one DATA frame carries.
	MaxData = MaxBody - dataHeader
	// MaxWindow is the largest window a peer may advertise [choice].
	MaxWindow = 1 << 20
	// maxOffset bounds every offset and next on the wire, so that sums of
	// offsets, lengths and windows never overflow an int64 [derived].
	maxOffset = 1 << 62
	// MaxHost is the longest host in an OPEN of a type with a
	// destination: a DNS name's limit (jump.md §4.2, RFC 1035 §2.3.4).
	MaxHost = 253
	// maxLabel is the longest label of a DNS name (RFC 1035 §2.3.4).
	maxLabel = 63
)

// The channel types whose OPEN carries a destination and whose ACCEPT
// carries the address it was reached on (jump.md §4.2, §4.3). They are
// handshake.ChannelDirectTCP and ChannelDirectUDP: channel never imports
// handshake (architecture.md §2), and a test checks the two agree.
const (
	TypeDirectTCP uint8 = 0x02
	TypeDirectUDP uint8 = 0x03
)

// hasDestination says whether an OPEN of typ carries a destination and
// its ACCEPT an address. Every other type has no fields of its own
// (agent.md §5.1).
func hasDestination(typ uint8) bool {
	return typ == TypeDirectTCP || typ == TypeDirectUDP
}

// Op is a frame's operation. Bit 7 is its critical mark (agent.md §5.1,
// versioning.md §3): a frame of an op this build does not know is dropped
// whole when the bit is set, and is malformed when it is clear. Every op
// defined is critical.
type Op uint8

const (
	OpOpen   Op = 0x01
	OpAccept Op = 0x02
	OpData   Op = 0x03
	OpAck    Op = 0x04
	OpReset  Op = 0x05
	// opIgnorable marks an op a receiver that does not know it may drop.
	opIgnorable Op = 0x80
)

func (o Op) String() string {
	switch o {
	case OpOpen:
		return "OPEN"
	case OpAccept:
		return "ACCEPT"
	case OpData:
		return "DATA"
	case OpAck:
		return "ACK"
	case OpReset:
		return "RESET"
	}
	return fmt.Sprintf("op %#02x", uint8(o))
}

// Reason is why a stream was reset. A receiver treats every value the
// same: the stream is over.
type Reason uint8

const (
	// ReasonRefused: a type this side does not serve, or an id of the
	// wrong parity.
	ReasonRefused Reason = 1
	// ReasonLimit: too many streams.
	ReasonLimit Reason = 2
	// ReasonUnavailable: the local end could not be reached.
	ReasonUnavailable Reason = 3
	// ReasonProtocol: the peer broke agent.md §5's rules.
	ReasonProtocol Reason = 4
	// ReasonGone: no such stream.
	ReasonGone Reason = 5
	// ReasonAborted: the local end failed or was closed early.
	ReasonAborted Reason = 6
	// ReasonNoHost: the destination's name does not resolve (jump.md
	// §4.3).
	ReasonNoHost Reason = 7
	// ReasonForbidden: the destination is one this side refuses.
	ReasonForbidden Reason = 8
	// ReasonConnectRefused: the destination refused the connection.
	ReasonConnectRefused Reason = 9
	// ReasonUnreachable: no answer from the destination in time, or no
	// route.
	ReasonUnreachable Reason = 10
)

func (r Reason) String() string {
	switch r {
	case ReasonRefused:
		return "refused"
	case ReasonLimit:
		return "too many streams"
	case ReasonUnavailable:
		return "the far end is unavailable"
	case ReasonProtocol:
		return "protocol violation"
	case ReasonGone:
		return "no such stream"
	case ReasonAborted:
		return "aborted"
	case ReasonNoHost:
		return "the destination's name does not resolve"
	case ReasonForbidden:
		return "the destination is forbidden"
	case ReasonConnectRefused:
		return "the destination refused the connection"
	case ReasonUnreachable:
		return "the destination is unreachable"
	}
	return fmt.Sprintf("reason %d", uint8(r))
}

// Frame is one CHANNEL frame body (agent.md §5.1). Which fields mean
// anything depends on Op:
//
//	OPEN    Type, Window, and Host and Port for a type with a destination
//	ACCEPT  Window, and Addr for a type with a destination
//	DATA    Fin, Offset, Data
//	ACK     Fin (the FIN is received), Offset (next), Window
//	RESET   Reason
type Frame struct {
	Stream uint32
	Op     Op
	Type   uint8
	Window uint32
	Fin    bool
	Offset uint64
	Data   []byte
	Reason Reason
	// Host and Port are the destination of an OPEN of direct-tcp or
	// direct-udp (jump.md §4.2).
	Host string
	Port uint16
	// Addr is the address an ACCEPT of direct-tcp or direct-udp says the
	// destination was reached on (jump.md §4.3): IPv4, or IPv6 with no
	// zone. It is the zero Addr on every other ACCEPT.
	Addr netip.Addr
}

// ErrMalformed is ParseFrame's error for a body that is not one this
// build would have written.
var ErrMalformed = errors.New("channel: malformed frame")

// ErrIgnored is ParseFrame's answer to a frame of an op this build does
// not know whose op says it may be ignored (agent.md §5.1): not malformed,
// but nothing to act on, and the mux drops it without touching the stream
// it names.
var ErrIgnored = errors.New("channel: a frame of an op this build does not know, which may be ignored")

// fixedLen is the length of op's fields, from the stream id to the end of
// the fixed part, or 0 for an unknown op.
func fixedLen(op Op) int {
	switch op {
	case OpOpen:
		return 10
	case OpAccept:
		return 9
	case OpData:
		return dataHeader
	case OpAck:
		return 18
	case OpReset:
		return 6
	}
	return 0
}

// size is the length of f's known part: the fixed part, the fields of
// its type, and its data. The tail goes after it.
func (f Frame) size() int {
	n := fixedLen(f.Op) + len(f.Data)
	switch {
	case f.Op == OpOpen && hasDestination(f.Type):
		n += 2 + 1 + len(f.Host)
	case f.Op == OpAccept && f.Addr.IsValid():
		n += 1 + addrLen(f.Addr)
	}
	return n
}

// addrLen is how many bytes a carries on the wire: 4 for IPv4, 16 for
// IPv6, an IPv4-mapped one included, so that it reads back the same.
func addrLen(a netip.Addr) int {
	if a.Is4() {
		return 4
	}
	return 16
}

// paddedBody is how long a body of unpadded length u is sent: so that the
// sealed plaintext, the transport's kind byte and the body, is at least
// wire.PadFloor, Padmé above it, and never more than max (agent.md §5.1,
// ssp.md §9.2).
func paddedBody(u, max int) int {
	return wire.PaddedLen(1+u, wire.PadFloor, 1+max) - 1
}

// Marshal is f's body, padded for a connection that carries MaxBody. It
// panics on a frame no peer could parse: building one is a bug in this
// package.
func Marshal(f Frame) []byte { return marshal(f, MaxBody) }

// marshal is f's body padded to at most maxBody, the connection's
// largest payload (agent.md §5.1).
func marshal(f Frame, maxBody int) []byte {
	if err := f.check(); err != nil {
		panic(fmt.Sprintf("channel: marshalling a bad frame: %v", err))
	}
	u := f.size()
	if u > maxBody {
		panic(fmt.Sprintf("channel: a frame of %d bytes on a connection that carries %d", u, maxBody))
	}
	b := make([]byte, u, paddedBody(u, maxBody))
	binary.LittleEndian.PutUint32(b, f.Stream)
	b[4] = byte(f.Op)
	switch f.Op {
	case OpOpen:
		b[5] = f.Type
		binary.LittleEndian.PutUint32(b[6:], f.Window)
		if hasDestination(f.Type) {
			binary.LittleEndian.PutUint16(b[10:], f.Port)
			b[12] = byte(len(f.Host))
			copy(b[13:], f.Host)
		}
	case OpAccept:
		binary.LittleEndian.PutUint32(b[5:], f.Window)
		if f.Addr.IsValid() {
			b[9] = byte(addrLen(f.Addr))
			if f.Addr.Is4() {
				a := f.Addr.As4()
				copy(b[10:], a[:])
			} else {
				a := f.Addr.As16()
				copy(b[10:], a[:])
			}
		}
	case OpData:
		b[5] = flag(f.Fin)
		binary.LittleEndian.PutUint64(b[6:], f.Offset)
		binary.LittleEndian.PutUint16(b[14:], uint16(len(f.Data)))
		copy(b[16:], f.Data)
	case OpAck:
		b[5] = flag(f.Fin)
		binary.LittleEndian.PutUint64(b[6:], f.Offset)
		binary.LittleEndian.PutUint32(b[14:], f.Window)
	case OpReset:
		b[5] = byte(f.Reason)
	}
	return b[:cap(b)] // the padding is make's zeros
}

func flag(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// check is what a frame must satisfy, on both sides.
func (f Frame) check() error {
	if fixedLen(f.Op) == 0 {
		return fmt.Errorf("unknown op %#02x", uint8(f.Op))
	}
	if f.Op != OpData && len(f.Data) > 0 {
		return errors.New("data on a frame that carries none")
	}
	if f.Op == OpOpen && hasDestination(f.Type) {
		if f.Port == 0 {
			return errors.New("port 0")
		}
		if !ValidHost(f.Host) {
			return fmt.Errorf("the host %q", f.Host)
		}
	} else if f.Host != "" || f.Port != 0 {
		return errors.New("a destination on a frame that carries none")
	}
	if f.Addr.IsValid() && (f.Op != OpAccept || f.Addr.Zone() != "") {
		return errors.New("an address on a frame that carries none, or with a zone")
	}
	switch f.Op {
	case OpOpen, OpAccept, OpAck:
		if f.Window > MaxWindow {
			return fmt.Errorf("a window of %d", f.Window)
		}
	}
	switch f.Op {
	case OpData:
		if len(f.Data) > MaxData {
			return fmt.Errorf("%d bytes of data", len(f.Data))
		}
		if f.Offset >= maxOffset || f.Offset+uint64(len(f.Data)) >= maxOffset {
			return fmt.Errorf("offset %d", f.Offset)
		}
	case OpAck:
		if f.Offset >= maxOffset {
			return fmt.Errorf("next %d", f.Offset)
		}
	}
	if f.Fin && f.Op != OpData && f.Op != OpAck {
		return errors.New("FIN on a frame that has no flags")
	}
	return nil
}

// ValidHost says whether h is a host an OPEN may name (jump.md §4.2): an
// IPv6 literal with no brackets and no zone, or a DNS name of 1 to 253
// bytes whose labels are 1 to 63 letters, digits, '-' and '_', none
// starting or ending with '-' (RFC 1035 §2.3.4, RFC 952, RFC 1123 §2.1;
// '_' because ssh_config permits it in HostName), with a trailing '.'
// permitted. An IPv4 literal is such a name.
func ValidHost(h string) bool {
	if len(h) == 0 || len(h) > MaxHost {
		return false
	}
	if strings.ContainsRune(h, ':') {
		a, err := netip.ParseAddr(h)
		return err == nil && a.Is6() && a.Zone() == ""
	}
	name := strings.TrimSuffix(h, ".")
	if name == "" {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > maxLabel || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			c := label[i]
			if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// ParseFrame reads a CHANNEL body: a known op, its fields within their
// bounds and reserved bits zero, the fields of its type, then the tail
// (agent.md §5.1). The tail is the padding, or fields of a later release,
// and is skipped whatever it holds and however long it is, within MaxBody
// (versioning.md §8). What it accepts, Marshal writes back with zero
// padding in place of the tail. Data aliases b.
//
// An OPEN names its type, but an ACCEPT does not: opened gives the type
// of the stream this side opened with an id, so that the address of a
// direct-tcp or direct-udp ACCEPT is read, and the tail of any other
// ACCEPT is not (jump.md §4.3). A nil opened, or an id it does not know
// (0), reads no address.
func ParseFrame(b []byte, opened func(id uint32) uint8) (Frame, error) {
	if len(b) < 5 || len(b) > MaxBody {
		return Frame{}, ErrMalformed
	}
	f := Frame{Stream: binary.LittleEndian.Uint32(b), Op: Op(b[4])}
	n := fixedLen(f.Op)
	if n == 0 && f.Op&opIgnorable != 0 {
		return Frame{}, ErrIgnored
	}
	if n == 0 || len(b) < n {
		return Frame{}, ErrMalformed
	}
	switch f.Op {
	case OpOpen:
		f.Type = b[5]
		f.Window = binary.LittleEndian.Uint32(b[6:])
		if hasDestination(f.Type) {
			// port (2), n (1), host (n): a length from the wire is
			// bounded by the body before it is used.
			if len(b) < n+3 {
				return Frame{}, ErrMalformed
			}
			f.Port = binary.LittleEndian.Uint16(b[n:])
			l := int(b[n+2])
			if l > len(b)-n-3 {
				return Frame{}, ErrMalformed
			}
			f.Host = string(b[n+3 : n+3+l])
		}
	case OpAccept:
		f.Window = binary.LittleEndian.Uint32(b[5:])
		if opened != nil && hasDestination(opened(f.Stream)) {
			// n (1: 4 or 16), the address (n).
			if len(b) < n+1 {
				return Frame{}, ErrMalformed
			}
			switch l := int(b[n]); {
			case l == 4 && len(b) >= n+1+4:
				f.Addr = netip.AddrFrom4([4]byte(b[n+1 : n+5]))
			case l == 16 && len(b) >= n+1+16:
				f.Addr = netip.AddrFrom16([16]byte(b[n+1 : n+17]))
			default:
				return Frame{}, ErrMalformed
			}
		}
	case OpData, OpAck:
		if b[5] > 1 {
			return Frame{}, ErrMalformed
		}
		f.Fin = b[5] == 1
		f.Offset = binary.LittleEndian.Uint64(b[6:])
		if f.Op == OpAck {
			f.Window = binary.LittleEndian.Uint32(b[14:])
			break
		}
		l := int(binary.LittleEndian.Uint16(b[14:]))
		if l > len(b)-n {
			return Frame{}, ErrMalformed
		}
		f.Data = b[n : n+l : n+l]
	case OpReset:
		f.Reason = Reason(b[5])
	}
	if f.check() != nil {
		return Frame{}, ErrMalformed
	}
	if len(f.Data) == 0 {
		f.Data = nil
	}
	return f, nil
}
