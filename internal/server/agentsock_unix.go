//go:build linux || darwin

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// peerListener is a SOCK_STREAM socket that the spawner makes in the
// session's private directory and hands each connection of to proto: the
// agent socket (server.md §2.7) and the session socket (§2.13). proto may
// not make, bind or accept on a filesystem socket, so the spawner does.
type peerListener struct {
	f    *os.File
	path string
	// what names the socket in errors.
	what string
	// peers are the uids admitted (agentPeers, uiPeers); any other is
	// closed unanswered. A test sets them to play another user.
	peers  []int
	closed atomic.Bool
}

// agentListener is the spawner's agent socket (server.md §2.7).
type agentListener = peerListener

// listenAgent listens on dir/agent.sock (server.md §2.7).
func listenAgent(dir string) (*agentListener, error) {
	return listenPeers(dir, agentName, "agent", agentBacklog, agentPeers())
}

// listenPeers listens on dir/name: SOCK_STREAM, bound under a temporary
// name and renamed once it listens, so a socket at the final name always
// accepts, mode 0600, in a directory the caller made and that is checked
// private here.
func listenPeers(dir, name, what string, backlog int, peers []int) (*peerListener, error) {
	if err := checkPrivateDir(dir); err != nil {
		return nil, err
	}
	l := &peerListener{path: filepath.Join(dir, name), what: what, peers: peers}
	fd, err := socket(unix.AF_UNIX, unix.SOCK_STREAM, true)
	if err != nil {
		return nil, fmt.Errorf("making the %s socket: %w", what, err)
	}
	tmp := l.path + ".tmp"
	err = unix.Bind(fd, &unix.SockaddrUnix{Name: tmp})
	if err == nil {
		err = unix.Listen(fd, backlog)
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, l.path)
	}
	if err != nil {
		unix.Close(fd)
		os.Remove(tmp)
		return nil, fmt.Errorf("listening on the %s socket: %w", what, err)
	}
	l.f = os.NewFile(uintptr(fd), l.path)
	return l, nil
}

// agentPeers are the uids whose processes may use the agent socket: this
// user's, and root's (agent.md §4.1). sshd's forwarded socket is guarded
// by its file mode alone, which root passes, so `sudo -E ssh-add -l`
// works under ssh -A; root can reach this user's processes and files
// anyway, so refusing it would protect nothing. The attach socket stays
// this user's alone (samePeer): a resume is not something root does on
// the user's behalf. The uid is the kernel's own, as in samePeer.
func agentPeers() []int { return []int{os.Getuid(), 0} }

// Accept returns the next connection from an admitted uid, in
// non-blocking mode so proto can wrap it inside its sandbox (ipc.AgentConn,
// ipc.UIConn). One from any other uid is closed unanswered and reported
// as errForeignPeer. Once closed it returns an error that is os.ErrClosed.
func (l *peerListener) Accept() (*os.File, error) {
	f, _, err := l.AcceptPeer()
	return f, err
}

// AcceptPeer is Accept, with the uid of the process that connected.
func (l *peerListener) AcceptPeer() (*os.File, int, error) {
	raw, err := l.f.SyscallConn()
	if err != nil {
		return nil, 0, err
	}
	var nfd int
	var aerr error
	err = raw.Read(func(fd uintptr) bool {
		nfd, aerr = accept(int(fd))
		return aerr != unix.EAGAIN
	})
	if err == nil {
		err = aerr
	}
	if err != nil {
		if l.closed.Load() {
			return nil, 0, fmt.Errorf("the %s socket: %w", l.what, os.ErrClosed)
		}
		return nil, 0, err
	}
	uid, err := admit(nfd, l.peers)
	if err != nil {
		unix.Close(nfd)
		return nil, 0, err
	}
	return os.NewFile(uintptr(nfd), l.what), uid, nil
}

// Close stops accepting and removes the socket.
func (l *peerListener) Close() error {
	l.closed.Store(true)
	os.Remove(l.path)
	return l.f.Close()
}
