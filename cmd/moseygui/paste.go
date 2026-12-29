package main

import (
	"io"
	"strings"

	"gioui.org/io/clipboard"
	"gioui.org/io/transfer"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/paste"
)

// uriListType is the MIME type of a file drop. The Gio fork gives each
// drop as a text/uri-list (RFC 2483), on each platform (G14).
const uriListType = "text/uri-list"

// pasteState is the paste work that this frame's events leave for the
// frame (terminal.md §3, §9). Only the event loop's goroutine uses it.
type pasteState struct {
	// readClipboard asks for the clipboard's text, and readPrimary for
	// the primary selection's text, to paste it. The local action paste
	// (keymap.go) sets readClipboard.
	readClipboard bool
	readPrimary   bool
	// toField says that the clipboard's text goes into the TextField
	// that the keys type into, not to the program (ui.md §5.6 rule 4).
	toField bool
}

// clipboardWork runs the clipboard commands that this frame's events
// left. It pastes the text that a read of the clipboard or the primary
// selection brings, and the paths of a file drop.
func (w *window) clipboardWork(gtx layout.Context, tag *int) {
	w.writePrimary(gtx)
	w.writeProgramClip(gtx)
	if w.linking.copyWant {
		w.copySelection(gtx)
		w.linking.copyWant = false
	}
	p := &w.pasting
	// A field's copy, and its Ctrl+V (caret.go).
	w.uiDraw.writeFieldClip(gtx)
	if w.uiDraw.fieldClip.read {
		w.uiDraw.fieldClip.read = false
		p.readClipboard, p.toField = true, true
	}
	if p.readClipboard {
		gtx.Execute(clipboard.ReadCmd{Tag: tag})
		p.readClipboard = false
	}
	if p.readPrimary {
		gtx.Execute(clipboard.ReadCmd{Tag: tag, Primary: true})
		p.readPrimary = false
	}
	for {
		// The window's tag covers the whole window (loop in window.go),
		// so a drop anywhere on it comes here.
		ev, ok := gtx.Event(
			transfer.TargetFilter{Target: tag, Type: textType},
			transfer.TargetFilter{Target: tag, Type: uriListType},
		)
		if !ok {
			return
		}
		e, ok := ev.(transfer.DataEvent)
		if !ok {
			continue // a drop's InitiateEvent and CancelEvent
		}
		r := e.Open()
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			continue
		}
		switch e.Type {
		case textType:
			if p.toField {
				p.toField = false
				if w.fieldPaste(&w.uiDraw.uiWidgets, b) {
					w.w.Invalidate()
					continue
				}
			}
			w.paste(string(b))
		case uriListType:
			// The path is quoted for the shell (terminal.md §9).
			paths := paste.DropPaths(string(b))
			keylogf("drop paths=%d", len(paths))
			if len(paths) > 0 {
				w.paste(paste.QuotePath(paths...))
			}
		}
	}
}

// writeProgramClip puts a program's clipboard write (OSC 52) in the
// system clipboard, as a terminal does for the client
// (internal/gui/clipwrite). Only the latest write of a frame is made.
// The harness reads the clipboard after the key log line
// (scripts/gui-smoke.sh).
func (w *window) writeProgramClip(gtx layout.Context) {
	w.mu.Lock()
	text, want := w.progClip, w.progClipWant
	w.progClip, w.progClipWant = "", false
	w.mu.Unlock()
	if want {
		keylogf("program clipboard bytes=%d", len(text))
		gtx.Execute(clipboard.WriteCmd{Type: textType, Data: io.NopCloser(strings.NewReader(text))})
	}
}

// paste sends text to the program as a paste: through the paste filter,
// in bracketed paste when the program asks for it (terminal.md §3).
// Ctrl+Shift+V, a middle-click and a file drop all come here.
func (w *window) paste(text string) {
	keylogf("paste bytes=%d", len(text))
	w.activity()
	w.toProgram(paste.Paste(text, w.modes().BracketedPaste))
}
