package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/key"

	"github.com/danielbodart/mosey/internal/gui/links"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/screen"
)

// The scrollback (§3.2): the window keeps its own history, scrolls it
// with the wheel and Shift+Page Up and Page Down, and searches it with
// Ctrl+Shift+F. The logic is in internal/gui/scrollback (§3.8). This file
// connects it to the window's events and drawing.

// wheelRow is the wheel distance of one row of history, in Gio's scroll
// units [D]: a third of a notch (wheelStep), so one notch scrolls three
// rows. One row a notch is slow through a long history, and three is a
// usual setting of desktop terminals.
const wheelRow = wheelStep / 3

// wrapShow is how long the search bar shows "wrapped" after a step that
// went round an end [D]: long enough to read one word, short enough that
// it is gone by the next step or so. The next step or key clears it
// too.
const wrapShow = 2 * time.Second

// view is what one frame draws: the screen, and the rows of the history
// and the screen that the view shows, with the selection and the search
// match on them.
type view struct {
	g *screen.Grid
	// top is the number of rows[0]: rows[y] is row top+y. There is one
	// row for each row of the screen.
	top    uint64
	rows   []scrollback.Row
	offset int

	span selection.Span
	sel  bool

	// finding is set while the search is open, with its text and its
	// match, if found: number n of total, from the newest. wrapped is
	// set while the bar says that the last step went round an end, and
	// wrapUntil is when it stops.
	finding   bool
	query     string
	match     scrollback.Match
	found     bool
	n, total  int
	wrapped   bool
	wrapUntil time.Time

	// linked is set when the pointer is on a link: link, on the view's
	// row linkRow (G15).
	link    links.Link
	linked  bool
	linkRow int
}

// snapshot takes the view of the newest screen. It holds w.mu while it
// reads the history, which the session's goroutine adds to.
func (w *window) snapshot() view {
	w.mu.Lock()
	defer w.mu.Unlock()
	v := view{g: w.grid}
	if v.g == nil {
		return v
	}
	h := &w.history
	_, rows := v.g.Size()
	v.top, v.offset = h.Top(), h.Offset()
	v.rows = make([]scrollback.Row, rows)
	for y := range rows {
		v.rows[y], _ = h.Line(v.g, v.top+uint64(y))
	}
	v.span, v.sel = w.selectionSpan(w.source())
	if w.find.IsOpen() {
		v.finding, v.query = true, w.find.Text()
		v.match, v.found = w.find.Match(h)
		v.n, v.total = w.find.Position(h, v.g)
		v.wrapUntil = w.wrapUntil
		v.wrapped = w.find.Wrapped() && time.Now().Before(w.wrapUntil)
	}
	w.hoverLink(&v)
	return v
}

// source is the history and the newest screen, for the selection. The
// caller holds w.mu.
func (w *window) source() scrollback.Source {
	return scrollback.Source{S: &w.history, G: w.grid}
}

// screenRows is the number of rows of the newest screen, which is the
// height of the view. The caller holds w.mu.
func (w *window) screenRows() int {
	if w.grid == nil {
		return 1
	}
	_, rows := w.grid.Size()
	return rows
}

// scrollHistory scrolls the view by a wheel distance, positive down
// (§3.2). The alternate screen has no history, so the wheel does nothing
// there.
func (w *window) scrollHistory(dist float32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil || w.grid.Modes.AltScreen {
		return
	}
	w.history.Wheel(dist, wheelRow)
	w.w.Invalidate()
}

// toBottom puts the view back on the screen: a key for the program goes
// there, as in GNOME Terminal, so that the user sees what it does.
func (w *window) toBottom() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.history.Offset() != 0 {
		w.history.Bottom()
		w.w.Invalidate()
	}
}

// historyKey takes the keys of the scrollback: Shift+Page Up and Page
// Down, Ctrl+Shift+F, and each key while the search is open. It is true
// when the window takes the key, which then does not go to the program.
// The caller gets only presses here: the release of a taken key is
// taken too (eatRelease).
func (w *window) historyKey(e key.Event) bool {
	// Caps Lock and Num Lock are states, not held keys: they do not
	// change the shortcuts.
	mods := e.Modifiers.WithoutLocks()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return false
	}
	h, g := &w.history, w.grid
	// The search bar covers the bottom row, so a match must show above
	// it.
	rows := max(w.screenRows()-1, 1)
	if w.find.IsOpen() {
		found := true
		switch e.Name {
		case key.NameEscape:
			w.find.Close()
			keylogf("find closed")
			w.w.Invalidate()
			return true
		case key.NameReturn, key.NameEnter:
			if mods.Contain(key.ModShift) {
				found = w.find.Newer(h, g)
			} else {
				found = w.find.Older(h, g)
			}
		case key.NameDeleteBackward:
			found = w.find.Backspace(h, g)
		default:
			// Text comes as an EditEvent (findText). Other keys do
			// nothing while the search is open.
			return true
		}
		w.wrapUntil = time.Time{}
		if w.find.Wrapped() {
			w.wrapUntil = time.Now().Add(wrapShow)
		}
		w.showMatch(rows, found)
		return true
	}
	switch {
	case e.Name == "F" && mods == key.ModCtrl|key.ModShift:
		w.find.Open()
		keylogf("find open")
		w.w.Invalidate()
		return true
	case (e.Name == key.NamePageUp || e.Name == key.NamePageDown) && mods == key.ModShift && !g.Modes.AltScreen:
		// The alternate screen has no history, so there the keys go to
		// the program.
		h.Page(e.Name == key.NamePageUp, w.screenRows())
		w.w.Invalidate()
		return true
	}
	return false
}

// findOpen says whether the search is open.
func (w *window) findOpen() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.find.IsOpen()
}

// findText adds text from the input method to the search.
func (w *window) findText(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return
	}
	found := w.find.Type(&w.history, w.grid, text)
	w.wrapUntil = time.Time{}
	w.showMatch(max(w.screenRows()-1, 1), found)
}

// showMatch scrolls the view to the search's match and logs it, for the
// harness. found is false when the last step found nothing new. The
// caller holds w.mu.
func (w *window) showMatch(rows int, found bool) {
	m, ok := w.find.Match(&w.history)
	if ok {
		w.history.Reveal(m.Row, rows)
	}
	if keylog {
		text := ""
		if r, ok := w.history.Line(w.grid, m.Row); ok {
			text = rowText(r)
		}
		n, total := w.find.Position(&w.history, w.grid)
		keylogf("find text=%q found=%v match=%v row=%q at=%d/%d wrapped=%v", w.find.Text(), found, ok, text, n, total, w.find.Wrapped())
	}
	w.w.Invalidate()
}

// eatRelease is true for the release of a key whose press the window
// took for itself, so that the program gets neither. A press it took is
// remembered in w.eaten.
func (w *window) eatRelease(e key.Event) bool {
	if e.State != key.Release || !w.eaten[e.Name] {
		return false
	}
	delete(w.eaten, e.Name)
	return true
}

func (w *window) eat(e key.Event) {
	if w.eaten == nil {
		w.eaten = map[key.Name]bool{}
	}
	w.eaten[e.Name] = true
}

// modifierKey says whether name is a key that only holds a modifier. Its
// press does not put the view back at the bottom: Shift must stay down
// for Shift+Page Up.
func modifierKey(name key.Name) bool {
	switch name {
	case key.NameShift, key.NameCtrl, key.NameAlt, key.NameSuper, key.NameCommand:
		return true
	}
	return false
}

// rowText is the text of a row, with no trailing blanks, as the harness
// reads it. A marker row reads as its marker.
func rowText(r scrollback.Row) string {
	if r.Missed > 0 {
		return markerText(r.Missed)
	}
	var b strings.Builder
	for _, c := range r.Cells {
		switch {
		case c.Width == 0:
		case c.Text == "":
			b.WriteByte(' ')
		default:
			b.WriteString(c.Text)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// markerText is the text of a marker row: the terminal client's words
// for a gap (docs/spec/screen.md §8.7).
func markerText(missed uint64) string {
	return "… " + strconv.FormatUint(missed, 10) + " lines not shown"
}

// markerCells is a marker row as faint cells, to draw.
func markerCells(missed uint64) []screen.Cell {
	var cells []screen.Cell
	for _, r := range markerText(missed) {
		cells = append(cells, screen.Cell{Text: string(r), Width: 1, Style: screen.Style{Attrs: screen.Faint}})
	}
	return cells
}

// logView logs the view's offset and top row when they change, for the
// harness (scripts/gui-smoke.sh).
func (w *window) logView(v view) {
	if !keylog || len(v.rows) == 0 {
		return
	}
	s := fmt.Sprintf("offset=%d top=%q", v.offset, rowText(v.rows[0]))
	if s != w.lastView {
		w.lastView = s
		keylogf("view %s", s)
	}
}
