package fieldedit

import "github.com/danielbodart/mosey/internal/gui/secret"

// Drafts are the texts of the fields whose text is not their value, by
// a key of the renderer's: a ColorPicker's hex field, which writes only
// a colour, and a FileChooser's name field, which writes only a path
// (§4.1 of docs/plans/base-catalog-and-themes.md). Each draft is a
// secret.Entry, as a TextField's text is (Edit), so the same edit model
// serves them [B34: "One edit model serves both kinds of field"]: the
// caret, the selection, the moves and the edits; a fixed buffer, which
// is zeroed when the draft goes; and input that the field takes whole or
// not at all.
//
// A draft holds while the value at its field's path is its base: the
// value that it began from, or the last that it wrote (Wrote). When the
// value is another, a slider or the owner changed it, so the field
// shows the new value: the draft is zeroed, and the next one starts from
// that value, with its caret at the end.
type Drafts[K comparable] struct {
	m map[K]*draft
}

type draft struct {
	text *secret.Entry
	base string
}

// Of is the draft of the field k while it holds for base, else a new
// one with text, after the old one is zeroed. The caller moves or edits
// it.
func (ds *Drafts[K]) Of(k K, base, text string) *secret.Entry {
	if dr, ok := ds.m[k]; ok {
		if dr.base == base {
			return dr.text
		}
		dr.text.Wipe()
	}
	if ds.m == nil {
		ds.m = map[K]*draft{}
	}
	dr := &draft{text: secret.New(), base: base}
	dr.text.Insert(text)
	ds.m[k] = dr
	return dr.text
}

// Held is the draft of the field k while it holds for base.
func (ds *Drafts[K]) Held(k K, base string) (*secret.Entry, bool) {
	if dr, ok := ds.m[k]; ok && dr.base == base {
		return dr.text, true
	}
	return nil, false
}

// Wrote says that the field k wrote base from its draft: the draft holds
// while the value at its path is base.
func (ds *Drafts[K]) Wrote(k K, base string) {
	if dr, ok := ds.m[k]; ok {
		dr.base = base
	}
}

// Keep zeroes and drops the draft of each field that keep says no to:
// the renderer's fields that its last frame did not draw.
func (ds *Drafts[K]) Keep(keep func(k K) bool) {
	for k, dr := range ds.m {
		if !keep(k) {
			dr.text.Wipe()
			delete(ds.m, k)
		}
	}
}
