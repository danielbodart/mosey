// Package datetime reads and writes the value of a DateTimeInput: an
// ISO 8601 date, time, or date and time [A2UI basic catalog,
// DateTimeInput.value: "The selected date and/or time value in ISO 8601
// format"; stage 3 step 12 of docs/plans/base-catalog-and-themes.md].
//
// A2UI's schema gives a DateTimeInput's min and max the JSON Schema
// formats date, time and date-time, which are RFC 3339's full-date,
// full-time and date-time [RFC 3339 §5.6]. A2UI's own renderers also
// write and read local forms with no zone: its web renderer writes
// "HH:MM" and "YYYY-MM-DDTHH:MM:00", the values of HTML's time and
// datetime-local inputs, and its Flutter renderer "HH:MM:SS". So Parse
// takes the union: RFC 3339's forms, with the seconds and the zone
// optional. It takes nothing else, such as ISO 8601's week dates, its
// basic forms without "-" and ":", or a time zone of the form "+0100".
//
// Parse keeps what follows the minutes (the seconds, a fraction and a
// zone) as Rest, exactly as written. A renderer shows and edits only the
// date, the hours and the minutes (§4.1 of the plan: "YYYY-MM-DD",
// "HH:MM"), and writes Rest back unchanged. So an edit never changes a
// value's precision or zone, and the renderer never converts a time
// between zones: it needs no time zone of its own [D: Claude,
// 2026-12-29, as A2UI's SwiftUI renderer keeps "the time zone and
// precision of the previous value"].
//
// The value is hostile: an owner's surface sends it, and ui/a2ui checks
// a literal min or max on the server and on the client. So Parse bounds
// its input (MaxBytes), reads fixed-width fields only, and checks each
// field's range, the day of the month too, before it gives a value. A
// fuzz target holds the round trip and agreement with Go's time.Parse.
//
// It is in internal/ui, not internal/gui, because ui/a2ui checks a
// literal min and max, and mosey's server links ui/a2ui.
package datetime
