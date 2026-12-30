package a2ui

import (
	"cmp"
	"slices"
)

// MaxWrites bounds the write counts of one surface (ui.md §4.1, §15):
// 6 [derived in ui.md §15: the most whose longest form, 1,621 B, fits in
// the 1,846 B that MaxSurface leaves free in one burst (ui.md §4.3)].
const MaxWrites = 6

// Write is the number of the owner's last counted write at Path (ui.md
// §4.1, §7). proto numbers the counted writes of each surface from 1, so
// a later write always has a larger N.
type Write struct {
	Path Pointer
	N    uint64
}

// Writes are a surface's write counts, sorted by the string form of the
// path, at most MaxWrites (ui.md §4.1).
//
// A2UI says that an owner's updateDataModel replaces the value at its
// path, also one that the user edited [A2UI v1.0 §"Two-way binding"].
// The renderer gets states, not messages (ui.md §4.4), so a write of the
// value that is there already changes no data. The counts carry each
// write that reaches a TextField (Surface.Covers) to the renderer: it
// drops the user's edit at a path when a write at that path or at a
// parent of it comes after the edit (Since) [D: Dan, 2026-12-23].
type Writes []Write

// Last is the number of the surface's last write, or 0 when there was
// none. With keeps the last write's entry, so it is the largest N.
func (w Writes) Last() uint64 {
	var n uint64
	for _, x := range w {
		n = max(n, x.N)
	}
	return n
}

// Equal says whether w and o hold the same counts.
func (w Writes) Equal(o Writes) bool {
	return slices.EqualFunc(w, o, func(a, b Write) bool { return a.N == b.N && slices.Equal(a.Path, b.Path) })
}

// Since says whether a write at p, or at a parent of p, has a number
// larger than since: the owner wrote there after the renderer saw the
// write numbered since. A write at the whole data model is a parent of
// every path.
func (w Writes) Since(p Pointer, since uint64) bool {
	for _, x := range w {
		if x.N > since && under(p, x.Path) {
			return true
		}
	}
	return false
}

// With is w after one more write at p. w does not change.
//
//   - The write replaces the counts at p and below it: the new count at p
//     is larger, so Since gives the same answer for every path below p
//     [D: Claude, 2026-12-23].
//   - A path longer than MaxPath counts at its deepest parent that fits.
//     No message has one, as a message's path is within MaxPath.
//   - A delete (a null at p) is a write like any other. Its count stays
//     while the path is gone, so an edit at p still drops [D: Claude,
//     2026-12-23].
//   - Past MaxWrites, the oldest count that is not the whole data model's
//     goes, and the count of the whole data model becomes at least as large
//     [D: Claude, 2026-12-23]. Since can then give true where no write came,
//     never false where one came: an edit can drop too soon, but an owner's
//     write always wins.
func (w Writes) With(p Pointer) Writes {
	// A path that a record cannot carry counts at the deepest parent that
	// it can (MaxPath, ui.md §4.2): a write at a parent covers it.
	for !pathFits(p) {
		p = p[:len(p)-1]
	}
	n := w.Last() + 1
	out := make(Writes, 0, len(w)+1)
	for _, x := range w {
		if !under(x.Path, p) {
			out = append(out, x)
		}
	}
	out = append(out, Write{Path: slices.Clone(p), N: n})
	for len(out) > MaxWrites {
		old := -1
		for i, x := range out {
			if len(x.Path) > 0 && x.N != n && (old < 0 || x.N < out[old].N) {
				old = i
			}
		}
		gone := out[old]
		out = slices.Delete(out, old, old+1)
		if r := slices.IndexFunc(out, func(x Write) bool { return len(x.Path) == 0 }); r >= 0 {
			out[r].N = max(out[r].N, gone.N)
		} else {
			out = append(out, Write{Path: Pointer{}, N: gone.N})
		}
	}
	slices.SortFunc(out, func(a, b Write) int { return cmp.Compare(a.Path.String(), b.Path.String()) })
	return out
}

// under says whether p is q or a path below q.
func under(p, q Pointer) bool { return len(p) >= len(q) && slices.Equal(p[:len(q)], q) }

// fieldStep is one step of a fieldPath: a key or an index, or any row of
// a template's list.
type fieldStep struct {
	tok string
	row bool
}

// fieldPath is where a TextField of a surface writes what the user types
// (ui.md §7): the absolute path that its value binds. In a template, a
// row step stands for each row of the list, so one fieldPath names the
// field of every row, also of a row that comes later [D: Claude,
// 2026-12-23: it follows the components only, not the data].
type fieldPath []fieldStep

// fixed is the part of f before its first row step: a template's list,
// or the whole path when f is in no template.
func (f fieldPath) fixed() Pointer {
	var p Pointer
	for _, s := range f {
		if s.row {
			break
		}
		p = append(p, s.tok)
	}
	return p
}

// covers says whether a write at p reaches the field f: p is f's path, or
// a parent of it, for some row.
func (f fieldPath) covers(p Pointer) bool {
	if len(p) > len(f) {
		return false
	}
	for i, t := range p {
		if !f[i].row && f[i].tok != t {
			return false
		}
	}
	return true
}

// shownField is an input that the component tree of a surface shows: its
// fieldPath, and whether it is a TextField whose variant is obscured
// (ui.md §5.6) or longText (ui.md §7).
type shownField struct {
	path     fieldPath
	obscured bool
	long     bool
}

// fieldPaths are the fieldPaths of the inputs that the component tree
// of s shows from its root, as the renderer resolves them (gui/view): a
// value that is a literal, or that binds the whole data model, is not one,
// as the user cannot edit it.
func (s *Surface) fieldPaths() []fieldPath {
	var out []fieldPath
	for _, f := range s.fields() {
		out = append(out, f.path)
	}
	return out
}

// inputs are the components whose value the user edits, so that the
// renderer writes it to its copy of the data model: a TextField's text,
// a CheckBox's state, a Slider's number, a ChoicePicker's chosen
// values, a DateTimeInput's date and time, a ColorPicker's colour and a
// FileChooser's chosen paths (§3.3 of
// docs/plans/base-catalog-and-themes.md).
// Each binds the path in its property value. A write of the owner's that
// reaches one counts (Covers), so the owner's write wins over the user's
// edit for each of them alike (ui.md §4.1, §7).
var inputs = map[string]bool{"TextField": true, "CheckBox": true, "Slider": true, "ChoicePicker": true, "DateTimeInput": true, "ColorPicker": true, "FileChooser": true}

// fields are the inputs of s at fieldPaths, in the same order.
func (s *Surface) fields() []shownField {
	var (
		out  []shownField
		seen = map[string]bool{}
		walk func(id string, scope fieldPath)
	)
	walk = func(id string, scope fieldPath) {
		c, ok := s.Components[id]
		// A strict tree names each id once; seen keeps a walk of a
		// surface that is not one finite.
		if !ok || seen[id] || c.Def() == nil {
			return
		}
		seen[id] = true
		def := c.Def()
		for _, p := range c.Props {
			pd, _ := def.PropByIndex(p.Index)
			switch {
			case pd == nil:
			case pd.Kind == KChild:
				walk(p.Text, scope)
			case pd.Kind == KChildren && p.Children.Template != nil:
				if base, ok := resolveField(scope, p.Children.Template.Path); ok {
					walk(p.Children.Template.Component, append(base, fieldStep{row: true}))
				}
			case pd.Kind == KChildren:
				for _, k := range p.Children.IDs {
					walk(k, scope)
				}
			case pd.Kind == KTabs:
				// Each tab's child is a child too, also when its tab is
				// not the shown one: the shown tab is renderer state.
				for _, tab := range p.Pairs {
					walk(tab.Text, scope)
				}
			case inputs[def.Name] && pd.Name == "value" && p.Dyn.Bound:
				if f, ok := resolveField(scope, p.Dyn.Path); ok && len(f) > 0 {
					v := fieldVariant(c)
					out = append(out, shownField{path: f, obscured: v == variantObscured, long: v == variantLongText})
				}
			}
		}
	}
	walk("root", nil)
	return out
}

// allObscured says whether each field of fs at path is obscured.
func allObscured(fs []shownField, path fieldPath) bool {
	return !slices.ContainsFunc(fs, func(g shownField) bool { return slices.Equal(g.path, path) && !g.obscured })
}

// anyLong says whether a field of fs at path is a longText field.
func anyLong(fs []shownField, path fieldPath) bool {
	return slices.ContainsFunc(fs, func(g shownField) bool { return slices.Equal(g.path, path) && g.long })
}

// The variants of a TextField that the checks of this package read
// (catalog.go).
const (
	variantObscured = "obscured"
	variantLongText = "longText"
)

// fieldVariant is the variant of the TextField c. A variant that is not
// set is the first, shortText, as the renderer reads it.
func fieldVariant(c *Component) string {
	pd, ok := c.Def().Prop("variant")
	if !ok {
		return ""
	}
	if p, ok := c.Prop(pd.Index); ok {
		return p.Text
	}
	return pd.Enum[0]
}

// resolveField is a binding's path in the scope of a template's row, as
// ResolvePath reads it: an absolute path as it is, a relative one under
// scope.
func resolveField(scope fieldPath, p string) (fieldPath, bool) {
	q, err := ResolvePath(nil, p)
	if err != nil {
		return nil, false
	}
	var f fieldPath
	if p != "" && p[0] != '/' {
		f = slices.Clone(scope)
	}
	for _, t := range q {
		f = append(f, fieldStep{tok: t})
	}
	return f, true
}

// Covers says whether a write at p reaches the value path of an input of
// s (inputs): proto counts only such a write (ui.md §4.1) [D: Dan, 2026-12-23:
// every owner write at an edited path wins; D: Claude, 2026-12-23: a
// write that reaches no field cannot replace an edit, so it takes none of
// the MaxWrites counts].
func (s *Surface) Covers(p Pointer) bool {
	for _, f := range s.fieldPaths() {
		if f.covers(p) {
			return true
		}
	}
	return false
}

// fieldsGone is the one path that proto counts a write at when the
// components of old become those of s, or false when no fieldPath of old
// went (ui.md §4.1). An edit stays only while a field shows it: a write
// at the path of a field that went is not counted, so the edit must drop
// when the field goes [D: Claude, 2026-12-23]. The path is the longest
// common parent of the fixed parts of the fieldPaths that went.
//
// A path whose fields were all obscured, and that now has a field of
// another variant, went too: else the text that the user typed as a
// secret would show in clear, and would no longer be marked and zeroed
// (ui.md §5.6) [D: Claude, 2026-12-26]. So did a path that had a
// longText field and now has none: the user's text there may be longer
// than tlv.MaxString, which only a longText field takes (ui.md §7).
func (s *Surface) fieldsGone(old *Surface) (Pointer, bool) {
	was, now := old.fields(), s.fields()
	var (
		p    Pointer
		gone bool
	)
	for _, f := range was {
		if slices.ContainsFunc(now, func(g shownField) bool { return slices.Equal(f.path, g.path) }) &&
			!(f.obscured && allObscured(was, f.path) && !allObscured(now, f.path)) &&
			!(f.long && !anyLong(now, f.path)) {
			continue
		}
		q := f.path.fixed()
		if !gone {
			p, gone = q, true
			continue
		}
		i := 0
		for i < len(p) && i < len(q) && p[i] == q[i] {
			i++
		}
		p = p[:i]
	}
	return p, gone
}
