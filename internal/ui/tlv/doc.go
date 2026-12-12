// Package tlv holds the primitives of the UI's binary form on the wire
// (docs/spec/ui.md §4.2): minimal varints, strings, the closed set of
// values, and an element reader that knows the element rule of
// docs/spec/versioning.md §8 (records, a critical length, a tail).
//
// It is only the primitives. The records of a UI diff and the components
// are the model's, in internal/ui/a2ui, and the hop records are in
// internal/ui/hop. Both build on this package, so that every byte from
// the wire goes through one bounded reader. The package imports nothing
// (docs/spec/architecture.md), so that the bounds are checked in one
// small place that a reviewer can read whole.
//
// A UI diff comes from the far side and is hostile (ui.md §4.4). So the
// Reader checks every length and count against the bytes left and its
// bound before it reads, and before the number becomes an int. Every
// varint must be minimal, so that one model has one encoding (ui.md
// §4.2, "Canonical").
//
// The Reader tells two kinds of refusal apart (versioning.md §8.2 rule
// 6). ErrMalformed is a sender's bug: no release can send it, and it
// refuses the whole message. ErrUnknown is a critical field or value of
// a later release: it refuses only the smallest thing that a receiver
// may ignore, for example one surface's record.
package tlv
