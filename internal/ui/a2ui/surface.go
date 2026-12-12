package a2ui

import "fmt"

// MaxUIDiff is the largest UI diff the client takes from the server: the
// client's Config.MaxRemoteBytes on the UI channel (ui.md §3.6, §15)
// [derived in ui.md §15: 64 surfaces of one create record each, 64
// deletes and the count, rounded up to 1 MiB + 8 KiB].
const MaxUIDiff = 1_056_768

// Surfaces is the UI state, all the surfaces of a session, which the
// server sends on the UI channel (ui.md §3.1, §4). In slice A it holds no
// surfaces, so every version is equal to every other.
type Surfaces struct{}

// NewSurfaces is the empty UI state, version 0 of both ends (ssp.md
// §1.3).
func NewSurfaces() *Surfaces { return &Surfaces{} }

// Clone is a copy.
func (s *Surfaces) Clone() *Surfaces { return &Surfaces{} }

// Equal says whether two versions hold the same surfaces: always, while
// there are none.
func (s *Surfaces) Equal(other *Surfaces) bool { return true }

// Diff is empty: there is nothing to change.
func (s *Surfaces) Diff(from *Surfaces) []byte { return nil }

// Apply takes the empty diff only. The diff is the peer's and so hostile
// (ssp.State). Until slice B gives the UI state a format, any byte is one
// this build cannot read, so the diff is refused whole.
func (s *Surfaces) Apply(diff []byte) error {
	if len(diff) != 0 {
		return fmt.Errorf("a2ui: a UI diff of %d bytes, but this build's UI state has no surfaces", len(diff))
	}
	return nil
}
