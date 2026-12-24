//go:build unix

package driver

import (
	"os"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

func TestTheSocketIsTheUsersAlone(t *testing.T) {
	s, dirs, _ := serve(t)
	fi, err := os.Stat(s.Path())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", fi, err)
	}
	di, err := os.Stat(SocketDir(dirs))
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", di, err)
	}
}

func TestADirectoryThatOthersCanReachIsRefused(t *testing.T) {
	dirs := userenv.Dirs{Runtime: shortDir(t)}
	if err := os.Mkdir(SocketDir(dirs), 0o755); err != nil {
		t.Fatal(err)
	}
	if s, err := Listen(dirs, 1); err == nil {
		s.Close()
		t.Fatal("a directory of mode 0755 was taken")
	}
}

// shortDir is a private directory under /tmp, not $TMPDIR: on macOS
// $TMPDIR is long enough that the socket's path would not fit in
// sun_path (server.md §10 [M]).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "drv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}
