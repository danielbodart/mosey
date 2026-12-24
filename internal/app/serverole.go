package app

import "strings"

// serveFlag selects server mode; serveFlag+"=ROLE" one of its roles
// (server_unix.go). It is parsed on every OS, so that a Windows mosey
// says that it runs no server, and does not take --serve as a host.
const serveFlag = "--serve"

// serveRole reports whether arg selects server mode, and which role: ""
// for the launcher.
func serveRole(arg string) (role string, ok bool) {
	if arg == serveFlag {
		return "", true
	}
	if r, found := strings.CutPrefix(arg, serveFlag+"="); found {
		return r, true
	}
	return "", false
}
