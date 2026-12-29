package view

import (
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// today is the fixed date and time of these tests: Tuesday 29 December
// 2026, 14:05.
var today = Today{Year: 2026, Month: 12, Day: 29, Hour: 14, Minute: 5}

func dateNode(value string) *Node {
	return &Node{Type: "DateTimeInput", HasDate: true, Value: value}
}

func bothNode(value string) *Node {
	return &Node{Type: "DateTimeInput", HasDate: true, HasTime: true, Value: value}
}

// typeIn types s into n's field from its first segment, as the keys do,
// and gives the draft, the segment at the end, and the characters that
// the field refused.
func typeIn(n *Node, s string) (Draft, int, string) {
	d := DraftOf(n, nil, false)
	at := 0
	refused := ""
	for i := 0; i < len(s); i++ {
		var ok bool
		d, at, ok = DateType(n, d, at, s[i])
		if !ok {
			refused += s[i : i+1]
		}
	}
	return d, at, refused
}

// A DateTimeInput shows a date with neither enableDate nor enableTime,
// as A2UI's renderers draw it; its min, max and value resolve as text.
func TestADateTimeInputBuildsItsPartsAndBounds(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c"]},`+
		`{"id":"a","component":"DateTimeInput","label":"When","value":{"@path":"/w"},"min":"2026-01-01","max":{"@path":"/m"}},`+
		`{"id":"b","component":"DateTimeInput","value":"10:00","enableTime":true},`+
		`{"id":"c","component":"DateTimeInput","value":"","enableDate":true,"enableTime":true}`, `{"w":"2026-12-29","m":"2027-06-30"}`)
	root, _ := Build(s, false)
	a, b, c := root.Children[0], root.Children[1], root.Children[2]
	if !a.HasDate || a.HasTime || a.Value != "2026-12-29" || a.Earliest != "2026-01-01" || a.Latest != "2027-06-30" || a.Text != "When" || a.Path.String() != "/w" {
		t.Errorf("a is %+v", a)
	}
	if b.HasDate || !b.HasTime || b.Path != nil {
		t.Errorf("b is %+v", b)
	}
	if !c.HasDate || !c.HasTime || len(Segments(c)) != 5 {
		t.Errorf("c is %+v", c)
	}
}

// A whole ISO 8601 text typed in goes in as written: each segment ends
// when it is whole, and a separator after it does nothing. A digit that
// a segment in part cannot take starts the next segment.
func TestATypedDateGoesInAsWritten(t *testing.T) {
	n := bothNode("")
	d, at, refused := typeIn(n, "2026-12-29T14:30")
	if refused != "" || at != 4 || string(d.Bytes(n)) != "2026-12-29T14:30" {
		t.Errorf("typed %q at %d, refused %q", d.Bytes(n), at, refused)
	}
	if v, ok := DateWrite(n, d); !ok || v != "2026-12-29T14:30" {
		t.Errorf("writes %q, %v", v, ok)
	}
	// "13" is no month, so the 3 starts the day; "x" is no character
	// of a date; "34" is no day, and the day is the last segment.
	d, at, refused = typeIn(dateNode(""), "202613x4")
	if refused != "x4" || at != 2 || string(d.Bytes(dateNode(""))) != "2026-01-3_" {
		t.Errorf("typed %q at %d, refused %q", d.Bytes(dateNode("")), at, refused)
	}
	d, _, _ = typeIn(dateNode(""), "2026-2-")
	if got, _ := DateShown(dateNode(""), d, true); got != "2026-02-DD" {
		t.Errorf("a month ended by a separator shows %q", got)
	}
}

// A draft in part shows with zeros before its digits and its empty
// segments as their letters, with the error edge; it writes nothing. An
// empty field writes "", and a value from the owner that is no date shows
// as it is, with the edge.
func TestADraftInPartShowsTheEdgeAndWritesNothing(t *testing.T) {
	n := bothNode("")
	d, _, _ := typeIn(n, "20261")
	if got, invalid := DateShown(n, d, true); got != "2026-01-DD HH:MM" || !invalid {
		t.Errorf("shows %q, invalid %v", got, invalid)
	}
	if _, ok := DateWrite(n, d); ok {
		t.Error("a draft in part writes")
	}
	if v, ok := DateWrite(n, Draft{}); !ok || v != "" {
		t.Errorf("an empty field writes %q, %v", v, ok)
	}
	o := dateNode("next week")
	if got, invalid := DateShown(o, DraftOf(o, nil, false), false); got != "next week" || !invalid {
		t.Errorf("the owner's text shows %q, invalid %v", got, invalid)
	}
	if got, invalid := DateShown(dateNode(""), Draft{}, false); got != "YYYY-MM-DD" || invalid {
		t.Errorf("an empty field shows %q, invalid %v", got, invalid)
	}
}

// A day that its month does not have is no whole value: it shows the
// edge and writes nothing.
func TestADayPastItsMonthWritesNothing(t *testing.T) {
	n := dateNode("")
	d, _, _ := typeIn(n, "20250229")
	if _, ok := DateWrite(n, d); ok || string(d.Bytes(n)) != "2025-02-2_" {
		t.Errorf("29 February 2025: %q", d.Bytes(n))
	}
	d, _, _ = typeIn(n, "2026-04-31")
	if _, ok := DateWrite(n, d); ok {
		t.Errorf("31 April writes: %q", d.Bytes(n))
	}
}

// A value in the field's form with seconds and a zone keeps them when
// the user changes the date or the time: the field edits the wall clock
// as written, and converts no zone. A value of another form writes in
// the field's own form.
func TestAnEditKeepsTheSecondsAndTheZoneOfTheValue(t *testing.T) {
	n := bothNode("2026-12-29T14:30:15.5+05:30")
	d := DraftOf(n, nil, false)
	d = DateSpin(n, d, 2, 1, today)
	if v, ok := DateWrite(n, d); !ok || v != "2026-12-30T14:30:15.5+05:30" {
		t.Errorf("writes %q, %v", v, ok)
	}
	t1 := &Node{Type: "DateTimeInput", HasTime: true, Value: "2026-12-29T14:30Z"}
	d = DraftOf(t1, nil, false)
	if v, ok := DateWrite(t1, DateSpin(t1, d, 1, -1, today)); !ok || v != "14:29" {
		t.Errorf("a time from a date-time writes %q, %v", v, ok)
	}
	d1 := dateNode("2026-12-29T14:30Z")
	if v, ok := DateWrite(d1, DraftOf(d1, nil, false)); !ok || v != "2026-12-29" {
		t.Errorf("a date from a date-time writes %q, %v", v, ok)
	}
}

// ArrowUp and ArrowDown change the segment under the cursor, round from
// its largest number to its smallest; an empty segment takes today's;
// a day past the new month's end becomes its last day.
func TestUpAndDownChangeTheSegmentUnderTheCursor(t *testing.T) {
	n := bothNode("2026-01-31T23:59")
	d := DraftOf(n, nil, false)
	for _, c := range []struct {
		seg, by int
		want    string
	}{
		{1, 1, "2026-02-28T23:59"}, {1, -1, "2026-12-31T23:59"}, {3, 1, "2026-01-31T00:59"},
		{4, 1, "2026-01-31T23:00"}, {2, 1, "2026-01-01T23:59"}, {0, 1, "2027-01-31T23:59"},
	} {
		if got := string(DateSpin(n, d, c.seg, c.by, today).Bytes(n)); got != c.want {
			t.Errorf("segment %d by %d: %q, want %q", c.seg, c.by, got, c.want)
		}
	}
	e := DateSpin(n, Draft{}, 3, 1, today)
	if got := string(e.Bytes(n)); got != "____-__-__T14:__" {
		t.Errorf("an empty hour takes %q", got)
	}
	leap := dateNode("2024-02-29")
	if got := string(DateSpin(leap, DraftOf(leap, nil, false), 0, 1, today).Bytes(leap)); got != "2025-02-28" {
		t.Errorf("a year after 29 February: %q", got)
	}
}

// Backspace clears the segment under the cursor, and in an empty one
// moves the cursor back.
func TestBackspaceClearsTheSegmentThenMovesBack(t *testing.T) {
	n := dateNode("2026-12-29")
	d := DraftOf(n, nil, false)
	d, at := DateErase(n, d, 2)
	if string(d.Bytes(n)) != "2026-12-__" || at != 2 {
		t.Errorf("%q at %d", d.Bytes(n), at)
	}
	d, at = DateErase(n, d, 2)
	if string(d.Bytes(n)) != "2026-12-__" || at != 1 {
		t.Errorf("%q at %d", d.Bytes(n), at)
	}
}

// The field writes only a value from min to max, on the parts that each
// shares with the value; a min after the max counts as no range, and a
// bound that is no date counts as absent. The grid's days follow the
// same range.
func TestTheFieldWritesOnlyAValueInItsRange(t *testing.T) {
	n := bothNode("")
	n.Earliest, n.Latest = "2026-12-01", "2026-12-31T12:00"
	for s, want := range map[string]bool{
		"2026-11-30T23:59": false, "2026-12-01T00:00": true, "2026-12-31T12:00": true, "2026-12-31T12:01": false,
	} {
		d, _, _ := typeIn(n, s)
		if _, ok := DateWrite(n, d); ok != want {
			t.Errorf("%s writes %v, want %v", s, ok, want)
		}
	}
	if DateAllowed(n, 2026, 11, 30) || !DateAllowed(n, 2026, 12, 31) || DateAllowed(n, 2027, 1, 1) {
		t.Error("the grid's days do not follow the range")
	}
	n.Earliest, n.Latest = "2027-01-01", "2026-01-01"
	if !DateAllowed(n, 2030, 1, 1) {
		t.Error("a min after the max still holds")
	}
	tn := &Node{Type: "DateTimeInput", HasTime: true, Earliest: "09:00", Latest: "soon"}
	d, _, _ := typeIn(tn, "0859")
	if _, ok := DateWrite(tn, d); ok {
		t.Error("a time before min writes")
	}
	d, _, _ = typeIn(tn, "2359")
	if _, ok := DateWrite(tn, d); !ok {
		t.Error("a max that is no time holds")
	}
}

// The grid shows the draft's month, or today's when the draft has no
// year and month; its arrows move the month with the year; a click on a
// day gives the whole date.
func TestTheDayGridShowsAndMovesTheMonth(t *testing.T) {
	n := dateNode("2026-01-31")
	d := DraftOf(n, nil, false)
	if y, m := DateMonth(d, today); y != 2026 || m != 1 {
		t.Errorf("the grid shows %d-%d", y, m)
	}
	if y, m := DateMonth(Draft{}, today); y != 2026 || m != 12 {
		t.Errorf("an empty field's grid shows %d-%d", y, m)
	}
	if got := string(DateShift(n, d, -1, today).Bytes(n)); got != "2025-12-31" {
		t.Errorf("the month before: %q", got)
	}
	if got := string(DateShift(n, d, 1, today).Bytes(n)); got != "2026-02-28" {
		t.Errorf("the month after: %q", got)
	}
	if got := string(DateShift(n, Draft{}, 1, today).Bytes(n)); got != "2027-01-__" {
		t.Errorf("the month after today's: %q", got)
	}
	p := DatePick(n, Draft{}, 2026, 12, 29)
	if !DateChosen(p, 2026, 12, 29) || DateChosen(p, 2026, 12, 28) {
		t.Error("the picked day is not the chosen one")
	}
}

// A draft goes to the copy as text and comes back the same; a text of
// another form, such as a date's draft at a time's field, gives the
// value's draft.
func TestADraftRoundTripsThroughItsBytes(t *testing.T) {
	n := bothNode("2026-12-29T14:30")
	d, _, _ := typeIn(n, "2026-1")
	if got := DraftOf(n, d.Bytes(n), true); got != d {
		t.Errorf("%q reads back as %q", d.Bytes(n), got.Bytes(n))
	}
	if got := DraftOf(n, []byte("2026-12-29"), true); string(got.Bytes(n)) != "2026-12-29T14:30" {
		t.Errorf("a draft of another form reads as %q", got.Bytes(n))
	}
}

// The keys of a DateTimeInput move its cursor and spin its segments
// (ui.md §12), and Enter goes on to mosey_keys.
func TestADateTimeInputsKeysMoveTheCursorAndSpin(t *testing.T) {
	n := bothNode("")
	n.Key = 7
	parts := []Part{{Rows: []Row{{Node: n, Active: -1}}}}
	sel := On(n)
	for k, want := range map[string]int{"ArrowRight": 2, "ArrowLeft": 0, "End": 4, "Home": 0} {
		if st := Select(parts, Selection{Key: 7, Set: true, Item: 1}, k, 1); !st.Taken || st.Sel.Item != want {
			t.Errorf("%s from the month: %+v, want item %d", k, st, want)
		}
	}
	if st := Select(parts, sel, "ArrowLeft", 1); st.Sel.Item != 0 {
		t.Errorf("ArrowLeft at the first segment: %+v", st)
	}
	if st := Select(parts, sel, "ArrowUp", 1); !st.Taken || st.Spin != n || st.By != 1 {
		t.Errorf("ArrowUp: %+v", st)
	}
	if st := Select(parts, sel, "ArrowDown", 1); st.Spin != n || st.By != -1 {
		t.Errorf("ArrowDown: %+v", st)
	}
	if st := Select(parts, sel, "Enter", 1); st.Taken {
		t.Errorf("Enter is taken: %+v", st)
	}
	if got := Initial(parts); got != sel {
		t.Errorf("a surface with a DateTimeInput starts at %+v", got)
	}
}
