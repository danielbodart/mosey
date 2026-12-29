package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/links"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/selection"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/whitebar"
	"github.com/danielbodart/mosey/internal/screen"
)

// The scrollback (terminal.md §2): the window keeps its own history, scrolls it
// with the wheel, the touchpad and Shift+Page Up and Page Down, and
// searches it with Ctrl+Shift+F. It scrolls as GNOME Console does: in
// pixels, with a glide after a flick. The logic is in
// internal/gui/scrollback (gui-and-platforms.md §3.8). This file connects
// it to the window's events and drawing.

// view is what one frame draws: the screen, and the rows of the history
// and the screen that the view shows, with the selection and the search
// match on them.
type view struct {
	// th is the theme of the frame (ui.md §7.2).
	th *theme.Theme
	g  *screen.Grid
	// top is the number of rows[0]: rows[y] is row top+y. There is one
	// row for each row of the screen.
	top    uint64
	rows   []scrollback.Row
	offset int
	// sub is how many pixels the rows show lower, while the view rests
	// between rows (terminal.md §2). above is the row above rows[0], whose
	// bottom sub pixels then show at the top, and below the row after the
	// last, which shows if the window has room below the rows. hasAbove and
	// hasBelow say that they show.
	sub                int
	above, below       scrollback.Row
	hasAbove, hasBelow bool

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
	v := view{g: w.grid, th: w.th()}
	if v.g == nil {
		return v
	}
	h := &w.history
	_, rows := v.g.Size()
	v.top, v.offset, v.sub = h.Top(), h.Offset(), h.Sub(w.cellH)
	v.rows = make([]scrollback.Row, rows)
	for y := range rows {
		v.rows[y], _ = h.Line(v.g, v.top+uint64(y))
	}
	if v.sub > 0 {
		v.above, v.hasAbove = h.Line(v.g, v.top-1)
		v.below, v.hasBelow = h.Line(v.g, v.top+uint64(rows))
	}
	// The white bar: R3's notice and a refused layout file, over the top
	// row that shows (whitebar, ui.md §11).
	bar := whitebar.Text(w.notice, w.ui.layoutErr, w.ui.themeErr)
	if bar != "" && rows > 0 {
		cols, _ := v.g.Size()
		v.rows[0] = scrollback.Row{Cells: whitebar.Cells(bar, cols)}
	}
	// The harness waits for the frame that draws the bar
	// (scripts/gui-smoke.sh).
	if bar != w.ui.barLogged {
		w.ui.barLogged = bar
		keylogf("white bar text=%q", bar)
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

// terminalScreen is the rows that v drew, for the accessibility bridge:
// the text of the terminal (accessibility.md §4). A marker row has the
// words that the frame draws for it. A row carries on in the next only
// when the next is the rest of its line: not a marker, which stands for
// lines not shown.
func (v view) terminalScreen() *driver.TerminalScreen {
	s := &driver.TerminalScreen{Rows: make([][]screen.Cell, len(v.rows)), Top: v.top, CursorY: -1}
	for y, r := range v.rows {
		s.Rows[y] = r.Cells
		if r.Missed > 0 {
			s.Rows[y] = markerCells(r.Missed)
			continue
		}
		if r.Wrap != 0 && (y+1 == len(v.rows) || v.rows[y+1].Missed == 0) {
			if s.Wraps == nil {
				s.Wraps = make([]screen.Wrap, len(v.rows))
			}
			s.Wraps[y] = r.Wrap
		}
	}
	if v.g != nil {
		s.CursorX, s.CursorY = v.g.Cursor.X, v.g.Cursor.Y+v.offset
	}
	return s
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

// line is row y of the view, from -1, the row above it, to len(rows),
// the row below it. It is false for a row that does not show.
func (v view) line(y int) (scrollback.Row, bool) {
	switch {
	case y == -1:
		return v.above, v.hasAbove
	case y == len(v.rows):
		return v.below, v.hasBelow
	case y >= 0 && y < len(v.rows):
		return v.rows[y], true
	}
	return scrollback.Row{}, false
}

// scrollHistory scrolls the view (terminal.md §2), as GNOME Console does. A
// wheel (notched) moves notches times NotchPixels at once, and a touchpad
// moves with the fingers, dist pixels; both are positive down. at is the
// event's time, for the speed of a flick. The alternate screen has no
// history, so the wheel does nothing there.
func (w *window) scrollHistory(at time.Duration, notched bool, notches, dist float32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil || w.grid.Modes.AltScreen {
		return
	}
	rowH := float64(w.cellH)
	var d float64
	if notched {
		page := float64(w.screenRows() * w.cellH)
		d = -float64(notches) * scrollback.NotchPixels(page, float64(w.scale))
	} else {
		// Up into the history is positive in the scrollback.
		d = -float64(dist)
		w.flick.Add(d, at)
	}
	w.history.ScrollPixels(d, rowH)
	w.w.Invalidate()
}

// glideHistory starts a glide when the fingers leave the touchpad, at
// the speed of their last flick (terminal.md §2). It starts at the frame's time:
// layout moves the view along it in each frame from then on.
func (w *window) glideHistory(e pointer.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v := w.flick.Speed(e.Time)
	if w.grid == nil || w.grid.Modes.AltScreen {
		return
	}
	w.history.Glide(v, w.pointer.now, float64(w.cellH))
	if w.history.Gliding() {
		w.glideCost = glideCost{}
		keylogf("glide start offset=%d sub=%d speed=%.3f", w.history.Offset(), w.history.Sub(w.cellH), v)
	}
	w.w.Invalidate()
}

// underBar says whether row n is the top row that shows while the white
// bar covers it (view): a link there is hidden, so it is neither hovered
// nor opened. The caller holds w.mu.
func (w *window) underBar(n uint64) bool {
	return n == w.history.Top() && whitebar.Text(w.notice, w.ui.layoutErr, w.ui.themeErr) != ""
}

// viewRow is the number of the row under the pointer, for the selection
// and the links: the view may rest between rows (terminal.md §2), so the row is
// not the cell's row of the window. The caller holds w.mu.
func (w *window) viewRow() uint64 {
	return w.history.RowAt(w.pointer.pos.Y, w.cellH, w.screenRows())
}

// stopGlide stops a glide: a press or a move of the pointer.
func (w *window) stopGlide() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.history.StopGlide()
}

// tickGlide moves the view along a glide to its place at the frame's
// time, and asks for the next frame while it goes on. A key or the
// alternate screen stops it. The key log says where it ended, for the
// harness, with the number of frames and what they cost.
func (w *window) tickGlide(gtx layout.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	h := &w.history
	if !h.Gliding() {
		return
	}
	if w.grid != nil && w.grid.Modes.AltScreen {
		h.StopGlide()
		return
	}
	if h.Tick(gtx.Now, float64(w.cellH)) {
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	c := w.glideCost
	n := time.Duration(max(c.frames, 1))
	keylogf("glide end offset=%d sub=%d frames=%d cost-mean=%v cost-max=%v layout-mean=%v",
		h.Offset(), h.Sub(w.cellH), h.GlideFrames(), c.total/n, c.max, c.layout/n)
}

// glideCost is the time that the frames of a glide took to make, from
// the frame event until Gio has drawn the frame (total and max), and
// the part of it before Gio draws (layout): the window's own work.
type glideCost struct {
	frames             int
	total, max, layout time.Duration
}

// countGlideFrame counts a frame that took d while a glide goes on, of
// which the window's layout took laid.
func (w *window) countGlideFrame(laid, d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.history.Gliding() {
		return
	}
	c := &w.glideCost
	c.frames++
	c.total += d
	c.layout += laid
	c.max = max(c.max, d)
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

// findKey takes each key while the search is open: Escape, Enter and
// Backspace act in it, and other keys do nothing. They are the search
// widget's keys, not the layout's (ui.md §12). It is true when the window
// takes the key, which then does not go to the program. The caller gets
// only presses here: the release of a taken key is taken too
// (eatRelease).
func (w *window) findKey(e key.Event) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil || !w.find.IsOpen() {
		return false
	}
	h, g := &w.history, w.grid
	found := true
	switch e.Name {
	case key.NameEscape:
		w.find.Close()
		keylogf("find closed")
		w.w.Invalidate()
		return true
	case key.NameReturn, key.NameEnter:
		// Caps Lock and Num Lock are states, not held keys: they do not
		// change the keys.
		if e.Modifiers.WithoutLocks().Contain(key.ModShift) {
			found = w.find.Newer(h, g)
		} else {
			found = w.find.Older(h, g)
		}
	case key.NameDeleteBackward:
		found = w.find.Backspace(h, g)
	default:
		// Text comes as an EditEvent (findText). Other keys do nothing
		// while the search is open.
		return true
	}
	w.wrapUntil = time.Time{}
	if w.find.Wrapped() {
		// The theme's history.wrap-show: the next step or key clears it
		// sooner.
		w.wrapUntil = time.Now().Add(w.th().WrapShow)
	}
	// The search bar covers the bottom row, so a match must show above
	// it.
	w.showMatch(max(w.screenRows()-1, 1), found)
	return true
}

// openFind opens the search: the local action find, which the built-in
// layouts bind to Ctrl+Shift+F (ui.md §12). It says whether it took the
// key: not before the first screen, as before.
func (w *window) openFind() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return false
	}
	w.find.Open()
	keylogf("find open")
	w.w.Invalidate()
	return true
}

// page moves the view one page up or down the history: the local actions
// pageUp and pageDown, which the built-in layouts bind to Shift+Page Up
// and Shift+Page Down (ui.md §12). The alternate screen has no history,
// so there it does not take the key, which goes on to the program.
func (w *window) page(up bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil || w.grid.Modes.AltScreen {
		return false
	}
	w.history.Page(up, w.screenRows())
	w.w.Invalidate()
	return true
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
	if drv.On() {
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
	if !drv.On() || len(v.rows) == 0 {
		return
	}
	s := fmt.Sprintf("offset=%d sub=%d top=%q", v.offset, v.sub, rowText(v.rows[0]))
	if s != w.lastView {
		w.lastView = s
		keylogf("view %s", s)
	}
}
