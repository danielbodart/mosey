// Package a2regex reads a pattern of A2UI's regex dialect and gives the
// same pattern in Go's regexp syntax [A2UI v1.0 a2ui_protocol.md, "The
// regex function"]. The dialect is a portable subset of ECMAScript's
// Pattern in Unicode mode with no other flags. A2UI's regex function, its
// conformance cases and its renderers use it, so an owner's pattern means
// the same here as in every other A2UI renderer.
//
// Go's regexp and ECMAScript differ in small ways that change a verdict:
// in ECMAScript `.` stops at CR, U+2028 and U+2029 too, `\s` holds the
// Unicode spaces, `$` matches only at the end of the value, and `\u{...}`
// names a code point. So the package does not hand the pattern to
// regexp as it is. It parses the pattern into a tree, holds the tree to
// A2UI's static safety check, and writes each character set out as
// explicit code point ranges. Only regexp's plain syntax (ranges,
// groups, alternation, repeats and the anchors \A, \z, \b and \B) is
// in what it writes.
//
// Three rules are mosey's, not A2UI's:
//
//   - A lookahead, (?= ) or (?! ), is refused. A2UI allows it. Go's
//     regexp is RE2, which has no lookahead, and mosey adds no regex
//     dependency (AGENTS.md). RE2 runs in time linear in the value, so
//     the safety check only keeps the verdicts of A2UI.
//   - A count over 1000 in {n} or {n,m} is refused: RE2 refuses it.
//   - A pattern that would compile to more than MaxSize instructions is
//     refused, so that no pattern costs much memory or time.
//
// The pattern is hostile: an owner sends it. The parser bounds its input
// (MaxPattern) before it reads it, so its depth too, its counts
// (MaxCount) and the size of what it compiles to (MaxSize), and refuses
// the whole pattern at its first error. A fuzz target holds
// that every accepted pattern compiles with regexp and that the result
// is the same for the same input.
//
// It is in internal/ui, not internal/gui, because ui/a2ui checks a
// literal pattern on the server and on the client (checkCall), and the
// client's evaluator (internal/gui/checks) compiles it.
package a2regex
