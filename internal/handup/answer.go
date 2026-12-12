package handup

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/danielbodart/mosey/internal/uisock"
)

// The reasons the command itself gives for running nested (jump.md §15).
// proto's and the client's come in a nest answer.
const (
	// ReasonSocket is a session socket that cannot be reached, or that
	// closes, or answers with a line that is not an answer, before it
	// answers (§12.1).
	ReasonSocket = "socket"
	// ReasonOption is a command with a flag or an option that hand-up
	// does not carry (§12.1).
	ReasonOption = "option"
)

// Answer is one of proto's answer lines to a request, as the command on A
// reads it (jump.md §12.1).
type Answer struct {
	// State is StateStarted, StateNest, StateExit or StateGone.
	State string
	// Reason is why, for StateNest: a reason in §15's grammar. It is ""
	// for any other state.
	Reason string
	// Status is B's exit status, for StateExit. It is 0 for any other
	// state.
	Status uint8
}

// ParseAnswer reads one line, its LF included, as proto's answer to a
// request (jump.md §12.1). It refuses with uisock.ErrTooLong a line over
// MaxHandupLine; with uisock.ErrUnsupported a valid line of another
// type, such as A2UI's error; and with uisock.ErrInvalid anything else
// that is not exactly an answer: the envelope of ParseLine, a duplicate
// or an unknown member, a state that is not one of the four, a nest with
// no reason or one outside §15's grammar, or an exit whose status is not
// an integer 0..255. Every member of a mosey message is critical
// (§11.2), so a member that this build does not know is refused, not
// skipped. It never changes line.
func ParseAnswer(line []byte) (Answer, error) {
	d, err := handupBody(line)
	if err != nil {
		return Answer{}, err
	}
	a, err := readAnswer(d)
	if err != nil {
		return Answer{}, err
	}
	return a, nil
}

// readAnswer reads mosey_handup's object in an answer, and checks that
// its members are exactly those of its state.
func readAnswer(d *json.Decoder) (Answer, error) {
	if err := delim(d, '{'); err != nil {
		return Answer{}, err
	}
	var a Answer
	seen := map[string]bool{}
	for d.More() {
		name, err := key(d, seen)
		if err != nil {
			return Answer{}, err
		}
		switch name {
		case "state":
			if a.State, err = str(d); err != nil {
				return Answer{}, err
			}
		case "reason":
			if a.Reason, err = str(d); err != nil {
				return Answer{}, err
			}
		case "status":
			t, err := d.Token()
			n, ok := t.(json.Number)
			if err != nil || !ok {
				return Answer{}, fmt.Errorf("%w: a status that is not a number", uisock.ErrInvalid)
			}
			// ParseUint takes only digits: no sign, fraction or
			// exponent, and JSON has no leading zeros.
			s, err := strconv.ParseUint(n.String(), 10, 8)
			if err != nil {
				return Answer{}, fmt.Errorf("%w: a status that is not 0..255", uisock.ErrInvalid)
			}
			a.Status = uint8(s)
		default:
			return Answer{}, fmt.Errorf("%w: an unknown member in %s", uisock.ErrInvalid, TypeHandup)
		}
	}
	if err := delim(d, '}'); err != nil {
		return Answer{}, err
	}
	switch a.State {
	case StateStarted, StateGone:
		if seen["reason"] || seen["status"] {
			return Answer{}, fmt.Errorf("%w: a member that %s does not take", uisock.ErrInvalid, a.State)
		}
	case StateNest:
		if seen["status"] || !validReason(a.Reason) {
			return Answer{}, fmt.Errorf("%w: a nest without a valid reason", uisock.ErrInvalid)
		}
	case StateExit:
		if seen["reason"] || !seen["status"] {
			return Answer{}, fmt.Errorf("%w: an exit without a status", uisock.ErrInvalid)
		}
	default:
		return Answer{}, fmt.Errorf("%w: the state", uisock.ErrInvalid)
	}
	return a, nil
}

// MarshalAnswer is a's line in the canonical form, its LF included, as
// proto writes it. It refuses an answer that ParseAnswer would refuse.
func MarshalAnswer(a Answer) ([]byte, error) {
	switch {
	case a.State == StateNest && a.Status == 0:
		return MarshalNest(a.Reason)
	case a.Reason != "":
	case a.State == StateStarted && a.Status == 0:
		return MarshalStarted()
	case a.State == StateGone && a.Status == 0:
		return MarshalGone()
	case a.State == StateExit:
		return MarshalExit(a.Status)
	}
	return nil, fmt.Errorf("handup: the answer %+v", a)
}
