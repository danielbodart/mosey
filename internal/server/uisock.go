package server

import "github.com/danielbodart/mosey/internal/ipc"

// The session socket (server.md §2.13, jump.md §11.1): the login shell's
// MOSEY_UI, in the session's private directory beside attach.sock and
// agent.sock. A `mosey B` in the session asks on it to hand B up to the
// attached client (jump.md §12). The spawner accepts each connection,
// measures its origin by SO_PEERCRED, and hands it to proto (ipc.UIConn),
// which reads its lines inside its sandbox; the spawner reads nothing on
// it.
const (
	// uiName is the socket's name in its session's directory.
	uiName = "ui.sock"
	// uiBacklog is the listen backlog [choice: as agentBacklog]: proto
	// serves MaxUIConns at once and closes the rest, so a deeper queue
	// would only hold connections it will close.
	uiBacklog = 16
	// uiEnv names the socket in the shell's environment (server.md
	// §2.5).
	uiEnv = "MOSEY_UI"
)

// uiOrigin is the origin of a connection from a process of uid, for a
// spawner that runs as self (jump.md §11.1, G20 (6)): self is the user,
// 0 is root, and any other uid has none, and is closed. The user wins
// when the spawner runs as root: then the session is root's own.
func uiOrigin(uid, self int) (ipc.Origin, bool) {
	switch uid {
	case self:
		return ipc.OriginUser, true
	case 0:
		return ipc.OriginRoot, true
	}
	return 0, false
}
