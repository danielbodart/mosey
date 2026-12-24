package agent

import (
	"context"
	"net"
	"strings"
)

// DialPath connects to the user's agent at path: a Windows named pipe
// when path has a pipe prefix (isPipePath), else a unix socket. A Windows
// client finds its agent on the ssh-agent service's pipe
// (userenv.WindowsAgentPipe) [D: Dan, 2026-12-24]. An agent that is not
// there gives an error that is fs.ErrNotExist for a pipe; the callers
// take any error as no agent, as ssh does
// [M: OpenSSH_for_Windows_9.5p2, 2026-12-24: ssh-add -l with the service
// stopped says "No such file or directory"].
func DialPath(ctx context.Context, path string) (net.Conn, error) {
	if isPipePath(path) {
		return dialPipe(ctx, path)
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", path)
}

// isPipePath says whether path names a Windows named pipe: \\.\pipe\NAME,
// or the same with /, in any case [Microsoft: "Pipe Names", Win32 docs].
// A unix socket path starts with / and one /, so it is never a pipe.
func isPipePath(path string) bool {
	for _, prefix := range []string{`\\.\pipe\`, `//./pipe/`} {
		if len(path) > len(prefix) && strings.EqualFold(path[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}
