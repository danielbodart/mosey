package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
)

// The bounds of a theme file (ui.md §7.2, §15). The file is the user's
// own, but the parser must refuse bad input with no change of state, and
// each bound keeps the work of a read small whatever the file holds.
const (
	// MaxFile is the largest theme file [choice: the built-in theme is
	// about 3 KiB of JSON; 64 KiB leaves room for a large palette with
	// descriptions].
	MaxFile = 64 << 10
	// MaxTokens is the most tokens in one file [choice: the built-in
	// theme has about 50].
	MaxTokens = 1024
	// MaxDepth is the most nested groups, so a token's path has at most
	// MaxDepth+1 names [choice: the deepest built-in token,
	// terminal.ansi.0, is in 2 groups].
	MaxDepth = 16
	// MaxName is the longest name of a token or a group, in bytes
	// [choice].
	MaxName = 64
	// MaxDimension is the largest dimension, in px [choice: larger than
	// any font size or pad that fits a window].
	MaxDimension = 1024
	// remPx is the size of 1rem in px: the CSS default, which the
	// Design Tokens format takes [DTCG 2025.10, dimension].
	remPx = 16
)

// Type is the type of a token: the subset of the Design Tokens types
// that moseygui draws with [D: Claude, 2026-12-13, Dan's standing call:
// only the types that a built-in token has; another type is another part
// of the format, which ui.md §7.2 refuses].
type Type uint8

const (
	// NoType is a token whose type comes from the token that it names.
	NoType Type = iota
	// Color is an sRGB colour with alpha.
	Color
	// Dimension is a length in px (Gio's dp, or sp for a font size).
	Dimension
	// FontWeight is a weight from 1 to 1000, as CSS has it.
	FontWeight
)

var typeNames = map[string]Type{"color": Color, "dimension": Dimension, "fontWeight": FontWeight}

func (t Type) String() string {
	for n, v := range typeNames {
		if v == t {
			return n
		}
	}
	return "no type"
}

// Token is one token: its type and either its value or a reference to
// another token. The built-in theme and a parsed file are both a set of
// tokens keyed by path, the names of the groups and the token joined by
// '.', as the format's references write them.
type Token struct {
	Type Type
	// Ref is the path that the token names, or "" for a value.
	Ref string
	// Value is a color.NRGBA, a float64 (px) or an int (weight), by Type.
	Value any
}

// Tokens is a set of tokens keyed by path.
type Tokens map[string]Token

// jnode is one JSON value of the file: an object keeps its members in
// order, so that a duplicate name is seen.
type jnode struct {
	obj    []jmember // an object, when isObj
	isObj  bool
	scalar any // a string, a json.Number, a bool or nil
	arr    []jnode
	isArr  bool
}

type jmember struct {
	name string
	val  jnode
}

var errTheme = errors.New("theme")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errTheme, fmt.Sprintf(format, args...))
}

// ParseTokens reads a theme file in the Design Tokens format, in the
// subset of ui.md §7.2: groups, tokens with a value or a reference, and
// $type and $description. Anything else is refused: another $ member,
// a composite type, a duplicate name, and a file past a bound. It holds
// nothing between calls, so a refused file changes no state. It does not
// resolve the references: Parse does, over the built-in tokens too.
func ParseTokens(r io.Reader) (Tokens, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxFile+1))
	if err != nil {
		return nil, fmt.Errorf("reading the theme: %w", err)
	}
	if len(b) > MaxFile {
		return nil, refuse("the file is over %d bytes", MaxFile)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	count := 0
	root, err := readNode(d, 0, &count)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, refuse("more than one JSON value")
	}
	if !root.isObj {
		return nil, refuse("the file is not a JSON object")
	}
	out := Tokens{}
	if err := walkGroup(root, nil, NoType, out); err != nil {
		return nil, err
	}
	return out, nil
}

// readNode reads one JSON value. depth and count are checked before a
// value is kept, so neither the nesting nor the number of values can pass
// its bound.
func readNode(d *json.Decoder, depth int, count *int) (jnode, error) {
	*count++
	if *count > MaxTokens*8 {
		return jnode{}, refuse("more than %d JSON values", MaxTokens*8)
	}
	t, err := d.Token()
	if err != nil {
		return jnode{}, refuse("bad JSON: %v", err)
	}
	switch t := t.(type) {
	case json.Delim:
		if depth >= MaxDepth+3 {
			// +3: the top group, and a token's value can be an object
			// holding a list.
			return jnode{}, refuse("nested deeper than %d", MaxDepth)
		}
		switch t {
		case '{':
			n := jnode{isObj: true}
			seen := map[string]bool{}
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return jnode{}, refuse("bad JSON: %v", err)
				}
				k := kt.(string)
				if seen[k] {
					return jnode{}, refuse("the name %q twice in one object", k)
				}
				seen[k] = true
				v, err := readNode(d, depth+1, count)
				if err != nil {
					return jnode{}, err
				}
				n.obj = append(n.obj, jmember{k, v})
			}
			if _, err := d.Token(); err != nil {
				return jnode{}, refuse("bad JSON: %v", err)
			}
			return n, nil
		case '[':
			n := jnode{isArr: true}
			for d.More() {
				v, err := readNode(d, depth+1, count)
				if err != nil {
					return jnode{}, err
				}
				n.arr = append(n.arr, v)
			}
			if _, err := d.Token(); err != nil {
				return jnode{}, refuse("bad JSON: %v", err)
			}
			return n, nil
		}
	}
	return jnode{scalar: t}, nil
}

// walkGroup reads the group n at path, whose members inherit typ.
func walkGroup(n jnode, path []string, typ Type, out Tokens) error {
	if len(path) > MaxDepth {
		return refuse("%s: nested deeper than %d", strings.Join(path, "."), MaxDepth)
	}
	var err error
	for _, m := range n.obj {
		if m.name == "$type" {
			if typ, err = readType(m.val, path); err != nil {
				return err
			}
		}
	}
	for _, m := range n.obj {
		switch {
		case m.name == "$type":
		case m.name == "$description":
			if _, ok := m.val.scalar.(string); !ok || m.val.isObj || m.val.isArr {
				return refuse("%s: $description is not a string", where(path))
			}
		case strings.HasPrefix(m.name, "$"):
			return refuse("%s: %s is not in the subset that moseygui reads", where(path), m.name)
		default:
			if err := checkName(m.name, path); err != nil {
				return err
			}
			p := append(path[:len(path):len(path)], m.name)
			if !m.val.isObj {
				return refuse("%s is not a token or a group", strings.Join(p, "."))
			}
			if hasMember(m.val, "$value") {
				if err := readToken(m.val, p, typ, out); err != nil {
					return err
				}
			} else if err := walkGroup(m.val, p, typ, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func where(path []string) string {
	if len(path) == 0 {
		return "the top group"
	}
	return strings.Join(path, ".")
}

func hasMember(n jnode, name string) bool {
	for _, m := range n.obj {
		if m.name == name {
			return true
		}
	}
	return false
}

// checkName holds a name to the format's rule: it does not start with
// '$' and has no '{', '}' or '.', since a reference is the names joined
// by '.' in braces [DTCG 2025.10, names]. It is printable ASCII and not
// empty too [D: Claude, 2026-12-13, Dan's standing call: the white bar
// shows the path of a refused token, and every name moseygui reads is
// ASCII].
func checkName(name string, path []string) error {
	if name == "" || len(name) > MaxName {
		return refuse("%s: a name of %d bytes, not 1 to %d", where(path), len(name), MaxName)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= 0x20 || c >= 0x7f || c == '{' || c == '}' || c == '.' {
			return refuse("%s: the name %q has a byte that a name cannot have", where(path), name)
		}
	}
	return nil
}

func readType(n jnode, path []string) (Type, error) {
	s, ok := n.scalar.(string)
	if !ok || n.isObj || n.isArr {
		return 0, refuse("%s: $type is not a string", where(path))
	}
	t, ok := typeNames[s]
	if !ok {
		return 0, refuse("%s: the type %q is not in the subset that moseygui reads", where(path), s)
	}
	return t, nil
}

// readToken reads the token n at path, whose group gives typ.
func readToken(n jnode, path []string, typ Type, out Tokens) error {
	p := strings.Join(path, ".")
	if len(out) >= MaxTokens {
		return refuse("more than %d tokens", MaxTokens)
	}
	var value jnode
	for _, m := range n.obj {
		switch m.name {
		case "$value":
			value = m.val
		case "$type":
			t, err := readType(m.val, path)
			if err != nil {
				return err
			}
			typ = t
		case "$description":
			if _, ok := m.val.scalar.(string); !ok || m.val.isObj || m.val.isArr {
				return refuse("%s: $description is not a string", p)
			}
		default:
			// A token has no children, and no other $ member in the
			// subset.
			return refuse("%s: %s is not in the subset that moseygui reads", p, m.name)
		}
	}
	if s, ok := value.scalar.(string); ok && strings.HasPrefix(s, "{") {
		ref, err := readRef(s, p)
		if err != nil {
			return err
		}
		out[p] = Token{Type: typ, Ref: ref}
		return nil
	}
	if typ == NoType {
		return refuse("%s has a value and no type", p)
	}
	v, err := readValue(value, typ)
	if err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	out[p] = Token{Type: typ, Value: v}
	return nil
}

// readRef reads a reference, "{group.token}": the whole string, as the
// format has it. A reference inside a longer string would be an
// expression, which the subset refuses.
func readRef(s, p string) (string, error) {
	if len(s) < 3 || s[len(s)-1] != '}' {
		return "", refuse("%s: %q is not a reference", p, s)
	}
	ref := s[1 : len(s)-1]
	// A token sits in at most MaxDepth groups, so its path has at most
	// MaxDepth+1 names, and a reference to any token that a file may
	// define must be read.
	names := strings.Split(ref, ".")
	if len(names) > MaxDepth+1 {
		return "", refuse("%s: a reference deeper than %d", p, MaxDepth+1)
	}
	for _, n := range names {
		if err := checkName(n, []string{p}); err != nil {
			return "", err
		}
	}
	return ref, nil
}

// readValue reads a value of type t.
func readValue(n jnode, t Type) (any, error) {
	switch t {
	case Color:
		return readColor(n)
	case Dimension:
		return readDimension(n)
	case FontWeight:
		return readWeight(n)
	}
	return nil, refuse("no type")
}

// readColor reads a colour in the format's object form, {colorSpace:
// "srgb", components, alpha, hex} [DTCG 2025.10, color], or in the
// earlier drafts' form, a string "#rrggbb" or "#rrggbbaa" [D: Claude,
// 2026-12-13, Dan's standing call: tools still write the string, and it
// is what a person types]. Only sRGB: moseygui draws in sRGB.
func readColor(n jnode) (color.NRGBA, error) {
	if s, ok := n.scalar.(string); ok {
		return parseHex(s)
	}
	if !n.isObj {
		return color.NRGBA{}, refuse("a colour is not a string or an object")
	}
	var (
		comps []float64
		alpha = 1.0
		space bool
	)
	for _, m := range n.obj {
		switch m.name {
		case "colorSpace":
			if s, ok := m.val.scalar.(string); !ok || s != "srgb" {
				return color.NRGBA{}, refuse("a colour space that is not \"srgb\"")
			}
			space = true
		case "components":
			if !m.val.isArr || len(m.val.arr) != 3 {
				return color.NRGBA{}, refuse("components is not a list of 3 numbers")
			}
			for _, c := range m.val.arr {
				f, err := number(c, 0, 1)
				if err != nil {
					return color.NRGBA{}, fmt.Errorf("a component: %w", err)
				}
				comps = append(comps, f)
			}
		case "alpha":
			f, err := number(m.val, 0, 1)
			if err != nil {
				return color.NRGBA{}, fmt.Errorf("alpha: %w", err)
			}
			alpha = f
		case "hex":
			// The format's fallback: checked, and the components win.
			s, ok := m.val.scalar.(string)
			if !ok || len(s) != 7 {
				return color.NRGBA{}, refuse("hex is not \"#rrggbb\"")
			}
			if _, err := parseHex(s); err != nil {
				return color.NRGBA{}, err
			}
		default:
			return color.NRGBA{}, refuse("a colour has the member %q", m.name)
		}
	}
	if !space || comps == nil {
		return color.NRGBA{}, refuse("a colour object needs colorSpace and components")
	}
	b := func(f float64) uint8 { return uint8(math.Round(f * 255)) }
	return color.NRGBA{R: b(comps[0]), G: b(comps[1]), B: b(comps[2]), A: b(alpha)}, nil
}

func parseHex(s string) (color.NRGBA, error) {
	if (len(s) != 7 && len(s) != 9) || s[0] != '#' {
		return color.NRGBA{}, refuse("%q is not \"#rrggbb\" or \"#rrggbbaa\"", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, refuse("%q is not \"#rrggbb\" or \"#rrggbbaa\"", s)
	}
	if len(s) == 7 {
		v = v<<8 | 0xff
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, nil
}

// readDimension reads a dimension in px: the object form, {value, unit}
// with the unit "px" or "rem" [DTCG 2025.10, dimension], or the earlier
// drafts' string, "14px" or "0.875rem" [D: as readColor].
func readDimension(n jnode) (float64, error) {
	var (
		v    float64
		unit string
		err  error
	)
	if s, ok := n.scalar.(string); ok {
		num, u, found := strings.Cut(s, "px")
		unit = "px"
		if !found || u != "" {
			num, u, found = strings.Cut(s, "rem")
			unit = "rem"
			if !found || u != "" {
				return 0, refuse("%q is not a number of px or rem", s)
			}
		}
		// Only a JSON number before the unit: strconv alone would also
		// take "Inf", "+1" and hex.
		var f float64
		if err := json.Unmarshal([]byte(num), &f); err != nil {
			return 0, refuse("%q is not a number of px or rem", s)
		}
		if v, err = number(jnode{scalar: json.Number(num)}, 0, MaxDimension); err != nil {
			return 0, err
		}
	} else if n.isObj {
		var hasV bool
		for _, m := range n.obj {
			switch m.name {
			case "value":
				if v, err = number(m.val, 0, MaxDimension); err != nil {
					return 0, err
				}
				hasV = true
			case "unit":
				s, ok := m.val.scalar.(string)
				if !ok || (s != "px" && s != "rem") {
					return 0, refuse("a unit that is not \"px\" or \"rem\"")
				}
				unit = s
			default:
				return 0, refuse("a dimension has the member %q", m.name)
			}
		}
		if !hasV || unit == "" {
			return 0, refuse("a dimension object needs value and unit")
		}
	} else {
		return 0, refuse("a dimension is not a string or an object")
	}
	if unit == "rem" {
		v *= remPx
	}
	if v > MaxDimension {
		return 0, refuse("%g px is over %d", v, MaxDimension)
	}
	return v, nil
}

// weightNames are the format's names of weights [DTCG 2025.10,
// fontWeight].
var weightNames = map[string]int{
	"thin": 100, "hairline": 100,
	"extra-light": 200, "ultra-light": 200,
	"light":  300,
	"normal": 400, "regular": 400, "book": 400,
	"medium":    500,
	"semi-bold": 600, "demi-bold": 600,
	"bold":       700,
	"extra-bold": 800, "ultra-bold": 800,
	"black": 900, "heavy": 900,
	"extra-black": 950, "ultra-black": 950,
}

// readWeight reads a weight: a number from 1 to 1000, or a name.
func readWeight(n jnode) (int, error) {
	if s, ok := n.scalar.(string); ok {
		w, ok := weightNames[s]
		if !ok {
			return 0, refuse("%q is not a weight", s)
		}
		return w, nil
	}
	f, err := number(n, 1, 1000)
	if err != nil {
		return 0, err
	}
	if f != math.Trunc(f) {
		return 0, refuse("the weight %g is not a whole number", f)
	}
	return int(f), nil
}

// number reads a JSON number in [lo, hi]. The bound comes before the
// value is used.
func number(n jnode, lo, hi float64) (float64, error) {
	num, ok := n.scalar.(json.Number)
	if !ok {
		return 0, refuse("not a number")
	}
	f, err := strconv.ParseFloat(string(num), 64)
	if err != nil || math.IsNaN(f) || f < lo || f > hi {
		return 0, refuse("%q is not a number from %g to %g", string(num), lo, hi)
	}
	return f, nil
}
