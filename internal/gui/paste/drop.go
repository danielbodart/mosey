package paste

import (
	"net/url"
	"strings"
)

// DropPaths returns the paths in the text/uri-list of a file drop
// (RFC 2483 §5), in order, for QuotePath (terminal.md §9). The Gio fork gives a
// drop in that format on each platform (G14).
//
// A local file URI, "file:///path" or "file://localhost/path", gives its
// path with the %-escapes decoded. Another line, for example an http URL
// that a browser drops, stays as it is. GNOME Terminal also pastes it so.
// The list ends each line with CR LF, but DropPaths also takes a bare LF.
// It skips blank lines and the comment lines that start with "#".
func DropPaths(list string) []string {
	var paths []string
	for line := range strings.Lines(list) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" || line[0] == '#' {
			continue
		}
		paths = append(paths, dropPath(line))
	}
	return paths
}

// dropPath is the path of one URI of a drop, or the URI itself when it
// is not a local file with a path.
func dropPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil ||
		(u.Host != "" && u.Host != "localhost") || u.Path == "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return uri
	}
	return u.Path
}
