package consent

import (
	"fmt"
	"strings"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

const (
	// Group is the question's group (ui.md §7.4): in separate mode its
	// window has the app_id mosey.consent, for window manager rules.
	Group = "consent"
	// Yes and No are the actions of the two buttons.
	Yes = "yes"
	No  = "no"
)

// line is the question's createSurface with no data: the question's
// text, then No and Yes, in the order of GNOME's dialogs [D: Claude,
// 2026-12-16, Dan's standing call: the order that the desktop's own
// dialogs use]. The question defaults to yes [D: Dan, 2026-12-16, step
// 26 (9)]: Yes is the primary button, Enter answers Yes and Escape
// answers No, as in the desktop's own dialogs.
const line = `{"version":"1.0","createSurface":{"surfaceId":"consent",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"consent","mosey_label":"copy",` +
	`"mosey_keys":{"Enter":{"event":{"name":"yes"}},"Escape":{"event":{"name":"no"}}}}},` +
	`"components":[` +
	`{"id":"root","component":"Column","children":["question","buttons"]},` +
	`{"id":"question","component":"Text","text":{"@path":"/question"}},` +
	`{"id":"buttons","component":"Row","children":["no","yes"],"justify":"end"},` +
	`{"id":"no","component":"Button","child":"noLabel","action":{"event":{"name":"no"}}},` +
	`{"id":"noLabel","component":"Text","text":"No"},` +
	`{"id":"yes","component":"Button","child":"yesLabel","variant":"primary","action":{"event":{"name":"yes"}}},` +
	`{"id":"yesLabel","component":"Text","text":"Yes"}` +
	`],"dataModel":{"question":""}}}` + "\n"

// Text is the question as the surface shows it: the terminal's question
// (client.question) without its "mosey: " and its " [Y/n] ", which are
// for a terminal. Each fact of it stays: the host, the build, its size
// or its download, and where it goes.
func Text(question string) string {
	q := strings.TrimSpace(question)
	q = strings.TrimSpace(strings.TrimSuffix(q, "[Y/n]"))
	return strings.TrimPrefix(q, "mosey: ")
}

// Surface is the copy question as a surface with seq, from the machine
// here (its host name, for the hop chain).
func Surface(seq uint64, question, here string) (*a2ui.Surface, error) {
	return surface(line, "the copy question", seq, Text(question), here)
}

// grantLine is the UI grant's createSurface with no data (ui.md §3.4)
// [D: Dan, 2026-12-16, step 26 (3), (4)]: the question, then Refuse and
// Allow, for this connection only; there is no "always". The question
// defaults to Allow, as the copy question defaults to yes [D: Dan,
// 2026-12-17]: Allow is the primary button, Enter answers Allow and
// Escape answers Refuse. Dan: "if I mosey to a host I want it to work".
// The user focuses the window and presses Enter, two key presses, and
// that is enough: there is no click delay and no key-repeat guard. The
// keys of the selection (ui.md §12) still press the button that the
// user picks.
const grantLine = `{"version":"1.0","createSurface":{"surfaceId":"grant",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"consent","mosey_label":"windows",` +
	`"mosey_keys":{"Enter":{"event":{"name":"allow"}},"Escape":{"event":{"name":"refuse"}}}}},` +
	`"components":[` +
	`{"id":"root","component":"Column","children":["question","buttons"]},` +
	`{"id":"question","component":"Text","text":{"@path":"/question"}},` +
	`{"id":"buttons","component":"Row","children":["refuse","allow"],"justify":"end"},` +
	`{"id":"refuse","component":"Button","child":"refuseLabel","action":{"event":{"name":"refuse"}}},` +
	`{"id":"refuseLabel","component":"Text","text":"Refuse"},` +
	`{"id":"allow","component":"Button","child":"allowLabel","variant":"primary","action":{"event":{"name":"allow"}}},` +
	`{"id":"allowLabel","component":"Text","text":"Allow"}` +
	`],"dataModel":{"question":""}}}` + "\n"

// Allow and Refuse are the actions of the UI grant's two buttons.
const (
	Allow  = "allow"
	Refuse = "refuse"
)

// GrantText is the UI grant's question (ui.md §3.4): "blade wants to
// show a window.", or "work on blade wants to show a window." for a
// surface of the origin work (step 26 (6)). host is the destination as
// the user typed it, the client's own value. origin comes from the hop
// chain, so from the far side, and is cleaned as the frame cleans a hop
// name (titlebar.HopName); a name that cleans to nothing is
// frame.Unnamed.
func GrantText(host, origin string) string {
	if origin == "" {
		return host + " wants to show a window."
	}
	o := titlebar.HopName(origin)
	if o == "" {
		o = frame.Unnamed
	}
	return o + " on " + host + " wants to show a window."
}

// GrantSurface is the UI grant as a surface with seq, from the machine
// here.
func GrantSurface(seq uint64, host, origin, here string) (*a2ui.Surface, error) {
	return surface(grantLine, "the UI grant", seq, GrantText(host, origin), here)
}

// surface is the question of the template tmpl with the text q, as a
// local surface with seq from the machine here. what names it in errors.
func surface(tmpl, what string, seq uint64, q, here string) (*a2ui.Surface, error) {
	m, err := a2ui.CheckJSONLine([]byte(tmpl), a2ui.Remote)
	if err != nil {
		return nil, fmt.Errorf("%s breaks the catalog: %w", what, err)
	}
	s, err := a2ui.NewSurface(seq, m)
	if err != nil {
		return nil, fmt.Errorf("%s breaks the catalog: %w", what, err)
	}
	// The one hop is this machine, measured, as for the hosts list.
	if here == "" {
		here = frame.Unnamed
	}
	s.Hops = hop.Chain{{Role: hop.Host, Name: here}}
	if err := s.Hops.Check(); err != nil {
		return nil, fmt.Errorf("%s's hop: %w", what, err)
	}
	s.Data = a2ui.ObjectOf(a2ui.M("question", a2ui.StringValue(q)))
	// The text is added after the JSON check, so the whole surface goes
	// through the client's checks too.
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		return nil, fmt.Errorf("%s breaks the client's checks: %w", what, err)
	}
	return s, nil
}

// Answer is the line that a press on the copy question gives, as the
// user would type it on the terminal: "yes" for Yes, and "no" for No and
// for any other event. Only "yes" agrees (client.yes).
func Answer(ev a2ui.ActionEvent) string {
	if ev.Name == Yes {
		return "yes"
	}
	return "no"
}

// GrantAnswer is the answer that a press on the UI grant gives: Allow
// for Allow, and Refuse for Refuse and for any other event.
func GrantAnswer(ev a2ui.ActionEvent) string {
	if ev.Name == Allow {
		return Allow
	}
	return Refuse
}

// Question is one question that shows, the copy question or the UI
// grant: its surface, and its one answer. The first answer counts, and
// a later one is dropped, so a press that comes after the window's close
// changes nothing.
type Question struct {
	Surface *a2ui.Surface
	answer  chan string
	// of is the answer that a press gives (Answer, GrantAnswer), and no
	// the answer of a close or of the end of the process.
	of func(a2ui.ActionEvent) string
	no string
}

// New is the copy question q as a surface with seq, from the machine
// here.
func New(seq uint64, q, here string) (*Question, error) {
	s, err := Surface(seq, q, here)
	if err != nil {
		return nil, err
	}
	return &Question{Surface: s, answer: make(chan string, 1), of: Answer, no: "no"}, nil
}

// NewGrant is the UI grant for host and origin as a surface with seq,
// from the machine here.
func NewGrant(seq uint64, host, origin, here string) (*Question, error) {
	s, err := GrantSurface(seq, host, origin, here)
	if err != nil {
		return nil, err
	}
	return &Question{Surface: s, answer: make(chan string, 1), of: GrantAnswer, no: Refuse}, nil
}

// Press gives the answer of the press ev, if the question has none yet.
func (q *Question) Press(ev a2ui.ActionEvent) { q.Give(q.of(ev)) }

// No gives the answer of a close, if the question has none yet: no, or
// Refuse.
func (q *Question) No() { q.Give(q.no) }

// Give gives the answer a, if the question has none yet.
func (q *Question) Give(a string) {
	select {
	case q.answer <- a:
	default:
	}
}

// Wait waits for the answer. Nothing answers for the user: only Give
// does, from a press, a close or the end of the process.
func (q *Question) Wait() string { return <-q.answer }
