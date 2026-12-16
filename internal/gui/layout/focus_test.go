package layout

import "testing"

// frame draws the surfaces seqs, as one frame does.
func frame(f *Focus, seqs ...uint64) bool {
	for _, s := range seqs {
		f.Show(s)
	}
	return f.EndFrame()
}

func TestANewSurfaceNeverTakesTheFocus(t *testing.T) {
	var f Focus
	frame(&f, 1)
	frame(&f, 1, 2)
	if f.At() != NoSurface {
		t.Fatalf("focus %d after a surface appeared; want the terminal", f.At())
	}
}

// Step 26 (5): no click delay. A press on a surface that a frame drew
// counts at once, also in the frame after it appeared.
func TestAPressOnANewSurfaceCountsAndOffAButtonTakesTheFocus(t *testing.T) {
	var f Focus
	frame(&f, 1)
	if !f.Press(1) {
		t.Fatal("a press on a new surface did not count")
	}
	if !f.Take(1) || f.At() != 1 {
		t.Fatalf("focus %d after a press off a button; want 1", f.At())
	}
}

func TestAPressThatTheWindowDoesNotTakeLeavesTheFocusWhereItWas(t *testing.T) {
	var f Focus
	frame(&f, 1, 2)
	f.Press(1)
	f.Take(1)
	// A press on a Button in surface 2: it counts, and the window does
	// not call Take, so the focus stays where it was.
	if !f.Press(2) {
		t.Fatal("a button press did not count")
	}
	if f.At() != 1 {
		t.Fatalf("focus %d after a button press; want it back at 1", f.At())
	}
}

func TestAPressOnTheTerminalTakesTheFocusBack(t *testing.T) {
	var f Focus
	frame(&f, 1)
	f.Press(1)
	f.Take(1)
	if !f.Press(NoSurface) || f.At() != NoSurface {
		t.Fatalf("focus %d after a press on the terminal", f.At())
	}
}

func TestAPressOnASurfaceThatNoFrameDrewDoesNothing(t *testing.T) {
	var f Focus
	if f.Press(7) || f.Take(7) {
		t.Fatal("a surface that no frame drew took a press")
	}
	if f.At() != NoSurface {
		t.Fatalf("focus %d", f.At())
	}
}

func TestTheFocusGoesBackToTheTerminalWhenItsSurfaceGoes(t *testing.T) {
	var f Focus
	frame(&f, 1)
	f.Take(1)
	if !frame(&f) {
		t.Fatal("EndFrame did not say that the focus changed")
	}
	if f.At() != NoSurface {
		t.Fatalf("focus %d after its surface went", f.At())
	}
	// It comes again with no focus.
	frame(&f, 1)
	if f.At() != NoSurface {
		t.Fatalf("focus %d after the surface came again", f.At())
	}
}

// A surface's own window takes the focus when the window manager gives
// the window the focus (Take), and gives it up when the window loses it
// (Blur) [D: Dan, 2026-12-16, step 26 (5)].
func TestASurfaceWindowTakesTheFocusWithTheWindowAndGivesItUpWithIt(t *testing.T) {
	var f Focus
	frame(&f, 1)
	if !f.Take(1) || f.At() != 1 {
		t.Fatalf("focus %d after the window got the focus", f.At())
	}
	if !f.Blur() || f.At() != NoSurface {
		t.Fatalf("focus %d after the window lost the focus", f.At())
	}
	if f.Blur() {
		t.Fatal("a second Blur said that the focus changed")
	}
}
