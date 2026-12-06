package a2ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Kind is the JSON type of a Value.
type Kind uint8

const (
	Null Kind = iota
	Bool
	Num
	Str
	Arr
	Obj
)

// Value is one value of a surface's data model: a JSON value. Object
// fields are sorted by key and unique, so two equal values have one form
// and every encoding of them is canonical. Null appears only as the
// "delete" value of an updateDataModel (A2UI v1.0, "Data model updates");
// the model itself never holds it.
type Value struct {
	Kind Kind
	B    bool
	N    float64
	S    string
	A    []Value
	O    []Field
}

// Field is one key and value of an object.
type Field struct {
	K string
	V Value
}

func NullV() Value              { return Value{} }
func BoolV(b bool) Value        { return Value{Kind: Bool, B: b} }
func NumV(n float64) Value      { return Value{Kind: Num, N: n} }
func StrV(s string) Value       { return Value{Kind: Str, S: s} }
func ArrV(a ...Value) Value     { return Value{Kind: Arr, A: a} }
func ObjV(fs ...Field) Value    { v := Value{Kind: Obj, O: fs}; v.sort(); return v }
func F(k string, v Value) Field { return Field{k, v} }

func (v *Value) sort() {
	slices.SortFunc(v.O, func(a, b Field) int { return strings.Compare(a.K, b.K) })
}

// Get is the field k of an object, if there is one.
func (v Value) Get(k string) (Value, bool) {
	i, ok := slices.BinarySearchFunc(v.O, k, func(f Field, k string) int { return strings.Compare(f.K, k) })
	if !ok || v.Kind != Obj {
		return Value{}, false
	}
	return v.O[i].V, true
}

// Equal is deep equality.
func (v Value) Equal(o Value) bool {
	if v.Kind != o.Kind {
		return false
	}
	switch v.Kind {
	case Null:
		return true
	case Bool:
		return v.B == o.B
	case Num:
		return v.N == o.N
	case Str:
		return v.S == o.S
	case Arr:
		return slices.EqualFunc(v.A, o.A, Value.Equal)
	default:
		return slices.EqualFunc(v.O, o.O, func(a, b Field) bool { return a.K == b.K && a.V.Equal(b.V) })
	}
}

// Clone is a deep copy.
func (v Value) Clone() Value {
	switch v.Kind {
	case Arr:
		a := make([]Value, len(v.A))
		for i, e := range v.A {
			a[i] = e.Clone()
		}
		v.A = a
	case Obj:
		o := make([]Field, len(v.O))
		for i, f := range v.O {
			o[i] = Field{f.K, f.V.Clone()}
		}
		v.O = o
	}
	return v
}

// String is the value as text, as formatString interpolates it.
func (v Value) String() string {
	switch v.Kind {
	case Null:
		return ""
	case Bool:
		return strconv.FormatBool(v.B)
	case Num:
		return strconv.FormatFloat(v.N, 'g', -1, 64)
	case Str:
		return v.S
	default:
		return "[…]"
	}
}

// check holds a value to the bounds, and to "no null inside", at depth d.
func (v Value) check(d int, nullOK bool) error {
	if d > MaxDepth {
		return fmt.Errorf("deeper than %d", MaxDepth)
	}
	switch v.Kind {
	case Null:
		if !nullOK {
			return fmt.Errorf("null inside a value")
		}
	case Num:
		if math.IsNaN(v.N) || math.IsInf(v.N, 0) {
			return fmt.Errorf("not a finite number")
		}
	case Str:
		if len(v.S) > MaxString {
			return fmt.Errorf("a string of %d bytes", len(v.S))
		}
	case Arr:
		if len(v.A) > MaxItems {
			return fmt.Errorf("an array of %d items", len(v.A))
		}
		for _, e := range v.A {
			if err := e.check(d+1, false); err != nil {
				return err
			}
		}
	case Obj:
		if len(v.O) > MaxItems {
			return fmt.Errorf("an object of %d fields", len(v.O))
		}
		for i, f := range v.O {
			if len(f.K) > MaxString {
				return fmt.Errorf("a key of %d bytes", len(f.K))
			}
			if i > 0 && v.O[i-1].K >= f.K {
				return fmt.Errorf("object keys not sorted and unique")
			}
			if err := f.V.check(d+1, false); err != nil {
				return err
			}
		}
	case Bool:
	default:
		return fmt.Errorf("value kind %d", v.Kind)
	}
	return nil
}

// Pointer is a parsed JSON Pointer (RFC 6901).
type Pointer []string

// ParsePointer parses an absolute pointer. "" and "/" both name the root,
// as A2UI's updateDataModel says of "/".
func ParsePointer(p string) (Pointer, error) {
	if len(p) > MaxPath {
		return nil, fmt.Errorf("a path of %d bytes", len(p))
	}
	if p == "" || p == "/" {
		return nil, nil
	}
	if p[0] != '/' {
		return nil, fmt.Errorf("path %q is not absolute", p)
	}
	parts := strings.Split(p[1:], "/")
	for i, s := range parts {
		// RFC 6901 §3: "~" is followed only by "0" or "1".
		for j := 0; j < len(s); j++ {
			if s[j] == '~' && (j+1 == len(s) || (s[j+1] != '0' && s[j+1] != '1')) {
				return nil, fmt.Errorf("path %q has a bad escape", p)
			}
		}
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

// String is the pointer in its RFC 6901 form; the root is "/".
func (p Pointer) String() string {
	if len(p) == 0 {
		return "/"
	}
	var b strings.Builder
	for _, s := range p {
		b.WriteByte('/')
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1"))
	}
	return b.String()
}

// Lookup is the value at p, if there is one.
func (v Value) Lookup(p Pointer) (Value, bool) {
	for _, s := range p {
		switch v.Kind {
		case Obj:
			f, ok := v.Get(s)
			if !ok {
				return Value{}, false
			}
			v = f
		case Arr:
			i, err := strconv.Atoi(s)
			if err != nil || i < 0 || i >= len(v.A) {
				return Value{}, false
			}
			v = v.A[i]
		default:
			return Value{}, false
		}
	}
	return v, true
}

// Set is v with the value at p set to x, or removed when x is null: the
// upsert of A2UI's updateDataModel. It makes missing objects on the way
// and never changes v itself. An array index must exist, or be the length
// (an append); a null at an index removes the item.
func (v Value) Set(p Pointer, x Value) (Value, error) {
	if len(p) == 0 {
		if x.Kind == Null {
			return ObjV(), nil
		}
		return x.Clone(), nil
	}
	switch v.Kind {
	case Null:
		v = ObjV()
		fallthrough
	case Obj:
		i, found := slices.BinarySearchFunc(v.O, p[0], func(f Field, k string) int { return strings.Compare(f.K, k) })
		o := slices.Clone(v.O)
		if len(p) == 1 && x.Kind == Null {
			if found {
				o = slices.Delete(o, i, i+1)
			}
			return Value{Kind: Obj, O: o}, nil
		}
		var child Value
		if found {
			child = o[i].V
		}
		nv, err := child.Set(p[1:], x)
		if err != nil {
			return Value{}, err
		}
		if found {
			o[i].V = nv
		} else {
			o = slices.Insert(o, i, Field{p[0], nv})
		}
		return Value{Kind: Obj, O: o}, nil
	case Arr:
		i, err := strconv.Atoi(p[0])
		if err != nil || i < 0 || i > len(v.A) || strconv.Itoa(i) != p[0] {
			return Value{}, fmt.Errorf("array index %q out of range", p[0])
		}
		a := slices.Clone(v.A)
		if len(p) == 1 && x.Kind == Null {
			if i < len(a) {
				a = slices.Delete(a, i, i+1)
			}
			return Value{Kind: Arr, A: a}, nil
		}
		var child Value
		if i < len(a) {
			child = a[i]
		}
		nv, err := child.Set(p[1:], x)
		if err != nil {
			return Value{}, err
		}
		if i < len(a) {
			a[i] = nv
		} else {
			a = append(a, nv)
		}
		return Value{Kind: Arr, A: a}, nil
	default:
		return Value{}, fmt.Errorf("path goes through a %v", v.Kind)
	}
}
