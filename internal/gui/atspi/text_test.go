package atspi

import (
	"testing"

	"github.com/danielbodart/mosey/internal/gui/driver"
)

// textModel is a model whose one label has the text s, and that label's
// path.
func textModel(t *testing.T, s string) (*Model, string) {
	m := New("moseygui", "1")
	m.SetWindow(driver.Window{Name: "5", Kind: "surface", Size: driver.Size{W: 100, H: 100}, Surfaces: []driver.Surface{{
		ID: 5, Place: "window", Rect: rect(0, 0, 100, 100), Frame: driver.Frame{Spoken: "local:"},
		Root: &driver.Component{ID: "t", Node: 1, Kind: "Text", Text: s, Enabled: true},
	}}})
	return m, find(t, m, RoleLabel, s)
}

func TestTextOffsetsCountCharactersAndAreClamped(t *testing.T) {
	m, p := textModel(t, "héllo wörld")
	cases := []struct {
		start, end int32
		want       string
	}{
		{0, -1, "héllo wörld"},
		{1, 3, "él"},
		{-5, 2, "hé"},
		{6, 1000, "wörld"},
		{8, 2, ""},
		{1 << 30, -1, ""},
	}
	for _, c := range cases {
		if got := call(t, m, p, IfaceText, "GetText", c.start, c.end).Body[0]; got != c.want {
			t.Errorf("GetText(%d, %d) = %q, want %q", c.start, c.end, got, c.want)
		}
	}
	if got := get(t, m, p, IfaceText, "CharacterCount"); got != int32(11) {
		t.Errorf("count %v", got)
	}
	if got := get(t, m, p, IfaceText, "CaretOffset"); got != int32(-1) {
		t.Errorf("a label's caret %v", got)
	}
	if got := call(t, m, p, IfaceText, "GetCharacterAtOffset", int32(7)).Body[0]; got != int32('ö') {
		t.Errorf("char %v", got)
	}
	if got := call(t, m, p, IfaceText, "GetCharacterAtOffset", int32(11)).Body[0]; got != int32(0) {
		t.Errorf("char past the end %v", got)
	}
}

func TestTextAtABoundary(t *testing.T) {
	m, p := textModel(t, "one two\nthree")
	type piece struct {
		s          string
		start, end int32
	}
	cases := []struct {
		member string
		off    int32
		bt     uint32
		want   piece
	}{
		{"GetTextAtOffset", 1, BoundaryChar, piece{"n", 1, 2}},
		{"GetTextAtOffset", 5, BoundaryWordStart, piece{"two\n", 4, 8}},
		{"GetTextBeforeOffset", 5, BoundaryWordStart, piece{"one ", 0, 4}},
		{"GetTextAfterOffset", 5, BoundaryWordStart, piece{"three", 8, 13}},
		{"GetTextAfterOffset", 9, BoundaryWordStart, piece{"", 9, 9}},
		{"GetTextAtOffset", 2, BoundaryLineStart, piece{"one two\n", 0, 8}},
		{"GetTextAtOffset", 13, BoundaryLineStart, piece{"three", 8, 13}},
		{"GetTextAtOffset", 13, BoundaryChar, piece{"", 13, 13}},
		{"GetTextBeforeOffset", 13, BoundaryChar, piece{"e", 12, 13}},
	}
	for _, c := range cases {
		b := call(t, m, p, IfaceText, c.member, c.off, c.bt).Body
		if got := (piece{b[0].(string), b[1].(int32), b[2].(int32)}); got != c.want {
			t.Errorf("%s(%d, %d) = %+v, want %+v", c.member, c.off, c.bt, got, c.want)
		}
	}
	b := call(t, m, p, IfaceText, "GetStringAtOffset", int32(5), GranularityWord).Body
	if b[0] != "two" || b[1] != int32(4) || b[2] != int32(7) {
		t.Errorf("word %v", b)
	}
	b = call(t, m, p, IfaceText, "GetStringAtOffset", int32(1), GranularityLine).Body
	if b[0] != "one two" || b[1] != int32(0) || b[2] != int32(7) {
		t.Errorf("line %v", b)
	}
}
