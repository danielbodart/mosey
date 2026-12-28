package view

import "strings"

// The rules of a ChoicePicker (§4.1 of plans/base-catalog-and-themes.md):
// pure functions of its node, so that the keys, a click and the driver
// choose in the same way, and the renderer writes only values that the
// picker can make.

// FilterShows says whether the option i of the ChoicePicker n shows with
// the filter text filter: when filter is empty, or when the option's
// label holds it, with case ignored [A2UI's guide: "filter the options
// by checking if the option's label contains the query string,
// case-insensitive"]. Only a filterable picker has a filter.
func FilterShows(n *Node, i int, filter string) bool {
	if filter == "" || !n.Filterable {
		return true
	}
	if i < 0 || i >= len(n.Options) {
		return false
	}
	return strings.Contains(strings.ToLower(n.Options[i].Label), strings.ToLower(filter))
}

// Choose is the list of values that the ChoicePicker n holds after the
// user chooses its option i, from the values that it holds now, now:
//
//   - mutuallyExclusive: the option's value alone. Choosing the chosen
//     option keeps it, as a radio button does.
//   - multipleSelection: the option's value is added at the end, or
//     taken out when it is there.
//
// It keeps only the values of n's options, each once, in their order in
// now, and at most one in a mutually exclusive picker, so the result is
// always one that fieldedit.SetChoices takes. An i that is no option
// changes nothing else.
func Choose(n *Node, now []string, i int) []string {
	if i < 0 || i >= len(n.Options) {
		out := kept(n, now)
		if n.Variant != "multipleSelection" && len(out) > 1 {
			out = out[:1]
		}
		return out
	}
	v := n.Options[i].Value
	if n.Variant != "multipleSelection" {
		return []string{v}
	}
	out := kept(n, now)
	for j, x := range out {
		if x == v {
			return append(out[:j], out[j+1:]...)
		}
	}
	return append(out, v)
}

// kept is now with only the values of n's options, each once.
func kept(n *Node, now []string) []string {
	values := make(map[string]bool, len(n.Options))
	for _, o := range n.Options {
		values[o.Value] = true
	}
	out := make([]string, 0, len(now))
	seen := map[string]bool{}
	for _, x := range now {
		if values[x] && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// OptionValues are the values of n's options, in order: the options that
// fieldedit.SetChoices checks a write against.
func OptionValues(n *Node) []string {
	out := make([]string, len(n.Options))
	for i, o := range n.Options {
		out[i] = o.Value
	}
	return out
}

// ChoiceCursor is the option of the ChoicePicker n that the keys act on
// with the selection's item and the filter: the item when it shows, else
// the first option that shows, or -1 when none shows. Select chooses the
// same one (stopAt.choose).
func ChoiceCursor(n *Node, item int, filter string) int {
	first := -1
	for i := range n.Options {
		if !FilterShows(n, i, filter) {
			continue
		}
		if i == item {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}
