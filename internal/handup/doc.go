// Package handup is hand-up (G21 slice 2, docs/spec/jump.md §10–§15):
// `mosey B`, typed in a session on A with an attached client, is the same
// as `mosey -J A B` on that client.
//
// The command on A asks on the session socket, the shell's MOSEY_UI
// (jump.md §11). Each line on it is one JSON object, then LF, at most
// MaxUILine bytes, in A2UI's envelope: a version and one member named for
// the message's type. LineReader reads such lines with that bound, and
// ParseRequest takes one mosey_handup request, checked in full before
// proto acts on any of it. The line parser is its own, over
// encoding/json's tokens, and not json.Unmarshal: Unmarshal takes a
// duplicate member, the last one winning, and an unknown member, both of
// which jump.md §11.2 refuses, since JSON has no critical marking and
// every member of a mosey message is critical.
//
// proto reads these lines inside its sandbox: the spawner only accepts
// each connection and hands it over (server.md §2.13), and parses
// nothing on it.
package handup
