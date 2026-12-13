// Package layout is moseygui's local layout (docs/spec/ui.md §11): the
// layout file, the built-in layouts, and the placement of surfaces in the
// places that a layout gives, and the keyboard focus inside one window
// with its click delay (Focus, ui.md §11, §12), and the keys: the local
// actions, the name of a press in the key grammar (KeyName) and where a
// press goes (Route, ui.md §12). moseygui maps Gio's key names to the
// grammar in one table, so the order of the keys has plain tests here.
//
// The local layout is an A2UI surface that the user owns (G18 layer 2).
// Agents write it, not people, so it is the file layout.jsonl of A2UI JSON
// lines, and moseygui reads it with the same checks as the session socket
// (a2ui.CheckJSONLine, NewSurface, Apply and MaxSurface, ui.md §5.3), the
// local-only components Terminal and Surfaces included. A2UI JSON and the
// same checks mean one grammar for every document, so an agent that can
// write a surface can write a layout. The built-in layouts are Go values
// of the same structure, so the binary holds no layout file (ui.md §11).
//
// The package is pure Go and imports nothing from Gio: placement is a
// fact about the surfaces and the layout, and the renderer in
// cmd/moseygui draws what it says. So the rules have plain tests, and the
// parser a fuzz target (AGENTS.md: the file is input from outside the
// process).
package layout
