package pty

import (
	"bufio"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// setTermios is the ioctl that writes termios on Linux.
	setTermios = unix.TCSETS
	// inputQueue is the ioctl that says how many bytes of input wait.
	inputQueue = unix.TIOCINQ
)

// The home through a real pty: the login shell is its own foreground job,
// and ForegroundHome reads HOME from its environment, not this process's.
func TestForegroundHomeReadsTheForegroundLeadersEnvironment(t *testing.T) {
	m, s := openPTY(t, Size{80, 24})
	if _, err := ForegroundHome(m); err == nil {
		t.Fatal("a pty with no foreground job has a home")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(t.TempDir(), "far home")
	p, err := Shell{Path: self, Dir: "/", Env: []string{"MOSEY_PTY_SHELL=1", "HOME=" + home}}.Start(s)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	m.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := bufio.NewReader(m).ReadString('\n'); err != nil {
		t.Fatalf("reading the shell: %v", err)
	}
	got, err := ForegroundHome(m)
	m.Write([]byte("\n"))
	p.Wait()
	if err != nil || got != home {
		t.Fatalf("home %q, %v; want %q", got, err, home)
	}
}
