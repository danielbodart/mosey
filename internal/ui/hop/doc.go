// Package hop is the hop chain of a surface and its records on the wire
// (docs/spec/ui.md §8, G20 item 4): where a surface comes from, as mosey
// measured it.
//
// Only mosey writes a hop: proto writes the chain when a surface is
// created, from the owner's connection, and the owner never gives one. A
// hop that a relay adds is a claim. It shows dimmed after the measured
// hops and never changes the trust colour. So the chain has one order,
// measured hops then claims, and it starts with a measured hop.
//
// The package holds the format only. The drawing is gui/frame's (ui.md
// §13), and a hop name from the wire is cleaned there with
// titlebar.HopName before it is drawn, because the name is hostile.
//
// Each hop is a record under the element rule (versioning.md §8): the
// critical fields, then an optional signature, then a tail. The role is
// an open set in a critical field, so a role that this build does not
// know refuses the hop, and with it the surface's record. The reader
// then gives the hops before it, so that the frame of the unreadable
// surface can still show where it comes from (ui.md §4.2, §8).
package hop
