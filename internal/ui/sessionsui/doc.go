// Package sessionsui is the shape of a host's sessions list (ui.md §7.1):
// the one surface that proto builds and moseygui draws on a sessions
// connection (`!attach=sessions`, ui.md §3.7).
//
// proto builds the surface from Message. moseygui draws a sessions
// connection's surface only if Check takes it: the same components as
// Message, and data that is only session names and states. The
// connection gets the UI channel with no grant, also from a host whose
// MoseyForwardUI is refuse (ui.md §3.4). On a compromised host proto is
// the attacker's, so without the check such a host could draw one framed
// surface of its own choice [D: Claude, 2026-12-16, Dan's standing call:
// refuse means that the host shows no window of its own].
//
// One package holds both sides, so the shape that proto sends and the
// shape that moseygui draws cannot drift apart.
package sessionsui
