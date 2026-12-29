package links

import "strings"

// Command is the program and its arguments that open uri on the platform
// goos (a runtime.GOOS value), and false when the window must not open
// it. The window runs the program directly, never through a shell, so no
// byte of uri is ever shell syntax (terminal.md §6).
//
// It refuses what Openable refuses: G15 allows http and https only, and
// uri comes from the remote program (gui-and-platforms.md §3.8). An
// openable uri starts with "http", so the opener never reads it as an
// option.
//
// xdg-open is the opener of the freedesktop.org desktops (xdg-utils), and
// open is the opener of macOS (its man page, open(1)). Windows has no
// opener program: Open asks the shell there (open_windows.go). Other
// platforms have no opener in v1.
func Command(goos, uri string) ([]string, bool) {
	if !Openable(uri) {
		return nil, false
	}
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly":
		return []string{"xdg-open", uri}, true
	case "darwin":
		return []string{"open", uri}, true
	}
	return nil, false
}

// ShellOpenable says whether Open may give uri to the Windows shell:
// what Openable takes, less a uri with a double quote. The shell puts
// the URL into the browser's registered command line, often as "%1"
// (Firefox's is -url "%1"), so a quote in it would end that argument
// and start another. RFC 3986 §2 has no '"' in a URI, so no valid link
// is lost.
func ShellOpenable(uri string) bool {
	return Openable(uri) && !strings.ContainsRune(uri, '"')
}

// Status is the text that shows uri while the pointer is on its link
// (G15), cut to at most cols characters. A cut URL ends in "...", so the
// user sees that more follows. An openable uri is printable ASCII, so one
// byte is one cell.
func Status(uri string, cols int) string {
	if len(uri) <= cols {
		return uri
	}
	if cols <= 3 {
		return uri[:max(cols, 0)]
	}
	return uri[:cols-3] + "..."
}
