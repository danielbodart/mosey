package links

import (
	"net/url"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzOpenable checks the gate before the desktop opens a URL that the
// remote program controls (gui-and-platforms.md §3.8): what it accepts
// parses as an http or https URL with a host and no userinfo, in printable
// ASCII. Command gives an opener for exactly those URLs.
func FuzzOpenable(f *testing.F) {
	for _, s := range []string{
		"https://example.com/a?b#c", "HTTP://[::1]:80/", "javascript:alert(1)",
		"file:///etc/passwd", "https://a@b.example/", "https://a.example\\@b.example",
		"https:example.com", "http:///x", "mailto:a@b.example", "https://example.com/\x00",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// The opener gets the URL as one argument, and only what
		// Openable accepts (terminal.md §6).
		cmd, ok := Command("linux", s)
		if ok != Openable(s) || ok && (len(cmd) != 2 || cmd[1] != s) {
			t.Fatalf("Command(%q) = %q, %v, but Openable says %v", s, cmd, ok, Openable(s))
		}
		if !Openable(s) {
			return
		}
		for i := 0; i < len(s); i++ {
			if s[i] <= ' ' || s[i] >= 0x7f || s[i] == '\\' {
				t.Fatalf("Openable(%q) accepts byte %#x", s, s[i])
			}
		}
		scheme, _, _ := strings.Cut(s, ":")
		if !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
			t.Fatalf("Openable(%q) accepts scheme %q", s, scheme)
		}
		u, err := url.Parse(s)
		if err != nil {
			t.Fatalf("Openable(%q) accepts what url.Parse refuses: %v", s, err)
		}
		if u.User != nil || u.Hostname() == "" || u.Opaque != "" {
			t.Fatalf("Openable(%q) accepts userinfo %v, host %q, opaque %q", s, u.User, u.Hostname(), u.Opaque)
		}
	})
}

// cells makes a row from fuzz bytes. Most bytes are one narrow cell. 0x80
// is a wide character and the column it covers, 0x81 is a blank, and 0x82
// gives the next cell an OSC 8 link, so the row has the shapes that the
// screen package can send.
func cells(b []byte, link string) []screen.Cell {
	var row []screen.Cell
	osc8 := false
	for _, c := range b {
		switch {
		case c == 0x80:
			row = append(row, screen.Cell{Text: "語", Width: 2}, screen.Cell{Width: 0})
		case c == 0x81:
			row = append(row, screen.Cell{Width: 1})
		case c == 0x82:
			osc8 = true
			continue
		case c >= 0x80:
			row = append(row, screen.Cell{Text: "é", Width: 1})
		default:
			row = append(row, screen.Cell{Text: string(rune(c)), Width: 1})
		}
		if osc8 {
			row[len(row)-1].Style.Link = link
			osc8 = false
		}
	}
	return row
}

// FuzzDetect checks that link detection on any row never panics and gives
// only openable links inside the row, in order, that match the cells'
// text, and that At agrees with them: every column in a range from At
// gives that same link.
func FuzzDetect(f *testing.F) {
	for _, s := range []string{
		"see https://example.com/a.", "(https://en.wikipedia.org/wiki/Go_(game))",
		"xhttp://a.example", "https://a.example\x80b", "\x82\x82https://b.example",
		"HTTPS://A.EXAMPLE/[x]]", "http://", "https://a@b.example",
		"https://a.example/xy\x82z", "h\x82ttps://a.example/xyz",
	} {
		f.Add([]byte(s), "https://osc8.example/")
	}
	f.Add([]byte("\x82ab"), "mailto:a@b.example")
	f.Fuzz(func(t *testing.T, b []byte, link string) {
		link = screen.SanitizeLink(link)
		row := cells(b, link)
		// A screen row has at most screen.MaxCols cells (the grid refuses
		// wider), so a longer input shows nothing new and only costs time.
		row = row[:min(len(row), screen.MaxCols)]
		found := Detect(row)
		prev := 0
		for _, l := range found {
			if l.Start < prev || l.End <= l.Start || l.End > len(row) {
				t.Fatalf("Detect gives columns %d to %d after %d in a row of %d", l.Start, l.End, prev, len(row))
			}
			prev = l.End
			var text strings.Builder
			for _, c := range row[l.Start:l.End] {
				text.WriteString(c.Text)
			}
			if text.String() != l.URL {
				t.Fatalf("Detect gives %q for cells %q", l.URL, text.String())
			}
			if !Openable(l.URL) || l.OSC8 {
				t.Fatalf("Detect gives %+v, which is not an openable plain-text link", l)
			}
		}
		for _, x := range []int{-1, len(row)} {
			if l, ok := At(row, x); ok {
				t.Fatalf("At(%d) gives %+v outside a row of %d", x, l, len(row))
			}
		}
		// At costs one Detect, which is linear in the row. Call it once
		// per column and compare the results, so that the check is
		// quadratic in the row. Calling At again for each column of each
		// range was cubic: a 860-byte URL row took over 10 s on CI, and
		// the fuzzer killed the worker (nightly run 48601799948).
		at := make([]Link, len(row))
		has := make([]bool, len(row))
		for x := range row {
			at[x], has[x] = At(row, x)
		}
		for x, l := range at {
			if !has[x] {
				continue
			}
			if l.Start > x || x >= l.End || l.Start < 0 || l.End > len(row) {
				t.Fatalf("At(%d) gives columns %d to %d in a row of %d", x, l.Start, l.End, len(row))
			}
			if !Openable(l.URL) {
				t.Fatalf("At(%d) gives %q, which Openable refuses", x, l.URL)
			}
			// The window underlines the range that At gives, so a
			// click anywhere in it must open the same link.
			for y := l.Start; y < l.End; y++ {
				if !has[y] || at[y] != l {
					t.Fatalf("At(%d) gives %+v, but At(%d) gives %+v, %v", x, l, y, at[y], has[y])
				}
			}
		}
	})
}
