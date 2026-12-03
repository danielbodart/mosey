//go:build linux && !mips && !mipsle && !mips64 && !mips64le

package server

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/danielbodart/mosey/internal/userenv"
	"golang.org/x/sys/unix"
)

// shellResets says the shell role works here.
const shellResets = true

// kernelSigsetSize is the size of the kernel's sigset_t, which
// rt_sigaction checks: 64 signals on every Linux architecture but MIPS,
// which this file leaves out.
const kernelSigsetSize = 8

// lastSignal is the highest Linux signal, SIGRTMAX.
const lastSignal = 64

func execShell(args []string, environ userenv.Environ) error {
	if len(args) < 2 {
		return errors.New("the shell role needs a path and an argument vector")
	}
	// An all-zero struct sigaction is SIG_DFL with no flags and an empty
	// mask, in the layout of every architecture. Exec sets a caught
	// signal to SIG_DFL anyway; what matters is a signal that the runtime
	// leaves alone, as an ignored SIGINT or SIGTSTP. The buffer is larger
	// than any struct sigaction.
	var dfl [8]uint64
	for sig := 1; sig <= lastSignal; sig++ {
		if sig == int(syscall.SIGKILL) || sig == int(syscall.SIGSTOP) {
			continue
		}
		_, _, e := unix.RawSyscall6(unix.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&dfl)), 0, kernelSigsetSize, 0, 0)
		if e != 0 {
			return fmt.Errorf("setting signal %d to its default action: %w", sig, e)
		}
	}
	// The mask is per thread, and exec keeps the mask of the thread that
	// calls it. So the thread that clears the mask also does the exec.
	runtime.LockOSThread()
	if err := unix.PthreadSigmask(unix.SIG_SETMASK, &unix.Sigset_t{}, nil); err != nil {
		return fmt.Errorf("clearing the signal mask: %w", err)
	}
	if err := syscall.Exec(args[0], args[1:], environ.List()); err != nil {
		return fmt.Errorf("starting %s: %w", args[0], err)
	}
	return nil
}
