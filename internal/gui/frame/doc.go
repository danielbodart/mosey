// Package frame is the facts of the frame around a surface in moseygui
// (docs/spec/ui.md §13, G20 item 1): the hop chain, the trust colour,
// the "unknown hop" mark, the label and the keyboard focus.
//
// The frame is facts; everything else is documents (G20 (1)). So the
// facts come from two places only: the client's own path (this machine,
// a jump host, the server), which the client measured, and the surface's
// hop chain, which proto wrote (ui.md §8). No document gives a fact. A
// surface's own fields give only the label, which shows after the chain,
// and frame-off, which holds only for a local surface (FactsOf).
//
// Every hop name from the wire is hostile, so FactsOf cleans it with
// titlebar.HopName before it is a fact: no name can draw a separator, a
// tick or a space, and so no name can look like more hops (ui.md §8).
// The colour follows titlebar's order: root, container, remote, local.
// It comes from measured hops only, so a claim never changes it (G20
// (4)), and a hop chain that this build cannot read gives root, the most
// alarming colour (ui.md §8).
//
// The terminal's frame, the title bar, has its facts from here too
// (TerminalFacts), in the same order: the hops the client measured, the
// server's facts, then the claims that output writes. Its colour is
// screen.md §8.8's, where a claim can add a colour, and a root claim red
// [D: Dan, 2026-12-28]. titlebar only draws the text it is given.
//
// It is pure Go, with no Gio and no cgo, so the root module's tests and
// fuzz target cover it. moseygui draws what it gives.
package frame
