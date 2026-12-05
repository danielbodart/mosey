package statusmark

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/screen"
)

// RateLimit is the least time between two notifications of one window
// [D]: an agent that asks a run of questions gives one notification, not
// one for each.
const RateLimit = 10 * time.Second

// MaxBody is the most bytes of a notification's body, before the markup
// escapes. The body is the app and the host, so this cuts only a long
// host.
const MaxBody = 128

// Note is one desktop notification.
type Note struct {
	// Summary is mosey's own words for the state (Mark.Label).
	Summary string
	// Body is the app and the server's host, escaped for the
	// notification server's markup.
	Body string
	// State is the mark's state, for the urgency the server shows.
	State screen.StatusState
}

// Notifier decides when one window tells the desktop of a mark that asks
// for the user (Mark.Attention). It never tells while the window has the
// focus, it tells of each record once, and it tells at most once in each
// RateLimit. The zero Notifier has told nothing.
type Notifier struct {
	// told is the last record that the window told of, or that the user
	// saw while the window had the focus. hasTold says that it is set.
	told    screen.StatusRecord
	hasTold bool
	// last is when the last note went; sent says that one went.
	last time.Time
	sent bool
	// open says that a note went and the window has not had the focus
	// since: it is still on the desktop.
	open bool
}

// Action is what Update asks the window to do.
type Action struct {
	// Send, if set, is the note to send now. It takes the place of the
	// window's last note.
	Send *Note
	// Close says to close the window's last note: the user is at the
	// window now.
	Close bool
	// Wake, if not zero, is when to call Update again: a note waits for
	// the rate limit.
	Wake time.Time
}

// Update is what to do at now for mark m, while the window has the focus
// or not. host is the server's host as the bar shows it
// (titlebar.Host). The window calls it on each new mark, on each change
// of the focus, and at Wake. A note that waits for the rate limit goes
// at Wake only if it is still true then: the window still lacks the
// focus, and the mark is new and still asks for the user.
func (n *Notifier) Update(now time.Time, m Mark, focused bool, host string) Action {
	var a Action
	if focused {
		// The user is at the window: what it shows now is seen, and a
		// note on the desktop says nothing new.
		if m.Attention() {
			n.told, n.hasTold = m.record, true
		}
		a.Close, n.open = n.open, false
		return a
	}
	if !m.Attention() || (n.hasTold && n.told == m.record) {
		return a
	}
	if n.sent && now.Before(n.last.Add(RateLimit)) {
		a.Wake = n.last.Add(RateLimit)
		return a
	}
	note := NoteFor(m, host)
	a.Send = &note
	n.told, n.hasTold = m.record, true
	n.last, n.sent, n.open = now, true, true
	return a
}

// NoteFor is the note for mark m on host: mosey's words for the state as
// the summary, and the app and the host as the body. The record's title
// and message never go into it: the far side writes them, and a
// notification looks as if the desktop says it.
func NoteFor(m Mark, host string) Note {
	var parts []string
	if m.App != "" {
		parts = append(parts, m.App)
	}
	// The bar has already made the host safe to draw; the rule again
	// costs little and keeps a control out of the desktop's text.
	if host = titlebar.Text(host); host != "" {
		parts = append(parts, host)
	}
	return Note{Summary: m.Label(), Body: escape(cut(strings.Join(parts, " · "), MaxBody)), State: m.State}
}

// cut is s cut to max bytes on a rune boundary, with "…" where it was
// cut.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	i := max - len("…")
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + "…"
}

// escape makes s plain text in the markup that a notification server may
// read in a body (Desktop Notifications Specification, "Markup"): it
// escapes "&", "<" and ">". The host comes from the server and may hold
// any printable rune.
func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
