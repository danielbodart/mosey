package fieldedit

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/datetime"
)

// Copy is a renderer's copy of one surface's data model: the owner's,
// with what the user typed.
type Copy struct {
	// owner is the owner's surface that local was made from.
	owner *a2ui.Surface
	// local is owner with each field's text written, or nil when an edit
	// or a new owner's surface means that it is made again.
	local *a2ui.Surface
	// fields are the paths that the user wrote, in the order of their
	// first edit.
	fields []*field
}

// field is what the user wrote at one path: the text of a TextField, or
// a typed value of another control (SetBool and its kin). A text field
// keeps its bytes in a secret.Entry, so that the wipe rule of ui.md §5.6
// holds for it (docs/plans/base-catalog-and-themes.md §3.3).
type field struct {
	path a2ui.Pointer
	// text is the field's text, or nil for a typed value.
	text *secret.Entry
	// value is the typed value, when text is nil.
	value a2ui.Value
	// since is the number of the owner's last write to the surface when
	// the user first wrote here (a2ui.Writes.Last). A later write at path
	// or at a parent of it is the owner's update, which wins (Of).
	since uint64
	// number marks the text of a number field (EditNumber). Its text is
	// what the field shows; written is the last text that was a number,
	// or empty, which is what the field writes. written is nil while the
	// user typed no such text: then the field writes nothing, and the
	// path keeps the owner's value.
	number  bool
	written *secret.Entry
	// dated marks the draft of a DateTimeInput (EditDate): its text is
	// what the field shows, and written is the last whole value, or
	// empty, that it wrote, as for a number field.
	dated bool
	// moved marks a text that the user has only moved the caret in, or
	// selected in (Move): it is the owner's value, and the field writes
	// nothing until the user edits it.
	moved bool
}

// New is the copy of owner's data model, with no edit yet.
func New(owner *a2ui.Surface) *Copy { return &Copy{owner: owner} }

// Of is the surface s, the owner's surface of the same seq, as the copy
// holds it: s itself while the user has typed nothing, else s with the
// text of each field written to its path.
//
// When the owner wrote at an edited path, or at a parent of it, after the
// first edit there, the edit's text is zeroed and dropped, and the field
// shows the owner's value [A2UI]. That holds also for a write of the
// value that was there already, and for a delete.
func (c *Copy) Of(s *a2ui.Surface) *a2ui.Surface {
	if c.owner != s {
		c.fields = slices.DeleteFunc(c.fields, func(f *field) bool {
			if !s.Writes.Since(f.path, f.since) {
				return false
			}
			f.wipe()
			return true
		})
		c.owner, c.local = s, nil
	}
	if !slices.ContainsFunc(c.fields, (*field).writes) {
		// No edit, or only moves of a caret (Move).
		return s
	}
	if c.local == nil {
		data := s.Data
		for _, f := range c.fields {
			if !f.writes() {
				continue
			}
			// A path that the data model cannot take, such as one
			// through a string, keeps the owner's value.
			if nd, err := a2ui.Set(data, f.path, f.current()); err == nil && nd.Kind == a2ui.Object {
				data = nd
			}
		}
		local := *s
		local.Data = data
		c.local = &local
	}
	return c.local
}

// writes says whether the field writes a value to its path: each field
// does, but a number field whose user typed no number yet, and a
// DateTimeInput whose user entered no whole value yet.
func (f *field) writes() bool { return !f.moved && (!f.number && !f.dated || f.written != nil) }

// current is the value that the field writes to its path, when it
// writes one.
func (f *field) current() a2ui.Value {
	if f.number || f.dated {
		return a2ui.SharedString(f.written.Bytes())
	}
	if f.text != nil {
		return a2ui.SharedString(f.text.Bytes())
	}
	return f.value
}

// wipe zeroes the field's text, if it has one (ui.md §5.6).
func (f *field) wipe() {
	if f.text != nil {
		f.text.Wipe()
	}
	f.unnumber()
}

// unnumber makes the field a plain text again, from a number field or a
// DateTimeInput's draft: its written text is zeroed and dropped.
func (f *field) unnumber() {
	f.wipeWritten()
	f.number, f.dated = false, false
}

// wipeWritten zeroes and drops a number field's written text.
func (f *field) wipeWritten() {
	if f.written != nil {
		f.written.Wipe()
	}
	f.written = nil
}

// find is the field at path, or nil.
func (c *Copy) find(path a2ui.Pointer) *field {
	for _, x := range c.fields {
		if slices.Equal(x.path, path) {
			return x
		}
	}
	return nil
}

// at is the field at path, made when the user first writes there.
func (c *Copy) at(path a2ui.Pointer) *field {
	if x := c.find(path); x != nil {
		return x
	}
	fe := &field{path: slices.Clone(path), since: c.owner.Writes.Last()}
	c.fields = append(c.fields, fe)
	return fe
}

// Edit runs f with the text of the field at path, a field of one line,
// and makes the copy again. The text starts as the owner's value at path,
// when that is a string that the field takes. A typed value at path
// becomes text.
func (c *Copy) Edit(path a2ui.Pointer, f func(e *secret.Entry)) {
	c.at(path).unnumber()
	c.edit(path, false, f)
}

// EditLong is Edit for a longText field (ui.md §7): its text takes up to
// secret.MaxLongText bytes, and lines. When a field of one line had the
// path before, its text moves to the longer buffer, and the old one is
// zeroed.
func (c *Copy) EditLong(path a2ui.Pointer, f func(e *secret.Entry)) {
	c.at(path).unnumber()
	c.edit(path, true, f)
}

// EditNumber is Edit for a number field (ui.md §7). Its text starts as
// the owner's value at path also when that is a number, in its JSON
// form, as the field shows it. After f, the text is written to path only
// when it is a number (IsNumber) or empty; else the path keeps what the
// field wrote last, or the owner's value when it wrote nothing yet
// [§4.1 of docs/plans/base-catalog-and-themes.md: "an invalid value gets
// an error edge and no write"]. The value is a string, as A2UI's
// DynamicString value is. The caller holds what it inserts to
// NumberText.
func (c *Copy) EditNumber(path a2ui.Pointer, f func(e *secret.Entry)) {
	fe := c.at(path)
	if fe.text == nil {
		if v, had := a2ui.Lookup(c.owner.Data, path); had && v.Kind == a2ui.Number {
			fe.text = secret.New()
			fe.text.InsertBytes(a2ui.AppendValueJSON(nil, v))
			fe.value = a2ui.Value{}
			// The field wrote nothing yet: the owner's number stays
			// at path until the user types one.
			fe.number = true
		}
	}
	if !fe.number && fe.text != nil && !fe.moved {
		// A field of another variant at the path wrote its text: the
		// path keeps that until this field writes a number.
		fe.written = newEntry(fe.text.Long())
		fe.written.InsertBytes(fe.text.Bytes())
	}
	fe.number = true
	c.edit(path, false, f)
	if b := fe.text.Bytes(); len(b) == 0 || IsNumber(b) {
		if fe.written == nil || fe.written.Long() != fe.text.Long() {
			fe.wipeWritten()
			fe.written = newEntry(fe.text.Long())
		}
		fe.written.Wipe()
		fe.written.InsertBytes(b)
	}
}

// EditDate keeps draft, the text that the DateTimeInput at path shows
// while the user enters it, and writes value at path when write is set:
// a whole value that datetime.Parse reads, or "" for a field that the
// user cleared (ui.md §7). Without write, the path keeps what the field
// wrote last, or the owner's value before its first write [§4.1 of
// docs/plans/base-catalog-and-themes.md: "an invalid value gets an error
// edge and no write"]. The value is a string, as A2UI's DynamicString
// value is. It refuses a value that is no date, time or date-time, and
// the copy does not change. Text gives the draft back. The caller makes
// the draft and the value (internal/gui/view, datetime.go).
func (c *Copy) EditDate(path a2ui.Pointer, draft []byte, value string, write bool) error {
	if write && value != "" && !datetime.Valid(value) {
		return fmt.Errorf("%w: the date %.64q", ErrValue, value)
	}
	fe := c.at(path)
	if !fe.dated {
		// What the path holds stays until the field writes a whole
		// value: a number's last number, a field's text or a control's
		// value as text. A typed value that is no string drops, as a
		// DateTimeInput's value is a string.
		var keep []byte
		has := fe.writes() && (fe.text != nil || fe.value.Kind == a2ui.String)
		if has {
			keep = []byte(fe.current().S)
		}
		fe.wipe()
		fe.text, fe.value = nil, a2ui.Value{}
		if w := secret.New(); has && w.InsertBytes(keep) {
			fe.written = w
		}
		clear(keep)
		// A moved text was the owner's value: it wrote nothing.
		fe.dated, fe.moved = true, false
	}
	if fe.text == nil {
		fe.text = secret.New()
	}
	fe.text.Wipe()
	fe.text.InsertBytes(draft)
	if write {
		if fe.written == nil {
			fe.written = secret.New()
		}
		fe.written.Wipe()
		fe.written.Insert(value)
	}
	c.local = nil
	return nil
}

// Text is the text that the user typed at path, and whether the user
// typed there: what a number field shows, which is not the value at path
// while it is no number (EditNumber). It shares the field's array, as
// secret.Entry.Bytes does.
func (c *Copy) Text(path a2ui.Pointer) ([]byte, bool) {
	for _, x := range c.fields {
		if slices.Equal(x.path, path) && x.text != nil {
			return x.text.Bytes(), true
		}
	}
	return nil, false
}

func (c *Copy) edit(path a2ui.Pointer, long bool, f func(e *secret.Entry)) {
	fe := c.at(path)
	// The first edit after moves: from now on the field writes.
	fe.moved = false
	switch {
	case fe.text == nil:
		fe.text = newEntry(long)
		if v, had := a2ui.Lookup(c.owner.Data, path); had && v.Kind == a2ui.String {
			fe.text.Insert(v.S)
		}
		fe.value = a2ui.Value{}
	case long && !fe.text.Long():
		t := secret.NewLong()
		t.InsertBytes(fe.text.Bytes())
		t.Select(fe.text.Anchor(), fe.text.Caret())
		fe.text.Wipe()
		fe.text = t
	}
	f(fe.text)
	c.local = nil
}

// Move runs f with the text of the TextField at path for a move of its
// caret or a change of its selection (B34 of
// docs/plans/base-catalog-and-themes.md), which change no text: f moves
// the caret only. long and number are the field's variant, as Edit,
// EditLong and EditNumber take it. Before the user's first edit there,
// the text is the owner's value at path, as the field shows it: a
// string, or for a number field also a number in its JSON form. A move
// writes nothing to the data model: the path keeps the owner's value,
// an action's edits do not have it, and the owner's write there drops
// the text and its caret, as it drops an edit. A path that holds
// another control's typed value or a DateTimeInput's draft takes no
// move.
func (c *Copy) Move(path a2ui.Pointer, long, number bool, f func(e *secret.Entry)) {
	fe := c.find(path)
	if fe == nil {
		fe = c.at(path)
		fe.text, fe.moved = newEntry(long), true
		v, had := a2ui.Lookup(c.owner.Data, path)
		switch {
		case had && v.Kind == a2ui.String:
			fe.text.Insert(v.S)
		case had && number && v.Kind == a2ui.Number:
			fe.text.InsertBytes(a2ui.AppendValueJSON(nil, v))
		}
		// A number field writes nothing until the user types a number
		// (EditNumber).
		fe.number = number
	}
	if fe.text == nil || fe.dated {
		return
	}
	f(fe.text)
}

// Caret is the anchor and the caret, as byte offsets into Text, of the
// field at path, and whether it has them: the user moved or edited
// there.
func (c *Copy) Caret(path a2ui.Pointer) (anchor, caret int, ok bool) {
	if fe := c.find(path); fe != nil && fe.text != nil && !fe.dated {
		return fe.text.Anchor(), fe.text.Caret(), true
	}
	return 0, 0, false
}

// newEntry is an empty text of a longText field, or of a field of one
// line.
func newEntry(long bool) *secret.Entry {
	if long {
		return secret.NewLong()
	}
	return secret.New()
}

// ErrValue is a typed value that its control cannot make: SetNumber,
// SetChoices, SetColour and SetPaths refuse it, and the copy does not change.
var ErrValue = errors.New("fieldedit: a value that the control cannot make")

// set writes the typed value v at path, in place of what the user wrote
// there before, and makes the copy again. A text there is zeroed first.
func (c *Copy) set(path a2ui.Pointer, v a2ui.Value) {
	fe := c.at(path)
	fe.wipe()
	fe.text, fe.value, fe.moved = nil, v, false
	c.local = nil
}

// SetBool writes a CheckBox's state at path.
func (c *Copy) SetBool(path a2ui.Pointer, b bool) { c.set(path, a2ui.BoolValue(b)) }

// SetNumber writes a number at path, such as a Slider's value. It
// refuses NaN and the infinities, which the data model cannot hold
// (ui.md §4.2); -0 is written as 0, the number that it encodes as. The
// caller clamps the value to its control's range first.
func (c *Copy) SetNumber(path a2ui.Pointer, n float64) error {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return fmt.Errorf("%w: the number %v", ErrValue, n)
	}
	if n == 0 {
		n = 0
	}
	c.set(path, a2ui.NumberValue(n))
	return nil
}

// SetChoices writes a ChoicePicker's chosen values at path, as a list
// of strings in the order of chosen. Each one must be one of options,
// the values of the picker's options, and none may come twice: the
// renderer writes only values that its control can make
// (docs/plans/base-catalog-and-themes.md §3.3).
func (c *Copy) SetChoices(path a2ui.Pointer, chosen, options []string) error {
	if len(chosen) > len(options) {
		return fmt.Errorf("%w: %d choices of %d options", ErrValue, len(chosen), len(options))
	}
	vs := make([]a2ui.Value, 0, len(chosen))
	for i, x := range chosen {
		if !slices.Contains(options, x) || slices.Contains(chosen[:i], x) {
			return fmt.Errorf("%w: the choice %.64q is not an option, or comes twice", ErrValue, x)
		}
		vs = append(vs, a2ui.StringValue(x))
	}
	c.set(path, a2ui.ArrayOf(vs...))
	return nil
}

// SetColour writes a ColorPicker's colour at path, as "#rrggbb" in lower
// case (docs/plans/base-catalog-and-themes.md §3.1). It refuses any other
// form.
func (c *Copy) SetColour(path a2ui.Pointer, colour string) error {
	if len(colour) != 7 || colour[0] != '#' {
		return fmt.Errorf("%w: the colour %.16q is not #rrggbb", ErrValue, colour)
	}
	b := []byte(colour)
	for i := 1; i < len(b); i++ {
		switch x := b[i]; {
		case x >= '0' && x <= '9', x >= 'a' && x <= 'f':
		case x >= 'A' && x <= 'F':
			b[i] = x - 'A' + 'a'
		default:
			return fmt.Errorf("%w: the colour %.16q is not #rrggbb", ErrValue, colour)
		}
	}
	c.set(path, a2ui.StringValue(string(b)))
	return nil
}

// SetPaths writes a FileChooser's chosen paths at path, as a list of
// strings in the order of paths. Each one must be a path that a
// FileChooser takes (a2ui.IsFilePath), none may come twice, and there
// are at most a2ui.MaxOptions: the renderer writes only values that its
// control can make (docs/plans/base-catalog-and-themes.md §3.3). The
// paths are the owner's text: nothing here reads a file.
func (c *Copy) SetPaths(path a2ui.Pointer, paths []string) error {
	if len(paths) > a2ui.MaxOptions {
		return fmt.Errorf("%w: %d paths, over %d", ErrValue, len(paths), a2ui.MaxOptions)
	}
	vs := make([]a2ui.Value, 0, len(paths))
	for i, x := range paths {
		if !a2ui.IsFilePath(x) || slices.Contains(paths[:i], x) {
			return fmt.Errorf("%w: the path %.64q is no path, or comes twice", ErrValue, x)
		}
		vs = append(vs, a2ui.StringValue(x))
	}
	c.set(path, a2ui.ArrayOf(vs...))
	return nil
}

// Edits are the user's edits, in the order of their first edit, as an
// action event carries them (ui.md §6). The values of text fields share
// the fields' bytes: the caller detaches them before the user edits
// again.
func (c *Copy) Edits() []a2ui.Edit {
	var es []a2ui.Edit
	for _, f := range c.fields {
		if f.writes() {
			es = append(es, a2ui.Edit{Path: f.path.String(), Value: f.current()})
		}
	}
	return es
}

// Wipe zeroes the text of every field and drops every edit: the surface
// went (ui.md §5.6).
func (c *Copy) Wipe() {
	for _, f := range c.fields {
		f.wipe()
	}
	c.fields, c.local = nil, nil
}
