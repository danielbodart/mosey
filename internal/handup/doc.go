// Package handup is hand-up (G21 slice 2, docs/spec/jump.md §10–§15):
// `mosey B`, typed in a session on A with an attached client, is the same
// as `mosey -J A B` on that client.
//
// The command on A asks on the session socket, the shell's MOSEY_UI
// (jump.md §11). Each line on it is one JSON object, then LF, at most
// MaxUILine bytes, in A2UI's envelope: a version and one member named for
// the message's type. LineReader reads such lines with that bound, and
// ParseLine takes one mosey_handup request, checked in full before
// proto acts on any of it. The line parser is its own, over
// encoding/json's tokens, and not json.Unmarshal: Unmarshal takes a
// duplicate member, the last one winning, and an unknown member, both of
// which jump.md §11.2 refuses, since JSON has no critical marking and
// every member of a mosey message is critical.
//
// On A, Ask sends the request and waits for proto's answer lines, which
// ParseAnswer checks with the same envelope (jump.md §12.1). The command
// exits with B's status, says gone, or runs nested with a reason for the
// debug log and nothing on stderr (§15).
//
// proto asks the attached client on a handup stream (jump.md §13): binary
// messages of a type, a u16 length and a value, at most MaxHandupMessage.
// ReadMessage bounds the length before it reads the value, ParseMessage
// checks one message, and ParseRequest a REQUEST's elements, each in full
// before anything acts on it. The reason a client gives for nest is an
// open set: one this build does not know reaches the command as
// reason-N, so a later client's reason still reaches the debug log.
//
// proto reads these lines inside its sandbox: the spawner only accepts
// each connection and hands it over (server.md §2.13), and parses
// nothing on it.
package handup
