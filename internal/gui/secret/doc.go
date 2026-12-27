// Package secret is the text of one TextField in moseygui (ui.md §5.6,
// §7): the bytes that the user types, edited in place in one buffer of
// MaxFieldText bytes, or MaxLongText for a longText field, that never
// grows, so that no edit leaves a copy in an old array. The renderer writes the text to its copy of the data
// model as a string that shares these bytes (a2ui.SharedString), so
// Wipe zeroes it there too.
//
// The text that Gio gives for a key press, and the text that it draws
// when the user shows an obscured value, are Go strings that nobody can
// zero: threat-model.md §4.17 lists them.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise
// run check tests and fuzzes it (§3.8 of
// docs/plans/gui-and-platforms.md).
package secret
