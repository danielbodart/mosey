package view

import (
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// tallRows is a List whose rows are a Button, a ChoicePicker of many
// options, a longText field, a DateTimeInput, a Column of two
// CheckBoxes, a Tabs, a TextField of one line and a CheckBox, with the
// stop of each, by its id. A field in a List gives no stop today (Parts),
// so the rows of the fields are made here, as Parts would make them.
func tallRows(t *testing.T) (*Node, map[string]Row) {
	t.Helper()
	var opts []string
	for i := range 60 {
		opts = append(opts, fmt.Sprintf(`{"label":"City %d","value":"c%d"}`, i, i))
	}
	root, _ := Build(surfaceOf(t, a2ui.Remote,
		`{"id":"root","component":"List","children":["go","pick","notes","when","form","tabs","name","ok"]},`+
			`{"id":"go","component":"Button","child":"goText","action":{"event":{"name":"go"}}},{"id":"goText","component":"Text","text":"Go"},`+
			`{"id":"pick","component":"ChoicePicker","label":"City","options":[`+strings.Join(opts, ",")+`],"value":{"@path":"/c"}},`+
			`{"id":"notes","component":"TextField","label":"Notes","value":{"@path":"/n"},"variant":"longText"},`+
			`{"id":"when","component":"DateTimeInput","value":{"@path":"/w"}},`+
			`{"id":"form","component":"Column","children":["first","last"]},`+
			`{"id":"first","component":"CheckBox","label":"First","value":{"@path":"/f"}},`+
			`{"id":"last","component":"CheckBox","label":"Last","value":{"@path":"/l"}},`+
			`{"id":"tabs","component":"Tabs","tabs":[{"title":"A","child":"tabText"}]},{"id":"tabText","component":"Text","text":"a"},`+
			`{"id":"name","component":"TextField","label":"Name","value":{"@path":"/m"}},`+
			`{"id":"ok","component":"CheckBox","label":"OK","value":{"@path":"/o"}}`,
		`{"c":["c0"],"n":"","w":"","f":false,"l":false,"m":"","o":false}`), false)
	parts := Parts(root, AllShown{})
	if len(parts) != 1 || parts[0].List != root {
		t.Fatalf("the List gives %d parts", len(parts))
	}
	rows := map[string]Row{}
	for _, r := range parts[0].Rows {
		rows[r.Node.ID] = r
	}
	for i, c := range root.Children {
		if c.Type == "TextField" || c.Type == "DateTimeInput" {
			rows[c.ID] = row(c, i, AllShown{}, nil)
		}
	}
	return root, rows
}

// The focus of a Button row, a CheckBox row or a field of one line is
// its whole row, so the List scrolls to the row as before B33. The focus
// of a picker, a longText field, a DateTimeInput or a Tabs is a part of
// its row, and so is a stop in a Column.
func TestOnlyAShortStopThatIsItsRowHasTheWholeRowAsItsFocus(t *testing.T) {
	list, rows := tallRows(t)
	want := map[string]bool{"go": true, "pick": false, "notes": false, "when": false, "first": false, "last": false, "tabs": false, "name": true, "ok": true}
	if len(rows) != len(want) {
		t.Fatalf("the List has %d rows, want %d", len(rows), len(want))
	}
	for id, r := range rows {
		if got := FocusIsRow(list, r); got != want[id] {
			t.Errorf("the focus of %s (%s, child %d) is its whole row: %v, want %v", id, r.Node.Type, r.Child, got, want[id])
		}
	}
	if FocusIsRow(nil, rows["go"]) || FocusIsRow(list, Row{Node: rows["go"].Node, Child: 99}) {
		t.Error("a row out of the List is its focus")
	}
}

// A whole row's scroll is as before B33: a row above, or the top row
// shown in part, comes to the top; a row at or after the last place
// comes to the place before it; a row that shows stays.
func TestARowWhoseFocusIsTheWholeRowScrollsAsBefore(t *testing.T) {
	for _, c := range []struct {
		name                  string
		i, first, offset, cnt int
		want                  int
		moves                 bool
	}{
		{"above", 2, 5, 0, 4, 2, true},
		{"the top one in part", 5, 5, 10, 4, 5, true},
		{"in view", 6, 5, 0, 4, 0, false},
		{"the last place", 8, 5, 0, 4, 6, true},
		{"below", 12, 5, 0, 4, 10, true},
		{"one place", 7, 5, 0, 1, 7, true},
	} {
		got, moves := RowInView(c.i, c.first, c.offset, c.cnt)
		if got != c.want || moves != c.moves {
			t.Errorf("%s: row %d goes to %d (%v), want %d (%v)", c.name, c.i, got, moves, c.want, c.moves)
		}
	}
}

// A ChoicePicker of 60 options in a List is a row of 60 options, 40
// pixels each, in a view of 300. As the keys go down through it, the
// List scrolls just enough to keep the focused option in view, not to
// the picker's top.
func TestAListKeepsTheFocusedOptionOfAPickerInItsRowInView(t *testing.T) {
	const view, option, label = 300, 40, 30
	focus := func(i int) Span { return Span{Min: label + i*option, Max: label + (i+1)*option} }
	top := 0
	for i := range 60 {
		top = Reveal(top, focus(i), view)
		f := focus(i)
		if top+f.Min < 0 || top+f.Max > view {
			t.Fatalf("option %d is at %d..%d, out of the view of %d", i, top+f.Min, top+f.Max, view)
		}
		if i == 6 && top != view-f.Max {
			t.Fatalf("option 6, the first below the view, brings the row's top to %d, want %d", top, view-f.Max)
		}
	}
	// Back up: an option that shows does not scroll; one above the
	// view comes to its top.
	if got := Reveal(top, focus(55), view); got != top {
		t.Errorf("option 55, in view, scrolls the row's top from %d to %d", top, got)
	}
	if got := Reveal(top, focus(40), view); got != -focus(40).Min {
		t.Errorf("option 40, above the view, brings the row's top to %d, want %d", got, -focus(40).Min)
	}
}

// A longText field in a List grows with its text, so a tall one has its
// caret's line, at its end, below the view: the List brings that line to
// the bottom, not the field's top to the top.
func TestAListShowsTheCaretLineOfALongTextRow(t *testing.T) {
	const view = 300
	caret := Span{Min: 960, Max: 1000}
	if got := Reveal(0, caret, view); got != view-caret.Max {
		t.Errorf("the row's top goes to %d, want %d", got, view-caret.Max)
	}
	// The field is below the view and does not show: its caret's line
	// comes to the bottom.
	if got := Reveal(view, caret, view); got != view-caret.Max {
		t.Errorf("from below, the row's top goes to %d, want %d", got, view-caret.Max)
	}
}

// A DateTimeInput in a List shows its field above its grid; the field,
// where the cursor is, comes into view, from above or from below.
func TestAListShowsTheFieldOfADateTimeInputRow(t *testing.T) {
	const view = 300
	field := Span{Min: 24, Max: 72}
	if got := Reveal(-field.Max, field, view); got != -field.Min {
		t.Errorf("from above, the row's top goes to %d, want %d", got, -field.Min)
	}
	if got := Reveal(view, field, view); got != view-field.Max {
		t.Errorf("from below, the row's top goes to %d, want %d", got, view-field.Max)
	}
	// Its field shows when the row's top is at 100, under the grid of
	// another row: it stays.
	if got := Reveal(100, field, view); got != 100 {
		t.Errorf("a field that shows moves the row's top to %d", got)
	}
}

// A focus longer than the view shows its start.
func TestAFocusLongerThanTheViewShowsItsStart(t *testing.T) {
	for _, top := range []int{-500, 0, 50, 300} {
		if got := Reveal(top, Span{Min: 100, Max: 500}, 300); got != -100 {
			t.Errorf("from %d the row's top goes to %d, want -100", top, got)
		}
	}
}
