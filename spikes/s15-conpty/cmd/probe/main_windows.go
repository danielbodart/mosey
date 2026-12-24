// Command probe is S15's Windows side. It drives shells on a ConPTY from a
// script and records every byte ConPTY writes (run), tries each
// CreatePseudoConsole flag (flags), tests who must hold the ConPTY
// handles (lifetime, holder), and is itself a target program that writes
// VT and reports what it sees (emit, env, ctrlc).
//
// Captures go to files; cmd/analyze reads them on Linux.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"mosey.spike/s15-conpty/conpty"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: probe run|flags|lifetime|holder|emit|env|ctrlc ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = run(os.Args[2:])
	case "flags":
		err = flags(os.Args[2:])
	case "lifetime":
		err = lifetime(os.Args[2:])
	case "holder":
		err = holder(os.Args[2:])
	case "emit":
		err = emit(os.Args[2:])
	case "env":
		err = envReport(os.Args[2:])
	case "ctrlc":
		err = ctrlc(os.Args[2:])
	default:
		err = fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "probe:", err)
		os.Exit(1)
	}
}

// recorder keeps every byte read from ConPTY and a log of events.
type recorder struct {
	mu     sync.Mutex
	start  time.Time
	out    []byte
	events *os.File
	answer bool
	in     *os.File
	seen   int // queries already scanned up to here
}

func (r *recorder) logf(format string, a ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logLocked(format, a...)
}

func (r *recorder) logLocked(format string, a ...any) {
	fmt.Fprintf(r.events, "%7.1fms off=%d %s\n",
		float64(time.Since(r.start).Microseconds())/1000, len(r.out), fmt.Sprintf(format, a...))
}

var queryRE = regexp.MustCompile(`\x1b\[(6n|0?c|>0?c|>0?q|\?u|\?2026\$p|18t|14t)|\x1b\](10|11|4;\d+);\?(\x07|\x1b\\)`)

func (r *recorder) feed(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out = append(r.out, b...)
	from := r.seen - 16
	if from < 0 {
		from = 0
	}
	for _, m := range queryRE.FindAllIndex(r.out[from:], -1) {
		s, e := m[0]+from, m[1]+from
		if e <= r.seen {
			continue
		}
		q := r.out[s:e]
		r.logLocked("query-from-conpty %q", q)
		if r.answer {
			var rep string
			switch {
			case bytes.Equal(q, []byte("\x1b[6n")):
				rep = "\x1b[1;1R"
			case bytes.HasSuffix(q, []byte("c")) && !bytes.Contains(q, []byte(">")):
				rep = "\x1b[?62;22c"
			// Queries ConPTY passes out (S15 §4): does the host's
			// reply reach the program?
			case bytes.Equal(q, []byte("\x1b[?u")):
				rep = "\x1b[?0u"
			case bytes.Equal(q, []byte("\x1b[14t")):
				rep = "\x1b[4;500;800t"
			}
			if rep != "" {
				r.in.Write([]byte(rep))
				r.logLocked("answered %q", rep)
			}
		}
	}
	r.seen = len(r.out)
}

var escRE = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[P_^][^\x1b]*\x1b\\|[()][0-9A-Za-z]|[=>78MDEHc])`)

// text is the output with escape sequences removed, for wait.
func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return escRE.ReplaceAllString(string(r.out), "")
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cols := fs.Int("cols", 80, "")
	rows := fs.Int("rows", 25, "")
	fl := fs.Uint("flags", 0, "CreatePseudoConsole flags")
	cmd := fs.String("cmd", "cmd.exe", "command line")
	script := fs.String("script", "", "script file")
	out := fs.String("out", "cap", "output prefix: <out>.bin and <out>.log")
	answer := fs.Bool("answer", false, "answer DSR and DA1 that ConPTY sends")
	dir := fs.String("dir", "", "working directory")
	var extra multi
	fs.Var(&extra, "env", "KEY=VALUE added to the environment")
	fs.Parse(args)

	ev, err := os.Create(*out + ".log")
	if err != nil {
		return err
	}
	defer ev.Close()
	p, err := conpty.New(*cols, *rows, uint32(*fl))
	if err != nil {
		fmt.Fprintf(ev, "create failed: %v\n", err)
		return err
	}
	rec := &recorder{start: time.Now(), events: ev, answer: *answer, in: p.In}
	rec.logf("created %dx%d flags=%#x", *cols, *rows, *fl)
	var env []string
	if len(extra) > 0 {
		env = append(os.Environ(), extra...)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64<<10)
		for {
			n, err := p.Out.Read(buf)
			if n > 0 {
				rec.feed(buf[:n])
			}
			if err != nil {
				rec.logf("output read ended: %v", err)
				return
			}
		}
	}()
	proc, err := p.Start(*cmd, *dir, env)
	if err != nil {
		rec.logf("start failed: %v", err)
		return err
	}
	p.CloseConPTYEnds()
	rec.logf("started pid=%d %q", proc.PID, *cmd)
	exited := false
	go func() {
		code, _ := proc.Wait(windows.INFINITE)
		rec.logf("shell exited code=%d (%#x)", code, code)
	}()

	lines, err := readScript(*script)
	if err != nil {
		return err
	}
	mark := 0
	for _, ln := range lines {
		verb, rest, _ := strings.Cut(ln, " ")
		switch verb {
		case "wait":
			want, msS := rest, ""
			if q, err := strconv.QuotedPrefix(rest); err == nil {
				want, _ = strconv.Unquote(q)
				msS = strings.TrimSpace(rest[len(q):])
			}
			ms := 8000
			if msS != "" {
				ms, _ = strconv.Atoi(msS)
			}
			deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
			for {
				t := rec.text()
				if i := strings.Index(t[min(mark, len(t)):], want); i >= 0 {
					mark += i + len(want)
					rec.logf("saw %q", want)
					break
				}
				if time.Now().After(deadline) {
					rec.logf("TIMEOUT waiting for %q", want)
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		case "sleep":
			ms, _ := strconv.Atoi(rest)
			time.Sleep(time.Duration(ms) * time.Millisecond)
		case "send":
			s, err := strconv.Unquote(rest)
			if err != nil {
				return fmt.Errorf("script line %q: %w", ln, err)
			}
			rec.logf("send %q", s)
			if _, err := p.In.Write([]byte(s)); err != nil {
				rec.logf("send failed: %v", err)
			}
		case "resize":
			var c, r int
			fmt.Sscanf(rest, "%d %d", &c, &r)
			err := p.Resize(c, r)
			rec.logf("resize %dx%d err=%v", c, r, err)
		case "mark":
			rec.logf("MARK %s", rest)
		case "close":
			rec.logf("ClosePseudoConsole begin")
			p.Close()
			rec.logf("ClosePseudoConsole returned")
		case "exit":
			ms, _ := strconv.Atoi(rest)
			if ms == 0 {
				ms = 5000
			}
			code, ok := proc.Wait(uint32(ms))
			rec.logf("exit-check exited=%v code=%d", ok, code)
			exited = exited || ok
		default:
			return fmt.Errorf("unknown script verb %q", verb)
		}
	}
	if _, ok := proc.Wait(0); !ok {
		rec.logf("shell still running at script end: terminating it")
		windows.TerminateProcess(proc.Handle, 9)
		proc.Wait(2000)
	}
	p.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		rec.logf("output did not reach EOF 3s after close")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return os.WriteFile(*out+".bin", rec.out, 0o644)
}

func readScript(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out = append(out, l)
	}
	return out, sc.Err()
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

// flags tries each flag bit and some combinations, and for each one that
// CreatePseudoConsole accepts, records the first output of `cmd /c echo`.
func flags(args []string) error {
	prefix := "flags"
	if len(args) > 0 {
		prefix = args[0]
	}
	rep, err := os.Create(prefix + ".txt")
	if err != nil {
		return err
	}
	defer rep.Close()
	for _, f := range []uint32{0, 1, 2, 4, 8, 0x10, 0x20, 0x40, 0x80, 0x100, 0x8000_0000, 1 | 2, 1 | 4, 8 | 1, 0xF} {
		p, err := conpty.New(80, 25, f)
		if err != nil {
			fmt.Fprintf(rep, "flags=%#x create: %v\n", f, err)
			continue
		}
		var mu sync.Mutex
		var got []byte
		go func() {
			buf := make([]byte, 4096)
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
		proc, err := p.Start(`cmd.exe /c echo FLAGTEST & ping -n 2 127.0.0.1 >nul`, "", nil)
		if err != nil {
			fmt.Fprintf(rep, "flags=%#x start: %v\n", f, err)
			p.Close()
			continue
		}
		p.CloseConPTYEnds()
		_, ok := proc.Wait(4000)
		if !ok {
			// INHERIT_CURSOR waits for a DSR reply; answer it once to see the rest.
			mu.Lock()
			fmt.Fprintf(rep, "flags=%#x no exit in 4s; first bytes %q\n", f, got)
			mu.Unlock()
			p.In.Write([]byte("\x1b[1;1R"))
			_, ok = proc.Wait(4000)
			fmt.Fprintf(rep, "flags=%#x after a DSR reply: exited=%v\n", f, ok)
			if !ok {
				windows.TerminateProcess(proc.Handle, 9)
			}
		}
		p.Close()
		time.Sleep(300 * time.Millisecond)
		mu.Lock()
		fmt.Fprintf(rep, "flags=%#x accepted; output %d bytes: %q\n", f, len(got), got)
		mu.Unlock()
	}
	return nil
}
