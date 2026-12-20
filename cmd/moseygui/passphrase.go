package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/passphrase"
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
// and says whether seq is a passphrase question's. OK gives the value in
// ev's context; the caller zeroes ev (act).
func (w *window) pressPassphrase(seq uint64, ev a2ui.ActionEvent) bool {
	if seq < passSeqBottom || seq > passSeqTop {
		return false
	}
	if q := w.passQuestion(seq); q != nil {
		q.Press(ev)
	}
	return true
}
