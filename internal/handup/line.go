package handup

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The hand-up lines (jump.md §11.2, §17; ui.md §5.2).
const (
	// MaxHandupLine bounds one mosey_handup line, its LF included, a
	// request or an answer [derived: as bootstrap's MaxClientLine; the
	// largest request that mosey writes is about 6.3 KiB, jump.md
	// §11.2]. The session socket's own bound, uisock.MaxUILine, is
	// larger, for the UI's surfaces (ui.md §5.2); a hand-up line keeps
	// this one.
	MaxHandupLine = 8192
	// TypeHandup is the hand-up request's message type, and the type of
	// proto's answers to it (jump.md §12.1). mosey's own types start with
	// mosey_, as its A2UI extensions do.
	TypeHandup = "mosey_handup"
)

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
		return fmt.Errorf("%w: the destination", uisock.ErrInvalid)
	case r.Session != "" && !bootstrap.ValidSessionName(r.Session):
		return fmt.Errorf("%w: the session", uisock.ErrInvalid)
	case r.Session != "" && r.New:
		return fmt.Errorf("%w: both session and new", uisock.ErrInvalid)
	case r.Dir != "" && !bootstrap.ValidDir(r.Dir):
		return fmt.Errorf("%w: the dir", uisock.ErrInvalid)
	case r.Type != "" && !bootstrap.ValidType(r.Type):
		return fmt.Errorf("%w: the type", uisock.ErrInvalid)
	case r.Command != "" && !bootstrap.ValidCommand(r.Command):
		return fmt.Errorf("%w: the command", uisock.ErrInvalid)
	case r.Type != "" && r.Command != "":
		return fmt.Errorf("%w: both type and command", uisock.ErrInvalid)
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
	}{uisock.Version, wireRequest(r)})
}

// ParseLine reads one line, its LF included, as a mosey_handup request
// (jump.md §11.2, §12.1). Its framing is uisock.ParseEnvelope's. It
// refuses with uisock.ErrUnsupported a valid line of another type; with
// uisock.ErrTooLong a mosey_handup line over MaxHandupLine; and with
// uisock.ErrInvalid anything else that is not exactly a request: the
// envelope's refusals, an unknown member in mosey_handup, a value of the
// wrong JSON type, or a request that Check refuses. It never changes
// line.
func ParseLine(line []byte) (Request, error) {
	d, err := handupBody(line)
	if err != nil {
		return Request{}, err
	}
	req, err := readRequest(d)
	if err != nil {
		return Request{}, err
	}
	if err := req.Check(); err != nil {
		return Request{}, err
	}
	return req, nil
}

// handupBody reads line's envelope (uisock.ParseEnvelope) and gives a
// decoder over its mosey_handup body. Any other type is
// uisock.ErrUnsupported, and a mosey_handup line over MaxHandupLine is
// uisock.ErrTooLong: hand-up keeps its own bound (ui.md §5.2).
func handupBody(line []byte) (*json.Decoder, error) {
	e, err := uisock.ParseEnvelope(line)
	switch {
	case err != nil:
		return nil, err
	case e.Type != TypeHandup:
		return nil, uisock.ErrUnsupported
	case len(line) > MaxHandupLine:
		return nil, fmt.Errorf("%w: %d bytes, over MaxHandupLine", uisock.ErrTooLong, len(line))
	}
	d := json.NewDecoder(bytes.NewReader(e.Body))
	d.UseNumber()
	return d, nil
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
				return Request{}, fmt.Errorf("%w: new is not true", uisock.ErrInvalid)
			}
			r.New = true
			continue
		default:
			return Request{}, fmt.Errorf("%w: an unknown member in %s", uisock.ErrInvalid, TypeHandup)
		}
		if *field, err = str(d); err != nil {
			return Request{}, err
		}
		// "" is not in any grammar, so an empty member is not "absent".
		if *field == "" {
			return Request{}, fmt.Errorf("%w: %s is empty", uisock.ErrInvalid, name)
		}
	}
	return r, delim(d, '}')
}

// key reads one member name of an object, refusing one already in seen.
func key(d *json.Decoder, seen map[string]bool) (string, error) {
	t, err := d.Token()
	name, ok := t.(string)
	if err != nil || !ok {
		return "", fmt.Errorf("%w: a member name", uisock.ErrInvalid)
	}
	if seen[name] {
		return "", fmt.Errorf("%w: a duplicate member", uisock.ErrInvalid)
	}
	seen[name] = true
	return name, nil
}

// str reads a value that must be a string.
func str(d *json.Decoder) (string, error) {
	t, err := d.Token()
	s, ok := t.(string)
	if err != nil || !ok {
		return "", fmt.Errorf("%w: a value that is not a string", uisock.ErrInvalid)
	}
	return s, nil
}

// delim reads one delimiter that must be want.
func delim(d *json.Decoder, want json.Delim) error {
	t, err := d.Token()
	if err != nil || t != want {
		return fmt.Errorf("%w: not an object", uisock.ErrInvalid)
	}
	return nil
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
	}{uisock.Version, nestAnswer{StateNest, reason}})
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
	}{uisock.Version, stateAnswer{state}})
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
	}{uisock.Version, exitAnswer{StateExit, status}})
}

// marshalLine writes v as one line, as jump.md §11.2 says the client
// writes it (uisock.MarshalLine), and refuses one over MaxHandupLine.
func marshalLine(v any) ([]byte, error) {
	b, err := uisock.MarshalLine(v)
	if err != nil {
		return nil, fmt.Errorf("handup: %w", err)
	}
	if len(b) > MaxHandupLine {
		return nil, fmt.Errorf("handup: %w: %d bytes, over MaxHandupLine", uisock.ErrTooLong, len(b))
	}
	return b, nil
}
