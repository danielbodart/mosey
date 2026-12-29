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

// Route is where a new press or a wheel step goes (terminal.md §4). The program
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
	held uint16 // one bit for each Button that is down
	grab Target
	// The cell of the last report that the program got, a press, a
	// release or a move. xterm reports a move only when it leaves this
	// cell (ctlseqs, "Button-event tracking").
	reported         bool
	lastCol, lastRow int
}

// Handle is where e goes, and the bytes for the program if it goes to the
// program. The bytes are nil when the program did not ask for e, when
// the encoding cannot express it, or for a move in the cell of the last
// report. xterm also does not send that move (ctlseqs, "Button-event
// tracking": "if the mouse moves to a different cell"). A press or a
// release is also a report, so a pixel of jitter after a click is not a
// drag.
//
// For a Motion, Handle sets Button itself, from the buttons that are down.
func (t *Tracker) Handle(m screen.Modes, e Event) (Target, []byte) {
	switch e.Kind {
	case Press:
		if e.Button == NoButton || int(e.Button) >= len(code) {
			return Local, nil
		}
		if e.Button.IsWheel() {
			return t.send(Route(m, e.Mod), m, e)
		}
		if t.held == 0 {
			t.grab = Route(m, e.Mod)
		}
		t.held |= 1 << e.Button
		return t.send(t.grab, m, e)
	case Release:
		if e.Button.IsWheel() || int(e.Button) >= len(code) || t.held&(1<<e.Button) == 0 {
			// A release with no press: the press was outside the
			// window, or before the Tracker. Nobody expects it.
			return Local, nil
		}
		t.held &^= 1 << e.Button
		return t.send(t.grab, m, e)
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
		if t.reported && t.lastCol == e.Col && t.lastRow == e.Row {
			return Program, nil
		}
		return t.send(Program, m, e)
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

// send encodes e if it goes to the program, and keeps its cell when the
// program gets it. A report that is not sent does not change the cell:
// the program still has the one before.
func (t *Tracker) send(to Target, m screen.Modes, e Event) (Target, []byte) {
	if to == Local {
		return Local, nil
	}
	b := Encode(m, e)
	if b != nil {
		t.reported, t.lastCol, t.lastRow = true, e.Col, e.Row
	}
	return Program, b
}

// Reset forgets the buttons that are down, with no event for anybody.
// Call it when the window loses the pointer in a way that brings no
// release, for example a Cancel from Gio. Otherwise a button stays down
// in the Tracker, and the next press does not decide its own target.
// xterm sends nothing in this case either: the program gets no release.
func (t *Tracker) Reset() { *t = Tracker{} }
