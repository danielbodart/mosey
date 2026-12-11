// Package keygaps records when keys arrive and how many there are, never
// which keys they are. Spike S14 (docs/spec/ui.md §3.9) needs a typist
// model for its netsim case. Dan decided (2026-12-11) that the model comes
// from his own measured key gaps [M], for normal typing and for voice
// dictation, and not from a guess.
//
// The privacy rule is hard. A recording holds only times, byte counts and
// counts by class. It holds no byte or rune that was typed, no key code
// and no hash of a key, so the text cannot be rebuilt from it. Passwords
// pass through the recorder too. So the record line is digits and tabs
// only, and a test and a fuzz target check this.
//
// The package has three parts:
//   - Classifier sorts the bytes of each read into classes. It keeps state
//     across reads, because an escape sequence, a UTF-8 rune or a
//     bracketed paste can be split between two reads.
//   - Recorder writes one line for each read.
//   - Summarize reads recordings back and gives gap and burst statistics.
package keygaps
