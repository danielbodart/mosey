package theme

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// token reads the one token x of a file with the type typ and the value
// v, as JSON.
func token(t *testing.T, typ, v string) (Token, error) {
	t.Helper()
	toks, err := ParseTokens(strings.NewReader(`{"x":{"$type":"` + typ + `","$value":` + v + `}}`))
	if err != nil {
		return Token{}, err
	}
	return toks["x"], nil
}

func TestEachNewTypeReadsItsForms(t *testing.T) {
	cases := []struct {
		typ, value string
		want       any
	}{
		{"number", `0.18`, 0.18},
		{"number", `-3`, -3.0},
		{"number", `1e3`, 1000.0},
		{"duration", `{"value":150,"unit":"ms"}`, 150 * time.Millisecond},
		{"duration", `{"value":2,"unit":"s"}`, 2 * time.Second},
		{"duration", `"150ms"`, 150 * time.Millisecond},
		{"duration", `"0.5s"`, 500 * time.Millisecond},
		{"duration", `"10s"`, 10 * time.Second},
		{"duration", `"0ms"`, time.Duration(0)},
		{"fontFamily", `"JetBrains Mono"`, "JetBrains Mono"},
		{"fontFamily", `"system-ui"`, "system-ui"},
		{"shape", `"circle"`, "circle"},
		{"shape", `"traffic-light-2"`, "traffic-light-2"},
	}
	for _, c := range cases {
		tok, err := token(t, c.typ, c.value)
		if err != nil {
			t.Errorf("%s %s: %v", c.typ, c.value, err)
			continue
		}
		if tok.Value != c.want {
			t.Errorf("%s %s reads as %#v, want %#v", c.typ, c.value, tok.Value, c.want)
		}
	}
}

func TestEachNewTypeRefusesABadValue(t *testing.T) {
	cases := map[string][2]string{
		"a number as a string":       {"number", `"1"`},
		"a number too large":         {"number", `1e400`},
		"a duration over 10 s":       {"duration", `"10.001s"`},
		"a duration over 10 s in ms": {"duration", `{"value":10001,"unit":"ms"}`},
		"a negative duration":        {"duration", `"-1ms"`},
		"a duration in minutes":      {"duration", `"1min"`},
		"a duration with no unit":    {"duration", `150`},
		"a duration unit as a list":  {"duration", `{"value":1,"unit":["ms"]}`},
		"a list of families":         {"fontFamily", `["JetBrains Mono","monospace"]`},
		"an empty family":            {"fontFamily", `""`},
		"a family with a newline":    {"fontFamily", `"Mono\n"`},
		"a family with a space last": {"fontFamily", `"Mono "`},
		"a family not ASCII":         {"fontFamily", `"Möno"`},
		"a family with a comma":      {"fontFamily", `"Mono, serif"`},
		"a family with a quote":      {"fontFamily", `"Mono\""`},
		"a family with a backslash":  {"fontFamily", `"Mono\\"`},
		"a family too long":          {"fontFamily", `"` + strings.Repeat("a", MaxFamily+1) + `"`},
		"a shape in capitals":        {"shape", `"Circle"`},
		"a shape with a space":       {"shape", `"a b"`},
		"an empty shape":             {"shape", `""`},
		"a shape as a number":        {"shape", `1`},
	}
	for name, c := range cases {
		if _, err := token(t, c[0], c[1]); err == nil {
			t.Errorf("%s: %s %s is accepted", name, c[0], c[1])
		}
	}
}

// Each type's value, as AppendJSON writes it, reads back as the same
// value.
func TestEachTypesValueRoundTrips(t *testing.T) {
	cases := []struct {
		typ Type
		v   any
	}{
		{Number, 0.18}, {Number, -1e-9}, {Number, 12345.678},
		{Duration, time.Duration(0)}, {Duration, 150 * time.Millisecond},
		{Duration, 2*time.Second + 1}, {Duration, MaxDuration}, {Duration, time.Duration(333333333)},
		{FontFamily, "JetBrains Mono"}, {FontFamily, "system-ui"},
		{Shape, "circle"},
	}
	for _, c := range cases {
		b, err := json.Marshal(jsonValue(c.typ, c.v))
		if err != nil {
			t.Fatal(err)
		}
		tok, err := token(t, c.typ.String(), string(b))
		if err != nil {
			t.Errorf("%v %v written as %s is refused: %v", c.typ, c.v, b, err)
			continue
		}
		if tok.Value != c.v {
			t.Errorf("%v %v written as %s reads as %v", c.typ, c.v, b, tok.Value)
		}
	}
}

// A Number token has its range and a Shape token its set: build holds
// the resolved value to them, so a reference cannot pass them either.
func TestAKnownTokenHoldsItsValueToItsRangeOrSet(t *testing.T) {
	var th Theme
	var f float64
	var s string
	n := num("x", 0, 1, func(*Theme) *float64 { return &f })
	for v, ok := range map[float64]bool{0: true, 0.5: true, 1: true, -0.01: false, 1.01: false} {
		if err := n.admit(v); (err == nil) != ok {
			t.Errorf("a number in [0, 1] admits %g: %v", v, err)
		}
	}
	sh := shape("y", []string{"circle", "square"}, func(*Theme) *string { return &s })
	for v, ok := range map[string]bool{"circle": true, "square": true, "pill": false} {
		if err := sh.admit(v); (err == nil) != ok {
			t.Errorf("a shape of circle or square admits %q: %v", v, err)
		}
	}
	d := dur("z", func(*Theme) *time.Duration { return new(time.Duration) })
	fam := family("w", func(*Theme) *string { return &s })
	if d.admit(time.Second) != nil || fam.admit("system-ui") != nil {
		t.Error("a duration or a family has a range of its own")
	}
	n.set(&th, 0.5)
	if f != 0.5 || n.get(&th) != 0.5 {
		t.Errorf("a number token sets %g", f)
	}
}
