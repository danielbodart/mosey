package a2ui

import (
	"reflect"
	"testing"
)

// state is ssp.State's method set, restated so that this package keeps
// the shape without importing ssp (G20 (2)). The endpoints in proto and
// the client check it again where they are made.
type state[S any] interface {
	Clone() S
	Equal(other S) bool
	Diff(from S) []byte
	Apply(diff []byte) error
}

var (
	_ state[*Surfaces] = (*Surfaces)(nil)
	_ state[*Events]   = (*Events)(nil)
)

func TestTheEmptyUIStateTakesItsOwnDiff(t *testing.T) {
	a, b := NewSurfaces(), NewSurfaces().Clone()
	if !a.Equal(b) {
		t.Fatal("two empty UI states are not equal")
	}
	if d := b.Diff(a); len(d) != 0 {
		t.Fatalf("the diff between two empty UI states is %x, want empty", d)
	}
	if err := b.Apply(b.Diff(a)); err != nil {
		t.Fatalf("the empty UI state refused its own diff: %v", err)
	}
}

func TestTheEmptyUIStateRefusesAnyByte(t *testing.T) {
	if err := NewSurfaces().Apply([]byte{0}); err == nil {
		t.Fatal("the empty UI state took a diff of one byte")
	}
}

func TestTheEmptyUIEventStreamTakesItsOwnDiff(t *testing.T) {
	a, b := NewEvents(), NewEvents().Clone()
	if !a.Equal(b) {
		t.Fatal("two empty UI event streams are not equal")
	}
	if d := b.Diff(a); len(d) != 0 {
		t.Fatalf("the diff between two empty UI event streams is %x, want empty", d)
	}
	if err := b.Apply(b.Diff(a)); err != nil {
		t.Fatalf("the empty UI event stream refused its own diff: %v", err)
	}
}

func TestTheEmptyUIEventStreamRefusesAnyByte(t *testing.T) {
	if err := NewEvents().Apply([]byte{0x01}); err == nil {
		t.Fatal("the empty UI event stream took a diff of one byte")
	}
}

// A diff from the server is hostile (ssp.State): the UI state takes the
// empty diff, refuses every other, and a refused diff changes nothing.
func FuzzSurfacesApply(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0})
	f.Add([]byte{1, 1, 3, 0, 0, 0})
	f.Fuzz(func(t *testing.T, diff []byte) {
		s := NewSurfaces()
		before := s.Clone()
		err := s.Apply(diff)
		if (err == nil) != (len(diff) == 0) {
			t.Fatalf("Apply(%x) = %v; only the empty diff is taken", diff, err)
		}
		if !reflect.DeepEqual(s, before) || !s.Equal(before) {
			t.Fatal("Apply changed the UI state")
		}
	})
}

// A diff from the client is hostile (ssp.State): the UI event stream
// takes the empty diff, refuses every other, and a refused diff changes
// nothing.
func FuzzEventsApply(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0})
	f.Add([]byte{0, 1, 0x01, 4, 0, 1, 'a', 1})
	f.Fuzz(func(t *testing.T, diff []byte) {
		e := NewEvents()
		before := e.Clone()
		err := e.Apply(diff)
		if (err == nil) != (len(diff) == 0) {
			t.Fatalf("Apply(%x) = %v; only the empty diff is taken", diff, err)
		}
		if !reflect.DeepEqual(e, before) || !e.Equal(before) {
			t.Fatal("Apply changed the UI event stream")
		}
	})
}
