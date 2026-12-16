package main

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/consent"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The copy question (docs/spec/ui.md §7.4) [D: Dan, 2026-12-16, option
// A]: D7's question, before mosey is copied to a host for the first
// time. With a terminal on stdin, moseygui asks there, as mosey does.
// With none, as from a desktop, it shows the question as a local
// surface that it makes itself, in the group consent, with No and Yes.
// The UI grant of MoseyForwardUI ask (ui.md §3.4) is the same kind of
// local question, with Refuse and Allow, and shares its seqs and its
// lock.

var (
	_ app.Asker      = (*window)(nil)
	_ client.UIAsker = (*window)(nil)
)

const (
	// maxQuestions is how many copy questions one moseygui shows in its
	// life, each with a seq of its own [D: Claude, 2026-12-16, Dan's
	// standing call: a new question is a new surface, so its click delay
	// starts again; far more first copies than one window makes].
	maxQuestions = 64
	// consentSeqTop is the first question's seq; each next one has one
	// less. They are below the sessions lists' seqs, which proto never
	// reaches either, and shownSurfaces shows no remote surface with one.
	consentSeqTop = sessionsSeqBottom - 1
	// consentSeqBottom is the lowest seq that a question can have.
	consentSeqBottom = consentSeqTop - maxQuestions + 1
)

// askMu lets one question at a time show: sessions lists that open at
// once ask one after the other, so their questions and answers do not
// mix (bootstrap.md §4.7.5) [D: Dan, 2026-12-14].
var askMu sync.Mutex

// Ask puts D7's question (app.Asker): on stderr, with the answer from
// stdin, when stdin is a terminal; else as the copy question's surface.
// Its answer is the line that the user would type, so the client records
// a yes in the same place, with the same code.
func (w *window) Ask(q string) (string, error) {
	askMu.Lock()
	defer askMu.Unlock()
	if w.stdinTerminal {
		return client.AskLine(os.Stdin, os.Stderr)(q)
	}
	return w.askOnSurface(func(seq uint64) (*consent.Question, error) { return consent.New(seq, q, w.host.Name) })
}

// AskUI is the UI grant of MoseyForwardUI ask (client.UIAsker, ui.md
// §3.4): "HOST wants to show a window", with Refuse and Allow, for this
// connection only. It is moseygui's own local question, as the copy
// question is: galley's services API asks it when galley is there,
// which needs a change in galley first (the plan's step 26) [D: Dan,
// 2026-12-16, step 26 (4)]. It always shows on a surface: the session's
// window is open when a host first tries to show one, and the question
// is about that window [D: Claude, 2026-12-16]. Anything but a press on
// Allow refuses.
func (w *window) AskUI(host, origin string) bool {
	askMu.Lock()
	defer askMu.Unlock()
	a, err := w.askOnSurface(func(seq uint64) (*consent.Question, error) {
		return consent.NewGrant(seq, host, origin, w.host.Name)
	})
	if err != nil {
		uilogf("the UI grant for %s is refused: %v", host, err)
		return false
	}
	return a == consent.Allow
}

// askOnSurface shows the question that newQuestion gives as a surface, and
// waits for its answer: a press on one of its buttons or a key of its
// own, the close of its window (no), or the end of the window's lists
// (no). There is no time limit.
func (w *window) askOnSurface(newQuestion func(seq uint64) (*consent.Question, error)) (string, error) {
	w.mu.Lock()
	switch {
	case w.ui.asksEnded:
		w.mu.Unlock()
		return "", errors.New("moseygui is closing")
	case w.ui.faces == nil:
		// Only after a window opens can a surface show (syncWindows).
		w.mu.Unlock()
		return "", errors.New("no window is open to ask in")
	case w.ui.questions >= maxQuestions:
		w.mu.Unlock()
		return "", fmt.Errorf("moseygui has asked %d times; start it again to ask again", maxQuestions)
	}
	seq := consentSeqTop - uint64(w.ui.questions)
	c, err := newQuestion(seq)
	if err != nil {
		w.mu.Unlock()
		return "", err
	}
	w.ui.questions++
	w.ui.consent = c
	wins := w.syncWindows()
	w.mu.Unlock()
	keylogf("consent shown id=%d", seq)
	w.invalidateAll(wins)
	a := c.Wait()
	w.mu.Lock()
	if w.ui.consent == c {
		w.ui.consent = nil
	}
	wins = w.syncWindows()
	w.mu.Unlock()
	keylogf("consent answer id=%d answer=%s", seq, a)
	w.invalidateAll(wins)
	return a, nil
}

// answerConsent gives the question with seq the answer of ev, or of a
// close when ev is nil, and says whether seq is the question's. A second
// answer is dropped: the first one counts. The caller holds w.mu.
func (w *window) answerConsent(seq uint64, ev *a2ui.ActionEvent) bool {
	c := w.ui.consent
	if c == nil || c.Surface.Seq != seq {
		return seq >= consentSeqBottom && seq <= consentSeqTop
	}
	if ev == nil {
		c.No()
	} else {
		c.Press(*ev)
	}
	return true
}

// pressConsent answers the question with a press on it, and says
// whether seq is the question's.
func (w *window) pressConsent(seq uint64, ev a2ui.ActionEvent) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.answerConsent(seq, &ev)
}

// endQuestions answers no to the question that shows, and to each one
// after it: the window's lists are ending (closeLists).
func (w *window) endQuestions() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ui.asksEnded = true
	if c := w.ui.consent; c != nil {
		c.No()
	}
}

// consentSurface is the copy question's surface, or nil. The caller
// holds w.mu.
func (w *window) consentSurface() *a2ui.Surface {
	if c := w.ui.consent; c != nil {
		return c.Surface
	}
	return nil
}
