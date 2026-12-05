package statusmark

import (
	"slices"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/screen"
)

// Mark is what the bar shows for a window's program status. The zero
// Mark shows nothing.
type Mark struct {
	// State is the shown record's state, or 0 when the bar shows no mark.
	// An idle record shows no mark, so State is never StatusIdle.
	State screen.StatusState
	// Kind is what a blocked record waits for.
	Kind screen.StatusKind
	// Progress is 0 to 100 for a working or blocked record that says how
	// far it is, else screen.NoProgress.
	Progress uint8
	// App is the record's app, or its nearest ancestor's, made safe with
	// App.
	App string
	// record is the record the mark is for, so that a new report is a new
	// mark even when it looks the same (Notifier).
	record screen.StatusRecord
}

// Shows says whether the bar draws a mark.
func (m Mark) Shows() bool { return m.State != 0 }

// Spins says whether the mark is the spinner: a working record that does
// not say how far it is.
func (m Mark) Spins() bool { return m.State == screen.StatusWorking && m.Progress > 100 }

// HasProgress says whether the mark is a progress ring: a working record
// that says how far it is. A blocked record shows its "!" with or
// without a progress.
func (m Mark) HasProgress() bool { return m.State == screen.StatusWorking && m.Progress <= 100 }

// Label is mosey's own words for the mark, never the program's: the
// accessible label of the mark, and a notification's summary.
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

// Prefix is the window title's prefix for the mark: only for blocked,
// error and done, so the taskbar and Alt+Tab show a window that wants
// the user. working and progress change often, and the title would change
// with them, so they get none.
func (m Mark) Prefix() string {
	switch m.State {
	case screen.StatusBlocked:
		return "! "
	case screen.StatusError:
		return "× "
	case screen.StatusDone:
		return "• "
	}
	return ""
}

// Attention says whether the mark asks for the user: blocked, error and
// done. A window without the focus tells the desktop of these (Notifier).
func (m Mark) Attention() bool { return m.Prefix() != "" }

// MaxApp is the most runes of the app that the bar shows: as many as
// mosey -list shows (internal/client, maxShownStatusApp).
const MaxApp = 16

// App is app made safe to draw: only the protocol's app grammar,
// [A-Za-z0-9_.+-], which the server already holds it to, and at most
// MaxApp runes, with "…" where it was cut. The bar applies the rule
// again because the far side sets the app (§3.8).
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
// and shows no more. The next record by emu.Summary's rule shows in its
// place. A record is the same while every field is the same, so a new
// report of a seen record shows again only if it changes a field.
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
	if !ok {
		return Mark{}
	}
	switch r.State {
	case screen.StatusWorking, screen.StatusBlocked, screen.StatusDone, screen.StatusError:
	default:
		return Mark{}
	}
	m := Mark{State: r.State, Progress: screen.NoProgress, App: App(r.App), record: r}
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
