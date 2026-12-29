package titlebar

import (
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLine is the most bytes of each piece of text in the bar: the title,
// the container name and the directory. It is screen.MaxTitle's cap,
// because the bar shows them as a title (docs/spec/screen.md §4). The bar
// is one window wide, so a longer piece shows no more.
const MaxLine = 256

// ellipsis marks the place where text was cut.
const ellipsis = "…"

// zwj is U+200D ZERO WIDTH JOINER. It joins emoji sequences and moves no
// text, but alone it draws nothing.
const zwj = '\u200d'

// printable says whether the bar may draw r. It takes unicode.IsPrint,
// which drops every control, every format character (bidi overrides,
// isolates and marks among them: Trojan Source, CVE-2021-42574) and the
// line and paragraph separators. clean adds back the zero width joiner,
// but only where it joins two visible runes.
func printable(r rune) bool { return unicode.IsPrint(r) }

// visible says whether r draws something: printable and not a space.
func visible(r rune) bool { return r != ' ' && printable(r) }

// clean keeps only what printable allows. It turns every other space
// (U+00A0 and the rest of category Zs) into U+0020, trims spaces at the
// ends, and drops invalid UTF-8. It keeps one zero width joiner between
// two visible runes and drops all others. So a title made only of
// joiners is empty, and a run of joiners is one joiner.
func clean(s string) string {
	kept := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == utf8.RuneError && n == 1:
		case unicode.Is(unicode.Zs, r):
			kept = append(kept, ' ')
		case printable(r) || r == zwj:
			kept = append(kept, r)
		}
	}
	var b strings.Builder
	last := ' '
	for i := 0; i < len(kept); i++ {
		r := kept[i]
		if r == zwj {
			for i+1 < len(kept) && kept[i+1] == zwj {
				i++
			}
			if !visible(last) || i+1 == len(kept) || !visible(kept[i+1]) {
				continue
			}
		}
		b.WriteRune(r)
		last = r
	}
	return strings.TrimSpace(b.String())
}

// Text is s made safe to draw: clean, and then cut to MaxLine bytes on a
// rune boundary, with an ellipsis at the end where it was cut.
func Text(s string) string {
	s = clean(s)
	if len(s) <= MaxLine {
		return s
	}
	cut := MaxLine - len(ellipsis)
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

// tail is s made safe to draw as Text makes it, but cut at the start: the
// end of a path is the part that tells where the shell is.
func tail(s string) string {
	s = clean(s)
	if len(s) <= MaxLine {
		return s
	}
	cut := len(s) - (MaxLine - len(ellipsis))
	for !utf8.RuneStart(s[cut]) {
		cut++
	}
	return ellipsis + s[cut:]
}

// Directory is the directory line for an OSC 7 URI (file://host/path).
// It is "" for a URI that is empty or that it cannot read. A path in the
// home starts with "~".
//
// home is the grid's Home: the server measured it from the environment of
// the far keyboard's program (docs/spec/screen.md §4.9). The path and the
// home then come from the same side, so home applies whatever host the
// URI names: a container or a remote host has a host name of its own.
//
// homes is the fallback when home is "", for a server that does not
// measure it. It maps a host, in lower case, to its home directory. The
// client fills it only with homes it knows. In a local session, it knows
// its own home, under "", "localhost" and its host name. In a remote
// session, "" and "localhost" are the remote host, so the local home must
// not be under them. A host with no entry shows its full path (terminal.md §1).
func Directory(uri, home string, homes map[string]string) string {
	host, ok := uriHost(uri)
	if !ok {
		return ""
	}
	rest := uri[len("file://"):]
	path, err := url.PathUnescape(rest[strings.IndexByte(rest, '/'):])
	if err != nil {
		return ""
	}
	if home == "" {
		home = homes[strings.ToLower(host)]
	}
	return tail(tilde(path, home))
}

// CwdHost is the host that an OSC 7 URI names, cleaned with HopName, or
// "" when it names none: no host, "localhost", a URI that Directory
// cannot read, or a name that cleans to nothing. The shell writes it, so
// it is a claim (frame.TerminalFacts).
func CwdHost(uri string) string {
	h, ok := uriHost(uri)
	if !ok || strings.EqualFold(h, "localhost") {
		return ""
	}
	return HopName(h)
}

// CwdOwnHost says whether an OSC 7 URI that Directory can read names no
// host or "localhost": the shell's own machine.
func CwdOwnHost(uri string) bool {
	h, ok := uriHost(uri)
	return ok && (h == "" || strings.EqualFold(h, "localhost"))
}

// uriHost is the host of an OSC 7 URI (file://host/path), percent-decoded
// and not yet cleaned. ok is false for a URI that Directory cannot read.
func uriHost(uri string) (string, bool) {
	const scheme = "file://"
	if len(uri) < len(scheme) || !strings.EqualFold(uri[:len(scheme)], scheme) {
		return "", false
	}
	rest := uri[len(scheme):]
	slash := strings.IndexByte(rest, '/')
	if slash < 0 {
		return "", false
	}
	host, err := url.PathUnescape(rest[:slash])
	if err != nil {
		return "", false
	}
	return host, true
}

// tilde writes home as "~" at the start of path, as a shell prompt does.
func tilde(path, home string) string {
	home = strings.TrimRight(home, "/")
	if home == "" {
		// No home, or the root: "~" would hide nothing useful.
		return path
	}
	if path == home || path == home+"/" {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// Homes is the homes map for Directory, from what the client knows.
// remote is the client's own remote fact: in a remote session, ""
// and "localhost" are the far host, so the local home is under no
// host. In a local session, the local home is under "", "localhost" and
// the host name in lower case. An empty home gives no map: a path then
// shows in full.
func Homes(remote bool, home, host string) map[string]string {
	if remote || home == "" {
		return nil
	}
	m := map[string]string{"": home, "localhost": home}
	if host != "" {
		m[strings.ToLower(host)] = home
	}
	return m
}

// Fit is the subtitle that fits in max pixels, where width gives the
// width of a text in pixels. A subtitle that fits is whole. Else the
// directory loses its start, not its end, which tells where the shell
// is: the container name stays, and "…" takes the place of what was cut
// (terminal.md §1). The cut falls before a "/" if a whole last part of the path
// fits, so the line shows whole names; else it keeps as much of the
// last name as fits. If not even the name and "…" fit, the subtitle is
// whole, and the drawing cuts its end.
func (h Header) Fit(max int, width func(string) int) string {
	if h.Subtitle == "" || h.dir == "" || width(h.Subtitle) <= max {
		return h.Subtitle
	}
	prefix := ""
	if h.name != "" {
		prefix = h.name + separator
	}
	if width(prefix+ellipsis) > max {
		return h.Subtitle
	}
	dir := strings.TrimPrefix(h.dir, ellipsis)
	fits := func(i int) bool { return width(prefix+ellipsis+dir[i:]) <= max }
	// The cuts, from the longest end to the shortest: each rune start,
	// and apart from them each "/" that starts a part.
	var runes, slashes []int
	for i := range dir {
		if i == 0 {
			continue
		}
		runes = append(runes, i)
		if dir[i] == '/' {
			slashes = append(slashes, i)
		}
	}
	// The width grows with the text kept, so the first cut that fits
	// keeps the most.
	if i, ok := first(slashes, fits); ok {
		return prefix + ellipsis + dir[i:]
	}
	if i, ok := first(runes, fits); ok {
		return prefix + ellipsis + dir[i:]
	}
	return prefix + ellipsis
}

// top is the top line for app and title, both made safe: "app · title",
// as herdr shows an agent (terminal.md §1.6, "Program status"). A part that
// is "" goes with its separator. A title that is the app, but for case,
// shows once, as the title. part and rest are the two parts that the line
// has at the end, for FitTitle: rest is "" when the line has one part.
func top(app, title string) (line, part, rest string) {
	switch {
	case app == "" || strings.EqualFold(app, title):
		return title, title, ""
	case title == "":
		return app, app, ""
	}
	return app + separator + title, app, title
}

// FitTitle is the top line that fits in max pixels, where width gives
// the width of a text in pixels. A line that fits is whole. Else the
// title loses its end, and "…" takes the place of what was cut: the app
// stays whole (it is at most statusmark.MaxApp runes). If not even
// "app · …" fits, the line is the app alone, and the drawing cuts its
// end. A line with one part is whole, and the drawing cuts its end.
func (h Header) FitTitle(max int, width func(string) int) string {
	if h.title == "" || width(h.Title) <= max {
		return h.Title
	}
	prefix := h.app + separator
	if width(prefix+ellipsis) > max {
		return h.app
	}
	// A cut must not leave a space or a lone joiner before the "…".
	cut := func(i int) string { return prefix + strings.TrimRight(h.title[:i], " ‍") + ellipsis }
	// The cuts, from the longest title to the shortest: each rune start.
	var cuts []int
	for i := range h.title {
		if i > 0 {
			cuts = append(cuts, i)
		}
	}
	slices.Reverse(cuts)
	if i, ok := first(cuts, func(i int) bool { return width(cut(i)) <= max }); ok {
		return cut(i)
	}
	return prefix + ellipsis
}

// first is the first of cuts, in ascending order, for which fits holds,
// found by bisection: fits holds for every cut after one for which it
// holds.
func first(cuts []int, fits func(int) bool) (int, bool) {
	lo, hi := 0, len(cuts)
	for lo < hi {
		mid := (lo + hi) / 2
		if fits(cuts[mid]) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if lo == len(cuts) {
		return 0, false
	}
	return cuts[lo], true
}
