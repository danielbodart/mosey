package mouse

import (
	"strconv"

	"github.com/danielbodart/mosey/internal/screen"
)

// Kind is what happened.
type Kind uint8

const (
	// Press is a button that goes down. A wheel step is a Press of a
	// wheel button with no Release, as in xterm.
	Press Kind = iota + 1
	Release
	// Motion is a move to a cell. Its Button is the button that is held,
	// or NoButton.
	Motion
)

// Button is a mouse button, in xterm's numbering order.
type Button uint8

const (
	NoButton Button = iota
	Left
	Middle
	Right
	WheelUp
	WheelDown
	WheelLeft
	WheelRight
	// Back and Forward are xterm's buttons 8 and 9.
	Back
	Forward
)

// IsWheel says if b is a wheel direction and not a button that goes up.
func (b Button) IsWheel() bool { return b >= WheelUp && b <= WheelRight }

// Mod is a set of modifiers held with the event.
type Mod uint8

const (
	Shift Mod = 1 << iota
	Alt
	Ctrl
)

// Event is one mouse event at a cell. Col and Row start at 0.
type Event struct {
	Kind   Kind
	Button Button
	Mod    Mod
	Col    int
	Row    int
}

// code is xterm's number for a button, before modifiers and the motion
// flag (ctlseqs, "Mouse Tracking": buttons 1-3 are 0-2, wheel buttons 4-7
// add 64, and buttons 8-11 add 128).
var code = [...]int{
	Left: 0, Middle: 1, Right: 2,
	WheelUp: 64, WheelDown: 65, WheelLeft: 66, WheelRight: 67,
	Back: 128, Forward: 129,
}

const (
	// noButtonCode is xterm's 3: a release in the default encoding, and
	// a move with no button held.
	noButtonCode = 3
	// motionFlag is added to the code of a move (ctlseqs, "Button-event
	// tracking").
	motionFlag = 32
	// offset is added to each value in the default encoding, so that
	// each one is a printable byte (ctlseqs, "X10 compatibility mode").
	offset = 32
	// maxDefault is the largest 1-based position that the default
	// encoding can write: one byte, less the offset (255 - 32).
	maxDefault = 255 - offset
)

// modBits is xterm's modifier bits in the button code: Shift 4, Meta 8,
// Control 16 (ctlseqs, "Normal tracking mode"). Alt is xterm's Meta.
func modBits(m Mod) int {
	n := 0
	if m&Shift != 0 {
		n |= 4
	}
	if m&Alt != 0 {
		n |= 8
	}
	if m&Ctrl != 0 {
		n |= 16
	}
	return n
}

// Wants says if the program asked for this kind of event (ctlseqs):
// 1000 reports presses and releases, 1002 also moves while a button is
// held, and 1003 all moves.
func Wants(mode screen.MouseMode, e Event) bool {
	switch e.Kind {
	case Press:
		return mode >= screen.MouseClicks && mode <= screen.MouseAll && e.Button != NoButton
	case Release:
		// A wheel step has no release in xterm.
		return mode >= screen.MouseClicks && mode <= screen.MouseAll && e.Button != NoButton && !e.Button.IsWheel()
	case Motion:
		if e.Button == NoButton {
			return mode == screen.MouseAll
		}
		return (mode == screen.MouseDrag || mode == screen.MouseAll) && !e.Button.IsWheel()
	}
	return false
}

// Encode is the bytes that the program gets for e under m, or nil if the
// program did not ask for e, or if m.MouseEncoding cannot express it.
func Encode(m screen.Modes, e Event) []byte {
	if !Wants(m.Mouse, e) || int(e.Button) >= len(code) || e.Col < 0 || e.Row < 0 {
		return nil
	}
	cb := code[e.Button]
	if e.Kind == Motion {
		if e.Button == NoButton {
			cb = noButtonCode
		}
		cb += motionFlag
	}
	cb += modBits(e.Mod)
	switch m.MouseEncoding {
	case screen.MouseX10:
		return encodeDefault(e, cb)
	case screen.MouseSGR:
		return encodeSGR(e, cb)
	}
	return nil
}

// encodeDefault is the default encoding: CSI M Cb Cx Cy, each value plus
// 32 in one byte, with a 1-based position (ctlseqs, "Normal tracking
// mode"). A release does not say which button: its code is 3. A position
// past 223 does not fit in a byte, so the event is not sent (ctlseqs,
// "Extended coordinates").
func encodeDefault(e Event, cb int) []byte {
	if e.Kind == Release {
		cb = noButtonCode + modBits(e.Mod)
	}
	x, y := e.Col+1, e.Row+1
	if x > maxDefault || y > maxDefault || cb+offset > 255 {
		return nil
	}
	return []byte{0x1b, '[', 'M', byte(cb + offset), byte(x + offset), byte(y + offset)}
}

// encodeSGR is SGR mode 1006: CSI < Cb ; Cx ; Cy M for a press or a move,
// and m for a release, in decimal with a 1-based position (ctlseqs,
// "SGR (1006)"). The release keeps the button's code, and no value has an
// upper limit.
func encodeSGR(e Event, cb int) []byte {
	final := byte('M')
	if e.Kind == Release {
		final = 'm'
	}
	b := append([]byte(nil), "\x1b[<"...)
	b = strconv.AppendUint(b, uint64(cb), 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(e.Col)+1, 10)
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(e.Row)+1, 10)
	return append(b, final)
}
