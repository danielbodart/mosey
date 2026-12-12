package a2ui

import "fmt"

// Events is the UI event stream, which the client sends on the UI channel
// (ui.md §3.1, §6). In slice A it holds no events, so every version is
// equal to every other.
type Events struct{}

// NewEvents is the empty UI event stream, version 0 of both ends (ssp.md
// §1.3).
func NewEvents() *Events { return &Events{} }

// Clone is a copy.
func (e *Events) Clone() *Events { return &Events{} }

// Equal says whether two versions hold the same events: always, while
// there are none.
func (e *Events) Equal(other *Events) bool { return true }

// Diff is empty: there is nothing to send.
func (e *Events) Diff(from *Events) []byte { return nil }

// Apply takes the empty diff only. The diff is the peer's and so hostile
// (ssp.State). Until slice B gives the stream its events (ui.md §6), any
// byte is one this build cannot read, so the diff is refused whole.
func (e *Events) Apply(diff []byte) error {
	if len(diff) != 0 {
		return fmt.Errorf("a2ui: a UI event diff of %d bytes, but this build's UI event stream has no events", len(diff))
	}
	return nil
}
