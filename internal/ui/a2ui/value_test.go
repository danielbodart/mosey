package a2ui

import (
	"math"
	"strings"
	"testing"
)

func TestCheckHoldsAValueToTheCanonicalForm(t *testing.T) {
	deep := func(n int) Value {
		v := IntValue(1)
		for range n {
			v = ArrayOf(v)
		}
		return v
	}
	for name, c := range map[string]struct {
		v  Value
		ok bool
	}{
		"an object":               {ObjectOf(M("b", IntValue(1)), M("a", StringValue("x"))), true},
		"MaxDepth levels":         {deep(MaxDepth), true},
		"one level more":          {deep(MaxDepth + 1), false},
		"2^53":                    {IntValue(1 << 53), true},
		"beyond 2^53":             {IntValue(1<<53 + 1), false},
		"a whole float":           {Value{Kind: Float, Float: 2}, false},
		"a float beyond 2^53":     {Value{Kind: Float, Float: 1 << 60}, true},
		"NaN":                     {Value{Kind: Float, Float: math.NaN()}, false},
		"infinity":                {Value{Kind: Float, Float: math.Inf(1)}, false},
		"a duplicate key":         {ObjectOf(M("a", IntValue(1)), M("a", IntValue(2))), false},
		"unsorted keys":           {Value{Kind: Object, Obj: []Member{M("b", IntValue(1)), M("a", IntValue(2))}}, false},
		"a C0 control":            {StringValue("\x1b"), false},
		"TAB and LF":              {StringValue("\t\n"), true},
		"not UTF-8":               {StringValue("\xff"), false},
		"a long string":           {StringValue(strings.Repeat("x", MaxString+1)), false},
		"a long key":              {ObjectOf(M(strings.Repeat("x", MaxString+1), IntValue(1))), false},
		"too many items":          {ArrayOf(make([]Value, MaxItems+1)...), false},
		"MaxItems items":          {ArrayOf(make([]Value, MaxItems)...), true},
		"an unknown kind":         {Value{Kind: 9}, false},
		"a null inside an object": {ObjectOf(M("a", NullValue())), true},
	} {
		if err := c.v.Check(); (err == nil) != c.ok {
			t.Errorf("%s: Check = %v, want ok %v", name, err, c.ok)
		}
	}
}

func TestFloatValueGivesAnIntForAWholeNumberWithin2To53(t *testing.T) {
	if v := FloatValue(3); v.Kind != Int || v.Int != 3 {
		t.Errorf("FloatValue(3) = %+v", v)
	}
	if v := FloatValue(math.Copysign(0, -1)); v.Kind != Int || v.Int != 0 {
		t.Errorf("FloatValue(-0) = %+v", v)
	}
	if v := FloatValue(0.5); v.Kind != Float {
		t.Errorf("FloatValue(0.5) = %+v", v)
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
	if got, ok := v.Lookup(Pointer{"rows", "0", "id"}); !ok || got.Str != "s1" {
		t.Errorf("/rows/0/id = %+v, %v", got, ok)
	}
	for _, p := range []Pointer{{"rows", "1"}, {"rows", "00"}, {"x"}, {"rows", "0", "id", "deeper"}} {
		if _, ok := v.Lookup(p); ok {
			t.Errorf("%v is found", p)
		}
	}
}
