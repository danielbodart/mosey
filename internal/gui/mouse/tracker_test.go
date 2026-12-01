package mouse

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

type step struct {
	m    screen.Modes
	e    Event
	to   Target
	want string // "" is no bytes
}

func run(t *testing.T, steps []step) {
	t.Helper()
	var tr Tracker
	for i, s := range steps {
		to, b := tr.Handle(s.m, s.e)
		if to != s.to {
			t.Errorf("step %d, %+v: goes to %v, want %v", i, s.e, to, s.to)
		}
		if !bytes.Equal(b, []byte(s.want)) && !(b == nil && s.want == "") {
			t.Errorf("step %d, %+v: sends %q, want %q", i, s.e, b, s.want)
		}
	}
}

func TestAPlainShellSelectsText(t *testing.T) {
	var m screen.Modes
	run(t, []step{
		{m, Event{Kind: Press, Button: Left}, Local, ""},
		{m, Event{Kind: Motion, Col: 5}, Local, ""},
		{m, Event{Kind: Release, Button: Left, Col: 5}, Local, ""},
		{m, Event{Kind: Press, Button: WheelUp}, Local, ""},
	})
}

func TestShiftClickSelectsTextWhileTheProgramHasTheMouse(t *testing.T) {
	run(t, []step{
		{allSGR, Event{Kind: Press, Button: Left, Mod: Shift}, Local, ""},
		{allSGR, Event{Kind: Motion, Mod: Shift, Col: 3}, Local, ""},
		{allSGR, Event{Kind: Release, Button: Left, Mod: Shift, Col: 3}, Local, ""},
		{allSGR, Event{Kind: Motion, Mod: Shift, Col: 4}, Local, ""},
		{allSGR, Event{Kind: Press, Button: WheelDown, Mod: Shift}, Local, ""},
	})
}

func TestADragGoesWhereItsPressWentWhenShiftComesUp(t *testing.T) {
	run(t, []step{
		{dragSGR, Event{Kind: Press, Button: Left, Mod: Shift}, Local, ""},
		{dragSGR, Event{Kind: Motion, Col: 3}, Local, ""},
		{dragSGR, Event{Kind: Release, Button: Left, Col: 3}, Local, ""},
		{dragSGR, Event{Kind: Press, Button: Left, Col: 3}, Program, "\x1b[<0;4;1M"},
	})
}

func TestTheProgramKeepsADragWhenShiftGoesDown(t *testing.T) {
	run(t, []step{
		{dragSGR, Event{Kind: Press, Button: Left}, Program, "\x1b[<0;1;1M"},
		{dragSGR, Event{Kind: Motion, Mod: Shift, Col: 1}, Program, "\x1b[<36;2;1M"},
		{dragSGR, Event{Kind: Release, Button: Left, Mod: Shift, Col: 1}, Program, "\x1b[<4;2;1m"},
	})
}

func TestASecondButtonFollowsTheFirstPress(t *testing.T) {
	run(t, []step{
		{clicksSGR, Event{Kind: Press, Button: Left, Mod: Shift}, Local, ""},
		{clicksSGR, Event{Kind: Press, Button: Right}, Local, ""},
		{clicksSGR, Event{Kind: Release, Button: Left}, Local, ""},
		{clicksSGR, Event{Kind: Release, Button: Right}, Local, ""},
	})
}

func TestAMoveReportsTheLowestButtonThatIsDown(t *testing.T) {
	run(t, []step{
		{drag, Event{Kind: Press, Button: Right}, Program, "\x1b[M\"!!"},
		{drag, Event{Kind: Press, Button: Middle}, Program, "\x1b[M!!!"},
		{drag, Event{Kind: Motion, Button: Right, Col: 1}, Program, "\x1b[MA\"!"},
		{drag, Event{Kind: Release, Button: Middle, Col: 1}, Program, "\x1b[M#\"!"},
		{drag, Event{Kind: Motion, Col: 2}, Program, "\x1b[MB#!"},
	})
}

func TestAMoveToTheSameCellIsNotSentAgain(t *testing.T) {
	run(t, []step{
		{allSGR, Event{Kind: Motion, Col: 2}, Program, "\x1b[<35;3;1M"},
		{allSGR, Event{Kind: Motion, Col: 2}, Program, ""},
		{allSGR, Event{Kind: Motion, Col: 3}, Program, "\x1b[<35;4;1M"},
	})
}

// xterm reports a move only when the pointer leaves the cell of the last
// report, and a press or a release is also a report (ctlseqs,
// "Button-event tracking": "if the mouse moves to a different cell").
// Without this, a pixel of jitter after a click is a drag to the program.
func TestAMoveInTheCellOfAPressIsNotADrag(t *testing.T) {
	run(t, []step{
		{dragSGR, Event{Kind: Press, Button: Left, Col: 3}, Program, "\x1b[<0;4;1M"},
		{dragSGR, Event{Kind: Motion, Col: 3}, Program, ""},
		{dragSGR, Event{Kind: Motion, Col: 4}, Program, "\x1b[<32;5;1M"},
	})
}

func TestAMoveInTheCellOfAReleaseIsNotSentAgain(t *testing.T) {
	run(t, []step{
		{allSGR, Event{Kind: Motion, Col: 2}, Program, "\x1b[<35;3;1M"},
		{allSGR, Event{Kind: Press, Button: Left, Col: 3}, Program, "\x1b[<0;4;1M"},
		{allSGR, Event{Kind: Release, Button: Left, Col: 3}, Program, "\x1b[<0;4;1m"},
		{allSGR, Event{Kind: Motion, Col: 3}, Program, ""},
		{allSGR, Event{Kind: Motion, Col: 2}, Program, "\x1b[<35;3;1M"},
	})
}

func TestMovesWithNoButtonGoToTheProgramOnlyInAnyEventMode(t *testing.T) {
	run(t, []step{
		{clicksSGR, Event{Kind: Motion, Col: 2}, Local, ""},
		{dragSGR, Event{Kind: Motion, Col: 3}, Local, ""},
		{allSGR, Event{Kind: Motion, Col: 4}, Program, "\x1b[<35;5;1M"},
	})
}

func TestAReleaseWithNoPressGoesNowhere(t *testing.T) {
	run(t, []step{
		{clicksSGR, Event{Kind: Release, Button: Left}, Local, ""},
	})
}

func TestWhenTheProgramExitsTheMouseSelectsTextAgain(t *testing.T) {
	var off screen.Modes
	run(t, []step{
		{clicksSGR, Event{Kind: Press, Button: Left}, Program, "\x1b[<0;1;1M"},
		// The program exits during the drag: the release is its, but
		// nothing reads it.
		{off, Event{Kind: Release, Button: Left}, Program, ""},
		{off, Event{Kind: Press, Button: Left}, Local, ""},
	})
}

func TestTheWheelGoesToTheProgramOnlyWhileItHasTheMouse(t *testing.T) {
	var off screen.Modes
	run(t, []step{
		{off, Event{Kind: Press, Button: WheelUp}, Local, ""},
		{clicks, Event{Kind: Press, Button: WheelUp}, Program, "\x1b[M`!!"},
		{clicks, Event{Kind: Press, Button: WheelUp, Mod: Shift}, Local, ""},
	})
}
