package main

import (
	"image"
	"image/color"
	"log"
	"math"
	"os/exec"
	"runtime"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/gui/cursor"
	"github.com/danielbodart/mosey/internal/gui/decor"
	"github.com/danielbodart/mosey/internal/gui/links"
	"github.com/danielbodart/mosey/internal/gui/menu"
	"github.com/danielbodart/mosey/internal/gui/mouse"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Links (G15, terminal.md §6) and the right-click menu (terminal.md §3).
// The logic is in internal/gui/links and internal/gui/menu
// (gui-and-platforms.md §3.8). This file connects them to the window's
// events and drawing.
//
// G15: "Ctrl+click opens a link. The URL shows when the pointer is on it.
// Other schemes do nothing." A Ctrl+click is a click that stays in the
// window (mouse.Route): while the program has the mouse, Ctrl+Shift+click
// opens a link, as Shift+click selects (terminal.md §4). Thus the window never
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
	n := w.viewRow()
	if w.underBar(n) {
		return links.Link{}, false
	}
	r, ok := w.history.Line(w.grid, n)
	if !ok || r.Missed > 0 {
		return links.Link{}, false
	}
	return links.At(r.Cells, e.Col)
}

// linkPress takes a press that stays in the window, if it is for a link
// or the menu: a Ctrl+click on a link opens it (G15), and a right-click
// opens the menu (terminal.md §3). It is false when the press is for the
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
			openLink(l.URL, w.env.Environ, false)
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
	mt := w.th().Menu
	sh := menu.Shape{Pad: float32(mt.Pad), Row: float32(mt.Row), Gap: int(mt.Gap)}
	ls.menu = menu.Open(at.X, at.Y, link, w.cellW, float32(w.cellH), float32(w.winSize.X), float32(w.winSize.Y), sh)
	ls.open, ls.url = true, url
	if drv.On() {
		names := make([]string, len(ls.menu.Items))
		for i, it := range ls.menu.Items {
			names[i] = it.String()
		}
		m := ls.menu
		keylogf("menu open items=%s at %v,%v size %vx%v pad %v row %v", strings.Join(names, ","), m.X, m.Y, m.W, m.H, m.Pad, m.Row)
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
		openLink(url, w.env.Environ, false)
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
// (terminal.md §6). It runs with environ, the environment main read less
// MOSEY_FROM. The window does not wait for the opener. On Windows the
// shell opens it (links.Open), with no program of moseygui's own.
//
// A Button's openUrl comes here too (runCall), by the same policy. hidden
// says that the URL may hold what the user typed in an obscured
// TextField, so no log shows it (ui.md §5.6).
func openLink(uri string, environ userenv.Environ, hidden bool) {
	shown := uri
	if hidden {
		shown = "(hidden)"
	}
	if runtime.GOOS == "windows" {
		if !links.ShellOpenable(uri) {
			keylogf("link refused")
			return
		}
		keylogf("link open url=%q", shown)
		go func() {
			if err := links.Open(uri); err != nil {
				log.Printf("moseygui: opening the link %q: %v", shown, err)
			}
		}()
		return
	}
	argv, ok := links.Command(runtime.GOOS, uri)
	if !ok {
		keylogf("link refused")
		return
	}
	keylogf("link open url=%q", shown)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = environ.List()
	if err := cmd.Start(); err != nil {
		log.Printf("moseygui: opening the link %q: %v", shown, err)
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
	col, _ := mouse.Cell(p.pos.X, p.pos.Y, w.cellW, float32(w.cellH), cols, len(v.rows))
	// The row under the pointer, while the view rests between rows too
	// (terminal.md §2): it may be the row above the view.
	n := w.history.RowAt(p.pos.Y, w.cellH, len(v.rows))
	if w.underBar(n) {
		return
	}
	r, ok := w.history.Line(v.g, n)
	if !ok || r.Missed > 0 {
		return
	}
	v.link, v.linked = links.At(r.Cells, col)
	v.linkRow = int(int64(n - v.top))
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

// drawLinkLine underlines the link under the pointer (G15).
func (w *window) drawLinkLine(gtx layout.Context, v view) {
	if !v.linked {
		return
	}
	cell := w.cells(v.link.Start, v.linkRow, v.link.End-v.link.Start)
	t := cursor.Thickness(w.cellH, gtx.Metric.PxPerDp, v.th.LineRatio)
	for _, rect := range decor.Lines(cell, decor.Single, t) {
		paint.FillShape(gtx.Ops, v.th.Foreground, clip.Rect(rect).Op())
	}
}

// drawLinkBar shows the URL of the link under the pointer on a bar
// (G15). The bar is on the bottom row, as browsers show a link's URL. It
// moves to the top row when the link or the search bar is on the bottom
// row, so that it covers neither.
func (w *window) drawLinkBar(gtx layout.Context, v view) {
	if !v.linked {
		return
	}
	cols, _ := v.g.Size()
	y := len(v.rows) - 1
	if v.linkRow == y || v.finding {
		y = 0
	}
	text := " " + links.Status(v.link.URL, max(cols-2, 0)) + " "
	st := cellStyle{Fg: v.th.Foreground, Bg: v.th.Selection}
	n := min(len(text), cols)
	paint.FillShape(gtx.Ops, st.Bg, clip.Rect(w.cells(0, y, n)).Op())
	w.drawText(gtx, run{x: 0, w: n, style: st, text: []byte(text[:n])}, y)
}

// menuDim is the shortcuts' colour: fg at menu.shortcut-alpha.
func menuDim(fg color.NRGBA, a float64) color.NRGBA {
	fg.A = uint8(math.Round(float64(fg.A) * a))
	return fg
}

// drawMenu draws the open menu over everything else, in the theme's
// menu.* colours over terminal.selection: a rounded box with a margin
// round its rows, each label at the left and its shortcut at the right.
// The row under the pointer is lighter, so the user sees what a click
// runs.
func (w *window) drawMenu(gtx layout.Context) {
	ls := &w.linking
	if !ls.open {
		return
	}
	th := w.th()
	mt := th.Menu
	m := ls.menu
	r := int(m.Pad)
	box := image.Rect(int(m.X), int(m.Y), int(m.X+m.W), int(m.Y+m.H))
	edge := gtx.Dp(unit.Dp(float32(mt.EdgeWidth)))
	drop := int(mt.ShadowOffset * float64(edge))
	paint.FillShape(gtx.Ops, mt.Shadow, clip.UniformRRect(box.Add(image.Pt(0, drop)), r).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, mt.Edge, clip.UniformRRect(box, r).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Selection, clip.UniformRRect(box.Inset(edge), max(r-edge, 0)).Op(gtx.Ops))
	_, hover, hit := m.At(w.pointer.pos.X, w.pointer.pos.Y)
	for i, it := range m.Items {
		x0, y0, x1, y1 := m.RowRect(i)
		if hit && i == hover {
			row := image.Rect(int(x0), int(y0), int(x1), int(y1))
			paint.FillShape(gtx.Ops, mt.Hover, clip.UniformRRect(row, r/2).Op(gtx.Ops))
		}
		// The text is one cell high, in the middle of its row.
		y := y0 + (m.Row-float32(w.cellH))/2
		label, key := it.String(), it.Shortcut()
		w.drawTextAt(gtx, run{w: len(label), style: cellStyle{Fg: th.Foreground}, text: []byte(label)}, f32.Pt(m.LabelX(), y))
		w.drawTextAt(gtx, run{w: len(key), style: cellStyle{Fg: menuDim(th.Foreground, mt.ShortcutAlpha)}, text: []byte(key)}, f32.Pt(m.ShortcutX(it), y))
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

// runCall is the press of an action in A2UI's functionCall form on the
// surface seq, from a Button or a key: no event goes to the owner [A2UI
// a2ui_protocol.md, "Local actions"]. open is the URL that its openUrl
// call gave (view.Node.Local), which opens as a Ctrl+click on a terminal
// link opens, by the same policy and with no question (openLink): A2UI's
// openUrl "Opens a URL in a browser", and a click on a link does the same
// (B9). err says why the call failed: the press then does nothing. A
// call to another function opens nothing.
func (w *window) runCall(d *uiWidgets, seq uint64, open string, err error, source, how string) {
	if err != nil {
		uilogf("surface %s id=%d source=%s call not run: %v", how, seq, a2ui.LogID(source), err)
		return
	}
	keylogf("surface %s id=%d source=%s call", how, seq, a2ui.LogID(source))
	if open != "" {
		openLink(open, w.env.Environ, d.drawn[seq].obscured)
	}
}
