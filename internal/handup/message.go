package handup

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// The handup channel's messages (jump.md §13, §17).
const (
	// MaxHandupMessage bounds one message, its 3-byte header included
	// [derived: MaxHandupLine, since a REQUEST carries what one line did].
	MaxHandupMessage = MaxHandupLine
	// headerSize is a message's type and length.
	headerSize = 3
	// IDSize is a hand-up's id: 16 random bytes (jump.md §12.2).
	IDSize = 16
	// MaxHandups is how many hand-ups may be pending in one session at
	// once (jump.md §12.2, §17) [choice]. Each holds a session-socket
	// connection and a handup stream; one more nests, reason busy. It is
	// also how many ended hand-ups a client keeps for a REJOIN (§12.3):
	// proto can have no more pending, so it can ask for no more. Both
	// sides take it from here, so the two cannot drift apart.
	MaxHandups = 4
)

// MessageType is a handup message's type. Bit 7 set: a receiver that does
// not know it skips it (jump.md §13, versioning.md §3).
type MessageType uint8

// The message types of jump.md §13. All four are critical.
const (
	MsgRequest MessageType = 0x01
	MsgRejoin  MessageType = 0x02
	MsgAnswer  MessageType = 0x03
	MsgExit    MessageType = 0x04
	// msgIgnorable marks a type a receiver that does not know it skips.
	msgIgnorable MessageType = 0x80
)

func (t MessageType) String() string {
	switch t {
	case MsgRequest:
		return "REQUEST"
	case MsgRejoin:
		return "REJOIN"
	case MsgAnswer:
		return "ANSWER"
	case MsgExit:
		return "EXIT"
	}
	return fmt.Sprintf("message %#02x", uint8(t))
}

// known says whether t is one of this build's types.
func (t MessageType) known() bool { return t >= MsgRequest && t <= MsgExit }

// State is an ANSWER's state (jump.md §13).
type State uint8

const (
	AnswerStarted State = 0
	AnswerNest    State = 1
	AnswerHeld    State = 2
	AnswerUnknown State = 3
)

func (s State) String() string {
	switch s {
	case AnswerStarted:
		return StateStarted
	case AnswerNest:
		return StateNest
	case AnswerHeld:
		return "held"
	case AnswerUnknown:
		return "unknown"
	}
	return fmt.Sprintf("state %d", uint8(s))
}

// Reason is the byte an ANSWER of nest carries (jump.md §13). The set is
// open: a reason this build does not know is still a reason, and its name
// is reason-N (ReasonName).
type Reason uint8

// The client's reasons (jump.md §13, §15).
const (
	ReasonNoAgentCode        Reason = 1
	ReasonUnknownHostKeyCode Reason = 2
	ReasonChainCode          Reason = 3
	ReasonConnectFailedCode  Reason = 4
	ReasonUnsupportedCode    Reason = 5
	ReasonBusyCode           Reason = 6
	ReasonNotTopCode         Reason = 7
)

// reasonNames are the names of jump.md §15 for the client's reasons.
var reasonNames = map[Reason]string{
	ReasonNoAgentCode:        "no-agent",
	ReasonUnknownHostKeyCode: "unknown-host-key",
	ReasonChainCode:          "chain",
	ReasonConnectFailedCode:  "connect-failed",
	ReasonUnsupportedCode:    "unsupported",
	ReasonBusyCode:           ReasonBusy,
	ReasonNotTopCode:         "not-top",
}

// Name is the reason as proto writes it to the command (jump.md §13): the
// name of §15, or "reason-N" with N in decimal for a byte this build does
// not know, so a later client's reason still reaches the debug log.
func (r Reason) Name() string {
	if n, ok := reasonNames[r]; ok {
		return n
	}
	return "reason-" + strconv.Itoa(int(r))
}

// ID is one hand-up's id, which REJOIN names after a reconnect (jump.md
// §12.3).
type ID [IDSize]byte

// NewID is a random id (jump.md §12.2).
func NewID() (ID, error) {
	var id ID
	if _, err := rand.Read(id[:]); err != nil {
		return ID{}, fmt.Errorf("making a hand-up id: %w", err)
	}
	return id, nil
}

// The errors of the handup channel (jump.md §13).
var (
	// ErrProtocol is a message that breaks §13: over MaxHandupMessage, a
	// stream that ends inside one, an unknown critical type, a value of
	// the wrong shape, an unknown state, or a REQUEST whose elements are
	// malformed. The receiver resets the stream, protocol.
	ErrProtocol = errors.New("handup: a protocol error")
	// ErrNotUnderstood is a well-formed REQUEST with an unknown critical
	// element or an unknown origin kind: the client answers nest,
	// unsupported.
	ErrNotUnderstood = errors.New("handup: a request this build does not understand")
)

// Message is one message of a handup stream (jump.md §13). Which fields
// mean anything depends on Type:
//
//	REQUEST  ID, and Elements, which ParseRequest reads
//	REJOIN   ID
//	ANSWER   State, and Reason for nest
//	EXIT     Status
//
// A message of an unknown type that may be skipped has only its Type.
type Message struct {
	Type     MessageType
	ID       ID
	Elements []byte
	State    State
	Reason   Reason
	Status   uint8
}

// ParseMessage reads b, which must be exactly one message: type, u16 LE
// length, value. The values of REJOIN, ANSWER and EXIT take a tail, which
// is skipped (versioning.md §8); a REQUEST's elements fill its value and
// are given back, for ParseRequest, as a slice of b. A message of an
// unknown type with bit 7 set is accepted with only its type, for the
// caller to skip. Anything else wrong is ErrProtocol. It never changes b.
func ParseMessage(b []byte) (Message, error) {
	if len(b) < headerSize || len(b) > MaxHandupMessage {
		return Message{}, fmt.Errorf("%w: a message of %d bytes", ErrProtocol, len(b))
	}
	t, n := MessageType(b[0]), int(binary.LittleEndian.Uint16(b[1:3]))
	v := b[headerSize:]
	if n != len(v) {
		return Message{}, fmt.Errorf("%w: a length of %d for %d bytes", ErrProtocol, n, len(v))
	}
	m := Message{Type: t}
	switch t {
	case MsgRequest:
		if len(v) < IDSize {
			return Message{}, fmt.Errorf("%w: a REQUEST without its id", ErrProtocol)
		}
		m.ID = ID(v[:IDSize])
		m.Elements = v[IDSize:]
	case MsgRejoin:
		if len(v) < IDSize {
			return Message{}, fmt.Errorf("%w: a REJOIN without its id", ErrProtocol)
		}
		m.ID = ID(v[:IDSize])
	case MsgAnswer:
		if len(v) < 1 {
			return Message{}, fmt.Errorf("%w: an ANSWER without its state", ErrProtocol)
		}
		m.State = State(v[0])
		switch m.State {
		case AnswerNest:
			if len(v) < 2 {
				return Message{}, fmt.Errorf("%w: a nest without its reason", ErrProtocol)
			}
			// Any byte is a reason: the set is open (jump.md §13).
			m.Reason = Reason(v[1])
		case AnswerStarted, AnswerHeld, AnswerUnknown:
		default:
			// A state is critical: a new one comes only with a new
			// message type (versioning.md §8.2, rule 5).
			return Message{}, fmt.Errorf("%w: %v", ErrProtocol, m.State)
		}
	case MsgExit:
		if len(v) < 1 {
			return Message{}, fmt.Errorf("%w: an EXIT without its status", ErrProtocol)
		}
		m.Status = v[0]
	default:
		if t&msgIgnorable == 0 {
			return Message{}, fmt.Errorf("%w: an unknown critical %v", ErrProtocol, t)
		}
	}
	return m, nil
}

// Append appends m's canonical encoding to b: no tails. It refuses a type
// this build does not know, or a REQUEST whose elements would make it
// longer than MaxHandupMessage.
func (m Message) Append(b []byte) ([]byte, error) {
	var v []byte
	switch m.Type {
	case MsgRequest:
		v = append(append(v, m.ID[:]...), m.Elements...)
	case MsgRejoin:
		v = m.ID[:]
	case MsgAnswer:
		v = []byte{byte(m.State)}
		switch m.State {
		case AnswerNest:
			v = append(v, byte(m.Reason))
		case AnswerStarted, AnswerHeld, AnswerUnknown:
		default:
			return nil, fmt.Errorf("handup: encoding an ANSWER of %v", m.State)
		}
	case MsgExit:
		v = []byte{m.Status}
	default:
		return nil, fmt.Errorf("handup: encoding a %v", m.Type)
	}
	if headerSize+len(v) > MaxHandupMessage {
		return nil, fmt.Errorf("handup: encoding a %v of %d bytes", m.Type, headerSize+len(v))
	}
	b = append(b, byte(m.Type))
	b = binary.LittleEndian.AppendUint16(b, uint16(len(v)))
	return append(b, v...), nil
}

// ReadMessage reads the next message from r, a handup stream, and skips
// the ones of unknown types that may be skipped. It returns io.EOF at a
// clean end between messages, and ErrProtocol for a stream that ends
// inside a message, a length over MaxHandupMessage, or what ParseMessage
// refuses. The length is checked before any of the value is read.
func ReadMessage(r io.Reader) (Message, error) {
	for {
		var h [headerSize]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return Message{}, fmt.Errorf("%w: the stream ends inside a message", ErrProtocol)
			}
			return Message{}, err
		}
		n := int(binary.LittleEndian.Uint16(h[1:3]))
		if n > MaxHandupMessage-headerSize {
			return Message{}, fmt.Errorf("%w: a message of %d bytes", ErrProtocol, headerSize+n)
		}
		b := make([]byte, headerSize+n)
		copy(b, h[:])
		if _, err := io.ReadFull(r, b[headerSize:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Message{}, fmt.Errorf("%w: the stream ends inside a message", ErrProtocol)
			}
			return Message{}, err
		}
		m, err := ParseMessage(b)
		if err != nil {
			return Message{}, err
		}
		if m.Type.known() {
			return m, nil
		}
	}
}

// WriteMessage writes m's canonical encoding to w in one Write.
func WriteMessage(w io.Writer, m Message) error {
	b, err := m.Append(nil)
	if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		return fmt.Errorf("handup: writing a %v: %w", m.Type, err)
	}
	return nil
}

// Origin is the kind of process that asked, as the spawner measured it on
// the session socket (jump.md §11.1, §13): its values are ipc.Origin's.
type Origin uint8

const (
	OriginUser Origin = 0
	OriginRoot Origin = 1
)

func (o Origin) String() string {
	switch o {
	case OriginUser:
		return "user"
	case OriginRoot:
		return "root"
	}
	return fmt.Sprintf("origin %d", uint8(o))
}

// Asked is what a REQUEST's elements carry: the request, and who asked.
type Asked struct {
	Request
	Origin Origin
}

// The REQUEST elements of jump.md §13. Bit 7 set: optional.
const (
	elemDestination = 0x01
	elemOrigin      = 0x02
	elemSession     = 0x03
	elemNew         = 0x04
	elemDir         = 0x05
	elemType        = 0x06
	elemCommand     = 0x07
	elemOptional    = 0x80
	// elemHeader is an element's type and u16 LE length.
	elemHeader = 3
)

// ParseRequest reads a REQUEST's elements (jump.md §13): type, u16 LE
// length, value, in strictly increasing types. The string elements fill
// their value, and each has the grammar of its flag; new is one byte, 1;
// origin is a kind, then a tail. destination and origin are mandatory, and
// Request.Check's rules hold. Any of that broken is ErrProtocol. An
// unknown optional element is skipped. An unknown critical element, or an
// unknown origin kind, in a REQUEST that is otherwise well formed, is
// ErrNotUnderstood: the client answers nest, unsupported. It never changes
// b.
func ParseRequest(b []byte) (Asked, error) {
	var (
		a            Asked
		dest, origin bool
		// Types strictly increase from 0x00, which is a valid type: an
		// unknown critical one, so it is not understood (jump.md §13).
		last          = -1
		notUnderstood error
	)
	for rest := b; len(rest) > 0; {
		if len(rest) < elemHeader {
			return Asked{}, fmt.Errorf("%w: an element overruns the REQUEST", ErrProtocol)
		}
		t, n := int(rest[0]), int(binary.LittleEndian.Uint16(rest[1:3]))
		if n > len(rest)-elemHeader {
			return Asked{}, fmt.Errorf("%w: an element overruns the REQUEST", ErrProtocol)
		}
		v := rest[elemHeader : elemHeader+n]
		rest = rest[elemHeader+n:]
		if t <= last {
			return Asked{}, fmt.Errorf("%w: element %#02x out of order", ErrProtocol, t)
		}
		last = t
		var field *string
		switch t {
		case elemDestination:
			field, dest = &a.Destination, true
		case elemOrigin:
			if len(v) < 1 {
				return Asked{}, fmt.Errorf("%w: an origin without its kind", ErrProtocol)
			}
			// A later kind (a container's) must not pass as the user
			// (G21 (6)): one this build does not know is not understood.
			a.Origin, origin = Origin(v[0]), true
			if a.Origin != OriginUser && a.Origin != OriginRoot && notUnderstood == nil {
				notUnderstood = fmt.Errorf("%w: %v", ErrNotUnderstood, a.Origin)
			}
		case elemSession:
			field = &a.Session
		case elemNew:
			if len(v) != 1 || v[0] != 1 {
				return Asked{}, fmt.Errorf("%w: new is not 1", ErrProtocol)
			}
			a.New = true
		case elemDir:
			field = &a.Dir
		case elemType:
			field = &a.Type
		case elemCommand:
			field = &a.Command
		default:
			if t&elemOptional == 0 && notUnderstood == nil {
				notUnderstood = fmt.Errorf("%w: element %#02x", ErrNotUnderstood, t)
			}
		}
		if field != nil {
			// "" is in no grammar, so an empty element is not "absent".
			if n == 0 {
				return Asked{}, fmt.Errorf("%w: element %#02x is empty", ErrProtocol, t)
			}
			*field = string(v)
		}
	}
	switch {
	case !dest || !origin:
		return Asked{}, fmt.Errorf("%w: a REQUEST without its destination or origin", ErrProtocol)
	case a.Request.Check() != nil:
		return Asked{}, fmt.Errorf("%w: %w", ErrProtocol, a.Request.Check())
	case notUnderstood != nil:
		return Asked{}, notUnderstood
	}
	return a, nil
}

// AppendRequest appends a's elements, in the canonical form, to b: each
// element that is given, in order of type, and origin with no tail. It
// refuses what ParseRequest would.
func AppendRequest(b []byte, a Asked) ([]byte, error) {
	if err := a.Request.Check(); err != nil {
		return nil, err
	}
	if a.Origin != OriginUser && a.Origin != OriginRoot {
		return nil, fmt.Errorf("handup: encoding a REQUEST from %v", a.Origin)
	}
	elem := func(t byte, v []byte) {
		b = append(b, t)
		b = binary.LittleEndian.AppendUint16(b, uint16(len(v)))
		b = append(b, v...)
	}
	text := func(t byte, s string) {
		if s != "" {
			elem(t, []byte(s))
		}
	}
	text(elemDestination, a.Destination)
	elem(elemOrigin, []byte{byte(a.Origin)})
	text(elemSession, a.Session)
	if a.New {
		elem(elemNew, []byte{1})
	}
	text(elemDir, a.Dir)
	text(elemType, a.Type)
	text(elemCommand, a.Command)
	return b, nil
}

// RequestMessage is the REQUEST for a, with id.
func RequestMessage(id ID, a Asked) (Message, error) {
	elems, err := AppendRequest(nil, a)
	if err != nil {
		return Message{}, err
	}
	if headerSize+IDSize+len(elems) > MaxHandupMessage {
		return Message{}, fmt.Errorf("handup: a REQUEST of %d bytes", headerSize+IDSize+len(elems))
	}
	return Message{Type: MsgRequest, ID: id, Elements: elems}, nil
}
