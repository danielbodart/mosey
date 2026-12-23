package fieldedit

import (
	"slices"

	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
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

// field is the text that the user typed for one path.
type field struct {
	path a2ui.Pointer
	text *secret.Entry
	// since is the number of the owner's last write to the surface when
	// the user first wrote here (a2ui.Writes.Last). A later write at path
	// or at a parent of it is the owner's update, which wins (Of).
	since uint64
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
			f.text.Wipe()
			return true
		})
		c.owner, c.local = s, nil
	}
	if len(c.fields) == 0 {
		return s
	}
	if c.local == nil {
		data := s.Data
		for _, f := range c.fields {
			// A path that the data model cannot take, such as one
			// through a string, keeps the owner's value.
			if nd, err := a2ui.Set(data, f.path, a2ui.SharedString(f.text.Bytes())); err == nil && nd.Kind == a2ui.Object {
				data = nd
			}
		}
		local := *s
		local.Data = data
		c.local = &local
	}
	return c.local
}

// Edit runs f with the text of the field at path, and makes the copy
// again. The text starts as the owner's value at path, when that is a
// string.
func (c *Copy) Edit(path a2ui.Pointer, f func(e *secret.Entry)) {
	var fe *field
	for _, x := range c.fields {
		if slices.Equal(x.path, path) {
			fe = x
		}
	}
	if fe == nil {
		fe = &field{path: slices.Clone(path), text: secret.New(), since: c.owner.Writes.Last()}
		if v, had := a2ui.Lookup(c.owner.Data, path); had && v.Kind == a2ui.String {
			fe.text.Insert(v.S)
		}
		c.fields = append(c.fields, fe)
	}
	f(fe.text)
	c.local = nil
}

// Edits are the user's edits, in the order of their first edit, as an
// action event carries them (ui.md §6). Their values share the fields'
// bytes: the caller detaches them before the user edits again.
func (c *Copy) Edits() []a2ui.Edit {
	var es []a2ui.Edit
	for _, f := range c.fields {
		es = append(es, a2ui.Edit{Path: f.path.String(), Value: a2ui.SharedString(f.text.Bytes())})
	}
	return es
}

// Wipe zeroes the text of every field and drops it: the surface went
// (ui.md §5.6).
func (c *Copy) Wipe() {
	for _, f := range c.fields {
		f.text.Wipe()
	}
	c.fields, c.local = nil, nil
}
