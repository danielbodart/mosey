package main

import (
	"image"
	"log"
	"os/exec"
	"runtime"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/danielbodart/mosey/internal/gui/links"
	"github.com/danielbodart/mosey/internal/gui/menu"
	"github.com/danielbodart/mosey/internal/gui/mouse"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// Links (G15, §3.6) and the right-click menu (§3.3). The logic is in
// internal/gui/links and internal/gui/menu (§3.8). This file connects
// them to the window's events and drawing.
//
// G15: "Ctrl+click opens a link. The URL shows when the pointer is on it.
// Other schemes do nothing." A Ctrl+click is a click that stays in the
// window (mouse.Route): while the program has the mouse, Ctrl+Shift+click
// opens a link, as Shift+click selects (§3.4). Thus the window never
// takes a click that the program asked for.

// linkState is the right-click menu and the link work that it leaves for
// the frame. Only the event loop's goroutine uses it.
type linkState struct {
	// open is set while the menu shows. url is the link that was under
	// the pointer when it opened, for Open link.
	open bool
	menu menu.Menu
	url  string
	// copyWant asks the frame to copy the selection (menu.Copy).
	copyWant bool
	// hovered is the URL that the key log showed last.
	hovered string
}

// linkUnder is the link at the cell of e, which is a cell of the view.
func (w *window) linkUnder(e mouse.Event) (links.Link, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return links.Link{}, false
	}
	r, ok := w.history.Line(w.grid, w.history.Top()+uint64(max(e.Row, 0)))
	if !ok || r.Missed > 0 {
		return links.Link{}, false
	}
	return links.At(r.Cells, e.Col)
}

// linkPress takes a press that stays in the window, if it is for a link
// or the menu: a Ctrl+click on a link opens it (G15), and a right-click
// opens the menu (§3.3). It is false when the press is for the
// selection. The tracker gives the press's release to the window too,
// where it does nothing, because no drag started.
func (w *window) linkPress(e mouse.Event) bool {
	if e.Kind != mouse.Press {
		return false
	}
	switch {
	case e.Button == mouse.Left && e.Mod&mouse.Ctrl != 0:
		l, ok := w.linkUnder(e)
		if ok {
			openLink(l.URL)
		}
		return ok
	case e.Button == mouse.Right:
		l, ok := w.linkUnder(e)
		w.openMenu(ok, l.URL)
		return true
	}
	return false
}

// openMenu shows the menu at the pointer. link says that the pointer is
// on the link url, which adds Open link.
func (w *window) openMenu(link bool, url string) {
	ls := &w.linking
	at := w.pointer.pos
	ls.menu = menu.Open(at.X, at.Y, link, w.cellW, float32(w.cellH), float32(w.winSize.X), float32(w.winSize.Y))
	ls.open, ls.url = true, url
	if keylog {
		names := make([]string, len(ls.menu.Items))
		for i, it := range ls.menu.Items {
			names[i] = it.String()
		}
		m := ls.menu
		keylogf("menu open items=%s at %v,%v size %vx%v", strings.Join(names, ","), m.X, m.Y, m.W, m.H)
	}
}

// closeMenu hides the menu.
func (w *window) closeMenu() {
	if w.linking.open {
		w.linking.open, w.linking.url = false, ""
		keylogf("menu closed")
	}
}

// menuPress takes a press while the menu shows: a left press on an item
// runs it, and every press closes the menu. It is true when it took the
// press, which then does not go to the program or the selection.
func (w *window) menuPress(b pointer.Buttons, at f32.Point) bool {
	ls := &w.linking
	if !ls.open {
		return false
	}
	it, _, hit := ls.menu.At(at.X, at.Y)
	url := ls.url
	w.closeMenu()
	if !hit || b != pointer.ButtonPrimary {
		return true
	}
	keylogf("menu %v", it)
	switch it {
	case menu.Copy:
		ls.copyWant = true
	case menu.Paste:
		w.pasting.readClipboard = true
	case menu.OpenLink:
		openLink(url)
	}
	return true
}

// menuKey takes a key press while the menu shows. Escape closes the menu
// and goes no further. Another key closes the menu and goes on as usual.
func (w *window) menuKey(e key.Event) bool {
	if !w.linking.open || e.State != key.Press || modifierKey(e.Name) {
		return false
	}
	w.closeMenu()
	return e.Name == key.NameEscape
}

// openLink opens uri in the desktop's browser. links.Command gives the
// opener only for a URL that links.Openable accepts (G15), and the
// opener runs with no shell, so the URL is one argument and nothing else
// (§3.6). The window does not wait for the opener.
func openLink(uri string) {
	argv, ok := links.Command(runtime.GOOS, uri)
	if !ok {
		keylogf("link refused")
		return
	}
	keylogf("link open url=%q", uri)
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := cmd.Start(); err != nil {
		log.Printf("moseygui: opening the link %q: %v", uri, err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// hoverLink finds the link under the pointer for v, which snapshot is
// making. The caller holds w.mu.
func (w *window) hoverLink(v *view) {
	p := &w.pointer
	if !p.inside || w.linking.open || len(v.rows) == 0 {
		return
	}
	cols, _ := v.g.Size()
	col, row := mouse.Cell(p.pos.X, p.pos.Y, w.cellW, float32(w.cellH), cols, len(v.rows))
	r := v.rows[row]
	if r.Missed > 0 {
		return
	}
	v.link, v.linked = links.At(r.Cells, col)
	v.linkRow = row
}

// logLink logs the link under the pointer when it changes, for the
// harness (scripts/gui-smoke.sh).
func (w *window) logLink(v view) {
	url := ""
	if v.linked {
		url = v.link.URL
	}
	if url != w.linking.hovered {
		w.linking.hovered = url
		keylogf("link hover url=%q", url)
	}
}

// drawLink underlines the link under the pointer and shows its URL on a
// bar (G15). The bar is on the bottom row, as browsers show a link's
// URL. It moves to the top row when the link or the search bar is on the
// bottom row, so that it covers neither.
func (w *window) drawLink(gtx layout.Context, v view) {
	if !v.linked {
		return
	}
	rect := w.cells(v.link.Start, v.linkRow, v.link.End-v.link.Start)
	rect.Min.Y = rect.Max.Y - 2
	rect.Max.Y--
	paint.FillShape(gtx.Ops, theme.Foreground, clip.Rect(rect).Op())

	cols, _ := v.g.Size()
	y := len(v.rows) - 1
	if v.linkRow == y || v.finding {
		y = 0
	}
	text := " " + links.Status(v.link.URL, max(cols-2, 0)) + " "
	st := cellStyle{fg: theme.Foreground, bg: theme.Selection}
	n := min(len(text), cols)
	paint.FillShape(gtx.Ops, st.bg, clip.Rect(w.cells(0, y, n)).Op())
	w.drawText(gtx, run{x: 0, w: n, style: st, text: []byte(text[:n])}, y)
}

// drawMenu draws the open menu over everything else. The item under the
// pointer has the search match's colours, so the user sees what a click
// runs.
func (w *window) drawMenu(gtx layout.Context) {
	ls := &w.linking
	if !ls.open {
		return
	}
	m := ls.menu
	_, hover, hit := m.At(w.pointer.pos.X, w.pointer.pos.Y)
	box := image.Rect(int(m.X), int(m.Y), int(m.X+m.W), int(m.Y+m.H))
	paint.FillShape(gtx.Ops, theme.Selection, clip.Rect(box).Op())
	itemH := m.H / float32(len(m.Items))
	for i, it := range m.Items {
		st := cellStyle{fg: theme.Foreground, bg: theme.Selection}
		y := m.Y + float32(i)*itemH
		if hit && i == hover {
			st.fg, st.bg = theme.Background, theme.Match
			paint.FillShape(gtx.Ops, st.bg, clip.Rect(image.Rect(int(m.X), int(y), int(m.X+m.W), int(y+itemH))).Op())
		}
		label := it.String()
		w.drawTextAt(gtx, run{w: len(label), style: st, text: []byte(label)}, f32.Pt(m.X+m.Pad, y))
	}
}

// pointerCursor is the pointer's shape: the text cursor while the mouse
// selects text, and the arrow while the program has the mouse. Thus the
// user sees where a click goes. On a link that a Ctrl+click opens, it is
// the hand, as on a link in a browser.
func pointerCursor(m screen.Modes, link bool) pointer.Cursor {
	switch {
	case m.Mouse != screen.MouseOff:
		return pointer.CursorDefault
	case link:
		return pointer.CursorPointer
	}
	return pointer.CursorText
}
