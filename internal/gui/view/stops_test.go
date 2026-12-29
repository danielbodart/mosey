package view

import "testing"

// sessionsTree is the shape of a sessions list (ui.md §7.1): a Button
// "new", then a List of rows, each a Button with a label.
func sessionsTree(rows int) *Node {
	list := &Node{Type: "List", ID: "list", Key: 100}
	for i := range rows {
		list.Children = append(list.Children, &Node{Type: "Button", ID: "row", Key: uint64(200 + i),
			Children: []*Node{{Type: "Text", Key: uint64(300 + i)}}})
	}
	return &Node{Type: "Column", ID: "root", Key: 1, Children: []*Node{
		{Type: "Button", ID: "new", Key: 10, Children: []*Node{{Type: "Text", Key: 11}}},
		list,
	}}
}

// questionTree is the shape of the copy question (ui.md §7.4): a Text,
// then a Row of No and Yes.
func questionTree() *Node {
	return &Node{Type: "Column", ID: "root", Key: 1, Children: []*Node{
		{Type: "Text", Key: 2},
		{Type: "Row", Key: 3, Children: []*Node{
			{Type: "Button", ID: "no", Key: 4},
			{Type: "Button", ID: "yes", Key: 5},
		}},
	}}
}

func sel(k uint64) Selection { return Selection{Key: k, Set: true} }

func TestThePartsAreEachListAndEachButtonOutsideAListInDrawingOrder(t *testing.T) {
	parts := Parts(sessionsTree(3), AllShown{})
	if len(parts) != 2 || parts[0].List != nil || parts[0].Rows[0].Node.ID != "new" {
		t.Fatalf("parts %+v", parts)
	}
	if parts[1].List == nil || len(parts[1].Rows) != 3 || parts[1].Rows[2].Child != 2 {
		t.Fatalf("the list's part %+v", parts[1])
	}
	// An empty List is no stop.
	if parts := Parts(sessionsTree(0), AllShown{}); len(parts) != 1 {
		t.Fatalf("an empty list is a stop: %+v", parts)
	}
	if Parts(nil, AllShown{}) != nil {
		t.Fatal("no tree has parts")
	}
}

func TestAButtonInsideAButtonsLabelIsNoStop(t *testing.T) {
	root := &Node{Type: "Button", Key: 1, Children: []*Node{{Type: "Button", Key: 2}}}
	if parts := Parts(root, AllShown{}); len(parts) != 1 || parts[0].Rows[0].Node.Key != 1 {
		t.Fatalf("parts %+v", parts)
	}
}

// Step 26 (8): a list that gets the focus selects its first row.
func TestASurfaceWithAListStartsOnTheListsFirstRow(t *testing.T) {
	if got := Initial(Parts(sessionsTree(3), AllShown{})); got != sel(200) {
		t.Errorf("the start is %+v; want the first row", got)
	}
}

// With no List there is no start, so Enter goes on to mosey_keys: the
// copy question's Enter answers Yes (step 26 (9)).
func TestASurfaceWithNoListStartsWithNoSelectionAndLetsEnterThrough(t *testing.T) {
	parts := Parts(questionTree(), AllShown{})
	if got := Initial(parts); got.Set {
		t.Fatalf("the start is %+v; want none", got)
	}
	if s := Select(parts, Selection{}, "Enter", 1); s.Taken || s.Press != nil {
		t.Errorf("Enter with no selection is taken: %+v", s)
	}
	for _, k := range []string{"ArrowDown", "Home", "End", "PageDown", "Space"} {
		if s := Select(parts, Selection{}, k, 1); s.Taken {
			t.Errorf("%s with no selection is taken", k)
		}
	}
}

func TestTheArrowsHomeEndAndThePageKeysMoveInAList(t *testing.T) {
	parts := Parts(sessionsTree(10), AllShown{})
	for _, c := range []struct {
		from uint64
		k    string
		want uint64
	}{
		{200, "ArrowDown", 201},
		{201, "ArrowUp", 200},
		{200, "ArrowUp", 200}, // the top is an end, and the key is still taken
		{209, "ArrowDown", 209},
		{204, "Home", 200},
		{204, "End", 209},
		{201, "PageDown", 205},
		{208, "PageDown", 209},
		{206, "PageUp", 202},
		{202, "PageUp", 200},
	} {
		s := Select(parts, sel(c.from), c.k, 4)
		if !s.Taken || s.Sel != sel(c.want) || s.Press != nil {
			t.Errorf("%s from %d gives %+v; want %d", c.k, c.from, s, c.want)
		}
	}
	// A page of less than one row moves one row.
	if s := Select(parts, sel(200), "PageDown", 0); s.Sel != sel(201) {
		t.Errorf("PageDown with no page gives %+v", s)
	}
}

func TestEnterAndSpacePressTheSelectedButton(t *testing.T) {
	parts := Parts(sessionsTree(3), AllShown{})
	for _, k := range []string{"Enter", "Space"} {
		s := Select(parts, sel(201), k, 1)
		if !s.Taken || s.Press == nil || s.Press.Key != 201 || s.Sel != sel(201) {
			t.Errorf("%s gives %+v", k, s)
		}
	}
}

func TestTabAndShiftTabGoRoundThePartsToEachFirstRow(t *testing.T) {
	parts := Parts(sessionsTree(3), AllShown{})
	if s := Select(parts, sel(202), "Tab", 1); s.Sel != sel(10) {
		t.Errorf("Tab from the list gives %+v; want New session, round again", s)
	}
	if s := Select(parts, sel(10), "Tab", 1); s.Sel != sel(200) {
		t.Errorf("Tab to the list gives %+v; want its first row", s)
	}
	if s := Select(parts, sel(10), "Shift+Tab", 1); s.Sel != sel(200) {
		t.Errorf("Shift+Tab from New session gives %+v", s)
	}
	q := Parts(questionTree(), AllShown{})
	if s := Select(q, Selection{}, "Tab", 1); s.Sel != sel(4) {
		t.Errorf("Tab with no selection gives %+v; want the first part", s)
	}
	if s := Select(q, Selection{}, "Shift+Tab", 1); s.Sel != sel(5) {
		t.Errorf("Shift+Tab with no selection gives %+v; want the last part", s)
	}
}

func TestTheListKeysAreNotTakenOutsideAList(t *testing.T) {
	q := Parts(questionTree(), AllShown{})
	for _, k := range []string{"ArrowUp", "ArrowDown", "Home", "End", "PageUp", "PageDown"} {
		if s := Select(q, sel(4), k, 1); s.Taken {
			t.Errorf("%s on a Button outside a list is taken", k)
		}
	}
}

func TestOtherKeysAreNotTaken(t *testing.T) {
	parts := Parts(sessionsTree(3), AllShown{})
	for _, k := range []string{"Escape", "Ctrl+R", "A", "", "Shift+ArrowDown", "Ctrl+Tab"} {
		if s := Select(parts, sel(200), k, 1); s.Taken || s.Sel != sel(200) {
			t.Errorf("%q is taken: %+v", k, s)
		}
	}
}

// A selection whose Button went is none: only Tab and Shift+Tab act.
func TestASelectionWhoseButtonWentIsNone(t *testing.T) {
	parts := Parts(sessionsTree(3), AllShown{})
	if _, _, ok := Find(parts, sel(999)); ok {
		t.Fatal("a Button that is not there was found")
	}
	if s := Select(parts, sel(999), "Enter", 1); s.Taken {
		t.Errorf("Enter on a gone Button is taken: %+v", s)
	}
	if s := Select(nil, sel(1), "Tab", 1); s.Taken {
		t.Errorf("Tab with no parts is taken: %+v", s)
	}
}

// passphraseTree is the shape of the passphrase question (ui.md §7.5): a
// Text, a TextField, then a Row of Cancel and OK.
func passphraseTree() *Node {
	return &Node{Type: "Column", ID: "root", Key: 1, Children: []*Node{
		{Type: "Text", Key: 2},
		{Type: "TextField", ID: "field", Key: 3},
		{Type: "Row", Key: 4, Children: []*Node{
			{Type: "Button", ID: "cancel", Key: 5},
			{Type: "Button", ID: "ok", Key: 7},
		}},
	}}
}

func TestASurfaceWithATextFieldStartsInTheField(t *testing.T) {
	parts := Parts(passphraseTree(), AllShown{})
	if len(parts) != 3 {
		t.Fatalf("parts %+v", parts)
	}
	if got := Initial(parts); got != sel(3) {
		t.Errorf("the start is %+v; want the field", got)
	}
}

// Space in a TextField is a character, and Enter does nothing by itself:
// neither is taken, so Enter goes on to the surface's mosey_keys (ui.md
// §12) [D: Dan, 2026-12-20]. Tab goes on to the Buttons, and Enter and
// Space press a Button.
func TestEnterAndSpaceInATextFieldGoOnAndPressAButton(t *testing.T) {
	parts := Parts(passphraseTree(), AllShown{})
	for _, k := range []string{"Space", "Enter"} {
		if s := Select(parts, sel(3), k, 1); s.Taken || s.Press != nil || s.Sel != sel(3) {
			t.Errorf("%s in the field: %+v", k, s)
		}
	}
	if s := Select(parts, sel(3), "Tab", 1); s.Sel != sel(5) {
		t.Errorf("Tab from the field: %+v", s)
	}
	if s := Select(parts, sel(7), "Shift+Tab", 1); s.Sel != sel(5) {
		t.Errorf("Shift+Tab from OK: %+v", s)
	}
	for _, k := range []string{"Space", "Enter"} {
		if s := Select(parts, sel(7), k, 1); !s.Taken || s.Press == nil || s.Press.ID != "ok" {
			t.Errorf("%s on OK: %+v", k, s)
		}
	}
}

// In a longText field the selection takes neither Enter nor Ctrl+Enter,
// so that the field takes Enter as a line end and Ctrl+Enter goes on to
// mosey_keys (§4.1 of docs/plans/base-catalog-and-themes.md); Tab still
// moves to the next stop.
func TestEnterAndCtrlEnterInALongTextFieldGoOnAndTabMoves(t *testing.T) {
	tree := passphraseTree()
	tree.Children[1].Variant = "longText"
	parts := Parts(tree, AllShown{})
	for _, k := range []string{"Enter", "Ctrl+Enter", "Space"} {
		if s := Select(parts, sel(3), k, 1); s.Taken || s.Press != nil || s.Sel != sel(3) {
			t.Errorf("%s in the field: %+v", k, s)
		}
	}
	if s := Select(parts, sel(3), "Tab", 1); !s.Taken || s.Sel != sel(5) {
		t.Errorf("Tab from the field: %+v", s)
	}
}

// hide is a UIState that hides the children of one node.
type hide struct{ key uint64 }

func (h hide) Shows(n *Node, _ int) bool { return n.Key != h.key }

// A node that the renderer's state hides, such as an inactive tab's,
// gives no stop, so no key reaches it (plans/base-catalog-and-themes.md
// §4.2).
func TestAHiddenNodeGivesNoStop(t *testing.T) {
	if parts := Parts(sessionsTree(3), hide{key: 100}); len(parts) != 1 || parts[0].Rows[0].Node.ID != "new" {
		t.Errorf("the hidden List's rows are stops: %+v", parts)
	}
	if parts := Parts(sessionsTree(3), hide{key: 1}); parts != nil {
		t.Errorf("a hidden root gives stops: %+v", parts)
	}
	// A row of a List that is hidden inside the row.
	tree := sessionsTree(2)
	tree.Children[1].Children[1] = &Node{Type: "Row", Key: 400, Children: []*Node{{Type: "Button", Key: 401}}}
	if parts := Parts(tree, hide{key: 400}); len(parts) != 2 || len(parts[1].Rows) != 1 {
		t.Errorf("a Button in a hidden part of a row is a stop: %+v", parts)
	}
}

// Each kind of stop has its own key table, and a List's keys come after
// the row's: Enter presses a Button in a List, and ArrowDown moves past
// it.
func TestEachKindOfStopHasItsOwnKeys(t *testing.T) {
	for kind, want := range map[string][]string{
		"Button":          {"Enter", "Space"},
		"TextField":       nil,
		"List":            {"ArrowUp", "ArrowDown", "Home", "End", "PageUp", "PageDown"},
		"List.horizontal": {"ArrowLeft", "ArrowRight", "Home", "End", "PageUp", "PageDown"},
	} {
		if len(keyTable[kind]) != len(want) {
			t.Errorf("%s has %d keys, want %v", kind, len(keyTable[kind]), want)
		}
		for _, k := range want {
			if keyTable[kind][k] == nil {
				t.Errorf("%s has no %s", kind, k)
			}
		}
	}
	parts := Parts(sessionsTree(3), AllShown{})
	if st := Select(parts, sel(200), "Enter", 1); st.Press == nil || st.Press.Key != 200 {
		t.Errorf("Enter on a row is %+v", st)
	}
	if st := Select(parts, sel(200), "ArrowDown", 1); st.Sel != sel(201) || st.Press != nil {
		t.Errorf("ArrowDown on a row is %+v", st)
	}
}

// A horizontal List moves with Left and Right, not Up and Down (§4.1 of
// docs/plans/base-catalog-and-themes.md).
func TestAHorizontalListMovesWithLeftAndRight(t *testing.T) {
	root := sessionsTree(3)
	root.Children[1].Axis = "horizontal"
	parts := Parts(root, AllShown{})
	for _, c := range []struct {
		k     string
		taken bool
		want  uint64
	}{
		{"ArrowRight", true, 202},
		{"ArrowLeft", true, 200},
		{"ArrowDown", false, 201},
		{"ArrowUp", false, 201},
	} {
		s := Select(parts, sel(201), c.k, 1)
		if s.Taken != c.taken || s.Sel != sel(c.want) {
			t.Errorf("%s gives %+v", c.k, s)
		}
	}
}

// A CheckBox is a stop of its own outside a List, and a row of a List in
// it, as a checklist moves (§4.2 of plans/base-catalog-and-themes.md).
// Enter and Space toggle it; the arrows move in its List, and are not
// taken outside one.
func TestACheckBoxIsAStopThatEnterAndSpaceToggle(t *testing.T) {
	list := &Node{Type: "List", Key: 100, Children: []*Node{
		{Type: "CheckBox", ID: "a", Key: 101}, {Type: "Row", Key: 102, Children: []*Node{{Type: "CheckBox", ID: "b", Key: 103}}}}}
	root := &Node{Type: "Column", Key: 1, Children: []*Node{{Type: "CheckBox", ID: "agree", Key: 2}, list}}
	parts := Parts(root, AllShown{})
	if len(parts) != 2 || parts[0].List != nil || parts[0].Rows[0].Node.Key != 2 || len(parts[1].Rows) != 2 || parts[1].Rows[1].Child != 1 {
		t.Fatalf("parts %+v", parts)
	}
	for _, k := range []string{"Enter", "Space"} {
		if st := Select(parts, sel(2), k, 1); !st.Taken || st.Press == nil || st.Press.Key != 2 || st.Sel != sel(2) {
			t.Errorf("%s on a CheckBox: %+v", k, st)
		}
		if st := Select(parts, sel(103), k, 1); !st.Taken || st.Press == nil || st.Press.Key != 103 {
			t.Errorf("%s on a CheckBox in a List: %+v", k, st)
		}
	}
	if st := Select(parts, sel(101), "ArrowDown", 1); !st.Taken || st.Sel != sel(103) || st.Press != nil {
		t.Errorf("ArrowDown in a list of CheckBoxes: %+v", st)
	}
	if st := Select(parts, sel(2), "ArrowDown", 1); st.Taken {
		t.Errorf("ArrowDown on a CheckBox outside a List is taken: %+v", st)
	}
	if got := Initial(parts); got != sel(101) {
		t.Errorf("the start is %+v; want the List's first row", got)
	}
}
