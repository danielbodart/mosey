package view

// The scroll of a List to its selection (ui.md §12, B33 of
// plans/base-catalog-and-themes.md). A key that moves the selection
// scrolls its List so that the focus shows. In a short row the focus is
// the row. In a tall row it is a part of the row: the focused option of
// a ChoicePicker, the caret's line of a longText field, the part of a
// DateTimeInput under its cursor, the active title of a Tabs, or a stop
// inside the row, such as a field in a Column. A ChoicePicker in a List
// gets no bound on its height, so it does not scroll itself; the List
// scrolls to the option. GTK and the web do the same: they scroll to
// the focused widget, not to its container [Dan, 2026-12-29].
//
// These are pure functions of positions along the List's axis, so that
// they have plain tests; moseygui measures the row and its focus.

// Span is a stretch along a List's axis, in pixels: from Min up to Max.
type Span struct{ Min, Max int }

// FocusIsRow says whether the focus of the stop row of the List list is
// its whole row, so that the List scrolls to the row as before B33. It
// is when the stop is the List's child itself and is a kind of stop that
// has no part of its own that takes the focus: a Button, a TextField of
// one line, a CheckBox or a Slider. A ChoicePicker, a longText field, a
// DateTimeInput and a Tabs have such a part, and a stop inside a child
// (a field in a Column, a Button in a Card) is a part of its row.
func FocusIsRow(list *Node, row Row) bool {
	if list == nil || row.Child < 0 || row.Child >= len(list.Children) || list.Children[row.Child] != row.Node {
		return false
	}
	switch row.Node.Type {
	case "ChoicePicker", "DateTimeInput", "Tabs":
		return false
	case "TextField":
		return row.Node.Variant != "longText"
	}
	return true
}

// RowInView is where a List's scroll goes so that its row i shows, when
// the focus is the whole row (FocusIsRow): the List's first row then,
// and whether the scroll moves. first, offset and count are the List's
// scroll as it is (Gio's layout.Position): its first row that shows, how
// far that row is above the top, and how many rows show. A row above
// the ones that show, or the top one when it shows only in part, comes
// to the top. A row at or after the last one that shows comes to the
// row before the last place, because the last row that shows can show
// only in part.
func RowInView(i, first, offset, count int) (int, bool) {
	switch {
	case i < first, i == first && offset > 0:
		return i, true
	case count <= 1:
		return i, i != first
	case i >= first+count-1:
		return i - count + 2, true
	}
	return 0, false
}

// Reveal is where the top of a List's row goes, from the top of the
// List's view, so that the focus in it shows: top is where the row's top
// is now, focus is where the focus is from the row's top, and view is
// how long the view is. The scroll is the least that brings the focus
// into view, as the web's scrollIntoView with block "nearest". A focus
// longer than the view shows its start. A focus that shows stays where
// it is: Reveal gives top.
//
// A row that does not show is above the view or below it, and so is all
// of its focus: give any top at most -focus.Max for a row above (its
// focus comes to the top), and any top of at least view for a row below
// (its focus comes to the bottom).
func Reveal(top int, focus Span, view int) int {
	from, to := top+focus.Min, top+focus.Max
	switch {
	case to-from > view:
		// The focus is longer than the view: its start shows.
		return -focus.Min
	case from < 0:
		return -focus.Min
	case to > view:
		return view - focus.Max
	}
	return top
}
