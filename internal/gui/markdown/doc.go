// Package markdown reads the Markdown subset of a Text (B12 of
// docs/plans/base-catalog-and-themes.md, ui.md §7): bold, italic and
// inline code, and nothing else. Parse gives the text as runs, each with
// one style, and moseygui draws one label for each run.
//
// A2UI v1.0's Text takes "simple Markdown" with "no HTML, images, or
// links" [A2UI basic catalog, Text]. So the parser makes no link, image,
// heading, list or HTML. Link syntax shows as plain text, exactly as
// written, so no URL can hide behind a label (B12): a link is a Button
// with openUrl. Emphasis follows CommonMark's rules for delimiter runs
// [CommonMark 0.31.2 §6.2], so that an owner's Markdown reads as other
// Markdown readers read it. The rules are written here from that spec,
// in our own words.
//
// The text is hostile: it comes from a remote owner's surface. Parse
// bounds its input (MaxInput) and its result (MaxRuns), runs in time
// close to linear in its input, and never fails: a text it does not take
// is one plain run, exactly as written. A fuzz target holds it to its
// invariants.
//
// It is a package of its own, in pure Go with no Gio, so that the root
// module's tests and fuzz target cover it, as for internal/gui/view
// (§3.8 of docs/plans/gui-and-platforms.md).
package markdown
