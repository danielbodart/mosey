package paste

import (
	"bytes"
	"strings"
)

// The bracketed-paste markers (xterm's ctlseqs, "Bracketed Paste Mode").
const (
	Start = "\x1b[200~"
	End   = "\x1b[201~"
)

// Paste returns the bytes to send for a paste of text. bracketed is the
// program's mode 2004 (screen.Modes.BracketedPaste).
//
// Each step is one pass over the text. The clipboard text can come from a
// web page or the remote program, and Paste runs on the window's paste
// path. Thus a large, crafted paste must not take more than linear time.
func Paste(text string, bracketed bool) []byte {
	out := make([]byte, 0, len(Start)+len(text)+len(End))
	if bracketed {
		out = append(out, Start...)
	}
	body := len(out)
	out = appendNewlines(out, text)
	if bracketed {
		out = append(out[:body], removeMarkers(out[body:])...)
	}
	out = append(out[:body], dropControls(out[body:])...)
	if bracketed {
		out = append(out, End...)
	}
	return out
}

// appendNewlines appends s to out with each LF and each CR LF as one CR,
// which is what the Enter key sends (doc.go).
func appendNewlines(out []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			continue // the LF gives the CR
		}
		if c == '\n' {
			c = '\r'
		}
		out = append(out, c)
	}
	return out
}

// removeMarkers removes every Start and End from b, in place, and returns
// the result. A removal can join the text on each side into a new marker,
// for example "\x1b[20" + End + "1~", and that marker goes too.
//
// It copies one byte at a time. The copy never holds a marker before a
// byte is added, so a new marker can only end at the added byte. Thus it
// checks the end of the copy after each byte and cuts off a marker there.
// Start and End have ESC only as their first byte, so two markers cannot
// overlap. Thus the result is the same as when it removes markers again
// and again until none is left, but it takes one pass.
//
// The same reason shows that no marker can start inside the Start that
// Paste puts before the text, or end inside the End that it puts after it.
func removeMarkers(b []byte) []byte {
	n := 0
	for _, c := range b {
		b[n] = c
		n++
		if bytes.HasSuffix(b[:n], []byte(Start)) || bytes.HasSuffix(b[:n], []byte(End)) {
			n -= len(End)
		}
	}
	return b[:n]
}

// dropControls removes, in place, every C0 control byte other than tab
// and CR, and returns the result. This is xterm's default (doc.go).
// appendNewlines already made each newline into CR.
func dropControls(b []byte) []byte {
	n := 0
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\r' {
			continue
		}
		b[n] = c
		n++
	}
	return b[:n]
}

// QuotePath returns the text to paste for files dropped on the window:
// each path in POSIX shell single quotes, with a space after each one
// (terminal.md §9). With no paths, it returns "".
func QuotePath(paths ...string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteByte('\'')
		// Close the quotes, give the quote with a backslash, and open
		// the quotes again.
		b.WriteString(strings.ReplaceAll(p, "'", `'\''`))
		b.WriteString("' ")
	}
	return b.String()
}
