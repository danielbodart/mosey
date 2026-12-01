package main

import (
	"io"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/mouse"
	"github.com/danielbodart/mosey/internal/gui/paste"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/selection"
)

// textType is the MIME type of the text that Gio writes and reads on the
// clipboard and the primary selection.
const textType = "application/text"

// selectState is the text selection (§3.3) and the clipboard work it
// leaves for the frame. Only the event loop's goroutine uses it.
type selectState struct {
	sel    selection.Selection
	clicks selection.Clicks
	// dragging is set from a left press that stays in the window to its
	// release: the moves between them extend the selection.
	dragging bool
	// primary is the text for the primary selection, when want is set.
	// readPrimary asks for the primary selection's text, to paste it.
	primary     string
	want        bool
	readPrimary bool
	// copyKey is set from Ctrl+Shift+C's press to its release, so that
	// neither goes to the program.
	copyKey bool
}

// localMouse takes a press, a drag or a release that stays in the window
// (§3.3, §3.4): the left button selects, and the middle button pastes
// the primary selection. at is the toolkit's time of the event.
//
// A row number is the history's (scrollback.Source), so a selection can
// start and end on history rows while the view is scrolled up (§3.2).
func (w *window) localMouse(e mouse.Event, at time.Duration) {
	s := &w.selecting
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.grid == nil {
		return
	}
	p := selection.Pos{Row: w.history.Top() + uint64(max(e.Row, 0)), Col: e.Col}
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
		// clipboard does not change (§3.3). A click that selected
		// nothing leaves the primary selection as it was.
		if t := s.sel.Text(w.source()); t != "" {
			s.primary, s.want = t, true
		}
	case e.Kind == mouse.Press && e.Button == mouse.Middle:
		s.readPrimary = true
	}
}

// pointerReset forgets a drag that lost its release.
func (w *window) pointerReset() {
	w.selecting.dragging = false
	w.selecting.clicks.Reset()
}

// clipboardWork runs the clipboard commands that this frame's events left,
// and takes the text that a read of the primary selection brings.
func (w *window) clipboardWork(gtx layout.Context, tag *int) {
	s := &w.selecting
	if s.want {
		keylogf("primary bytes=%d", len(s.primary))
		gtx.Execute(clipboard.WriteCmd{Type: textType, Data: io.NopCloser(strings.NewReader(s.primary)), Primary: true})
		s.primary, s.want = "", false
	}
	if s.readPrimary {
		gtx.Execute(clipboard.ReadCmd{Tag: tag, Primary: true})
		s.readPrimary = false
	}
	for {
		ev, ok := gtx.Event(transfer.TargetFilter{Target: tag, Type: textType})
		if !ok {
			return
		}
		e, ok := ev.(transfer.DataEvent)
		if !ok || e.Type != textType {
			continue
		}
		r := e.Open()
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			continue
		}
		w.paste(string(b))
	}
}

// paste sends text to the program as a paste: through the paste filter,
// in bracketed paste when the program asks for it (§3.3). Ctrl+Shift+V
// and a file drop come here too when they are connected.
func (w *window) paste(text string) {
	keylogf("paste bytes=%d", len(text))
	w.toProgram(paste.Paste(text, w.modes().BracketedPaste))
}

// copyShortcut takes Ctrl+Shift+C (§3.3), which copies the selection to
// the clipboard. It is true when the event is that key's press, repeat or
// release, which then does not go to the program.
func (w *window) copyShortcut(gtx layout.Context, e key.Event) bool {
	s := &w.selecting
	if e.Name != "C" {
		return false
	}
	if e.State == key.Release {
		was := s.copyKey
		s.copyKey = false
		return was
	}
	if !e.Modifiers.Contain(key.ModCtrl|key.ModShift) || e.Modifiers&(key.ModAlt|key.ModSuper|key.ModCommand) != 0 {
		return false
	}
	if !s.copyKey {
		s.copyKey = true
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
	return true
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
