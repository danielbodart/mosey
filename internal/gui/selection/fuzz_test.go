package selection_test

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/screentest"
)

// hostileTexts are cell texts that a valid grid never holds: controls of
// every kind, invalid UTF-8, and the end of bracketed paste. Text must not
// trust its Source (doc.go).
var hostileTexts = []string{
	"", "a", "漢", "\n", "\r", "\t", "\x00", "\x1b[201~", "\x7f", "\u0085", "\u009b",
	"\u009d0;x\u009c", "‮", "⁦", " ", "\xff", "\xc3", "é\x1b", "\xed\xa0\x80",
}

// hostileRows are rows of any width, with any cell text and width,
// numbered from a first row near either end of the uint64 range.
func hostileRows(s *screentest.Source) selection.Rows {
	first := uint64(s.N(64))
	if s.Bool() {
		first = math.MaxUint64 - 64 - first
	}
	r := selection.Rows{First: first}
	for range s.N(12) {
		var row selection.Row
		for range s.N(12) {
			text := hostileTexts[s.N(len(hostileTexts))]
			if s.N(8) == 0 {
				// Raw fuzz bytes as text.
				var b []byte
				for range s.N(6) {
					b = append(b, s.Byte())
				}
				text = string(b)
			}
			row.Cells = append(row.Cells, screen.Cell{Text: text, Width: uint8(s.N(4))})
		}
		if s.Bool() {
			// As the GUI makes a row from the emulator's fact, which a
			// hostile Source need not agree with.
			row = selection.NewRow(row.Cells, screen.Wrap(s.N(4)))
		} else {
			row.Wraps = s.Bool()
		}
		r.Lines = append(r.Lines, row)
	}
	return r
}

func pos(s *screentest.Source, r selection.Rows) selection.Pos {
	p := selection.Pos{Row: r.First + uint64(s.N(16)) - 2, Col: s.N(20) - 4}
	if s.N(8) == 0 {
		p.Col = math.MaxInt
	}
	return p
}

// FuzzSelectionOnHostileRows drives a selection over any rows with any
// presses, drags, cuts and changes to the cells. It never panics, its
// span stays in the rows the Source holds, and its text is valid UTF-8
// with no control character but the newlines it puts between rows. A
// change to a row of the span that showed clears the selection.
func FuzzSelectionOnHostileRows(f *testing.F) {
	f.Add([]byte("seed"))
	f.Add([]byte("\x00\x05\x03\x02\x01\x09\x0a\x0b\x01\x02\x03\x04\x05\x06\x07"))
	f.Add([]byte("\xff\xfe\xfd\xfc\xfb\xfa\xf9\xf8\xf7\xf6\xf5\xf4\xf3\xf2\xf1\xf0"))
	// Rows made by NewRow, soft-wrapped and padded, under a triple click.
	f.Add([]byte("\x00\x06\x04\x00\x01\x01\x03\x04\x01\x03\x02\x01\x01\x03\x00\x03\x01"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := screentest.NewSource(b)
		src := hostileRows(s)
		sel := selection.Selection{}
		if s.Bool() {
			sel.IsWord = selection.WordChars(string(hostileTexts[s.N(len(hostileTexts))]))
		}
		for range 1 + s.N(8) {
			// changed is set when this step writes other text into a
			// row of the span that showed in the step before.
			changed := false
			switch s.N(6) {
			case 5:
				if len(src.Lines) == 0 {
					break
				}
				i := s.N(len(src.Lines))
				line := &src.Lines[i]
				if len(line.Cells) == 0 {
					break
				}
				span, ok := sel.Span(src)
				x := s.N(len(line.Cells))
				// A new slice, so that no earlier Row shares the cells.
				line.Cells = append([]screen.Cell(nil), line.Cells...)
				line.Cells[x].Text += "z"
				n := src.First + uint64(i)
				changed = ok && n >= span.Start.Row && n <= span.End.Row
			case 0, 1:
				sel.Start(pos(s, src), s.N(5))
			case 2:
				sel.Extend(pos(s, src))
			case 3:
				first, end := src.Bounds()
				sel.Keep(first+uint64(s.N(4)), end-uint64(s.N(4)))
			case 4:
				sel.Clear()
			}
			text := sel.Text(src)
			if changed && (text != "" || sel.Active()) {
				t.Fatalf("the text under the selection changed and it copies %q", text)
			}
			if !sel.Active() && text != "" {
				t.Fatalf("no selection copies %q", text)
			}
			if !utf8.ValidString(text) {
				t.Fatalf("invalid UTF-8: %q", text)
			}
			for _, r := range text {
				if r == '\n' || r == '\t' {
					continue
				}
				if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
					t.Fatalf("control %U in %q", r, text)
				}
			}
			if span, ok := sel.Span(src); ok {
				first, end := src.Bounds()
				if span.End.Row < span.Start.Row || span.Start.Row < first || span.End.Row >= end {
					t.Fatalf("span %+v outside rows %d to %d", span, first, end)
				}
			}
		}
	})
}

// FuzzSelectAllAgreesWithAReference selects every row of a valid grid and
// its history, and compares the copy with a plain reading of the cells:
// each character once, blanks as spaces, a soft-wrapped row run on into
// the next whole (but for a padded row's padding), and other rows with
// no trailing blanks and a newline after them.
func FuzzSelectAllAgreesWithAReference(f *testing.F) {
	f.Add([]byte("seed"), uint8(12), uint8(6))
	f.Add([]byte("\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d\x0e\x0f"), uint8(3), uint8(2))
	f.Add([]byte("\xff\xfe\xfd\xfc\xfb\xfa\xf9\xf8\xf7\xf6\xf5\xf4\xf3\xf2\xf1\xf0\xef"), uint8(40), uint8(10))
	f.Fuzz(func(t *testing.T, seed []byte, maxCols, maxRows uint8) {
		s := screentest.NewSource(seed)
		g := s.Grid(1+int(maxCols)%80, 1+int(maxRows)%30)
		screentest.ScrollIntoHistory(g, s.N(4))
		src := selection.FromScreen(g)
		first, end := src.Bounds()

		var b strings.Builder
		for n := first; n < end; n++ {
			var line strings.Builder
			row := src.Row(n)
			var cells []screen.Cell
			if y := int(n - first); y < len(g.History.Lines) {
				cells = g.History.Lines[y]
			} else {
				cells = g.Row(y - len(g.History.Lines))
			}
			w := wrapOf(g, int(n-first))
			if c := cells[len(cells)-1]; w&screen.WrapPadded != 0 && c.Width == 1 && c.Text == "" {
				cells = cells[:len(cells)-1]
			}
			for _, c := range cells {
				switch {
				case c.Width == 0:
				case c.Text == "":
					line.WriteByte(' ')
				default:
					line.WriteString(c.Text)
				}
			}
			if row.Wraps != (w&screen.WrapSoft != 0) {
				t.Fatalf("row %d wraps %v, the grid says %v", n, row.Wraps, w)
			}
			if w&screen.WrapSoft != 0 && n+1 < end {
				b.WriteString(line.String())
				continue
			}
			b.WriteString(strings.TrimRight(line.String(), " "))
			if n+1 < end {
				b.WriteByte('\n')
			}
		}
		want := b.String()

		var sel selection.Selection
		sel.Start(selection.Pos{Row: first}, 1)
		sel.Extend(selection.Pos{Row: end - 1, Col: math.MaxInt})
		if got := sel.Text(src); got != want {
			t.Fatalf("got  %q\nwant %q", got, want)
		}
		// A triple-click drag over the same rows copies the same.
		sel.Start(selection.Pos{Row: end - 1}, 3)
		sel.Extend(selection.Pos{Row: first})
		if got := sel.Text(src); got != want {
			t.Fatalf("lines: got %q", got)
		}
	})
}

// wrapOf is how row i of g's history and then its screen ends.
func wrapOf(g *screen.Grid, i int) screen.Wrap {
	if i < len(g.History.Lines) {
		return g.History.Wrap(i)
	}
	return g.Wrap(i - len(g.History.Lines))
}
