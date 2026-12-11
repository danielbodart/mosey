package layers

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/spikes/s14-key-echo/ssp"
)

// room is the endpoint's Room without jumped (ui.md §3.5).
var room = ssp.Room{Fragment: 1152, Burst: 18747}

func filled(n int, b byte) []byte { return bytes.Repeat([]byte{b}, n) }

// versions is acked = latest = a state with a grid, and pending, a clone,
// with the policy given.
func versions(pol *Policy) (acked, latest, pending *State) {
	acked = New(screen.NewGrid(80, 24), pol)
	return acked, acked.Clone(), acked.Clone()
}

func write(g *screen.Grid, x int, text string) {
	for i, r := range text {
		g.SetCell(x+i, 0, screen.Cell{Text: string(r), Width: 1})
	}
}

func TestTheTerminalIsAlwaysPendingsEvenInTheHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		pol.Typed(time.Now())
		write(pending.Terminal(), 0, "hello")
		pending.SetSurface(1, filled(MaxSurface, 'x'), time.Now())
		next, _ := pending.Fit(acked, latest, room)
		if !next.Terminal().Equal(pending.Terminal()) {
			t.Error("next's terminal is not pending's")
		}
		if next.Surface(1) != nil {
			t.Error("a 16 KiB surface went in the hold")
		}
	})
}

func TestTheUIStartsAsLatestsSoAVersionNeverGoesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		latest.SetSurface(1, filled(4000, 'a'), time.Now())
		pending = latest.Clone()
		pending.SetSurface(1, filled(4000, 'b'), time.Now())
		pol.Typed(time.Now())
		next, _ := pending.Fit(acked, latest, room)
		if !bytes.Equal(next.Surface(1), latest.Surface(1)) {
			t.Errorf("next holds surface 1 as %q..., want latest's", next.Surface(1)[:1])
		}
	})
}

func TestInTheHoldTheRoomIsOneFragmentAndOutOfItOneBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		pending.SetSurface(1, filled(500, 's'), time.Now())
		pending.SetSurface(2, filled(2000, 'l'), time.Now())
		pol.Typed(time.Now())
		next, retry := pending.Fit(acked, latest, room)
		if next.Surface(1) == nil || next.Surface(2) != nil {
			t.Fatalf("in the hold: small %v, large %v; want only the small change", next.Surface(1) != nil, next.Surface(2) != nil)
		}
		if want := time.Now().Add(time.Second); !retry.Equal(want) {
			t.Errorf("retry %v, want the end of the hold %v", retry, want)
		}
		time.Sleep(time.Second)
		next, _ = pending.Fit(acked, next, room)
		if next.Surface(2) == nil {
			t.Error("out of the hold the 2,000-byte change did not go")
		}
	})
}

func TestASurfaceChangeGoesWholeOrNotAtAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: 0, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		// Two changes that do not fit one burst together.
		pending.SetSurface(1, filled(MaxSurface, 'a'), time.Now())
		pending.SetSurface(2, filled(MaxSurface, 'b'), time.Now())
		next, _ := pending.Fit(acked, latest, room)
		for id := uint8(1); id <= 2; id++ {
			if got := next.Surface(id); got != nil && !bytes.Equal(got, pending.Surface(id)) {
				t.Errorf("surface %d went in part", id)
			}
		}
		if next.Surface(1) == nil || next.Surface(2) != nil {
			t.Errorf("want the older change alone in the first version")
		}
	})
}

func TestAChangeThatWaitedUIStarveGoesAnywayOutOfTheHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: 0, Starve: 2 * time.Second}
		acked, _, _ := versions(pol)
		// latest holds a large change that is not acked, so the diff from
		// acked fills the room and no new change fits.
		latest := acked.Clone()
		latest.SetSurface(1, filled(MaxSurface, 'a'), time.Now())
		pending := latest.Clone()
		pending.SetSurface(2, filled(4000, 'b'), time.Now())
		next, retry := pending.Fit(acked, latest, room)
		if next.Surface(2) != nil {
			t.Fatal("the change went before it starved")
		}
		if want := time.Now().Add(2 * time.Second); !retry.Equal(want) {
			t.Errorf("retry %v, want the starve time %v", retry, want)
		}
		time.Sleep(2 * time.Second)
		next, _ = pending.Fit(acked, latest, room)
		if next.Surface(2) == nil {
			t.Error("the change did not go once it had waited UIStarve")
		}
		if _, starved := pol.Counts(); starved != 1 {
			t.Errorf("starved %d, want 1", starved)
		}
	})
}

func TestInTheHoldAChangeDoesNotStarve(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: time.Second}
		acked, latest, pending := versions(pol)
		pending.SetSurface(1, filled(4000, 'b'), time.Now())
		for range 10 {
			pol.Typed(time.Now())
			if next, _ := pending.Fit(acked, latest, room); next.Surface(1) != nil {
				t.Fatal("a change went in the hold")
			}
			time.Sleep(500 * time.Millisecond)
		}
	})
}

func TestALargeChangeStartsAHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		pending.SetSurface(1, filled(4000, 'a'), time.Now())
		next, _ := pending.Fit(acked, latest, room)
		if next.Surface(1) == nil {
			t.Fatal("the first large change did not go")
		}
		// Acked now: the next large change waits for the hold to end.
		pending.SetSurface(2, filled(4000, 'b'), time.Now())
		if n2, _ := pending.Fit(next, next, room); n2.Surface(2) != nil {
			t.Error("a second large change went in the hold the first started")
		}
	})
}

func TestTheRoomCountsRawBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: time.Second, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		// 2,000 zeros compress to a few bytes, but the room counts 2,000.
		pending.SetSurface(1, make([]byte, 2000), time.Now())
		pol.Typed(time.Now())
		if next, _ := pending.Fit(acked, latest, room); next.Surface(1) != nil {
			t.Error("a 2,000-byte change went in the hold because it compresses well")
		}
	})
}

func TestNextSharesNothingWithPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pol := &Policy{Fit: true, Hold: 0, Starve: 5 * time.Second}
		acked, latest, pending := versions(pol)
		write(pending.Terminal(), 0, "ab")
		pending.SetSurface(1, filled(10, 'a'), time.Now())
		next, _ := pending.Fit(acked, latest, room)
		before := next.Clone()
		write(pending.Terminal(), 0, "zz")
		pending.SetSurface(1, filled(10, 'z'), time.Now())
		pending.SetSurface(2, filled(10, 'y'), time.Now())
		if !next.Equal(before) {
			t.Error("a change to pending after the fit changed next")
		}
	})
}

func TestWithoutTheFitPendingGoesWhole(t *testing.T) {
	acked, latest, pending := versions(&Policy{})
	pending.SetSurface(1, filled(MaxSurface, 'a'), time.Now())
	pending.SetSurface(2, filled(MaxSurface, 'b'), time.Now())
	if next, retry := pending.Fit(acked, latest, room); !next.Equal(pending) || !retry.IsZero() {
		t.Error("without the fit, next is not pending whole")
	}
}

func TestADiffAppliesToTheVersionItWasMadeFrom(t *testing.T) {
	from := New(screen.NewGrid(80, 24), nil)
	to := from.Clone()
	write(to.Terminal(), 3, "echo")
	to.SetSurface(1, filled(33, 'p'), time.Now())
	to.SetSurface(7, filled(MaxSurface, 'L'), time.Now())
	d := to.Diff(from)
	if got, want := len(d), diffLen(len(to.Terminal().Diff(from.Terminal())), from.ui, to.ui); got != want {
		t.Errorf("diff is %d bytes, diffLen says %d", got, want)
	}
	client := New(screen.NewGrid(0, 0), nil)
	client0 := New(screen.NewGrid(0, 0), nil)
	if err := client.Apply(from.Diff(client0)); err != nil {
		t.Fatal(err)
	}
	if err := client.Apply(d); err != nil {
		t.Fatal(err)
	}
	if !client.Equal(to) {
		t.Error("the client is not the version the diff was made towards")
	}
	if id := to.Diff(to); len(id) != 1 || id[0] != 0 {
		t.Errorf("the identity diff is %x, want 00", id)
	}
}

func TestARefusedDiffChangesNothing(t *testing.T) {
	from := New(screen.NewGrid(80, 24), nil)
	to := from.Clone()
	write(to.Terminal(), 0, "x")
	to.SetSurface(1, filled(40, 'p'), time.Now())
	good := to.Diff(New(screen.NewGrid(0, 0), nil))
	for _, bad := range [][]byte{
		{9},                         // count over MaxSubStates
		{1, 2, 0x05, 0},             // unknown critical id
		{2, 2, 0x02, 0, 2, 0x01, 0}, // ids out of order
		append(good[:len(good)-1:len(good)-1], 0xff, 0xff), // a record past the end
		append(append([]byte(nil), good...), 0),            // bytes after the records
	} {
		c := New(screen.NewGrid(0, 0), nil)
		before := c.Clone()
		if err := c.Apply(bad); err == nil {
			t.Errorf("Apply(%x) = nil, want an error", bad)
		}
		if !c.Equal(before) {
			t.Errorf("Apply(%x) changed the state", bad)
		}
	}
}
