package main

import (
	"io"
	"log"
	"os"
	"sync"

	"golang.org/x/sys/windows"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// The Windows moseygui is a GUI-subsystem program (-H windowsgui), so
// Windows never gives it a console, and a start from Explorer shows none
// (G1 as amended 2026-12-24). A shell then shows nothing that it writes.
// So, for the output before a window opens (-version, -h, a usage or
// connection error), attachConsole points stdout and stderr at the
// parent's console. An output that is already a pipe or a file stays as
// it is. releaseConsole lets go of the console when the first window
// opens: a process that stays attached ends when the user closes that
// console, and the window must outlive the shell that started it.
var console struct {
	once        sync.Once
	attached    bool
	out         *os.File
	stdout, err *os.File
}

// usable says whether f is an open handle: a GUI program started from a
// console with no redirection has none.
func usable(f *os.File) bool {
	if f == nil {
		return false
	}
	t, err := windows.GetFileType(windows.Handle(f.Fd()))
	return err == nil && t != windows.FILE_TYPE_UNKNOWN
}

func attachConsole() {
	wantOut, wantErr := !usable(os.Stdout), !usable(os.Stderr)
	if !wantOut && !wantErr {
		return
	}
	if winconsole.AttachParent() != nil {
		return // no parent console: Explorer or the Start menu started it
	}
	out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		winconsole.Free()
		return
	}
	console.attached, console.out = true, out
	console.stdout, console.err = os.Stdout, os.Stderr
	if wantOut {
		os.Stdout = out
	}
	if wantErr {
		os.Stderr = out
		// log's default logger holds the stderr it had at start.
		log.SetOutput(out)
	}
}

func releaseConsole() {
	console.once.Do(func() {
		if !console.attached {
			return
		}
		if os.Stderr == console.out {
			if console.err != nil {
				log.SetOutput(console.err)
			} else {
				log.SetOutput(io.Discard)
			}
		}
		os.Stdout, os.Stderr = console.stdout, console.err
		console.out.Close()
		winconsole.Free()
	})
}
