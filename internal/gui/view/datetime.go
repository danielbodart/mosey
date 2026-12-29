package view

import (
	"strconv"

	"github.com/danielbodart/mosey/internal/ui/datetime"
)

// A DateTimeInput (§4.1 of plans/base-catalog-and-themes.md) is "a strict
// typed field (YYYY-MM-DD, HH:MM), and a day grid inside the surface, not
// a popover", where "Up and Down change the part under the cursor". This
// file holds its arithmetic as pure functions, so that the keys, the
// pointer and the driver make the same values, as slider.go does for a
// Slider.
//
// The field is a row of segments: the year, the month and the day, and
// the hours and the minutes, as HTML's date and time inputs draw them in
// a browser. The selection's Item is the segment under the cursor. While
// the user enters a value, its segments are a Draft, which the renderer
// keeps in its copy of the data model (fieldedit.EditDate), so that the
// owner's write drops it as it drops a TextField's text. The field writes
// only a whole value in the range, or "" when the user clears every
// segment (DateWrite); else it shows the error edge, as a number
// TextField does.

// Segment is one segment of a DateTimeInput's field.
type Segment uint8

// The segments, in the order in which they draw.
const (
	SegYear Segment = iota
	SegMonth
	SegDay
	SegHour
	SegMinute
	segments
)

// segWidth is the digits of each segment, and segName its name in the
// driver's tree and the key log.
var (
	segWidth = [segments]int{4, 2, 2, 2, 2}
	segName  = [segments]string{"year", "month", "day", "hour", "minute"}
	// segHolder is what an empty segment shows: the letters of ISO
	// 8601's own notation [ISO 8601 §3.2: YYYY, MM, DD, hh, mm], with
	// the hours and the minutes in upper case, as the plan writes them.
	segHolder = [segments]string{"YYYY", "MM", "DD", "HH", "MM"}
)

// Name is s's name: "year", "month", "day", "hour" or "minute".
func (s Segment) Name() string {
	if s < segments {
		return segName[s]
	}
	return ""
}

// Segments are the segments of n's field, in order: the date's, the
// time's, or both.
func Segments(n *Node) []Segment {
	var out []Segment
	if n.HasDate {
		out = append(out, SegYear, SegMonth, SegDay)
	}
	if n.HasTime {
		out = append(out, SegHour, SegMinute)
	}
	return out
}

// Today is the local date and time that a DateTimeInput starts from:
// the month that its day grid shows with no value, the mark of today in
// the grid, and the value of an empty segment that ArrowUp or ArrowDown
// fills. moseygui makes it from the clock in the time zone that main
// read (userenv.Host.Zone); a test gives a fixed one.
type Today struct{ Year, Month, Day, Hour, Minute int }

// Draft is what the user entered in a DateTimeInput: the digits of each
// segment, at most its width. A segment with all its digits is whole;
// one with none is empty.
type Draft struct {
	digits [segments]string
}

// whole says whether segment s has all its digits.
func (d Draft) whole(s Segment) bool { return len(d.digits[s]) == segWidth[s] }

// value is segment s's number, or 0 when it is empty.
func (d Draft) value(s Segment) int {
	v, _ := strconv.Atoi(d.digits[s])
	return v
}

// set makes segment s the number v, with all its digits.
func (d *Draft) set(s Segment, v int) {
	b := strconv.AppendInt(nil, int64(v), 10)
	for len(b) < segWidth[s] {
		b = append([]byte{'0'}, b...)
	}
	d.digits[s] = string(b)
}

// empty says whether no segment of n has a digit.
func (d Draft) empty(n *Node) bool {
	for _, s := range Segments(n) {
		if d.digits[s] != "" {
			return false
		}
	}
	return true
}

// Bytes is d as the renderer's copy keeps it: each segment of n padded to
// its width with '_', joined as ISO 8601 writes them, with a "T" between
// the date and the time, for example "2026-1_-__T__:__".
func (d Draft) Bytes(n *Node) []byte {
	var b []byte
	for i, s := range Segments(n) {
		if i > 0 {
			b = append(b, sep(s))
		}
		b = append(b, d.digits[s]...)
		for j := len(d.digits[s]); j < segWidth[s]; j++ {
			b = append(b, '_')
		}
	}
	return b
}

// sep is the character before segment s.
func sep(s Segment) byte {
	switch s {
	case SegHour:
		return 'T'
	case SegMinute:
		return ':'
	}
	return '-'
}

// DraftOf is the draft that n's field shows: text, when the copy has a
// draft (has) in n's form, else the parts of n's value that the field
// has. A value that datetime.Parse does not read gives an empty draft.
func DraftOf(n *Node, text []byte, has bool) Draft {
	if has {
		if d, ok := parseDraft(n, text); ok {
			return d
		}
	}
	var d Draft
	v, ok := datetime.Parse(n.Value)
	if !ok {
		return d
	}
	if n.HasDate && v.HasDate {
		d.set(SegYear, v.Year)
		d.set(SegMonth, v.Month)
		d.set(SegDay, v.Day)
	}
	if n.HasTime && v.HasTime {
		d.set(SegHour, v.Hour)
		d.set(SegMinute, v.Minute)
	}
	return d
}

// parseDraft reads b, as Bytes writes it for n, or says false.
func parseDraft(n *Node, b []byte) (Draft, bool) {
	var d Draft
	i := 0
	for j, s := range Segments(n) {
		if j > 0 {
			if i >= len(b) || b[i] != sep(s) {
				return Draft{}, false
			}
			i++
		}
		if i+segWidth[s] > len(b) {
			return Draft{}, false
		}
		seg := b[i : i+segWidth[s]]
		k := 0
		for k < len(seg) && seg[k] >= '0' && seg[k] <= '9' {
			k++
		}
		for _, c := range seg[k:] {
			if c != '_' {
				return Draft{}, false
			}
		}
		d.digits[s] = string(seg[:k])
		i += segWidth[s]
	}
	return d, i == len(b)
}

// segMax is the largest number that segment s can be, with the year and
// the month that d has, when it has them.
func (d Draft) segMax(s Segment) int {
	switch s {
	case SegYear:
		return 9999
	case SegMonth:
		return 12
	case SegDay:
		if d.whole(SegYear) && d.whole(SegMonth) {
			return datetime.DaysIn(d.value(SegYear), max(d.value(SegMonth), 1))
		}
		return 31
	case SegHour:
		return 23
	}
	return 59
}

// segMin is the smallest number that segment s can be.
func segMin(s Segment) int {
	if s == SegMonth || s == SegDay {
		return 1
	}
	return 0
}

// DateType is what the character c, typed at segment i of n's field, does
// to d: the draft after it, the segment that the cursor is at then, and
// whether the field takes c. A digit goes at the end of the segment, or
// starts it again when it is whole. A digit that would make the
// segment's number too large ends a segment in part and goes to the
// next segment; else it is refused. When the segment is whole, or
// no digit more could fit, it is padded with zeros and the cursor goes
// on to the next segment, as HTML's date inputs do in a browser. A
// separator ('-', ':', 'T', '/', '.' or a space) ends a segment that has
// a digit, the same way, and does nothing in an empty one, so that a
// whole ISO 8601 text typed in goes in as written. Any other character
// is refused.
func DateType(n *Node, d Draft, i int, c byte) (Draft, int, bool) {
	segs := Segments(n)
	if i < 0 || i >= len(segs) {
		return d, i, false
	}
	s := segs[i]
	next := min(i+1, len(segs)-1)
	switch {
	case c >= '0' && c <= '9':
		digits := d.digits[s]
		if len(digits) == segWidth[s] {
			digits = ""
		}
		digits += string(c)
		v, _ := strconv.Atoi(digits)
		if v > d.segMax(s) || len(digits) == segWidth[s] && v < segMin(s) {
			// A digit that the segment in part cannot take ends it, and
			// starts the next one, as a browser's date input takes
			// "13" in the month as January and a day that starts with
			// 3.
			if was := d.digits[s]; was != "" && len(was) < segWidth[s] && d.value(s) >= segMin(s) && i+1 < len(segs) {
				d.set(s, d.value(s))
				return DateType(n, d, i+1, c)
			}
			return d, i, false
		}
		d.digits[s] = digits
		if len(digits) == segWidth[s] || v*10 > d.segMax(s) {
			if v >= segMin(s) {
				d.set(s, v)
				return d, next, true
			}
		}
		return d, i, true
	case c == '-' || c == ':' || c == 'T' || c == 't' || c == '/' || c == '.' || c == ' ':
		if d.digits[s] == "" {
			return d, i, true
		}
		if v := d.value(s); v >= segMin(s) {
			d.set(s, v)
			return d, next, true
		}
		return d, i, true
	}
	return d, i, false
}

// DateErase is what Backspace at segment i does to d: it clears the
// segment, or in an empty one moves the cursor to the segment before.
func DateErase(n *Node, d Draft, i int) (Draft, int) {
	segs := Segments(n)
	if i < 0 || i >= len(segs) {
		return d, i
	}
	if d.digits[segs[i]] == "" {
		return d, max(i-1, 0)
	}
	d.digits[segs[i]] = ""
	return d, i
}

// DateSpin is what ArrowUp (by 1) or ArrowDown (by -1) at segment i does
// to d: the segment's number goes up or down by one, round from its
// largest to its smallest, as HTML's date inputs do; the year stops at
// 0 and 9999. An empty segment takes today's number. A day past its
// month's end, after the month or the year changed, becomes the month's
// last day, so that the value stays whole.
func DateSpin(n *Node, d Draft, i int, by int, today Today) Draft {
	segs := Segments(n)
	if i < 0 || i >= len(segs) {
		return d
	}
	s := segs[i]
	if d.digits[s] == "" {
		d.set(s, [segments]int{today.Year, today.Month, today.Day, today.Hour, today.Minute}[s])
	} else {
		lo, hi := segMin(s), d.segMax(s)
		v := d.value(s) + by
		switch {
		case s == SegYear:
			v = min(max(v, 0), 9999)
		case v > hi:
			v = lo
		case v < lo:
			v = hi
		}
		d.set(s, v)
	}
	d.holdDay()
	return d
}

// holdDay makes a whole day past its month's end the month's last day.
func (d *Draft) holdDay() {
	if d.whole(SegDay) && d.value(SegDay) > d.segMax(SegDay) {
		d.set(SegDay, d.segMax(SegDay))
	}
}

// DateMonth is the month that n's day grid shows for d: d's year and
// month when both are whole, else today's.
func DateMonth(d Draft, today Today) (year, month int) {
	if d.whole(SegYear) && d.whole(SegMonth) {
		return d.value(SegYear), d.value(SegMonth)
	}
	return today.Year, today.Month
}

// DateShift is d with the month that n's day grid shows moved by months,
// with the year: the grid's arrows. A field with no date has no grid. A day past the new month's end
// becomes its last day.
func DateShift(n *Node, d Draft, months int, today Today) Draft {
	if !n.HasDate {
		return d
	}
	y, m := DateMonth(d, today)
	t := y*12 + (m - 1) + months
	if t < 0 || t > 9999*12+11 {
		return d
	}
	d.set(SegYear, t/12)
	d.set(SegMonth, t%12+1)
	d.holdDay()
	return d
}

// DatePick is d with the date y-m-day: a click on a day of n's grid.
func DatePick(n *Node, d Draft, y, m, day int) Draft {
	if !n.HasDate {
		return d
	}
	d.set(SegYear, y)
	d.set(SegMonth, m)
	d.set(SegDay, day)
	return d
}

// DateWrite is the value that n's field writes for d, and whether it
// writes one: "" when every segment is empty, as a cleared HTML input
// writes; else only a whole value that datetime.Parse reads, from min to
// max (DateAllowed), as datetime.Value.String writes it. When n's value
// before was of the same form, with seconds, a fraction or a zone, the
// value keeps them as they were (datetime.Value.Rest).
func DateWrite(n *Node, d Draft) (string, bool) {
	if d.empty(n) {
		return "", true
	}
	var v datetime.Value
	for _, s := range Segments(n) {
		if !d.whole(s) {
			return "", false
		}
	}
	if n.HasDate {
		v.HasDate, v.Year, v.Month, v.Day = true, d.value(SegYear), d.value(SegMonth), d.value(SegDay)
	}
	if n.HasTime {
		v.HasTime, v.Hour, v.Minute = true, d.value(SegHour), d.value(SegMinute)
		if prev, ok := datetime.Parse(n.Value); ok && prev.HasTime && prev.HasDate == n.HasDate {
			v.Rest, v.Second = prev.Rest, prev.Second
		}
	}
	out := v.String()
	w, ok := datetime.Parse(out)
	if !ok || !inRange(n, w) {
		return "", false
	}
	return out, true
}

// inRange says whether v is from n's min to its max, on the parts that
// each shares with v (datetime.Compare). A bound that datetime.Parse does
// not read counts as absent, and so do both when min is after max, as
// A2UI's Flutter renderer ignores them.
func inRange(n *Node, v datetime.Value) bool {
	lo, okLo := datetime.Parse(n.Earliest)
	hi, okHi := datetime.Parse(n.Latest)
	if okLo && okHi && datetime.Compare(lo, hi) > 0 {
		return true
	}
	return !(okLo && datetime.Compare(v, lo) < 0) && !(okHi && datetime.Compare(v, hi) > 0)
}

// DateAllowed says whether the day y-m-d of n's grid is from its min to
// its max: a day out of the range draws dim and takes no click.
func DateAllowed(n *Node, y, m, d int) bool {
	return inRange(n, datetime.Value{HasDate: true, Year: y, Month: m, Day: d})
}

// DateShown is the text that n's field shows for d, and whether it has
// the error edge: each whole segment's digits, a segment in part with
// zeros before its digits, and an empty one as its letters (segHolder),
// joined as ISO 8601 writes them, with a space between the date and the
// time. drafted says that d is the user's draft; a field whose value
// from the owner datetime.Parse does not read shows that value, with
// the edge. The edge shows while the field does not write (DateWrite).
func DateShown(n *Node, d Draft, drafted bool) (string, bool) {
	if !drafted && n.Value != "" && !datetime.Valid(n.Value) {
		return n.Value, true
	}
	var b []byte
	for i, s := range Segments(n) {
		if i > 0 {
			c := sep(s)
			if c == 'T' {
				c = ' '
			}
			b = append(b, c)
		}
		switch x := d.digits[s]; {
		case x == "":
			b = append(b, segHolder[s]...)
		default:
			for j := len(x); j < segWidth[s]; j++ {
				b = append(b, '0')
			}
			b = append(b, x...)
		}
	}
	_, writes := DateWrite(n, d)
	return string(b), !writes
}

// DateHolder says whether segment s of d is empty, so that it draws as
// its letters in the caption's colour.
func DateHolder(d Draft, s Segment) bool { return d.digits[s] == "" }

// SegmentText is the text of segment s in DateShown.
func SegmentText(d Draft, s Segment) string {
	x := d.digits[s]
	if x == "" {
		return segHolder[s]
	}
	for len(x) < segWidth[s] {
		x = "0" + x
	}
	return x
}

// DateSep is the text between segment s and the one before it in
// DateShown: "-" in the date, ":" in the time, and a space before the
// hours.
func DateSep(s Segment) string {
	if s == SegHour {
		return " "
	}
	return string(sep(s))
}

// DateChosen says whether the day y-m-day is d's date, so that the grid
// marks it.
func DateChosen(d Draft, y, m, day int) bool {
	return d.whole(SegYear) && d.whole(SegMonth) && d.whole(SegDay) &&
		d.value(SegYear) == y && d.value(SegMonth) == m && d.value(SegDay) == day
}

// MonthNames are the names of the months, in English in v1, as
// formatDate's are (B10 of plans/base-catalog-and-themes.md).
var MonthNames = [12]string{"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

// DayNames are the heads of the grid's columns, from Monday, as ISO 8601
// starts the week [ISO 8601 §3.2.2], in English in v1.
var DayNames = [7]string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"}
