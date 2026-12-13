package layout

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

func surface(seq uint64, group string) *a2ui.Surface {
	return &a2ui.Surface{Seq: seq, Group: group}
}

func seqs(ss []*a2ui.Surface) []uint64 {
	var out []uint64
	for _, s := range ss {
		out = append(out, s.Seq)
	}
	return out
}

// ui.md §11: in combined, a group with no place goes to the Surfaces of
// group "".
func TestAGroupWithNoPlaceGoesToTheDefaultPlaceInCombined(t *testing.T) {
	p := Builtin(Combined).Place(slices.Values([]*a2ui.Surface{surface(1, "machines"), surface(2, ""), surface(3, "approvals")}))
	if got := seqs(p.Places["surfaces"]); !slices.Equal(got, []uint64{1, 2, 3}) || len(p.Windows) != 0 {
		t.Errorf("the default place holds %v, windows %v", got, seqs(p.Windows))
	}
}

// ui.md §11: in separate, each surface of a group with no place gets a
// window of its own.
func TestAGroupWithNoPlaceGetsAWindowForEachSurfaceInSeparate(t *testing.T) {
	p := Builtin(Separate).Place(slices.Values([]*a2ui.Surface{surface(4, "sessions"), surface(2, "sessions"), surface(3, "")}))
	if got := seqs(p.Windows); !slices.Equal(got, []uint64{2, 3, 4}) || len(p.Places) != 0 {
		t.Errorf("windows %v, places %v", got, p.Places)
	}
}

// A group with a place goes there, and surfaces in one place stack in the
// order that they were created, whatever the order that they come in
// [G20 (8)].
func TestSurfacesInOnePlaceStackInTheOrderOfSeq(t *testing.T) {
	l := mustParse(t, create("", row("root", "t", "m"), terminal("t"), surfaces("m", "machines")))
	p := l.Place(slices.Values([]*a2ui.Surface{surface(9, "machines"), surface(5, "sessions"), surface(3, "machines"), surface(7, "machines")}))
	if got := seqs(p.Places["m"]); !slices.Equal(got, []uint64{3, 7, 9}) {
		t.Errorf("machines holds %v", got)
	}
	if got := seqs(p.Windows); !slices.Equal(got, []uint64{5}) {
		t.Errorf("windows %v", got)
	}
}

// An unreadable surface keeps its group (ui.md §4.2), so it is placed as
// any other.
func TestAnUnreadableSurfaceIsPlacedByItsGroup(t *testing.T) {
	l := mustParse(t, create(`"mosey_mode":"combined"`, row("root", "t", "d", "m"), terminal("t"), surfaces("d", ""), surfaces("m", "machines")))
	u := surface(1, "machines")
	u.Unreadable = true
	p := l.Place(slices.Values([]*a2ui.Surface{u}))
	if got := seqs(p.Places["m"]); !slices.Equal(got, []uint64{1}) {
		t.Errorf("machines holds %v", got)
	}
}
