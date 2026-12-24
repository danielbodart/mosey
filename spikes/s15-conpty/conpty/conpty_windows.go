// Package conpty is the spike's thin wrapper of the Windows pseudo console
// (ConPTY) API, written from the Microsoft documentation of
// CreatePseudoConsole, ResizePseudoConsole, ClosePseudoConsole and
// "Creating a Pseudoconsole session". It uses golang.org/x/sys/windows only,
// with CGO_ENABLED=0.
package conpty

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Flags of CreatePseudoConsole. INHERIT_CURSOR is documented in the
// CreatePseudoConsole page. The others are the values the open-source
// console host declares; the spike tests which ones the inbox conhost of
// this build accepts and what each does.
const (
	InheritCursor   = 0x1
	ResizeQuirk     = 0x2
	Win32InputMode  = 0x4
	PassthroughMode = 0x8
)

// PTY is one pseudo console with the two pipe ends the host keeps.
type PTY struct {
	HPC windows.Handle
	// In is what the host writes: VT input for the shell.
	In *os.File
	// Out is what the host reads: VT that ConPTY renders.
	Out *os.File
	// The ends ConPTY was given. The documentation says to close them
	// after CreateProcess; Keep lets a test leave them open.
	inRead, outWrite windows.Handle
}

// New makes the two pipes and the pseudo console.
func New(cols, rows int, flags uint32) (*PTY, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("making the input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		return nil, fmt.Errorf("making the output pipe: %w", err)
	}
	var hpc windows.Handle
	size := windows.Coord{X: int16(cols), Y: int16(rows)}
	if err := windows.CreatePseudoConsole(size, inR, outW, flags, &hpc); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		windows.CloseHandle(outR)
		windows.CloseHandle(outW)
		return nil, fmt.Errorf("CreatePseudoConsole(flags %#x): %w", flags, err)
	}
	return &PTY{
		HPC:      hpc,
		In:       os.NewFile(uintptr(inW), "conpty-in"),
		Out:      os.NewFile(uintptr(outR), "conpty-out"),
		inRead:   inR,
		outWrite: outW,
	}, nil
}

// CloseConPTYEnds closes the pipe ends that ConPTY holds its own copies of.
// If the host keeps outWrite open, a read of Out never sees EOF.
func (p *PTY) CloseConPTYEnds() {
	if p.inRead != 0 {
		windows.CloseHandle(p.inRead)
		p.inRead = 0
	}
	if p.outWrite != 0 {
		windows.CloseHandle(p.outWrite)
		p.outWrite = 0
	}
}

// Resize sets the console size.
func (p *PTY) Resize(cols, rows int) error {
	return windows.ResizePseudoConsole(p.HPC, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// Close closes the pseudo console. The host must keep reading Out while
// this runs: the documentation says the call can wait for the last output.
func (p *PTY) Close() {
	windows.ClosePseudoConsole(p.HPC)
}

// Process is a child started on the pseudo console.
type Process struct {
	Handle windows.Handle
	PID    uint32
}

// Start runs cmdline attached to the pseudo console. env is a list of
// KEY=VALUE, or nil for the parent's environment.
//
// STARTF_USESTDHANDLES with null handles stops the child from inheriting
// the host's own standard handles (here: Bitvise's pipes) in place of the
// console's: without it a console child whose parent's handles are pipes
// can write to those pipes and not to the pseudo console.
func (p *PTY) Start(cmdline string, dir string, env []string) (*Process, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, fmt.Errorf("making the attribute list: %w", err)
	}
	defer attrs.Delete()
	// The attribute's value is the HPCON itself, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		*(*unsafe.Pointer)(unsafe.Pointer(&p.HPC)), unsafe.Sizeof(p.HPC)); err != nil {
		return nil, fmt.Errorf("setting the pseudo console attribute: %w", err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES

	cl, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return nil, err
	}
	var dirp *uint16
	if dir != "" {
		if dirp, err = windows.UTF16PtrFromString(dir); err != nil {
			return nil, err
		}
	}
	var envp *uint16
	if env != nil {
		var block []uint16
		for _, kv := range env {
			u, err := windows.UTF16FromString(kv)
			if err != nil {
				return nil, err
			}
			block = append(block, u...)
		}
		block = append(block, 0)
		envp = &block[0]
	}
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(nil, cl, nil, nil, false, flags, envp, dirp, &si.StartupInfo, &pi); err != nil {
		return nil, fmt.Errorf("starting %q: %w", cmdline, err)
	}
	windows.CloseHandle(pi.Thread)
	return &Process{Handle: pi.Process, PID: pi.ProcessId}, nil
}

// Wait waits up to ms milliseconds and returns the exit code and whether
// the process exited.
func (c *Process) Wait(ms uint32) (uint32, bool) {
	ev, _ := windows.WaitForSingleObject(c.Handle, ms)
	if ev != windows.WAIT_OBJECT_0 {
		return 0, false
	}
	var code uint32
	windows.GetExitCodeProcess(c.Handle, &code)
	return code, true
}

// Alive says whether pid still runs.
func Alive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
