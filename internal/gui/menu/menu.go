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

// Menu is an open menu: its items, from the top, and its rectangle in
// pixels. Each item is one row of the menu, of height H/len(Items).
type Menu struct {
	Items      []Item
	X, Y, W, H float32
	// Pad is the gap in pixels before each label: one cell.
	Pad float32
}

// Open is the menu for a right-click at the pixel (x, y). link says that
// the pointer is on a link, which adds Open link (§3.3). Each item is one
// cell high, and the menu is as wide as the longest label and one cell on
// each side. The menu starts at the pointer, as menus of desktop
// toolkits do. When it does not fit there, it moves left and up, so
// that it stays in the window of winW by winH pixels. A window that is
// too small for it gets it at its top left.
func Open(x, y float32, link bool, cellW, cellH, winW, winH float32) Menu {
	items := []Item{Copy, Paste}
	if link {
		items = append(items, OpenLink)
	}
	longest := 0
	for _, it := range items {
		longest = max(longest, len(it.String()))
	}
	m := Menu{Items: items, W: float32(longest+2) * cellW, H: float32(len(items)) * cellH, Pad: cellW}
	m.X = place(x, m.W, winW)
	m.Y = place(y, m.H, winH)
	return m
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
// false when (x, y) is outside the menu.
func (m Menu) At(x, y float32) (Item, int, bool) {
	if len(m.Items) == 0 || !(x >= m.X && x < m.X+m.W && y >= m.Y && y < m.Y+m.H) {
		return 0, 0, false
	}
	i := int((y - m.Y) / (m.H / float32(len(m.Items))))
	i = min(max(i, 0), len(m.Items)-1)
	return m.Items[i], i, true
}
