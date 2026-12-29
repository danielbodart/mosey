package statusmark

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/screen"
)

// Mark is what the bar shows for a window's program status: a mark and
// an app. The zero Mark shows nothing. The app can show with no mark: it
// stays while the program has any record, idle and seen ones too, as
// herdr keeps a program's name while the program runs (Dan, 2026-12-06).
type Mark struct {
	// State is the shown record's state, or 0 when the bar shows no mark.
	// An idle record shows no mark, so State is never StatusIdle.
	State screen.StatusState
	// Kind is what a blocked record waits for.
	Kind screen.StatusKind
	// Progress is 0 to 100 for a working or blocked record that says how
	// far it is, else screen.NoProgress. It is 0 when State is 0.
	Progress uint8
	// App is the shown record's app, or its nearest ancestor's, made
	// safe with App. It is there while any record is, also when State is
	// 0 (Watch.Mark).
	App string
}

// Shows says whether the bar draws a mark. The app does not count.
func (m Mark) Shows() bool { return m.State != 0 }

// Spins says whether the mark is the spinner: a working record that does
// not say how far it is.
func (m Mark) Spins() bool { return m.State == screen.StatusWorking && m.Progress > 100 }

// WantsAttention says whether the window asks the desktop for attention
// as the mark changes from before to m: the program now waits for the
// user, and the user does not look at the window (terminal.md §1.6, GO10).
// A mark that stays blocked asks once, not at each screen.
func (m Mark) WantsAttention(before Mark, focused bool) bool {
	return m.State == screen.StatusBlocked && before.State != screen.StatusBlocked && !focused
}

// HasProgress says whether the mark is a progress ring: a working record
// that says how far it is. A blocked record shows its "!" with or
// without a progress.
func (m Mark) HasProgress() bool { return m.State == screen.StatusWorking && m.Progress <= 100 }

// Label is mosey's own words for the mark, never the program's: the
// accessible label of the mark.
func (m Mark) Label() string {
	switch m.State {
	case screen.StatusWorking:
		return "Working"
	case screen.StatusBlocked:
		switch m.Kind {
		case screen.StatusPermission:
			return "Waiting for permission"
		case screen.StatusQuestion:
			return "Waiting for an answer"
		case screen.StatusAuth:
			return "Waiting for authentication"
		}
		return "Waiting"
	case screen.StatusError:
		return "Failed"
	case screen.StatusDone:
		return "Done"
	}
	return ""
}

// MaxApp is the most runes of the app that the bar shows: as many as
// mosey -list shows (internal/client, maxShownStatusApp).
const MaxApp = 16

// App is app made safe to draw: only the protocol's app grammar,
// [A-Za-z0-9_.+-], which the server already holds it to, and at most
// MaxApp runes, with "…" where it was cut. The bar applies the rule
// again because the far side sets the app (gui-and-platforms.md §3.8).
func App(app string) string {
	b := make([]byte, 0, min(len(app), MaxApp))
	for i := 0; i < len(app); i++ {
		if c := app[i]; appByte(c) {
			b = append(b, c)
		}
	}
	if len(b) <= MaxApp {
		return string(b)
	}
	return string(b[:MaxApp-1]) + "…"
}

// IsApp says whether s is a result of App: only the app grammar, at most
// MaxApp runes, and a "…" only at the end of an app that App cut. The bar
// checks the app with it again (titlebar.Bar).
func IsApp(s string) bool {
	body, cut := strings.CutSuffix(s, "…")
	if App(body) != body {
		return false
	}
	if cut {
		return utf8.RuneCountInString(body) == MaxApp-1
	}
	return len(body) <= MaxApp
}

func appByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '.' || c == '+' || c == '-'
}

// Watch is one window's memory of the done and error records that the
// user has seen. The zero Watch has seen none.
type Watch struct {
	seen []screen.StatusRecord
}

// Mark is the mark for records rs, a grid's Status, while the window has
// the focus or not. A done or error record that comes while the window
// has the focus, or that is there when it gets the focus, counts as seen
// and its mark shows no more. The next record by emu.Summary's rule shows
// in its place. A record is the same while every field is the same, so a
// new report of a seen record shows again only if it changes a field.
//
// The app is the shown record's. When that record has no app, or every
// record is seen, the app is that of the record that emu.Summary picks
// from all of rs. So the app stays while the program has a record, in
// every state, and goes only with the last record.
func (w *Watch) Mark(rs []screen.StatusRecord, focused bool) Mark {
	// Forget what is no longer there, so seen is never longer than rs,
	// which the grid holds to screen.MaxStatusRecords.
	w.seen = slices.DeleteFunc(w.seen, func(s screen.StatusRecord) bool { return !slices.Contains(rs, s) })
	if focused {
		for _, r := range rs {
			if event(r) && !slices.Contains(w.seen, r) {
				w.seen = append(w.seen, r)
			}
		}
	}
	var left []screen.StatusRecord
	for _, r := range rs {
		if !event(r) || !slices.Contains(w.seen, r) {
			left = append(left, r)
		}
	}
	r, ok := emu.Summary(left)
	app := r.App
	if app == "" {
		all, _ := emu.Summary(rs)
		app = all.App
	}
	m := Mark{App: App(app)}
	if !ok {
		return m
	}
	switch r.State {
	case screen.StatusWorking, screen.StatusBlocked, screen.StatusDone, screen.StatusError:
	default:
		return m
	}
	m.State, m.Progress = r.State, screen.NoProgress
	if r.State == screen.StatusBlocked {
		m.Kind = r.Kind
	}
	if (r.State == screen.StatusWorking || r.State == screen.StatusBlocked) && r.Progress <= 100 {
		m.Progress = r.Progress
	}
	return m
}

// event says whether r is done or error: the states that go once seen.
func event(r screen.StatusRecord) bool {
	return r.State == screen.StatusDone || r.State == screen.StatusError
}
