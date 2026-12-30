// Package checks evaluates A2UI's function calls in moseygui: the calls
// of a surface's dynamic values, its @checks, the context of an action
// at the press (B24), and @index in a List template (B27) [A2UI v1.0
// a2ui_protocol.md, "Functions" and "Component Validation & Check
// Rules"; §8.4 step 16 of docs/plans/base-catalog-and-themes.md].
//
// The function set is fixed and next to the catalog (B8, B9, a2ui's
// functions.go). A call names a function, and this package runs mosey's
// own code for it: no code crosses the wire. a2ui checks each call when
// it reads a line (checkCall), so the evaluator gets only calls of the
// table, of the right types and within MaxCallDepth.
//
// The evaluator is pure. It reads the renderer's copy of the data model
// and writes nothing: a refused or failed call changes no state. The
// same data, call and scope give the same result.
//
// A surface is hostile input, so all work is bounded. An Env, which
// view.Build makes for one tree, evaluates at most MaxEvals calls and
// does at most MaxWork units of work: a regex match costs the pattern's
// size times the value's length, and a formatString template its length.
// A string result is at most MaxString bytes. When a bound is reached,
// the call fails, as A2UI's local evaluation failure does: a value is
// null, a check fails, and a press is dropped. A Cache keeps the
// compiled patterns and the parsed templates of one surface, so that a
// pattern compiles once, not once for each frame.
//
// formatNumber, formatCurrency and pluralize take their CLDR data from
// golang.org/x/text (B10, step 17): the digits, the marks, the grouping,
// the currency symbols and the plural rules. Each reads the category of
// the user's locale that POSIX names for it, and a locale with no data
// is en-US, as in A2UI (format.go). formatDate is mosey's own code, with
// English names in v1 (date.go).
//
// openUrl is an action (step 18): Act runs it at a press and gives the
// URL, and moseygui opens it by the link policy of a terminal link
// (internal/gui/links). The evaluator does no I/O for it either.
package checks
