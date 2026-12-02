package menu

import "math"

// Item is one entry of the menu.
type Item int

const (
	// Copy copies the selection to the clipboard, as Ctrl+Shift+C does.
	Copy Item = iota
	// Paste pastes the clipboard, as Ctrl+Shift+V does.
	Paste
	// OpenLink opens the link that was under the pointer (G15).
	OpenLink
)

// String is the item's label, as the menu shows it.
func (i Item) String() string {
	switch i {
	case Copy:
		return "Copy"
	case Paste:
		return "Paste"
	case OpenLink:
		return "Open link"
	}
	return ""
}

// Shortcut is the key or click that does the same as the item, which the
// menu shows at its right, as GTK menus do (Dan, 2026-12-02).
func (i Item) Shortcut() string {
	switch i {
	case Copy:
		return "Ctrl+Shift+C"
	case Paste:
		return "Ctrl+Shift+V"
	case OpenLink:
		return "Ctrl+Click"
	}
	return ""
}

// Menu is an open menu: its items, from the top, and its rectangle in
// pixels. A margin of Pad pixels goes round the rows. Each row is Row
// pixels high, and has one cell of space at each end.
type Menu struct {
	Items      []Item
	X, Y, W, H float32
	// Pad is the margin round the rows, and also the corner radius.
	Pad float32
	// Row is the height of one row.
	Row float32
	// Cell is the width of one cell: the space at each end of a row.
	Cell float32
}

// The menu's shape, in cells, close to a libadwaita popover menu: a
// margin round the rows, rows taller than a line of text, and a gap
// between a label and its shortcut [D: Dan, 2026-12-02, "some padding"].
const (
	// padLines is the margin, as a part of a cell's height.
	padLines = 0.4
	// rowLines is a row's height, in cell heights.
	rowLines = 1.75
	// gapCells is the least space between a label and its shortcut.
	gapCells = 3
)

// Open is the menu for a right-click at the pixel (x, y). link says that
// the pointer is on a link, which adds Open link (§3.3). The menu is as
// wide as the longest label, the gap and the longest shortcut, with one
// cell at each end of a row. The menu starts at the pointer, as menus of
// desktop toolkits do. When it does not fit there, it moves left and up,
// so that it stays in the window of winW by winH pixels. A window that is
// too small for it gets it at its top left.
func Open(x, y float32, link bool, cellW, cellH, winW, winH float32) Menu {
	items := []Item{Copy, Paste}
	if link {
		items = append(items, OpenLink)
	}
	label, key := 0, 0
	for _, it := range items {
		label = max(label, len(it.String()))
		key = max(key, len(it.Shortcut()))
	}
	m := Menu{Items: items, Pad: padLines * cellH, Row: rowLines * cellH, Cell: cellW}
	m.W = 2*m.Pad + float32(1+label+gapCells+key+1)*cellW
	m.H = 2*m.Pad + float32(len(items))*m.Row
	m.X = place(x, m.W, winW)
	m.Y = place(y, m.H, winH)
	return m
}

// RowRect is the rectangle of row i: the area that the pointer hits and
// that shows the hover.
func (m Menu) RowRect(i int) (x0, y0, x1, y1 float32) {
	y0 = m.Y + m.Pad + float32(i)*m.Row
	return m.X + m.Pad, y0, m.X + m.W - m.Pad, y0 + m.Row
}

// LabelX is where row labels start, and ShortcutX where the shortcut of
// it starts: it ends one cell from the row's right end.
func (m Menu) LabelX() float32 { return m.X + m.Pad + m.Cell }

func (m Menu) ShortcutX(it Item) float32 {
	return m.X + m.W - m.Pad - m.Cell - float32(len(it.Shortcut()))*m.Cell
}

// place is where a menu of size size starts on an axis of the window
// of size win, for a pointer at p.
func place(p, size, win float32) float32 {
	if !finite(p) {
		p = 0
	}
	return max(min(p, win-size), 0)
}

func finite(f float32) bool {
	return !math.IsNaN(float64(f)) && !math.IsInf(float64(f), 0)
}

// At is the item under the pixel (x, y), and its row from the top, or
// false when (x, y) is on no row: outside the menu or on its margin.
func (m Menu) At(x, y float32) (Item, int, bool) {
	if len(m.Items) == 0 || m.Row <= 0 {
		return 0, 0, false
	}
	x0, y0, x1, _ := m.RowRect(0)
	y1 := y0 + float32(len(m.Items))*m.Row
	if !(x >= x0 && x < x1 && y >= y0 && y < y1) {
		return 0, 0, false
	}
	i := int((y - y0) / m.Row)
	i = min(max(i, 0), len(m.Items)-1)
	return m.Items[i], i, true
}
