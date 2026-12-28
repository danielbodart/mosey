package passphrase

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

const (
	// Group and Label are the question's group and label (ui.md §7.5):
	// in separate mode its window has the app_id mosey.consent.
	Group = "consent"
	Label = "passphrase"
	// The actions: OK and Enter give the value, Cancel and Escape
	// decline.
	OK     = "ok"
	Cancel = "cancel"
	// Member is the member of OK's context, and of the data model, that
	// holds the value.
	Member = "passphrase"
	// MaxSurfaces is how many passphrase questions one moseygui shows in
	// its life, each with a seq of its own [D: Claude, 2026-12-19: 64 keys
	// with 3 tries each; a seq is never given twice].
	MaxSurfaces = 192
)

// line is the question's createSurface with no prompt: the prompt, the
// obscured field, then Cancel and OK, in the order of GNOME's dialogs, as
// the copy question's buttons are (internal/gui/consent). OK and Enter
// bind the field's path in their context, so they give the value; Escape
// declines, as in the desktop's own dialogs.
// The default of align is stretch (B32), so the Column sets start and
// the Row center: the alignments of before B32, which keep the look.
const line = `{"version":"1.0","createSurface":{"surfaceId":"passphrase",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"consent","mosey_label":"passphrase",` +
	`"mosey_keys":{"Enter":{"event":{"name":"ok","context":{"passphrase":{"@path":"/passphrase"}}}},` +
	`"Escape":{"event":{"name":"cancel"}}}}},` +
	`"components":[` +
	`{"id":"root","component":"Column","children":["prompt","field","buttons"],"align":"start"},` +
	`{"id":"prompt","component":"Text","text":{"@path":"/prompt"}},` +
	`{"id":"field","component":"TextField","label":"Passphrase","value":{"@path":"/passphrase"},"variant":"obscured"},` +
	`{"id":"buttons","component":"Row","children":["cancel","ok"],"justify":"end","align":"center"},` +
	`{"id":"cancel","component":"Button","child":"cancelLabel","action":{"event":{"name":"cancel"}}},` +
	`{"id":"cancelLabel","component":"Text","text":"Cancel"},` +
	`{"id":"ok","component":"Button","child":"okLabel","variant":"primary",` +
	`"action":{"event":{"name":"ok","context":{"passphrase":{"@path":"/passphrase"}}}}},` +
	`{"id":"okLabel","component":"Text","text":"OK"}` +
	`],"dataModel":{"passphrase":"","prompt":""}}}` + "\n"

// Text is the prompt as the surface shows it: without the end that is
// for a terminal, ": ".
func Text(prompt string) string {
	return strings.TrimSuffix(strings.TrimSpace(prompt), ":")
}

// Question is one try of the passphrase question: its surface and its
// one answer. The first answer counts, and a later one is dropped, so a
// press after the window's close changes nothing.
//
// Its methods may be called from any goroutine: the window's event loops
// press, the login waits, and the end of the lists declines.
type Question struct {
	surface *a2ui.Surface
	answer  chan []byte
	// mu guards ended: Wait has ended, so an answer now has no reader,
	// and give zeroes it at once (ui.md §5.6).
	mu    sync.Mutex
	ended bool
}

// New is the question for prompt as a local surface with seq, from the
// machine here.
func New(seq uint64, prompt, here string) (*Question, error) {
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		return nil, fmt.Errorf("the passphrase question breaks the catalog: %w", err)
	}
	s, err := a2ui.NewSurface(seq, m)
	if err != nil {
		return nil, fmt.Errorf("the passphrase question breaks the catalog: %w", err)
	}
	// The one hop is this machine, measured, as for the hosts list.
	if here == "" {
		here = frame.Unnamed
	}
	s.Hops = hop.Chain{{Role: hop.Host, Name: here}}
	if err := s.Hops.Check(); err != nil {
		return nil, fmt.Errorf("the passphrase question's hop: %w", err)
	}
	s.Data = a2ui.ObjectOf(a2ui.M(Member, a2ui.StringValue("")), a2ui.M("prompt", a2ui.StringValue(markdown.Escape(Text(prompt)))))
	// The text is added after the JSON check, so the whole surface goes
	// through the client's checks too.
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		return nil, fmt.Errorf("the passphrase question breaks the client's checks: %w", err)
	}
	return &Question{surface: s, answer: make(chan []byte, 1)}, nil
}

// Surface is the question's surface. It does not change: the field's
// text is in the renderer's copy of the data model, and the eye that
// shows it is the renderer's own (ui.md §5.6).
func (q *Question) Surface() *a2ui.Surface { return q.surface }

// Seq is the surface's seq.
func (q *Question) Seq() uint64 { return q.surface.Seq }

// Press does what the press ev on the question does: OK gives the value
// in its context, as a copy that the waiting login owns and zeroes; any
// other action declines. The caller zeroes ev (ui.md §5.6). A value that
// is not a string, or none, is empty, which declines.
func (q *Question) Press(ev a2ui.ActionEvent) {
	if ev.Name != OK {
		q.Decline()
		return
	}
	v := []byte{}
	for _, m := range ev.Context.O {
		if m.K == Member && m.V.Kind == a2ui.String {
			v = []byte(m.V.S)
		}
	}
	q.give(v)
}

// Decline gives the answer of Cancel, Escape, a close of the window or
// the end of its lists, if the question has none yet: an empty value,
// which declines the key (ssh.md §4.3.1).
func (q *Question) Decline() { q.give([]byte{}) }

// give gives v, if the question has no answer yet and Wait has not
// ended. Any other answer is zeroed and dropped.
func (q *Question) give(v []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ended {
		clear(v)
		return
	}
	select {
	case q.answer <- v:
	default:
		clear(v)
	}
}

// end marks the end of Wait, and gives the answer that came, or nil.
// Each answer after it is zeroed at once (give).
func (q *Question) end() []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ended = true
	select {
	case v := <-q.answer:
		return v
	default:
		return nil
	}
}

// Wait waits for the answer, or for ctx. The caller owns the value and
// zeroes it. Nothing answers for the user: only a press, a close, the end
// of the window's lists, or ctx.
func (q *Question) Wait(ctx context.Context) ([]byte, error) {
	select {
	case v := <-q.answer:
		// A press that came after the answer and before end is
		// dropped too.
		clear(q.end())
		return v, nil
	case <-ctx.Done():
		clear(q.end())
		return nil, ctx.Err()
	}
}
