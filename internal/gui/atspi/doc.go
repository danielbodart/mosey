// Package atspi is moseygui's accessibility model for AT-SPI, the
// accessibility protocol of the Linux desktop (docs/spec/accessibility.md).
// A screen reader, such as Orca, reads the windows through it and acts on
// them.
//
// The model is built from the driver's view tree (docs/spec/driver.md §5),
// so the work to find roles, names, states and extents is done once, for
// both [D: Dan, 2026-12-27, option a]. It holds the objects, answers each
// method call from the bus, and gives the events that a change of the tree
// makes. It has no D-Bus in it: cmd/moseygui/internal/atspibus puts it on
// the accessibility bus with godbus. So mise run check tests and fuzzes it,
// and the static mosey binary does not link a D-Bus library.
//
// Every method call comes from any process on the accessibility bus, so
// Call checks the whole call before it reads or does anything: the
// interface, the member, the signature and each argument's type, and it
// clamps each offset to the text. A call that it refuses changes nothing
// and does no act. The only state that a call changes is the
// application's id, which the registry sets. An act (Action.DoAction,
// Component.GrabFocus) is a driver request, which the caller gives to the
// window: it goes through the same handler as a click, as the driver's
// does.
//
// The terminal's text is the rows that the window draws, as VTE gives
// it, local-echo predictions included [D: Dan, 2026-12-28]; under echo
// off nothing is predicted, so a typed password never reaches it
// (terminal.go).
//
// An obscured TextField's text is one dot for each character. The model
// makes the dots itself from the tree's value, which is dots already, so
// no change elsewhere can put a secret on the bus.
package atspi
