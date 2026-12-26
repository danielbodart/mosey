package bell_test

import (
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/gui/bell"
	"github.com/danielbodart/mosey/internal/screen"
)

// A program's BEL rises the emulator's count, and moseygui rings once
// for it: the next grid repeats the count, and rings nothing.
func TestAProgramsBellRingsOnce(t *testing.T) {
	e, err := emu.New(10, 2, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	var c bell.Counter
	if c.Rang(g.Bell, true) {
		t.Fatal("the first grid rang")
	}
	e.Write([]byte("\a"))
	e.Snapshot(g)
	if !c.Rang(g.Bell, true) {
		t.Fatal("a BEL did not ring")
	}
	if c.Rang(g.Bell, true) {
		t.Fatal("the same grid rang again")
	}
}

// An attach starts with the count as it stands: its bells are old.
func TestTheFirstGridOnlyRecordsTheBells(t *testing.T) {
	var c bell.Counter
	if c.Rang(9, true) {
		t.Fatal("the first grid rang")
	}
	if !c.Rang(10, true) {
		t.Fatal("a new bell did not ring")
	}
}

// A session under the top of the stack rings nothing, and its bell does
// not ring later when it shows.
func TestABellFromASessionThatDoesNotShowIsDropped(t *testing.T) {
	var c bell.Counter
	c.Rang(0, true)
	if c.Rang(1, false) {
		t.Fatal("a hidden session rang")
	}
	if c.Rang(1, true) {
		t.Fatal("the hidden bell rang later")
	}
	if c.Rang(0, true) {
		t.Fatal("a count that went back rang")
	}
}

func TestAFlashLastsFlashTime(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	var f bell.Flash
	if on, next := f.At(t0, bell.FlashTime); on || !next.IsZero() {
		t.Fatalf("before a bell: on=%v next=%v", on, next)
	}
	if !f.Ring(t0) {
		t.Fatal("the first bell did not flash")
	}
	on, next := f.At(t0, bell.FlashTime)
	if !on || !next.Equal(t0.Add(bell.FlashTime)) {
		t.Fatalf("at the bell: on=%v next=%v, want on until %v", on, next, t0.Add(bell.FlashTime))
	}
	if on, next := f.At(t0.Add(bell.FlashTime), bell.FlashTime); on || !next.IsZero() {
		t.Fatalf("at the end: on=%v next=%v", on, next)
	}
}

// A flood of bells, one each millisecond for five seconds, flashes at
// most once in each MinGap, and the window needs no frame between the
// flashes.
func TestAFloodOfBellsFlashesAtMostTwiceASecond(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	var f bell.Flash
	flashes := 0
	for ms := range 5000 {
		if f.Ring(t0.Add(time.Duration(ms) * time.Millisecond)) {
			flashes++
		}
	}
	if want := int(5 * time.Second / bell.MinGap); flashes != want {
		t.Fatalf("%d flashes in 5 s, want %d", flashes, want)
	}
	if bell.FlashTime >= bell.MinGap {
		t.Fatalf("a flash of %v is not over before the next may start, %v later", bell.FlashTime, bell.MinGap)
	}
}
