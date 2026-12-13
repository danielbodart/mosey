package a2ui

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// deep is a value of n arrays, one inside another, around a number.
func deep(n int) Value {
	v := NumberValue(1)
	for range n {
		v = ArrayOf(v)
	}
	return v
}

// The model's values are ui/tlv's, so the JSON checks and the wire hold a
// value to one set of rules (ui.md §4.2): one depth count, in which a
// scalar adds no level, and the same MaxString and MaxItems.
func TestAValueIsHeldToUITLVsRules(t *testing.T) {
	for name, c := range map[string]struct {
		v  Value
		ok bool
	}{
		"an object":               {ObjectOf(M("b", NumberValue(1)), M("a", StringValue("x"))), true},
		"MaxDepth levels":         {deep(tlv.MaxDepth), true},
		"one level more":          {deep(tlv.MaxDepth + 1), false},
		"NaN":                     {NumberValue(math.NaN()), false},
		"infinity":                {NumberValue(math.Inf(1)), false},
		"a duplicate key":         {ObjectOf(M("a", NumberValue(1)), M("a", NumberValue(2))), false},
		"unsorted keys":           {Value{Kind: Object, O: []Member{M("b", NumberValue(1)), M("a", NumberValue(2))}}, false},
		"a C0 control":            {StringValue("\x1b"), false},
		"TAB and LF":              {StringValue("\t\n"), true},
		"not UTF-8":               {StringValue("\xff"), false},
		"a long string":           {StringValue(strings.Repeat("x", tlv.MaxString+1)), false},
		"a long key":              {ObjectOf(M(strings.Repeat("x", tlv.MaxString+1), NumberValue(1))), false},
		"too many items":          {ArrayOf(make([]Value, tlv.MaxItems+1)...), false},
		"MaxItems items":          {ArrayOf(make([]Value, tlv.MaxItems)...), true},
		"a null inside an object": {ObjectOf(M("a", NullValue())), true},
	} {
		if err := c.v.Check(); (err == nil) != c.ok {
			t.Errorf("%s: Check = %v, want ok %v", name, err, c.ok)
		}
	}
}

// A data model that a JSON line takes is one that the TLV's reader takes
// too: the depth that the JSON checks count is the one the wire counts.
func TestAValueAtTheDepthBoundCrossesTheWire(t *testing.T) {
	line := func(levels int) string {
		return `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/","value":{"a":` +
			strings.Repeat("[", levels-1) + strings.Repeat("]", levels-1) + `}}}`
	}
	m := mustCheck(t, line(tlv.MaxDepth), Remote)
	r := tlv.NewReader(tlv.AppendValue(nil, m.Value))
	if got := r.Value(); r.Err() != nil || !got.Equal(m.Value) {
		t.Fatalf("the wire reads %+v, %v", got, r.Err())
	}
	if _, err := check(t, line(tlv.MaxDepth+1), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("a value of %d levels: %v, want uisock.ErrInvalid", tlv.MaxDepth+1, err)
	}
}

func TestAPointerParsesAsRFC6901SaysAndPrintsBack(t *testing.T) {
	for text, want := range map[string]string{"": "/", "/": "/", "/a/b": "/a/b", "/a~1b/~0c": "/a~1b/~0c", "/a/": "/a/"} {
		p, err := ParsePointer(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if p.String() != want {
			t.Errorf("%q prints as %q, want %q", text, p, want)
		}
	}
	if p, _ := ParsePointer("/a~1b/~0c"); len(p) != 2 || p[0] != "a/b" || p[1] != "~c" {
		t.Errorf("the tokens of /a~1b/~0c are %q", p)
	}
	for _, bad := range []string{"a", "/~", "/~2", "/" + strings.Repeat("a", MaxPath), "/\x01"} {
		if _, err := ParsePointer(bad); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
	for _, rel := range []string{"name", "a/b", "", "/abs"} {
		if err := checkBindingPath(rel); err != nil {
			t.Errorf("the binding path %q: %v", rel, err)
		}
	}
}

func TestLookupFindsAValueByItsPointer(t *testing.T) {
	v := ObjectOf(M("rows", ArrayOf(ObjectOf(M("id", StringValue("s1"))))))
	if got, ok := Lookup(v, Pointer{"rows", "0", "id"}); !ok || got.S != "s1" {
		t.Errorf("/rows/0/id = %+v, %v", got, ok)
	}
	for _, p := range []Pointer{{"rows", "1"}, {"rows", "00"}, {"x"}, {"rows", "0", "id", "deeper"}} {
		if _, ok := Lookup(v, p); ok {
			t.Errorf("%v is found", p)
		}
	}
}

func TestARelativePathResolvesUnderItsRowAndAnAbsoluteOneDoesNot(t *testing.T) {
	row := Pointer{"rows", "2"}
	for _, c := range []struct {
		path string
		want string
	}{
		{"name", "/rows/2/name"},
		{"a~1b/c", "/rows/2/a~1b/c"},
		{"/title", "/title"},
		{"", "/"},
		{"/", "/"},
	} {
		got, err := ResolvePath(row, c.path)
		if err != nil || got.String() != c.want {
			t.Errorf("ResolvePath(%v, %q) = %v, %v; want %s", row, c.path, got, err, c.want)
		}
	}
	if _, err := ResolvePath(row, "bad~2"); err == nil {
		t.Error("a bad ~ escape resolves")
	}
	if _, err := ResolvePath(row, strings.Repeat("a", MaxPath+1)); err == nil {
		t.Error("a path over MaxPath resolves")
	}
	got, _ := ResolvePath(row, "x")
	got[0] = "changed"
	if row[0] != "rows" {
		t.Error("ResolvePath shares its scope's array with its result")
	}
}
