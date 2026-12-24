//go:build windows

package main

// Question 5: the local launch path. localclient starts `launcher` with
// pipes on its stdin and stdout, as the client starts `mosey --serve`;
// the launcher starts a detached `spawner`, gives it one end of a named
// pipe B and nothing else, relays the spawner's line to stdout and
// exits. The client must then see EOF at once: if the spawner holds a
// copy of the stdout pipe, EOF waits for the spawner to exit.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func cmdLocalClient(args []string) error {
	fs := newFlags("localclient")
	mode := fs.String("mode", "handlelist", "handlelist|goexec|inheritall")
	life := fs.Duration("for", 20*time.Second, "the spawner's life")
	nowin := fs.Bool("nowindow", false, "start the launcher with CREATE_NO_WINDOW")
	if err := fs.Parse(args); err != nil {
		return err
	}
	self := consoleSelf()
	cmd := exec.Command(self, "launcher", "-log", defaultLog(), "-mode", *mode, "-for", life.String())
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if *nowin {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	}
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	fmt.Fprintf(in, "CLIENTLINE mode=%s\n", *mode)
	in.Close()
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(out); done <- b }()
	var b []byte
	select {
	case b = <-done:
	case <-time.After(*life + 15*time.Second):
		logf("localclient mode=%s: no EOF after %s", *mode, time.Since(t0))
		return nil
	}
	eof := time.Since(t0)
	cmd.Wait()
	logf("localclient mode=%s nowindow=%v: launcher exit=%d after %s; stdout EOF after %s; line %q",
		*mode, *nowin, cmd.ProcessState.ExitCode(), time.Since(t0).Round(time.Millisecond), eof.Round(time.Millisecond), strings.TrimSpace(string(b)))
	return nil
}

func cmdLauncher(args []string) error {
	fs := newFlags("launcher")
	mode := fs.String("mode", "handlelist", "")
	life := fs.String("for", "20s", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading the client line: %w", err)
	}
	logf("launcher mode=%s: read %q; %s", *mode, strings.TrimSpace(line), describe())

	// B: a message-mode pipe, user-only. The launcher keeps the server
	// end; the spawner's end is opened here, inheritable, and handed down.
	me, _ := userSID()
	sa, _ := userOnlySD(me.String())
	name := fmt.Sprintf(`\\.\pipe\mosey-s17-b-%d`, os.Getpid())
	srv, err := makePipe(name, sa, true, msgMode)
	if err != nil {
		return err
	}
	n, _ := windows.UTF16PtrFromString(name)
	inh := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	cli, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, inh, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return fmt.Errorf("opening B's spawner end: %w", err)
	}
	self := consoleSelf()
	cmdline := fmt.Sprintf("%q spawner -log %q -tag spawner-%s -for %s -b %d", self, defaultLog(), *mode, *life, cli)
	base := uint32(windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP)
	var pid uint32
	start := func(flags uint32) error {
		switch *mode {
		case "handlelist":
			pid, err = createWithList(self, cmdline, flags, []windows.Handle{cli})
		case "inheritall":
			pid, err = createInheritAll(self, cmdline, flags)
		case "goexec":
			c := exec.Command(self, "spawner", "-log", defaultLog(), "-tag", "spawner-"+*mode, "-for", *life, "-b", strconv.Itoa(int(cli)))
			c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(cli)}}
			err = c.Start()
			if err == nil {
				pid = uint32(c.Process.Pid)
				c.Process.Release()
			}
		}
		return err
	}
	if err := start(base | windows.CREATE_BREAKAWAY_FROM_JOB); err != nil {
		logf("launcher: with CREATE_BREAKAWAY_FROM_JOB: %v; again without", errOr(err))
		if err := start(base); err != nil {
			return fmt.Errorf("starting the spawner: %w", err)
		}
	}
	windows.CloseHandle(cli)
	logf("launcher mode=%s: spawner pid=%d", *mode, pid)
	m, err := readMsg(srv, pipeBuf+1)
	if err != nil {
		return fmt.Errorf("reading Ready from B: %w", err)
	}
	os.Stdout.Write(append(m, '\n'))
	logf("launcher mode=%s: relayed %q, exits", *mode, m)
	return nil
}

func createWithList(app, cmdline string, flags uint32, handles []windows.Handle) (uint32, error) {
	al, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer al.Delete()
	if err := al.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return 0, err
	}
	a, _ := windows.UTF16PtrFromString(app)
	c, _ := windows.UTF16PtrFromString(cmdline)
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = al.List()
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(a, c, nil, nil, true, flags|windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si.StartupInfo, &pi); err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return pi.ProcessId, nil
}

// createInheritAll is the naive way: bInheritHandles TRUE and no list, so
// every inheritable handle of the launcher goes to the spawner, the
// client's stdin and stdout pipes among them.
func createInheritAll(app, cmdline string, flags uint32) (uint32, error) {
	a, _ := windows.UTF16PtrFromString(app)
	c, _ := windows.UTF16PtrFromString(cmdline)
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(a, c, nil, nil, true, flags|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si, &pi); err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return pi.ProcessId, nil
}

func cmdSpawner(args []string) error {
	fs := newFlags("spawner")
	b := fs.Uint64("b", 0, "B's handle")
	tag := fs.String("tag", "spawner", "")
	life := fs.Duration("for", 20*time.Second, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	h := windows.Handle(*b)
	mode := uint32(windows.PIPE_READMODE_MESSAGE)
	if err := windows.SetNamedPipeHandleState(h, &mode, nil, nil); err != nil {
		return fmt.Errorf("B is not a pipe handle here: %w", err)
	}
	var spid uint32
	windows.GetNamedPipeServerProcessId(h, &spid)
	logf("spawner %s: B's server is pid %d; %s", *tag, spid, describe())
	if err := writeMsg(h, []byte(fmt.Sprintf("CREDENTIAL from spawner pid=%d", os.Getpid()))); err != nil {
		return err
	}
	windows.CloseHandle(h)
	// Our own stdout is NUL (or nothing): check, so the log says what
	// the spawner's standard handles are.
	so, _ := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	ft, _ := windows.GetFileType(so)
	logf("spawner %s: stdout handle=0x%x type=%d (0 none, 1 disk, 2 char (NUL), 3 pipe)", *tag, so, ft)
	return cmdChild([]string{"-log", defaultLog(), "-tag", *tag, "-for", life.String()})
}

var _ = errors.Is
