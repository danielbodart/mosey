// Package fieldedit is a renderer's copy of one surface's data model:
// the owner's, with what the user typed in its TextFields (ui.md §5.6,
// §7). It is A2UI's two-way binding. The renderer writes the text to its
// own copy at the path that the field's value binds, and a press
// resolves its context from that copy.
//
// The other input controls write typed values in the same way: a
// boolean, a finite number, a list of chosen option values and a colour
// "#rrggbb" (docs/plans/base-catalog-and-themes.md §3.3). Each setter
// takes only a value that its control can make. A text keeps its bytes
// in a secret.Entry, so that the wipe rule of ui.md §5.6 holds; the text
// of a longText field takes up to secret.MaxLongText bytes (EditLong).
// A number field writes its text, a string, only while it is a number
// or empty (EditNumber, IsNumber); its Text is what it shows. A
// DateTimeInput keeps its draft in the same way and writes an ISO 8601
// string only when the draft is whole and in range, or "" (EditDate).
//
// An owner's updateDataModel replaces the value at its path, also one
// that the user edited [A2UI v1.0 §"Two-way binding"]. The renderer gets
// states, not messages (ui.md §4.4), so it reads each write from the
// surface's write counts (a2ui.Writes): a write at an edited path, or at
// a parent of it, after the edit drops the edit and zeroes its text
// [D: Dan, 2026-12-23]. It drops the edit also when the write put the
// same value there again.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise
// run check tests it (§3.8 of docs/plans/gui-and-platforms.md).
package fieldedit
