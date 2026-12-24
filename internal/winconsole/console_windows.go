package winconsole

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ReadConsoleInputW, GetConsoleProcessList and FreeConsole are not in
// golang.org/x/sys/windows v0.50.0, so they are loaded here.
// NewLazySystemDLL loads only from the system directory, so no DLL in
// the working directory can stand in for kernel32.
var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procReadConsoleInputW     = kernel32.NewProc("ReadConsoleInputW")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
)

// emptyWait is how long Wait sleeps when the console handle was
// signalled but the queue is empty. The handle can stay signalled with
// no record in it, and a loop that waits again at once would spin
// [choice: 10 ms is shorter than a key repeat].
const emptyWait = 10 * time.Millisecond

// Input is a console input handle with a stop event: Wait returns when
// there are records, or when Stop is called, so the reader of records
// can be stopped without a record to wake it.
//
// Stop can come from another goroutine (a context.AfterFunc) at any
// time, also while Close runs. mu and closed make Close wait for a Stop
// that has started, and make a later Stop do nothing, so no SetEvent
// reaches a closed handle, or a new handle that has the same value.
type Input struct {
	h    windows.Handle
	stop windows.Handle

	mu     sync.Mutex
	closed bool
}

// NewInput takes a console input handle, which it does not close, and
// makes its stop event.
func NewInput(h windows.Handle) (*Input, error) {
	// Manual reset: a Stop stays in effect for every later Wait, until
	// Resume.
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("making the console input's stop event: %w", err)
	}
	return &Input{h: h, stop: stop}, nil
}

// Wait blocks until the console has at least one record, or Stop is
// called.
func (in *Input) Wait() error {
	// The stop event is first: WaitForMultipleObjects gives the lowest
	// index that is signalled, so a stop wins over keys that keep coming.
	handles := []windows.Handle{in.stop, in.h}
	for {
		ev, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		switch ev {
		case windows.WAIT_OBJECT_0:
			return ErrStopped
		case windows.WAIT_OBJECT_0 + 1:
			var n uint32
			if err := windows.GetNumberOfConsoleInputEvents(in.h, &n); err != nil {
				return fmt.Errorf("counting the console's input records: %w", err)
			}
			if n > 0 {
				return nil
			}
			time.Sleep(emptyWait)
		default:
			if err == nil {
				err = fmt.Errorf("wait result %#x", ev)
			}
			return fmt.Errorf("waiting for console input: %w", err)
		}
	}
}

// Read reads at most len(recs) records. After a Wait that returned nil
// it does not block.
func (in *Input) Read(recs []Record) (int, error) {
	if len(recs) == 0 {
		return 0, nil
	}
	var n uint32
	r, _, err := syscall.SyscallN(procReadConsoleInputW.Addr(),
		uintptr(in.h), uintptr(unsafe.Pointer(&recs[0])), uintptr(len(recs)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return 0, fmt.Errorf("reading console input records: %w", err)
	}
	return int(min(n, uint32(len(recs)))), nil
}

// Stop makes a pending Wait, and every later one, return ErrStopped.
// After Close it does nothing and gives os.ErrClosed.
func (in *Input) Stop() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return fmt.Errorf("stopping the console input: %w", os.ErrClosed)
	}
	if err := windows.SetEvent(in.stop); err != nil {
		return fmt.Errorf("stopping the console input: %w", err)
	}
	return nil
}

// Resume undoes Stop, for the next reader.
func (in *Input) Resume() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return fmt.Errorf("resuming the console input: %w", os.ErrClosed)
	}
	if err := windows.ResetEvent(in.stop); err != nil {
		return fmt.Errorf("resuming the console input: %w", err)
	}
	return nil
}

// Close closes the stop event. It leaves the console handle open. A
// second Close does nothing.
func (in *Input) Close() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return nil
	}
	in.closed = true
	if err := windows.CloseHandle(in.stop); err != nil {
		return fmt.Errorf("closing the console input's stop event: %w", err)
	}
	return nil
}

var _ RecordSource = (*Input)(nil)

// SetMode sets the console mode of h to what it is, less the bits in
// clear, with the bits in set, and gives the mode it found, which
// RestoreMode puts back. what names the handle in the errors: "input"
// or "output". The terminal's Raw and the prompt's NoEcho both use it.
func SetMode(h windows.Handle, what string, clear, set uint32) (old uint32, err error) {
	if err := windows.GetConsoleMode(h, &old); err != nil {
		return 0, fmt.Errorf("reading the console's %s mode: %w", what, err)
	}
	if err := windows.SetConsoleMode(h, old&^clear|set); err != nil {
		return 0, fmt.Errorf("setting the console's %s mode: %w", what, err)
	}
	return old, nil
}

// RestoreMode sets the console mode of h back to mode, which SetMode
// gave.
func RestoreMode(h windows.Handle, what string, mode uint32) error {
	if err := windows.SetConsoleMode(h, mode); err != nil {
		return fmt.Errorf("restoring the console's %s mode: %w", what, err)
	}
	return nil
}

// ReleaseOwnConsole lets go of the console when this process is the only
// one attached to it, and says if it did. Windows gives a console
// program a new console when Explorer or the Start menu starts it, and
// that console is then this process's alone; a shell, a script or a
// pipe shares the caller's console, which stays. A window program calls
// it first, so the empty console window closes (G9 in
// docs/plans/gui-and-platforms.md). With no console, it does nothing.
func ReleaseOwnConsole() (bool, error) {
	// Two slots: a list with more than one process is shared, so the
	// count is enough and the ids do not matter.
	var pids [2]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n != 1 {
		// 0 is no console; more than one is a console that others share.
		return false, nil
	}
	if r, _, err := procFreeConsole.Call(); r == 0 {
		return false, fmt.Errorf("freeing the console: %w", err)
	}
	return true, nil
}
