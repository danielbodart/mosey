package main

import (
	"io"

	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"

	"github.com/danielbodart/mosey/internal/gui/paste"
)

// uriListType is the MIME type of a file drop. The Gio fork gives each
// drop as a text/uri-list (RFC 2483), on each platform (G14).
const uriListType = "text/uri-list"

// pasteState is the paste work that this frame's events leave for the
// frame (§3.3, §3.6). Only the event loop's goroutine uses it.
type pasteState struct {
	// readClipboard asks for the clipboard's text, and readPrimary for
	// the primary selection's text, to paste it.
	readClipboard bool
	readPrimary   bool
	// pasteKey is set from Ctrl+Shift+V's press to its release, so that
	// neither goes to the program.
	pasteKey bool
}

// clipboardWork runs the clipboard commands that this frame's events
// left. It pastes the text that a read of the clipboard or the primary
// selection brings, and the paths of a file drop.
func (w *window) clipboardWork(gtx layout.Context, tag *int) {
	w.writePrimary(gtx)
	if w.linking.copyWant {
		w.copySelection(gtx)
		w.linking.copyWant = false
	}
	p := &w.pasting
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
			w.paste(string(b))
		case uriListType:
			// The path is quoted for the shell (§3.6).
			paths := paste.DropPaths(string(b))
			keylogf("drop paths=%d", len(paths))
			if len(paths) > 0 {
				w.paste(paste.QuotePath(paths...))
			}
		}
	}
}

// paste sends text to the program as a paste: through the paste filter,
// in bracketed paste when the program asks for it (§3.3). Ctrl+Shift+V,
// a middle-click and a file drop all come here.
func (w *window) paste(text string) {
	keylogf("paste bytes=%d", len(text))
	w.activity()
	w.toProgram(paste.Paste(text, w.modes().BracketedPaste))
}

// pasteShortcut takes Ctrl+Shift+V (§3.3), which pastes the clipboard. It
// is true when the event is that key's press, repeat or release, which
// then does not go to the program. A held key pastes once.
func (w *window) pasteShortcut(e key.Event) bool {
	p := &w.pasting
	if e.Name != "V" {
		return false
	}
	if e.State == key.Release {
		was := p.pasteKey
		p.pasteKey = false
		return was
	}
	if !e.Modifiers.Contain(key.ModCtrl|key.ModShift) || e.Modifiers&(key.ModAlt|key.ModSuper|key.ModCommand) != 0 {
		return false
	}
	if !p.pasteKey {
		p.pasteKey = true
		p.readClipboard = true
	}
	return true
}
