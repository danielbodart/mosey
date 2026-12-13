package filewatch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// mask is what each directory's watch asks for: a file closed after a
// write, an entry renamed in or out, made or removed, and the directory's
// own removal. A plain write without a close is left out, so a file is
// read once its writer has finished, not at each write. IN_MASK_ADD
// because one directory may be both a file's directory and another's
// parent.
const mask = unix.IN_CLOSE_WRITE | unix.IN_MOVED_TO | unix.IN_MOVED_FROM | unix.IN_CREATE |
	unix.IN_DELETE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_MASK_ADD

// dirNode is one watched directory: the names in it that matter.
type dirNode struct {
	// files are the watched files' names in it, and dirs the names of the
	// watched files' directories in it.
	files, dirs map[string]bool
	// wd is the inotify watch, or -1 while the directory does not exist.
	wd int
	// drop is a watch that arm removes before it adds wd again, or -1.
	drop int
}

// inotifyWatch is the state of one Watch. Only its goroutine uses it,
// after start.
type inotifyWatch struct {
	f     *os.File
	rc    syscall.RawConn
	nodes map[string]*dirNode // by path
	byWD  map[int]string      // path by watch
}

func start(ws []watched, c chan<- struct{}, done chan struct{}) (func(), error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("inotify_init1: %w", err)
	}
	// A non-blocking descriptor goes into the runtime's poller, so that
	// Close wakes a blocked read (as internal/addrwatch does).
	w := &inotifyWatch{f: os.NewFile(uintptr(fd), "inotify"), nodes: map[string]*dirNode{}, byWD: map[int]string{}}
	if w.rc, err = w.f.SyscallConn(); err != nil {
		w.f.Close()
		return nil, err
	}
	node := func(p string) *dirNode {
		n := w.nodes[p]
		if n == nil {
			n = &dirNode{files: map[string]bool{}, dirs: map[string]bool{}, wd: -1, drop: -1}
			w.nodes[p] = n
		}
		return n
	}
	for _, x := range ws {
		node(x.dir).files[x.name] = true
		node(x.parent).dirs[filepath.Base(x.dir)] = true
	}
	if err := w.arm(); err != nil {
		w.f.Close()
		return nil, err
	}
	for _, x := range ws {
		if w.nodes[x.dir].wd < 0 && w.nodes[x.parent].wd < 0 {
			w.f.Close()
			return nil, fmt.Errorf("neither %s nor %s exists", x.dir, x.parent)
		}
	}
	go w.run(c, done)
	return func() { w.f.Close() }, nil
}

// arm removes the watches that events dropped, and adds a watch for each
// directory that has none. A directory that does not exist yet waits for
// its parent's event. The descriptor is
// used inside Control, not through Fd: Fd would take it out of the
// poller, and Control keeps a Close from freeing its number meanwhile.
func (w *inotifyWatch) arm() error {
	var aerr error
	if err := w.rc.Control(func(fd uintptr) { aerr = w.armOn(int(fd)) }); err != nil {
		return err
	}
	return aerr
}

func (w *inotifyWatch) armOn(fd int) error {
	for _, n := range w.nodes {
		if n.drop >= 0 {
			// EINVAL if the kernel removed it already: no matter.
			unix.InotifyRmWatch(fd, uint32(n.drop))
			n.drop = -1
		}
	}
	for p, n := range w.nodes {
		if n.wd >= 0 {
			continue
		}
		wd, err := unix.InotifyAddWatch(fd, p, mask)
		switch {
		case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
			continue
		case err != nil:
			return fmt.Errorf("inotify_add_watch %s: %w", p, err)
		}
		n.wd = wd
		w.byWD[wd] = p
	}
	return nil
}

// run reads the events until the descriptor closes. After each read that
// held a change that matters, it adds the watches that can be added now,
// and then signals: so a test, or moseygui, that saw the signal knows
// that a directory which came is watched.
func (w *inotifyWatch) run(c chan<- struct{}, done chan struct{}) {
	defer close(done)
	defer close(c)
	buf := make([]byte, 64<<10)
	for {
		var n int
		var rerr error
		err := w.rc.Read(func(fd uintptr) bool {
			n, rerr = unix.Read(int(fd), buf)
			return !errors.Is(rerr, unix.EAGAIN)
		})
		if err != nil {
			return // closed
		}
		if errors.Is(rerr, unix.EINTR) {
			continue
		}
		if rerr != nil || n <= 0 {
			return
		}
		if w.take(buf[:n]) {
			if w.arm() != nil {
				return
			}
			signal(c)
		}
	}
}

// take reads the events in b, and says whether one matters. Each length
// is bounded by what b holds before it is used: the kernel writes whole
// events, but a slice is never read past its end on its word.
func (w *inotifyWatch) take(b []byte) bool {
	changed := false
	for len(b) >= unix.SizeofInotifyEvent {
		wd := int(int32(binary.NativeEndian.Uint32(b[0:4])))
		m := binary.NativeEndian.Uint32(b[4:8])
		l := binary.NativeEndian.Uint32(b[12:16])
		b = b[unix.SizeofInotifyEvent:]
		if uint64(l) > uint64(len(b)) {
			return true // a short read: look again
		}
		name := b[:l]
		b = b[l:]
		if i := bytes.IndexByte(name, 0); i >= 0 {
			name = name[:i]
		}
		if w.event(wd, m, string(name)) {
			changed = true
		}
	}
	return changed
}

// event takes one event, and says whether it matters.
func (w *inotifyWatch) event(wd int, m uint32, name string) bool {
	if m&unix.IN_Q_OVERFLOW != 0 {
		return true // events were lost
	}
	p, ok := w.byWD[wd]
	if !ok {
		return false
	}
	n := w.nodes[p]
	if m&unix.IN_IGNORED != 0 {
		// The directory went, or was moved: its watch is gone, and a new
		// one comes from the parent's event when it is back.
		delete(w.byWD, wd)
		n.wd = -1
		return true
	}
	if m&unix.IN_MOVE_SELF != 0 {
		// The kernel keeps a moved directory's watch, which then follows
		// it to its new name. A directory made at the old path would
		// stay unwatched, so the watch goes, and arm adds one at the
		// path if a directory is there.
		w.unwatch(n)
		return true
	}
	if m&unix.IN_DELETE_SELF != 0 {
		return true
	}
	if !matters(m, name, n, func() bool {
		fi, err := os.Lstat(filepath.Join(p, name))
		return err == nil && fi.Mode().IsRegular()
	}) {
		return false
	}
	if n.dirs[name] {
		// The watched directory's entry changed: a directory came, went,
		// or a link to one was replaced. A watch kept from before is on
		// what the entry named then, so it goes, and arm watches what
		// the entry names now.
		if d := w.nodes[filepath.Join(p, name)]; d != nil {
			w.unwatch(d)
		}
	}
	return true
}

// unwatch drops the watch of n, for arm to remove. Events still queued
// for it are then not taken, and arm adds a new watch at n's path.
func (w *inotifyWatch) unwatch(n *dirNode) {
	if n.wd < 0 {
		return
	}
	delete(w.byWD, n.wd)
	n.drop, n.wd = n.wd, -1
}

// matters says whether an event about name in a directory n changes a
// watched file. A new regular file is read when it is closed, not when it
// is made empty; a link (ln -s) is whole when it is made, so it is read
// then. regular is asked only for a new entry.
func matters(m uint32, name string, n *dirNode, regular func() bool) bool {
	const gone = unix.IN_MOVED_TO | unix.IN_MOVED_FROM | unix.IN_DELETE
	switch {
	case n.dirs[name]:
		return m&(gone|unix.IN_CREATE) != 0
	case n.files[name]:
		if m&(gone|unix.IN_CLOSE_WRITE) != 0 {
			return true
		}
		return m&unix.IN_CREATE != 0 && !regular()
	}
	return false
}
