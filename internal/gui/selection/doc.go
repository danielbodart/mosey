// Package selection is moseygui's text selection: what a drag, a
// double-click or a triple-click selects, and the text that Ctrl+Shift+C
// copies (docs/spec/terminal.md §3).
//
// It is pure Go with no GUI types, so the root module's tests and fuzz
// targets cover it (gui-and-platforms.md §3.8). The window gives it cell
// positions and click counts. It gives back the range to draw and the text
// to copy. Clicks counts the presses of a double-click or a triple-click,
// because the toolkit does not.
//
// A selection addresses rows by an absolute number: the history rows
// first, then the screen rows. A row keeps its number when the history
// grows, so a selection stays on the same text while output scrolls. The
// caller tells the selection which numbers it still holds (Keep). A
// selection on rows that are gone is cut or cleared. A screen row keeps
// its number when the program writes over it, so the selection also
// keeps a hash of each row it shows. When the text under it changes, the
// selection clears, so that a copy never takes text the user did not
// select.
//
// The remote program writes the cells, so the copied text is attacker
// input (gui-and-platforms.md §3.8). Text drops every C0 and C1 control
// except newline and tab, and the bidi controls and line separators that
// screen also forbids in a cell. Thus a paste of copied text cannot run as
// typed keys or hide text in a reordered line.
package selection
