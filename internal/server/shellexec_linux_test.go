package server

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func init() { roleChildren["signals-off"] = childSignalsOff }

// childSignalsOff ignores SIGINT and SIGTSTP and blocks SIGINT and
// SIGUSR1, then execs its arguments. So they start as a background job
// of bash does, with SIGINT ignored, and with a mask that a parent can
// leave. Exec keeps all of it. Go unblocks SIGINT in its own threads but
// gives the blocked mask back to what os/exec starts; SIGUSR1 it leaves
// blocked everywhere.
func childSignalsOff() error {
	signal.Ignore(syscall.SIGINT, syscall.SIGTSTP)
	// The mask is the thread's: exec on the same thread that set it.
	runtime.LockOSThread()
	var set unix.Sigset_t
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGUSR1} {
		set.Val[(int(sig)-1)/64] |= 1 << ((uint(sig) - 1) % 64)
	}
	if err := unix.PthreadSigmask(unix.SIG_BLOCK, &set, nil); err != nil {
		return fmt.Errorf("blocking signals: %w", err)
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, roleChildEnv+"=") })
	return syscall.Exec(os.Args[1], os.Args[1:], env)
}

// The shell role gives the program it starts no ignored and no blocked
// signal, whatever it was started with itself (GO8).
func TestTheShellRoleStartsTheShellWithEverySignalAtItsDefault(t *testing.T) {
	grep, err := exec.LookPath("grep")
	if err != nil {
		t.Skip("no grep to read /proc/self/status with")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, self, "--serve="+shellRole, grep, "grep", "^Sig[BI]", "/proc/self/status")
	cmd.Env = append(os.Environ(), roleChildEnv+"=signals-off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "SigBlk:\t0000000000000000\nSigIgn:\t0000000000000000\n"
	if string(out) != want {
		t.Errorf("the shell started with\n%s\nwant\n%s", out, want)
	}
}

// GO8 (docs/plans/gui-and-platforms.md §8): a server started with SIGINT
// ignored and blocked still gives its shell SIGINT at its default, so
// Ctrl+C stops a cat. Without the reset, cat takes the ^C as text.
func TestCtrlCStopsACatWhenTheServerStartsWithSIGINTOff(t *testing.T) {
	needsEverything(t)
	if testing.Short() {
		t.Skip("builds and runs the real binary")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := serveArgv(t, []string{self, buildMosey(t, ""), "--serve"}, roleChildEnv+"=signals-off")
	s.waitFor("a prompt", func(sc string) bool { return strings.TrimSpace(sc) != "" })
	// The shell's answer comes after its line editor has given up the
	// tty, so what is typed next goes to cat, not to the line editor.
	s.typeKeys("echo cat-$((6*7)); cat\r")
	s.waitFor("the shell's answer", func(sc string) bool { return strings.Contains(sc, "cat-42") })
	// The tty echoes the line and cat prints it again: two lines say cat
	// is running and reading.
	s.typeKeys("cat-is-here\r")
	s.waitFor("cat's copy", func(sc string) bool { return strings.Count(sc, "cat-is-here") == 2 })
	s.typeKeys("\x03")
	// The tty drops what is typed with the ^C, so wait for the prompt:
	// the last line that is not blank ends in $ or #, as every default
	// prompt does. Before the ^C, that line is cat's copy.
	s.waitFor("a prompt after cat", func(sc string) bool {
		last := strings.TrimSpace(sc)
		last = last[strings.LastIndexByte(last, '\n')+1:]
		return strings.HasSuffix(last, "$") || strings.HasSuffix(last, "#")
	})
	// Worked out by the shell, so the answer is not the echo or cat.
	s.typeKeys("echo after-$((6*7))\r")
	s.waitFor("the shell's answer", func(sc string) bool { return strings.Contains(sc, "after-42") })
	s.typeKeys("exit\r")
	s.waitForEnd()
}
