//go:build linux || darwin

package server

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
)

// jump.md §11.1, G20 (6): a connection to the session socket from a
// process of any uid but the user's and root's is closed with no answer.
// The listener plays the other user by admitting a uid that is not ours.
func TestAnotherUsersConnectionToTheUISocketIsClosed(t *testing.T) {
	dir := filepath.Join(runtimeDir(t), "s")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := listenUI(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, err := os.Stat(filepath.Join(dir, "ui.sock"))
	if err != nil || fi.Mode().Perm() != 0o600 || fi.Mode()&os.ModeSocket == 0 {
		t.Fatalf("the socket: %v %v", fi, err)
	}
	l.peers = []int{os.Getuid() + 1, os.Getuid() + 2}
	c, err := net.Dial("unix", l.path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if f, _, err := l.AcceptPeer(); !errors.Is(err, errForeignPeer) {
		if f != nil {
			f.Close()
		}
		t.Fatalf("another user's connection: %v", err)
	}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if n, err := c.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Errorf("the other user read %d bytes, %v; want the connection closed unanswered", n, err)
	}

	// Our own uid is admitted, and its origin is the user.
	l.peers = uiPeers()
	c2, err := net.Dial("unix", l.path)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	f, uid, err := l.AcceptPeer()
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if o, ok := uiOrigin(uid, os.Getuid()); !ok || o != ipc.OriginUser {
		t.Errorf("our own connection's origin: %v, %v", o, ok)
	}
}

// Teardown leaves nothing of the session behind: ui.sock goes before the
// attach socket, which can then remove the session's directory (server.md
// §2.13).
func TestTeardownRemovesTheDirectoryOfASessionWithTheUISocket(t *testing.T) {
	base := filepath.Join(runtimeDir(t), "mosey")
	s := &spawner{log: discardLog()}
	var err error
	if s.attach, err = listenAttach(base, [16]byte{2}); err != nil {
		t.Fatal(err)
	}
	if s.ui, err = listenUI(s.attach.dir); err != nil {
		t.Fatal(err)
	}
	s.uiDone = make(chan struct{})
	s.teardown("test")
	if _, err := os.Stat(s.attach.dir); !os.IsNotExist(err) {
		t.Errorf("the session's directory outlived teardown: %v", err)
	}
}
