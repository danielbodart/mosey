package render_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/screentest"
)

// textGrid is a grid of cols by rows with each row's text from the left.
func textGrid(cols int, rows ...string) *screen.Grid {
	g := screen.NewGrid(cols, len(rows))
	for y, s := range rows {
		x := 0
		for _, r := range s {
			if r != ' ' {
				g.SetCell(x, y, screen.Cell{Text: string(r), Width: 1})
			}
			x++
		}
	}
	return g
}

// drawOn draws each grid in turn on a terminal of the grids' size that
// the renderer knows the size of, as the client tells it, and gives the
// terminal and the bytes of the last frame. Each frame must show its
// grid.
func drawOn(t *testing.T, cols, rows int, grids ...*screen.Grid) (*term, []byte) {
	t.Helper()
	tm := newTerm(t, cols, rows)
	r := render.New(tm, allCaps)
	if err := r.Enter(); err != nil {
		t.Fatal(err)
	}
	r.Resize(cols, rows)
	for i, g := range grids {
		tm.out.Reset()
		if err := r.Render(g); err != nil {
			t.Fatal(err)
		}
		if err := checkAlphabet(tm.out.Bytes(), true); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if gc, gr := g.Size(); gc == cols && gr == rows {
			if err := sameScreen(tm.screen(t), shown(g)); err != nil {
				t.Fatalf("frame %d: %v", i, err)
			}
		}
	}
	return tm, tm.out.Bytes()
}

// A soft-wrapped row is written across its end with autowrap on, so the
// local terminal wraps it itself and keeps the line whole for its own
// copy [D: Dan, 2026-12-29]. A full row that ends hard stays hard.
func TestASoftWrappedRowRunsIntoTheNextRowInTheLocalTerminal(t *testing.T) {
	g := textGrid(5, "echo ", "hello", "abcde", "x")
	g.Wraps = []screen.Wrap{screen.WrapSoft}
	tm, _ := drawOn(t, 5, 4, g)
	local := tm.screen(t)
	if local.Wrap(0) != screen.WrapSoft {
		t.Errorf("the local row 0 ends %v, want a soft wrap", local.Wrap(0))
	}
	for y := 1; y < 4; y++ {
		if local.Wrap(y) != 0 {
			t.Errorf("the local row %d ends %v, want a hard end", y, local.Wrap(y))
		}
	}
}

// A row that wrapped and then ends hard, as after a clear of the line,
// ends hard on the local terminal too: an EL from its last character
// ends it there.
func TestARowThatNoLongerWrapsEndsHardInTheLocalTerminal(t *testing.T) {
	a := textGrid(5, "abcde", "fgh", "")
	a.Wraps = []screen.Wrap{screen.WrapSoft}
	b := textGrid(5, "abcde", "fgh", "")
	tm, _ := drawOn(t, 5, 3, a, b)
	if w := tm.screen(t).Wrap(0); w != 0 {
		t.Errorf("the local row 0 ends %v, want a hard end", w)
	}
}

// Typing on the second row of a wrapped line writes no join again: the
// terminal keeps the wrap while other cells change.
func TestTypingOnAWrappedLineDoesNotRewriteTheWrap(t *testing.T) {
	a := textGrid(5, "$ ech", "o hi", "")
	a.Wraps = []screen.Wrap{screen.WrapSoft}
	b := textGrid(5, "$ ech", "o hi!", "")
	b.Wraps = a.Wraps
	tm, out := drawOn(t, 5, 3, a, b)
	if bytes.Contains(out, []byte("\x1b[?7h")) {
		t.Errorf("a key on the wrapped line wrote a join again: %q", out)
	}
	if w := tm.screen(t).Wrap(0); w != screen.WrapSoft {
		t.Errorf("the local row 0 ends %v after the key, want a soft wrap", w)
	}
}

// A change to the cells at the wrap writes the join again, so the
// terminal keeps the wrap and shows the new cells.
func TestAChangeAtTheWrapWritesTheJoinAgain(t *testing.T) {
	a := textGrid(5, "abcde", "fgh", "")
	a.Wraps = []screen.Wrap{screen.WrapSoft}
	b := textGrid(5, "abcdX", "Ygh", "")
	b.Wraps = a.Wraps
	tm, _ := drawOn(t, 5, 3, a, b)
	if w := tm.screen(t).Wrap(0); w != screen.WrapSoft {
		t.Errorf("the local row 0 ends %v, want a soft wrap", w)
	}
}

// The last row never runs on: a wrap there would scroll the local
// terminal.
func TestTheLastRowDoesNotWrapInTheLocalTerminal(t *testing.T) {
	g := textGrid(4, "abcd", "efgh")
	g.Wraps = []screen.Wrap{screen.WrapSoft, screen.WrapSoft}
	tm, _ := drawOn(t, 4, 2, g)
	local := tm.screen(t)
	if local.Wrap(0) != screen.WrapSoft || local.Wrap(1) != 0 {
		t.Errorf("the local rows end %v, want soft then hard", local.Wraps)
	}
}

// When the renderer is not sure of the terminal's width, or the last
// character's width, or the next row starts with a wide character that a
// row's padding made room for, it places the rows as before, and the
// local terminal has a hard end there.
func TestARowIsPlacedAsBeforeWhenAWrapIsNotSure(t *testing.T) {
	t.Run("a wider terminal", func(t *testing.T) {
		g := textGrid(4, "abcd", "ef")
		g.Wraps = []screen.Wrap{screen.WrapSoft}
		tm, _ := drawOn(t, 6, 2, g)
		if w := tm.screen(t).Wrap(0); w != 0 {
			t.Errorf("row 0 ends %v on a wider terminal", w)
		}
	})
	t.Run("a size not known", func(t *testing.T) {
		g := textGrid(4, "abcd", "ef")
		g.Wraps = []screen.Wrap{screen.WrapSoft}
		tm := newTerm(t, 4, 2)
		r := render.New(tm, allCaps)
		if err := r.Enter(); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(g); err != nil {
			t.Fatal(err)
		}
		if w := tm.screen(t).Wrap(0); w != 0 {
			t.Errorf("row 0 ends %v with no size known", w)
		}
	})
	t.Run("a last character that is not ASCII", func(t *testing.T) {
		g := textGrid(4, "abcé", "ef")
		g.Wraps = []screen.Wrap{screen.WrapSoft}
		tm, _ := drawOn(t, 4, 2, g)
		if w := tm.screen(t).Wrap(0); w != 0 {
			t.Errorf("row 0 ends %v after é", w)
		}
	})
	t.Run("a padded row", func(t *testing.T) {
		g := textGrid(4, "abc", "")
		g.SetCell(0, 1, screen.Cell{Text: "漢", Width: 2})
		g.SetCell(1, 1, screen.Cell{Width: 0})
		g.Wraps = []screen.Wrap{screen.WrapSoft | screen.WrapPadded}
		tm, _ := drawOn(t, 4, 2, g)
		if w := tm.screen(t).Wrap(0); w != 0 {
			t.Errorf("the padded row ends %v", w)
		}
	})
}

// A wide character at the start of the next row runs on after the wrap.
func TestAWideCharacterRunsOnAfterAWrap(t *testing.T) {
	g := textGrid(4, "abcd", "")
	g.SetCell(0, 1, screen.Cell{Text: "漢", Width: 2})
	g.SetCell(1, 1, screen.Cell{Width: 0})
	g.SetCell(2, 1, screen.Cell{Text: "x", Width: 1})
	g.Wraps = []screen.Wrap{screen.WrapSoft}
	tm, _ := drawOn(t, 4, 2, g)
	if w := tm.screen(t).Wrap(0); w != screen.WrapSoft {
		t.Errorf("row 0 ends %v", w)
	}
}

// localWraps is how the renderer's rule says each row of g ends on a
// terminal of g's size: soft where the grid's row is soft, not padded,
// not the last, and ends in one ASCII byte or a blank.
func localWraps(g *screen.Grid) []screen.Wrap {
	cols, rows := g.Size()
	ws := make([]screen.Wrap, rows)
	for y := range rows - 1 {
		c := g.Cell(cols-1, y)
		ascii := c.Width == 1 && (c.Text == "" || len(c.Text) == 1 && c.Text[0] > 0x20 && c.Text[0] < 0x7f)
		if g.Wrap(y) == screen.WrapSoft && ascii {
			ws[y] = screen.WrapSoft
		}
	}
	return ws
}

// Random frames with random wraps round-trip through a terminal of their
// size: each shows its cells, and each row ends on the terminal as the
// renderer's rule says, across diffs that change the wraps.
func TestRandomWrappedFramesKeepTheirWrapsInTheLocalTerminal(t *testing.T) {
	for seed := range 200 {
		s := screentest.Seeded(uint64(seed))
		withWraps := func(g *screen.Grid) *screen.Grid {
			g = agreeable(g)
			_, rows := g.Size()
			g.Wraps = s.Wraps(rows)
			return g
		}
		grids := []*screen.Grid{withWraps(s.Grid(12, 8))}
		for range 6 {
			grids = append(grids, withWraps(s.Next(grids[len(grids)-1], 12, 8)))
		}
		t.Run(fmt.Sprint(seed), func(t *testing.T) { renderAtSize(t, grids...) })
	}
}

// renderAtSize draws each grid in turn on a terminal of its size that the
// renderer knows the size of, as the client tells it. Each frame must be
// in the alphabet and show its grid, and each row must end on the
// terminal as localWraps says.
func renderAtSize(t *testing.T, grids ...*screen.Grid) {
	t.Helper()
	cols, rows := grids[0].Size()
	tm := newTerm(t, cols, rows)
	r := render.New(tm, allCaps)
	if err := r.Enter(); err != nil {
		t.Fatal(err)
	}
	r.Resize(cols, rows)
	for i, g := range grids {
		if gc, gr := g.Size(); gc != cols || gr != rows {
			cols, rows = gc, gr
			tm.e.Resize(cols, rows)
			r.Resize(cols, rows)
		}
		tm.out.Reset()
		if err := r.Render(g); err != nil {
			t.Fatal(err)
		}
		if err := checkAlphabet(tm.out.Bytes(), true); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		local := tm.screen(t)
		if err := sameScreen(local, shown(g)); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		want := localWraps(g)
		for y := range rows {
			if got := local.Wrap(y); got != want[y] {
				t.Fatalf("frame %d: row %d ends %v, want %v (grid %v, %dx%d)\nout %q", i, y, got, want[y], g.Wraps, cols, rows, tm.out.Bytes())
			}
		}
	}
}
