package main

import (
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/caret"
	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
)

// The drafts of the two TextFields whose text is not their value: a
// ColorPicker's hex field, which writes only a colour (colour.go), and a
// FileChooser's name field, which writes only a path (files.go). Each
// keeps its text and its caret in a draft (fieldedit.Drafts), a
// secret.Entry as a TextField's text is, so one edit model serves both
// [B34 of docs/plans/base-catalog-and-themes.md]. Every key, click,
// drag, copy and edit of such a field goes to its draft: edit, move and
// caretAt send it here. So the caret that shows is the one that the keys
// move, and a typed character goes in at it.
//
// Before, the hex field's moves and its caret went to fieldedit's text
// at the colour's path, and its edits to the draft, whose caret stayed
// at the end: after Home, a typed character went to the end, and Delete
// and Ctrl+A did not act on what showed.

// isDraft says whether the TextField n keeps its text in a draft.
func isDraft(n *uiview.Node) bool { return n.Part == uiview.PartHex || n.File == uiview.FileName }

// draftBase is the value at the path of the draft field n of the surface
// seq, as its draft compares it, and the text that a new draft starts
// with: a hex field's colour, and a name field's first path and the
// name in it.
func (d *uiWidgets) draftBase(seq uint64, n *uiview.Node) (base, text string) {
	if n.Part == uiview.PartHex {
		v := d.colourValue(seq, n.Path)
		return v, v
	}
	p := firstPath(d.chosenPaths(seq, n.Path))
	return p, uiview.NameOf(p)
}

// draftOf is the draft of the field n of the surface seq: the one that
// it holds while the value at its path is the one that the draft began
// from or wrote, else a new one from that value.
func (d *uiWidgets) draftOf(seq uint64, n *uiview.Node) *secret.Entry {
	base, text := d.draftBase(seq, n)
	return d.drafts.Of(nodeKey{seq, n.Key}, base, text)
}

// heldDraft is the draft of the field n of the surface seq while it
// holds.
func (d *uiWidgets) heldDraft(seq uint64, n *uiview.Node) (*secret.Entry, bool) {
	base, _ := d.draftBase(seq, n)
	return d.drafts.Held(nodeKey{seq, n.Key}, base)
}

// editDraft runs f with the draft of the field n of the surface seq for
// an edit, makes the next frame scroll to its caret, and is its text,
// which the caller writes when the field takes it.
func (d *uiWidgets) editDraft(seq uint64, n *uiview.Node, f func(e *secret.Entry)) string {
	e := d.draftOf(seq, n)
	f(e)
	if c := d.carets[nodeKey{seq, n.Key}]; c != nil {
		c.reveal, c.goalSet = true, false
	}
	return string(e.Bytes())
}

// moveDraft runs f with the draft of the field n of the surface seq for
// a move of its caret, which writes nothing, and says whether the field
// has a path to write.
func (d *uiWidgets) moveDraft(seq uint64, n *uiview.Node, f func(e *secret.Entry)) bool {
	if _, ok := d.copyOf(seq); !ok || n.Path == nil {
		return false
	}
	f(d.draftOf(seq, n))
	if c := d.carets[nodeKey{seq, n.Key}]; c != nil {
		c.reveal = true
	}
	return true
}

// draftCaret is the anchor and the caret of the field n of the surface
// seq, as rune offsets of its text of runes characters, and whether its
// draft holds and has them.
func (d *uiWidgets) draftCaret(seq uint64, n *uiview.Node, runes int) (anchor, at int, ok bool) {
	e, ok := d.heldDraft(seq, n)
	if !ok {
		return 0, 0, false
	}
	b := e.Bytes()
	if utf8.RuneCount(b) != runes {
		return 0, 0, false
	}
	return caret.RuneOffset(b, e.Anchor()), caret.RuneOffset(b, e.Caret()), true
}
