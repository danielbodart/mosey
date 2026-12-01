package paste

import "strings"

// The bracketed-paste markers (xterm's ctlseqs, "Bracketed Paste Mode").
const (
	Start = "\x1b[200~"
	End   = "\x1b[201~"
)

// Paste returns the bytes to send for a paste of text. bracketed is the
// program's mode 2004 (screen.Modes.BracketedPaste).
func Paste(text string, bracketed bool) []byte {
	text = newlines(text)
	if !bracketed {
		return []byte(text)
	}
	text = removeMarkers(text)
	out := make([]byte, 0, len(Start)+len(text)+len(End))
	out = append(out, Start...)
	out = append(out, text...)
	return append(out, End...)
}

// newlines makes each LF and each CR LF into one CR, which is what the
// Enter key sends (doc.go).
func newlines(s string) string {
	if !strings.Contains(s, "\n") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\r")
	return strings.ReplaceAll(s, "\n", "\r")
}

// removeMarkers removes every Start and End from s. A removal can join
// the text on each side into a new marker, for example "\x1b[20" + End +
// "1~", so it repeats until neither is left. Each pass makes s shorter,
// so the loop ends.
//
// Start and End have ESC only as their first byte. Thus no marker can
// start inside the Start that Paste puts before the text, or end inside
// the End that it puts after it.
func removeMarkers(s string) string {
	for strings.Contains(s, Start) || strings.Contains(s, End) {
		s = strings.ReplaceAll(s, Start, "")
		s = strings.ReplaceAll(s, End, "")
	}
	return s
}

// QuotePath returns the text to paste for files dropped on the window:
// each path in POSIX shell single quotes, with a space after each one
// (§3.6). With no paths, it returns "".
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
