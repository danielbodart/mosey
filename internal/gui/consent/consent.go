package consent

import (
	"fmt"
	"strings"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/markdown"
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
// The default of align is stretch (B32), so the Column sets start and
// the Row center: the alignments of before B32, which keep the look.
const line = `{"version":"1.0","createSurface":{"surfaceId":"consent",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"consent","mosey_label":"copy",` +
	`"mosey_keys":{"Enter":{"event":{"name":"yes"}},"Escape":{"event":{"name":"no"}}}}},` +
	`"components":[` +
	`{"id":"root","component":"Column","children":["question","buttons"],"align":"start"},` +
	`{"id":"question","component":"Text","text":{"@path":"/question"}},` +
	`{"id":"buttons","component":"Row","children":["no","yes"],"justify":"end","align":"center"},` +
	`{"id":"no","component":"Button","child":"noLabel","action":{"event":{"name":"no"}}},` +
	`{"id":"noLabel","component":"Text","text":"No"},` +
	`{"id":"yes","component":"Button","child":"yesLabel","variant":"primary","action":{"event":{"name":"yes"}}},` +
	`{"id":"yesLabel","component":"Text","text":"Yes"}` +
	`],"dataModel":{"question":""}}}` + "\n"

// askLine is the ask question of AddKeysToAgent (ui.md §7.5, ssh.md
// §4.3.3): the copy question's surface, but it defaults to no, as ssh's
// own question does [D: Dan, 2026-12-19]. No is the primary button, and
// Enter and Escape answer No.
var askLine = strings.NewReplacer(
	`"mosey_label":"copy"`, `"mosey_label":"agent"`,
	`"Enter":{"event":{"name":"yes"}}`, `"Enter":{"event":{"name":"no"}}`,
	`{"id":"no","component":"Button","child":"noLabel",`, `{"id":"no","component":"Button","child":"noLabel","variant":"primary",`,
	`{"id":"yes","component":"Button","child":"yesLabel","variant":"primary",`, `{"id":"yes","component":"Button","child":"yesLabel",`,
).Replace(line)

// DefaultNo says whether the terminal's question q defaults to no: it
// ends in [y/N], as AddKeysToAgent's ask question does (app.addKeyAsk).
func DefaultNo(q string) bool { return strings.HasSuffix(strings.TrimSpace(q), "[y/N]") }

// Text is the question as the surface shows it: the terminal's question
// (client.question) without its "mosey: " and its " [Y/n] ", which are
// for a terminal. Each fact of it stays: the host, the build, its size
// or its download, and where it goes.
func Text(question string) string {
	q := strings.TrimSpace(question)
	q = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(q, "[Y/n]"), "[y/N]"))
	return strings.TrimPrefix(q, "mosey: ")
}

// Surface is the copy question as a surface with seq, from the machine
// here (its host name, for the hop chain). A question that ends in [y/N]
// is the ask question, which defaults to no (askLine).
func Surface(seq uint64, question, here string) (*a2ui.Surface, error) {
	if DefaultNo(question) {
		return surface(askLine, "the ask question", seq, Text(question), here)
	}
	return surface(line, "the copy question", seq, Text(question), here)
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
	// A Text reads Markdown (B12). The question is a fact, so it is
	// escaped: it shows exactly, marks and all.
	s.Data = a2ui.ObjectOf(a2ui.M("question", a2ui.StringValue(markdown.Escape(q))))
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

// Question is the copy question that shows: its surface, and its one
// answer. The first answer counts, and a later one is dropped, so a
// press that comes after the window's close changes nothing.
type Question struct {
	Surface *a2ui.Surface
	answer  chan string
}

// New is the copy question q as a surface with seq, from the machine
// here.
func New(seq uint64, q, here string) (*Question, error) {
	s, err := Surface(seq, q, here)
	if err != nil {
		return nil, err
	}
	return &Question{Surface: s, answer: make(chan string, 1)}, nil
}

// Press gives the answer of the press ev, if the question has none yet.
func (q *Question) Press(ev a2ui.ActionEvent) { q.Give(Answer(ev)) }

// No gives the answer of a close, if the question has none yet: no.
func (q *Question) No() { q.Give("no") }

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
