package view

import (
	"slices"
	"testing"
)

func picker(variant string, filterable bool, labels ...string) *Node {
	n := &Node{Type: "ChoicePicker", Key: 2, Variant: variant, Filterable: filterable}
	for _, l := range labels {
		n.Options = append(n.Options, Option{Label: l, Value: "v-" + l})
	}
	return n
}

// A mutually exclusive picker holds one value; choosing the chosen one
// keeps it. A multiple one adds or takes out the value, and keeps only
// values of its options, each once [A2UI ChoicePicker.variant].
func TestChoosingFollowsTheVariant(t *testing.T) {
	one := picker("mutuallyExclusive", false, "a", "b")
	for _, c := range []struct {
		now  []string
		i    int
		want []string
	}{{nil, 0, []string{"v-a"}}, {[]string{"v-a"}, 1, []string{"v-b"}}, {[]string{"v-b"}, 1, []string{"v-b"}}} {
		if got := Choose(one, c.now, c.i); !slices.Equal(got, c.want) {
			t.Errorf("one of %v, choose %d = %v, want %v", c.now, c.i, got, c.want)
		}
	}
	many := picker("multipleSelection", false, "a", "b", "c")
	for _, c := range []struct {
		now  []string
		i    int
		want []string
	}{
		{nil, 1, []string{"v-b"}},
		{[]string{"v-b"}, 0, []string{"v-b", "v-a"}},
		{[]string{"v-b", "v-a"}, 1, []string{"v-a"}},
		{[]string{"x", "v-c", "v-c", "v-a"}, 1, []string{"v-c", "v-a", "v-b"}},
		{[]string{"v-a"}, 9, []string{"v-a"}},
	} {
		if got := Choose(many, c.now, c.i); !slices.Equal(got, c.want) {
			t.Errorf("many of %v, choose %d = %v, want %v", c.now, c.i, got, c.want)
		}
	}
}

// The filter shows the options whose label holds it, with case ignored,
// and only in a filterable picker.
func TestTheFilterMatchesLabelsWithCaseIgnored(t *testing.T) {
	n := picker("multipleSelection", true, "Red", "Green", "Blue")
	var shown []int
	for i := range n.Options {
		if FilterShows(n, i, "rE") {
			shown = append(shown, i)
		}
	}
	if !slices.Equal(shown, []int{0, 1}) {
		t.Errorf("the filter rE shows %v", shown)
	}
	if ChoiceCursor(n, 2, "rE") != 0 || ChoiceCursor(n, 1, "rE") != 1 || ChoiceCursor(n, 0, "zz") != -1 {
		t.Error("the cursor does not follow the filter")
	}
	n.Filterable = false
	if !FilterShows(n, 2, "rE") {
		t.Error("a picker that is not filterable hides an option")
	}
}

// filtered shows the options of a ChoicePicker that hold the filter.
type filtered string

func (f filtered) Shows(n *Node, i int) bool {
	return n.Type != "ChoicePicker" || FilterShows(n, i, string(f))
}

// A ChoicePicker is a stop: the arrows move through the options that
// show, and Space and Enter choose one. In a List, a key that meets the
// end of its options moves the List instead.
func TestAChoicePickersKeysMoveThroughItsShownOptions(t *testing.T) {
	n := picker("multipleSelection", false, "Red", "Green", "Blue")
	parts := Parts(&Node{Type: "Column", Key: 1, Children: []*Node{n}}, filtered("e"))
	if !slices.Equal(parts[0].Rows[0].Items, []int{0, 1, 2}) {
		t.Fatalf("items %v", parts[0].Rows[0].Items)
	}
	at := Selection{Key: 2, Set: true}
	st := Select(parts, at, "ArrowDown", 1)
	if !st.Taken || st.Sel.Item != 1 || st.Choose != nil {
		t.Errorf("ArrowDown: %+v", st)
	}
	if st := Select(parts, at, "ArrowUp", 1); !st.Taken || st.Sel != at {
		t.Errorf("ArrowUp at the first option outside a List: %+v", st)
	}
	for _, k := range []string{"Space", "Enter"} {
		if st := Select(parts, Selection{Key: 2, Set: true, Item: 2}, k, 1); st.Choose != n || st.Sel.Item != 2 {
			t.Errorf("%s: %+v", k, st)
		}
	}
	if st := Select(parts, at, "End", 1); st.Sel.Item != 2 {
		t.Errorf("End: %+v", st)
	}

	b := &Node{Type: "Button", Key: 3}
	l := &Node{Type: "List", Key: 4, Children: []*Node{n, b}}
	parts = Parts(&Node{Type: "Column", Key: 1, Children: []*Node{l}}, AllShown{})
	if st := Select(parts, Selection{Key: 2, Set: true, Item: 2}, "ArrowDown", 1); !st.Taken || st.Sel.Key != 3 {
		t.Errorf("ArrowDown at the last option in a List: %+v", st)
	}
}

// The keys come to a filterable ChoicePicker in its filter, as to the
// text box of an editable combobox [WAI-ARIA APG]. There Space and Enter
// are not taken, so Space types a space into the filter and Enter goes
// on to mosey_keys. Down Arrow goes to the first shown option, where
// Space and Enter choose, and Up Arrow at that option goes back.
func TestAFilterablePickerTakesSpaceAsTextOnlyInItsFilter(t *testing.T) {
	n := picker("multipleSelection", true, "Red", "Green", "Blue")
	parts := Parts(&Node{Type: "Column", Key: 1, Children: []*Node{n}}, filtered("bl"))
	in := Select(parts, Selection{}, "Tab", 1)
	if !in.Taken || in.Sel != (Selection{Key: 2, Set: true, Item: FilterItem}) {
		t.Fatalf("Tab: %+v", in)
	}
	for _, k := range []string{"Space", "Enter"} {
		if st := Select(parts, in.Sel, k, 1); st.Taken || st.Choose != nil || st.Sel != in.Sel {
			t.Errorf("%s in the filter: %+v", k, st)
		}
	}
	down := Select(parts, in.Sel, "ArrowDown", 1)
	if !down.Taken || down.Sel.Item != 2 {
		t.Fatalf("ArrowDown in the filter: %+v", down)
	}
	for _, k := range []string{"Space", "Enter"} {
		if st := Select(parts, down.Sel, k, 1); st.Choose != n || st.Sel.Item != 2 {
			t.Errorf("%s on the option: %+v", k, st)
		}
	}
	if st := Select(parts, down.Sel, "ArrowUp", 1); !st.Taken || st.Sel != in.Sel {
		t.Errorf("ArrowUp at the first option: %+v", st)
	}
	if st := Select(parts, in.Sel, "ArrowUp", 1); !st.Taken || st.Sel != in.Sel {
		t.Errorf("ArrowUp in the filter outside a List: %+v", st)
	}
	if st := Select(parts, in.Sel, "End", 1); st.Sel.Item != 2 {
		t.Errorf("End in the filter: %+v", st)
	}
}
