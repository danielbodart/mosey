package checks

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The names of formatDate, in English in v1 (B10 of
// docs/plans/base-catalog-and-themes.md), as CLDR's en has them: the
// wide and the abbreviated months and days [Unicode TR35 Part 4 §2.2,
// "Calendar Elements"]. The days are from Sunday, as time.Weekday counts.
var (
	monthsWide  = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	monthsShort = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	daysWide    = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	daysShort   = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

// defaultDatePattern is formatDate's pattern when the call's is empty
// [A2UI web_core executeFormatDate: "yyyy-MM-dd"].
const defaultDatePattern = "yyyy-MM-dd"

// dateTokens are the TR35 fields that formatDate writes, in the order
// that A2UI tries them at each place in the pattern [A2UI web_core
// DATE_TOKENS: /yyyy|yy|MMMM|MMM|MM|M|EEEE|E|dd|d|HH|H|hh|h|mm|ss|a/]. Any
// other text, such as "yyy" after its "yy", or a quote, is written as it
// is.
var dateTokens = []string{"yyyy", "yy", "MMMM", "MMM", "MM", "M", "EEEE", "E", "dd", "d", "HH", "H", "hh", "h", "mm", "ss", "a"}

// maxDateMillis is the most milliseconds from the epoch, either way, of
// an ECMAScript Date [ECMA-262 §21.4.1.31, "Time Values and Time Range":
// 8.64 × 10^15]. A timestamp outside is an Invalid Date, so "".
const maxDateMillis = 8.64e15

// stamp is a timestamp as it is written: its fields, which formatDate
// writes, and its instant, which "ISO" writes in UTC.
type stamp struct {
	wall    time.Time // the written fields, in UTC
	instant time.Time
}

// formatDate is A2UI's formatDate [A2UI catalog.json, "formatDate";
// web_core executeFormatDate and parseTimestamp; conformance
// format_date_*]: the timestamp's written fields in the TR35 pattern, or,
// for the pattern "ISO", its instant in UTC as
// YYYY-MM-DDTHH:mm:ss.sssZ. A value that is false in ECMAScript's terms
// (null, "", 0, false) or that is not a timestamp gives "".
//
// A timestamp is read in its written offset, so "23:30-05:00" is 23:30,
// and one with no offset is read as written, never in the host's zone.
// v1 writes the names in English, so formatDate reads no locale.
func (e *Env) formatDate(value, pattern a2ui.Value) (a2ui.Value, error) {
	p := defaultDatePattern
	switch {
	case pattern.Kind == a2ui.String && pattern.S != "":
		p = pattern.S
	case jsTruthy(pattern):
		return a2ui.Value{}, errors.New("a format that is not a string")
	}
	if err := e.spend(len(p) + 1); err != nil {
		return a2ui.Value{}, err
	}
	if !jsTruthy(value) {
		return a2ui.StringValue(""), nil
	}
	// A timestamp is at most a few dozen bytes; a longer text is not one.
	text, ok := jsString(value, 64)
	if !ok {
		return a2ui.StringValue(""), nil
	}
	st, ok := parseStamp(text)
	if !ok {
		return a2ui.StringValue(""), nil
	}
	if p == "ISO" {
		return a2ui.StringValue(isoString(st.instant)), nil
	}
	w := writer{max: MaxString}
	t := st.wall
	for i := 0; i < len(p) && !w.over; {
		tok := ""
		for _, k := range dateTokens {
			if strings.HasPrefix(p[i:], k) {
				tok = k
				break
			}
		}
		if tok == "" {
			// A byte at a time: no token starts inside a code point.
			w.put(p[i : i+1])
			i++
			continue
		}
		w.put(dateField(tok, t))
		i += len(tok)
	}
	if w.over {
		return a2ui.Value{}, ErrTooLong
	}
	return a2ui.StringValue(w.b.String()), nil
}

// dateField is one field of t, as A2UI writes it.
func dateField(tok string, t time.Time) string {
	h12 := t.Hour() % 12
	if h12 == 0 {
		h12 = 12
	}
	switch tok {
	case "yyyy":
		return strconv.Itoa(t.Year()) // not padded, as String(year) is
	case "yy":
		y := strconv.Itoa(t.Year())
		return y[max(0, len(y)-2):] // String(year).slice(-2)
	case "MMMM":
		return monthsWide[t.Month()-1]
	case "MMM":
		return monthsShort[t.Month()-1]
	case "MM":
		return pad2(int(t.Month()))
	case "M":
		return strconv.Itoa(int(t.Month()))
	case "EEEE":
		return daysWide[t.Weekday()]
	case "E":
		return daysShort[t.Weekday()]
	case "dd":
		return pad2(t.Day())
	case "d":
		return strconv.Itoa(t.Day())
	case "HH":
		return pad2(t.Hour())
	case "H":
		return strconv.Itoa(t.Hour())
	case "hh":
		return pad2(h12)
	case "h":
		return strconv.Itoa(h12)
	case "mm":
		return pad2(t.Minute())
	case "ss":
		return pad2(t.Second())
	}
	if t.Hour() < 12 { // "a"
		return "AM"
	}
	return "PM"
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// isoString is ECMAScript's Date.prototype.toISOString of t [ECMA-262
// §21.4.4.36 and §21.4.1.32, "Date Time String Format": a year outside 0
// to 9999 is six digits with its sign].
func isoString(t time.Time) string {
	t = t.UTC()
	y := t.Year()
	var year string
	switch {
	case y >= 0 && y <= 9999:
		year = strconv.Itoa(y + 10000)[1:]
	case y < 0:
		year = "-" + strconv.Itoa(-y + 1000000)[1:]
	default:
		year = "+" + strconv.Itoa(y + 1000000)[1:]
	}
	ms := t.Nanosecond() / 1e6
	return year + "-" + pad2(int(t.Month())) + "-" + pad2(t.Day()) + "T" + pad2(t.Hour()) + ":" +
		pad2(t.Minute()) + ":" + pad2(t.Second()) + "." + strconv.Itoa(ms + 1000)[1:] + "Z"
}

// parseStamp reads a timestamp as A2UI does [A2UI web_core
// parseTimestamp: ECMAScript's Date parse, with "Z" added when the
// timestamp has no offset, and the written fields must come back
// unchanged]. mosey reads the format that both A2UI's renderers read
// [ECMA-262 §21.4.1.32; Python's datetime.fromisoformat]:
//
//	date      YYYY-MM-DD, or ±YYYYYY-MM-DD
//	time      [T or space]HH:mm, then :ss, then .s to .sssssssss
//	offset    after a time only: Z, ±HH:mm or ±HHmm
//
// A field out of its range, such as the 30th of February, the hour 24 or
// the second 60, is not a timestamp, nor is one outside an ECMAScript
// Date's range.
func parseStamp(s string) (stamp, bool) {
	r := reader{s: s}
	year, ok := r.year()
	if !ok || !r.lit('-') {
		return stamp{}, false
	}
	month, ok1 := r.digits(2)
	ok2 := r.lit('-')
	day, ok3 := r.digits(2)
	if !ok1 || !ok2 || !ok3 || month < 1 || month > 12 || day < 1 || day > daysIn(year, month) {
		return stamp{}, false
	}
	var hour, minute, second, nanos, offset int
	if r.lit('T') || r.lit(' ') {
		var ok1, ok2, ok3 bool
		hour, ok1 = r.digits(2)
		ok2 = r.lit(':')
		minute, ok3 = r.digits(2)
		if !ok1 || !ok2 || !ok3 || hour > 23 || minute > 59 {
			return stamp{}, false
		}
		if r.lit(':') {
			if second, ok = r.digits(2); !ok || second > 59 {
				return stamp{}, false
			}
			if r.lit('.') {
				if nanos, ok = r.fraction(); !ok {
					return stamp{}, false
				}
			}
		}
		if offset, ok = r.offset(); !ok {
			return stamp{}, false
		}
	}
	if r.i != len(s) {
		return stamp{}, false
	}
	wall := time.Date(year, time.Month(month), day, hour, minute, second, nanos, time.UTC)
	instant := wall.Add(-time.Duration(offset) * time.Minute)
	if ms := float64(instant.Unix())*1000 + float64(instant.Nanosecond()/1e6); ms > maxDateMillis || ms < -maxDateMillis {
		return stamp{}, false
	}
	return stamp{wall: wall, instant: instant}, true
}

// daysIn is the number of days of the month m of the year y, in the
// proleptic Gregorian calendar that ECMAScript uses [ECMA-262
// §21.4.1.3].
func daysIn(y, m int) int {
	return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// reader reads a timestamp from its start.
type reader struct {
	s string
	i int
}

func (r *reader) lit(c byte) bool {
	if r.i < len(r.s) && r.s[r.i] == c {
		r.i++
		return true
	}
	return false
}

// digits reads exactly n ASCII digits.
func (r *reader) digits(n int) (int, bool) {
	if len(r.s)-r.i < n {
		return 0, false
	}
	v := 0
	for _, c := range []byte(r.s[r.i : r.i+n]) {
		if !isDigit(c) {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	r.i += n
	return v, true
}

// year reads YYYY, or a sign and YYYYYY; -000000 is not a year
// [ECMA-262 §21.4.1.32.1].
func (r *reader) year() (int, bool) {
	if r.i < len(r.s) && (r.s[r.i] == '+' || r.s[r.i] == '-') {
		neg := r.s[r.i] == '-'
		r.i++
		y, ok := r.digits(6)
		if !ok || neg && y == 0 {
			return 0, false
		}
		if neg {
			y = -y
		}
		return y, true
	}
	return r.digits(4)
}

// fraction reads 1 to 9 digits of a second, as nanoseconds. Only the
// milliseconds count, as an ECMAScript Date holds no finer time; the
// rest is dropped, not rounded.
func (r *reader) fraction() (int, bool) {
	start := r.i
	for r.i < len(r.s) && isDigit(r.s[r.i]) && r.i-start < 9 {
		r.i++
	}
	n := r.i - start
	if n == 0 || r.i < len(r.s) && isDigit(r.s[r.i]) {
		return 0, false
	}
	ms := (r.s[start:r.i] + "00")[:3]
	v, _ := strconv.Atoi(ms)
	return v * 1e6, true
}

// offset reads an offset, if there is one, in minutes east of UTC.
func (r *reader) offset() (int, bool) {
	if r.lit('Z') {
		return 0, true
	}
	if r.i >= len(r.s) || r.s[r.i] != '+' && r.s[r.i] != '-' {
		return 0, true
	}
	sign := 1
	if r.s[r.i] == '-' {
		sign = -1
	}
	r.i++
	h, ok := r.digits(2)
	if !ok {
		return 0, false
	}
	r.lit(':')
	m, ok := r.digits(2)
	if !ok || h > 23 || m > 59 {
		return 0, false
	}
	return sign * (h*60 + m), true
}

// jsTruthy is ECMAScript's ToBoolean [ECMA-262 §7.1.2]: null, false, 0,
// NaN and "" are false; any other value, an empty object or list too, is
// true.
func jsTruthy(v a2ui.Value) bool {
	switch v.Kind {
	case a2ui.Null:
		return false
	case a2ui.Bool:
		return v.B
	case a2ui.Number:
		return v.N != 0 && v.N == v.N
	case a2ui.String:
		return v.S != ""
	}
	return true
}
