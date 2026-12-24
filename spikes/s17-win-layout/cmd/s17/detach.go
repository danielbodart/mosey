//go:build windows

package main

// Question 1: which CreateProcess flags give a child that outlives its
// parent, the console it came from, the terminal window and any job the
// parent is in. `launch` starts a `child` with chosen flags, from inside
// a job of its own if asked; the child writes a heartbeat file every
// second, so `alive` can say later who survived what.

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var flagBits = map[string]uint32{
	"detached":   windows.DETACHED_PROCESS,
	"newgroup":   windows.CREATE_NEW_PROCESS_GROUP,
	"breakaway":  windows.CREATE_BREAKAWAY_FROM_JOB,
	"nowindow":   windows.CREATE_NO_WINDOW,
	"newconsole": windows.CREATE_NEW_CONSOLE,
}

func parseFlags(s string) (uint32, error) {
	var f uint32
	if s == "" || s == "none" {
		return 0, nil
	}
	for _, w := range strings.Split(s, "+") {
		b, ok := flagBits[w]
		if !ok {
			return 0, fmt.Errorf("unknown flag %q", w)
		}
		f |= b
	}
	return f, nil
}

// putInJob makes a job with the given limits and puts this process in it.
// The handle is kept open for the life of the process, so a
// KILL_ON_JOB_CLOSE job dies when this process exits.
func putInJob(kind string) (windows.Handle, error) {
	if kind == "none" || kind == "" {
		return 0, nil
	}
	j, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	switch kind {
	case "plain":
	case "breakawayok":
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	case "kill":
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	case "killbreakawayok":
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	default:
		return 0, fmt.Errorf("unknown job kind %q", kind)
	}
	if _, err := windows.SetInformationJobObject(j, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	if err := windows.AssignProcessToJobObject(j, windows.CurrentProcess()); err != nil {
		return 0, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	return j, nil
}

func cmdLaunch(args []string) error {
	fs := newFlags("launch")
	flags := fs.String("flags", "", "plus-separated list of creation flags")
	job := fs.String("job", "none", "none|plain|breakawayok|kill|killbreakawayok: a job to put the launcher in first")
	tag := fs.String("tag", "t", "the child's tag")
	life := fs.Duration("for", 10*time.Minute, "how long the child lives")
	hold := fs.Duration("hold", 0, "how long the launcher waits before it exits")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := parseFlags(*flags)
	if err != nil {
		return err
	}
	if _, err := putInJob(*job); err != nil {
		return fmt.Errorf("job %s: %w", *job, err)
	}
	logf("launch tag=%s flags=%s job=%s %s", *tag, *flags, *job, describe())
	self := consoleSelf()
	cmd := fmt.Sprintf("%q child -tag %s -for %s -log %q", self, *tag, *life, defaultLog())
	pid, err := createPlain(self, cmd, f)
	if err != nil {
		logf("launch tag=%s CreateProcess failed: %v", *tag, err)
		return nil
	}
	logf("launch tag=%s started child pid=%d", *tag, pid)
	time.Sleep(*hold)
	logf("launch tag=%s exits", *tag)
	return nil
}

// createPlain is CreateProcess with no handles inherited and the flags.
func createPlain(app, cmdline string, flags uint32) (uint32, error) {
	a, _ := windows.UTF16PtrFromString(app)
	c, _ := windows.UTF16PtrFromString(cmdline)
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(a, c, nil, nil, false, flags|windows.CREATE_UNICODE_ENVIRONMENT, nil, nil, &si, &pi); err != nil {
		return 0, err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return pi.ProcessId, nil
}

func hbDir() string { return filepath.Dir(defaultLog()) }

func cmdChild(args []string) error {
	fs := newFlags("child")
	tag := fs.String("tag", "t", "tag")
	life := fs.Duration("for", 10*time.Minute, "life")
	if err := fs.Parse(args); err != nil {
		return err
	}
	logf("child tag=%s start %s", *tag, describe())
	// Log every console event Go turns into a signal, and go on: so the
	// log shows whether a close or logoff event reached the child.
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for s := range sig {
			logf("child tag=%s got signal %v", *tag, s)
		}
	}()
	hb := filepath.Join(hbDir(), "hb-"+*tag+".txt")
	end := time.Now().Add(*life)
	for time.Now().Before(end) {
		os.WriteFile(hb, []byte(fmt.Sprintf("%d %s %d", os.Getpid(), *tag, time.Now().Unix())), 0o600)
		time.Sleep(time.Second)
	}
	logf("child tag=%s ends after %s", *tag, *life)
	return nil
}

// readHB gives each heartbeat file's pid, tag and age.
type hbRec struct {
	pid   uint32
	tag   string
	age   time.Duration
	alive bool
}

func readHBs() []hbRec {
	files, _ := filepath.Glob(filepath.Join(hbDir(), "hb-*.txt"))
	var out []hbRec
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		w := strings.Fields(string(b))
		if len(w) != 3 {
			continue
		}
		pid, _ := strconv.Atoi(w[0])
		t, _ := strconv.ParseInt(w[2], 10, 64)
		out = append(out, hbRec{uint32(pid), w[1], time.Since(time.Unix(t, 0)).Round(time.Second), running(uint32(pid))})
	}
	return out
}

func running(pid uint32) bool {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var code uint32
	windows.GetExitCodeProcess(p, &code)
	return code == 259 // STILL_ACTIVE
}

func cmdAlive(args []string) error {
	fs := newFlags("alive")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for _, r := range readHBs() {
		logf("alive tag=%s pid=%d heartbeat_age=%s running=%v", r.tag, r.pid, r.age, r.alive)
	}
	return nil
}

// cmdKill ends the children named by heartbeat files (only ours), then
// removes the files.
func cmdKill(args []string) error {
	fs := newFlags("kill")
	if err := fs.Parse(args); err != nil {
		return err
	}
	recs := readHBs()
	// Also every child the log names, in case two shared a tag.
	if b, err := os.ReadFile(defaultLog()); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			w := strings.Fields(line)
			if len(w) > 3 && w[2] == "child" && strings.HasSuffix(line, "") && strings.Contains(line, " start ") {
				pid, _ := strconv.Atoi(strings.TrimPrefix(w[1], "pid="))
				if pid > 0 && running(uint32(pid)) {
					recs = append(recs, hbRec{pid: uint32(pid), tag: strings.TrimPrefix(w[3], "tag="), alive: true})
				}
			}
		}
	}
	for _, r := range recs {
		if r.alive {
			// Only a process that still runs our own binary as a child:
			// check its image name before killing by pid.
			p, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, r.pid)
			if err == nil {
				buf := make([]uint16, 512)
				n := uint32(len(buf))
				windows.QueryFullProcessImageName(p, 0, &buf[0], &n)
				img := windows.UTF16ToString(buf[:n])
				if strings.Contains(strings.ToLower(img), `mosey-test\s17`) {
					windows.TerminateProcess(p, 1)
					logf("kill tag=%s pid=%d image=%s", r.tag, r.pid, img)
				} else {
					logf("kill tag=%s pid=%d SKIPPED: image %s is not ours", r.tag, r.pid, img)
				}
				windows.CloseHandle(p)
			}
		}
		os.Remove(filepath.Join(hbDir(), "hb-"+r.tag+".txt"))
	}
	return nil
}
