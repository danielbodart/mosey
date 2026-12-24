//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")

	procIsProcessInJob             = kernel32.NewProc("IsProcessInJob")
	procGetConsoleWindow           = kernel32.NewProc("GetConsoleWindow")
	procImpersonateNamedPipeClient = advapi32.NewProc("ImpersonateNamedPipeClient")
	procCreateRestrictedToken      = advapi32.NewProc("CreateRestrictedToken")
	procPostMessageW               = user32.NewProc("PostMessageW")
	procGetWindowTextW             = user32.NewProc("GetWindowTextW")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
)

var logMu sync.Mutex

// logPath is where every line goes: -log, else s17.log beside the binary.
var logPath string

// consoleSelf is the console-subsystem build beside this one: the GUI
// build starts it as its children, as moseygui would start mosey.exe.
func consoleSelf() string {
	self, _ := os.Executable()
	return filepath.Join(filepath.Dir(self), "s17.exe")
}

func defaultLog() string {
	if logPath != "" {
		return logPath
	}
	self, _ := os.Executable()
	return filepath.Join(filepath.Dir(self), "s17.log")
}

// logf appends one line, stamped with the time and this pid.
func logf(format string, args ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	line := fmt.Sprintf("%s pid=%d %s\n", time.Now().Format("15:04:05.000"), os.Getpid(), fmt.Sprintf(format, args...))
	f, err := os.OpenFile(defaultLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		f.WriteString(line)
		f.Close()
	}
	os.Stdout.WriteString(line)
}

// newFlags is a FlagSet with -log on it.
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&logPath, "log", "", "log file")
	return fs
}

func inJob(p windows.Handle) (bool, error) {
	var b int32
	r, _, err := procIsProcessInJob.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&b)))
	if r == 0 {
		return false, err
	}
	return b != 0, nil
}

// jobLimits gives the limit flags of the job this process is in, if any.
func jobLimits() (uint32, error) {
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	err := windows.QueryInformationJobObject(0, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	return info.BasicLimitInformation.LimitFlags, err
}

func limitNames(f uint32) string {
	names := []struct {
		bit  uint32
		name string
	}{
		{windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK, "BREAKAWAY_OK"},
		{windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK, "SILENT_BREAKAWAY_OK"},
		{windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, "KILL_ON_JOB_CLOSE"},
		{windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION, "DIE_ON_UNHANDLED_EXCEPTION"},
		{windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS, "ACTIVE_PROCESS"},
	}
	s := ""
	for _, n := range names {
		if f&n.bit != 0 {
			s += n.name + ","
		}
	}
	return fmt.Sprintf("0x%x[%s]", f, s)
}

func userSID() (*windows.SID, error) {
	t, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return nil, err
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid.Copy()
}

// processSID is the user SID of the process pid, from its token.
func processSID(pid uint32) (string, error) {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", fmt.Errorf("OpenProcess %d: %w", pid, err)
	}
	defer windows.CloseHandle(p)
	var t windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t); err != nil {
		return "", fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// describe says where this process sits: parent, session, job, console.
func describe() string {
	var sess uint32
	windows.ProcessIdToSessionId(uint32(os.Getpid()), &sess)
	j, jerr := inJob(windows.CurrentProcess())
	lim := "-"
	if j {
		f, err := jobLimits()
		if err != nil {
			lim = "query:" + err.Error()
		} else {
			lim = limitNames(f)
		}
	}
	cw, _, _ := procGetConsoleWindow.Call()
	sid, _ := userSID()
	return fmt.Sprintf("ppid=%d session=%d injob=%v(%v) joblimits=%s consolewindow=0x%x sid=%v",
		os.Getppid(), sess, j, jerr, lim, cw, sid)
}

func cmdInfo(args []string) error {
	fs := newFlags("info")
	if err := fs.Parse(args); err != nil {
		return err
	}
	logf("info %s", describe())
	return nil
}
