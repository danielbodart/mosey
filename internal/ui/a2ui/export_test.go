package a2ui

// WithUnchecked is s with x, and none of With's checks. Only the external
// burst test uses it, to send a surface over MaxSurface when it looks for
// the largest surface that goes in one burst (ui.md §4.3).
func (s *Surfaces) WithUnchecked(x *Surface) *Surfaces {
	n := s.Clone()
	if n.m == nil {
		n.m = map[uint64]*Surface{}
	}
	n.m[x.Seq] = x
	return n
}
