package newwindow

import (
	"fmt"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// The actions of a sessions list (ui.md §7.1). The host's proto builds
// the list (internal/server's SessionsAttach and SessionsNew), and these
// are the names that moseygui acts on, and the only ones.
const (
	// SessionsAttach is a press on a session's row. Its context names
	// the session as "session", bound to the row's value (ui.md §10).
	SessionsAttach = "attach"
	// SessionsNew is a press on the list's fixed "New session" row.
	SessionsNew = "new"
)

// ForSessionsPress is the launch for a press on the sessions list of
// host, with the action name and the session that its context names
// [D: Dan, 2026-12-16, option C]. The new moseygui makes its own SSH
// login and its own agent approval, as a start from the desktop does:
// the list's connection stays as it is (ui.md §7.1).
//
//   - attach: `-s NAME HOST`, which attaches to the session NAME.
//   - new: `-new HOST`, a new session with a generated name.
//
// Every word comes from the wire or from the hosts list, so each is held
// to its grammar before it goes on the command line: a session name to
// bootstrap.ValidSessionName, which starts with a letter or a digit,
// and a host to sshconfig.ValidHost, which does not start with "-". So
// no word is read as an option (bootstrap.md §2). Anything else is
// refused, and Refused says why, for the log.
func ForSessionsPress(host, action, session string) Launch {
	if !sshconfig.ValidHost(host) || strings.HasPrefix(host, "-") {
		return Launch{Refused: fmt.Sprintf("the host %q is not one", host)}
	}
	switch action {
	case SessionsAttach:
		if !bootstrap.ValidSessionName(session) {
			return Launch{Refused: fmt.Sprintf("the session name %q is not one", session)}
		}
		return Launch{Args: []string{"-s", session, host}}
	case SessionsNew:
		return Launch{Args: []string{"-new", host}}
	}
	return Launch{Refused: fmt.Sprintf("the action %q is not one of the sessions list's", action)}
}
