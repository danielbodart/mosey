package view

import "testing"

// fieldList is a Button "top", then a List whose rows are a TextField
// (row 0), a Column of two TextFields (row 1), a DateTimeInput (row 2)
// and a Button (row 3), then a Button "after": the shape of zenity's
// --list --editable with more kinds of field (B35).
func fieldList() *Node {
	return &Node{Type: "Column", ID: "root", Key: 1, Children: []*Node{
		{Type: "Button", ID: "top", Key: 10},
		{Type: "List", ID: "list", Key: 100, Children: []*Node{
			{Type: "TextField", ID: "name", Key: 200},
			{Type: "Column", Key: 201, Children: []*Node{
				{Type: "TextField", ID: "first", Key: 210},
				{Type: "TextField", ID: "second", Key: 211},
			}},
			{Type: "DateTimeInput", ID: "when", Key: 202, HasDate: true},
			{Type: "Button", ID: "go", Key: 203},
		}},
		{Type: "Button", ID: "after", Key: 20},
	}}
}

// press is the selection after the keys ks, one by one, from sel.
func press(parts []Part, sel Selection, ks ...string) Selection {
	for _, k := range ks {
		sel = Select(parts, sel, k, 1).Sel
	}
	return sel
}

func in(k uint64) Selection { return Selection{Key: k, Set: true, Edit: InField} }

func TestAFieldInAListIsARowOfTheList(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if len(parts) != 3 || parts[1].List == nil {
		t.Fatalf("parts %+v", parts)
	}
	var ids []string
	for _, r := range parts[1].Rows {
		ids = append(ids, r.Node.ID)
	}
	if got := ids; len(got) != 5 || got[0] != "name" || got[1] != "first" || got[2] != "second" || got[3] != "when" || got[4] != "go" {
		t.Fatalf("the rows are %v", got)
	}
	if parts[1].Rows[2].Child != 1 {
		t.Errorf("the second field of the Column is in child %d", parts[1].Rows[2].Child)
	}
	// So keepSelection finds a field in a row, and keeps it.
	if _, ri, ok := Find(parts, sel(211)); !ok || ri != 2 {
		t.Errorf("Find gives row %d, %v", ri, ok)
	}
}

func TestUpAndDownMoveBetweenRowsThatHoldFields(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if got := press(parts, sel(200), "ArrowDown", "ArrowDown", "ArrowDown"); got != sel(202) {
		t.Errorf("three Downs from the first row give %+v", got)
	}
	if got := press(parts, sel(202), "ArrowUp"); got != sel(211) {
		t.Errorf("Up from the date gives %+v", got)
	}
	// On its row, the field takes no key: nothing types into it.
	if n := Typing(parts, sel(200)); n != nil {
		t.Errorf("the keys type into %q on its row", n.ID)
	}
	if st := Select(parts, sel(200), "Space", 1); st.Taken {
		t.Errorf("Space on a field's row is taken: %+v", st)
	}
}

func TestTabOrEnterOnAFieldsRowGoesIntoTheField(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	for _, k := range []string{"Tab", "Enter"} {
		st := Select(parts, sel(200), k, 1)
		if !st.Taken || st.Sel != in(200) || st.Press != nil {
			t.Errorf("%s on the row gives %+v", k, st)
		}
		if n := Typing(parts, st.Sel); n == nil || n.ID != "name" {
			t.Errorf("after %s the keys type into %v", k, n)
		}
	}
}

func TestInAFieldEveryKeyIsTheFields(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	for _, k := range []string{"ArrowUp", "ArrowDown", "Home", "End", "PageDown", "Space", "Enter", "a"} {
		if st := Select(parts, in(200), k, 1); st.Taken || st.Sel != in(200) {
			t.Errorf("%s in the field gives %+v; want it to go on to the field", k, st)
		}
	}
}

func TestEscapeOrTabInAFieldComesBackOutToTheRow(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if st := Select(parts, in(200), "Escape", 1); !st.Taken || st.Sel != sel(200) {
		t.Errorf("Escape in the field gives %+v", st)
	}
	out := Select(parts, in(200), "Tab", 1)
	if !out.Taken || out.Sel.Key != 200 || out.Sel.Edit != Left || Typing(parts, out.Sel) != nil {
		t.Fatalf("Tab in the field gives %+v", out)
	}
	// The next Tab leaves the List, so that Tab passes it; Enter goes
	// in again.
	if got := press(parts, out.Sel, "Tab"); got != sel(20) {
		t.Errorf("Tab after Tab came out gives %+v", got)
	}
	if got := press(parts, out.Sel, "Enter"); got != in(200) {
		t.Errorf("Enter after Tab came out gives %+v", got)
	}
	// After Escape, Tab goes in again.
	if got := press(parts, in(200), "Escape", "Tab"); got != in(200) {
		t.Errorf("Tab after Escape gives %+v", got)
	}
	// Up and Down then move between the rows again.
	if got := press(parts, out.Sel, "ArrowDown"); got != sel(210) {
		t.Errorf("Down after Tab came out gives %+v", got)
	}
}

func TestTabOnARowWithNoFieldLeavesTheList(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if got := press(parts, sel(203), "Tab"); got != sel(20) {
		t.Errorf("Tab on the Button's row gives %+v", got)
	}
	if got := press(parts, sel(200), "Shift+Tab"); got != sel(10) {
		t.Errorf("Shift+Tab on a field's row gives %+v", got)
	}
}

func TestTabInARowOfTwoFieldsGoesToTheNextFieldOfTheRow(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if got := press(parts, in(210), "Tab"); got != in(211) {
		t.Errorf("Tab in the first field gives %+v", got)
	}
	if got := press(parts, in(211), "Shift+Tab"); got != in(210) {
		t.Errorf("Shift+Tab in the second field gives %+v", got)
	}
	// Past the last field of the row, Tab comes out to the row, not into
	// the next row's field.
	if got := press(parts, in(211), "Tab"); got.Key != 211 || got.Edit != Left {
		t.Errorf("Tab in the last field gives %+v", got)
	}
	if got := press(parts, in(210), "Shift+Tab"); got.Key != 210 || got.Edit != Left {
		t.Errorf("Shift+Tab in the first field gives %+v", got)
	}
}

func TestADateTimeInputInARowKeepsUpAndDownForItsPartsOnceInside(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	// On the row, Up and Down move between the rows, and Right does not
	// move its cursor.
	if got := press(parts, sel(202), "ArrowDown"); got != sel(203) {
		t.Errorf("Down on the date's row gives %+v", got)
	}
	if st := Select(parts, sel(202), "ArrowRight", 1); st.Taken {
		t.Errorf("Right on the date's row is taken: %+v", st)
	}
	inside := press(parts, sel(202), "Enter")
	if st := Select(parts, inside, "ArrowUp", 1); !st.Taken || st.Spin == nil || st.By != 1 || st.Sel != inside {
		t.Errorf("Up in the date gives %+v", st)
	}
	if st := Select(parts, inside, "ArrowRight", 1); !st.Taken || st.Sel.Item != 1 || st.Sel.Edit != InField {
		t.Errorf("Right in the date gives %+v", st)
	}
	if n := Typing(parts, inside); n == nil || n.ID != "when" {
		t.Errorf("the keys type into %v", n)
	}
}

func TestAClickOnAFieldInARowGoesIntoIt(t *testing.T) {
	parts := Parts(fieldList(), AllShown{})
	if got := Settle(parts, Into(&Node{Key: 211}, 0)); got != in(211) {
		t.Errorf("a click on the field gives %+v", got)
	}
	// Outside a List, a field always takes its keys, so its Edit is
	// OnRow.
	parts = Parts(passphraseTree(), AllShown{})
	f := parts[0].Rows[0].Node
	if got := Settle(parts, Into(f, 0)); got != sel(f.Key) || Typing(parts, got) != f {
		t.Errorf("a click on a field outside a List gives %+v", got)
	}
}

func TestEscapeInAFieldInAModalComesOutAndDoesNotCloseIt(t *testing.T) {
	m := &Node{Type: "Modal", ID: "m", Key: 1, Children: []*Node{
		{Type: "Button", ID: "open", Key: 2},
		{Type: "List", ID: "l", Key: 3, Children: []*Node{{Type: "TextField", ID: "f", Key: 4}}},
	}}
	parts := Parts(m, AllShown{})
	if st := Select(parts, in(4), "Escape", 1); !st.Taken || st.Close != nil || st.Sel != sel(4) {
		t.Errorf("Escape in the field gives %+v", st)
	}
	if st := Select(parts, sel(4), "Escape", 1); st.Close != m {
		t.Errorf("Escape on the row gives %+v; want it to close the Modal", st)
	}
}

func TestAColorPickersHexFieldInAListIsARowThatTheKeysGoInto(t *testing.T) {
	p := &Node{Type: "ColorPicker", ID: "c", Key: 5, Path: []string{"c"}, Value: "#123456"}
	p.Children = colourParts(p)
	root := &Node{Type: "List", ID: "l", Key: 1, Children: []*Node{p}}
	parts := Parts(root, AllShown{})
	if len(parts) != 1 || len(parts[0].Rows) != 4 {
		t.Fatalf("parts %+v", parts)
	}
	hex := parts[0].Rows[3].Node
	if hex.Part != PartHex {
		t.Fatalf("the last row is %+v", hex)
	}
	got := press(parts, sel(parts[0].Rows[0].Node.Key), "ArrowDown", "ArrowDown", "ArrowDown", "Enter")
	if Typing(parts, got) != hex {
		t.Errorf("three Downs and Enter give %+v", got)
	}
	// Tab in the hex field comes out: the sliders are no fields.
	if got := press(parts, got, "Tab"); got.Key != hex.Key || got.Edit != Left {
		t.Errorf("Tab in the hex field gives %+v", got)
	}
}

func TestTheEditsLogName(t *testing.T) {
	for e, want := range map[Edit]string{OnRow: "row", InField: "field", Left: "left"} {
		if e.String() != want {
			t.Errorf("%d is %q", e, e.String())
		}
	}
}
