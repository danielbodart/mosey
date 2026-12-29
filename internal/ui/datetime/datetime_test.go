package datetime

import (
	"strings"
	"testing"
)

// Each form that A2UI's schema and its renderers write reads, with its
// fields and its Rest as written [RFC 3339 §5.6; A2UI's web renderer
// writes "HH:MM" and "YYYY-MM-DDTHH:MM:00"].
func TestTheFormsOfA2UIRead(t *testing.T) {
	for s, want := range map[string]Value{
		"2026-12-29":                     {HasDate: true, Year: 2026, Month: 12, Day: 29},
		"14:30":                          {HasTime: true, Hour: 14, Minute: 30},
		"14:30:05":                       {HasTime: true, Hour: 14, Minute: 30, Second: 5, Rest: ":05"},
		"14:30:05.25+01:00":              {HasTime: true, Hour: 14, Minute: 30, Second: 5, Rest: ":05.25+01:00"},
		"14:30Z":                         {HasTime: true, Hour: 14, Minute: 30, Rest: "Z"},
		"2026-12-29T14:30":               {HasDate: true, HasTime: true, Year: 2026, Month: 12, Day: 29, Hour: 14, Minute: 30},
		"2026-12-29T14:30:00":            {HasDate: true, HasTime: true, Year: 2026, Month: 12, Day: 29, Hour: 14, Minute: 30, Rest: ":00"},
		"2026-12-29t14:30:00z":           {HasDate: true, HasTime: true, Year: 2026, Month: 12, Day: 29, Hour: 14, Minute: 30, Rest: ":00z"},
		"2024-02-29T23:59:60-23:59":      {HasDate: true, HasTime: true, Year: 2024, Month: 2, Day: 29, Hour: 23, Minute: 59, Second: 60, Rest: ":60-23:59"},
		"0000-01-01":                     {HasDate: true, Year: 0, Month: 1, Day: 1},
		"2026-12-29T00:00:00.123456789Z": {HasDate: true, HasTime: true, Year: 2026, Month: 12, Day: 29, Rest: ":00.123456789Z"},
	} {
		got, ok := Parse(s)
		if !ok || got != want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", s, got, ok, want)
		}
	}
}

// Every other text is no value: a field out of its range, a day that its
// month does not have, a field of the wrong width, a basic form, a zone
// that RFC 3339 does not write, and a text past MaxBytes.
func TestAnythingElseIsNoValue(t *testing.T) {
	for _, s := range []string{
		"", "2026", "2026-12", "2026-13-01", "2026-00-10", "2026-12-00", "2026-12-32", "2026-02-29", "1900-02-29",
		"2026-04-31", "26-12-29", "2026-1-29", "2026-12-9", "20261229", "2026-12-29 14:30", "2026-12-29T", "2026-12-29X14:30",
		"24:00", "23:60", "9:30", "14:3", "1430", "14:30:61", "14:30:5", "14:30.5", "14:30:05.", "14:30:05,5",
		"14:30+0100", "14:30+01", "14:30+24:00", "14:30+01:60", "14:30 Z", "14:30ZZ", "14:30Z+01:00", "+14:30",
		"２０２６-12-29", "2026-12-29T14:30:00." + strings.Repeat("0", MaxBytes),
	} {
		if v, ok := Parse(s); ok {
			t.Errorf("Parse(%q) = %+v, want no value", s, v)
		}
	}
}

// A value writes back as the text it was read from, with a "t" as "T".
func TestAValueWritesBackAsItsText(t *testing.T) {
	for _, s := range []string{"2026-12-29", "14:30", "07:05:09.5Z", "2026-12-29T14:30", "2026-01-02T03:04:05-07:00"} {
		v, _ := Parse(s)
		if got := v.String(); got != s {
			t.Errorf("%q writes as %q", s, got)
		}
	}
	v, _ := Parse("2026-12-29t14:30z")
	if got := v.String(); got != "2026-12-29T14:30z" {
		t.Errorf("a lower-case t writes as %q", got)
	}
}

// Compare orders on the parts that both values have, to the second, and
// a zone does not count.
func TestCompareOrdersOnTheSharedParts(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"2026-12-29", "2026-12-30", -1},
		{"2026-12-29T23:00", "2026-12-29", 0},
		{"2026-12-29T23:00", "2026-12-29T22:59:59", 1},
		{"10:00", "2026-12-29T09:00", 1},
		{"10:00", "2026-12-29", 0},
		{"10:00:00Z", "10:00+05:00", 0},
		{"10:00:01", "10:00", 1},
	} {
		a, _ := Parse(c.a)
		b, _ := Parse(c.b)
		if got := Compare(a, b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// The days of each month follow the Gregorian leap years, and the days
// of the week count from Monday, as ISO 8601 does.
func TestTheCalendarIsGregorianFromMonday(t *testing.T) {
	for _, c := range []struct{ y, m, want int }{{2024, 2, 29}, {2026, 2, 28}, {1900, 2, 28}, {2000, 2, 29}, {2026, 4, 30}, {2026, 12, 31}} {
		if got := DaysIn(c.y, c.m); got != c.want {
			t.Errorf("DaysIn(%d, %d) = %d", c.y, c.m, got)
		}
	}
	// 2026-12-29 is a Tuesday; 2027-01-04 a Monday; 0000-01-01 a
	// Saturday in the proleptic calendar.
	for _, c := range []struct{ y, m, d, want int }{{2026, 12, 29, 1}, {2027, 1, 4, 0}, {0, 1, 1, 5}, {2026, 3, 1, 6}} {
		if got := Weekday(c.y, c.m, c.d); got != c.want {
			t.Errorf("Weekday(%d-%d-%d) = %d, want %d", c.y, c.m, c.d, got, c.want)
		}
	}
}
