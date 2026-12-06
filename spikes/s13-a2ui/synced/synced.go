// Package synced is spike S13's panel state as an SSP object: the set of
// surfaces a program on the far side shows, kept in step by the State
// Synchronization Protocol as the screen is, not sent as RPC calls.
//
// The diff from one state to another is a batch of A2UI messages
// (a2ui.Surfaces.Messages) in the TLV form. SSP sends the diff from the
// newest state the peer has acknowledged, so a lost diff is never
// resent: the next one starts from an older base and covers it. A2UI's
// own transport contract asks for reliable, in-order delivery of every
// message (v1.0, "The transport contract"); here only the newest state
// has to arrive.
package synced

import (
	"fmt"

	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/tlv"
)

// Panels is the synced object.
type Panels struct{ S *a2ui.Surfaces }

var _ ssp.State[*Panels] = (*Panels)(nil)

// New is an empty set of panels.
func New() *Panels { return &Panels{a2ui.NewSurfaces()} }

func (p *Panels) Clone() *Panels                       { return &Panels{p.S.Clone()} }
func (p *Panels) Equal(o *Panels) bool                 { return p.S.Equal(o.S) }
func (p *Panels) Diff(from *Panels) []byte             { return tlv.Encode(p.S.Messages(from.S)) }
func (p *Panels) Messages(from *Panels) []a2ui.Message { return p.S.Messages(from.S) }

// Apply applies a peer's diff. It is all or nothing (a2ui ApplyAll), so
// a hostile diff leaves the panels as they were.
func (p *Panels) Apply(diff []byte) error {
	ms, _, err := tlv.Decode(diff)
	if err != nil {
		return fmt.Errorf("decoding a panel diff: %w", err)
	}
	if err := p.S.ApplyAll(ms); err != nil {
		return fmt.Errorf("applying a panel diff: %w", err)
	}
	return nil
}
