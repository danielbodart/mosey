// Package secret is the text of one TextField in moseygui (ui.md §5.6,
// §7): the bytes that the user types, edited in place in one buffer of
// MaxFieldText bytes, or MaxLongText for a longText field, that never
// grows, so that no edit leaves a copy in an old array. The renderer
// writes the text to its copy of the data model as a string that shares
// these bytes (a2ui.SharedString), so Wipe zeroes it there too.
//
// The field has a caret and a selection, as a desktop's text field has
// (B34 of docs/plans/base-catalog-and-themes.md): an edit goes in at the
// caret, in the place of the selection. An edit in the middle moves the
// bytes after it inside the same array and zeroes the bytes that it
// frees, so the array never holds a byte past the text. The caret moves
// by characters: a code point with the combining marks and the ZWJ
// sequences that stick to it (Boundary). The moves by the lines as the
// renderer draws them are the renderer's: it puts the caret with
// SetCaret. One model serves a field of one line and a longText field.
//
// The text that Gio gives for a key press, and the text that it draws
// when the user shows an obscured value, are Go strings that nobody can
// zero: threat-model.md §4.17 lists them.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise
// run check tests and fuzzes it (§3.8 of
// docs/plans/gui-and-platforms.md).
package secret
