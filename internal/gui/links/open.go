package links

// Command is the program and its arguments that open uri on the platform
// goos (a runtime.GOOS value), and false when the window must not open
// it. The window runs the program directly, never through a shell, so no
// byte of uri is ever shell syntax (§3.6).
//
// It refuses what Openable refuses: G15 allows http and https only, and
// uri comes from the remote program (§3.8). An openable uri starts with
// "http", so the opener never reads it as an option.
//
// xdg-open is the opener of the freedesktop.org desktops (xdg-utils), and
// open is the opener of macOS (its man page, open(1)). Other platforms
// have no opener in v1.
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
