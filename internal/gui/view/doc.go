// Package view turns one surface of catalog v1 into the tree that
// moseygui draws (docs/spec/ui.md §7, §11): each component with its
// bindings resolved against the data model, each template grown into its
// rows, and each Button's action resolved into the event that a press
// sends (ui.md §6).
//
// The renderer in cmd/moseygui only walks the tree with Gio. All that
// reads the surface is here, in pure Go, so that the root module's tests
// and a fuzz target cover it: cmd/moseygui is a module of its own with
// cgo, and mise run check does not test it (§3.8 of
// docs/plans/gui-and-platforms.md). Spike S13's renderer
// (spikes/s13-a2ui/gioui) read the surface while it drew; this package is
// that part of it, written again.
//
// A surface from the wire is hostile. a2ui has checked it as a strict
// tree within MaxSurface (ui.md §4.4), but a template inside a template
// still grows one subtree for each row of each list, so a 16 KiB surface
// could ask for millions of nodes. Build stops at MaxNodes and says so.
// It never fails: a reference that names no component draws nothing, as
// A2UI says, and a binding that finds no value reads as empty.
package view
