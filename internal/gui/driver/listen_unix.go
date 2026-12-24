//go:build unix

package driver

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Listen makes the driver's socket for the moseygui with process id pid:
// mode 0600, in a directory of mode 0700 that this user owns.
func Listen(d userenv.Dirs, pid int) (*Server, error) {
	dir := SocketDir(d)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("making the driver's directory: %w", err)
	}
	if err := checkPrivate(dir); err != nil {
		return nil, err
	}
	path := SocketPath(d, pid)
	// A socket with this name is a dead process's: pids are not
	// reused while their process runs.
	os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listening on the driver's socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, fmt.Errorf("listening on the driver's socket: %w", err)
	}
	s := newServer()
	s.ln, s.path = ln, path
	s.remove = func() { os.Remove(path) }
	return s, nil
}

// SocketDir is where the driver's sockets are: a directory of the user's
// own in the runtime directory, or in the temporary one where there is
// no runtime directory (macOS). userenv.Dirs's Temp is never "".
func SocketDir(d userenv.Dirs) string {
	base := d.Runtime
	if base == "" {
		base = d.Temp
	}
	return filepath.Join(base, "moseygui-driver")
}

// SocketPath is the socket of the moseygui with process id pid.
func SocketPath(d userenv.Dirs, pid int) string {
	return filepath.Join(SocketDir(d), strconv.Itoa(pid)+".sock")
}

// sockets is the path and the pid of each socket in the directory, for
// the client to try.
func sockets(d userenv.Dirs) (paths, pids []string) {
	paths, _ = filepath.Glob(filepath.Join(SocketDir(d), "*.sock"))
	for _, p := range paths {
		pids = append(pids, strings.TrimSuffix(filepath.Base(p), ".sock"))
	}
	return paths, pids
}

// dialPath connects to the socket at path.
func dialPath(path string) (net.Conn, error) { return net.Dial("unix", path) }

// checkPrivate refuses a directory that is a link, that another user
// owns, or that others can reach. The owner comes from the kernel, so
// the uid to compare does too (AGENTS.md, Style).
func checkPrivate(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("checking the driver's directory: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return fmt.Errorf("the driver's directory %s is not a directory", dir)
	case !ok || int(st.Uid) != os.Getuid():
		return fmt.Errorf("the driver's directory %s is owned by someone else", dir)
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("the driver's directory %s has mode %#o, not 0700", dir, fi.Mode().Perm())
	}
	return nil
}

// samePeer says whether the process at the other end of c runs as this
// user. The uid is the kernel's own (ipc.PeerUID), as for the session
// socket; on a platform with no peer credentials it is never so.
func samePeer(conn net.Conn) bool {
	c, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	uid, perr := -1, error(nil)
	if err := raw.Control(func(fd uintptr) { uid, perr = ipc.PeerUID(int(fd)) }); err != nil || perr != nil {
		return false
	}
	return uid == os.Getuid()
}

// alive says whether the process pid runs.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
