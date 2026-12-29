package datetime

import (
	"strings"
	"testing"
	"time"
)

// FuzzParse holds three invariants on any text:
//   - a value writes back as the text that it was read from, with a "t"
//     as "T", and that text reads as the same value (the round trip);
//   - Go's time.Parse takes each value that Parse takes, with the same
//     fields, in the layout of its form (agreement);
//   - a text of a fixed-width form that time.Parse takes, Parse takes
//     too, but for the lower-case forms and the leap second that Go does
//     not read.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"2026-12-29", "14:30", "14:30:05", "14:30:05.25+01:00", "14:30Z", "2026-12-29T14:30", "2026-12-29t14:30:00z",
		"2024-02-29T23:59:60-23:59", "2026-02-29", "24:00", "14:30+0100", "0000-01-01", "9999-12-31T23:59:59.999999999Z",
		"2026-12-29T14:30:00.", "2026-12-29 14:30", "1:04",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, ok := Parse(s)
		if !ok {
			if v != (Value{}) {
				t.Fatalf("a refusal of %q gave %+v", s, v)
			}
			converse(t, s)
			return
		}
		if !v.HasDate && !v.HasTime || v.Month > 12 || v.Hour > 23 || v.Minute > 59 || v.Second > 60 {
			t.Fatalf("Parse(%q) = %+v", s, v)
		}
		w := v.String()
		want := s
		if v.HasDate && v.HasTime {
			want = s[:10] + "T" + s[11:]
		}
		if w != want {
			t.Fatalf("%q writes back as %q", s, w)
		}
		if again, ok := Parse(w); !ok || again != v {
			t.Fatalf("%q reads back as %+v, %v; want %+v", w, again, ok, v)
		}
		if v.Second == 60 {
			return // Go does not read a leap second
		}
		got, err := time.Parse(layoutOf(v), strings.NewReplacer("t", "T", "z", "Z").Replace(w))
		if err != nil {
			t.Fatalf("time.Parse refuses %q: %v", w, err)
		}
		if v.HasDate && (got.Year() != v.Year || int(got.Month()) != v.Month || got.Day() != v.Day) ||
			v.HasTime && (got.Hour() != v.Hour || got.Minute() != v.Minute || got.Second() != v.Second) {
			t.Fatalf("time.Parse reads %q as %v, Parse as %+v", w, got, v)
		}
	})
}

// layoutOf is Go's layout for the form of v: the seconds and the zone
// as v's Rest has them. time.Parse reads a fraction after the seconds
// with no sign of it in the layout.
func layoutOf(v Value) string {
	l := ""
	if v.HasDate {
		l = "2006-01-02"
	}
	if v.HasDate && v.HasTime {
		l += "T"
	}
	if v.HasTime {
		l += "15:04"
		r := v.Rest
		if strings.HasPrefix(r, ":") {
			l += ":05"
		}
		switch {
		case strings.HasSuffix(r, "Z"), strings.HasSuffix(r, "z"):
			l += "Z07:00"
		case len(r) >= 6 && (r[len(r)-6] == '+' || r[len(r)-6] == '-'):
			l += "-07:00"
		}
	}
	return l
}

// converse fails when time.Parse takes s in one of the fixed-width forms
// with no fraction, at the form's own width and shape: Parse should have
// taken it. time.Parse is more lenient than RFC 3339: its hour takes one
// digit, a comma marks a fraction, and a zone offset may have 60 or more
// minutes (RFC 3339 §5.6 allows 00 to 59). So s must have a digit
// wherever the layout has one, before the zone, no fraction mark, and an
// offset in range.
func converse(t *testing.T, s string) {
	for _, l := range []string{"2006-01-02", "2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02T15:04:05Z07:00", "15:04", "15:04:05"} {
		if len(s) != len(l) && !(strings.HasSuffix(l, "Z07:00") && (len(s) == len(l)-5 || len(s) == len(l)+1)) {
			continue
		}
		if !sameShape(s, strings.TrimSuffix(l, "Z07:00")) || !offsetInRange(s) {
			continue
		}
		if _, err := time.Parse(l, s); err == nil && !strings.ContainsAny(s, ".,") {
			t.Fatalf("time.Parse(%q) takes %q, Parse does not", l, s)
		}
	}
}

// sameShape says whether s has a digit at each place where the layout
// part l has one, and the same byte at each other place of l.
func sameShape(s, l string) bool {
	if len(s) < len(l) {
		return false
	}
	for i := 0; i < len(l); i++ {
		d := l[i] >= '0' && l[i] <= '9'
		if d != (s[i] >= '0' && s[i] <= '9') || !d && s[i] != l[i] {
			return false
		}
	}
	return true
}

// offsetInRange says whether a numeric zone offset at the end of s, if
// there is one, has an hour of at most 23 and a minute of at most 59, as
// RFC 3339 §5.6 says.
func offsetInRange(s string) bool {
	if len(s) < 6 || (s[len(s)-6] != '+' && s[len(s)-6] != '-') || s[len(s)-3] != ':' {
		return true
	}
	h, m := s[len(s)-5:len(s)-3], s[len(s)-2:]
	return h <= "23" && m <= "59"
}
