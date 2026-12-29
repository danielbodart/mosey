package checks

import (
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// surface is the surface of one createSurface line, as the client holds
// it.
func surface(t testing.TB, components, data string) *a2ui.Surface {
	t.Helper()
	body := `"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `","components":[` + components + "]"
	if data != "" {
		body += `,"dataModel":` + data
	}
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{`+body+"}}\n"), a2ui.Remote)
	if err != nil {
		t.Fatalf("CheckJSONLine: %v", err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatalf("NewSurface: %v", err)
	}
	return s
}

// callOf is the call of the JSON call, read by a2ui as the text of a
// Text, with data as the data model.
func callOf(t testing.TB, call, data string) (*a2ui.Call, a2ui.Value) {
	t.Helper()
	s := surface(t, `{"id":"root","component":"Text","text":`+call+`}`, data)
	return s.Components["root"].Props[0].Dyn.Call, s.Data
}

func eval(t testing.TB, call, data string, sc Scope) (a2ui.Value, error) {
	t.Helper()
	c, d := callOf(t, call, data)
	return NewEnv(d, nil, userenv.Locale{}).Call(c, sc)
}

func valid(v a2ui.Value) string {
	if b, ok := validity(v); ok {
		if b {
			return "valid"
		}
		return "invalid"
	}
	if v.Kind == a2ui.Bool {
		if v.B {
			return "true"
		}
		return "false"
	}
	return string(a2ui.AppendValueJSON(nil, v))
}

type fcase struct {
	name, call, data, want string
}

func run(t *testing.T, cases []fcase) {
	t.Helper()
	for _, c := range cases {
		v, err := eval(t, c.call, c.data, Root)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := valid(v); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// The cases of A2UI's conformance suite [A2UI conformance/core/
// functions.yaml, commit aaf3b14], by their names. A literal that a2ui
// takes only as a binding (B23: a literal argument has its parameter's
// type) is in the data model.
func TestRequiredIsA2UIs(t *testing.T) {
	run(t, []fcase{
		{"required_string_valid", `{"@call":"required","args":{"value":"hello"}}`, ``, "valid"},
		{"required_string_empty", `{"@call":"required","args":{"value":""}}`, ``, "invalid"},
		{"required_null", `{"@call":"required","args":{"value":{"@path":"/v"}}}`, `{"v":null}`, "invalid"},
		{"required_absent", `{"@call":"required","args":{"value":{"@path":"/v"}}}`, `{}`, "invalid"},
		{"required_array_valid", `{"@call":"required","args":{"value":{"@path":"/v"}}}`, `{"v":[1,2]}`, "valid"},
		{"required_array_empty", `{"@call":"required","args":{"value":{"@path":"/v"}}}`, `{"v":[]}`, "invalid"},
		{"required_object_empty", `{"@call":"required","args":{"value":{"@path":"/v"}}}`, `{"v":{}}`, "valid"},
		{"required_number_zero", `{"@call":"required","args":{"value":0}}`, ``, "valid"},
	})
}

func TestEmailIsA2UIs(t *testing.T) {
	run(t, []fcase{
		{"email_valid", `{"@call":"email","args":{"value":"user@example.com"}}`, ``, "valid"},
		{"email_invalid_no_domain", `{"@call":"email","args":{"value":"invalid-email"}}`, ``, "invalid"},
		{"email_invalid_single_char_tld", `{"@call":"email","args":{"value":"test@test.c"}}`, ``, "invalid"},
		{"two @", `{"@call":"email","args":{"value":"a@b@c.com"}}`, ``, "invalid"},
		{"a digit in the tld", `{"@call":"email","args":{"value":"a@b.c0m"}}`, ``, "invalid"},
		{"no local part", `{"@call":"email","args":{"value":"@b.com"}}`, ``, "invalid"},
		{"a dot first in the domain", `{"@call":"email","args":{"value":"a@.com"}}`, ``, "invalid"},
		{"dots in the domain", `{"@call":"email","args":{"value":"a.b+c@x.y-z.co.uk"}}`, ``, "valid"},
		{"a trailing newline", `{"@call":"email","args":{"value":"a@b.com\n"}}`, ``, "invalid"},
		{"a number", `{"@call":"email","args":{"value":{"@path":"/v"}}}`, `{"v":5}`, "invalid"},
	})
}

func TestLengthIsA2UIs(t *testing.T) {
	run(t, []fcase{
		{"length_string_valid", `{"@call":"length","args":{"value":"hello","min":3,"max":10}}`, ``, "valid"},
		{"length_string_too_short", `{"@call":"length","args":{"value":"hi","min":3}}`, ``, "invalid"},
		{"length_string_too_long", `{"@call":"length","args":{"value":"hello world","max":5}}`, ``, "invalid"},
		{"length_array_count_valid", `{"@call":"length","args":{"value":{"@path":"/v"},"min":2,"max":4}}`, `{"v":["a","b","c"]}`, "valid"},
		{"length_array_count_too_short", `{"@call":"length","args":{"value":{"@path":"/v"},"min":2}}`, `{"v":["a"]}`, "invalid"},
		{"length_null_value", `{"@call":"length","args":{"value":{"@path":"/v"},"max":10}}`, `{"v":null}`, "valid"},
		{"length_null_value_too_short", `{"@call":"length","args":{"value":{"@path":"/v"},"min":1}}`, `{"v":null}`, "invalid"},
		{"code points, not bytes", `{"@call":"length","args":{"value":"日本語","max":3}}`, ``, "valid"},
	})
}

func TestNumericIsA2UIs(t *testing.T) {
	bound := func(v string) string { return `{"v":` + v + `}` }
	n := `{"@call":"numeric","args":{"value":{"@path":"/v"},"min":0,"max":10}}`
	run(t, []fcase{
		{"numeric_valid_float", `{"@call":"numeric","args":{"value":42.5,"min":0,"max":100}}`, ``, "valid"},
		{"numeric_valid_string", `{"@call":"numeric","args":{"value":{"@path":"/v"},"min":0,"max":100}}`, bound(`"42.5"`), "valid"},
		{"numeric_too_small", `{"@call":"numeric","args":{"value":-5,"min":0}}`, ``, "invalid"},
		{"numeric_too_large", `{"@call":"numeric","args":{"value":150,"max":100}}`, ``, "invalid"},
		{"numeric_unparseable_string", n, bound(`"not_a_number"`), "invalid"},
		{"v10_numeric_string_binding_valid", n, bound(`"3"`), "valid"},
		{"v10_numeric_string_binding_out_of_range", n, bound(`"15"`), "invalid"},
		{"v10_numeric_string_binding_empty", n, bound(`""`), "invalid"},
		{"v10_numeric_string_binding_whitespace", n, bound(`"   "`), "invalid"},
		{"v10_numeric_string_binding_infinity", n, bound(`"Infinity"`), "invalid"},
		{"v10_numeric_string_binding_nan", n, bound(`"NaN"`), "invalid"},
		{"v10_numeric_string_binding_hex", n, bound(`"0x10"`), "invalid"},
		{"v10_numeric_string_binding_underscores", n, bound(`"1_000"`), "invalid"},
		{"v10_numeric_null_binding", n, bound(`null`), "invalid"},
		{"v10_numeric_unset_binding", n, `{}`, "invalid"},
		{"a trimmed string", n, bound(`" 7 "`), "valid"},
		{"a leading dot", n, bound(`".5"`), "valid"},
		{"a boolean is 1", n, bound(`true`), "valid"},
		{"a huge exponent", n, bound(`"1e999"`), "invalid"},
	})
}

func TestTheLogicalFunctionsCoerceAsA2UISays(t *testing.T) {
	two := func(fn string) string {
		return `{"@call":"` + fn + `","args":{"values":[{"@path":"/a"},{"@path":"/b"}]}}`
	}
	not := `{"@call":"not","args":{"value":{"@path":"/a"}}}`
	run(t, []fcase{
		{"and_all_true", `{"@call":"and","args":{"values":[true,true]}}`, ``, "true"},
		{"and_one_false", `{"@call":"and","args":{"values":[true,false]}}`, ``, "false"},
		{"and_truthiness_coercion_true", two("and"), `{"a":1,"b":"non-empty"}`, "false"},
		{"and_coercion_string_true", two("and"), `{"a":"TRUE","b":2}`, "true"},
		{"and_truthiness_coercion_false", two("and"), `{"a":1,"b":""}`, "false"},
		{"or_all_false", `{"@call":"or","args":{"values":[false,false]}}`, ``, "false"},
		{"or_one_true", `{"@call":"or","args":{"values":[false,true]}}`, ``, "true"},
		{"or_truthiness_coercion_true", two("or"), `{"a":0,"b":"yes"}`, "false"},
		{"or_coercion_null_and_object", two("or"), `{"a":null,"b":{}}`, "false"},
		{"not_true", `{"@call":"not","args":{"value":true}}`, ``, "false"},
		{"not_false", `{"@call":"not","args":{"value":false}}`, ``, "true"},
		{"not_truthiness_falsy", not, `{"a":""}`, "true"},
		{"not_truthiness_truthy", not, `{"a":"hello"}`, "true"},
		{"and_validation_result_operands", two("and"), `{"a":{"valid":true},"b":{"valid":false,"message":"Required","code":"required"}}`, "false"},
		{"or_validation_result_operands", two("or"), `{"a":{"valid":false},"b":{"valid":false}}`, "false"},
		{"not_validation_result_operand", not, `{"a":{"valid":false}}`, "true"},
		{"v10_validation_result_coerced_in_not_operand_on_surface",
			`{"@call":"not","args":{"value":{"@call":"required","args":{"value":""}}}}`, ``, "true"},
		{"v10_validation_result_coerced_in_and_operands_on_surface",
			`{"@call":"and","args":{"values":[{"@call":"required","args":{"value":{"@path":"/email"}}},{"@call":"required","args":{"value":{"@path":"/phone"}}}]}}`,
			`{"email":"a@b.c","phone":""}`, "false"},
		{"NaN is false", not, `{"a":"x"}`, "true"},
		{"false in capitals", not, `{"a":"FALSE"}`, "true"},
	})
}

func TestFormatStringIsA2UIs(t *testing.T) {
	f := func(tpl string) string {
		return `{"@call":"formatString","args":{"value":` + string(a2ui.AppendValueJSON(nil, a2ui.StringValue(tpl))) + `}}`
	}
	str := func(s string) string { return string(a2ui.AppendValueJSON(nil, a2ui.StringValue(s))) }
	run(t, []fcase{
		{"format_string_basic", f("Hello World"), ``, str("Hello World")},
		{"format_string_null_coercion", f("Greeting: ${null}"), ``, str("Greeting: ")},
		{"v10_format_string_template_call_inherits_catalog_nested",
			f("Count: ${not(value: not(value: true))}"), ``, str("Count: true")},
		{"expression_parser_string_interpolation_multiple_bindings",
			f("Hi ${/user/name}, you have ${/user/unreadCount} new"), `{"user":{"name":"Alice","unreadCount":5}}`,
			str("Hi Alice, you have 5 new")},
		{"expression_parser_escaped_interpolation_sequence", f(`Cost: \${/amount} is ${/amount}`), `{"amount":100}`,
			str("Cost: ${/amount} is 100")},
		{"expression_parser_data_type_coercion_matrix", f("${/isActive} ${/score} ${/list} ${/obj} ${/none}"),
			`{"isActive":true,"score":98.5,"list":[1,"a",null],"obj":{"b":1,"a":"x"}}`,
			str(`true 98.5 [1,"a",null] {"a":"x","b":1} `)},
		{"expr_string_escapes", f(`${'line\nbreak'}`), ``, str("line\nbreak")},
		{"expr_string_escaped_quote", f(`${'it\'s'}`), ``, str("it's")},
		{"expr_numbers", f("${42} ${1.5} ${-42} ${1e5} ${1.5e-3} ${2.5E+4} ${007} ${1.} ${.5} ${-.5} ${+1} ${-0} ${1e21} ${1e-7}"), ``,
			str("42 1.5 -42 100000 0.0015 25000 7 1 0.5 -0.5 1 0 1e+21 1e-7")},
		{"expr_boolean_literals", f("${true} ${false}"), ``, str("true false")},
		{"expr_keyword_prefix_is_a_path", f("${trueish}"), `{"trueish":"t"}`, str("t")},
		{"expr_nested_interpolation", f("${${'hello'}}"), ``, str("hello")},
		{"expr_nested_path_interpolation", f("${${/n}}"), `{"n":"x"}`, str("x")},
		{"expr_whitespace_around_expression", f("${   /user/name   }"), `{"user":{"name":"Ada"}}`, str("Ada")},
		{"expr_escaped_and_real_marker", f(`\${literal} ${real}`), `{"real":"R"}`, str("${literal} R")},
		{"expr_null_keyword_produces_no_part", f("a${null}b"), ``, str("ab")},
		{"expr_string_escapes_tab_cr_backslash", f(`${'a\tb\rc\\d'}`), ``, str("a\tb\rc\\d")},
		{"expr_string_unknown_escape_keeps_character", f(`${'a\qb'}`), ``, str("aqb")},
		{"expr_function_call_trailing_comma", f("${length(value: 'ab', max: 2,)}"), ``, str(`{"valid":true}`)},
		{"a lone backslash", f(`a\b ${'x'}`), ``, str(`a\b x`)},
		{"a call in a template", f("${email(value: /e)}"), `{"e":"a@b.co"}`, str(`{"valid":true}`)},
		{"a relative path in the root", f("${name}"), `{"name":"N"}`, str("N")},
	})
}

func TestATemplateThatA2UIRefusesFailsTheCall(t *testing.T) {
	for _, tpl := range []string{
		"hello ${world", "${add(a: 1)}", "${noSuchFn()}", "${a½}", "${true false}", "${1.2.3}", "${1e}", "${1e999}",
		"${-1x}", "${a b}", "${not(1)}", "${not(value 1)}", "${not(: true)}", "${not(value: true}", "${@index}",
		"${'open}", "${not(value: 'x')}", "${formatString(value: '${1}', value2: 1)}", "${.5.5}",
	} {
		c, d := callOf(t, `{"@call":"formatString","args":{"value":"x"}}`, `{"t":`+string(a2ui.AppendValueJSON(nil, a2ui.StringValue(tpl)))+`}`)
		c.Args[0].Value = a2ui.Dyn{Bound: true, Path: "/t"}
		if v, err := NewEnv(d, nil, userenv.Locale{}).Call(c, Root); err == nil {
			t.Errorf("%q gave %v", tpl, v)
		}
	}
}

func TestIndexIsTheRowsPlaceInTheInnermostTemplate(t *testing.T) {
	sc := Scope{Row: a2ui.Pointer{"items", "1"}, Index: 1}
	for call, want := range map[string]string{
		`{"@call":"@index"}`:                                                         "1",
		`{"@call":"@index","args":{}}`:                                               "1",
		`{"@call":"@index","args":{"offset":1}}`:                                     "2",
		`{"@call":"@index","args":{"offset":{"@path":"/off"}}}`:                      "-9",
		`{"@call":"formatString","args":{"value":"#${@index(offset: 1)} ${title}"}}`: `"#2 Second"`,
	} {
		v, err := eval(t, call, `{"off":-10,"items":[{"title":"First"},{"title":"Second"}]}`, sc)
		if err != nil {
			t.Errorf("%s: %v", call, err)
			continue
		}
		if got := valid(v); got != want {
			t.Errorf("%s: %s, want %s", call, got, want)
		}
	}
	// Outside a template it fails [A2UI conformance:
	// v10_format_string_index_stays_catalogless_without_default].
	for _, call := range []string{`{"@call":"@index"}`, `{"@call":"formatString","args":{"value":"${@index()}"}}`} {
		if _, err := eval(t, call, ``, Root); !errors.Is(err, ErrNoTemplate) {
			t.Errorf("%s at the root: %v, want ErrNoTemplate", call, err)
		}
	}
}

func TestTheLocaleFunctionsWaitForStep17(t *testing.T) {
	for _, call := range []string{
		`{"@call":"formatNumber","args":{"value":1}}`,
		`{"@call":"formatCurrency","args":{"value":1,"currency":"EUR"}}`,
		`{"@call":"formatDate","args":{"value":"2026-08-26","format":"yyyy"}}`,
		`{"@call":"pluralize","args":{"value":1,"one":"a","other":"b"}}`,
	} {
		if _, err := eval(t, call, ``, Root); !errors.Is(err, ErrNotYet) {
			t.Errorf("%s: %v, want ErrNotYet", call, err)
		}
	}
}

func TestRegexMatchesTheValueAsText(t *testing.T) {
	re := func(p string) string {
		return `{"@call":"regex","args":{"value":{"@path":"/v"},"pattern":` + string(a2ui.AppendValueJSON(nil, a2ui.StringValue(p))) + `}}`
	}
	run(t, []fcase{
		{"regex_match", re("^[0-9]+$"), `{"v":"12345"}`, "valid"},
		{"regex_mismatch", re("^[0-9]+$"), `{"v":"abc"}`, "invalid"},
		{"a number is its text", re("^12$"), `{"v":12}`, "valid"},
		{"null is empty", re("^$"), `{"v":null}`, "valid"},
		{"absent is empty", re("^$"), `{}`, "valid"},
		{"a list is joined", re("^1,,a$"), `{"v":[1,null,"a"]}`, "valid"},
		{"an object", re(`^\[object Object\]$`), `{"v":{"a":1}}`, "valid"},
		// A list's text is its items' joined with ",".
		{"v10_value_exceeding_4096_code_points_returns_invalid", re("a"),
			`{"v":["` + strings.Repeat("a", 2048) + `","` + strings.Repeat("a", 2048) + `"]}`, "invalid"},
		{"v10_accepts_4096_code_point_value", re("a"),
			`{"v":["` + strings.Repeat("a", 2047) + `","` + strings.Repeat("a", 2048) + `"]}`, "valid"},
	})
}

func TestChecksGiveTheMessagesOfTheChecksThatFail(t *testing.T) {
	s := surface(t, `{"id":"root","component":"CheckBox","label":"E","value":true,"@checks":[`+
		`{"condition":{"@call":"required","args":{"value":{"@path":"/e"}}},"message":"Needed"},`+
		`{"condition":{"@call":"email","args":{"value":{"@path":"/e"}}},"message":"Not an email"},`+
		`{"condition":{"@path":"/server"},"message":"Server says no"},`+
		`{"condition":{"@path":"/warn"},"message":"unused"},`+
		`{"condition":{"@path":"/ok"}}]}`,
		`{"e":"","server":{"valid":false,"message":"Taken"},"warn":{"valid":false,"severity":"warning"},"ok":false}`)
	p, _ := s.Components["root"].Prop(3)
	r := NewEnv(s.Data, nil, userenv.Locale{}).Checks(p.Pairs, Root)
	want := []Message{{"Needed", "error"}, {"Not an email", "error"}, {"Taken", "error"}, {"unused", "warning"}, {DefaultMessage, "error"}}
	if r.Valid || len(r.Messages) != len(want) {
		t.Fatalf("%+v", r)
	}
	for i := range want {
		if r.Messages[i] != want[i] {
			t.Errorf("message %d: %+v, want %+v", i, r.Messages[i], want[i])
		}
	}
	if got := r.Errors(); len(got) != 4 {
		t.Errorf("Errors: %v", got)
	}
}

func TestAWarningAloneLeavesAComponentValid(t *testing.T) {
	s := surface(t, `{"id":"root","component":"CheckBox","label":"A","value":true,"@checks":[{"condition":{"@path":"/w"}}]}`,
		`{"w":{"valid":false,"severity":"info","message":"FYI"}}`)
	p, _ := s.Components["root"].Prop(3)
	if r := NewEnv(s.Data, nil, userenv.Locale{}).Checks(p.Pairs, Root); !r.Valid || len(r.Messages) != 1 || r.Messages[0].Text != "FYI" {
		t.Errorf("%+v", r)
	}
}

func TestAnEnvStopsAtItsBudget(t *testing.T) {
	c, d := callOf(t, `{"@call":"not","args":{"value":{"@path":"/b"}}}`, `{"b":true}`)
	e := NewEnv(d, nil, userenv.Locale{})
	for range MaxEvals {
		if _, err := e.Call(c, Root); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Call(c, Root); !errors.Is(err, ErrBudget) || !e.Spent() {
		t.Fatalf("%v, want ErrBudget", err)
	}
}

func TestAResultOverMaxStringFails(t *testing.T) {
	long := strings.Repeat("x", MaxString/2+1)
	if _, err := eval(t, `{"@call":"formatString","args":{"value":"${/a}${/a}"}}`, `{"a":"`+long+`"}`, Root); !errors.Is(err, ErrTooLong) {
		t.Errorf("%v, want ErrTooLong", err)
	}
}

func TestJSNumberIsECMAScriptsToString(t *testing.T) {
	for n, want := range map[float64]string{
		0: "0", 1: "1", -1.5: "-1.5", 123456789012345680000: "123456789012345680000", 1e21: "1e+21",
		1.5e300: "1.5e+300", 0.000001: "0.000001", 1e-7: "1e-7", 1.25e-8: "1.25e-8", 0.30000000000000004: "0.30000000000000004",
		98.5: "98.5", 5e-324: "5e-324",
	} {
		if got := jsNumber(n); got != want {
			t.Errorf("%v: %s, want %s", n, got, want)
		}
	}
}
