package scrollback

import (
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// A history line keeps how it ended, so a view scrolled back gives the
// screen reader the wrapped lines joined (accessibility.md §4.1), and a
// screen row ends as the screen says.
func TestAScrolledBackViewKeepsHowEachLineEnded(t *testing.T) {
	var s Scrollback
	h := screen.History{}.AddWrapped(3, numbered(0, 3), []screen.Wrap{0, screen.WrapSoft})
	s.Add(h)
	// Only the lines not yet added: line 3, padded.
	s.Add(h.AddWrapped(4, numbered(3, 4), []screen.Wrap{screen.WrapSoft | screen.WrapPadded}))
	want := []screen.Wrap{0, screen.WrapSoft, 0, screen.WrapSoft | screen.WrapPadded}
	for i, w := range want {
		if got := s.Row(uint64(i)).Wrap; got != w {
			t.Errorf("row %d ends %v, want %v", i, got, w)
		}
	}
	g := screen.NewGrid(4, 2)
	g.Wraps = []screen.Wrap{screen.WrapSoft}
	if r, ok := s.Line(g, 4); !ok || r.Wrap != screen.WrapSoft {
		t.Errorf("the screen's first row ends %v", r.Wrap)
	}
	if r, _ := s.Line(g, 5); r.Wrap != 0 {
		t.Errorf("the screen's second row ends %v", r.Wrap)
	}
}
