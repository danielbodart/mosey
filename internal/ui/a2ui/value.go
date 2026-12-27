package a2ui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The values of a data model are ui/tlv's (ui.md §4.2), so that the JSON
// checks of a socket line and the reader of the wire hold one value to
// one set of rules: one depth count, one MaxString, one MaxItems, and one
// canonical form. A Value is a JSON value [RFC 8259]: a number is a
// float64, as in JSON and in A2UI's JavaScript renderers; an object's
// members are sorted by key and unique; a string is valid UTF-8 with no
// C0 control other than TAB and LF. tlv.Value.Check holds a value to
// those rules and the bounds of ui.md §15. A null may be anywhere in a
// value (A2UI's dataModel is any JSON object); updateDataModel reads a
// null at its path as a delete (Set).
//
// A Value is never changed in place once made: Set makes a new one and
// shares the parts that did not change (ui.md §4.4, copy on write).
type (
	Value  = tlv.Value
	Member = tlv.Member
	Kind   = tlv.Kind
)

// The kinds of a Value.
const (
	Null   = tlv.Null
	Bool   = tlv.Bool
	Number = tlv.Number
	String = tlv.String
	Array  = tlv.Array
	Object = tlv.Object
)

// The constructors that tests and callers use. ObjectOf sorts its
// members; it leaves a duplicate for Check to refuse.
func NullValue() Value                 { return Value{} }
func BoolValue(b bool) Value           { return Value{Kind: Bool, B: b} }
func NumberValue(n float64) Value      { return Value{Kind: Number, N: n} }
func StringValue(s string) Value       { return Value{Kind: String, S: s} }
func ArrayOf(vs ...Value) Value        { return Value{Kind: Array, A: vs} }
func M(key string, v Value) Member     { return Member{K: key, V: v} }
func ObjectOf(ms ...Member) Value      { v := Value{Kind: Object, O: ms}; sortMembers(v.O); return v }
func emptyObject() Value               { return Value{Kind: Object} }
func isContainer(v Value) bool         { return v.Kind == Array || v.Kind == Object }
func memberCmp(m Member, k string) int { return strings.Compare(m.K, k) }

func sortMembers(ms []Member) {
	slices.SortFunc(ms, func(a, b Member) int { return strings.Compare(a.K, b.K) })
}

// get is the member k of an object.
func get(v Value, k string) (Value, bool) {
	if v.Kind != Object {
		return Value{}, false
	}
	i, ok := slices.BinarySearchFunc(v.O, k, memberCmp)
	if !ok {
		return Value{}, false
	}
	return v.O[i].V, true
}

// errValue is every refusal of checkString, wrapped with what broke.
var errValue = errors.New("a value outside ui.md §4.2")

// checkString holds a string or key to the value rule of ui.md §4.2: at
// most MaxString bytes of UTF-8 with no C0 control other than TAB and LF
// [choice: they draw nothing, and the rule bounds the JSON form, ui.md
// §15: no character then needs a six-byte \u escape].
func checkString(s string) error { return checkText(s, tlv.MaxString) }

// checkText is checkString with a bound of max bytes: tlv.MaxLongText
// for a string of a data model, which may be a longText field's value
// (ui.md §7, §15).
func checkText(s string, max int) error {
	if len(s) > max || !tlv.ValidText(s) {
		return fmt.Errorf("%w: a string of %d bytes, over %d, not UTF-8 or with a control character", errValue, len(s), max)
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

// ResolvePath is a binding's path as an absolute pointer: an absolute
// path as it is, and a relative one under scope, the pointer of a
// template's row [A2UI]. "" names the whole data model, as
// checkBindingPath reads it. It is the renderer's half of the binding
// rule that checkBindingPath holds a line to (ui.md §7), so both read a
// path alike.
func ResolvePath(scope Pointer, p string) (Pointer, error) {
	if err := checkBindingPath(p); err != nil {
		return nil, err
	}
	if p == "" || p[0] == '/' {
		return ParsePointer(p)
	}
	rel, err := parseTokens(p)
	if err != nil {
		return nil, err
	}
	return append(slices.Clone(scope), rel...), nil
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

// Lookup is the value at p in v, if there is one.
func Lookup(v Value, p Pointer) (Value, bool) {
	for _, t := range p {
		switch v.Kind {
		case Object:
			m, ok := get(v, t)
			if !ok {
				return Value{}, false
			}
			v = m
		case Array:
			i, ok := arrayIndex(t, len(v.A)-1)
			if !ok {
				return Value{}, false
			}
			v = v.A[i]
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
func Set(v Value, p Pointer, x Value) (Value, error) {
	if len(p) == 0 {
		if x.Kind == Null {
			return emptyObject(), nil
		}
		return x, nil
	}
	switch v.Kind {
	case Object:
		i, found := slices.BinarySearchFunc(v.O, p[0], memberCmp)
		if len(p) == 1 && x.Kind == Null {
			if !found {
				return v, nil
			}
			return Value{Kind: Object, O: slices.Delete(slices.Clone(v.O), i, i+1)}, nil
		}
		if !found && x.Kind == Null {
			return v, nil // a delete under a path that is not there
		}
		child := emptyObject()
		if found {
			child = v.O[i].V
		}
		nv, err := Set(child, p[1:], x)
		if err != nil {
			return Value{}, err
		}
		o := slices.Clone(v.O)
		if found {
			o[i].V = nv
		} else {
			o = slices.Insert(o, i, Member{K: p[0], V: nv})
		}
		return Value{Kind: Object, O: o}, nil
	case Array:
		i, ok := arrayIndex(p[0], len(v.A))
		if !ok {
			return Value{}, fmt.Errorf("%w: array index %q out of range", errPath, p[0])
		}
		if len(p) == 1 && x.Kind == Null {
			if i == len(v.A) {
				return v, nil
			}
			return Value{Kind: Array, A: slices.Delete(slices.Clone(v.A), i, i+1)}, nil
		}
		if i == len(v.A) && x.Kind == Null {
			return v, nil
		}
		child := emptyObject()
		if i < len(v.A) {
			child = v.A[i]
		}
		nv, err := Set(child, p[1:], x)
		if err != nil {
			return Value{}, err
		}
		a := slices.Clone(v.A)
		if i < len(a) {
			a[i] = nv
		} else {
			a = append(a, nv)
		}
		return Value{Kind: Array, A: a}, nil
	}
	return Value{}, fmt.Errorf("%w: the path goes through a scalar", errPath)
}
