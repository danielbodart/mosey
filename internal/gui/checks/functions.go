package checks

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// required is false for null or absent, "" and [], and true for anything
// else, {} included [A2UI conformance core/functions.yaml,
// test_evaluate_function_required_*].
func required(v a2ui.Value) bool {
	switch v.Kind {
	case a2ui.Null:
		return false
	case a2ui.String:
		return v.S != ""
	case a2ui.Array:
		return len(v.A) > 0
	}
	return true
}

// length holds the length of a string, in code points, or of a list, to
// min and max; any other value has length 0 [A2UI conformance:
// test_evaluate_function_length_*, a list counts its items and null is
// 0]. A2UI's renderers disagree on a string's unit: web_core counts
// UTF-16 units and the Python one code points. mosey counts code points,
// the unit of A2UI's own regex bounds.
func length(v a2ui.Value, lo a2ui.Value, hasLo bool, hi a2ui.Value, hasHi bool) bool {
	n := 0
	switch v.Kind {
	case a2ui.String:
		n = utf8.RuneCountInString(v.S)
	case a2ui.Array:
		n = len(v.A)
	}
	if hasLo && lo.Kind == a2ui.Number && float64(n) < lo.N {
		return false
	}
	if hasHi && hi.Kind == a2ui.Number && float64(n) > hi.N {
		return false
	}
	return true
}

// numeric holds a number to min and max. A string is a number when,
// trimmed, it is a decimal literal; a boolean is 1 or 0; anything else,
// or a number that is not finite, is invalid [A2UI web_core
// parseNumericValue; conformance test_evaluate_function_v10_numeric_*].
func numeric(v a2ui.Value, lo a2ui.Value, hasLo bool, hi a2ui.Value, hasHi bool) bool {
	n, ok := Number(v)
	if !ok {
		return false
	}
	if hasLo && lo.Kind == a2ui.Number && n < lo.N {
		return false
	}
	if hasHi && hi.Kind == a2ui.Number && n > hi.N {
		return false
	}
	return true
}

// Number is v as a finite number, as A2UI's numeric reads its value.
func Number(v a2ui.Value) (float64, bool) {
	var n float64
	switch v.Kind {
	case a2ui.Number:
		n = v.N
	case a2ui.Bool:
		if v.B {
			n = 1
		}
	case a2ui.String:
		t := strings.TrimFunc(v.S, jsSpace)
		if !decimal(t) {
			return 0, false
		}
		var err error
		if n, err = strconv.ParseFloat(t, 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return n, !math.IsNaN(n) && !math.IsInf(n, 0)
}

// decimal says whether s is a decimal literal: [+-]?(digits[.digits?] |
// .digits)([eE][+-]?digits)? [A2UI web_core DECIMAL_NUMBER_REGEX].
func decimal(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := func() int {
		j := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i - j
	}
	whole := digits()
	if i < len(s) && s[i] == '.' {
		i++
		if frac := digits(); whole == 0 && frac == 0 {
			return false
		}
	} else if whole == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if digits() == 0 {
			return false
		}
	}
	return i == len(s)
}

// email is A2UI's test of an email address,
// ^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$ [A2UI web_core
// EMAIL_REGEX], written out: neither class holds "@", so the value has
// one, and the domain's last "." starts its top level.
func email(s string) bool {
	at := strings.IndexByte(s, '@')
	if at < 1 || !all(s[:at], "._%+-") {
		return false
	}
	domain := s[at+1:]
	dot := strings.LastIndexByte(domain, '.')
	if dot < 1 || !all(domain, ".-") {
		return false
	}
	tld := domain[dot+1:]
	if len(tld) < 2 {
		return false
	}
	for _, c := range []byte(tld) {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}

// all says whether every byte of s is an ASCII letter, a digit, or one
// of extra.
func all(s, extra string) bool {
	for _, c := range []byte(s) {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte(extra, c) >= 0) {
			return false
		}
	}
	return true
}

// Bool is v coerced to a boolean, as A2UI resolves a DynamicBoolean
// [A2UI a2ui_protocol.md, "DynamicBoolean and CheckRule Coercion", rule
// 3]: a boolean as it is; a ValidationResult, an object with a boolean
// valid, as its valid; the string "true" or "false" in any letter case
// as that; any other string false; the number 0 false and any other
// number true; anything else false.
func Bool(v a2ui.Value) bool {
	switch v.Kind {
	case a2ui.Bool:
		return v.B
	case a2ui.Object:
		valid, ok := validity(v)
		return ok && valid
	case a2ui.String:
		return strings.ToLower(v.S) == "true"
	case a2ui.Number:
		return v.N != 0 && !math.IsNaN(v.N)
	}
	return false
}

// validity is the valid of a ValidationResult: an object with a boolean
// member valid [A2UI web_core validityOf].
func validity(v a2ui.Value) (valid, ok bool) {
	if v.Kind != a2ui.Object {
		return false, false
	}
	for _, m := range v.O {
		if m.K == "valid" && m.V.Kind == a2ui.Bool {
			return m.V.B, true
		}
	}
	return false, false
}

// Text is v as a string, as A2UI converts a value to a string [A2UI
// a2ui_protocol.md, "Type conversion"]: a string as it is; a number or a
// boolean in ECMAScript's standard form; null or absent as ""; and an
// object or a list as compact JSON. A text over max bytes is
// ErrTooLong. mosey's objects keep their members sorted by key, so an
// object's JSON is in that order.
func Text(v a2ui.Value, max int) (string, error) {
	if v.Kind == a2ui.String {
		if len(v.S) > max {
			return "", ErrTooLong
		}
		return v.S, nil
	}
	w := writer{max: max}
	w.text(v)
	if w.over {
		return "", ErrTooLong
	}
	return w.b.String(), nil
}

// jsString is ECMAScript's String(v ?? "") [A2UI web_core
// validateRegex], within max bytes: a list is its items' strings joined
// with ",", where null is "", and an object is "[object Object]".
func jsString(v a2ui.Value, max int) (string, bool) {
	if v.Kind == a2ui.String {
		return v.S, len(v.S) <= max
	}
	w := writer{max: max}
	if v.Kind != a2ui.Null {
		w.str(v)
	}
	return w.b.String(), !w.over
}

// writer builds a string of at most max bytes; over says that it
// stopped there.
type writer struct {
	b    strings.Builder
	max  int
	over bool
}

func (w *writer) put(s string) {
	if w.over || len(s) > w.max-w.b.Len() {
		w.over = true
		return
	}
	w.b.WriteString(s)
}

// text writes v as Text does.
func (w *writer) text(v a2ui.Value) {
	switch v.Kind {
	case a2ui.Null:
	case a2ui.String:
		w.put(v.S)
	case a2ui.Number:
		w.put(jsNumber(v.N))
	case a2ui.Bool:
		w.put(strconv.FormatBool(v.B))
	default:
		w.json(v)
	}
}

// json writes v as ECMAScript's JSON.stringify does.
func (w *writer) json(v a2ui.Value) {
	switch v.Kind {
	case a2ui.Null:
		w.put("null")
	case a2ui.String:
		w.quote(v.S)
	case a2ui.Number:
		w.put(jsNumber(v.N))
	case a2ui.Bool:
		w.put(strconv.FormatBool(v.B))
	case a2ui.Array:
		w.put("[")
		for i, x := range v.A {
			if w.over {
				return
			}
			if i > 0 {
				w.put(",")
			}
			w.json(x)
		}
		w.put("]")
	case a2ui.Object:
		w.put("{")
		for i, m := range v.O {
			if w.over {
				return
			}
			if i > 0 {
				w.put(",")
			}
			w.quote(m.K)
			w.put(":")
			w.json(m.V)
		}
		w.put("}")
	}
}

// quote writes s as a JSON string, as JSON.stringify escapes it: ", \
// and the controls, with the short escapes where JSON has them.
func (w *writer) quote(s string) {
	w.put(`"`)
	start := 0
	for i := 0; i < len(s) && !w.over; i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		w.put(s[start:i])
		switch c {
		case '"':
			w.put(`\"`)
		case '\\':
			w.put(`\\`)
		case '\b':
			w.put(`\b`)
		case '\f':
			w.put(`\f`)
		case '\n':
			w.put(`\n`)
		case '\r':
			w.put(`\r`)
		case '\t':
			w.put(`\t`)
		default:
			w.put(`\u00`)
			w.put(string("0123456789abcdef"[c>>4]) + string("0123456789abcdef"[c&15]))
		}
		start = i + 1
	}
	w.put(s[start:])
	w.put(`"`)
}

// str writes v as ECMAScript's String(v) does, for jsString.
func (w *writer) str(v a2ui.Value) {
	switch v.Kind {
	case a2ui.Null:
		w.put("null")
	case a2ui.Array:
		for i, x := range v.A {
			if w.over {
				return
			}
			if i > 0 {
				w.put(",")
			}
			if x.Kind != a2ui.Null { // Array.prototype.join writes null as ""
				w.str(x)
			}
		}
	case a2ui.Object:
		w.put("[object Object]")
	default:
		w.text(v)
	}
}

// jsNumber is ECMAScript's Number.prototype.toString(10) [ECMA-262
// §6.1.6.1.20, Number::toString]: the shortest digits that read back to
// n, in decimal from 1e-7 up to 1e21 and in exponent form outside it.
func jsNumber(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0" // -0 too
	}
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	// 'e' with the shortest digits: d.ddde±x, so n = 0.dddd × 10^(x+1).
	e := strconv.FormatFloat(n, 'e', -1, 64)
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	k, p := len(digits), x+1 // p is ECMAScript's n
	switch {
	case k <= p && p <= 21:
		return sign + digits + strings.Repeat("0", p-k)
	case 0 < p && p <= 21:
		return sign + digits[:p] + "." + digits[p:]
	case -6 < p && p <= 0:
		return sign + "0." + strings.Repeat("0", -p) + digits
	}
	es := "+"
	if p-1 < 0 {
		es = "-"
	}
	frac := ""
	if k > 1 {
		frac = "." + digits[1:]
	}
	return sign + digits[:1] + frac + "e" + es + strconv.Itoa(abs(p-1))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// jsSpace is ECMAScript's WhiteSpace and LineTerminator, which trim and
// \s take [ECMA-262 §12.2, §12.3].
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}
