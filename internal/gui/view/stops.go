package view

// The keyboard selection (ui.md §12) [D: Dan, 2026-12-16, step 26 (8):
// Dan uses no mouse most of the time]. The selection is moseygui's own
// state: which Button of a surface the keys act on. So the catalog and
// the wire do not change. This file holds its rules as pure functions of
// a surface's tree, so that they have plain tests; moseygui keeps the
// selection of each surface and draws it.

// Part is one stop of Tab and Shift+Tab in a surface: a List with its
// Buttons, CheckBoxes, Sliders and ChoicePickers, or one Button,
// TextField, CheckBox, Slider or ChoicePicker outside a List.
type Part struct {
	// List is the List node, or nil for a stop outside a List.
	List *Node
	// Rows are the nodes of the part in the order that they draw: one
	// for a stop outside a List. Each row also says which child of the
	// List holds it, for the scroll (Row.Child).
	Rows []Row
}

// Row is one node that the selection can be on: a Button, a TextField,
// a CheckBox or a Slider. The coming components add their own kinds of stop
// (plans/base-catalog-and-themes.md §4.2), so a row holds a node, not
// only a Button.
type Row struct {
	Node *Node
	// Child is the index of the List's child that holds the node, or 0
	// for a stop outside a List.
	Child int
	// Items are, for a ChoicePicker, the indexes of its options that
	// show (UIState.Shows: its filter), in order.
	Items []int
	// Active is, for a Tabs, its active tab: the first of its children
	// that shows (UIState.Shows), or -1.
	Active int
}

// UIState is the renderer's own state of a surface that changes which of
// its nodes show, such as the active tab of a Tabs or whether a Modal is
// open (plans/base-catalog-and-themes.md §4.2). Parts gives no stop in a
// node that does not show, so the keys never reach a hidden one.
type UIState interface {
	// Shows says whether the child i of n shows, or for a ChoicePicker
	// whether its option i shows (FilterShows with its filter). Of a
	// Tabs, only the child of its active tab shows.
	Shows(n *Node, i int) bool
}

// AllShown is the UIState of a surface whose nodes all show. In a Tabs,
// the first child that shows is the active tab, so AllShown makes the
// first tab active.
type AllShown struct{}

// Shows is always true.
func (AllShown) Shows(*Node, int) bool { return true }

// Parts are the stops of the tree from root, in the order that they draw
// (depth first, as the renderer draws), in the renderer's state ui. A
// List with no Button is no stop. A Button inside a Button's label is no
// stop: the outer Button takes the press, as it takes the pointer's.
func Parts(root *Node, ui UIState) []Part {
	var parts []Part
	var walk func(n *Node)
	walk = func(n *Node) {
		switch n.Type {
		case "Tabs":
			// The strip of a Tabs is a stop, before the content of its
			// active tab, which gives its own stops (§4.2 of
			// plans/base-catalog-and-themes.md).
			parts = append(parts, Part{Rows: []Row{row(n, 0, ui)}})
		case "Button", "TextField", "CheckBox", "Slider", "ChoicePicker":
			// A TextField is a stop of its own, as a Button outside a
			// List: the keys type into it when it is selected (ui.md
			// §12) [D: Claude]. A CheckBox, a Slider and a
			// ChoicePicker are stops (§4.2 of
			// plans/base-catalog-and-themes.md).
			parts = append(parts, Part{Rows: []Row{row(n, 0, ui)}})
			return
		case "List":
			p := Part{List: n}
			for i, c := range n.Children {
				if ui.Shows(n, i) {
					buttons(c, ui, func(b *Node) { p.Rows = append(p.Rows, row(b, i, ui)) })
				}
			}
			if len(p.Rows) > 0 {
				parts = append(parts, p)
			}
			return
		}
		for i, c := range n.Children {
			if ui.Shows(n, i) {
				walk(c)
			}
		}
	}
	if root != nil {
		walk(root)
	}
	return parts
}

// row is the row of the stop n, in the List's child i, with the options
// that show in ui when n is a ChoicePicker.
func row(n *Node, i int, ui UIState) Row {
	r := Row{Node: n, Child: i, Active: -1}
	if n.Type == "Tabs" {
		for j := range n.Children {
			if ui.Shows(n, j) {
				r.Active = j
				break
			}
		}
	}
	if n.Type == "ChoicePicker" {
		for j := range n.Options {
			if ui.Shows(n, j) {
				r.Items = append(r.Items, j)
			}
		}
	}
	return r
}

// buttons calls f for each Button, CheckBox, Slider, ChoicePicker and
// Tabs strip under n that shows in ui, outer ones only, in drawing order. A List inside a List's row adds
// its rows to the outer List's part [D: Claude: one list to move in is
// simpler than a list in a row]. A CheckBox, a Slider or a ChoicePicker
// in a List is a row of it, so that a list of them moves with ArrowUp
// and ArrowDown, as a checklist does [D: Claude, 2026-12-28].
func buttons(n *Node, ui UIState, f func(*Node)) {
	if n.Type == "Button" || n.Type == "CheckBox" || n.Type == "Slider" || n.Type == "ChoicePicker" {
		f(n)
		return
	}
	if n.Type == "Tabs" {
		// The strip is a row, and the rows of its active tab follow it.
		f(n)
	}
	for i, c := range n.Children {
		if ui.Shows(n, i) {
			buttons(c, ui, f)
		}
	}
}

// Selection is the Button that the keys act on: its node key, which stays
// the same from one Build to the next (Node.Key). Set is false when no
// Button is selected. Item is, in a ChoicePicker, the index of the option
// that the keys act on (Row.Items), or FilterItem when the keys type into
// its filter; 0 elsewhere.
type Selection struct {
	Key  uint64
	Set  bool
	Item int
}

// FilterItem is the Item of a Selection whose keys type into the filter
// of a filterable ChoicePicker, not on one of its options. There, Space
// is a character of the filter and Enter goes on to mosey_keys, as in a
// TextField; on an option, Space and Enter choose it. This is the
// editable combobox of WAI-ARIA APG: the keys type into its text box,
// and Down Arrow moves into its list of options [WAI-ARIA APG, Combobox
// pattern, keyboard interaction].
const FilterItem = -1

// On is the selection of the stop n when the keys come to it: in its
// filter for a filterable ChoicePicker, as the APG combobox's text box
// takes the focus first; else on n.
func On(n *Node) Selection {
	sel := Selection{Key: n.Key, Set: true}
	if n.Type == "ChoicePicker" && n.Filterable {
		sel.Item = FilterItem
	}
	return sel
}

// Find is where the selection sel is in parts: the part and the row, or
// false when sel is not set or its node is not there any more.
func Find(parts []Part, sel Selection) (part, row int, ok bool) {
	if !sel.Set {
		return 0, 0, false
	}
	for i, p := range parts {
		for j, r := range p.Rows {
			if r.Node.Key == sel.Key {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

// Initial is the selection of a surface that gets the focus: its first
// TextField, else the first row of its first List. A surface with
// neither starts with none, so Enter goes on to its mosey_keys: on the
// copy question Enter answers Yes, its default [D: Claude, from Dan's
// step 26 (8) "a list that gets the focus selects its first row" and (9)
// "Enter answers Yes"].
func Initial(parts []Part) Selection {
	// A TextField takes the keys first: the passphrase question opens
	// ready to type in (ui.md §7.5) [D: Claude].
	for _, p := range parts {
		if p.List == nil && p.Rows[0].Node.Type == "TextField" {
			return On(p.Rows[0].Node)
		}
	}
	for _, p := range parts {
		if p.List != nil {
			return On(p.Rows[0].Node)
		}
	}
	return Selection{}
}

// Step is what a key does to the selection (Select).
type Step struct {
	// Taken says that the selection takes the key, so it goes no
	// further (ui.md §12: the layout's keys, then the focused widget's,
	// then the surface's mosey_keys).
	Taken bool
	// Sel is the selection after the key.
	Sel Selection
	// Press is the Button that the key presses, or the CheckBox that it
	// toggles, or nil.
	Press *Node
	// Set is the Slider that the key moves to the value To, or nil. To is
	// always in the Slider's range (SliderStep).
	Set *Node
	To  float64
	// Choose is the ChoicePicker whose option Sel.Item the key chooses
	// (view.Choose), or nil.
	Choose *Node
	// Tab is the Tabs whose tab TabTo the key makes active, or nil.
	// TabTo is always the index of one of its children.
	Tab   *Node
	TabTo int
}

// Select is what the key k, a wire name of the key grammar, does to the
// selection sel of a surface with the stops parts. page is how many rows
// of the selected List show, for PageUp and PageDown; less than 1 counts
// as 1. The keys [D: Dan, 2026-12-16, step 26 (8)]:
//
//   - ArrowUp and ArrowDown move the selection in a List; Home and End
//     go to its ends; PageUp and PageDown move it by a page.
//   - Enter and Space press the selected Button, and toggle the
//     selected CheckBox. ArrowLeft, ArrowRight, Shift with them, Home
//     and End move the selected Slider. In a TextField they
//     are not taken: Space is a character of its text, and Enter goes on
//     to the surface's mosey_keys, so a surface that binds Enter submits
//     from the field [D: Dan, 2026-12-20: Enter in a text field does
//     nothing by itself].
//   - Tab and Shift+Tab move to the first row of the next or the
//     previous part, and round again [D: Claude: round, as Tab goes
//     round a dialog].
//
// With no selection, only Tab and Shift+Tab are taken: Tab goes to the
// first part and Shift+Tab to the last. A key that moves in a List and
// meets the List's end is still taken, so that it does nothing, not
// something else [D: Claude]. In a part outside a List, the keys that
// move in a List are not taken.
//
// After Tab and Shift+Tab, the key goes to the table of the selected
// node's kind, then to the List's table when the node is in a List
// (keyTable). A key that neither table has is not taken: it goes on to the
// layout's keys, then to mosey_keys (ui.md §12).
func Select(parts []Part, sel Selection, k string, page int) Step {
	if len(parts) == 0 {
		return Step{Sel: sel}
	}
	at := stopAt{parts: parts, page: max(page, 1), sel: sel}
	var ok bool
	at.part, at.row, ok = Find(parts, sel)
	switch k {
	case "Tab":
		if !ok {
			return at.move(0, 0)
		}
		return at.move((at.part+1)%len(parts), 0)
	case "Shift+Tab":
		if !ok {
			return at.move(len(parts)-1, 0)
		}
		return at.move((at.part+len(parts)-1)%len(parts), 0)
	}
	if !ok {
		return Step{Sel: sel}
	}
	if f, ok := keyTable[parts[at.part].Rows[at.row].Node.Type][k]; ok {
		// A ChoicePicker in a List does not take a key that meets the
		// end of its options: the List's table moves to the next row.
		if st := f(at); st.Taken || parts[at.part].List == nil {
			return st
		}
	}
	if l := parts[at.part].List; l != nil {
		table := keyTable["List"]
		if l.Axis == "horizontal" {
			table = keyTable["List.horizontal"]
		}
		if f, ok := table[k]; ok {
			return f(at)
		}
	}
	return Step{Sel: sel}
}

// stopAt is the selected row, row of the part part of parts, with the
// page of Select, for a key of the key table.
type stopAt struct {
	parts     []Part
	part, row int
	page      int
	sel       Selection
}

// move is the step that selects row r of part p (On).
func (s stopAt) move(p, r int) Step {
	return Step{Taken: true, Sel: On(s.parts[p].Rows[r].Node)}
}

// in moves the selection in its List to row r, held to the List's rows.
func (s stopAt) in(r int) Step {
	return s.move(s.part, min(max(r, 0), len(s.parts[s.part].Rows)-1))
}

// press is the step that presses the selected node, and keeps the
// selection.
func (s stopAt) press() Step {
	n := s.parts[s.part].Rows[s.row].Node
	return Step{Taken: true, Sel: Selection{Key: n.Key, Set: true}, Press: n}
}

// slide is the step that moves the selected Slider k key steps.
func (s stopAt) slide(k int) Step {
	n := s.parts[s.part].Rows[s.row].Node
	return Step{Taken: true, Sel: Selection{Key: n.Key, Set: true}, Set: n, To: SliderStep(n, k)}
}

// slideTo is the step that moves the selected Slider to f of its range.
func (s stopAt) slideTo(f float64) Step {
	n := s.parts[s.part].Rows[s.row].Node
	return Step{Taken: true, Sel: Selection{Key: n.Key, Set: true}, Set: n, To: SliderAt(n, f)}
}

// item is the place in the selected ChoicePicker's shown options
// (Row.Items) of the selection's option, -1 in its filter, or 0 when its
// option does not show.
func (s stopAt) item() int {
	r := s.parts[s.part].Rows[s.row]
	if s.sel.Item == FilterItem && r.Node.Filterable {
		return -1
	}
	for i, x := range r.Items {
		if x == s.sel.Item {
			return i
		}
	}
	return 0
}

// pick moves the selection in the ChoicePicker's shown options to place
// i. Place -1 is the filter of a filterable picker: Up Arrow at the first
// option goes back to it, and Down Arrow in it goes to the first option
// [WAI-ARIA APG, Combobox pattern]. A place before the first or after the
// last is not taken in a List, so the List moves to its next row, and
// does nothing outside one.
func (s stopAt) pick(i int) Step {
	r := s.parts[s.part].Rows[s.row]
	keep := Step{Taken: s.parts[s.part].List == nil, Sel: s.sel}
	if i == -1 && r.Node.Filterable {
		return Step{Taken: true, Sel: On(r.Node)}
	}
	if i < 0 || i >= len(r.Items) {
		return keep
	}
	return Step{Taken: true, Sel: Selection{Key: r.Node.Key, Set: true, Item: r.Items[i]}}
}

// choose is the step that chooses the selected option of the
// ChoicePicker: the first shown one when the selection's does not show.
// With no option shown, the key does nothing. In the filter, the key is
// not taken: Space is a character of the filter, and Enter goes on to
// the surface's mosey_keys, as in a TextField.
func (s stopAt) choose() Step {
	r := s.parts[s.part].Rows[s.row]
	if s.item() < 0 {
		return Step{Sel: s.sel}
	}
	if len(r.Items) == 0 {
		return Step{Taken: true, Sel: s.sel}
	}
	sel := Selection{Key: r.Node.Key, Set: true, Item: r.Items[s.item()]}
	return Step{Taken: true, Sel: sel, Choose: r.Node}
}

// tab is the step that makes the tab at d from the selected Tabs's
// active one active, round from the last to the first and back, or tab
// i when abs is set. With no tab, the key does nothing.
func (s stopAt) tab(d int, abs bool) Step {
	r := s.parts[s.part].Rows[s.row]
	n := len(r.Node.Children)
	if n == 0 {
		return Step{Taken: true, Sel: s.sel}
	}
	to := d
	if !abs {
		to = (max(r.Active, 0) + d%n + n) % n
	}
	return Step{Taken: true, Sel: Selection{Key: r.Node.Key, Set: true}, Tab: r.Node, TabTo: to}
}

// keyTable is what each key does at a stop of each kind, by the kind's
// component type, and at a row of a List, under "List". The real keys
// and the driver's keys take the same path, through Select. A
// TextField's table is empty: its keys type into it (ui.md §12).
var keyTable = map[string]map[string]func(stopAt) Step{
	"Button": {
		"Enter": stopAt.press,
		"Space": stopAt.press,
	},
	"TextField": {},
	// A CheckBox toggles with Space, as a desktop's check box does, and
	// with Enter (§4.1 of plans/base-catalog-and-themes.md).
	"CheckBox": {
		"Enter": stopAt.press,
		"Space": stopAt.press,
	},
	// A Slider moves a step with ArrowLeft and ArrowRight, ShiftSteps
	// steps with Shift, and to its ends with Home and End (§4.1 of
	// plans/base-catalog-and-themes.md). In a List, ArrowUp and ArrowDown
	// still move the selection.
	"Slider": {
		"ArrowLeft":        func(s stopAt) Step { return s.slide(-1) },
		"ArrowRight":       func(s stopAt) Step { return s.slide(1) },
		"Shift+ArrowLeft":  func(s stopAt) Step { return s.slide(-ShiftSteps) },
		"Shift+ArrowRight": func(s stopAt) Step { return s.slide(ShiftSteps) },
		"Home":             func(s stopAt) Step { return s.slideTo(0) },
		"End":              func(s stopAt) Step { return s.slideTo(1) },
	},
	// A ChoicePicker moves through its shown options as a List does,
	// with the arrows of both axes, as its chips wrap, and Space
	// chooses one (§4.1 of plans/base-catalog-and-themes.md). Enter
	// chooses too, as a CheckBox toggles with Space and Enter, and as
	// GTK's check buttons and list rows activate with both. In the
	// filter, neither is taken (choose, FilterItem) [D: Claude,
	// 2026-12-28].
	"ChoicePicker": {
		"ArrowUp":    func(s stopAt) Step { return s.pick(s.item() - 1) },
		"ArrowLeft":  func(s stopAt) Step { return s.pick(s.item() - 1) },
		"ArrowDown":  func(s stopAt) Step { return s.pick(s.item() + 1) },
		"ArrowRight": func(s stopAt) Step { return s.pick(s.item() + 1) },
		"Home":       func(s stopAt) Step { return s.pick(0) },
		"End":        func(s stopAt) Step { return s.pick(len(s.parts[s.part].Rows[s.row].Items) - 1) },
		"Space":      stopAt.choose,
		"Enter":      stopAt.choose,
	},
	// A Tabs strip makes the previous or the next tab active with
	// ArrowLeft and ArrowRight, round at the ends, and the first or the
	// last with Home and End (§4.1 of plans/base-catalog-and-themes.md).
	// The key moves the focus and the active tab together, and the round
	// is as WAI-ARIA APG's Tabs pattern says ("If focus is on the last
	// tab, moves focus to the first tab"; "tabs with automatic
	// activation") [D: Claude, 2026-12-28].
	"Tabs": {
		"ArrowLeft":  func(s stopAt) Step { return s.tab(-1, false) },
		"ArrowRight": func(s stopAt) Step { return s.tab(1, false) },
		"Home":       func(s stopAt) Step { return s.tab(0, true) },
		"End":        func(s stopAt) Step { return s.tab(len(s.parts[s.part].Rows[s.row].Node.Children)-1, true) },
	},
	"List": {
		"ArrowUp":   func(s stopAt) Step { return s.in(s.row - 1) },
		"ArrowDown": func(s stopAt) Step { return s.in(s.row + 1) },
		"Home":      func(s stopAt) Step { return s.in(0) },
		"End":       func(s stopAt) Step { return s.in(len(s.parts[s.part].Rows) - 1) },
		"PageUp":    func(s stopAt) Step { return s.in(s.row - s.page) },
		"PageDown":  func(s stopAt) Step { return s.in(s.row + s.page) },
	},
	// A List whose direction is horizontal moves with Left and Right in
	// place of Up and Down (§4.1 of plans/base-catalog-and-themes.md).
	"List.horizontal": {
		"ArrowLeft":  func(s stopAt) Step { return s.in(s.row - 1) },
		"ArrowRight": func(s stopAt) Step { return s.in(s.row + 1) },
		"Home":       func(s stopAt) Step { return s.in(0) },
		"End":        func(s stopAt) Step { return s.in(len(s.parts[s.part].Rows) - 1) },
		"PageUp":     func(s stopAt) Step { return s.in(s.row - s.page) },
		"PageDown":   func(s stopAt) Step { return s.in(s.row + s.page) },
	},
}
