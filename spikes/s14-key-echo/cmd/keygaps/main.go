// Command keygaps runs a command on a new pty and records when each read
// of the keyboard came and how many keys of each class it held. It never
// records the keys (package keygaps). Spike S14 builds its typist model
// from these recordings (docs/spec/ui.md §3.9).
//
//	keygaps -label typing [-o FILE] [-- CMD [ARGS...]]
//	keygaps -summary FILE...
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/pty"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/spikes/s14-key-echo/keygaps"
)

const usage = `Usage:
  keygaps -label LABEL [-o FILE] [-- CMD [ARGS...]]
  keygaps -summary FILE...

Record the times and sizes of your key reads. The keys are never recorded.
CMD runs on a new pty. The default CMD is $SHELL.
The default FILE is recordings/keygaps-LABEL-YYYYMMDD-HHMMSS.tsv.

Flags:
`

func main() {
	os.Exit(run(os.Args[1:], os.Getenv("SHELL")))
}

func run(args []string, shell string) int {
	fs := flag.NewFlagSet("keygaps", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, usage)
		fs.PrintDefaults()
	}
	label := fs.String("label", "", "name of the session, for example typing or dictation")
	out := fs.String("o", "", "the recording file")
	summary := fs.Bool("summary", false, "print statistics of the recordings that follow")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *summary {
		if err := summarize(os.Stdout, fs.Args()); err != nil {
			fmt.Fprintln(os.Stderr, "keygaps:", err)
			return 1
		}
		return 0
	}
	if !keygaps.ValidLabel(*label) {
		fmt.Fprintln(os.Stderr, "keygaps: give -label: 1 to 32 letters, digits, - or _")
		fs.Usage()
		return 2
	}
	argv := fs.Args()
	if len(argv) == 0 {
		if shell == "" {
			shell = "/bin/sh"
		}
		argv = []string{shell}
	}
	start := time.Now()
	path := *out
	if path == "" {
		path = filepath.Join("recordings", "keygaps-"+*label+"-"+start.Format("20060102-150405")+".tsv")
	}
	status, err := record(path, *label, start, argv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "keygaps:", err)
		return 1
	}
	return status
}

func summarize(w io.Writer, files []string) error {
	if len(files) == 0 {
		return errors.New("-summary needs at least one file")
	}
	var all [][]keygaps.Read
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return fmt.Errorf("opening a recording: %w", err)
		}
		reads, err := keygaps.ParseRecording(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("reading %s: %w", name, err)
		}
		keygaps.Summarize(reads).Write(w, name)
		all = append(all, reads)
	}
	if len(files) > 1 {
		keygaps.Pool(all).Write(w, "pooled")
	}
	return nil
}

// record runs argv on a new pty, copies the keyboard to it and its output
// to stdout unchanged, and records each read of the keyboard to path. It
// returns argv's exit status.
func record(path, label string, start time.Time, argv []string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, fmt.Errorf("making the recording's directory: %w", err)
	}
	// O_EXCL: a new recording never overwrites an old one.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, fmt.Errorf("creating the recording: %w", err)
	}
	defer file.Close()
	// Each line goes to the file at once, unbuffered: if keygaps dies, the
	// recording up to then is still there. One write per key read is
	// cheap next to the read itself.
	rec, err := keygaps.NewRecorder(file, label, start)
	if err != nil {
		return 0, err
	}
	defer rec.Close()

	// A stdin that is not a terminal (a pipe, in a test) is recorded too,
	// but there is no raw mode and no window size to follow.
	tty, err := terminal.Open(os.Stdin, os.Stdout)
	if err != nil && !errors.Is(err, terminal.ErrNotATerminal) {
		return 0, fmt.Errorf("opening the terminal: %w", err)
	}
	size := pty.Size{Cols: 80, Rows: 24}
	if tty != nil {
		defer tty.Close()
		if c, r, err := tty.Size(); err == nil && c > 0 && r > 0 {
			size = pty.Size{Cols: c, Rows: r}
		}
	}

	master, slave, err := pty.Open(size)
	if err != nil {
		return 0, fmt.Errorf("opening a pty: %w", err)
	}
	defer master.Close()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	// The command leads a new session with the pty as its controlling
	// terminal, so Ctrl-C and job control reach it as in any terminal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		slave.Close()
		return 0, fmt.Errorf("starting %s: %w", argv[0], err)
	}
	slave.Close()

	fmt.Fprintf(os.Stderr, "keygaps: recording to %s\n", path)
	if tty != nil {
		if err := tty.Raw(); err != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return 0, fmt.Errorf("putting the terminal in raw mode: %w", err)
		}
		go func() {
			for range tty.Resized() {
				if c, r, err := tty.Size(); err == nil && c > 0 && r > 0 {
					pty.SetSize(master, pty.Size{Cols: c, Rows: r})
				}
			}
		}()
	}

	go copyKeys(rec, master, os.Stdin, tty == nil)
	outDone := make(chan struct{})
	go func() {
		// On Linux the read gives EIO once the last holder of the slave
		// has closed it: that is the end of the output.
		io.Copy(os.Stdout, master)
		close(outDone)
	}()

	waitErr := cmd.Wait()
	// The output still in the pty comes before the exit. A background
	// process that keeps the slave open would hold the copy forever, so
	// the wait for it is bounded. This is a tool for a person, not a test.
	select {
	case <-outDone:
	case <-time.After(500 * time.Millisecond):
	}
	if tty != nil {
		tty.Restore()
	}
	rec.Close()
	fmt.Fprintf(os.Stderr, "keygaps: recorded to %s\n", path)
	return exitStatus(waitErr)
}

// copyKeys reads the keyboard, records each read and passes its bytes to
// the pty unchanged. When a stdin that is not a terminal ends, it sends
// the pty's end-of-file key (Ctrl-D, VEOF), so a shell that reads it ends
// too.
func copyKeys(rec *keygaps.Recorder, master *os.File, in io.Reader, pipe bool) {
	buf := make([]byte, 4096)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			rec.Record(time.Now(), buf[:n])
			if _, werr := master.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if pipe {
				master.Write([]byte{0x04})
			}
			return
		}
	}
}

// exitStatus is the shell's convention: the code, or 128 and the signal.
func exitStatus(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 0, fmt.Errorf("waiting for the command: %w", err)
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), nil
	}
	return exit.ExitCode(), nil
}
