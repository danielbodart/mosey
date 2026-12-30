// Package caret is where the caret and the selection of a text field
// draw, and where a click or a drag puts the caret (B34 of
// docs/plans/base-catalog-and-themes.md): an index of the text's
// characters as the shaper laid them out. moseygui gives it Gio's shaped
// glyphs (text.Glyph, which Glyph mirrors), and it answers in the
// characters of the shown text: the place of a character's start, the
// character nearest a point, the lines, and the rectangles of a
// selection.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise
// run check tests it (§3.8 of docs/plans/gui-and-platforms.md). Its
// approach follows Gio's own editor index (gioui.org/widget/index.go,
// glyphIndex): a position at the start of each glyph cluster and one for
// each rune inside it, spread evenly over the cluster's advance; the
// place where a line wraps belongs to the next line; and the shaper's
// last glyph after a final LF gives the empty last line its place. The
// code is mosey's own.
//
// The shown text is not always the field's text: an obscured field
// shows a dot for each character, and a longText field shows a tab as
// spaces (Tabs). Shown maps between the two.
package caret
