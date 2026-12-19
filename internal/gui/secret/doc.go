// Package secret is the value of one SecretField in moseygui (ui.md §5.6
// rule 4, §7.5): the bytes that the user types, edited in place in one
// buffer of MaxSecret bytes that never grows, so that no edit leaves a
// copy in an old array. The owner takes the value as bytes and zeroes
// it; Wipe zeroes what the field holds.
//
// The text that Gio gives for a key press, and the text that it draws
// when the value shows, are Go strings that nobody can zero:
// threat-model.md §4.17 lists them. Nothing here makes another one,
// except Visible when the user asks to see the value.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise
// run check tests and fuzzes it (§3.8 of
// docs/plans/gui-and-platforms.md).
package secret
