package layout

import (
	"image"
	"testing"
	"time"
)

var (
	t0   = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	here = image.Rect(0, 0, 100, 50)
)

// frame draws the surfaces at rect r at time now, as one frame does.
func frame(f *Focus, now time.Time, r image.Rectangle, seqs ...uint64) bool {
	for _, s := range seqs {
		f.Show(s, r, now)
	}
	return f.EndFrame()
}

func TestANewSurfaceNeverTakesTheFocus(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	frame(&f, t0.Add(time.Hour), here, 1)
	if f.At() != NoSurface {
		t.Fatalf("focus %d after a surface appeared; want the terminal", f.At())
	}
}

func TestAPressInTheClickDelayAfterASurfaceAppearsDoesNothing(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	if f.Press(1, t0.Add(ClickDelay-time.Millisecond)) {
		t.Fatal("a press in the click delay counted")
	}
	if f.Clicked(1) {
		t.Fatal("the click of a press in the delay counted")
	}
	if f.At() != NoSurface {
		t.Fatalf("focus %d after an ignored press", f.At())
	}
}

func TestAPressInTheClickDelayAfterASurfaceMovesDoesNothing(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	moved := t0.Add(time.Hour)
	frame(&f, moved, here.Add(image.Pt(0, 30)), 1)
	if f.Press(1, moved.Add(ClickDelay/2)) {
		t.Fatal("a press in the delay after a move counted")
	}
	frame(&f, moved.Add(ClickDelay/2), image.Rect(0, 30, 100, 60), 1)
	resized := moved.Add(time.Hour)
	frame(&f, resized, image.Rect(0, 30, 100, 90), 1)
	if f.Press(1, resized.Add(ClickDelay/2)) {
		t.Fatal("a press in the delay after a change of size counted")
	}
}

func TestAPressAfterTheClickDelayCountsAndOffAButtonTakesTheFocus(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	// A surface that stays where it is keeps its time.
	frame(&f, t0.Add(ClickDelay/2), here, 1)
	if !f.Press(1, t0.Add(ClickDelay)) {
		t.Fatal("a press after the delay did not count")
	}
	if !f.Clicked(1) {
		t.Fatal("the click of a press after the delay did not count")
	}
	if !f.Take(1) || f.At() != 1 {
		t.Fatalf("focus %d after a press off a button; want 1", f.At())
	}
}

func TestAPressThatTheWindowDoesNotTakeLeavesTheFocusWhereItWas(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1, 2)
	now := t0.Add(time.Second)
	f.Press(1, now)
	f.Take(1)
	// A press on a Button in surface 2: it counts, and the window does
	// not call Take, so the focus stays where it was.
	if !f.Press(2, now) || !f.Clicked(2) {
		t.Fatal("a button press after the delay did not count")
	}
	if f.At() != 1 {
		t.Fatalf("focus %d after a button press; want it back at 1", f.At())
	}
}

func TestAPressOnTheTerminalTakesTheFocusBack(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	f.Press(1, t0.Add(time.Second))
	f.Take(1)
	if !f.Press(NoSurface, t0.Add(time.Second)) || f.At() != NoSurface {
		t.Fatalf("focus %d after a press on the terminal", f.At())
	}
}

func TestAPressOnASurfaceThatNoFrameDrewDoesNothing(t *testing.T) {
	var f Focus
	if f.Press(7, t0) || f.Clicked(7) || f.Take(7) {
		t.Fatal("a surface that no frame drew took a press")
	}
	if f.At() != NoSurface {
		t.Fatalf("focus %d", f.At())
	}
}

func TestTheFocusGoesBackToTheTerminalWhenItsSurfaceGoes(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	f.Press(1, t0.Add(time.Second))
	f.Take(1)
	if !frame(&f, t0.Add(2*time.Second), here) {
		t.Fatal("EndFrame did not say that the focus changed")
	}
	if f.At() != NoSurface {
		t.Fatalf("focus %d after its surface went", f.At())
	}
	// It comes again as new, in its delay again.
	frame(&f, t0.Add(3*time.Second), here, 1)
	if f.Press(1, t0.Add(3*time.Second)) {
		t.Fatal("a surface that came again kept its old time")
	}
}

func TestAWindowThatLosesTheFocusGivesItBackToTheTerminal(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	f.Press(1, t0.Add(time.Second))
	f.Take(1)
	if !f.Blur() || f.At() != NoSurface {
		t.Fatalf("focus %d after the window lost the focus", f.At())
	}
	if f.Blur() {
		t.Fatal("a second Blur said that the focus changed")
	}
}

func TestRestartStartsTheClickDelayOfASurfaceThatDidNotMove(t *testing.T) {
	var f Focus
	frame(&f, t0, here, 1)
	later := t0.Add(time.Minute)
	f.Restart(1, later)
	if f.Press(1, later.Add(ClickDelay/2)) {
		t.Fatal("a press in the delay after a restart counted")
	}
	if !f.Press(1, later.Add(ClickDelay)) {
		t.Fatal("a press after the restarted delay did not count")
	}
}
