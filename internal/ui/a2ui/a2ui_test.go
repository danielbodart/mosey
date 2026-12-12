package a2ui

import (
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
