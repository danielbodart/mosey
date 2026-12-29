package view

// The least length of a List (ui.md §7): a List that has rows is never
// laid out shorter than its first rows, the theme's
// control.list.min-rows of them. A Row or a Column keeps that length for
// each child that holds such a List before it gives the others their
// room, as CSS's flex keeps an item's min-height [CSS Flexible Box
// Layout 1, §9.7 "Resolving Flexible Lengths"]. So a List never gets no
// room after its siblings, and what does not fit is cut where the
// surface ends (ui.md §11). Before this, a FileChooser that shared its
// place with two other surfaces drew its List 0 px high: no row showed,
// and no row could be pressed.

// LeastRows is the least length of a List whose first rows have the
// lengths sizes, along its axis: the sum of the first rows of them, or
// of all when it has fewer. A List with no rows, or a count below 1,
// has none.
func LeastRows(sizes []int, rows int) int {
	sum := 0
	for i, s := range sizes {
		if i >= rows {
			break
		}
		sum += max(s, 0)
	}
	return sum
}

// Room is the most length that a child of a Row or a Column with no
// weight gets: what the flex has left, less the least lengths that its
// children still to be drawn keep (reserve), but at least its own least
// length, as far as what is left allows.
func Room(left, reserve, least int) int {
	left = max(left, 0)
	return max(left-max(reserve, 0), min(max(least, 0), left))
}

// Shares divides left among the children of a Row or a Column that have
// a weight, by their weights, as a flex does, and gives each at least
// its least length. A child whose share by weight is less than its
// least gets its least, and the others share what then is left, again by
// their weights, until no share is less than its least [CSS Flexible
// Box Layout 1, §9.7: a min violation freezes the item at its minimum].
// When the least lengths add up to more than left, the children get
// theirs in order while there is room, and the rest get 0. Each share
// ends where the weights so far end, so the shares add up to what is
// shared, with no pixel lost. A weight that is not above 0 gets nothing
// by weight. least may be shorter than weights: the missing ones are 0.
func Shares(left int, weights []float32, least []int) []int {
	left = max(left, 0)
	out := make([]int, len(weights))
	fixed := make([]bool, len(weights))
	leastOf := func(i int) int {
		if i < len(least) {
			return max(least[i], 0)
		}
		return 0
	}
	free := left
	for {
		var total float32
		for i, w := range weights {
			if !fixed[i] && w > 0 {
				total += w
			}
		}
		given, short := 0, false
		var seen float32
		for i, w := range weights {
			if fixed[i] {
				continue
			}
			size := 0
			if total > 0 && w > 0 {
				seen += w
				end := int(float32(free) * seen / total)
				size = max(end-given, 0)
				given = end
			}
			out[i] = size
			if size < leastOf(i) {
				short = true
			}
		}
		if !short {
			return out
		}
		// Each child short of its least keeps its least, as far as the
		// room goes, and the others share the rest.
		for i := range weights {
			if !fixed[i] && out[i] < leastOf(i) {
				fixed[i] = true
				out[i] = min(leastOf(i), free)
				free -= out[i]
			}
		}
	}
}
