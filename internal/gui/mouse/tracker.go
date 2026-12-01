package mouse

import "github.com/danielbodart/mosey/internal/screen"

// Target is where an event goes.
type Target uint8

const (
	// Local is the window: a press or a drag selects text, and the wheel
	// scrolls the history.
	Local Target = iota
	// Program is the remote program, as the bytes from Encode.
	Program
)

// Route is where a new press or a wheel step goes (§3.4). The program
// gets it only while it asked for the mouse. Shift keeps it local, so
// that the user can always select text. Shift with the wheel also stays
// local and scrolls the history: the same rule for each part of the
// mouse is simpler to learn.
func Route(m screen.Modes, mod Mod) Target {
	if m.Mouse == screen.MouseOff || mod&Shift != 0 {
		return Local
	}
	return Program
}

// Tracker applies Route to a stream of events from one pointer. The
// first press decides the target, and every move and release until the
// last button comes up goes to the same target. Without this, Shift that
// comes up during a drag would send the program a release with no press,
// or a press would end the selection with no release.
//
// The zero Tracker has no button held.
type Tracker struct {
	held  uint16 // one bit for each Button that is down
	grab  Target
	moved bool  // last is a move that the program got
	last  Event // the last move that the program got
}

// Handle is where e goes, and the bytes for the program if it goes to the
// program. The bytes are nil when the program did not ask for e, when
// the encoding cannot express it, or for a move to the same cell as the
// last one, which xterm also does not send again (ctlseqs, "Button-event
// tracking": "if the mouse moves to a different cell").
//
// For a Motion, Handle sets Button itself, from the buttons that are down.
func (t *Tracker) Handle(m screen.Modes, e Event) (Target, []byte) {
	switch e.Kind {
	case Press:
		if e.Button == NoButton || int(e.Button) >= len(code) {
			return Local, nil
		}
		if e.Button.IsWheel() {
			return send(Route(m, e.Mod), m, e)
		}
		if t.held == 0 {
			t.grab = Route(m, e.Mod)
		}
		t.held |= 1 << e.Button
		t.moved = false
		return send(t.grab, m, e)
	case Release:
		if e.Button.IsWheel() || int(e.Button) >= len(code) || t.held&(1<<e.Button) == 0 {
			// A release with no press: the press was outside the
			// window, or before the Tracker. Nobody expects it.
			return Local, nil
		}
		t.held &^= 1 << e.Button
		t.moved = false
		return send(t.grab, m, e)
	case Motion:
		e.Button = t.lowestHeld()
		to := t.grab
		if t.held == 0 {
			to = Local
			if m.Mouse == screen.MouseAll && e.Mod&Shift == 0 {
				to = Program
			}
		}
		if to == Local {
			return Local, nil
		}
		if t.moved && t.last.Button == e.Button && t.last.Col == e.Col && t.last.Row == e.Row {
			return Program, nil
		}
		b := Encode(m, e)
		if b != nil {
			t.moved, t.last = true, e
		}
		return Program, b
	}
	return Local, nil
}

// Held says if any button is down.
func (t *Tracker) Held() bool { return t.held != 0 }

// lowestHeld is the button that a move reports when more than one is
// down. xterm's code has room for one button only.
func (t *Tracker) lowestHeld() Button {
	for b := Left; int(b) < len(code); b++ {
		if t.held&(1<<b) != 0 {
			return b
		}
	}
	return NoButton
}

func send(to Target, m screen.Modes, e Event) (Target, []byte) {
	if to == Local {
		return Local, nil
	}
	return Program, Encode(m, e)
}
