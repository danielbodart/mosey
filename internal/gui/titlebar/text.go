package titlebar

import (
	"net/url"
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
// It is "" for a URI that is empty or that it cannot read.
//
// homes maps a host, in lower case, to its home directory. A path in that
// home starts with "~". The client fills it only with homes it knows. In a
// local session, it knows its own home, under "", "localhost" and its host
// name. In a remote session, "" and "localhost" are the remote host, so
// the local home must not be under them. A host with no entry shows its
// full path (§3.1).
func Directory(uri string, homes map[string]string) string {
	const scheme = "file://"
	if len(uri) < len(scheme) || !strings.EqualFold(uri[:len(scheme)], scheme) {
		return ""
	}
	rest := uri[len(scheme):]
	slash := strings.IndexByte(rest, '/')
	if slash < 0 {
		return ""
	}
	host, err := url.PathUnescape(rest[:slash])
	if err != nil {
		return ""
	}
	path, err := url.PathUnescape(rest[slash:])
	if err != nil {
		return ""
	}
	if home, ok := homes[strings.ToLower(host)]; ok {
		path = tilde(path, home)
	}
	return tail(path)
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
