// Package uisock is the session socket's line layer (G20 (5),
// docs/spec/ui.md §5.1–§5.3, jump.md §11): the line reader, the
// envelope and the error line, which hand-up and the UI share.
//
// Each line on the socket is one JSON object, then LF [RFC 8259], at most
// MaxUILine bytes, in A2UI's envelope: a version and exactly one other
// member, named for the message's type. LineReader reads such lines with
// that bound. ParseEnvelope checks a line's framing in full, ui.md §5.3
// step 1: UTF-8, valid JSON, no duplicate member at any depth, and the
// envelope. It gives back the type and the body, and the package that
// owns the type checks the body: internal/handup for mosey_handup, which
// keeps its own smaller bound (MaxHandupLine there), and internal/ui/a2ui
// for A2UI's own messages.
//
// The checks run over encoding/json's tokens, not json.Unmarshal:
// Unmarshal takes a duplicate member, the last one winning, which ui.md
// §5.3 refuses, since JSON has no critical marking (versioning.md §3).
//
// It is a package of its own, and imports nothing of mosey's, so that
// handup and the UI share one framing with no import between them
// (architecture.md). proto reads these lines inside its sandbox; the
// spawner parses nothing on the socket (server.md §2.13).
package uisock
