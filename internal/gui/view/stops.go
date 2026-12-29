package view

// The keyboard selection (ui.md §12) [D: Dan, 2026-12-16, step 26 (8):
// Dan uses no mouse most of the time]. The selection is moseygui's own
// state: which Button of a surface the keys act on. So the catalog and
// the wire do not change. This file holds its rules as pure functions of
// a surface's tree, so that they have plain tests; moseygui keeps the
// selection of each surface and draws it.

// Part is one stop of Tab and Shift+Tab in a surface: a List with its
// Buttons, CheckBoxes, Sliders, ChoicePickers and fields, or one
// Button, TextField, CheckBox, Slider or ChoicePicker outside a List.
type Part struct {
	// List is the List node, or nil for a stop outside a List.
	List *Node
	// Rows are the nodes of the part in the order that they draw: one
	// for a stop outside a List. Each row also says which child of the
	// List holds it, for the scroll (Row.Child).
	Rows []Row
	// Modal is the open Modal that holds the part, or nil. While a Modal
	// is open, Parts gives only its stops, and every part has it: Tab
	// stays inside it (§4.1 of plans/base-catalog-and-themes.md).
	Modal *Node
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
	// Opens is the Modal that a press of the row opens, or nil: the
	// innermost Modal whose trigger holds the node, or the node itself
	// when it is a Modal whose trigger holds no stop [A2UI's guide, Modal:
	// "The modal logic intercepts interactions (taps/clicks) on the
	// trigger"].
	Opens *Node
}

// UIState is the renderer's own state of a surface that changes which of
// its nodes show, such as the active tab of a Tabs or whether a Modal is
// open (plans/base-catalog-and-themes.md §4.2). Parts gives no stop in a
// node that does not show, so the keys never reach a hidden one.
type UIState interface {
	// Shows says whether the child i of n shows, or for a ChoicePicker
	// whether its option i shows (FilterShows with its filter). Of a
	// Tabs, only the child of its active tab shows. Of a Modal, the
	// trigger (child 0) always shows, and the content (child 1) only
	// while the Modal is open.
	Shows(n *Node, i int) bool
}

// AllShown is the UIState of a surface whose nodes all show. In a Tabs,
// the first child that shows is the active tab, so AllShown makes the
// first tab active; every Modal is open, so the first one holds the
// stops (OpenModal).
type AllShown struct{}

// Shows is always true.
func (AllShown) Shows(*Node, int) bool { return true }

// Parts are the stops of the tree from root, in the order that they draw
// (depth first, as the renderer draws), in the renderer's state ui. A
// List with no Button is no stop. A Button inside a Button's label is no
// stop: the outer Button takes the press, as it takes the pointer's.
//
// While a Modal is open (OpenModal), its stops are the only ones: its
// close button first, then the stops of its content, each part with the
// Modal. So Tab stays inside it, and nothing under its scrim takes a key
// (§4.1 of plans/base-catalog-and-themes.md) [A2UI's renderers: the
// dialog "keeps focus inside the modal", and its close button comes
// first].
func Parts(root *Node, ui UIState) []Part {
	if root == nil {
		return nil
	}
	m := OpenModal(root, ui)
	if m == nil {
		return stops(root, ui)
	}
	parts := append([]Part{{Rows: []Row{{Node: m, Active: -1}}}}, stops(m.Children[1], ui)...)
	for i := range parts {
		parts[i].Modal = m
	}
	return parts
}

// IsOpen says whether the Modal n is open in ui: it has its content, and
// the content shows.
func IsOpen(n *Node, ui UIState) bool {
	return n.Type == "Modal" && len(n.Children) == 2 && ui.Shows(n, 1)
}

// OpenModal is the open Modal that holds the keys in the tree from root,
// in ui, or nil: the first open one in drawing order, or, inside its
// content, the first open one there, and so on down. The renderer opens
// a Modal only from a trigger that the keys or the pointer reach, so
// there is one open Modal at each level.
func OpenModal(root *Node, ui UIState) *Node {
	var found *Node
	var walk func(n *Node) bool
	walk = func(n *Node) bool {
		if IsOpen(n, ui) {
			found = n
			walk(n.Children[1])
			return true
		}
		for i, c := range n.Children {
			if (n.Type != "Modal" || i == 0) && ui.Shows(n, i) && walk(c) {
				return true
			}
		}
		return false
	}
	if root != nil {
		walk(root)
	}
	return found
}

// stops are the parts of the tree from root, in ui, with no Modal open
// in it.
func stops(root *Node, ui UIState) []Part {
	var parts []Part
	// opens is the innermost Modal whose trigger holds n, or nil.
	var walk func(n, opens *Node)
	walk = func(n, opens *Node) {
		switch n.Type {
		case "Tabs":
			// The strip of a Tabs is a stop, before the content of its
			// active tab, which gives its own stops (§4.2 of
			// plans/base-catalog-and-themes.md).
			parts = append(parts, Part{Rows: []Row{row(n, 0, ui, opens)}})
		case "Button", "TextField", "CheckBox", "Slider", "ChoicePicker", "DateTimeInput":
			// A TextField is a stop of its own, as a Button outside a
			// List: the keys type into it when it is selected (ui.md
			// §12) [D: Claude]. A CheckBox, a Slider, a ChoicePicker
			// and a DateTimeInput are stops (§4.2 of
			// plans/base-catalog-and-themes.md). In a List, a field is
			// a row (buttons, B35).
			parts = append(parts, Part{Rows: []Row{row(n, 0, ui, opens)}})
			return
		case "Modal":
			// A closed Modal gives the stops of its trigger, which open
			// it. A trigger with no stop, such as a Text, makes the
			// Modal itself a stop, so that the keys can open it too [D:
			// Claude, 2026-12-29: A2UI lets any component be the
			// trigger]. Its content gives no stop here: while it is
			// open, Parts gives only the content's.
			if len(n.Children) == 0 {
				return
			}
			before := len(parts)
			walk(n.Children[0], n)
			if len(parts) == before {
				parts = append(parts, Part{Rows: []Row{row(n, 0, ui, n)}})
			}
			return
		case "List":
			p := Part{List: n}
			for i, c := range n.Children {
				if ui.Shows(n, i) {
					buttons(c, ui, opens, func(b, o *Node) { p.Rows = append(p.Rows, row(b, i, ui, o)) })
				}
			}
			if len(p.Rows) > 0 {
				parts = append(parts, p)
			}
			return
		}
		for i, c := range n.Children {
			if ui.Shows(n, i) {
				walk(c, opens)
			}
		}
	}
	walk(root, nil)
	return parts
}

// row is the row of the stop n, in the List's child i, with the options
// that show in ui when n is a ChoicePicker, and the Modal that a press of
// it opens.
func row(n *Node, i int, ui UIState, opens *Node) Row {
	r := Row{Node: n, Child: i, Active: -1, Opens: opens}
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

// buttons calls f for each Button, CheckBox, Slider, ChoicePicker,
// field and Tabs strip under n that shows in ui, outer ones only, in
// drawing order. A List inside a List's row adds its rows to the outer
// List's part [D: Claude: one list to move in is simpler than a list in
// a row]. A CheckBox, a Slider or a ChoicePicker in a List is a row of
// it, so that a list of them moves with ArrowUp and ArrowDown, as a
// checklist does [D: Claude, 2026-12-28]. So is a field (IsField): the
// keys go into it from its row (Select, B35).
//
// f gets each stop with opens, the innermost Modal whose trigger holds
// it. A closed Modal in a List's row gives the rows of its trigger, or is
// a row itself when its trigger has none, as in Parts.
func buttons(n *Node, ui UIState, opens *Node, f func(b, opens *Node)) {
	switch n.Type {
	case "Button", "CheckBox", "Slider", "ChoicePicker", "TextField", "DateTimeInput":
		f(n, opens)
		return
	case "Tabs":
		// The strip is a row, and the rows of its active tab follow it.
		f(n, opens)
	case "Modal":
		if len(n.Children) == 0 {
			return
		}
		some := false
		buttons(n.Children[0], ui, n, func(b, o *Node) { some = true; f(b, o) })
		if !some {
			f(n, n)
		}
		return
	}
	for i, c := range n.Children {
		if ui.Shows(n, i) {
			buttons(c, ui, opens, f)
		}
	}
}

// Selection is the Button that the keys act on: its node key, which stays
// the same from one Build to the next (Node.Key). Set is false when no
// Button is selected. Item is, in a ChoicePicker, the index of the option
// that the keys act on (Row.Items), or FilterItem when the keys type into
// its filter; in a DateTimeInput, the index of the segment under the
// cursor (Segments); 0 elsewhere.
type Selection struct {
	Key  uint64
	Set  bool
	Item int
	// Edit is, for a field that is a row of a List (B35), whether the
	// keys are in the field or on its row. It is OnRow for every other
	// stop (Settle): a field outside a List always takes its keys.
	Edit Edit
}

// Edit is where the keys are at a field that is a row of a List: on the
// row, where ArrowUp and ArrowDown move between the rows, or in the
// field, which then takes every key (B35 of
// plans/base-catalog-and-themes.md) [WAI-ARIA APG, Grid pattern,
// "Editing and Navigating Inside a Cell": Enter "disables grid
// navigation" and "places focus in an input field"; Escape "restores
// grid navigation"].
type Edit uint8

const (
	// OnRow is the row: the List's keys move, and Enter or Tab goes
	// into the field.
	OnRow Edit = iota
	// InField is the field: it takes every key, as a field outside a
	// List does. Escape and Tab come back out to the row.
	InField
	// Left is the row after Tab came out of the field: the next Tab
	// leaves the List, so that Tab never goes round one row for ever
	// [D: Claude, 2026-12-29: B35 says that Tab goes into the field and
	// that Tab comes back out; without this state, Tab could never pass
	// a List whose selected row is a field]. Enter goes in again.
	Left
)

// String is the Edit's name in the key log: row, field or left.
func (e Edit) String() string {
	switch e {
	case InField:
		return "field"
	case Left:
		return "left"
	}
	return "row"
}

// IsField says whether n is a field: a TextField, which a ColorPicker's
// hex part is too, or a DateTimeInput. In a List, a field is a row that
// the keys go into (B35).
func IsField(n *Node) bool {
	return n.Type == "TextField" || n.Type == "DateTimeInput"
}

// Settle is sel as it can be in parts: its Edit only on a field that is
// a row of a List, else OnRow. So a click or the driver may ask for
// InField on any field, and gets it only where it means something.
func Settle(parts []Part, sel Selection) Selection {
	if sel.Edit == OnRow {
		return sel
	}
	if pi, ri, ok := Find(parts, sel); !ok || parts[pi].List == nil || !IsField(parts[pi].Rows[ri].Node) {
		sel.Edit = OnRow
	}
	return sel
}

// Typing is the node that the keys type into at the selection sel of a
// surface with the stops parts, or nil: a field outside a List, a field
// in a List while the keys are in it (InField), or a filterable
// ChoicePicker's filter (FilterItem).
func Typing(parts []Part, sel Selection) *Node {
	pi, ri, ok := Find(parts, sel)
	if !ok {
		return nil
	}
	n := parts[pi].Rows[ri].Node
	switch {
	case IsField(n) && (parts[pi].List == nil || sel.Edit == InField):
		return n
	case n.Type == "ChoicePicker" && n.Filterable && sel.Item == FilterItem:
		return n
	}
	return nil
}

// Into is the selection of a click on the field n, or of the driver's
// focus on it: in the field, with its item (the part of a DateTimeInput
// under the cursor), even when it is a row of a List (B35: "A click on a
// field goes into it"). Settle drops the Edit outside a List.
func Into(n *Node, item int) Selection {
	return Selection{Key: n.Key, Set: true, Item: item, Edit: InField}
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
// TextField or DateTimeInput, else the first row of its first List. A surface with
// neither starts with none, so Enter goes on to its mosey_keys: on the
// copy question Enter answers Yes, its default [D: Claude, from Dan's
// step 26 (8) "a list that gets the focus selects its first row" and (9)
// "Enter answers Yes"].
func Initial(parts []Part) Selection {
	// A field takes the keys first: the passphrase question opens ready
	// to type in (ui.md §7.5) [D: Claude], and so does a DateTimeInput,
	// whose keys type into its field too [D: Claude, 2026-12-29].
	for _, p := range parts {
		if t := p.Rows[0].Node.Type; p.List == nil && (t == "TextField" || t == "DateTimeInput") {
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

// Closed is the selection of a surface with the stops parts after its
// Modal n closes, when its selection was prev before n opened: prev when
// it is a stop of n's trigger, else the first stop of n's trigger, else
// Initial. So the selection goes back to what opened the Modal [WAI-ARIA
// APG, Dialog (Modal) pattern: "When a dialog closes, focus returns ...
// to the element that invoked the dialog"].
func Closed(parts []Part, n *Node, prev Selection) Selection {
	if pi, ri, ok := Find(parts, prev); ok && parts[pi].Rows[ri].Opens == n {
		return prev
	}
	for _, p := range parts {
		for _, r := range p.Rows {
			if r.Opens == n {
				return On(r.Node)
			}
		}
	}
	return Initial(parts)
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
	// Spin is the DateTimeInput whose segment Sel.Item the key moves up
	// (By 1) or down (By -1), or nil (DateSpin).
	Spin *Node
	By   int
	// Open is the Modal that the key opens, or nil: a press of a stop in
	// its trigger, which also presses the stop, as A2UI's renderers open
	// on a tap that the trigger's own Button also takes, or a press of
	// the Modal itself when its trigger has no stop. Close is the open
	// Modal that the key closes, or nil: Escape anywhere in it, or a press
	// of its close button.
	Open, Close *Node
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
//   - On a field that is a row of a List, Enter and Tab go into the
//     field (InField), which then takes every key; Escape and Tab come
//     back out to the row (inField, B35).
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
	st := selectKey(parts, sel, k, page)
	st.Sel = Settle(parts, st.Sel)
	return st
}

// selectKey is Select before Settle.
func selectKey(parts []Part, sel Selection, k string, page int) Step {
	if len(parts) == 0 {
		return Step{Sel: sel}
	}
	at := stopAt{parts: parts, page: max(page, 1), sel: sel}
	var ok bool
	at.part, at.row, ok = Find(parts, sel)
	// field is a field that is a row of a List: the selection's Edit
	// says whether the keys are in it (B35).
	field := ok && parts[at.part].List != nil && IsField(parts[at.part].Rows[at.row].Node)
	if field && sel.Edit == InField {
		return at.inField(k)
	}
	if field {
		switch {
		case k == "Enter", k == "Tab" && sel.Edit != Left:
			// Enter or Tab on the row goes into the field [B35; WAI-ARIA
			// APG, Grid pattern: Enter "places focus in an input
			// field"].
			s := sel
			s.Edit = InField
			return Step{Taken: true, Sel: s}
		}
	}
	if m := parts[0].Modal; m != nil && k == "Escape" {
		// Escape closes the open Modal from any of its stops, also with
		// none selected (§4.1 of plans/base-catalog-and-themes.md)
		// [WAI-ARIA APG, Dialog (Modal) pattern: "Escape: Closes the
		// dialog"].
		return Step{Taken: true, Sel: sel, Close: m}
	}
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
	// A field's own keys act only while the keys are in it: on its row,
	// ArrowUp and ArrowDown move between the rows (B35).
	if f, ok := keyTable[parts[at.part].Rows[at.row].Node.Type][k]; ok && !field {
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

// inField is what the key k does in a field that is a row of a List,
// while the keys are in it (InField): every key is the field's (B35).
// Escape comes back out to the row, and does not also close a Modal.
// Tab goes to the next field of the same child of the List, and
// Shift+Tab to the one before; past the last or the first, it comes
// back out to the row (Left), so that the next Tab leaves the List
// [WAI-ARIA APG, Grid pattern: Tab "moves focus to the next widget in
// the grid", and "Optionally, the focus movement may wrap inside a
// single cell"; D: Claude, 2026-12-29]. Any other key goes to the
// field's own table, such as a DateTimeInput's arrows, and never to the
// List's: a key that the table does not take is not taken, so it goes
// on to the field (text, its caret) and then to mosey_keys, as in a
// field outside a List.
func (s stopAt) inField(k string) Step {
	rows := s.parts[s.part].Rows
	out := s.sel
	switch k {
	case "Escape":
		out.Edit = OnRow
		return Step{Taken: true, Sel: out}
	case "Tab", "Shift+Tab":
		d := 1
		if k == "Shift+Tab" {
			d = -1
		}
		for i := s.row + d; i >= 0 && i < len(rows) && rows[i].Child == rows[s.row].Child; i += d {
			if IsField(rows[i].Node) {
				return Step{Taken: true, Sel: Into(rows[i].Node, 0)}
			}
		}
		out.Edit = Left
		return Step{Taken: true, Sel: out}
	}
	if f, ok := keyTable[rows[s.row].Node.Type][k]; ok {
		return f(s)
	}
	return Step{Sel: s.sel}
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
// selection. In a Modal's trigger, it opens the Modal too.
func (s stopAt) press() Step {
	r := s.parts[s.part].Rows[s.row]
	return Step{Taken: true, Sel: Selection{Key: r.Node.Key, Set: true}, Press: r.Node, Open: r.Opens}
}

// modal is the step of a press on a selected Modal: its close button
// closes it, and a Modal that is its own trigger opens.
func (s stopAt) modal() Step {
	p := s.parts[s.part]
	n := p.Rows[s.row].Node
	st := Step{Taken: true, Sel: Selection{Key: n.Key, Set: true}}
	if p.Modal == n {
		st.Close = n
	} else {
		st.Open = p.Rows[s.row].Opens
	}
	return st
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

// segment moves the cursor of the selected DateTimeInput to segment i,
// held to its segments.
func (s stopAt) segment(i int) Step {
	n := s.parts[s.part].Rows[s.row].Node
	sel := s.sel
	sel.Item = min(max(i, 0), max(len(Segments(n))-1, 0))
	return Step{Taken: true, Sel: sel}
}

// spin is the step that moves the segment under the selected
// DateTimeInput's cursor by one, up or down.
func (s stopAt) spin(by int) Step {
	n := s.parts[s.part].Rows[s.row].Node
	return Step{Taken: true, Sel: s.sel, Spin: n, By: by}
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
	// A DateTimeInput's cursor moves between its segments with
	// ArrowLeft and ArrowRight, and to the first and the last with Home
	// and End; ArrowUp and ArrowDown change the segment under it (§4.1
	// of plans/base-catalog-and-themes.md), as in HTML's date inputs in
	// a browser. Its digits and Backspace type into it, as into a
	// TextField (DateType, DateErase); Enter goes on to mosey_keys.
	"DateTimeInput": {
		"ArrowLeft":  func(s stopAt) Step { return s.segment(s.sel.Item - 1) },
		"ArrowRight": func(s stopAt) Step { return s.segment(s.sel.Item + 1) },
		"Home":       func(s stopAt) Step { return s.segment(0) },
		"End":        func(s stopAt) Step { return s.segment(int(segments)) },
		"ArrowUp":    func(s stopAt) Step { return s.spin(1) },
		"ArrowDown":  func(s stopAt) Step { return s.spin(-1) },
	},
	// A Modal is a stop as its close button while it is open, and as its
	// own trigger when the trigger has no stop. Enter and Space press it,
	// as a Button.
	"Modal": {
		"Enter": stopAt.modal,
		"Space": stopAt.modal,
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
