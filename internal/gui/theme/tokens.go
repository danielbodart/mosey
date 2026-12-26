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
	"time"
)

// The bounds of a theme file (ui.md §7.2, §15). The file is the user's
// own, but the parser must refuse bad input with no change of state, and
// each bound keeps the work of a read small whatever the file holds.
const (
	// MaxFile is the largest theme file [choice: the built-in theme is
	// about 11 KiB of JSON (AppendJSON), and a test holds it under half
	// of this; 64 KiB leaves room for a large palette with
	// descriptions].
	MaxFile = 64 << 10
	// MaxTokens is the most tokens in one file [choice: the built-in
	// theme has 139, and a test holds it under half of this].
	MaxTokens = 1024
	// MaxDepth is the most nested groups, so a token's path has at most
	// MaxDepth+1 names [choice: the deepest built-in tokens, such as
	// control.padding.row.x, are in 3 groups].
	MaxDepth = 16
	// MaxName is the longest name of a token or a group, in bytes
	// [choice].
	MaxName = 64
	// MaxDimension is the largest dimension, in px [choice: larger than
	// any font size or pad that fits a window].
	MaxDimension = 1024
	// MaxDuration is the longest duration [choice: a theme's durations
	// are flashes, fades and messages that a person waits for; 10 s is
	// longer than any of them].
	MaxDuration = 10 * time.Second
	// MaxFamily is the longest font family name, in bytes [choice: the
	// longest name of a common font family is under 40 bytes].
	MaxFamily = 64
	// remPx is the size of 1rem in px: the CSS default, which the
	// Design Tokens format takes [DTCG 2025.10, dimension].
	remPx = 16
)

// Type is the type of a token: the subset of the Design Tokens types
// that moseygui draws with [D: Claude, 2026-12-13, Dan's standing call:
// only the types that moseygui draws with; another type is another part
// of the format, which ui.md §7.2 refuses]. Shape is not a type of the
// format: it is moseygui's own, a subset extension as the "#rrggbb"
// strings are (ui.md §7.2), because every drawing value is a token
// (B15), and a native look changes the shape of a control, not only its
// sizes (plans/base-catalog-and-themes.md §4.4).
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
	// Number is a plain number, such as an alpha or a factor. Each token
	// that moseygui draws with declares its own range (knownToken).
	Number
	// Duration is a time from 0 to MaxDuration.
	Duration
	// FontFamily is one family name, or "system-ui" for the OS's UI
	// font.
	FontFamily
	// Shape is one name from a closed set: each token that moseygui
	// draws with lists its own (knownToken).
	Shape
)

var typeNames = map[string]Type{
	"color": Color, "dimension": Dimension, "fontWeight": FontWeight,
	"number": Number, "duration": Duration, "fontFamily": FontFamily, "shape": Shape,
}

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
	// Value is, by Type, a color.NRGBA, a float64 (px for a Dimension),
	// an int (a FontWeight), a time.Duration, or a string (a FontFamily
	// or a Shape).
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
	case Number:
		return number(n, -math.MaxFloat64, math.MaxFloat64)
	case Duration:
		return readDuration(n)
	case FontFamily:
		return readFamily(n)
	case Shape:
		return readShape(n)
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

// unit is one unit of a measure (readMeasure): its name and how many
// of the measure's base unit it is.
type unit struct {
	name  string
	scale float64
}

// The units of a dimension (base px) and of a duration (base ms). A
// string is read by its suffix in this order, so "ms" comes before "s".
var (
	dimensionUnits = []unit{{"px", 1}, {"rem", remPx}}
	durationUnits  = []unit{{"ms", 1}, {"s", 1000}}
)

// readDimension reads a dimension in px: the object form, {value, unit}
// with the unit "px" or "rem" [DTCG 2025.10, dimension], or the earlier
// drafts' string, "14px" or "0.875rem" [D: as readColor].
func readDimension(n jnode) (float64, error) {
	return readMeasure(n, dimensionUnits, MaxDimension, "dimension")
}

// readDuration reads a duration: the object form, {value, unit} with
// the unit "ms" or "s" [DTCG 2025.10, duration], or the string "150ms"
// or "0.15s" of the earlier drafts [D: as readColor]. It is at most
// MaxDuration.
func readDuration(n jnode) (time.Duration, error) {
	ms, err := readMeasure(n, durationUnits, float64(MaxDuration/time.Millisecond), "duration")
	if err != nil {
		return 0, err
	}
	// ms is at most 10,000, so the product fits an int64 with room.
	return time.Duration(math.Round(ms * float64(time.Millisecond))), nil
}

// readMeasure reads a number with a unit from units, as a number of the
// base unit from 0 to most: the object {value, unit}, or a string of a
// JSON number and the unit. The value is held to most before it is
// scaled, and the result after.
func readMeasure(n jnode, units []unit, most float64, what string) (float64, error) {
	var (
		v     float64
		scale float64
		err   error
	)
	unitOf := func(s string) (float64, bool) {
		for _, u := range units {
			if u.name == s {
				return u.scale, true
			}
		}
		return 0, false
	}
	if s, ok := n.scalar.(string); ok {
		num := ""
		for _, u := range units {
			if strings.HasSuffix(s, u.name) {
				num, scale = strings.TrimSuffix(s, u.name), u.scale
				break
			}
		}
		// Only a JSON number before the unit: strconv alone would also
		// take "Inf", "+1" and hex.
		var f float64
		if scale == 0 || json.Unmarshal([]byte(num), &f) != nil {
			return 0, refuse("%q is not a %s with a unit", s, what)
		}
		if v, err = number(jnode{scalar: json.Number(num)}, 0, most); err != nil {
			return 0, err
		}
	} else if n.isObj {
		var hasV bool
		for _, m := range n.obj {
			switch m.name {
			case "value":
				if v, err = number(m.val, 0, most); err != nil {
					return 0, err
				}
				hasV = true
			case "unit":
				s, _ := m.val.scalar.(string)
				sc, ok := unitOf(s)
				if !ok || m.val.isObj || m.val.isArr {
					return 0, refuse("a %s unit that is not one of %s", what, unitNames(units))
				}
				scale = sc
			default:
				return 0, refuse("a %s has the member %q", what, m.name)
			}
		}
		if !hasV || scale == 0 {
			return 0, refuse("a %s object needs value and unit", what)
		}
	} else {
		return 0, refuse("a %s is not a string or an object", what)
	}
	v *= scale
	if v > most {
		return 0, refuse("the %s %g is over %g", what, v, most)
	}
	return v, nil
}

func unitNames(units []unit) string {
	s := make([]string, len(units))
	for i, u := range units {
		s[i] = strconv.Quote(u.name)
	}
	return strings.Join(s, ", ")
}

// readFamily reads a font family: one name, as a string. The format
// also takes a list of names, a fallback stack, which the subset
// refuses: moseygui has its own fallback (Gio's), so a list says nothing
// more. "system-ui" is CSS's name for the OS's UI font, and needs no
// rule here. A name is printable ASCII with no space at either end [D:
// Claude, 2026-12-26: every family that moseygui ships or that the OS
// names for its UI has an ASCII name; the white bar can show it]. It has
// no ',', no quote and no backslash: Gio reads a typeface as a list split at
// commas, with quotes and escapes, so one of them would make one name a
// list (gioui.org/font.Typeface).
func readFamily(n jnode) (string, error) {
	s, ok := n.scalar.(string)
	if !ok || n.isObj || n.isArr {
		return "", refuse("a font family is not one name as a string")
	}
	if s == "" || len(s) > MaxFamily {
		return "", refuse("a font family of %d bytes, not 1 to %d", len(s), MaxFamily)
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' {
		return "", refuse("the font family %q has a space at an end", s)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return "", refuse("the font family %q has a byte that is not printable ASCII", s)
		}
		if strings.IndexByte(`,"'\`, s[i]) >= 0 {
			return "", refuse("the font family %q has a %q, which would make it a list", s, s[i])
		}
	}
	return s, nil
}

// readShape reads a shape: one name, as a string, of lower-case ASCII
// letters, digits and '-', as CSS keywords are. Which names a token
// takes is the token's own closed set, which build holds it to.
func readShape(n jnode) (string, error) {
	s, ok := n.scalar.(string)
	if !ok || n.isObj || n.isArr {
		return "", refuse("a shape is not a name as a string")
	}
	if s == "" || len(s) > MaxName {
		return "", refuse("a shape of %d bytes, not 1 to %d", len(s), MaxName)
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return "", refuse("the shape %q has a byte that is not a-z, 0-9 or '-'", s)
		}
	}
	return s, nil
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
