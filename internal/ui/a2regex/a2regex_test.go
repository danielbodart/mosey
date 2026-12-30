package a2regex

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// The cases of A2UI's conformance suite for regex, by their names
// [A2UI conformance/core/functions.yaml, commit aaf3b14].
func TestTheConformanceCasesOfA2UIMatchAsA2UISays(t *testing.T) {
	for _, c := range []struct {
		name, pattern, value string
		want                 bool
	}{
		{"regex_match", "^[0-9]+$", "12345", true},
		{"regex_mismatch", "^[0-9]+$", "abc", false},
		{"v10_dollar_does_not_match_before_trailing_newline", "^abc$", "abc\n", false},
		{"v10_digit_class_ascii_only", `^\d+$`, "١٢٣", false},
		{"v10_word_class_ascii_only", `^\w+$`, "café", false},
		{"v10_dot_excludes_newline", "^a.b$", "a\nb", false},
		{"v10_case_sensitive", "^abc$", "ABC", false},
		{"v10_word_boundary_ascii_only", `\b`, "é", false},
		{"v10_search_semantics", "abc", "xxabcxx", true},
		{"v10_astral_dot_matches_single_code_point", "^.$", "😀", true},
		{"v10_braced_unicode_escape", `^\u{1F600}+$`, "😀😀", true},
		{"v10_accepts_optional_outer_group", "(?:ab+)?c", "abbc", true},
		{"v10_accepts_disjoint_alternation", "(a|b)*c", "abac", true},
		{"v10_accepts_non_nullable_separator", `\w+\s+\w+`, "hello world", true},
		{"v10_accepts_anchored_email_like", `^[a-z]+@[a-z]+\.com$`, "ada@example.com", true},
		{"v10_accepts_256_code_point_pattern", strings.Repeat("a", 256), strings.Repeat("a", 256), true},
		{"v10_accepts_4096_code_point_value", "^a+$", strings.Repeat("a", 4096), true},
		{"v10_value_exceeding_4096_code_points_returns_invalid", "^a+$", strings.Repeat("a", 4097), false},
	} {
		re, err := Compile(c.pattern)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := re.Match(c.value); got != c.want {
			t.Errorf("%s: %q on %q = %v, want %v", c.name, c.pattern, c.value, got, c.want)
		}
	}
}

func TestTheConformanceCasesOfA2UIAreRefusedWithA2UIsCode(t *testing.T) {
	for _, c := range []struct {
		name, pattern string
		want          Code
	}{
		{"regex_invalid_pattern", "[invalid(", Unsupported},
		{"v10_rejects_backreference", `(a)\1`, Unsupported},
		{"v10_rejects_lookbehind", "(?<=a)b", Unsupported},
		{"v10_rejects_named_group", "(?<n>a)", Unsupported},
		{"v10_rejects_inline_flag", "(?i)a", Unsupported},
		{"v10_rejects_unicode_property", `\p{L}`, Unsupported},
		{"v10_rejects_nested_quantifier_plus", "(a+)+$", Nested},
		{"v10_rejects_nested_quantifier_bounded_outer", "(a*){2,5}", Nested},
		{"v10_rejects_overlapping_alternation_prefix", "(a|ab)*c", Overlapping},
		{"v10_rejects_overlapping_alternation_class", `(\d|[0-5])+`, Overlapping},
		{"v10_rejects_adjacent_overlap_direct", `\d+\d+`, Adjacent},
		{"v10_rejects_adjacent_overlap_across_nullable", `\d+\s*\d+`, Adjacent},
		{"v10_rejects_257_code_point_pattern", strings.Repeat("a", 257), TooLong},
	} {
		_, _, err := Translate(c.pattern)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.want {
			t.Errorf("%s: %q gave %v, want %s", c.name, c.pattern, err, c.want)
		}
	}
}

// The examples of A2UI's protocol text [A2UI v1.0 a2ui_protocol.md,
// "regex examples"], but for the lookahead, which RE2 cannot run.
func TestTheProtocolsExamplesAreAcceptedAndRejectedAsItSays(t *testing.T) {
	for _, p := range []string{`^[a-z]+@[a-z]+\.com$`, `\w+\s+\w+`} {
		if _, _, err := Translate(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{`(a+)+$`, `(a|ab)*c`, `\d+\s*\d+`, `(\w)\1`} {
		if _, _, err := Translate(p); err == nil {
			t.Errorf("%q was accepted", p)
		}
	}
}

func TestALookaheadIsRefusedBecauseRE2HasNone(t *testing.T) {
	for _, p := range []string{`^(?=.*\d).{8,}$`, `a(?!b)`} {
		_, _, err := Translate(p)
		if err == nil || !strings.Contains(err.Error(), "lookahead") {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestTheDialectsSetsAreECMAScriptsNotGos(t *testing.T) {
	for _, c := range []struct {
		pattern, value string
		want           bool
	}{
		{"^a.b$", "a\rb", false},     // the dot stops at CR
		{"^a.b$", "a\u2028b", false}, // and at U+2028
		{`^\s$`, "\u00a0", true},     // \s holds the Unicode spaces
		{`^\s$`, "\ufeff", true},
		{`^\S$`, "x", true},
		{`^[\s]$`, "\u3000", true},
		{`^[^\d]$`, "٣", true},
		{`^\x41\u0042\u{43}$`, "ABC", true},
		{`^\uD83D\uDE00$`, "😀", true}, // a surrogate pair is one code point
		{`^\0$`, "\x00", true},
		{`^[\b]$`, "\b", true},
		{`^[a\-z]$`, "-", true},
		{`^[-a]$`, "-", true},
		{`^[a-]$`, "-", true},
		{`^\/\.\*$`, "/.*", true},
		{`^[]$`, "", false},   // the empty class matches nothing
		{`^[^]$`, "\n", true}, // and its negation anything
		{"^a{2,3}?$", "aaa", true},
		{"^(?:ab){2}$", "abab", true},
		{"^$", "", true},
		{"a|", "zzz", true},
	} {
		re, err := Compile(c.pattern)
		if err != nil {
			t.Errorf("%q: %v", c.pattern, err)
			continue
		}
		if got := re.Match(c.value); got != c.want {
			t.Errorf("%q on %q = %v, want %v", c.pattern, c.value, got, c.want)
		}
	}
}

func TestWhatECMAScriptsUnicodeModeRefusesIsRefused(t *testing.T) {
	for _, p := range []string{
		"a{", "a}", "]", "a{2,1}", "*a", "a**", "^*", `\b+`, "(", "a)", "[a", `\`,
		`\c1`, `\01`, `\k<a>`, `\P{L}`, `\q`, `\-`, `[\d-z]`, `[z-a]`, `[\B]`, `\x4`, `\u{110000}`, `\u{}`,
		"a{1001}", "(?P<n>a)", `[\1]`,
	} {
		if _, _, err := Translate(p); err == nil {
			t.Errorf("%q was accepted", p)
		}
	}
}

func TestALoneSurrogateEscapeMatchesNothing(t *testing.T) {
	re, err := Compile(`^\uD800$`)
	if err != nil {
		t.Fatal(err)
	}
	if re.Match("\ufffd") || re.Match("") {
		t.Error("a lone surrogate matched")
	}
}

func TestAPatternThatWouldCompileLargeIsRefused(t *testing.T) {
	for _, p := range []string{"(?:a{1000}){1000}", "(?:(?:a{30}){30}){30}"} {
		if _, _, err := Translate(p); err == nil {
			t.Errorf("%q was accepted", p)
		}
	}
	if _, size, err := Translate("a{1000}"); err != nil || size > MaxSize {
		t.Errorf("a{1000}: size %d, %v", size, err)
	}
}

func TestWhatTranslateWritesIsGosPlainSyntax(t *testing.T) {
	src, _, err := Translate(`^(a|b)+[^x]\d?$`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := regexp.Compile(src); err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	if strings.ContainsAny(src, ".^$") {
		t.Errorf("%q holds Go's own . ^ or $", src)
	}
}
