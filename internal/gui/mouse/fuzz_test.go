package mouse

import (
	"math"
	"regexp"
	"strconv"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// The remote program sets the modes, and so chooses the format that the
// window writes (gui-and-platforms.md §3.8: attacker input gets fuzz
// targets). These targets check that every event gives bytes that a program
// reads back as the same event, or gives no bytes.

var sgrForm = regexp.MustCompile(`^\x1b\[<([0-9]+);([0-9]+);([0-9]+)([Mm])$`)

// decoded is what a program reads from the bytes: the button code, the
// 0-based cell, and if the event is a release.
type decoded struct {
	cb       int
	col, row int
	release  bool
}

// decode is a reader of the bytes, as a program writes it from ctlseqs.
func decode(t *testing.T, enc screen.MouseEncoding, b []byte) decoded {
	t.Helper()
	switch enc {
	case screen.MouseX10:
		if len(b) != 6 || string(b[:3]) != "\x1b[M" || b[3] < offset || b[4] <= offset || b[5] <= offset {
			t.Fatalf("%q is not a default-encoding report", b)
		}
		cb := int(b[3]) - offset
		return decoded{cb: cb, col: int(b[4]) - offset - 1, row: int(b[5]) - offset - 1, release: cb&^(28|32) == noButtonCode && cb&32 == 0}
	case screen.MouseSGR:
		p := sgrForm.FindSubmatch(b)
		if p == nil {
			t.Fatalf("%q is not an SGR report", b)
		}
		n := func(s []byte) int {
			v, err := strconv.Atoi(string(s))
			if err != nil {
				t.Fatalf("%q: %v", b, err)
			}
			return v
		}
		return decoded{cb: n(p[1]), col: n(p[2]) - 1, row: n(p[3]) - 1, release: p[4][0] == 'm'}
	}
	t.Fatalf("bytes %q for an unknown encoding %d", b, enc)
	return decoded{}
}

// buttonOf is the inverse of the code table, written from ctlseqs and not
// from encode.go's table.
func buttonOf(base int) (Button, bool) {
	switch base {
	case 0:
		return Left, true
	case 1:
		return Middle, true
	case 2:
		return Right, true
	case 3:
		return NoButton, true
	case 64, 65, 66, 67:
		return WheelUp + Button(base-64), true
	case 128, 129:
		return Back + Button(base-128), true
	}
	return 0, false
}

// check says that b, the bytes for e under m, read back as e.
func check(t *testing.T, m screen.Modes, e Event, b []byte) {
	t.Helper()
	if !Wants(m.Mouse, e) {
		t.Fatalf("%+v under %+v sends %q, but the program did not ask for it", e, m, b)
	}
	d := decode(t, m.MouseEncoding, b)
	if d.col != e.Col || d.row != e.Row {
		t.Fatalf("%+v reads back at %d,%d", e, d.col, d.row)
	}
	var mod Mod
	if d.cb&4 != 0 {
		mod |= Shift
	}
	if d.cb&8 != 0 {
		mod |= Alt
	}
	if d.cb&16 != 0 {
		mod |= Ctrl
	}
	if mod != e.Mod&(Shift|Alt|Ctrl) {
		t.Fatalf("%+v reads back with modifiers %b", e, mod)
	}
	motion := d.cb&32 != 0
	if motion != (e.Kind == Motion) || d.release != (e.Kind == Release) {
		t.Fatalf("%+v reads back as motion %v, release %v", e, motion, d.release)
	}
	btn, ok := buttonOf(d.cb &^ (4 | 8 | 16 | 32))
	if !ok {
		t.Fatalf("%+v reads back with an unknown button code %d", e, d.cb)
	}
	if e.Kind == Release && m.MouseEncoding == screen.MouseX10 {
		// The default encoding does not say which button came up.
		return
	}
	if btn != e.Button {
		t.Fatalf("%+v reads back as button %d", e, btn)
	}
}

func FuzzEncodeReadsBackAsTheSameEvent(f *testing.F) {
	f.Add(uint8(1), uint8(0), uint8(1), uint8(1), uint8(0), 0, 0)
	f.Add(uint8(3), uint8(1), uint8(3), uint8(0), uint8(7), 222, 999)
	f.Add(uint8(2), uint8(0), uint8(2), uint8(9), uint8(4), 223, 1)
	f.Add(uint8(1), uint8(1), uint8(1), uint8(5), uint8(2), -1, 1<<40)
	f.Fuzz(func(t *testing.T, mode, enc, kind, button, mod uint8, col, row int) {
		m := screen.Modes{Mouse: screen.MouseMode(mode), MouseEncoding: screen.MouseEncoding(enc)}
		e := Event{Kind: Kind(kind), Button: Button(button), Mod: Mod(mod), Col: col, Row: row}
		b := Encode(m, e)
		valid := mode <= uint8(screen.MouseAll) && enc <= uint8(screen.MouseSGR) && kind >= 1 && kind <= 3 &&
			button <= uint8(Forward) && col >= 0 && row >= 0
		if b == nil {
			// Nothing is sent only for what the program did not ask
			// for, or what the encoding cannot express.
			fits := m.MouseEncoding == screen.MouseSGR || (col < maxDefault && row < maxDefault)
			if valid && Wants(m.Mouse, e) && fits {
				t.Fatalf("%+v under %+v sends nothing", e, m)
			}
			return
		}
		if !valid {
			t.Fatalf("%+v under %+v sends %q", e, m, b)
		}
		check(t, m, e, b)
	})
}

// FuzzTrackerGivesTheProgramOnlyWholeClicks drives a Tracker with events
// and mode changes from the input, three bytes at a time.
func FuzzTrackerGivesTheProgramOnlyWholeClicks(f *testing.F) {
	f.Add([]byte{0x10, 1, 0, 0x02, 1, 0, 0x11, 0, 1})
	f.Add([]byte{0x1f, 1, 1, 0x1f, 3, 0x41, 0x0f, 2, 0, 0x00, 1, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		var tr Tracker
		var m screen.Modes
		programDown := map[Button]bool{} // presses that went to the program
		for len(data) >= 3 {
			op, a, c := data[0], data[1], data[2]
			data = data[3:]
			if op&0xf0 == 0xf0 {
				m.Mouse = screen.MouseMode(a % 4)
				m.MouseEncoding = screen.MouseEncoding(c % 2)
				continue
			}
			e := Event{
				Kind:   Kind(op&3 + 1),
				Button: Button(a % 11),
				Mod:    Mod(op >> 2 & 7),
				Col:    int(c&0x3f) * 5, // past 223 sometimes
				Row:    int(c >> 6),
			}
			to, b := tr.Handle(m, e)
			if to == Local && b != nil {
				t.Fatalf("a local event sends %q", b)
			}
			if e.Kind == Press && !tr.Held() && to == Program && !e.Button.IsWheel() {
				t.Fatalf("a press to the program left no button held")
			}
			switch {
			case e.Kind == Press && e.Button.IsWheel():
				if to != Route(m, e.Mod) {
					t.Fatalf("a wheel step goes to %v, but Route says %v", to, Route(m, e.Mod))
				}
			case e.Kind == Press && to == Program:
				programDown[e.Button] = true
			case e.Kind == Release && to == Program:
				if !programDown[e.Button] {
					t.Fatalf("the program gets a release of %d with no press", e.Button)
				}
				delete(programDown, e.Button)
			}
			if b == nil {
				continue
			}
			if e.Kind == Motion {
				e.Button = tr.lowestHeld()
			}
			check(t, m, e, b)
		}
	})
}

func FuzzWheelKeepsEveryPartOfTheDistance(f *testing.F) {
	f.Add(float32(10), float32(4), float32(37))
	f.Add(float32(1), float32(-0.5), float32(1e30))
	f.Add(float32(1e-30), float32(3), float32(-2))
	f.Fuzz(func(t *testing.T, step, d1, d2 float32) {
		var w Wheel
		n1 := w.Steps(d1, step)
		n2 := w.Steps(d2, step)
		for _, n := range []int{n1, n2} {
			if n > MaxSteps || n < -MaxSteps {
				t.Fatalf("%d steps, more than MaxSteps", n)
			}
		}
		s := float64(step)
		if !(s > 0) || math.IsInf(s, 0) {
			if n1 != 0 || n2 != 0 || w.rem != 0 {
				t.Fatalf("a step of %v gives %d and %d, remainder %v", step, n1, n2, w.rem)
			}
			return
		}
		if math.IsNaN(w.rem) || math.Abs(w.rem) >= s {
			t.Fatalf("the remainder %v is not less than one step %v", w.rem, s)
		}
		a, b := float64(d1), float64(d2)
		if math.IsInf(a, 0) || math.IsInf(b, 0) || math.IsNaN(a) || math.IsNaN(b) {
			return
		}
		if abs(n1) == MaxSteps || abs(n2) == MaxSteps {
			return
		}
		// Nothing is lost: the steps and the remainder are the whole
		// distance, to within float rounding.
		got := float64(n1+n2)*s + w.rem
		if tol := 1e-9 * (math.Abs(a) + math.Abs(b) + s); math.Abs(got-(a+b)) > tol {
			t.Fatalf("%v and %v at a step of %v give %d+%d steps and %v over: %v, not %v", d1, d2, step, n1, n2, w.rem, got, a+b)
		}
	})
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
