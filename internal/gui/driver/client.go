package driver

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/userenv"
)

// The client: moseygui -driver (docs/spec/driver.md §3). It is the
// smallest form that a person or an agent can use from a shell [D:
// Claude, 2026-12-23: a command of moseygui itself, so it needs no tool
// that a desktop may not have, such as socat, and it knows where the
// socket is]. With no command it passes JSON lines from stdin to the
// socket and the replies to stdout, for a program that speaks the
// protocol itself.

// Usage is the client's help, in Simplified Technical English.
const Usage = `usage: moseygui -driver [-pid PID | -socket PATH] [COMMAND [ARG...]]

Read and drive a moseygui that runs with MOSEYGUI_DRIVER=1.
Without -pid or -socket, use the one such moseygui of this user.
Without a command, send JSON lines from stdin and print the replies.

Commands:
  tree [-window W]                  print the view tree as JSON
  screen                            print the terminal's text rows
  events [-from N] [-screen FILE]   print the event log as it grows
  wait [-from N] [-timeout D] RE    wait for an event line that RE finds
  focus [-window W] [-surface S] [-id ID | -node N]
                                    give the keys to a surface or a field
  type [-window W] TEXT             type TEXT
  key [-window W] KEY...            press each KEY, for example Ctrl+Shift+N
  press [-window W] [-surface S] (-id ID | -node N)
                                    press a component
  click [-window W] [-button B] [-clicks N] X Y
                                    click N times (default 1) at pixel X, Y
  drag [-window W] X Y TOX TOY      press at X, Y, move to TOX, TOY, release
  scroll [-window W] X Y STEPS      turn the wheel STEPS notches at X, Y
  buttons LAYOUT                    set the window buttons, as GNOME does
  screenshot [-window W] FILE       write a PNG of the window to FILE
`

// dialWait bounds the wait for a moseygui's socket, and dialRetry is how
// often the client tries again in that time [D: Claude, 2026-12-23: a
// moseygui makes its socket before its window opens].
const (
	dialWait  = 60 * time.Second
	dialRetry = 20 * time.Millisecond
)

// Main is moseygui -driver with args, the arguments after -driver. dirs
// says where the sockets are. It gives the exit status.
func Main(args []string, dirs userenv.Dirs, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("moseygui -driver", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pid := fs.Int("pid", 0, "")
	socket := fs.String("socket", "", "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, "moseygui -driver: %v\n%s", err, Usage)
		return 2
	}
	rest := fs.Args()
	if len(rest) > 0 && (rest[0] == "-h" || rest[0] == "help") {
		fmt.Fprint(stdout, Usage)
		return 0
	}
	var cmd *command
	if len(rest) > 0 {
		var err error
		if cmd, err = parseCommand(rest); err != nil {
			fmt.Fprintf(stderr, "moseygui -driver: %v\n%s", err, Usage)
			return 2
		}
	}
	conn, err := dial(dirs, *pid, *socket)
	if err != nil {
		fmt.Fprintf(stderr, "moseygui -driver: %v\n", err)
		return 1
	}
	defer conn.Close()
	if cmd == nil {
		return raw(conn, stdin, stdout, stderr)
	}
	if err := cmd.run(conn, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "moseygui -driver: %v\n", err)
		return 1
	}
	return 0
}

// dial connects to the socket named, or that of the moseygui pid, or to
// the one live socket in the directory. For a pid it waits until the
// socket accepts, while the process runs.
func dial(dirs userenv.Dirs, pid int, socket string) (net.Conn, error) {
	switch {
	case socket != "":
		return dialPath(socket)
	case pid > 0:
		path := SocketPath(dirs, pid)
		deadline := time.Now().Add(dialWait)
		for {
			c, err := dialPath(path)
			if err == nil {
				return c, nil
			}
			if !alive(pid) {
				return nil, fmt.Errorf("moseygui %d ended with no driver socket", pid)
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("moseygui %d has no driver socket after %v: %w", pid, dialWait, err)
			}
			time.Sleep(dialRetry)
		}
	}
	paths, all := sockets(dirs)
	var live []net.Conn
	var pids []string
	for i, p := range paths {
		if c, err := dialPath(p); err == nil {
			live = append(live, c)
			pids = append(pids, all[i])
		}
	}
	switch len(live) {
	case 0:
		return nil, errors.New("no moseygui of this user runs with MOSEYGUI_DRIVER=1")
	case 1:
		return live[0], nil
	}
	for _, c := range live {
		c.Close()
	}
	return nil, fmt.Errorf("more than one moseygui has a driver (pids %s): give -pid", strings.Join(pids, ", "))
}

// raw copies stdin's lines to c and c's lines to stdout, until c closes.
// At the end of stdin it closes its side of a socket, so moseygui
// answers what it has and closes. A Windows named pipe has no half
// close, so there raw counts: it ends once each request line has its
// reply (rawCount).
func raw(c net.Conn, stdin io.Reader, stdout, stderr io.Writer) int {
	if hc, ok := c.(interface{ CloseWrite() error }); ok {
		go func() {
			io.Copy(c, stdin)
			hc.CloseWrite()
		}()
		if _, err := io.Copy(stdout, c); err != nil {
			fmt.Fprintf(stderr, "moseygui -driver: %v\n", err)
			return 1
		}
		return 0
	}
	return rawCount(c, stdin, stdout, stderr)
}

// rawCount is raw for a connection with no half close. Each request
// line has one reply line, but an events request streams until moseygui
// ends (§4), so after one the count never ends, as with a socket.
func rawCount(c net.Conn, stdin io.Reader, stdout, stderr io.Writer) int {
	var mu sync.Mutex
	sent, got, done, stream := 0, 0, false, false
	// finish ends the copy of the replies once nothing more is due. The
	// caller holds mu.
	finish := func() {
		if done && !stream && got >= sent {
			c.Close()
		}
	}
	go func() {
		r := bufio.NewReaderSize(stdin, MaxLine)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				if line[len(line)-1] != '\n' {
					// moseygui reads a line at its newline, and this
					// connection has no end of input to stand for one.
					line = append(line, '\n')
				}
				var q struct{ Op string }
				json.Unmarshal(line, &q)
				mu.Lock()
				sent++
				stream = stream || q.Op == "events"
				mu.Unlock()
				if _, werr := c.Write(line); werr != nil {
					return
				}
			}
			if err != nil {
				break
			}
		}
		mu.Lock()
		done = true
		finish()
		mu.Unlock()
	}()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if _, werr := stdout.Write(line); werr != nil {
				fmt.Fprintf(stderr, "moseygui -driver: %v\n", werr)
				return 1
			}
			mu.Lock()
			got++
			finish()
			mu.Unlock()
		}
		if err != nil {
			mu.Lock()
			ended := done && !stream && got >= sent
			mu.Unlock()
			if ended || errors.Is(err, io.EOF) {
				return 0
			}
			fmt.Fprintf(stderr, "moseygui -driver: %v\n", err)
			return 1
		}
	}
}

// command is one parsed command: its request, and what it does with the
// reply.
type command struct {
	req map[string]any
	// screenFile is where events keeps the newest screen; out is where
	// screenshot writes its PNG.
	screenFile, out string
}

// parseCommand is the request of one command line.
func parseCommand(args []string) (*command, error) {
	name, args := args[0], args[1:]
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	window := fs.String("window", "", "")
	surface := fs.String("surface", "", "")
	id := fs.String("id", "", "")
	node := fs.String("node", "", "")
	from := fs.Uint64("from", 0, "")
	timeout := fs.Duration("timeout", 0, "")
	button := fs.String("button", "", "")
	clicks := fs.Uint("clicks", 0, "")
	screenFile := fs.String("screen", "", "")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	pos := fs.Args()
	c := &command{req: map[string]any{"op": name}}
	set := func(k string, v any) { c.req[k] = v }
	if *window != "" {
		set("window", *window)
	}
	if *surface != "" {
		set("surface", json.Number(*surface))
	}
	if *id != "" {
		set("id", *id)
	}
	if *node != "" {
		set("node", json.Number(*node))
	}
	if *from > 0 {
		set("from", *from)
	}
	if *timeout > 0 {
		set("timeout_ms", timeout.Milliseconds())
	}
	if *button != "" {
		set("button", *button)
	}
	if *clicks > 0 {
		set("clicks", *clicks)
	}
	args1 := func(what string) (string, error) {
		if len(pos) != 1 {
			return "", fmt.Errorf("%s takes %s", name, what)
		}
		return pos[0], nil
	}
	number := func(s string) (json.Number, error) {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "", fmt.Errorf("%s: %q is not a number", name, s)
		}
		return json.Number(s), nil
	}
	switch Op(name) {
	case OpTree, OpScreen, OpFocus, OpPress:
		if len(pos) != 0 {
			return nil, fmt.Errorf("%s takes no arguments", name)
		}
	case OpEvents:
		c.screenFile = *screenFile
		if c.screenFile != "" {
			set("screens", true)
		}
	case OpWait:
		re, err := args1("one pattern")
		if err != nil {
			return nil, err
		}
		set("match", re)
	case OpType:
		text, err := args1("one text")
		if err != nil {
			return nil, err
		}
		set("text", text)
	case OpKey:
		if len(pos) == 0 {
			return nil, errors.New("key takes one key or more")
		}
		set("key", pos)
	case OpClick, OpScroll, OpDrag:
		keys := map[Op][]string{OpClick: {"x", "y"}, OpScroll: {"x", "y", "steps"}, OpDrag: {"x", "y", "to_x", "to_y"}}[Op(name)]
		if len(pos) != len(keys) {
			return nil, fmt.Errorf("%s takes %d numbers", name, len(keys))
		}
		for i, k := range keys {
			n, err := number(pos[i])
			if err != nil {
				return nil, err
			}
			set(k, n)
		}
	case OpButtons:
		l, err := args1("one layout")
		if err != nil {
			return nil, err
		}
		set("layout", l)
	case OpScreenshot:
		out, err := args1("one file")
		if err != nil {
			return nil, err
		}
		c.out = out
	default:
		return nil, fmt.Errorf("no command %q", name)
	}
	return c, nil
}

// send writes one request line.
func send(c net.Conn, req map[string]any) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = c.Write(append(b, '\n'))
	return err
}

// answer is a reply's members that the client reads.
type answer struct {
	OK     bool            `json:"ok"`
	Error  string          `json:"error"`
	Seq    uint64          `json:"seq"`
	Line   *string         `json:"line"`
	Lost   uint64          `json:"lost"`
	Screen []string        `json:"screen"`
	Rows   []string        `json:"rows"`
	PNG    string          `json:"png"`
	Tree   json.RawMessage `json:"tree"`
}

func (c *command) run(conn net.Conn, stdout, stderr io.Writer) error {
	r := bufio.NewReaderSize(conn, 1<<20)
	if keys, ok := c.req["key"].([]string); ok {
		// One request for each key, in order.
		for _, k := range keys {
			c.req["key"] = k
			if err := send(conn, c.req); err != nil {
				return err
			}
			if err := expect(r); err != nil {
				return err
			}
		}
		return nil
	}
	if err := send(conn, c.req); err != nil {
		return err
	}
	if c.req["op"] == string(OpEvents) {
		return c.events(r, stdout, stderr)
	}
	var a answer
	if err := ReadReply(r, &a); err != nil {
		return err
	}
	if !a.OK {
		return errors.New(a.Error)
	}
	switch Op(c.req["op"].(string)) {
	case OpTree:
		// Indent the reply's own bytes: a node's key is a 64-bit
		// integer, which a float would round.
		var b bytes.Buffer
		if err := json.Indent(&b, a.Tree, "", "  "); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s\n", b.Bytes())
	case OpScreen:
		// One write for the whole screen. A reader that stops at its
		// first match, such as grep -q, closes the pipe: with one write
		// for each row, the next write then got SIGPIPE, and the
		// command failed under set -o pipefail with the row shown
		// (status 141, gui-smoke.sh's "the driver's screen does not
		// show driver-N" under load).
		var b strings.Builder
		for _, row := range a.Rows {
			b.WriteString(row)
			b.WriteByte('\n')
		}
		if _, err := io.WriteString(stdout, b.String()); err != nil {
			return err
		}
	case OpWait:
		if a.Line != nil {
			fmt.Fprintln(stdout, *a.Line)
		}
	case OpScreenshot:
		b, err := base64.StdEncoding.DecodeString(a.PNG)
		if err != nil {
			return err
		}
		return os.WriteFile(c.out, b, 0o600)
	}
	return nil
}

// expect reads one reply and gives its error.
func expect(r *bufio.Reader) error {
	var a answer
	if err := ReadReply(r, &a); err != nil {
		return err
	}
	if !a.OK {
		return errors.New(a.Error)
	}
	return nil
}

// events prints each line of the log as it comes, until moseygui ends,
// and keeps the newest screen in c.screenFile.
func (c *command) events(r *bufio.Reader, stdout, stderr io.Writer) error {
	out := bufio.NewWriter(stdout)
	defer out.Flush()
	for {
		var a answer
		if err := ReadReply(r, &a); err != nil {
			// The end of the log is moseygui's end.
			return nil
		}
		switch {
		case a.Error != "":
			return errors.New(a.Error)
		case a.Lost > 0:
			fmt.Fprintf(stderr, "moseygui -driver: %d lines lost: the reader fell behind\n", a.Lost)
		case a.Line != nil:
			fmt.Fprintln(out, *a.Line)
			// A reader of the output, such as the harness, sees each line
			// as it comes.
			if r.Buffered() == 0 {
				out.Flush()
			}
		case a.Screen != nil && c.screenFile != "":
			out.Flush()
			if err := writeScreen(c.screenFile, a.Screen); err != nil {
				return err
			}
		}
	}
}

// writeScreen writes rows to path through a temporary file, so a reader
// never sees half a screen. The temporary file has a name of its own:
// two readers can keep one screen file, as the harness does for a new
// window, and with one shared name the rename of one took the file from
// the other (CI run 52473499732). replace keeps the rename atomic on
// Windows too, while the other reader replaces the same file.
func writeScreen(path string, rows []string) error {
	var b strings.Builder
	for _, row := range rows {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("writing the screen: %w", err)
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = replace(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("writing the screen: %w", err)
	}
	return nil
}
