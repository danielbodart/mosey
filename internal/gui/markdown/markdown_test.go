package markdown

import (
	"reflect"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

func r(text string, st Style) Run { return Run{Text: text, Style: st} }

// B12: bold, italic and inline code, each as runs of their own style.
func TestBoldItalicAndCodeAreRunsOfTheirOwnStyle(t *testing.T) {
	for in, want := range map[string][]Run{
		"plain":                {r("plain", 0)},
		"**bold**":             {r("bold", Bold)},
		"__bold__":             {r("bold", Bold)},
		"*it*":                 {r("it", Italic)},
		"_it_":                 {r("it", Italic)},
		"`code`":               {r("code", Code)},
		"a **b** c":            {r("a ", 0), r("b", Bold), r(" c", 0)},
		"***both***":           {r("both", Bold|Italic)},
		"**a *b* c**":          {r("a ", Bold), r("b", Bold|Italic), r(" c", Bold)},
		"**a `b` c**":          {r("a ", Bold), r("b", Bold|Code), r(" c", Bold)},
		"run `x` and `y`":      {r("run ", 0), r("x", Code), r(" and ", 0), r("y", Code)},
		"line\n**two**":        {r("line\n", 0), r("two", Bold)},
		"*a\nb*":               {r("a\nb", Italic)},
		"x *y* z _w_ q":        {r("x ", 0), r("y", Italic), r(" z ", 0), r("w", Italic), r(" q", 0)},
		"*a **b** c*":          {r("a ", Italic), r("b", Bold|Italic), r(" c", Italic)},
		"*a*b*":                {r("a", Italic), r("b*", 0)},
		"**a*":                 {r("*", 0), r("a", Italic)},
		"*a**":                 {r("a", Italic), r("*", 0)},
		"é*ü*":                 {r("é", 0), r("ü", Italic)},
		"日本**語**":              {r("日本", 0), r("語", Bold)},
		"*(a)*":                {r("(a)", Italic)},
		"**foo*bar*baz**":      {r("foo", Bold), r("bar", Bold|Italic), r("baz", Bold)},
		"*foo**bar**baz*":      {r("foo", Italic), r("bar", Bold|Italic), r("baz", Italic)},
		"foo***bar***baz":      {r("foo", 0), r("bar", Bold|Italic), r("baz", 0)},
		"*foo**bar*":           {r("foo**bar", Italic)},
		"`` `a` ``":            {r("`a`", Code)},
		"``a`b``":              {r("a`b", Code)},
		"` a `":                {r("a", Code)},
		"`  `":                 {r("  ", Code)},
		"`*a*`":                {r("*a*", Code)},
		"*`a*`":                {r("*", 0), r("a*", Code)},
		"\\*a\\*":              {r("*a*", 0)},
		"\\\\*a*":              {r("\\", 0), r("a", Italic)},
		"\\a\\":                {r("\\a\\", 0)},
		"\\`a`":                {r("`a`", 0)},
		"`a\\`b`":              {r("a\\", Code), r("b`", 0)},
		"a\\_b":                {r("a_b", 0)},
		"\\[a](b)":             {r("[a](b)", 0)},
		"\u00a0*a*\u00a0":      {r("\u00a0", 0), r("a", Italic), r("\u00a0", 0)},
		"*\u00a0a*":            {r("*\u00a0a*", 0)},
		"`a``b`":               {r("a``b", Code)},
		"<b>x</b> **y**":       {r("<b>x</b> ", 0), r("y", Bold)},
		"<i>*x*</i>":           {r("<i>", 0), r("x", Italic), r("</i>", 0)},
		"# not a heading":      {r("# not a heading", 0)},
		"- not a list":         {r("- not a list", 0)},
		"![alt](img.png)":      {r("![alt](img.png)", 0)},
		"~~not struck~~":       {r("~~not struck~~", 0)},
		"a[b]c **d**":          {r("a[b]c ", 0), r("d", Bold)},
		"[*a*] (b)":            {r("[", 0), r("a", Italic), r("] (b)", 0)},
		"a < b and *c* > d":    {r("a < b and ", 0), r("c", Italic), r(" > d", 0)},
		"<>*a*":                {r("<>", 0), r("a", Italic)},
		"**":                   {r("**", 0)},
		"*":                    {r("*", 0)},
		"`":                    {r("`", 0)},
		"a * b * c":            {r("a * b * c", 0)},
		"2*3*4":                {r("2", 0), r("3", Italic), r("4", 0)},
		"x_y_z":                {r("x_y_z", 0)},
		"snake_case_name":      {r("snake_case_name", 0)},
		"_a_b":                 {r("_a_b", 0)},
		"id_ed25519":           {r("id_ed25519", 0)},
		"/home/u/.ssh/id_rsa:": {r("/home/u/.ssh/id_rsa:", 0)},
	} {
		if got := Parse(in); !reflect.DeepEqual(got, want) {
			t.Errorf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Parse(""); got != nil {
		t.Errorf("the empty text gives %q", got)
	}
}

// B12: link syntax shows as plain text, exactly as written, so no URL
// hides behind a label. No mark counts inside it, and its backslashes
// stay. The same holds for an autolink and an HTML tag.
func TestLinkSyntaxShowsExactlyAsWritten(t *testing.T) {
	for _, in := range []string{
		"[docs](https://example.com/a_b_c)",
		"[**docs**](https://example.com/*x*)",
		"[a](b\\_c)",
		"[a](<x y> \"title\")",
		"![logo](data:image/png;base64,AAAA)",
		"<https://example.com/_x_>",
		"<me@example.com>",
	} {
		if got := Parse(in); !reflect.DeepEqual(got, []Run{r(in, 0)}) {
			t.Errorf("Parse(%q) = %q; want it as written", in, got)
		}
	}
	got := Parse("see [docs](https://e.com/_a_) or **ask**")
	if want := []Run{r("see [docs](https://e.com/_a_) or ", 0), r("ask", Bold)}; !reflect.DeepEqual(got, want) {
		t.Errorf("a link beside a mark: %q", got)
	}
}

// A text past MaxInput, or with more than MaxRuns runs, is one plain run
// of the text, exactly as written. MaxInput is the longest string that a
// surface holds.
func TestATextPastTheBoundsIsOnePlainRun(t *testing.T) {
	if MaxInput != tlv.MaxLongText {
		t.Errorf("MaxInput is %d; the longest string of a surface is %d", MaxInput, tlv.MaxLongText)
	}
	long := strings.Repeat("**a** ", MaxInput/6+1)
	if got := Parse(long); len(got) != 1 || got[0] != r(long, 0) {
		t.Errorf("a text over MaxInput gives %d runs", len(got))
	}
	many := strings.Repeat("*a* ", MaxRuns/2+1)
	if got := Parse(many); len(got) != 1 || got[0] != r(many, 0) {
		t.Errorf("a text of more than MaxRuns runs gives %d runs", len(got))
	}
	under := strings.Repeat("*a* ", MaxRuns/2-1)
	if got := Parse(under); len(got) != MaxRuns-2 {
		t.Errorf("a text of %d runs gives %d", MaxRuns-2, len(got))
	}
}

// Escape makes any text show exactly: Parse of it is one plain run of the
// text. mosey's own surfaces show their facts with it.
func TestAnEscapedTextShowsExactly(t *testing.T) {
	for _, s := range []string{
		"plain", "a*b*c", "_x_", "**y**", "`z`", "[a](b_c)", "<x>", "\\", "\\*", "a\\_b", "mosey: copy to _build_?",
	} {
		if got := Parse(Escape(s)); !reflect.DeepEqual(got, []Run{r(s, 0)}) {
			t.Errorf("Parse(Escape(%q)) = %q", s, got)
		}
	}
	if Escape("plain host-1.example") != "plain host-1.example" {
		t.Error("Escape changed a text with no marks")
	}
}

// The work stays close to linear in the text: the worst cases that a
// naive parser takes in time n² go fast.
func TestHostileTextsParseInBoundedWork(t *testing.T) {
	for _, s := range []string{
		strings.Repeat("*", MaxInput),
		strings.Repeat("*a", MaxInput/2),
		strings.Repeat("_a ", MaxInput/3),
		strings.Repeat("[", MaxInput),
		strings.Repeat("[a](", MaxInput/4),
		strings.Repeat("<", MaxInput),
		strings.Repeat("`", MaxInput),
		func() string {
			var b strings.Builder
			for n := 1; b.Len() < MaxInput-200; n++ {
				b.WriteString(strings.Repeat("`", n) + "x")
			}
			return b.String()
		}(),
		strings.Repeat("a**b*", MaxInput/5),
	} {
		runs := Parse(s)
		checkRuns(t, s, runs)
	}
}

// checkRuns holds runs, Parse(s), to the invariants of FuzzParse.
func checkRuns(t *testing.T, s string, runs []Run) {
	t.Helper()
	if len(runs) > MaxRuns {
		t.Fatalf("%d runs, over MaxRuns", len(runs))
	}
	if s == "" && runs != nil {
		t.Fatal("the empty text has runs")
	}
	if s != "" && len(runs) == 0 {
		t.Fatal("a text has no runs")
	}
	for i, run := range runs {
		if run.Text == "" {
			t.Fatalf("run %d is empty", i)
		}
		if run.Style&^(Bold|Italic|Code) != 0 {
			t.Fatalf("run %d has the style %b", i, run.Style)
		}
		if i > 0 && runs[i-1].Style == run.Style {
			t.Fatalf("runs %d and %d have one style", i-1, i)
		}
	}
	// The plain text is s less some of the characters that a mark is
	// made of: the parser takes away marks and adds nothing.
	plain := Plain(runs)
	j := 0
	for i := 0; i < len(s); i++ {
		if j < len(plain) && plain[j] == s[i] {
			j++
			continue
		}
		if !strings.ContainsRune("\\`*_ ", rune(s[i])) {
			t.Fatalf("the plain text %q drops %q at %d of %q", plain, s[i], i, s)
		}
	}
	if j != len(plain) {
		t.Fatalf("the plain text %q is not in %q", plain, s)
	}
	// A text with no character of a mark or of literal syntax is one
	// plain run of itself.
	if s != "" && !strings.ContainsAny(s, "\\`[<*_") && (len(runs) != 1 || runs[0] != r(s, 0)) {
		t.Fatalf("a text with no marks gives %q", runs)
	}
}
