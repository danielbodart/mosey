package a2ui

import (
	"cmp"
	"slices"
)

// MaxWrites bounds the write counts of one surface (ui.md §4.1, §15):
// 6 [derived in ui.md §15: the most whose longest form, 1,621 B, fits in
// the 1,846 B that MaxSurface leaves free in one burst (ui.md §4.3)].
const MaxWrites = 6

// Write is the number of the owner's last updateDataModel at Path (ui.md
// §4.1, §7). proto numbers the writes of each surface from 1, so a later
// write always has a larger N.
type Write struct {
	Path Pointer
	N    uint64
}

// Writes are a surface's write counts, sorted by the string form of the
// path, at most MaxWrites (ui.md §4.1).
//
// A2UI says that an owner's updateDataModel replaces the value at its
// path, also one that the user edited [A2UI v1.0 §"Two-way binding"].
// The renderer gets states, not messages (ui.md §4.4), so a write of the
// value that is there already changes no data. The counts carry each
// write to the renderer: it drops the user's edit at a path when a write
// at that path or at a parent of it comes after the edit (Since)
// [D: Dan, 2026-12-23].
type Writes []Write

// Last is the number of the surface's last write, or 0 when there was
// none. With keeps the last write's entry, so it is the largest N.
func (w Writes) Last() uint64 {
	var n uint64
	for _, x := range w {
		n = max(n, x.N)
	}
	return n
}

// Equal says whether w and o hold the same counts.
func (w Writes) Equal(o Writes) bool {
	return slices.EqualFunc(w, o, func(a, b Write) bool { return a.N == b.N && slices.Equal(a.Path, b.Path) })
}

// Since says whether a write at p, or at a parent of p, has a number
// larger than since: the owner wrote there after the renderer saw the
// write numbered since. A write at the whole data model is a parent of
// every path.
func (w Writes) Since(p Pointer, since uint64) bool {
	for _, x := range w {
		if x.N > since && under(p, x.Path) {
			return true
		}
	}
	return false
}

// With is w after one more write at p. w does not change.
//
//   - The write replaces the counts at p and below it: the new count at p
//     is larger, so Since gives the same answer for every path below p
//     [D: Claude, 2026-12-23].
//   - A path longer than MaxPath counts at its deepest parent that fits.
//     No message has one, as a message's path is within MaxPath.
//   - A delete (a null at p) is a write like any other. Its count stays
//     while the path is gone, so an edit at p still drops [D: Claude,
//     2026-12-23].
//   - Past MaxWrites, the oldest count that is not the whole data model's
//     goes, and the count of the whole data model becomes at least as large
//     [D: Claude, 2026-12-23]. Since can then give true where no write came,
//     never false where one came: an edit can drop too soon, but an owner's
//     write always wins.
func (w Writes) With(p Pointer) Writes {
	// A path that a record cannot carry counts at the deepest parent that
	// it can (MaxPath, ui.md §4.2): a write at a parent covers it.
	for !pathFits(p) {
		p = p[:len(p)-1]
	}
	n := w.Last() + 1
	out := make(Writes, 0, len(w)+1)
	for _, x := range w {
		if !under(x.Path, p) {
			out = append(out, x)
		}
	}
	out = append(out, Write{Path: slices.Clone(p), N: n})
	for len(out) > MaxWrites {
		old := -1
		for i, x := range out {
			if len(x.Path) > 0 && x.N != n && (old < 0 || x.N < out[old].N) {
				old = i
			}
		}
		gone := out[old]
		out = slices.Delete(out, old, old+1)
		if r := slices.IndexFunc(out, func(x Write) bool { return len(x.Path) == 0 }); r >= 0 {
			out[r].N = max(out[r].N, gone.N)
		} else {
			out = append(out, Write{Path: Pointer{}, N: gone.N})
		}
	}
	slices.SortFunc(out, func(a, b Write) int { return cmp.Compare(a.Path.String(), b.Path.String()) })
	return out
}

// under says whether p is q or a path below q.
func under(p, q Pointer) bool { return len(p) >= len(q) && slices.Equal(p[:len(q)], q) }
