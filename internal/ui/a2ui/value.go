package a2ui

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is the type of a Value. The numbers are the value tags of the TLV
// (ui.md §4.2), so the two forms cannot drift apart.
type Kind uint8

const (
	Null Kind = iota
	False
	True
	Int
	Float
	String
	Array
	Object
)

// maxSafeInt is 2^53: an integer within ±maxSafeInt is an Int, never a
// Float (ui.md §4.2), because every JSON reader that holds numbers as
// IEEE 754 doubles, as A2UI's JavaScript renderers do, holds it exactly.
const maxSafeInt = 1 << 53

// Value is one JSON value [RFC 8259] in the canonical form of ui.md §4.2:
// an integer within ±2^53 is an Int, never a Float; a Float is finite;
// an object's members are sorted by key and unique; a string is valid
// UTF-8 with no C0 control other than TAB and LF. So two equal values have
// one form, and every encoding of them is canonical (S13 a2ui/value.go,
// written again here). Check says whether a value is in that form.
//
// A Value is never changed in place once made: Set makes a new one and
// shares the parts that did not change (ui.md §4.4, copy on write).
type Value struct {
	Kind  Kind
	Int   int64   // Int
	Float float64 // Float
	Str   string  // String
	Arr   []Value // Array
	Obj   []Member
}

// Member is one key and value of an object.
type Member struct {
	Key   string
	Value Value
}

// The constructors that tests and callers use. ObjectOf sorts its
// members; it leaves a duplicate for Check to refuse.
func NullValue() Value             { return Value{} }
func IntValue(i int64) Value       { return Value{Kind: Int, Int: i} }
func StringValue(s string) Value   { return Value{Kind: String, Str: s} }
func ArrayOf(vs ...Value) Value    { return Value{Kind: Array, Arr: vs} }
func M(key string, v Value) Member { return Member{key, v} }
func ObjectOf(ms ...Member) Value  { v := Value{Kind: Object, Obj: ms}; sortMembers(v.Obj); return v }
func emptyObject() Value           { return Value{Kind: Object} }

// The helpers of this package.
func sortMembers(ms []Member) {
	slices.SortFunc(ms, func(a, b Member) int { return strings.Compare(a.Key, b.Key) })
}
func (v Value) isNumber() bool         { return v.Kind == Int || v.Kind == Float }
func (v Value) isBool() bool           { return v.Kind == False || v.Kind == True }
func (v Value) isContainer() bool      { return v.Kind == Array || v.Kind == Object }
func memberCmp(m Member, k string) int { return strings.Compare(m.Key, k) }

// FloatValue is f as a Value: an Int when f is a whole number within
// ±2^53, so that the canonical form holds. It does not check that f is
// finite; Check does.
func FloatValue(f float64) Value {
	if f == math.Trunc(f) && math.Abs(f) <= maxSafeInt {
		return IntValue(int64(f))
	}
	return Value{Kind: Float, Float: f}
}

// Get is the member k of an object.
func (v Value) Get(k string) (Value, bool) {
	if v.Kind != Object {
		return Value{}, false
	}
	i, ok := slices.BinarySearchFunc(v.Obj, k, memberCmp)
	if !ok {
		return Value{}, false
	}
	return v.Obj[i].Value, true
}

// Equal is deep equality of two values.
func (v Value) Equal(o Value) bool {
	if v.Kind != o.Kind {
		return false
	}
	switch v.Kind {
	case Int:
		return v.Int == o.Int
	case Float:
		return v.Float == o.Float
	case String:
		return v.Str == o.Str
	case Array:
		return slices.EqualFunc(v.Arr, o.Arr, Value.Equal)
	case Object:
		return slices.EqualFunc(v.Obj, o.Obj, func(a, b Member) bool { return a.Key == b.Key && a.Value.Equal(b.Value) })
	}
	return true
}

// errValue is every refusal of Check, wrapped with what broke.
var errValue = errors.New("a value outside ui.md §4.2")

// Check says whether v is a value in the canonical form, within the
// bounds of ui.md §15: nesting at most MaxDepth, at most MaxItems members
// in an array or object, each string and key at most MaxString bytes of
// valid UTF-8 with no C0 control other than TAB and LF, keys sorted and
// unique, an Int within ±2^53, and a Float that is finite and not a whole
// number within ±2^53. A null may be anywhere in a value (A2UI's
// dataModel is any JSON object); updateDataModel reads a null at its path
// as "delete" (Set).
func (v Value) Check() error { return v.check(0) }

func (v Value) check(depth int) error {
	if v.isContainer() && depth >= MaxDepth {
		return fmt.Errorf("%w: nested deeper than %d", errValue, MaxDepth)
	}
	switch v.Kind {
	case Null, False, True:
	case Int:
		if v.Int < -maxSafeInt || v.Int > maxSafeInt {
			return fmt.Errorf("%w: an integer beyond 2^53", errValue)
		}
	case Float:
		if math.IsNaN(v.Float) || math.IsInf(v.Float, 0) {
			return fmt.Errorf("%w: a number that is not finite", errValue)
		}
		if FloatValue(v.Float).Kind != Float {
			return fmt.Errorf("%w: a whole number as a float", errValue)
		}
	case String:
		return checkString(v.Str)
	case Array:
		if len(v.Arr) > MaxItems {
			return fmt.Errorf("%w: an array of %d items", errValue, len(v.Arr))
		}
		for _, e := range v.Arr {
			if err := e.check(depth + 1); err != nil {
				return err
			}
		}
	case Object:
		if len(v.Obj) > MaxItems {
			return fmt.Errorf("%w: an object of %d members", errValue, len(v.Obj))
		}
		for i, m := range v.Obj {
			if err := checkString(m.Key); err != nil {
				return err
			}
			if i > 0 && v.Obj[i-1].Key >= m.Key {
				return fmt.Errorf("%w: object keys not sorted and unique", errValue)
			}
			if err := m.Value.check(depth + 1); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%w: kind %d", errValue, v.Kind)
	}
	return nil
}

// checkString holds a string or key to MaxString bytes of UTF-8 with no
// C0 control other than TAB and LF (ui.md §4.2) [choice: they draw
// nothing, and the rule bounds the JSON form, ui.md §15: no character
// then needs a six-byte \u escape].
func checkString(s string) error {
	if len(s) > MaxString {
		return fmt.Errorf("%w: a string of %d bytes", errValue, len(s))
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("%w: a string that is not UTF-8", errValue)
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 && c != '\t' && c != '\n' {
			return fmt.Errorf("%w: a C0 control in a string", errValue)
		}
	}
	return nil
}

// Pointer is a parsed JSON Pointer [RFC 6901]: the reference tokens, with
// ~1 and ~0 undone. The empty pointer names the whole data model.
type Pointer []string

// errPath is every refusal of a path.
var errPath = errors.New("a path that is not an RFC 6901 pointer")

// ParsePointer parses an absolute path. "" names the whole data model, as
// RFC 6901 §5 says, and so does "/", as A2UI's updateDataModel says
// [A2UI]; a member whose key is "" is therefore never reachable.
func ParsePointer(p string) (Pointer, error) {
	if len(p) > MaxPath {
		return nil, fmt.Errorf("%w: %d bytes", errPath, len(p))
	}
	if p == "" || p == "/" {
		return Pointer{}, nil
	}
	if p[0] != '/' {
		return nil, fmt.Errorf("%w: not absolute", errPath)
	}
	return parseTokens(p[1:])
}

// checkBindingPath holds a binding's path to RFC 6901: absolute, or
// relative to a template's row as A2UI permits (a path with no leading
// "/" is the pointer "/" + path) [A2UI].
func checkBindingPath(p string) error {
	if len(p) > MaxPath {
		return fmt.Errorf("%w: %d bytes", errPath, len(p))
	}
	if p == "" || p[0] == '/' {
		_, err := ParsePointer(p)
		return err
	}
	_, err := parseTokens(p)
	return err
}

func parseTokens(s string) (Pointer, error) {
	parts := strings.Split(s, "/")
	for i, t := range parts {
		// RFC 6901 §3: "~" is followed only by "0" or "1".
		for j := 0; j < len(t); j++ {
			if t[j] == '~' && (j+1 == len(t) || t[j+1] != '0' && t[j+1] != '1') {
				return nil, fmt.Errorf("%w: a bad ~ escape", errPath)
			}
		}
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
		if err := checkString(parts[i]); err != nil {
			return nil, fmt.Errorf("%w: %w", errPath, err)
		}
	}
	return parts, nil
}

// String is the pointer in RFC 6901's form; the whole data model is "/",
// as A2UI writes it.
func (p Pointer) String() string {
	if len(p) == 0 {
		return "/"
	}
	var b strings.Builder
	for _, t := range p {
		b.WriteByte('/')
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll(t, "~", "~0"), "/", "~1"))
	}
	return b.String()
}

// Lookup is the value at p, if there is one.
func (v Value) Lookup(p Pointer) (Value, bool) {
	for _, t := range p {
		switch v.Kind {
		case Object:
			m, ok := v.Get(t)
			if !ok {
				return Value{}, false
			}
			v = m
		case Array:
			i, ok := arrayIndex(t, len(v.Arr)-1)
			if !ok {
				return Value{}, false
			}
			v = v.Arr[i]
		default:
			return Value{}, false
		}
	}
	return v, true
}

// arrayIndex reads an RFC 6901 array index, at most max: decimal digits
// with no leading zero. It is bounded before it becomes an int.
func arrayIndex(t string, max int) (int, bool) {
	if t == "" || len(t) > 1 && t[0] == '0' || len(t) > 9 {
		return 0, false
	}
	i, err := strconv.Atoi(t)
	if err != nil || i < 0 || i > max {
		return 0, false
	}
	return i, true
}

// Set is v with the value at p set to x, or removed when x is null: the
// upsert of A2UI's updateDataModel [A2UI]. It makes a missing object on
// the way, and never changes v: the parts off the path are shared. An
// array index must exist, or be the length, which appends; a null at an
// index removes that item. A path through a string, a number, a boolean
// or a null is refused. Set does not hold the result to the bounds; the
// caller checks it (ui.md §5.3 step 5).
func (v Value) Set(p Pointer, x Value) (Value, error) {
	if len(p) == 0 {
		if x.Kind == Null {
			return emptyObject(), nil
		}
		return x, nil
	}
	switch v.Kind {
	case Object:
		i, found := slices.BinarySearchFunc(v.Obj, p[0], memberCmp)
		if len(p) == 1 && x.Kind == Null {
			if !found {
				return v, nil
			}
			return Value{Kind: Object, Obj: slices.Delete(slices.Clone(v.Obj), i, i+1)}, nil
		}
		if !found && x.Kind == Null {
			return v, nil // a delete under a path that is not there
		}
		child := emptyObject()
		if found {
			child = v.Obj[i].Value
		}
		nv, err := child.Set(p[1:], x)
		if err != nil {
			return Value{}, err
		}
		o := slices.Clone(v.Obj)
		if found {
			o[i].Value = nv
		} else {
			o = slices.Insert(o, i, Member{p[0], nv})
		}
		return Value{Kind: Object, Obj: o}, nil
	case Array:
		i, ok := arrayIndex(p[0], len(v.Arr))
		if !ok {
			return Value{}, fmt.Errorf("%w: array index %q out of range", errPath, p[0])
		}
		if len(p) == 1 && x.Kind == Null {
			if i == len(v.Arr) {
				return v, nil
			}
			return Value{Kind: Array, Arr: slices.Delete(slices.Clone(v.Arr), i, i+1)}, nil
		}
		if i == len(v.Arr) && x.Kind == Null {
			return v, nil
		}
		child := emptyObject()
		if i < len(v.Arr) {
			child = v.Arr[i]
		}
		nv, err := child.Set(p[1:], x)
		if err != nil {
			return Value{}, err
		}
		a := slices.Clone(v.Arr)
		if i < len(a) {
			a[i] = nv
		} else {
			a = append(a, nv)
		}
		return Value{Kind: Array, Arr: a}, nil
	}
	return Value{}, fmt.Errorf("%w: the path goes through a scalar", errPath)
}

// BoolValue is b as a Value.
func BoolValue(b bool) Value {
	if b {
		return Value{Kind: True}
	}
	return Value{Kind: False}
}
