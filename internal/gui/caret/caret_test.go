package caret

import (
	"image"
	"testing"
)

// shape lays out lines of text as a shaper would, each character 10
// pixels wide and each line 20 pixels high (baseline 15), with the
// glyphs of a cluster of several runes, an LF's paragraph break, and
// the last glyph after a final LF. A line of the slice wraps softly into
// the next unless it ends with "\n". A string "é" of 2 runes (e and a
// combining accent) is one cluster of one glyph.
func shape(lines ...[]string) []Glyph {
	var gs []Glyph
	y := 15
	for li, line := range lines {
		x := float32(0)
		for ci, c := range line {
			g := Glyph{X: x, Y: y, Ascent: 15, Descent: 5, ClusterBreak: true, Runes: len([]rune(c))}
			if c == "\n" {
				g.ParagraphBreak = true
			} else {
				g.Advance = 10
			}
			g.LineBreak = ci == len(line)-1
			x += g.Advance
			gs = append(gs, g)
		}
		if len(line) > 0 && line[len(line)-1] == "\n" && li == len(lines)-1 {
			// The shaper's glyph for the empty line after a final LF.
			gs = append(gs, Glyph{Y: y + 20, Ascent: 15, Descent: 5, ClusterBreak: true, LineBreak: true})
		}
		y += 20
	}
	return gs
}

func TestEachRuneHasAPlaceOnItsLine(t *testing.T) {
	ix := Build(shape([]string{"a", "b", "\n"}, []string{"c"}))
	if ix.Runes() != 4 || ix.Lines() != 2 {
		t.Fatalf("%d runes on %d lines", ix.Runes(), ix.Lines())
	}
	for r, want := range []struct {
		x    float32
		line int
	}{{0, 0}, {10, 0}, {20, 0}, {0, 1}, {10, 1}} {
		if x, l := ix.Pos(r); x != want.x || l != want.line {
			t.Errorf("rune %d at %v on line %d, want %v on %d", r, x, l, want.x, want.line)
		}
	}
}

// The runes of one cluster share its advance, as Gio's editor index
// spreads them.
func TestTheRunesOfAClusterShareItsAdvance(t *testing.T) {
	ix := Build(shape([]string{"a", "e\u0301", "b"}))
	for r, want := range []float32{0, 10, 15, 20, 30} {
		if x, _ := ix.Pos(r); x != want {
			t.Errorf("rune %d at %v, want %v", r, x, want)
		}
	}
}

// Where a line wraps, the place belongs to the next line.
func TestTheWrapPlaceIsOnTheNextLine(t *testing.T) {
	ix := Build(shape([]string{"a", " "}, []string{"b"}))
	if x, l := ix.Pos(2); x != 0 || l != 1 {
		t.Errorf("the wrap place is at %v on line %d", x, l)
	}
	if !ix.Line(0).Soft || ix.Line(1).Soft {
		t.Error("the lines' wraps are wrong")
	}
	if ln := ix.Line(0); ln.First != 0 || ln.Last != 1 || ln.End != 20 {
		t.Errorf("line 0 is %+v", ln)
	}
}

func TestAFinalLineEndHasAnEmptyLine(t *testing.T) {
	ix := Build(shape([]string{"a", "\n"}))
	if ix.Lines() != 2 {
		t.Fatalf("%d lines", ix.Lines())
	}
	if x, l := ix.Pos(2); x != 0 || l != 1 {
		t.Errorf("the end is at %v on line %d", x, l)
	}
}

func TestAnEmptyTextHasOnePlace(t *testing.T) {
	ix := Build([]Glyph{{Y: 15, Ascent: 15, Descent: 5, ClusterBreak: true, LineBreak: true}})
	if ix.Runes() != 0 || ix.Lines() != 1 || ix.At(50, 50) != 0 {
		t.Errorf("%d runes on %d lines", ix.Runes(), ix.Lines())
	}
	if c := ix.Caret(0, 2); c != image.Rect(-1, 0, 1, 20) {
		t.Errorf("the caret is %v", c)
	}
	if ix := Build(nil); ix.Runes() != 0 || ix.Lines() != 1 {
		t.Error("no glyphs is no empty text")
	}
}

func TestAPointGivesTheNearestPlace(t *testing.T) {
	ix := Build(shape([]string{"a", "b", "\n"}, []string{"c", "d"}))
	for _, c := range []struct {
		x, y float32
		want int
	}{
		{0, 0, 0}, {4, 10, 0}, {6, 10, 1}, {99, 10, 2}, {-5, 25, 3}, {99, 25, 5}, {12, 999, 4}, {12, -50, 1},
	} {
		if got := ix.At(c.x, c.y); got != c.want {
			t.Errorf("At(%v, %v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
}

func TestASelectionHasARectangleOnEachLine(t *testing.T) {
	ix := Build(shape([]string{"a", "b", "\n"}, []string{"c", "d", "\n"}, []string{"e"}))
	got := ix.Rects(7, 1)
	want := []image.Rectangle{image.Rect(10, 0, 20, 20), image.Rect(0, 20, 20, 40), image.Rect(0, 40, 10, 60)}
	if len(got) != len(want) {
		t.Fatalf("rects %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rect %d is %v, want %v", i, got[i], want[i])
		}
	}
	if ix.Rects(2, 2) != nil {
		t.Error("an empty selection has rects")
	}
}

func TestTabsDrawToTheNextStop(t *testing.T) {
	shown, m := Tabs("a\tb\n\tc", 4)
	if shown != "a   b\n    c" {
		t.Fatalf("shown %q", shown)
	}
	if want := []int{0, 1, 4, 5, 6, 10, 11}; len(m.At) != len(want) {
		t.Fatalf("map %v, want %v", m.At, want)
	}
	for j, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 4: 2, 5: 3, 9: 5, 8: 4, 7: 4, 11: 6} {
		if got := m.FromShown(j); got != want {
			t.Errorf("FromShown(%d) = %d, want %d", j, got, want)
		}
	}
	if m.ToShown(2) != 4 || (Shown{}).ToShown(3) != 3 || (Shown{}).FromShown(3) != 3 {
		t.Error("ToShown")
	}
}

func TestOffsetsCountRunes(t *testing.T) {
	b := []byte("a語c")
	if RuneOffset(b, 4) != 2 || RuneOffset(b, 99) != 3 || ByteOffset(b, 2) != 4 || ByteOffset(b, 9) != 5 {
		t.Error("offsets")
	}
}

// FuzzIndex builds an index from any glyphs, as a shaper could give them
// for a surface's text: it never panics, it has a place for each rune,
// and every answer is a rune offset of the text.
func FuzzIndex(f *testing.F) {
	f.Add([]byte{0x0d, 0x04, 0x01, 0x0f, 0x00})
	f.Add([]byte{0x07, 0x07, 0x0f, 0x00, 0x05})
	f.Fuzz(func(t *testing.T, b []byte) {
		var gs []Glyph
		runes, y := 0, 15
		for i, c := range b {
			g := Glyph{X: float32(i * 7 % 50), Advance: float32(c % 9), Y: y, Ascent: 12, Descent: 4,
				ClusterBreak: c&1 != 0, LineBreak: c&2 != 0, ParagraphBreak: c&4 != 0}
			if g.ClusterBreak {
				g.Runes = int(c>>3) % 4
				runes += g.Runes
			}
			if g.LineBreak {
				y += 20
			}
			gs = append(gs, g)
		}
		ix := Build(gs)
		if ix.Runes() != runes {
			t.Fatalf("%d runes, want %d", ix.Runes(), runes)
		}
		for r := -1; r <= runes+1; r++ {
			_, l := ix.Pos(r)
			if l < 0 || l >= ix.Lines() {
				t.Fatalf("rune %d on line %d of %d", r, l, ix.Lines())
			}
			for _, x := range []float32{-10, 3, 99} {
				if at := ix.At(x, float32(r*9)); at < 0 || at > runes {
					t.Fatalf("At gave %d of %d", at, runes)
				}
			}
			ix.Rects(r, runes-r)
		}
		for l := range ix.Lines() {
			ln := ix.Line(l)
			if ln.First < 0 || ln.Last > runes || ln.First > ln.Last {
				t.Fatalf("line %d is %+v of %d runes", l, ln, runes)
			}
		}
	})
}

// FuzzTabs agrees with the field's text: the map has a place for each
// rune, in order, and FromShown undoes ToShown.
func FuzzTabs(f *testing.F) {
	f.Add("a\tb\n\tc", 4)
	f.Fuzz(func(t *testing.T, s string, stop int) {
		stop = stop%17 + 1
		if stop < 1 {
			stop += 17
		}
		shown, m := Tabs(s, stop)
		n := len([]rune(s))
		if len(m.At) != n+1 || m.At[n] != len([]rune(shown)) {
			t.Fatalf("map %v of %d runes", m.At, n)
		}
		for i := range n + 1 {
			if i > 0 && m.At[i] <= m.At[i-1] {
				t.Fatalf("map %v out of order", m.At)
			}
			if m.FromShown(m.ToShown(i)) != i {
				t.Fatalf("FromShown(ToShown(%d)) = %d", i, m.FromShown(m.ToShown(i)))
			}
		}
	})
}
