package whitebar

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// R3's notice and a refused file share the bar, in that order; a part
// with nothing to say leaves no separator.
func TestTheBarJoinsTheNoticesThatHaveSomethingToSay(t *testing.T) {
	for _, c := range []struct {
		parts []string
		want  string
	}{
		{nil, ""},
		{[]string{"", ""}, ""},
		{[]string{"mosey: no contact for 15s; reconnecting", ""}, "mosey: no contact for 15s; reconnecting"},
		{[]string{"", "layout: bad"}, "layout: bad"},
		{[]string{"r3", "layout: bad"}, "r3 | layout: bad"},
	} {
		if got := Text(c.parts...); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.parts, got, c.want)
		}
	}
}

// An error may quote the file: the bar keeps its first line, draws no
// control character, and holds one cell a byte.
func TestTheBarDrawsOnlyPrintableASCIIFromTheFirstLine(t *testing.T) {
	got := Text("bad \x1b]0;x\x07 é\nsecond line")
	if want := "bad ?]0;x? ?"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if n := len(Text(strings.Repeat("x", 2*MaxText))); n != MaxText {
		t.Errorf("a long error gave %d bytes, want %d", n, MaxText)
	}
}

func TestTheBarsRowIsReverseVideoAcrossTheWholeWidth(t *testing.T) {
	row := Cells("hi", 4)
	if len(row) != 4 {
		t.Fatalf("%d cells, want 4", len(row))
	}
	for x, c := range row {
		want := ""
		if x < 2 {
			want = "hi"[x : x+1]
		}
		if c.Text != want || c.Width != 1 || c.Style.Attrs&screen.Reverse == 0 {
			t.Errorf("cell %d: %+v", x, c)
		}
	}
	if len(Cells("too long", 3)) != 3 {
		t.Error("a long text was not cut to the row")
	}
}
