package filewatch

import (
	"errors"
	"fmt"
	"sync"

	"golang.org/x/sys/unix"
)

// vnodeEvents are what each open file or directory asks kqueue for: a
// write (for a directory, an entry added, removed or renamed), a longer
// file, and its own removal or rename. NOTE_ATTRIB is left out: moseygui's
// own read may change the access time, which would start another read.
const vnodeEvents = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE

// kqWatch is the state of one Watch. kqueue watches open descriptors,
// not paths, and tells no names: so every event opens each path again,
// and each event is a change. A change in the parent directory that is
// not the watched directory's makes one look too many, which costs a
// read and changes nothing.
type kqWatch struct {
	kq    int
	paths []string
	fds   []int

	mu     sync.Mutex
	closed bool
}

func start(ws []watched, c chan<- struct{}, done chan struct{}) (func(), error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, fmt.Errorf("kqueue: %w", err)
	}
	unix.CloseOnExec(kq)
	w := &kqWatch{kq: kq}
	seen := map[string]bool{}
	for _, x := range ws {
		for _, p := range []string{x.dir, x.parent, x.path()} {
			if !seen[p] {
				seen[p] = true
				w.paths = append(w.paths, p)
			}
		}
	}
	// The user event is how Close wakes the goroutine's wait.
	wake := []unix.Kevent_t{{Ident: 0, Filter: unix.EVFILT_USER, Flags: unix.EV_ADD | unix.EV_CLEAR}}
	if _, err := unix.Kevent(kq, wake, nil, nil); err != nil {
		unix.Close(kq)
		return nil, fmt.Errorf("kevent: %w", err)
	}
	open, err := w.arm()
	if err != nil {
		w.closeAll()
		return nil, err
	}
	for _, x := range ws {
		if !open[x.dir] && !open[x.parent] {
			w.closeAll()
			return nil, fmt.Errorf("neither %s nor %s exists", x.dir, x.parent)
		}
	}
	go w.run(c, done)
	return w.stop, nil
}

// arm closes the descriptors of the last arm, and opens each path again:
// a file renamed into place is a new file, and a directory that came is
// watched only from now. A path that does not exist waits for an event
// in its parent. It says which paths are open.
func (w *kqWatch) arm() (map[string]bool, error) {
	for _, fd := range w.fds {
		unix.Close(fd) // a close also removes its events
	}
	w.fds = w.fds[:0]
	open := map[string]bool{}
	for _, p := range w.paths {
		// O_EVTONLY: a watch that does not keep a volume from being
		// unmounted. O_NONBLOCK: a FIFO in the file's place does not
		// block the open.
		fd, err := unix.Open(p, unix.O_EVTONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		switch {
		case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
			continue
		case err != nil:
			return nil, fmt.Errorf("opening %s: %w", p, err)
		}
		w.fds = append(w.fds, fd)
		ev := []unix.Kevent_t{{Ident: uint64(fd), Filter: unix.EVFILT_VNODE, Flags: unix.EV_ADD | unix.EV_CLEAR, Fflags: vnodeEvents}}
		if _, err := unix.Kevent(w.kq, ev, nil, nil); err != nil {
			return nil, fmt.Errorf("kevent %s: %w", p, err)
		}
		open[p] = true
	}
	return open, nil
}

// run waits for events until Close. After each change it opens the paths
// again, and then signals: so a test, or moseygui, that saw the signal
// knows that a directory which came is watched.
func (w *kqWatch) run(c chan<- struct{}, done chan struct{}) {
	defer close(done)
	defer close(c)
	defer w.closeAll()
	evs := make([]unix.Kevent_t, 16)
	for {
		n, err := unix.Kevent(w.kq, nil, evs, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return
		}
		changed := false
		for _, ev := range evs[:max(n, 0)] {
			if ev.Filter == unix.EVFILT_USER {
				return // Close
			}
			changed = true
		}
		if changed {
			if _, err := w.arm(); err != nil {
				return
			}
			signal(c)
		}
	}
}

// stop wakes run, which closes everything. After run has ended the queue
// is closed, and its number may be another file's, so stop then does
// nothing.
func (w *kqWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	trigger := []unix.Kevent_t{{Ident: 0, Filter: unix.EVFILT_USER, Fflags: unix.NOTE_TRIGGER}}
	unix.Kevent(w.kq, trigger, nil, nil)
}

func (w *kqWatch) closeAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, fd := range w.fds {
		unix.Close(fd)
	}
	w.fds = nil
	unix.Close(w.kq)
	w.closed = true
}
