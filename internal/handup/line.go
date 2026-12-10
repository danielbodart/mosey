package handup

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/bootstrap"
)

// The session socket's lines (jump.md §11.2, §17).
const (
	// MaxUILine bounds one line, its LF included [derived: as
	// bootstrap's MaxClientLine; the largest request that mosey writes is
	// about 6.3 KiB, jump.md §11.2].
	MaxUILine = 8192
	// Version is A2UI's version, which every line carries (S13).
	Version = "1.0"
	// TypeHandup is the hand-up request's message type, and the type of
	// proto's answers to it (jump.md §12.1). mosey's own types start with
	// mosey_, as its A2UI extensions do.
	TypeHandup = "mosey_handup"
	// typeError is A2UI's error message, which G20 (5) names.
	typeError = "error"
)

// The errors of a line that proto answers with error and then closes
// (jump.md §11.2).
var (
	// ErrInvalid is a line that is not one JSON object then LF, has a
	// duplicate member, an unknown member inside mosey_handup, or a value
	// outside its grammar.
	ErrInvalid = errors.New("handup: invalid message")
	// ErrUnsupported is a valid line of a message type that proto does
	// not take in this release.
	ErrUnsupported = errors.New("handup: unsupported message")
	// ErrTooLong is a line over MaxUILine.
	ErrTooLong = errors.New("handup: a line over MaxUILine")
)

// The texts of the error lines proto answers with (jump.md §11.2): A2UI's
// error carries a message for a person, and nothing reads it as a code.
const (
	MessageUnsupported = "unsupported message"
	MessageInvalid     = "invalid message"
	MessageTooLong     = "message too long"
)

// LineReader reads the session socket's lines, each at most MaxUILine
// bytes with its LF.
type LineReader struct{ r *bufio.Reader }

// NewLineReader reads lines from r.
func NewLineReader(r io.Reader) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, MaxUILine)}
}

// Next returns the next line with its LF; the slice is valid until the
// next call. It returns ErrTooLong for a line over MaxUILine, io.EOF at a
// clean end, and io.ErrUnexpectedEOF for an end inside a line. After any
// error the connection is closed (jump.md §11.2), so the reader is not
// used again.
func (l *LineReader) Next() ([]byte, error) {
	line, err := l.r.ReadSlice('\n')
	switch {
	case err == nil:
		return line, nil
	case errors.Is(err, bufio.ErrBufferFull):
		return nil, ErrTooLong
	case errors.Is(err, io.EOF) && len(line) > 0:
		return nil, io.ErrUnexpectedEOF
	}
	return nil, err
}

// Request is a mosey_handup request: what `mosey B` on A carries to the
// client (jump.md §12.1). Each field has the grammar of its flag.
type Request struct {
	// Destination is DESTINATION.
	Destination string
	// Session is -s NAME, an sname, or "".
	Session string
	// New is -new.
	New bool
	// Dir is -dir, a dirtext, or "".
	Dir string
	// Type is -type, a typetext, or "".
	Type string
	// Command is COMMAND, a cmdtext, or "".
	Command string
}

// Check says whether r is a request that may be sent (jump.md §12.1):
// each value in its grammar, a destination, and neither session with new
// nor type with command.
func (r Request) Check() error {
	switch {
	case !bootstrap.ValidDestination(r.Destination):
		return fmt.Errorf("%w: the destination", ErrInvalid)
	case r.Session != "" && !bootstrap.ValidSessionName(r.Session):
		return fmt.Errorf("%w: the session", ErrInvalid)
	case r.Session != "" && r.New:
		return fmt.Errorf("%w: both session and new", ErrInvalid)
	case r.Dir != "" && !bootstrap.ValidDir(r.Dir):
		return fmt.Errorf("%w: the dir", ErrInvalid)
	case r.Type != "" && !bootstrap.ValidType(r.Type):
		return fmt.Errorf("%w: the type", ErrInvalid)
	case r.Command != "" && !bootstrap.ValidCommand(r.Command):
		return fmt.Errorf("%w: the command", ErrInvalid)
	case r.Type != "" && r.Command != "":
		return fmt.Errorf("%w: both type and command", ErrInvalid)
	}
	return nil
}

// wireRequest is Request as the line spells it, in the canonical order.
type wireRequest struct {
	Destination string `json:"destination"`
	Session     string `json:"session,omitempty"`
	New         bool   `json:"new,omitempty"`
	Dir         string `json:"dir,omitempty"`
	Type        string `json:"type,omitempty"`
	Command     string `json:"command,omitempty"`
}

// MarshalLine is r's line in the canonical form, its LF included:
// version first, then mosey_handup with its members in the order of
// Request's fields, written by json.Encoder with SetEscapeHTML(false), as
// jump.md §11.2 sizes it. It refuses a request that Check refuses, or
// one whose line would be over MaxUILine.
func MarshalLine(r Request) ([]byte, error) {
	if err := r.Check(); err != nil {
		return nil, err
	}
	return marshalLine(struct {
		Version string      `json:"version"`
		Handup  wireRequest `json:"mosey_handup"`
	}{Version, wireRequest(r)})
}

// ParseLine reads one line, its LF included, as a mosey_handup request
// (jump.md §11.2, §12.1). It refuses with ErrTooLong a line over
// MaxUILine; with ErrUnsupported a valid line of another type; and with
// ErrInvalid anything else that is not exactly a request: not one JSON
// object in UTF-8 then LF, a version other than "1.0", a member other
// than version and the one type, a duplicate member at either level, an
// unknown member in mosey_handup, a value of the wrong JSON type, or a
// request that Check refuses. It never changes line.
func ParseLine(line []byte) (Request, error) {
	var req Request
	err := parseEnvelope(line, func(d *json.Decoder) (err error) {
		req, err = readRequest(d)
		return err
	})
	if err != nil {
		return Request{}, err
	}
	if err := req.Check(); err != nil {
		return Request{}, err
	}
	return req, nil
}

// parseEnvelope reads line as one A2UI line (jump.md §11.2): one JSON
// object in UTF-8 then LF, at most MaxUILine bytes, with version "1.0"
// and exactly one other member. If that member is mosey_handup, body
// reads its value; any other type is ErrUnsupported. Every refusal is
// ErrTooLong, ErrUnsupported or ErrInvalid, and line is never changed.
func parseEnvelope(line []byte, body func(*json.Decoder) error) error {
	if len(line) > MaxUILine {
		return ErrTooLong
	}
	b, ok := bytes.CutSuffix(line, []byte{'\n'})
	if !ok || bytes.IndexByte(b, '\n') >= 0 {
		return fmt.Errorf("%w: not one line", ErrInvalid)
	}
	// encoding/json would read invalid UTF-8 inside a string as U+FFFD;
	// RFC 8259 §8.1 says the text is UTF-8, so it is refused instead.
	if !utf8.Valid(b) || !json.Valid(b) {
		return fmt.Errorf("%w: not JSON", ErrInvalid)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := delim(d, '{'); err != nil {
		return err
	}
	var (
		version, typ string
		seen         = map[string]bool{}
	)
	for d.More() {
		name, err := key(d, seen)
		if err != nil {
			return err
		}
		switch {
		case name == "version":
			if version, err = str(d); err != nil {
				return err
			}
		case typ != "":
			return fmt.Errorf("%w: a member besides version and %s", ErrInvalid, typ)
		case name == TypeHandup:
			typ = name
			if err := body(d); err != nil {
				return err
			}
		default:
			typ = name
			if err := skip(d); err != nil {
				return err
			}
		}
	}
	switch {
	case version != Version:
		return fmt.Errorf("%w: version %q", ErrInvalid, version)
	case typ == "":
		return fmt.Errorf("%w: no message type", ErrInvalid)
	case typ != TypeHandup:
		return ErrUnsupported
	}
	return nil
}

// readRequest reads mosey_handup's object. A member that is absent stays
// its zero value, which Check reads as "not given"; new, when present,
// must be true.
func readRequest(d *json.Decoder) (Request, error) {
	if err := delim(d, '{'); err != nil {
		return Request{}, err
	}
	var r Request
	seen := map[string]bool{}
	for d.More() {
		name, err := key(d, seen)
		if err != nil {
			return Request{}, err
		}
		var field *string
		switch name {
		case "destination":
			field = &r.Destination
		case "session":
			field = &r.Session
		case "dir":
			field = &r.Dir
		case "type":
			field = &r.Type
		case "command":
			field = &r.Command
		case "new":
			t, err := d.Token()
			if err != nil || t != true {
				return Request{}, fmt.Errorf("%w: new is not true", ErrInvalid)
			}
			r.New = true
			continue
		default:
			return Request{}, fmt.Errorf("%w: an unknown member in %s", ErrInvalid, TypeHandup)
		}
		if *field, err = str(d); err != nil {
			return Request{}, err
		}
		// "" is not in any grammar, so an empty member is not "absent".
		if *field == "" {
			return Request{}, fmt.Errorf("%w: %s is empty", ErrInvalid, name)
		}
	}
	return r, delim(d, '}')
}

// key reads one member name of an object, refusing one already in seen.
func key(d *json.Decoder, seen map[string]bool) (string, error) {
	t, err := d.Token()
	name, ok := t.(string)
	if err != nil || !ok {
		return "", fmt.Errorf("%w: a member name", ErrInvalid)
	}
	if seen[name] {
		return "", fmt.Errorf("%w: a duplicate member", ErrInvalid)
	}
	seen[name] = true
	return name, nil
}

// str reads a value that must be a string.
func str(d *json.Decoder) (string, error) {
	t, err := d.Token()
	s, ok := t.(string)
	if err != nil || !ok {
		return "", fmt.Errorf("%w: a value that is not a string", ErrInvalid)
	}
	return s, nil
}

// delim reads one delimiter that must be want.
func delim(d *json.Decoder, want json.Delim) error {
	t, err := d.Token()
	if err != nil || t != want {
		return fmt.Errorf("%w: not an object", ErrInvalid)
	}
	return nil
}

// skip reads past one value of any type: the body of a message type that
// proto does not take, which the line's validity was already checked for.
func skip(d *json.Decoder) error {
	depth := 0
	for {
		t, err := d.Token()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

// The states of proto's answer to a request (jump.md §12.1).
const (
	StateStarted = "started"
	StateNest    = "nest"
	StateExit    = "exit"
	StateGone    = "gone"
)

// The reasons proto itself gives for nest (jump.md §12.2, §15). The
// client's own come in its ANSWER (§13).
const (
	ReasonNoClient  = "no-client"
	ReasonOldClient = "old-client"
	ReasonBusy      = "busy"
)

// maxReason bounds a reason's name (jump.md §15) [choice: the longest of
// §15's is 16 bytes; "reason-255" is 10].
const maxReason = 32

// validReason is a reason's name, as jump.md §15 gives its grammar: 1 to
// maxReason lower-case letters, digits and '-', as §15's names and
// "reason-N" all are, so the command can log one as it is.
func validReason(r string) bool {
	if len(r) < 1 || len(r) > maxReason {
		return false
	}
	for i := 0; i < len(r); i++ {
		if c := r[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// nestAnswer is proto's nest answer as the line spells it.
type nestAnswer struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// MarshalNest is proto's nest answer with reason, its LF included
// (jump.md §12.1): the command runs nested and logs the reason.
func MarshalNest(reason string) ([]byte, error) {
	if !validReason(reason) {
		return nil, fmt.Errorf("handup: the reason %q", reason)
	}
	return marshalLine(struct {
		Version string     `json:"version"`
		Handup  nestAnswer `json:"mosey_handup"`
	}{Version, nestAnswer{StateNest, reason}})
}

// MarshalStarted is proto's started answer, its LF included (jump.md
// §12.1): the client took B, and the command waits.
func MarshalStarted() ([]byte, error) { return marshalState(StateStarted) }

// MarshalGone is proto's gone answer, its LF included (jump.md §12.1,
// §12.3): the client that took B went, and the one that came back does
// not hold it.
func MarshalGone() ([]byte, error) { return marshalState(StateGone) }

// marshalState is an answer that is only a state.
func marshalState(state string) ([]byte, error) {
	type stateAnswer struct {
		State string `json:"state"`
	}
	return marshalLine(struct {
		Version string      `json:"version"`
		Handup  stateAnswer `json:"mosey_handup"`
	}{Version, stateAnswer{state}})
}

// MarshalExit is proto's exit answer with B's status, its LF included
// (jump.md §12.1): the command exits with it.
func MarshalExit(status uint8) ([]byte, error) {
	type exitAnswer struct {
		State  string `json:"state"`
		Status uint8  `json:"status"`
	}
	return marshalLine(struct {
		Version string     `json:"version"`
		Handup  exitAnswer `json:"mosey_handup"`
	}{Version, exitAnswer{StateExit, status}})
}

// MarshalError is A2UI's error with message, its LF included: proto's
// answer to a line it refuses, before it closes (jump.md §11.2).
func MarshalError(message string) ([]byte, error) {
	if message == "" || !utf8.ValidString(message) {
		return nil, fmt.Errorf("handup: the error message %q", message)
	}
	type errorBody struct {
		Message string `json:"message"`
	}
	return marshalLine(struct {
		Version string    `json:"version"`
		Error   errorBody `json:"error"`
	}{Version, errorBody{message}})
}

// ErrorMessage is the text of the error line that answers err, a refusal
// of ParseLine or of LineReader.Next.
func ErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrUnsupported):
		return MessageUnsupported
	case errors.Is(err, ErrTooLong):
		return MessageTooLong
	}
	return MessageInvalid
}

// marshalLine writes v as one line, as jump.md §11.2 says the client
// writes it: json.Encoder with SetEscapeHTML(false), then LF, which
// Encode adds.
func marshalLine(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, fmt.Errorf("handup: encoding a line: %w", err)
	}
	if b.Len() > MaxUILine {
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLong, b.Len())
	}
	return b.Bytes(), nil
}
