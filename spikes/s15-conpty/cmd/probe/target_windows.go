package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"mosey.spike/s15-conpty/conpty"
)

// ---- target programs: they run inside the ConPTY ----

type report struct {
	mu sync.Mutex
	f  *os.File
	t0 time.Time
}

func newReport(path string) (*report, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &report{f: f, t0: time.Now()}, nil
}

func (r *report) logf(format string, a ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintf(r.f, "%7.1fms %s\n", float64(time.Since(r.t0).Microseconds())/1000, fmt.Sprintf(format, a...))
	r.f.Sync()
}

func stdHandles() (in, out windows.Handle) {
	in, _ = windows.GetStdHandle(windows.STD_INPUT_HANDLE)
	out, _ = windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	return
}

func modes(r *report, what string) {
	in, out := stdHandles()
	var mi, mo uint32
	ei := windows.GetConsoleMode(in, &mi)
	eo := windows.GetConsoleMode(out, &mo)
	r.logf("%s: input mode %#x (err %v), output mode %#x (err %v)", what, mi, ei, mo, eo)
}

// readFor logs every read of stdin for d, then returns. The read runs in a
// goroutine that is left behind: the process exits soon after.
func readFor(r *report, d time.Duration, tag string) {
	ch := make(chan []byte, 64)
	go func() {
		buf := make([]byte, 4096)
		fails := 0
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				ch <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				// A Ctrl+C in processed line mode ends the pending
				// ReadConsole with no data, which os.File reports as EOF.
				// Read again, a few times.
				r.logf("%s: stdin read error %v", tag, err)
				if fails++; fails > 20 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	end := time.After(d)
	for {
		select {
		case b := <-ch:
			r.logf("%s: read %q", tag, b)
		case <-end:
			return
		}
	}
}

var emitIn struct {
	once sync.Once
	ch   chan []byte
}

// emit writes one section of VT per test, each tagged <<name>>, then
// answers nothing and logs what came back on stdin.
func emit(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("emit REPORT [listen-seconds]")
	}
	r, err := newReport(args[0])
	if err != nil {
		return err
	}
	listen := 4
	if len(args) > 1 {
		listen, _ = strconv.Atoi(args[1])
	}
	in, out := stdHandles()
	modes(r, "at start")
	var mo, mi uint32
	windows.GetConsoleMode(out, &mo)
	windows.SetConsoleMode(out, mo|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	windows.GetConsoleMode(in, &mi)
	// VT input, no line editing, no echo, no processed Ctrl+C: raw bytes.
	err = windows.SetConsoleMode(in, windows.ENABLE_VIRTUAL_TERMINAL_INPUT|windows.ENABLE_WINDOW_INPUT)
	r.logf("set raw VT input: err %v", err)
	modes(r, "after set")

	w := func(s string) { os.Stdout.WriteString(s) }
	sec := func(name, body string) {
		w("<<" + name + ">>" + body + "\x1b[0m\r\n")
		time.Sleep(150 * time.Millisecond)
	}
	sec("S1-colour16", "\x1b[31mred\x1b[0m \x1b[92mbrgreen\x1b[0m \x1b[44mbluebg")
	sec("S1-colour256", "\x1b[38;5;196mc196\x1b[0m \x1b[38;5;123mc123\x1b[0m \x1b[48;5;22mbg22")
	sec("S1-truecolor", "\x1b[38;2;10;20;30mrgb10-20-30\x1b[0m \x1b[48;2;200;100;50mbg200-100-50\x1b[0m \x1b[38;2;255;128;1mfg255-128-1")
	sec("S1-attrs", "\x1b[1mbold\x1b[0m \x1b[2mdim\x1b[0m \x1b[3mitalic\x1b[0m \x1b[4munder\x1b[0m \x1b[4:3mcurly\x1b[0m \x1b[21mdblund\x1b[0m \x1b[58;2;255;0;0;4mulcolour\x1b[0m \x1b[5mblink\x1b[0m \x1b[7minverse\x1b[0m \x1b[8mhidden\x1b[0m \x1b[9mstrike\x1b[0m \x1b[53moverline")
	sec("S2-cursor", "\x1b7\x1b[12;30HAT12-30\x1b8 back \x1b[5 q\x1b[?25l hidden\x1b[?25h")
	sec("S3-title", "\x1b]0;title-zero\x07\x1b]2;title-two\x1b\\")
	sec("S4-osc8", "\x1b]8;id=x1;https://example.com/a\x1b\\link-text\x1b]8;;\x1b\\ after")
	sec("S5-osc52", "\x1b]52;c;aGVsbG8=\x07")
	sec("S6-osc7", "\x1b]7;file://host/C:/Users/dan\x1b\\")
	sec("S6-osc133", "\x1b]133;A\x07prompt> \x1b]133;B\x07cmd\x1b]133;C\x07\r\nout\x1b]133;D;0\x07")
	sec("S6-osc9-9", "\x1b]9;9;C:\\Users\\dan\x1b\\")
	sec("S6-osc9-4", "\x1b]9;4;1;50\x1b\\")
	sec("S7-sync", "\x1b[?2026hinside-sync\x1b[?2026l")
	sec("S8-modes", "\x1b[?2004h\x1b[?1000h\x1b[?1002h\x1b[?1006h\x1b[?1004h\x1b[>1u\x1b[>4;2m\x1b[?1h modes-on")
	sec("S9-wide", "漢字|😀|👍🏽|e\u0301|🇬🇧|end")
	sec("S10-long", strings.Repeat("0123456789", 30)+"|LONGEND")
	w("<<S11-alt>>\r\n\x1b[?1049h\x1b[2J\x1b[HALT-SCREEN-CONTENT")
	time.Sleep(600 * time.Millisecond)
	w("\x1b[?1049l")
	time.Sleep(300 * time.Millisecond)
	sec("S11-after-alt", "back-on-main")

	// Queries: what reaches the host, what ConPTY answers itself.
	sec("S12-queries", "")
	emitIn.ch = make(chan []byte, 64)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				emitIn.ch <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	for _, q := range []struct{ name, seq string }{
		{"DA1", "\x1b[c"}, {"DA2", "\x1b[>c"}, {"DSR-CPR", "\x1b[6n"}, {"XTVERSION", "\x1b[>0q"},
		{"OSC11", "\x1b]11;?\x1b\\"}, {"OSC10", "\x1b]10;?\x07"}, {"DECRQM-2026", "\x1b[?2026$p"},
		{"kitty-query", "\x1b[?u"}, {"XTWINOPS-14t", "\x1b[14t"}, {"XTWINOPS-18t", "\x1b[18t"},
		{"DECRQSS-SGR", "\x1bP$qm\x1b\\"},
	} {
		w(q.seq)
		var got []byte
		tm := time.After(700 * time.Millisecond)
	loop:
		for {
			select {
			case b := <-emitIn.ch:
				got = append(got, b...)
			case <-tm:
				break loop
			}
		}
		r.logf("query %s %q -> reply %q", q.name, q.seq, got)
	}
	w("<<END>>\r\n")
	end := time.After(time.Duration(listen) * time.Second)
	for {
		select {
		case b := <-emitIn.ch:
			r.logf("input read %q", b)
		case <-end:
			r.logf("emit exits")
			return nil
		}
	}
}

func envReport(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("env REPORT")
	}
	r, err := newReport(args[0])
	if err != nil {
		return err
	}
	modes(r, "modes")
	cp, _ := windows.GetConsoleCP()
	ocp, _ := windows.GetConsoleOutputCP()
	r.logf("console CP %d, output CP %d, ACP %d", cp, ocp, windows.GetACP())
	_, out := stdHandles()
	var info windows.ConsoleScreenBufferInfo
	err = windows.GetConsoleScreenBufferInfo(out, &info)
	r.logf("screen buffer %+v err %v", info, err)
	hwnd := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow")
	h, _, _ := hwnd.Call()
	r.logf("GetConsoleWindow %#x", h)
	wd, _ := os.Getwd()
	r.logf("cwd %s", wd)
	r.logf("ppid %d", os.Getppid())
	for _, kv := range os.Environ() {
		r.logf("env %s", kv)
	}
	fmt.Println("ENV-DONE")
	return nil
}

// ctrlc installs a console control handler and logs each event and each
// read of stdin in the default (processed, line) input mode.
func ctrlc(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("ctrlc REPORT [seconds]")
	}
	r, err := newReport(args[0])
	if err != nil {
		return err
	}
	secs := 8
	if len(args) > 1 {
		secs, _ = strconv.Atoi(args[1])
	}
	modes(r, "default modes")
	names := map[uintptr]string{0: "CTRL_C_EVENT", 1: "CTRL_BREAK_EVENT", 2: "CTRL_CLOSE_EVENT", 5: "CTRL_LOGOFF_EVENT", 6: "CTRL_SHUTDOWN_EVENT"}
	cb := windows.NewCallback(func(t uintptr) uintptr {
		r.logf("console ctrl handler: %s (%d)", names[t], t)
		if t == 2 {
			// CLOSE: the process is killed when the handler returns.
			time.Sleep(200 * time.Millisecond)
		}
		return 1
	})
	set := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")
	ok, _, e := set.Call(cb, 1)
	r.logf("SetConsoleCtrlHandler -> %d %v", ok, e)
	fmt.Print("CTRLC-READY\r\n")
	readFor(r, time.Duration(secs)*time.Second, "ctrlc")
	r.logf("ctrlc exits with 7")
	os.Exit(7)
	return nil
}

// ---- lifetime: who must hold the ConPTY ----

// holder makes a ConPTY and a shell and then acts as its mode says. It
// reports to its parent on stdout and takes commands on stdin.
func holder(args []string) error {
	mode := args[0]
	ppid, _ := strconv.Atoi(args[1])
	shell := `cmd.exe`
	if mode == "exit" || mode == "exit-close" {
		shell = `cmd.exe /c ping -n 30 127.0.0.1`
	}
	if mode == "noread" {
		shell = `cmd.exe /c "for /L %i in (1,1,20000) do @echo line %i"`
	}
	p, err := conpty.New(80, 25, 0)
	if err != nil {
		return err
	}
	proc, err := p.Start(shell, "", nil)
	if err != nil {
		return err
	}
	p.CloseConPTYEnds()
	fmt.Printf("SHELL %d\n", proc.PID)
	switch mode {
	case "exit":
		go io.Copy(io.Discard, p.Out)
		time.Sleep(1500 * time.Millisecond)
		fmt.Println("HOLDER-EXITING")
		os.Exit(0) // no ClosePseudoConsole, no CloseHandle
	case "exit-close":
		go io.Copy(io.Discard, p.Out)
		time.Sleep(1500 * time.Millisecond)
		p.Close()
		fmt.Println("HOLDER-CLOSED")
		time.Sleep(3 * time.Second)
		os.Exit(0)
	case "noread":
		// Never read: does the shell block when the output pipe fills?
		for i := 0; i < 20; i++ {
			time.Sleep(500 * time.Millisecond)
			if _, ok := proc.Wait(0); ok {
				fmt.Printf("SHELL-EXITED-AFTER %dms without a reader\n", (i+1)*500)
				os.Exit(0)
			}
		}
		fmt.Println("SHELL-BLOCKED 10s without a reader")
		// Now read, and see it finish.
		go io.Copy(io.Discard, p.Out)
		_, ok := proc.Wait(15000)
		fmt.Printf("SHELL-EXITED-AFTER-READ %v\n", ok)
		os.Exit(0)
	case "outclosed":
		// Nobody will ever read the output: close the only read end.
		p.Out.Close()
		time.Sleep(3 * time.Second)
		fmt.Printf("SHELL-ALIVE-3s-AFTER-OUTPUT-CLOSED %v\n", conpty.Alive(proc.PID))
		_, err := p.In.Write([]byte("echo x\r"))
		time.Sleep(time.Second)
		fmt.Printf("INPUT-WRITE-ERR %v SHELL-ALIVE %v\n", err, conpty.Alive(proc.PID))
		p.Close()
		os.Exit(0)
	case "iodeath":
		// As handoff, but the holder keeps its own copies: the I/O
		// process then exits, as a crashed proto would.
		parent, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(ppid))
		if err != nil {
			return err
		}
		var inH, outH windows.Handle
		self := windows.CurrentProcess()
		windows.DuplicateHandle(self, windows.Handle(p.In.Fd()), parent, &inH, 0, false, windows.DUPLICATE_SAME_ACCESS)
		windows.DuplicateHandle(self, windows.Handle(p.Out.Fd()), parent, &outH, 0, false, windows.DUPLICATE_SAME_ACCESS)
		fmt.Printf("HANDLES %d %d\n", inH, outH)
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
		}
		// stdin EOF: the parent has exited.
		time.Sleep(2 * time.Second)
		alive := conpty.Alive(proc.PID)
		var mu sync.Mutex
		var got []byte
		go func() {
			buf := make([]byte, 8192)
			for {
				n, err := p.Out.Read(buf)
				mu.Lock()
				got = append(got, buf[:n]...)
				mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		p.In.Write([]byte("echo IODEATH-RESUMED\r"))
		time.Sleep(time.Second)
		mu.Lock()
		ok := strings.Count(string(got), "IODEATH-RESUMED") >= 2
		mu.Unlock()
		f, _ := os.Create(args[2])
		fmt.Fprintf(f, "after the I/O process exited: shell alive %v; holder resumed I/O: %v\n", alive, ok)
		f.Close()
		p.Close()
		os.Exit(0)
	case "handoff":
		parent, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(ppid))
		if err != nil {
			return fmt.Errorf("opening the parent: %w", err)
		}
		var inH, outH windows.Handle
		self := windows.CurrentProcess()
		// DUPLICATE_CLOSE_SOURCE: after this the holder has no pipe end.
		const opts = windows.DUPLICATE_SAME_ACCESS | windows.DUPLICATE_CLOSE_SOURCE
		if err := windows.DuplicateHandle(self, windows.Handle(p.In.Fd()), parent, &inH, 0, false, opts); err != nil {
			return err
		}
		if err := windows.DuplicateHandle(self, windows.Handle(p.Out.Fd()), parent, &outH, 0, false, opts); err != nil {
			return err
		}
		fmt.Printf("HANDLES %d %d\n", inH, outH)
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			switch f[0] {
			case "resize":
				c, _ := strconv.Atoi(f[1])
				rr, _ := strconv.Atoi(f[2])
				fmt.Printf("RESIZED %v\n", p.Resize(c, rr))
			case "exit":
				fmt.Println("HOLDER-EXITING")
				os.Exit(0)
			case "close":
				p.Close()
				fmt.Println("HOLDER-CLOSED")
			}
		}
	}
	return nil
}

func lifetime(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("lifetime MODE REPORT")
	}
	mode := args[0]
	r, err := newReport(args[1])
	if err != nil {
		return err
	}
	cmd := exec.Command(os.Args[0], "holder", mode, strconv.Itoa(os.Getpid()), args[1]+".holder")
	hin, _ := cmd.StdinPipe()
	hout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(hout)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func() string {
		select {
		case l, ok := <-lines:
			if !ok {
				return "<holder stdout closed>"
			}
			r.logf("holder: %s", l)
			return l
		case <-time.After(30 * time.Second):
			return "<timeout>"
		}
	}
	var pid uint32
	fmt.Sscanf(next(), "SHELL %d", &pid)
	switch mode {
	case "exit", "exit-close":
		next()
		for i := 0; i < 40; i++ {
			if !conpty.Alive(pid) {
				r.logf("shell %d is gone %dms after the holder's message", pid, i*250)
				break
			}
			time.Sleep(250 * time.Millisecond)
			if i == 39 {
				r.logf("shell %d still alive 10s after", pid)
			}
		}
		cmd.Wait()
		r.logf("holder exited: %v; shell alive now: %v", cmd.ProcessState, conpty.Alive(pid))
	case "iodeath":
		var inH, outH uintptr
		fmt.Sscanf(next(), "HANDLES %d %d", &inH, &outH)
		in := os.NewFile(inH, "in")
		out := os.NewFile(outH, "out")
		in.Write([]byte("echo BEFORE-DEATH\r"))
		buf := make([]byte, 8192)
		n, _ := out.Read(buf)
		r.logf("I/O process read %d bytes; now it exits without closing anything", n)
		// The holder must be released from cmd.Wait: start it detached.
		cmd.Process.Release()
		os.Exit(0)
	case "outclosed", "noread":
		for l := next(); !strings.HasPrefix(l, "<"); l = next() {
		}
		cmd.Wait()
	case "handoff":
		var inH, outH uintptr
		fmt.Sscanf(next(), "HANDLES %d %d", &inH, &outH)
		in := os.NewFile(inH, "in")
		out := os.NewFile(outH, "out")
		rec := &recorder{start: time.Now(), events: r.f, in: in}
		go func() {
			buf := make([]byte, 8192)
			for {
				n, err := out.Read(buf)
				if n > 0 {
					rec.feed(buf[:n])
				}
				if err != nil {
					r.logf("output read ended: %v", err)
					return
				}
			}
		}()
		see := func(want string) bool {
			for i := 0; i < 200; i++ {
				if strings.Count(rec.text(), want) >= 2 {
					return true
				}
				time.Sleep(25 * time.Millisecond)
			}
			return false
		}
		in.Write([]byte("echo HANDOFF-OK\r"))
		r.logf("I/O through duplicated handles works: %v", see("HANDOFF-OK"))
		fmt.Fprintln(hin, "resize 101 31")
		next()
		in.Write([]byte("mode con\r"))
		time.Sleep(800 * time.Millisecond)
		r.logf("after the holder's resize, mode con says 101 columns: %v", strings.Contains(rec.text(), "101"))
		fmt.Fprintln(hin, "exit")
		next()
		cmd.Wait()
		time.Sleep(time.Second)
		r.logf("holder exited; shell alive: %v", conpty.Alive(pid))
		in.Write([]byte("echo AFTER-HOLDER\r"))
		r.logf("I/O after the holder exited works: %v", see("AFTER-HOLDER"))
		time.Sleep(2 * time.Second)
		r.logf("10s check start; shell alive: %v", conpty.Alive(pid))
		time.Sleep(8 * time.Second)
		r.logf("shell alive 10s after holder exit: %v", conpty.Alive(pid))
		in.Write([]byte("exit 5\r"))
		time.Sleep(time.Second)
		r.logf("after exit 5: shell alive %v", conpty.Alive(pid))
		rec.mu.Lock()
		os.WriteFile(args[1]+".bin", rec.out, 0o644)
		rec.mu.Unlock()
	}
	return nil
}
