package checks

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// in evaluates the JSON call over data in the locale tag, for every
// category.
func in(t *testing.T, locale, call, data string) (a2ui.Value, error) {
	t.Helper()
	c, d := callOf(t, call, data)
	l := userenv.Locale{Numeric: locale, Monetary: locale, Time: locale, Messages: locale}
	return NewEnv(d, nil, l).Call(c, Root)
}

// text is what the call gives as a string, or the test fails.
func text(t *testing.T, locale, call, data string) string {
	t.Helper()
	v, err := in(t, locale, call, data)
	if err != nil {
		t.Fatalf("%s in %q: %v", call, locale, err)
	}
	if v.Kind != a2ui.String {
		t.Fatalf("%s in %q gave %s", call, locale, a2ui.AppendValueJSON(nil, v))
	}
	return v.S
}

type example struct{ call, data, want string }

func check(t *testing.T, locale string, cases []example) {
	t.Helper()
	for _, c := range cases {
		if got := text(t, locale, c.call, c.data); got != c.want {
			t.Errorf("%s over %s in %q = %q, want %q", c.call, c.data, locale, got, c.want)
		}
	}
}

// The examples of A2UI's conformance (conformance/core/functions.yaml)
// and of web_core's tests (basic_functions.test.ts) at commit aaf3b14,
// in A2UI's default locale, en-US.
func TestTheFormatFunctionsGiveA2UIsExamples(t *testing.T) {
	check(t, "", []example{
		// formatNumber
		{`{"@call":"formatNumber","args":{"value":1234.567,"decimals":2,"grouping":true}}`, ``, "1,234.57"},
		{`{"@call":"formatNumber","args":{"value":1234.567,"decimals":0,"grouping":false}}`, ``, "1235"},
		{`{"@call":"formatNumber","args":{"value":1234.56,"decimals":1}}`, ``, "1,234.6"},
		{`{"@call":"formatNumber","args":{"value":1234.56,"decimals":2,"grouping":false}}`, ``, "1234.56"},
		{`{"@call":"formatNumber","args":{"value":{"@path":"/amount"},"decimals":2,"grouping":true}}`, `{"amount":"1234.5"}`, "1,234.50"},
		{`{"@call":"formatNumber","args":{"value":{"@path":"/amount"},"decimals":2}}`, `{"amount":"Infinity"}`, ""},
		{`{"@call":"formatNumber","args":{"value":{"@path":"/none"},"decimals":2}}`, ``, ""},
		{`{"@call":"formatNumber","args":{"value":1234,"decimals":0,"grouping":{"@call":"required","args":{"value":""}}}}`, ``, "1234"},
		{`{"@call":"formatNumber","args":{"value":1234,"decimals":0,"grouping":{"@call":"required","args":{"value":"x"}}}}`, ``, "1,234"},
		{`{"@call":"formatString","args":{"value":"Total: ${formatNumber(value: 1500, decimals: 0)}"}}`, ``, "Total: 1,500"},
		// formatCurrency
		{`{"@call":"formatCurrency","args":{"value":1234.5,"currency":"USD","decimals":2}}`, ``, "$1,234.50"},
		{`{"@call":"formatCurrency","args":{"value":99.99,"currency":"USD","decimals":2}}`, ``, "$99.99"},
		{`{"@call":"formatCurrency","args":{"value":{"@path":"/amount"},"currency":"USD","decimals":2}}`, `{"amount":"1234.5"}`, "$1,234.50"},
		{`{"@call":"formatCurrency","args":{"value":1234.56,"currency":"USD"}}`, ``, "$1,234.56"},
		{`{"@call":"formatCurrency","args":{"value":1234.56,"currency":"usd"}}`, ``, "$1,234.56"},
		{`{"@call":"formatCurrency","args":{"value":1234.56,"currency":"XYZ","decimals":2}}`, ``, "XYZ\u00a01,234.56"},
		{`{"@call":"formatCurrency","args":{"value":{"@path":"/none"},"currency":"USD","decimals":2}}`, ``, ""},
		// pluralize
		{`{"@call":"pluralize","args":{"value":1,"one":"1 item","other":"items"}}`, ``, "1 item"},
		{`{"@call":"pluralize","args":{"value":5,"one":"1 item","other":"5 items"}}`, ``, "5 items"},
		{`{"@call":"pluralize","args":{"value":0,"zero":"No items","one":"1 item","other":"{n} items"}}`, ``, "No items"},
		{`{"@call":"pluralize","args":{"value":1,"zero":"No items","one":"1 item","other":"{n} items"}}`, ``, "1 item"},
		{`{"@call":"pluralize","args":{"value":2,"zero":"No items","one":"1 item","two":"A couple items","other":"{n} items"}}`, ``, "A couple items"},
		{`{"@call":"pluralize","args":{"value":0,"zero":"","other":"default"}}`, ``, ""},
		{`{"@call":"pluralize","args":{"value":5,"one":"1 item","other":"Many items"}}`, ``, "Many items"},
		{`{"@call":"pluralize","args":{"value":{"@path":"/travelers"},"one":"traveler","other":"travelers"}}`, `{"travelers":"1"}`, "traveler"},
		{`{"@call":"pluralize","args":{"value":{"@path":"/travelers"},"one":"traveler","other":"travelers"}}`, `{"travelers":"3"}`, "travelers"},
		{`{"@call":"pluralize","args":{"value":1,"one":"","other":"cats"}}`, ``, ""},
		{`{"@call":"pluralize","args":{"value":0,"other":"cats"}}`, ``, "cats"},
		{`{"@call":"pluralize","args":{"value":1,"other":"apples"}}`, ``, "apples"},
		{`{"@call":"pluralize","args":{"value":{"@path":"/none"},"zero":"none","one":"item","other":"items"}}`, ``, "items"},
		{`{"@call":"formatString","args":{"value":"Count: ${pluralize(value: 2, one: 'drop', other: 'drops')}"}}`, ``, "Count: drops"},
		{`{"@call":"formatString","args":{"value":"Count: ${pluralize(value: 1, one: formatNumber(value: 42, grouping: false), other: 'many')} (${not(value: not(value: true))})"}}`, ``, "Count: 42 (true)"},
		// formatDate
		{`{"@call":"formatDate","args":{"value":"2026-09-04T12:00:00Z","format":"yyyy-MM-dd"}}`, ``, "2026-09-04"},
		{`{"@call":"formatDate","args":{"value":"2026-08-26T12:00:00.000Z","format":"ISO"}}`, ``, "2026-08-26T12:00:00.000Z"},
		{`{"@call":"formatDate","args":{"value":"2026-02-30","format":"yyyy-MM-dd"}}`, ``, ""},
		{`{"@call":"formatDate","args":{"value":"2026-13-01","format":"yyyy-MM-dd"}}`, ``, ""},
		{`{"@call":"formatDate","args":{"value":"2026-09-04T23:30:00Z","format":"yyyy-MM-dd HH:mm"}}`, ``, "2026-09-04 23:30"},
		{`{"@call":"formatDate","args":{"value":"2026-09-04T23:30:00","format":"yyyy-MM-dd HH:mm"}}`, ``, "2026-09-04 23:30"},
		{`{"@call":"formatDate","args":{"value":"2026-09-04T23:30:00-05:00","format":"yyyy-MM-dd HH:mm"}}`, ``, "2026-09-04 23:30"},
		{`{"@call":"formatDate","args":{"value":"2025-03-09T07:05:00","format":"EEEE MMMM d yyyy HH:mm:ss"}}`, ``, "Sunday March 9 2025 07:05:00"},
		{`{"@call":"formatDate","args":{"value":"2025-03-09T15:05:00","format":"hh:mm a"}}`, ``, "03:05 PM"},
		{`{"@call":"formatDate","args":{"value":"2025-01-01T23:30:00+05:30","format":"yyyy-MM-dd HH:mm"}}`, ``, "2025-01-01 23:30"},
		{`{"@call":"formatDate","args":{"value":"2025-01-01T12:00:00Z","format":"ISO"}}`, ``, "2025-01-01T12:00:00.000Z"},
		{`{"@call":"formatDate","args":{"value":"2025-01-01T12:00:00+02:00","format":"ISO"}}`, ``, "2025-01-01T10:00:00.000Z"},
		{`{"@call":"formatDate","args":{"value":"2025-01-01T12:00:00-05:00","format":"ISO"}}`, ``, "2025-01-01T17:00:00.000Z"},
		{`{"@call":"formatDate","args":{"value":"2025-01-01T12:00:00","format":"ISO"}}`, ``, "2025-01-01T12:00:00.000Z"},
		{`{"@call":"formatDate","args":{"value":"invalid-date","format":"yyyy"}}`, ``, ""},
		{`{"@call":"formatDate","args":{"value":"","format":"yyyy"}}`, ``, ""},
		{`{"@call":"formatDate","args":{"value":"2026-06-10T12:00:00Z","format":"EEEE, MMMM d, yyyy"}}`, ``, "Wednesday, June 10, 2026"},
		// The catalog's own examples of the pattern.
		{`{"@call":"formatDate","args":{"value":"2026-01-16T14:30:00","format":"MMM dd, yyyy"}}`, ``, "Jan 16, 2026"},
		{`{"@call":"formatDate","args":{"value":"2026-01-16T14:30:00","format":"HH:mm"}}`, ``, "14:30"},
		{`{"@call":"formatDate","args":{"value":"2026-01-16T14:30:00","format":"h:mm a"}}`, ``, "2:30 PM"},
		{`{"@call":"formatDate","args":{"value":"2026-01-16T14:30:00","format":"EEEE, d MMMM"}}`, ``, "Friday, 16 January"},
	})
}

func TestEachDateTokenWritesItsField(t *testing.T) {
	// 2025-03-09 was a Sunday [A2UI web_core: "expands each supported
	// TR35 token"].
	for tok, want := range map[string]string{
		"yyyy": "2025", "yy": "25", "MMMM": "March", "MMM": "Mar", "MM": "03", "M": "3",
		"EEEE": "Sunday", "E": "Sun", "dd": "09", "d": "9", "HH": "07", "H": "7",
		"hh": "07", "h": "7", "mm": "05", "ss": "00", "a": "AM",
		// Not tokens, or tokens after the longest that A2UI tries first.
		"yyy": "25y", "EE": "SunSun", "m": "m", "s": "s", "'d'": "'9'", "日": "日",
	} {
		call := `{"@call":"formatDate","args":{"value":"2025-03-09T07:05:00","format":"` + tok + `"}}`
		if got := text(t, "", call, ``); got != want {
			t.Errorf("%q = %q, want %q", tok, got, want)
		}
	}
}

func TestATimestampIsReadOnlyInFull(t *testing.T) {
	for value, want := range map[string]string{
		"2024-02-29":                "2024-02-29 00:00:00.000",
		"2023-02-29":                "",
		"2026-09-04 23:30":          "2026-09-04 23:30:00.000",
		"2026-09-04T23:30:59.1239Z": "2026-09-04 23:30:59.123",
		"2026-09-04T23:30:00+0530":  "2026-09-04 23:30:00.000",
		"+002026-09-04":             "2026-09-04 00:00:00.000",
		"-000044-03-15":             "-44-03-15 00:00:00.000",
		"-000000-01-01":             "",
		"2026-09-04T24:00":          "",
		"2026-09-04T23:60":          "",
		"2026-09-04T23:30:60":       "",
		"2026-09-04T23":             "",
		"2026-09-04Z":               "",
		"2026-09":                   "",
		"2026-09-04T23:30:00+24:00": "",
		"2026-09-04T23:30:00.":      "",
		"2026-09-04T23:30x":         "",
		"+275760-09-13T00:00:00Z":   "275760-09-13 00:00:00.000",
		"+275760-09-13T00:00:01Z":   "",
	} {
		call := `{"@call":"formatDate","args":{"value":` + string(a2ui.AppendValueJSON(nil, a2ui.StringValue(value))) + `,"format":"yyyy-MM-dd HH:mm:ss.SSS"}}`
		got := text(t, "", call, ``)
		// SSS is not a token: the milliseconds come from ISO instead.
		if got != "" {
			iso := text(t, "", strings.Replace(call, "yyyy-MM-dd HH:mm:ss.SSS", "ISO", 1), ``)
			got = strings.TrimSuffix(got, "SSS") + iso[len(iso)-4:len(iso)-1]
		}
		if got != want {
			t.Errorf("%q = %q, want %q", value, got, want)
		}
	}
}

func TestISOWritesAYearOutside0To9999WithSixDigits(t *testing.T) {
	for value, want := range map[string]string{
		"-000044-03-15T12:00:00Z":   "-000044-03-15T12:00:00.000Z",
		"+012026-01-01T00:00:00Z":   "+012026-01-01T00:00:00.000Z",
		"0000-01-01T00:30:00+01:00": "-000001-12-31T23:30:00.000Z",
	} {
		call := `{"@call":"formatDate","args":{"value":"` + value + `","format":"ISO"}}`
		if got := text(t, "", call, ``); got != want {
			t.Errorf("%q = %q, want %q", value, got, want)
		}
	}
}

func TestADateValueIsItsECMAScriptString(t *testing.T) {
	// A false value is "" before it is read; a list is its items joined,
	// as String() writes it; a number is never a timestamp.
	for data, want := range map[string]string{
		`{"d":null}`: "", `{"d":0}`: "", `{"d":false}`: "", `{"d":2026}`: "",
		`{"d":["2026-09-04"]}`: "2026", `{"d":{}}`: "",
	} {
		call := `{"@call":"formatDate","args":{"value":{"@path":"/d"},"format":"yyyy"}}`
		if got := text(t, "", call, data); got != want {
			t.Errorf("%s = %q, want %q", data, got, want)
		}
	}
	// An empty pattern is yyyy-MM-dd; a pattern that is not a string
	// fails.
	if got := text(t, "", `{"@call":"formatDate","args":{"value":"2026-09-04T01:02:03Z","format":{"@path":"/p"}}}`, `{"p":""}`); got != "2026-09-04" {
		t.Errorf("an empty pattern = %q", got)
	}
	if _, err := in(t, "", `{"@call":"formatDate","args":{"value":"2026-09-04","format":{"@path":"/p"}}}`, `{"p":5}`); err == nil {
		t.Error("a pattern of 5 did not fail")
	}
}

func TestADatePatternIsHeldToTheLongestString(t *testing.T) {
	// "a" writes 2 bytes, so a pattern of MaxString/2+1 of them is too
	// long.
	p := strings.Repeat("a", MaxString/2+1)
	if _, err := in(t, "", `{"@call":"formatDate","args":{"value":"2026-09-04","format":{"@path":"/p"}}}`, `{"p":"`+p+`"}`); !errors.Is(err, ErrTooLong) {
		t.Errorf("a pattern of %d as: %v, want ErrTooLong", len(p), err)
	}
}

func TestTheFormatsFollowTheLocale(t *testing.T) {
	// web_core's tests of an explicit locale, and x/text's data for the
	// marks of others.
	check(t, "de-DE", []example{
		{`{"@call":"formatNumber","args":{"value":1234.56,"decimals":2}}`, ``, "1.234,56"},
		{`{"@call":"formatCurrency","args":{"value":-1234.5,"currency":"EUR"}}`, ``, "-€1.234,50"},
		// formatDate writes English names in v1 (B10).
		{`{"@call":"formatDate","args":{"value":"2025-03-09T07:05:00","format":"EEEE MMMM"}}`, ``, "Sunday March"},
		{`{"@call":"formatDate","args":{"value":"2025-03-09T07:05:00","format":"yyyy-MM-dd"}}`, ``, "2025-03-09"},
	})
	check(t, "fr-FR", []example{{`{"@call":"formatNumber","args":{"value":1234567.891}}`, ``, "1\u00a0234\u00a0567,891"}})
	check(t, "en-IN", []example{{`{"@call":"formatNumber","args":{"value":1234567,"decimals":0}}`, ``, "12,34,567"}})
	check(t, "sv-SE", []example{{`{"@call":"formatCurrency","args":{"value":-5,"currency":"SEK","decimals":0}}`, ``, "−kr\u00a05"}})
	check(t, "fa", []example{{`{"@call":"formatNumber","args":{"value":1234.5,"decimals":1}}`, ``, "۱٬۲۳۴٫۵"}})
	check(t, "en-CA", []example{{`{"@call":"formatCurrency","args":{"value":1,"currency":"USD"}}`, ``, "US$1.00"}})
	check(t, "en-US", []example{{`{"@call":"formatCurrency","args":{"value":1,"currency":"CHF"}}`, ``, "CHF\u00a01.00"}})
	// Welsh, whose six categories all differ [A2UI web_core: "applies
	// the CLDR rules of an explicit locale"].
	forms := `"zero":"cathod","one":"gath","two":"gath","few":"cath","many":"chath","other":"cath"`
	for n, want := range map[string]string{"0": "cathod", "1": "gath", "2": "gath", "3": "cath", "6": "chath", "4": "cath"} {
		check(t, "cy", []example{{`{"@call":"pluralize","args":{"value":` + n + `,` + forms + `}}`, ``, want}})
	}
}

func TestALocaleWithNoDataIsEnUS(t *testing.T) {
	// A2UI web_core: "formats as en-US for the unusable tag". userenv
	// gives "" for C, POSIX and a name it cannot read.
	for _, locale := range []string{"", "xx-YY", "zz", "en_US", "!!!"} {
		check(t, locale, []example{
			{`{"@call":"formatNumber","args":{"value":1234.56,"decimals":2}}`, ``, "1,234.56"},
			{`{"@call":"formatCurrency","args":{"value":1234.56,"currency":"USD","decimals":2}}`, ``, "$1,234.56"},
			{`{"@call":"formatDate","args":{"value":"2026-06-10T12:00:00Z","format":"EEEE, MMMM d, yyyy"}}`, ``, "Wednesday, June 10, 2026"},
			{`{"@call":"pluralize","args":{"value":2,"one":"apple","other":"apples"}}`, ``, "apples"},
		})
	}
}

func TestEachCategoryOfTheLocaleFormatsItsOwnFunction(t *testing.T) {
	c, d := callOf(t, `{"@call":"formatString","args":{"value":"${formatNumber(value: 1.5, decimals: 1)} ${formatCurrency(value: 1.5, currency: 'EUR', decimals: 1)} ${pluralize(value: 0, one: 'one', other: 'other')}"}}`, ``)
	for _, x := range []struct {
		l    userenv.Locale
		want string
	}{
		{userenv.Locale{}, "1.5 €1.5 other"},
		{userenv.Locale{Numeric: "de-DE"}, "1,5 €1.5 other"},
		{userenv.Locale{Monetary: "de-DE"}, "1.5 €1,5 other"},
		// In French, 0 is one [CLDR plural rules: fr one is i = 0,1].
		{userenv.Locale{Messages: "fr-FR"}, "1.5 €1.5 one"},
		{userenv.Locale{Time: "de-DE"}, "1.5 €1.5 other"},
	} {
		v, err := NewEnv(d, nil, x.l).Call(c, Root)
		if err != nil || v.S != x.want {
			t.Errorf("%+v: %q, %v, want %q", x.l, v.S, err, x.want)
		}
	}
}

func TestRoundingTakesTheLargerMagnitudeOnATie(t *testing.T) {
	// ECMA-402 ToRawFixed: of two nearest, the larger n; x/text alone
	// rounds a tie to even. 1.005 is below its tie in binary, so it is
	// 1.00, as Intl writes it.
	check(t, "", []example{
		{`{"@call":"formatNumber","args":{"value":0.125,"decimals":2}}`, ``, "0.13"},
		{`{"@call":"formatNumber","args":{"value":2.5,"decimals":0}}`, ``, "3"},
		{`{"@call":"formatNumber","args":{"value":-2.5,"decimals":0}}`, ``, "-3"},
		{`{"@call":"formatNumber","args":{"value":1.005,"decimals":2}}`, ``, "1.00"},
		{`{"@call":"formatNumber","args":{"value":0.0625}}`, ``, "0.063"},
		{`{"@call":"formatCurrency","args":{"value":0.125,"currency":"USD"}}`, ``, "$0.13"},
		{`{"@call":"formatNumber","args":{"value":0.1,"decimals":20}}`, ``, "0.10000000000000000555"},
		{`{"@call":"formatNumber","args":{"value":1180591620717411303424}}`, ``, "1,180,591,620,717,411,303,424"},
		// -0 reads as 0 from JSON, but a string "-0" is -0 (Number).
		{`{"@call":"formatNumber","args":{"value":{"@path":"/z"}}}`, `{"z":"-0"}`, "-0"},
		{`{"@call":"formatNumber","args":{"value":-0.001,"decimals":2}}`, ``, "-0.00"},
		{`{"@call":"formatCurrency","args":{"value":-0.001,"currency":"USD"}}`, ``, "-$0.00"},
		{`{"@call":"formatNumber","args":{"value":1.5,"decimals":2.9}}`, ``, "1.50"},
		// Intl.PluralRules rounds to 3 digits first: 1.0004 is 1, one;
		// 1.5 shows a fraction digit, so other.
		{`{"@call":"pluralize","args":{"value":1.0004,"one":"one","other":"other"}}`, ``, "one"},
		{`{"@call":"pluralize","args":{"value":1.5,"one":"one","other":"other"}}`, ``, "other"},
		{`{"@call":"pluralize","args":{"value":-1,"one":"one","other":"other"}}`, ``, "one"},
	})
}

func TestABadFormatArgumentFailsTheCall(t *testing.T) {
	for _, call := range []string{
		`{"@call":"formatNumber","args":{"value":1,"decimals":101}}`,
		`{"@call":"formatNumber","args":{"value":1,"decimals":-0.5}}`,
		`{"@call":"formatNumber","args":{"value":1,"decimals":{"@path":"/s"}}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":"EURO"}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":"E1R"}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":"ßa"}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":{"@path":"/n"}}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":"USD","decimals":1000}}`,
	} {
		if v, err := in(t, "", call, `{"s":"2","n":5}`); err == nil {
			t.Errorf("%s gave %s", call, a2ui.AppendValueJSON(nil, v))
		}
	}
}

func TestTheLargestNumbersFitTheLongestString(t *testing.T) {
	for _, locale := range []string{"", "fa", "fr-FR", "ar-EG"} {
		for _, call := range []string{
			`{"@call":"formatNumber","args":{"value":-1.7976931348623157e308,"decimals":100}}`,
			`{"@call":"formatCurrency","args":{"value":-1.7976931348623157e308,"currency":"XYZ","decimals":100}}`,
			`{"@call":"pluralize","args":{"value":1.7976931348623157e308,"many":"m","other":"o"}}`,
		} {
			if s := text(t, locale, call, ``); s == "" || len(s) > MaxString {
				t.Errorf("%s in %q: %d bytes", call, locale, len(s))
			}
		}
	}
}
