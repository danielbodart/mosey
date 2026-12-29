package datetime

import (
	"cmp"
	"fmt"
	"strings"
	"time"
)

// MaxBytes bounds a value that Parse reads [choice: the longest form
// with a zone and nine digits of a fraction is 35 bytes, so this leaves
// room for a longer fraction, which RFC 3339 does not bound]. A longer
// text is no value.
const MaxBytes = 64

// Value is a date, a time, or both, as Parse reads it.
type Value struct {
	// HasDate and HasTime say which parts the value has: at least one.
	HasDate, HasTime bool
	// Year is 0 to 9999, Month 1 to 12 and Day 1 to the days of that
	// month (DaysIn), when HasDate.
	Year, Month, Day int
	// Hour is 0 to 23 and Minute 0 to 59, when HasTime.
	Hour, Minute int
	// Second is 0 to 60, 0 when the value has no seconds. 60 is RFC
	// 3339's leap second [RFC 3339 §5.7].
	Second int
	// Rest is the text after the minutes, exactly as written: the
	// seconds (":SS"), a fraction (".F", 1 or more digits) and a zone
	// ("Z", "z" or "+HH:MM" and "-HH:MM"), each optional, in that order.
	// It is "" for a date alone.
	Rest string
}

// Parse reads s as a date "YYYY-MM-DD", a time "HH:MM" with the optional
// Rest of Value, or a date and a time joined by "T" or "t" [RFC 3339
// §5.6, with the seconds and the zone optional; HTML §2.3.5]. It says
// false for any other text, and for a field out of its range.
func Parse(s string) (Value, bool) {
	if len(s) > MaxBytes {
		return Value{}, false
	}
	var v Value
	rest := s
	if len(s) >= 10 && s[4] == '-' {
		if !v.date(s[:10]) {
			return Value{}, false
		}
		if len(s) == 10 {
			return v, true
		}
		if s[10] != 'T' && s[10] != 't' {
			return Value{}, false
		}
		rest = s[11:]
	}
	if !v.time(rest) {
		return Value{}, false
	}
	return v, true
}

// Valid says whether Parse reads s.
func Valid(s string) bool {
	_, ok := Parse(s)
	return ok
}

// date reads "YYYY-MM-DD" into v.
func (v *Value) date(s string) bool {
	y, ok1 := num(s[0:4])
	m, ok2 := num(s[5:7])
	d, ok3 := num(s[8:10])
	if !ok1 || !ok2 || !ok3 || s[4] != '-' || s[7] != '-' || m < 1 || m > 12 || d < 1 || d > DaysIn(y, m) {
		return false
	}
	v.HasDate, v.Year, v.Month, v.Day = true, y, m, d
	return true
}

// time reads "HH:MM" and the Rest of Value into v.
func (v *Value) time(s string) bool {
	if len(s) < 5 || s[2] != ':' {
		return false
	}
	h, ok1 := num(s[0:2])
	m, ok2 := num(s[3:5])
	if !ok1 || !ok2 || h > 23 || m > 59 {
		return false
	}
	rest := s[5:]
	sec := 0
	r := rest
	if len(r) >= 3 && r[0] == ':' {
		n, ok := num(r[1:3])
		if !ok || n > 60 {
			return false
		}
		sec, r = n, r[3:]
		if len(r) > 0 && r[0] == '.' {
			i := 1
			for i < len(r) && r[i] >= '0' && r[i] <= '9' {
				i++
			}
			if i == 1 {
				return false
			}
			r = r[i:]
		}
	}
	if !zone(r) {
		return false
	}
	v.HasTime, v.Hour, v.Minute, v.Second, v.Rest = true, h, m, sec, rest
	return true
}

// zone says whether s is no zone, "Z", "z", or "+HH:MM" or "-HH:MM" with
// HH 00 to 23 and MM 00 to 59 [RFC 3339 §5.6, time-offset].
func zone(s string) bool {
	switch {
	case s == "", s == "Z", s == "z":
		return true
	case len(s) == 6 && (s[0] == '+' || s[0] == '-') && s[3] == ':':
		h, ok1 := num(s[1:3])
		m, ok2 := num(s[4:6])
		return ok1 && ok2 && h <= 23 && m <= 59
	}
	return false
}

// num reads s, ASCII digits only, as a number.
func num(s string) (int, bool) {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, len(s) > 0
}

// String is v as Parse reads it: "YYYY-MM-DD", "HH:MM" and Rest, or both
// joined by "T". A value that Parse gave writes back as its text, with
// a "t" as "T".
func (v Value) String() string {
	var b strings.Builder
	if v.HasDate {
		fmt.Fprintf(&b, "%04d-%02d-%02d", v.Year, v.Month, v.Day)
	}
	if v.HasDate && v.HasTime {
		b.WriteByte('T')
	}
	if v.HasTime {
		fmt.Fprintf(&b, "%02d:%02d%s", v.Hour, v.Minute, v.Rest)
	}
	return b.String()
}

// Compare orders a and b on the parts that both have: the dates when
// both have one, then the times, to the second, when both have one. It
// is 0 when they share no part. A zone and a fraction do not count: a
// renderer compares the wall clock as written, as it edits it [D:
// Claude, 2026-12-29: A2UI does not say how a min compares; its web
// renderer gives the date and the time parts of min and max to separate
// inputs].
func Compare(a, b Value) int {
	if a.HasDate && b.HasDate {
		if c := cmp.Or(cmp.Compare(a.Year, b.Year), cmp.Compare(a.Month, b.Month), cmp.Compare(a.Day, b.Day)); c != 0 {
			return c
		}
	}
	if a.HasTime && b.HasTime {
		return cmp.Or(cmp.Compare(a.Hour, b.Hour), cmp.Compare(a.Minute, b.Minute), cmp.Compare(a.Second, b.Second))
	}
	return 0
}

// DaysIn is the number of days of the month m, 1 to 12, of the year y in
// the proleptic Gregorian calendar, which ISO 8601 uses.
func DaysIn(y, m int) int {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// Weekday is the day of the week of the date y-m-d, 0 for Monday to 6
// for Sunday, as ISO 8601 counts them [ISO 8601 §3.2.2]. A calendar
// date has no zone, so UTC serves.
func Weekday(y, m, d int) int {
	return (int(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Weekday()) + 6) % 7
}
