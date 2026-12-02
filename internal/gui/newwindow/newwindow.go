package newwindow

import (
	"net/url"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/hostname"
)

// Facts is what the window knows about where its shell is.
type Facts struct {
	// Cwd is the grid's OSC 7 URI, or "". The remote program writes it.
	Cwd string
	// Container is the grid's container name. A path in a container
	// need not exist outside it.
	Container string
	// FarRemote is the grid's FarRemote: a nested client's host. A
	// program in the session can write it.
	FarRemote string
	// Remote is the client's own remote host, as the user typed it, or
	// "" for this machine.
	Remote string
	// Here is this machine's host name.
	Here string
	// Server is the grid's Host: the name of the machine the mosey server
	// runs on, as the server measured it (docs/spec/screen.md §4.10).
	Server string
}

// Launch is how to start the new moseygui process.
type Launch struct {
	// Args is moseygui's arguments, after the program name.
	Args []string
	// From is the value of MOSEY_FROM, or "" for none. The process must
	// lead its own session, or mosey ignores it (§9.2.4).
	From string
	// Dir is the working directory, or "" to keep the window's own. The
	// caller uses it only if it is a directory on this machine.
	Dir string
}

// desktop is the desktop entry's arguments (cmd/moseygui/moseygui.desktop):
// a new session, which stops when it closes at an idle prompt. With
// MOSEY_FROM, mosey ignores -close-if-idle for the remote host (§9.2.4).
var desktop = []string{"-new", "-close-if-idle"}

// For is the launch for a new window from f.
func For(f Facts) Launch {
	host, dir, ok := bootstrap.ParseFrom(f.Cwd)
	if !ok {
		host, dir = "", ""
	}
	if f.Remote != "" && f.Server != "" && strings.EqualFold(host, f.Server) {
		// The shell is on the server's machine, which the user reached by
		// the name they typed. The machine's own name may not resolve
		// from here, so the new window uses the typed name.
		host = ""
	}
	if ok && !bootstrap.SameHost(host, f.Here) {
		// The shell names another host, as after ssh to a host whose
		// shell writes OSC 7: this is Console's MOSEY_FROM.
		return Launch{Args: desktop, From: f.Cwd}
	}
	if host != "" && !strings.EqualFold(host, bootstrap.LocalDestination) {
		// The shell names this machine.
		return Launch{Args: desktop, Dir: dir}
	}
	// The shell names no host, or "localhost": it is on the host that
	// the session or a nested client reached, or here.
	far := ""
	switch {
	case hostname.Valid(f.FarRemote):
		far = f.FarRemote
	case f.Remote != "" && !strings.HasPrefix(f.Remote, "-"):
		far = f.Remote
	}
	if f.Container != "" {
		dir = ""
	}
	if far == "" {
		return Launch{Args: desktop, Dir: dir}
	}
	return remote(far, dir)
}

// remote is the launch for the host far, in dir if it is not "". A host
// that is a plain hostname goes in MOSEY_FROM, so that dir is implicit:
// if it is gone, the session starts in home (§9.2.4). Another host, such
// as user@host, goes on the command line, and the session starts in home.
func remote(far, dir string) Launch {
	if dir != "" && hostname.Valid(far) {
		from := "file://" + far + (&url.URL{Path: dir}).EscapedPath()
		if h, d, ok := bootstrap.ParseFrom(from); ok && h == far && d == dir {
			return Launch{Args: desktop, From: from}
		}
	}
	// After "--", mosey reads ssh's options and then DESTINATION; far
	// does not start with "-", so it is DESTINATION (bootstrap.md §2).
	return Launch{Args: []string{"-new", "--", far}}
}
