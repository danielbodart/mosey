package passphrase

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

const (
	// Group and Label are the question's group and label (ui.md §7.5):
	// in separate mode its window has the app_id mosey.consent.
	Group = "consent"
	Label = "passphrase"
	// The actions: OK and Enter give the value, Cancel and Escape
	// decline, Show shows or hides the value.
	OK     = "ok"
	Cancel = "cancel"
	Show   = "show"
	// Field is the SecretField's component id.
	Field = "field"
	// MaxSurfaces is how many passphrase questions one moseygui shows in
	// its life, each with a seq of its own [D: Claude, 2026-12-19: 64 keys
	// with 3 tries each; a seq is never given twice].
	MaxSurfaces = 192
)

// line is the question's createSurface with no data: the prompt, the
// field, then Cancel, Show and OK, in the order of GNOME's dialogs, as
// the copy question's buttons are (internal/gui/consent). Enter gives
// the value and Escape declines, as in the desktop's own dialogs.
const line = `{"version":"1.0","createSurface":{"surfaceId":"passphrase",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"consent","mosey_label":"passphrase",` +
	`"mosey_keys":{"Enter":{"event":{"name":"ok"}},"Escape":{"event":{"name":"cancel"}}}}},` +
	`"components":[` +
	`{"id":"root","component":"Column","children":["prompt","field","buttons"]},` +
	`{"id":"prompt","component":"Text","text":{"@path":"/prompt"}},` +
	`{"id":"field","component":"SecretField","label":"Passphrase","action":{"event":{"name":"ok"}}},` +
	`{"id":"buttons","component":"Row","children":["cancel","show","ok"],"justify":"end"},` +
	`{"id":"cancel","component":"Button","child":"cancelLabel","action":{"event":{"name":"cancel"}}},` +
	`{"id":"cancelLabel","component":"Text","text":"Cancel"},` +
	`{"id":"show","component":"Button","child":"showLabel","action":{"event":{"name":"show"}}},` +
	`{"id":"showLabel","component":"Text","text":{"@path":"/show"}},` +
	`{"id":"ok","component":"Button","child":"okLabel","variant":"primary","action":{"event":{"name":"ok"}}},` +
	`{"id":"okLabel","component":"Text","text":"OK"}` +
	`],"dataModel":{"prompt":"","show":"Show"}}}` + "\n"

// Text is the prompt as the surface shows it: without the end that is
// for a terminal, ": ".
func Text(prompt string) string {
	return strings.TrimSuffix(strings.TrimSpace(prompt), ":")
}

// Question is one try of the passphrase question: its surface, its field,
// and its one answer. The first answer counts, and a later one is
// dropped, so a press after the window's close changes nothing.
//
// Its methods may be called from any goroutine: the window's event loops
// edit the field, the login waits, and the end of the lists declines.
type Question struct {
	prompt string
	answer chan []byte

	mu      sync.Mutex
	surface *a2ui.Surface
	entry   *secret.Entry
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
	s.Data = data(Text(prompt), false)
	// The text is added after the JSON check, so the whole surface goes
	// through the client's checks too.
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		return nil, fmt.Errorf("the passphrase question breaks the client's checks: %w", err)
	}
	return &Question{prompt: Text(prompt), surface: s, entry: secret.New(), answer: make(chan []byte, 1)}, nil
}

func data(prompt string, shown bool) a2ui.Value {
	label := "Show"
	if shown {
		label = "Hide"
	}
	return a2ui.ObjectOf(a2ui.M("prompt", a2ui.StringValue(prompt)), a2ui.M("show", a2ui.StringValue(label)))
}

// Surface is the question's surface as it shows now: Show becomes Hide
// while the value shows. A surface does not change once made (ui.md
// §4.4), so Show makes a new one.
func (q *Question) Surface() *a2ui.Surface {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.surface
}

// Seq is the surface's seq, which Show does not change.
func (q *Question) Seq() uint64 { return q.Surface().Seq }

// Edit runs f with the field's value, which the renderer edits and
// draws. f must not keep e.
func (q *Question) Edit(f func(e *secret.Entry)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	f(q.entry)
}

// Press does what the press ev on the question does, and says whether
// the surface changed. ev carries no value: the field's own action is a
// press of OK, with the value from Entry.
func (q *Question) Press(ev a2ui.ActionEvent) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch ev.Name {
	case OK:
		q.give(q.entry.Take())
	case Show:
		q.entry.Reveal(!q.entry.Shown())
		s := *q.surface
		s.Data = data(q.prompt, q.entry.Shown())
		q.surface = &s
		return true
	default:
		q.give([]byte{})
	}
	return false
}

// Decline gives the answer of Cancel, Escape, a close of the window or
// the end of its lists, if the question has none yet: an empty value,
// which declines the key (ssh.md §4.3.1).
func (q *Question) Decline() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.give([]byte{})
}

// give gives v, if the question has no answer yet, and zeroes the field
// (ui.md §7.5). A second answer is zeroed and dropped. q.mu is held.
func (q *Question) give(v []byte) {
	q.entry.Wipe()
	select {
	case q.answer <- v:
	default:
		clear(v)
	}
}

// Wait waits for the answer, or for ctx. The caller owns the value and
// zeroes it. Nothing answers for the user: only a press, a close, the end
// of the window's lists, or ctx.
func (q *Question) Wait(ctx context.Context) ([]byte, error) {
	select {
	case v := <-q.answer:
		return v, nil
	case <-ctx.Done():
		q.Decline()
		clear(<-q.answer)
		return nil, ctx.Err()
	}
}
