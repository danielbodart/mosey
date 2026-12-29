package main

import (
	"io"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/mouse"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/selection"
)

// textType is the MIME type of the text that Gio writes and reads on the
// clipboard and the primary selection.
const textType = "application/text"

// selectState is the text selection (terminal.md §3) and the clipboard work it
// leaves for the frame. Only the event loop's goroutine uses it.
type selectState struct {
	sel    selection.Selection
	clicks selection.Clicks
	// dragging is set from a left press that stays in the window to its
	// release: the moves between them extend the selection.
	dragging bool
	// primary is the text for the primary selection, when want is set.
	primary string
	want    bool
}

// localMouse takes a press, a drag or a release that stays in the window
// (terminal.md §3, §4): the left button selects, and the middle button pastes
// the primary selection. A Ctrl+click on a link and the right button go
// to linkPress (links.go). at is the toolkit's time of the event.
//
// A row number is the history's (scrollback.Source), so a selection can
// start and end on history rows while the view is scrolled up (terminal.md §2).
func (w *window) localMouse(e mouse.Event, at time.Duration) {
	if w.linkPress(e) {
		return
	}
	s := &w.selecting
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return
	}
	p := selection.Pos{Row: w.viewRow(), Col: e.Col}
	switch {
	case e.Kind == mouse.Press && e.Button == mouse.Left:
		s.sel.Start(p, s.clicks.Press(p, at))
		s.dragging = true
	case e.Kind == mouse.Motion && s.dragging:
		s.sel.Extend(p)
	case e.Kind == mouse.Release && e.Button == mouse.Left && s.dragging:
		s.sel.Extend(p)
		s.dragging = false
		// Each new selection goes to the primary selection, and the
		// clipboard does not change (terminal.md §3). A click that selected
		// nothing leaves the primary selection as it was.
		if t := s.sel.Text(w.source()); t != "" {
			s.primary, s.want = t, true
		}
	case e.Kind == mouse.Press && e.Button == mouse.Middle:
		w.pasting.readPrimary = true
	}
}

// pointerReset forgets a drag that lost its release.
func (w *window) pointerReset() {
	w.selecting.dragging = false
	w.selecting.clicks.Reset()
}

// writePrimary puts a new selection's text in the primary selection
// (terminal.md §3). The frame runs it (clipboardWork in paste.go).
func (w *window) writePrimary(gtx layout.Context) {
	s := &w.selecting
	if s.want {
		keylogf("primary bytes=%d", len(s.primary))
		gtx.Execute(clipboard.WriteCmd{Type: textType, Data: io.NopCloser(strings.NewReader(s.primary)), Primary: true})
		s.primary, s.want = "", false
	}
}

// copySelection copies the selection to the clipboard. The local action
// copy, which the built-in layouts bind to Ctrl+Shift+C (ui.md §12), and
// the menu's Copy come here (terminal.md §3), both through linking.copyWant.
func (w *window) copySelection(gtx layout.Context) {
	s := &w.selecting
	w.mu.Lock()
	t := ""
	active := w.grid != nil && s.sel.Active()
	if active {
		t = s.sel.Text(w.source())
	}
	w.mu.Unlock()
	if active {
		keylogf("copy bytes=%d", len(t))
		if t != "" {
			gtx.Execute(clipboard.WriteCmd{Type: textType, Data: io.NopCloser(strings.NewReader(t))})
		}
	}
}

// selectionSpan is the cells to draw as selected in src, if any. The
// caller holds w.mu.
func (w *window) selectionSpan(src scrollback.Source) (selection.Span, bool) {
	s := &w.selecting.sel
	if src.G == nil || !s.Active() {
		return selection.Span{}, false
	}
	s.Keep(src.Bounds())
	return s.Span(src)
}
