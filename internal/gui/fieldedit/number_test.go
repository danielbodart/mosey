package fieldedit

import (
	"math"
	"regexp"
	"strconv"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// order is an owner's surface with a number TextField at /count, whose
// value is data's.
func order(t *testing.T, data string) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1",`+
		`"components":[{"id":"root","component":"TextField","label":"How many","value":{"@path":"/count"},"variant":"number"}],`+
		`"dataModel":`+data+`}}`+"\n"), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var count = a2ui.Pointer{"count"}

// valueAt is the value of the copy c at /count, and whether it has one.
func valueAt(c *Copy, owner *a2ui.Surface) (a2ui.Value, bool) {
	return a2ui.Lookup(c.Of(owner).Data, count)
}

// The forms of HTML's valid floating-point number are numbers, and
// nothing else is [HTML §2.3.4.3]: no '+' before the number, no '.' at
// its end, no exponent without digits, no white space. A number that
// overflows a float64 is none: the data model holds no infinity.
func TestANumberIsHTMLsValidFloatingPointNumber(t *testing.T) {
	for _, s := range []string{"0", "-0", "42", "007", "-12.5", ".5", "-.5", "1e3", "1E-3", "2.5e+10", "1e-400", "1.7976931348623157e308"} {
		if !IsNumber([]byte(s)) {
			t.Errorf("%q is not a number, want one", s)
		}
	}
	for _, s := range []string{"", "-", ".", "-.", "+1", "1.", "1.e3", "e3", "1e", "1e+", "1e-", "--1", "1-", "1.2.3", "1e3e3", " 1", "1 ", "0x10", "NaN", "Inf", "1e400", "-1e400"} {
		if IsNumber([]byte(s)) {
			t.Errorf("%q is a number, want none", s)
		}
	}
}

// A number field takes the characters of the grammar only.
func TestANumberFieldTakesOnlyTheCharactersOfANumber(t *testing.T) {
	if !NumberText("0123456789-+.eE") || !NumberText([]byte("-1.5e3")) || !NumberText("") {
		t.Error("a character of a number is refused")
	}
	for _, s := range []string{"a", "1 ", "1,5", "١", "\n", "\t", "x1"} {
		if NumberText(s) {
			t.Errorf("%q is taken", s)
		}
	}
}

// As the user types a number, each text that is a number is written, as
// a string [A2UI TextField.value, a DynamicString]. A text that is no
// number is not written: the path keeps the last number, and the copy's
// Text is what the field shows (§4.4 of
// docs/plans/base-catalog-and-themes.md: "an invalid value gets an error
// edge and no write").
func TestANumberFieldWritesOnlyANumber(t *testing.T) {
	owner := order(t, `{"count":"2"}`)
	c := New(owner)
	steps := []struct{ typed, shown, written string }{
		{"5", "25", "25"},
		{".", "25.", "25"},
		{"5", "25.5", "25.5"},
		{"e", "25.5e", "25.5"},
		{"-", "25.5e-", "25.5"},
		{"1", "25.5e-1", "25.5e-1"},
	}
	for _, s := range steps {
		c.EditNumber(count, func(e *secret.Entry) { e.Insert(s.typed) })
		if b, ok := c.Text(count); !ok || string(b) != s.shown {
			t.Errorf("after %q the field shows %q, want %q", s.typed, b, s.shown)
		}
		if v, _ := valueAt(c, owner); v.Kind != a2ui.String || v.S != s.written {
			t.Errorf("after %q the copy holds %+v, want the string %q", s.typed, v, s.written)
		}
	}
	if es := c.Edits(); len(es) != 1 || es[0].Value.S != "25.5e-1" {
		t.Errorf("the edits are %+v", es)
	}
}

// A number field whose user typed no number yet writes nothing: the path
// keeps the owner's value, a number too, and the edits of an action carry
// none. A field emptied by the user writes the empty string, as HTML's
// number input gives "" when it is empty.
func TestANumberFieldWritesNothingBeforeItsFirstNumber(t *testing.T) {
	owner := order(t, `{"count":7}`)
	c := New(owner)
	c.EditNumber(count, func(e *secret.Entry) { e.Insert(".") })
	if b, _ := c.Text(count); string(b) != "7." {
		t.Errorf("the field shows %q, want the owner's number and the dot", b)
	}
	if v, _ := valueAt(c, owner); v.Kind != a2ui.Number || v.N != 7 {
		t.Errorf("the copy holds %+v, want the owner's 7", v)
	}
	if es := c.Edits(); len(es) != 0 {
		t.Errorf("the edits are %+v, want none", es)
	}
	c.EditNumber(count, func(e *secret.Entry) { e.Backspace(); e.Backspace() })
	if v, _ := valueAt(c, owner); v.Kind != a2ui.String || v.S != "" {
		t.Errorf("the emptied field writes %+v, want the empty string", v)
	}
}

// The owner's write at the path wins, as for every field (ui.md §7): the
// field's text and the text that it wrote are zeroed and dropped.
func TestTheOwnersWriteWinsOverANumberField(t *testing.T) {
	owner := order(t, `{"count":"2"}`)
	c := New(owner)
	c.EditNumber(count, func(e *secret.Entry) { e.Insert("5.") })
	again := write(t, owner, "/count", a2ui.StringValue("9"))
	if v, _ := valueAt(c, again); v.S != "9" {
		t.Errorf("the copy holds %+v, want the owner's 9", v)
	}
	if _, ok := c.Text(count); ok {
		t.Error("the field's text stays after the owner's write")
	}
}

// A shortText field and a number field at one path: the number field
// keeps what the shortText field wrote until it writes a number, and the
// shortText field writes all of its text again.
func TestAFieldOfAnotherVariantAtTheSamePathKeepsItsWrite(t *testing.T) {
	owner := order(t, `{"count":""}`)
	c := New(owner)
	c.Edit(count, func(e *secret.Entry) { e.Insert("ab") })
	c.EditNumber(count, func(e *secret.Entry) { e.Insert("1") })
	if v, _ := valueAt(c, owner); v.S != "ab" {
		t.Errorf("the copy holds %+v, want the shortText field's ab", v)
	}
	c.Edit(count, func(e *secret.Entry) { e.Insert("c") })
	if v, _ := valueAt(c, owner); v.S != "ab1c" {
		t.Errorf("the copy holds %+v, want all of the text", v)
	}
}

// reference is HTML's grammar of a valid floating-point number as a
// regular expression, which FuzzIsNumber holds IsNumber to.
var reference = regexp.MustCompile(`^-?([0-9]+(\.[0-9]+)?|\.[0-9]+)([eE][-+]?[0-9]+)?$`)

// IsNumber reads text that an owner sends (a field's value) and that the
// user types. It agrees with HTML's grammar as a regular expression and
// with ParseFloat's range, and a number field writes only such a text,
// as a string.
func FuzzIsNumber(f *testing.F) {
	for _, s := range []string{"", "-", "0", "-12.5", ".5", "1.", "1e3", "1e400", "+1", "1e-", "--1", "١"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		want := reference.MatchString(s)
		if want {
			v, err := strconv.ParseFloat(s, 64)
			want = err == nil && !math.IsInf(v, 0)
		}
		if got := IsNumber([]byte(s)); got != want {
			t.Fatalf("IsNumber(%q) = %v, want %v", s, got, want)
		}
		if !NumberText(s) || len(s) > secret.MaxFieldText {
			return
		}
		owner := order(t, `{"count":"0"}`)
		c := New(owner)
		c.EditNumber(count, func(e *secret.Entry) { e.Backspace(); e.Insert(s) })
		v, _ := valueAt(c, owner)
		if v.Kind != a2ui.String || !(v.S == "" || IsNumber([]byte(v.S))) {
			t.Fatalf("typing %q wrote %+v", s, v)
		}
		if (s == "" || want) && v.S != s {
			t.Fatalf("typing the number %q wrote %q", s, v.S)
		}
	})
}
