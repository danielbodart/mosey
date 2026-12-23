package driver

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Sink is what moseygui tells the driver: each line of its event log and
// each new screen. moseygui calls it from any goroutine.
type Sink interface {
	// On says whether the driver is on, so that moseygui makes a line
	// only when someone can read it.
	On() bool
	// Event adds one line to the event log.
	Event(line string)
	// Screen is the newest screen's text rows.
	Screen(rows []string)
	// Close ends the driver: it gives each reader of the log what it
	// has not read yet, and removes the socket.
	Close()
}

// Off is the Sink of a moseygui whose driver is off: it keeps nothing.
type Off struct{}

func (Off) On() bool        { return false }
func (Off) Event(string)    {}
func (Off) Screen([]string) {}
func (Off) Close()          {}

// Target is the window that the driver reads and acts on (cmd/moseygui).
// Each method may be called from any goroutine, more than one at once.
type Target interface {
	// Tree is the tree of the window named, or of every window for "".
	Tree(window string) (Tree, error)
	// Act does one act: focus, type, key, press, click, scroll or
	// buttons. It goes through the handler that the user's own key or
	// click reaches.
	Act(r Request) error
	// Screenshot is a PNG of the window named, drawn in the process.
	Screenshot(window string) ([]byte, error)
}

// The event log's size and the wait for a frame [D: Claude, 2026-12-23].
const (
	// MaxEvents is how many lines the log keeps: a reader that starts
	// late, such as the harness's recorder, still gets every line from
	// the start, and the log stays a few MB at most.
	MaxEvents = 16384
	// flushWait bounds how long Close waits for the readers to take the
	// rest of the log.
	flushWait = 2 * time.Second
)

// Server is the driver's socket and its event log. It is the Sink of a
// moseygui whose driver is on.
type Server struct {
	ln   *net.UnixListener
	path string

	mu sync.Mutex
	// lines holds the event log: seq n is at lines[n%MaxEvents], for the
	// last MaxEvents seqs before next. Seqs start at 1.
	lines []string
	next  uint64
	// screen is the newest screen, and screenGen counts the screens.
	screen    []string
	screenGen uint64
	// wake is closed and made again at each change, so a reader waits
	// on it.
	wake   chan struct{}
	closed bool
	// readers counts the streams that are still sending.
	readers sync.WaitGroup
}

var _ Sink = (*Server)(nil)

func newServer() *Server {
	return &Server{lines: make([]string, MaxEvents), next: 1, wake: make(chan struct{})}
}

// SocketDir is where the driver's sockets are: a directory of the user's
// own in the runtime directory, or in the temporary one where there is
// no runtime directory (macOS). userenv.Dirs's Temp is never "".
func SocketDir(d userenv.Dirs) string {
	base := d.Runtime
	if base == "" {
		base = d.Temp
	}
	return filepath.Join(base, "moseygui-driver")
}

// SocketPath is the socket of the moseygui with process id pid.
func SocketPath(d userenv.Dirs, pid int) string {
	return filepath.Join(SocketDir(d), strconv.Itoa(pid)+".sock")
}

// Listen makes the driver's socket for the moseygui with process id pid:
// mode 0600, in a directory of mode 0700 that this user owns.
func Listen(d userenv.Dirs, pid int) (*Server, error) {
	dir := SocketDir(d)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("making the driver's directory: %w", err)
	}
	if err := checkPrivate(dir); err != nil {
		return nil, err
	}
	path := SocketPath(d, pid)
	// A socket with this name is a dead process's: pids are not
	// reused while their process runs.
	os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listening on the driver's socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, fmt.Errorf("listening on the driver's socket: %w", err)
	}
	s := newServer()
	s.ln, s.path = ln, path
	return s, nil
}

// checkPrivate refuses a directory that is a link, that another user
// owns, or that others can reach. The owner comes from the kernel, so
// the uid to compare does too (AGENTS.md, Style).
func checkPrivate(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("checking the driver's directory: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !fi.IsDir():
		return fmt.Errorf("the driver's directory %s is not a directory", dir)
	case !ok || int(st.Uid) != os.Getuid():
		return fmt.Errorf("the driver's directory %s is owned by someone else", dir)
	case fi.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("the driver's directory %s has mode %#o, not 0700", dir, fi.Mode().Perm())
	}
	return nil
}

// Path is the socket's path.
func (s *Server) Path() string { return s.path }

func (s *Server) On() bool { return true }

// Event adds line to the log and wakes the readers.
func (s *Server) Event(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.lines[s.next%MaxEvents] = line
	s.next++
	s.wakeLocked()
}

// Screen keeps rows as the newest screen and wakes the readers.
func (s *Server) Screen(rows []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.screen = rows
	s.screenGen++
	s.wakeLocked()
}

func (s *Server) wakeLocked() {
	close(s.wake)
	s.wake = make(chan struct{})
}

// Close stops the socket, lets each reader take the rest of the log for
// up to flushWait, and removes the socket.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.wakeLocked()
	s.mu.Unlock()
	if s.ln != nil {
		s.ln.Close()
	}
	done := make(chan struct{})
	go func() { s.readers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(flushWait):
	}
	if s.path != "" {
		os.Remove(s.path)
	}
}

// entry is one line of the log.
type entry struct {
	seq  uint64
	line string
}

// since is the lines from seq from on, how many lines before them the
// log no longer holds, the last seq, the screen's generation, whether the
// log is closed, and the channel that the next change closes.
func (s *Server) since(from uint64) (out []entry, lost, last, gen uint64, closed bool, wake chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldest := uint64(1)
	if s.next > MaxEvents {
		oldest = s.next - MaxEvents
	}
	if from == 0 {
		from = oldest
	}
	if from < oldest {
		lost, from = oldest-from, oldest
	}
	for n := from; n < s.next; n++ {
		out = append(out, entry{n, s.lines[n%MaxEvents]})
	}
	return out, lost, s.next - 1, s.screenGen, s.closed, s.wake
}

// last is the seq of the newest line, 0 for none.
func (s *Server) last() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next - 1
}

func (s *Server) newestScreen() ([]string, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.screen, s.screenGen
}

// Serve accepts on the socket until Close, and serves each connection of
// this user's processes. A connection of any other uid is closed
// unanswered.
func (s *Server) Serve(t Target) {
	for {
		c, err := s.ln.AcceptUnix()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			log.Printf("moseygui: accepting on the driver's socket: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if !samePeer(c) {
			c.Close()
			continue
		}
		go s.serveConn(c, t)
	}
}

// samePeer says whether the process at the other end of c runs as this
// user. The uid is the kernel's own (ipc.PeerUID), as for the session
// socket; on a platform with no peer credentials it is never so.
func samePeer(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	uid, perr := -1, error(nil)
	if err := raw.Control(func(fd uintptr) { uid, perr = ipc.PeerUID(int(fd)) }); err != nil || perr != nil {
		return false
	}
	return uid == os.Getuid()
}

// serveConn reads request lines from c and answers each, in order, until
// c or the server closes. A line over MaxLine ends the connection: the
// next line's start is not sure.
func (s *Server) serveConn(c net.Conn, t Target) {
	defer c.Close()
	r := bufio.NewReaderSize(c, MaxLine)
	w := bufio.NewWriter(c)
	for {
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			reply(w, failure(refuse("a line over %d bytes", MaxLine)))
			return
		}
		if len(bytes.TrimSpace(line)) > 0 {
			if !s.handle(line, w, t) {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// handle answers one request line on w, and says whether the connection
// goes on. A line that Parse refuses gets an error reply and calls
// nothing of t.
func (s *Server) handle(line []byte, w *bufio.Writer, t Target) bool {
	req, err := Parse(line)
	if err != nil {
		return reply(w, failure(err))
	}
	switch req.Op {
	case OpTree:
		tree, err := t.Tree(req.Window)
		if err != nil {
			return reply(w, failure(err))
		}
		return reply(w, map[string]any{"ok": true, "seq": s.last(), "tree": tree})
	case OpScreen:
		rows, _ := s.newestScreen()
		if rows == nil {
			rows = []string{}
		}
		return reply(w, map[string]any{"ok": true, "seq": s.last(), "rows": rows})
	case OpScreenshot:
		png, err := t.Screenshot(req.Window)
		if err != nil {
			return reply(w, failure(err))
		}
		return reply(w, map[string]any{"ok": true, "seq": s.last(), "png": base64.StdEncoding.EncodeToString(png)})
	case OpEvents:
		s.stream(req, w)
		return false
	case OpWait:
		return s.wait(req, w)
	}
	// An act. Its seq is the last line before it, so a wait from the
	// next seq sees every line that the act made.
	before := s.last()
	if err := t.Act(req); err != nil {
		return reply(w, failure(err))
	}
	return reply(w, map[string]any{"ok": true, "seq": before})
}

func failure(err error) map[string]any {
	return map[string]any{"ok": false, "error": err.Error()}
}

// reply writes v as one line and says whether the write went.
func reply(w *bufio.Writer, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(failure(err))
	}
	b = append(b, '\n')
	if _, err := w.Write(b); err != nil {
		return false
	}
	return w.Flush() == nil
}

// stream sends the log from req.From on, and each new screen when
// req.Screens, until the connection or the log closes. A reader that
// falls more than MaxEvents lines behind is told how many it lost.
func (s *Server) stream(req Request, w *bufio.Writer) {
	s.readers.Add(1)
	defer s.readers.Done()
	from := req.From
	var sentGen uint64
	for {
		lines, lost, last, gen, closed, wake := s.since(from)
		if lost > 0 && !reply(w, map[string]any{"lost": lost}) {
			return
		}
		for _, e := range lines {
			if !reply(w, map[string]any{"seq": e.seq, "line": e.line}) {
				return
			}
		}
		from = last + 1
		if req.Screens && gen != sentGen {
			sentGen = gen
			rows, _ := s.newestScreen()
			if !reply(w, map[string]any{"screen": rows}) {
				return
			}
		}
		if closed {
			return
		}
		<-wake
	}
}

// wait answers with the first line from req.From on that req.Match
// finds, or a failure after req.Timeout or when the log closes.
func (s *Server) wait(req Request, w *bufio.Writer) bool {
	timeout := time.NewTimer(req.Timeout)
	defer timeout.Stop()
	from := req.From
	for {
		lines, _, last, _, closed, wake := s.since(from)
		for _, e := range lines {
			if req.Match.MatchString(e.line) {
				return reply(w, map[string]any{"ok": true, "seq": e.seq, "line": e.line})
			}
		}
		from = last + 1
		if closed {
			return reply(w, failure(errors.New("moseygui ended before a line matched")))
		}
		select {
		case <-wake:
		case <-timeout.C:
			return reply(w, failure(fmt.Errorf("no line matched in %v", req.Timeout)))
		}
	}
}

// ReadReply reads one reply line from r into v: the client's side.
func ReadReply(r *bufio.Reader, v any) error {
	line, err := r.ReadBytes('\n')
	if err != nil {
		if err == io.EOF && len(line) == 0 {
			return errors.New("moseygui closed the driver's socket")
		}
		if err != io.EOF {
			return err
		}
	}
	return json.Unmarshal(line, v)
}
