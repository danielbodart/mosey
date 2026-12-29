package links

import (
	"net/url"
	"strings"

	"github.com/danielbodart/mosey/internal/screen"
)

// Link is a link on a row: the URL and the columns it covers, from Start
// to End, End not included.
type Link struct {
	URL        string
	Start, End int
	// OSC8 is true when the program set the link with OSC 8, and false when
	// Detect found it in the text.
	OSC8 bool
}

// At is the link that column x of row has, and false when it has none or
// x is outside the row. An OSC 8 link wins over a detected URL, because
// Detect ends a URL at a cell with an OSC 8 link. An OSC 8 link that
// Openable refuses (mailto, for example) gives no link (G15: other schemes
// do nothing).
func At(row []screen.Cell, x int) (Link, bool) {
	if x < 0 || x >= len(row) {
		return Link{}, false
	}
	if uri := row[x].Style.Link; uri != "" {
		if !Openable(uri) {
			return Link{}, false
		}
		// The link covers the run of cells round x that carry the same URI.
		start, end := x, x+1
		for start > 0 && row[start-1].Style.Link == uri {
			start--
		}
		for end < len(row) && row[end].Style.Link == uri {
			end++
		}
		return Link{URL: uri, Start: start, End: end, OSC8: true}, true
	}
	for _, l := range Detect(row) {
		if l.Start <= x && x < l.End {
			return l, true
		}
	}
	return Link{}, false
}

// Detect finds the plain-text http and https URLs in row, in column order.
// It looks at one row only: a URL that wraps onto the next row ends at the
// edge.
//
// A URL starts with "http://" or "https://", in any case, where the column
// before it is not a letter or a digit. It continues while each cell holds
// one URL character (urlByte) and has no OSC 8 link. Then trim removes trailing punctuation and
// unbalanced closing brackets from its end, as GNOME VTE and kitty
// document for their URL matching.
func Detect(row []screen.Cell) []Link {
	// Each column becomes one byte: its character when the cell holds one
	// URL character, and 0 when it does not. Thus a byte index is a column.
	// A wide cell, the column it covers, a blank and any non-ASCII text all
	// become 0, so they end a URL. A cell with an OSC 8 link also becomes
	// 0: At gives that cell its OSC 8 link, or no link when Openable
	// refuses it. Thus every column in a detected range has the same link,
	// and the underline and a click agree (G15).
	text := make([]byte, len(row))
	for x, c := range row {
		if c.Style.Link == "" && len(c.Text) == 1 && c.Width == 1 && urlByte(c.Text[0]) {
			text[x] = c.Text[0]
		}
	}
	var found []Link
	for x := 0; x < len(text); {
		n := schemeAt(text, x)
		if n == 0 || (x > 0 && alnum(text[x-1])) {
			x++
			continue
		}
		end := x + n
		for end < len(text) && text[end] != 0 {
			end++
		}
		end = x + len(trim(string(text[x:end])))
		if u := string(text[x:end]); end > x+n && Openable(u) {
			found = append(found, Link{URL: u, Start: x, End: end})
			x = end
			continue
		}
		x += n
	}
	return found
}

// schemeAt is the length of "http://" or "https://" at text[x:], in any
// case, or 0.
func schemeAt(text []byte, x int) int {
	for _, p := range []string{"https://", "http://"} {
		if len(text)-x >= len(p) && strings.EqualFold(string(text[x:x+len(p)]), p) {
			return len(p)
		}
	}
	return 0
}

// urlByte says whether b can be part of a plain-text URL: printable ASCII
// except the characters that RFC 3986 Appendix C says delimit a URI in
// text (space, '"', '<', '>'), and the backtick that Markdown and shells
// put round a URL.
func urlByte(b byte) bool {
	return b > ' ' && b < 0x7f && strings.IndexByte("\"<>`", b) < 0
}

func alnum(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9'
}

// trim removes from the end of u what is more probably prose than URL: the
// punctuation that ends a sentence or a quote, and a closing bracket with
// no opening bracket in u. Thus "(see https://a.example/x)." gives
// "https://a.example/x", but "https://a.example/A_(b)" keeps its ")".
//
// It counts each bracket once and keeps the counts as it removes bytes, so
// a long row of ")" costs linear time, not quadratic.
func trim(u string) string {
	const closers, openers = ")]}", "([{"
	// open[i] - shut[i] is how many of openers[i] have no closers[i] in u.
	var open, shut [3]int
	for i := 0; i < len(u); i++ {
		if k := strings.IndexByte(openers, u[i]); k >= 0 {
			open[k]++
		} else if k := strings.IndexByte(closers, u[i]); k >= 0 {
			shut[k]++
		}
	}
	for u != "" {
		last := u[len(u)-1]
		if k := strings.IndexByte(closers, last); k >= 0 && shut[k] > open[k] {
			shut[k]--
		} else if strings.IndexByte(".,:;!?'*", last) < 0 {
			return u
		}
		u = u[:len(u)-1]
	}
	return u
}

// Openable says whether the window may open uri: an absolute http or https
// URL with a host (G15). The remote program controls uri
// (gui-and-platforms.md §3.8), so this refuses all else:
//
//   - any other scheme, such as javascript:, file: or a custom handler;
//   - any byte that is not printable ASCII, so that no space, control or
//     look-alike character hides what the link opens;
//   - userinfo, as in "https://bank.example@evil.example", which looks
//     like one host and opens another (RFC 3986 §7.6);
//   - a backslash, which browsers read as '/' (WHATWG URL Standard), so
//     that Go and the browser can find different hosts;
//   - more than screen.MaxLink bytes (D27).
func Openable(uri string) bool {
	if uri == "" || len(uri) > screen.MaxLink {
		return false
	}
	for i := 0; i < len(uri); i++ {
		if b := uri[i]; b <= ' ' || b >= 0x7f || b == '\\' {
			return false
		}
	}
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	// url.Parse gives the scheme in lower case (RFC 3986 §3.1).
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Opaque == "" && u.User == nil && u.Hostname() != ""
}
