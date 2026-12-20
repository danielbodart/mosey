package view

// The keyboard selection (ui.md §12) [D: Dan, 2026-12-16, step 26 (8):
// Dan uses no mouse most of the time]. The selection is moseygui's own
// state: which Button of a surface the keys act on. So the catalog and
// the wire do not change. This file holds its rules as pure functions of
// a surface's tree, so that they have plain tests; moseygui keeps the
// selection of each surface and draws it.

// Part is one stop of Tab and Shift+Tab in a surface: a List with its
// Buttons, or one Button outside a List.
type Part struct {
	// List is the List node, or nil for a Button outside a List.
	List *Node
	// Rows are the Buttons of the part in the order that they draw: one
	// for a Button outside a List. Each row also says which child of the
	// List holds it, for the scroll (Row.Child).
	Rows []Row
}

// Row is one Button that the selection can be on.
type Row struct {
	Button *Node
	// Child is the index of the List's child that holds the Button, or 0
	// for a Button outside a List.
	Child int
}

// Parts are the stops of the tree from root, in the order that they draw
// (depth first, as the renderer draws). A List with no Button is no
// stop. A Button inside a Button's label is no stop: the outer Button
// takes the press, as it takes the pointer's.
func Parts(root *Node) []Part {
	var parts []Part
	var walk func(n *Node)
	walk = func(n *Node) {
		switch n.Type {
		case "Button", "TextField":
			// A TextField is a stop of its own, as a Button outside a
			// List: the keys type into it when it is selected (ui.md
			// §12) [D: Claude].
			parts = append(parts, Part{Rows: []Row{{Button: n}}})
			return
		case "List":
			p := Part{List: n}
			for i, c := range n.Children {
				buttons(c, func(b *Node) { p.Rows = append(p.Rows, Row{Button: b, Child: i}) })
			}
			if len(p.Rows) > 0 {
				parts = append(parts, p)
			}
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	if root != nil {
		walk(root)
	}
	return parts
}

// buttons calls f for each Button under n, outer ones only, in drawing
// order. A List inside a List's row adds its Buttons to the outer List's
// part [D: Claude: one list to move in is simpler than a list in a
// row].
func buttons(n *Node, f func(*Node)) {
	if n.Type == "Button" {
		f(n)
		return
	}
	for _, c := range n.Children {
		buttons(c, f)
	}
}

// Selection is the Button that the keys act on: its node key, which stays
// the same from one Build to the next (Node.Key). Set is false when no
// Button is selected.
type Selection struct {
	Key uint64
	Set bool
}

// Find is where the selection sel is in parts: the part and the row, or
// false when sel is not set or its Button is not there any more.
func Find(parts []Part, sel Selection) (part, row int, ok bool) {
	if !sel.Set {
		return 0, 0, false
	}
	for i, p := range parts {
		for j, r := range p.Rows {
			if r.Button.Key == sel.Key {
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
		if p.List == nil && p.Rows[0].Button.Type == "TextField" {
			return Selection{Key: p.Rows[0].Button.Key, Set: true}
		}
	}
	for _, p := range parts {
		if p.List != nil {
			return Selection{Key: p.Rows[0].Button.Key, Set: true}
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
	// Press is the Button that the key presses, or nil.
	Press *Node
}

// Select is what the key k, a wire name of the key grammar, does to the
// selection sel of a surface with the stops parts. page is how many rows
// of the selected List show, for PageUp and PageDown; less than 1 counts
// as 1. The keys [D: Dan, 2026-12-16, step 26 (8)]:
//
//   - ArrowUp and ArrowDown move the selection in a List; Home and End
//     go to its ends; PageUp and PageDown move it by a page.
//   - Enter and Space press the selected Button. In a TextField they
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
func Select(parts []Part, sel Selection, k string, page int) Step {
	if len(parts) == 0 {
		return Step{Sel: sel}
	}
	page = max(page, 1)
	pi, ri, ok := Find(parts, sel)
	at := func(p, r int) Step {
		return Step{Taken: true, Sel: Selection{Key: parts[p].Rows[r].Button.Key, Set: true}}
	}
	switch k {
	case "Tab":
		if !ok {
			return at(0, 0)
		}
		return at((pi+1)%len(parts), 0)
	case "Shift+Tab":
		if !ok {
			return at(len(parts)-1, 0)
		}
		return at((pi+len(parts)-1)%len(parts), 0)
	}
	if !ok {
		return Step{Sel: sel}
	}
	if n := parts[pi].Rows[ri].Button; n.Type == "Button" && (k == "Enter" || k == "Space") {
		return Step{Taken: true, Sel: sel, Press: n}
	}
	p := parts[pi]
	if p.List == nil {
		return Step{Sel: sel}
	}
	last := len(p.Rows) - 1
	switch k {
	case "ArrowUp":
		return at(pi, max(ri-1, 0))
	case "ArrowDown":
		return at(pi, min(ri+1, last))
	case "Home":
		return at(pi, 0)
	case "End":
		return at(pi, last)
	case "PageUp":
		return at(pi, max(ri-page, 0))
	case "PageDown":
		return at(pi, min(ri+page, last))
	}
	return Step{Sel: sel}
}
