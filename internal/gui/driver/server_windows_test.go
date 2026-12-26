package driver

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/danielbodart/mosey/internal/userenv"
)

var testPipe atomic.Int64

// shortDir is a private directory for the test, and gives the test pipe
// names of its own: pipe names are global on Windows, so a moseygui that
// runs on the machine, or a pipe of the last test that is still open,
// is not found.
func shortDir(t *testing.T) string {
	t.Helper()
	old := pipePrefix
	pipePrefix = fmt.Sprintf(`\\.\pipe\moseygui-driver-test%d-%d-`, os.Getpid(), testPipe.Add(1))
	t.Cleanup(func() { pipePrefix = old })
	return t.TempDir()
}

// This user owns the pipe, and its DACL is protected and has one entry,
// which gives all access to this user's SID alone: no group, no
// administrator, and nothing that is inherited.
func TestThePipeIsTheUsersAlone(t *testing.T) {
	s, _, _ := serve(t)
	me, err := userSID(windows.CurrentProcess())
	if err != nil {
		t.Fatal(err)
	}
	c, err := dialPath(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sd, err := windows.GetSecurityInfo(c.(*pipeConn).h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	// Both sides go through the same SDDL writer, because it writes some
	// SIDs as aliases: the built-in Administrator (RID 500), the user on
	// CI's runner, comes out as LA, not as its S-1-5-21-... form.
	want, err := windows.SecurityDescriptorFromString("O:" + me.String() + "D:P(A;;FA;;;" + me.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	if got := sd.String(); got != want.String() {
		t.Errorf("the pipe's descriptor is %s, want %s", got, want)
	}
}

// A pipe of the same name made first, by another program or another
// user, makes Listen fail, so moseygui never serves on a pipe that it
// does not own.
func TestAPipeThatIsThereAlreadyIsRefused(t *testing.T) {
	dirs := userenv.Dirs{Runtime: shortDir(t)}
	s, err := Listen(dirs, 7)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s2, err := Listen(dirs, 7); err == nil {
		s2.Close()
		t.Fatal("a second pipe of the same name was made")
	} else if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_PIPE_BUSY) {
		t.Logf("the second Listen failed with %v", err)
	}
}

// The client reads the pipe's owner, which is this user. The server's
// check, by impersonation, runs on every connection of the other tests:
// a refused client gets no reply.
func TestTheClientFindsThePipeItsUsers(t *testing.T) {
	s, _, _ := serve(t)
	c, err := dialPath(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !ownedByMe(c.(*pipeConn).h) {
		t.Error("the client did not find the pipe its user's")
	}
	if !samePeerOfPipe(t, s) {
		t.Error("the server refused this user's client")
	}
}

// samePeerOfPipe connects to s and says whether s answers.
func samePeerOfPipe(t *testing.T, s *Server) bool {
	t.Helper()
	status, _, _ := client(userenv.Dirs{}, "", "-socket", s.Path(), "tree")
	return status == 0
}

func TestOnlyPipesOfTheDriversNameAreFound(t *testing.T) {
	s, dirs, _ := serve(t)
	paths, pids := sockets(dirs)
	if len(paths) != 1 || paths[0] != s.Path() || pids[0] != "4242" {
		t.Fatalf("sockets = %q %q", paths, pids)
	}
	if !strings.HasPrefix(s.Path(), `\\.\pipe\`) {
		t.Errorf("the pipe is %s", s.Path())
	}
}
