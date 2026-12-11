// Package layers is spike S14's toy of the `layers` container of
// docs/spec/ui.md §3: a terminal sub-state, the real screen.Grid, and a
// `ui` sub-state, with the fit and the hold of §3.5.
//
// The `ui` sub-state is a toy, not the a2ui model of §4: a map from a
// surface id to an opaque byte slice. A surface change is the whole new
// slice, so the size of each change is exact and is what the workload
// says. That is all the spike needs: the fit sees only sizes and order.
//
// The diff is §3.2's frame (a count, then a length, an id and a sub-diff
// for each sub-state that changed). The `ui` sub-diff is the spike's own:
// a count, then an id, a length and the bytes for each changed surface.
//
// A State with no terminal is valid (§3.7). Design 3 of S14, the UI on
// its own SSP instance, uses one with no fit.
package layers
