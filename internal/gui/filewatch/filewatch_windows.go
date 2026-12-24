package filewatch

import (
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// notifyFilter is what each directory's watch asks ReadDirectoryChangesW
// for: an entry made, removed or renamed (a file or a directory), and a
// write. Windows has no "closed after a write", so a write is a change
// at once, as NOTE_WRITE is on macOS; the one-value C coalesces a run of
// them.
const notifyFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_SIZE

// notifyBuf is the size of each directory's event buffer. 64 KiB is
// the most ReadDirectoryChangesW takes on a network share (its docs).
// A fuller burst makes it return no events, which is a look again.
const notifyBuf = 64 << 10

// busyWait is how long the watch waits before it opens a busy directory
// again [D: Claude, 2026-12-24: short against a human's edit, and only
// while a directory is busy, so it is no poll while all is watched].
const busyWait = 100 * time.Millisecond

// winNode is one watched directory: the names in it that matter, and its
// read in flight.
type winNode struct {
	path string
	// files are the watched files' names in it, and dirs the names of
	// the watched files' directories in it. Windows names are not case
	// sensitive, so the keys are folded (fold).
	files, dirs map[string]bool
	// h is the directory, or windows.InvalidHandle while it does not
	// exist. ov is its read in flight, whose event is ev.
	h   windows.Handle
	ev  windows.Handle
	ov  windows.Overlapped
	buf []byte
}

// winWatch is the state of one Watch. Only its goroutine uses it after
// start, except stop, which only sets the stop event.
type winWatch struct {
	stopEv windows.Handle
	nodes  []*winNode

	// mu guards closed: after run has ended, stopEv is closed, and its
	// number may be another handle's, so stop then does nothing.
	mu     sync.Mutex
	closed bool
}

// fold is the key of a name. NTFS compares names with its own upcase
// table, which strings.ToUpper follows for the names a config has.
func fold(name string) string { return strings.ToUpper(name) }

func start(ws []watched, c chan<- struct{}, done chan struct{}) (func(), error) {
	stopEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateEvent: %w", err)
	}
	w := &winWatch{stopEv: stopEv}
	byPath := map[string]*winNode{}
	node := func(p string) (*winNode, error) {
		if n := byPath[fold(p)]; n != nil {
			return n, nil
		}
		ev, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return nil, fmt.Errorf("CreateEvent: %w", err)
		}
		n := &winNode{path: p, files: map[string]bool{}, dirs: map[string]bool{}, h: windows.InvalidHandle, ev: ev, buf: make([]byte, notifyBuf)}
		byPath[fold(p)] = n
		w.nodes = append(w.nodes, n)
		return n, nil
	}
	for _, x := range ws {
		d, err := node(x.dir)
		if err != nil {
			w.closeAll()
			return nil, err
		}
		d.files[fold(x.name)] = true
		p, err := node(x.parent)
		if err != nil {
			w.closeAll()
			return nil, err
		}
		p.dirs[fold(filepath.Base(x.dir))] = true
	}
	busy, err := w.arm()
	if err != nil {
		w.closeAll()
		return nil, err
	}
	for _, x := range ws {
		if byPath[fold(x.dir)].h == windows.InvalidHandle && byPath[fold(x.parent)].h == windows.InvalidHandle {
			w.closeAll()
			return nil, fmt.Errorf("neither %s nor %s exists", x.dir, x.parent)
		}
	}
	go w.run(c, done, busy)
	return w.stop, nil
}

// stop wakes run, which closes everything.
func (w *winWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		windows.SetEvent(w.stopEv)
	}
}

// arm opens each directory that has no handle, and starts its read. A
// directory that does not exist yet waits for its parent's event. It
// says whether a directory was busy, so that run opens it again later.
func (w *winWatch) arm() (retry bool, err error) {
	for _, n := range w.nodes {
		if n.h != windows.InvalidHandle {
			continue
		}
		p, err := windows.UTF16PtrFromString(n.path)
		if err != nil {
			return false, fmt.Errorf("opening %s: %w", n.path, err)
		}
		// FILE_SHARE_DELETE, so the watch does not keep the directory
		// from being removed or renamed: the user's own tools must work
		// while moseygui runs. BACKUP_SEMANTICS opens a directory.
		h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
		switch {
		case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND),
			errors.Is(err, windows.ERROR_DIRECTORY), errors.Is(err, windows.ERROR_ACCESS_DENIED):
			// Access denied is also what a directory that is being
			// removed gives: it is gone once the last handle closes,
			// and the parent's event says so.
			continue
		case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
			// Another process holds the new entry for a moment, as
			// os.Symlink does while it makes a link [M: Windows 11
			// build 26300, 2026-12-24]. No event says when it lets
			// go, so run opens it again after busyWait.
			retry = true
			continue
		case err != nil:
			return false, fmt.Errorf("opening %s: %w", n.path, err)
		}
		n.h = h
		if err := n.read(); err != nil {
			n.closeHandle()
			continue
		}
	}
	return retry, nil
}

// read starts the next ReadDirectoryChangesW on n. Between two reads the
// system keeps the changes in the handle's own buffer, so none is lost.
func (n *winNode) read() error {
	windows.ResetEvent(n.ev)
	n.ov = windows.Overlapped{HEvent: n.ev}
	return windows.ReadDirectoryChanges(n.h, &n.buf[0], uint32(len(n.buf)), false, notifyFilter, nil, &n.ov, 0)
}

// closeHandle ends n's read and closes the directory. The read is
// cancelled and waited for first, so the system writes no more into
// n.buf or n.ov.
func (n *winNode) closeHandle() {
	if n.h == windows.InvalidHandle {
		return
	}
	windows.CancelIoEx(n.h, &n.ov)
	var got uint32
	windows.GetOverlappedResult(n.h, &n.ov, &got, true)
	windows.CloseHandle(n.h)
	n.h = windows.InvalidHandle
}

// run waits for the reads until stop. After each change it opens the
// directories again, and then signals: so a test, or moseygui, that saw
// the signal knows that a directory which came is watched.
func (w *winWatch) run(c chan<- struct{}, done chan struct{}, busy bool) {
	defer close(done)
	defer close(c)
	defer w.closeAll()
	for {
		hs := []windows.Handle{w.stopEv}
		var on []*winNode
		for _, n := range w.nodes {
			if n.h != windows.InvalidHandle {
				hs = append(hs, n.ev)
				on = append(on, n)
			}
		}
		wait := uint32(windows.INFINITE)
		if busy {
			wait = uint32(busyWait / time.Millisecond)
		}
		r, err := windows.WaitForMultipleObjects(hs, false, wait)
		if err != nil {
			return
		}
		changed := false
		switch i := int(r - windows.WAIT_OBJECT_0); {
		case r == uint32(windows.WAIT_TIMEOUT):
			// A busy directory: what it holds may have changed while
			// it was not watched.
			changed = true
		case i <= 0 || i >= len(hs):
			return // stop, or a wait that failed
		default:
			changed = w.take(on[i-1])
		}
		if changed {
			if busy, err = w.arm(); err != nil {
				return
			}
			signal(c)
		}
	}
}

// take reads the finished read of n, starts the next, and says whether
// a change matters.
func (w *winWatch) take(n *winNode) bool {
	var got uint32
	err := windows.GetOverlappedResult(n.h, &n.ov, &got, false)
	switch {
	case errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR):
		// The handle's buffer overflowed: changes were lost.
		if n.read() != nil {
			n.closeHandle()
		}
		return true
	case err != nil:
		// The directory went: its handle is no use now, and arm opens
		// a new one when the parent's event says it is back.
		n.closeHandle()
		return true
	}
	events := append([]byte(nil), n.buf[:min(int(got), len(n.buf))]...)
	if err := n.read(); err != nil {
		n.closeHandle()
		return true
	}
	if got == 0 {
		return true // too many changes for the buffer: look again
	}
	changed := false
	for _, e := range parseNotify(events) {
		if w.event(n, e) {
			changed = true
		}
	}
	return changed
}

// notifyEvent is one FILE_NOTIFY_INFORMATION record.
type notifyEvent struct {
	action uint32
	name   string
}

// parseNotify reads the records in b. Each offset and length is bounded
// by what b holds before it is used: the system writes whole records,
// but a slice is never read past its end on its word. A cut record ends
// the list, and its name is "", which matters to no node: take already
// looks again for the records before it.
func parseNotify(b []byte) []notifyEvent {
	const head = 12 // NextEntryOffset, Action, FileNameLength
	var out []notifyEvent
	for len(b) >= head {
		next := binary.LittleEndian.Uint32(b[0:4])
		action := binary.LittleEndian.Uint32(b[4:8])
		l := binary.LittleEndian.Uint32(b[8:12])
		if uint64(l) > uint64(len(b)-head) || l%2 != 0 {
			return out
		}
		u := make([]uint16, l/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[head+2*i:])
		}
		out = append(out, notifyEvent{action, string(utf16.Decode(u))})
		if next == 0 || uint64(next) > uint64(len(b)) || next < head {
			return out
		}
		b = b[next:]
	}
	return out
}

// event takes one record of n's directory, and says whether it matters.
func (w *winWatch) event(n *winNode, e notifyEvent) bool {
	name := fold(e.name)
	switch {
	case n.dirs[name]:
		// The watched directory's entry changed: it came, went, was
		// renamed, or a link to it was replaced. A handle kept from
		// before is on what the entry named then, so it closes, and
		// arm opens what the entry names now. A write in the entry
		// (MODIFIED, the directory's own time) is not a change.
		if e.action == windows.FILE_ACTION_MODIFIED {
			return false
		}
		if d := w.node(filepath.Join(n.path, e.name)); d != nil {
			d.closeHandle()
		}
		return true
	case n.files[name]:
		return true
	}
	return false
}

// node is the node at path p, or nil.
func (w *winWatch) node(p string) *winNode {
	for _, n := range w.nodes {
		if fold(n.path) == fold(p) {
			return n
		}
	}
	return nil
}

func (w *winWatch) closeAll() {
	for _, n := range w.nodes {
		n.closeHandle()
		windows.CloseHandle(n.ev)
	}
	w.nodes = nil
	w.mu.Lock()
	defer w.mu.Unlock()
	windows.CloseHandle(w.stopEv)
	w.closed = true
}
