package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/passphrase"
	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The passphrase question (docs/spec/ui.md §7.5) [D: Dan, 2026-12-19]:
// mosey's own SSH asks for the passphrase of an encrypted key file. With
// a terminal on stdin, moseygui asks there, as mosey does. With none, as
// from a desktop, it shows the question as a local surface that it makes
// itself, as the copy question (consent.go). SSH_ASKPASS_REQUIRE prefer
// or force sends the prompt to the askpass program instead (app).

var _ app.Passphraser = (*window)(nil)

const (
	// passSeqTop is the first passphrase question's seq; each next one
	// has one less. They are below the copy questions' seqs, and
	// shownSurfaces shows no remote surface with one.
	passSeqTop = consentSeqBottom - 1
	// passSeqBottom is the lowest seq that a passphrase question can have.
	passSeqBottom = passSeqTop - passphrase.MaxSurfaces + 1
)

// Passphrase asks for a key file's passphrase (app.Passphraser): on the
// terminal when stdin is one, else on the passphrase question's surface.
// It shares the copy question's lock: one question shows at a time
// (ui.md §7.5). The caller zeroes the value; an empty one declines.
func (w *window) Passphrase(ctx context.Context, prompt string) ([]byte, error) {
	askMu.Lock()
	defer askMu.Unlock()
	if w.stdinTerminal {
		return client.TTYPassphrase(ctx, prompt)
	}
	w.mu.Lock()
	switch {
	case w.ui.asksEnded:
		w.mu.Unlock()
		return nil, errors.New("moseygui is closing")
	case w.ui.faces == nil:
		// Only after a window opens can a surface show (syncWindows).
		w.mu.Unlock()
		return nil, errors.New("no window is open to ask in")
	case w.ui.passes >= passphrase.MaxSurfaces:
		w.mu.Unlock()
		return nil, fmt.Errorf("moseygui has asked for %d passphrases; start it again to ask again", passphrase.MaxSurfaces)
	}
	seq := passSeqTop - uint64(w.ui.passes)
	q, err := passphrase.New(seq, prompt, w.host.Name)
	if err != nil {
		w.mu.Unlock()
		return nil, err
	}
	w.ui.passes++
	w.ui.pass = q
	wins := w.syncWindows()
	w.mu.Unlock()
	keylogf("passphrase shown id=%d", seq)
	w.invalidateAll(wins)
	v, err := q.Wait(ctx)
	w.mu.Lock()
	if w.ui.pass == q {
		w.ui.pass = nil
	}
	wins = w.syncWindows()
	w.mu.Unlock()
	// Whether a value came, never the value or its length (ui.md §5.6).
	keylogf("passphrase answer id=%d given=%t", seq, len(v) > 0)
	w.invalidateAll(wins)
	return v, err
}

// passQuestion is the passphrase question with seq, or nil.
func (w *window) passQuestion(seq uint64) *passphrase.Question {
	if seq < passSeqBottom || seq > passSeqTop {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if q := w.ui.pass; q != nil && q.Seq() == seq {
		return q
	}
	return nil
}

// pressPassphrase does the press ev on the passphrase question with seq,
// and says whether seq is a passphrase question's. A press of Show draws
// the question again, with Hide.
func (w *window) pressPassphrase(seq uint64, ev a2ui.ActionEvent) bool {
	if seq < passSeqBottom || seq > passSeqTop {
		return false
	}
	q := w.passQuestion(seq)
	if q == nil {
		return true
	}
	if q.Press(ev) {
		w.mu.Lock()
		wins := w.syncWindows()
		w.mu.Unlock()
		w.invalidateAll(wins)
	}
	return true
}

// withEntry runs f with the value of the SecretField key of the surface
// seq, in the window whose widgets are d: the passphrase question's own
// field, or one that the window keeps for a remote surface while it
// shows. f must not keep the entry.
func (w *window) withEntry(d *uiWidgets, seq, key uint64, f func(e *secret.Entry)) {
	if q := w.passQuestion(seq); q != nil {
		q.Edit(f)
		return
	}
	k := nodeKey{seq, key}
	e, ok := d.secrets[k]
	if !ok {
		e = secret.New()
		d.secrets[k] = e
	}
	d.used[k] = true
	f(e)
}

// selectedField is the SecretField that the keys type into in the
// focused surface s of the window d, or nil: the selection is on it
// (ui.md §5.6, §12).
func (d *uiWidgets) selectedField(s *a2ui.Surface) *uiview.Node {
	if s == nil {
		return nil
	}
	parts := d.parts(s.Seq)
	pi, ri, ok := uiview.Find(parts, d.sel[s.Seq])
	if !ok {
		return nil
	}
	if n := parts[pi].Rows[ri].Button; n.Type == "SecretField" {
		return n
	}
	return nil
}

// fieldText types text into the selected SecretField of the focused
// surface of the window d, and says whether there is one. Text that the
// field refuses is dropped (secret.Entry.Insert). The text is not
// logged.
func (w *window) fieldText(d *uiWidgets, text string) bool {
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	w.withEntry(d, s.Seq, n.Key, func(e *secret.Entry) {
		if !e.Insert(text) {
			uilogf("surface field id=%d: text refused", s.Seq)
		}
	})
	return true
}

// fieldPaste puts the clipboard's text b in the selected SecretField of
// the focused surface of d, and says whether there is one. It zeroes b.
func (w *window) fieldPaste(d *uiWidgets, b []byte) bool {
	defer clear(b)
	s := w.focusedSurface(d)
	n := d.selectedField(s)
	if n == nil {
		return false
	}
	w.withEntry(d, s.Seq, n.Key, func(e *secret.Entry) {
		if !e.InsertBytes(b) {
			uilogf("surface field id=%d: paste refused", s.Seq)
		}
	})
	keylogf("surface field id=%d paste", s.Seq)
	return true
}

// fieldKey does the field's own key k when the selected SecretField of
// the focused surface s takes it, and says so: Backspace removes the
// last character. Copy and cut take nothing from a field: their keys
// reach no field (ui.md §5.6 rule 4).
func (w *window) fieldKey(d *uiWidgets, s *a2ui.Surface, k string) bool {
	n := d.selectedField(s)
	if n == nil || k != "Backspace" {
		return false
	}
	w.withEntry(d, s.Seq, n.Key, func(e *secret.Entry) { e.Backspace() })
	return true
}

// focusedSurface is the surface with the focus in the window d, as the
// last frame drew it, or nil.
func (w *window) focusedSurface(d *uiWidgets) *a2ui.Surface {
	seq := d.focus.At()
	if seq == uilayout.NoSurface {
		return nil
	}
	return d.drawnSurface(seq)
}

// pressField sends the action of the SecretField n of the surface seq,
// from Enter in it, with its value (ui.md §5.6): to the passphrase
// question, which takes its own field's value, or to the remote
// surface's owner, with the value taken from the field.
func (w *window) pressField(d *uiWidgets, seq uint64, n *uiview.Node, how string) {
	ev := n.Action
	if w.passQuestion(seq) == nil {
		w.withEntry(d, seq, n.Key, func(e *secret.Entry) { ev.Secret = a2ui.Secret(e.Take()) })
	}
	w.act(seq, ev, n.ID, how)
}

// wipeFields zeroes and drops the fields that this frame did not draw:
// their surface went (ui.md §5.6 rule 2).
func (d *uiWidgets) wipeFields() {
	for k, e := range d.secrets {
		if !d.used[k] {
			e.Wipe()
			delete(d.secrets, k)
		}
	}
}
