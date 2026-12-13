package filewatch

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
)

// Watcher reports changes to a set of files.
type Watcher struct {
	// C gets a value after each change that may have changed one of the
	// files. It is closed when the watch ends: after Close, or when the
	// kernel's watch fails.
	C <-chan struct{}

	stop func()
	done chan struct{}
	once sync.Once
}

// Watch starts a watch of the files at paths. For each file, its
// directory or that directory's parent must exist: the parent's watch
// sees the directory come. Watch sends nothing at start. So the caller
// reads the files once after Watch returns, and no change between its
// first read and the watch is lost.
func Watch(paths ...string) (*Watcher, error) {
	if len(paths) == 0 {
		return nil, errors.New("watching files: no file named")
	}
	ws := make([]watched, 0, len(paths))
	for _, p := range paths {
		p = filepath.Clean(p)
		dir := filepath.Dir(p)
		ws = append(ws, watched{name: filepath.Base(p), dir: dir, parent: filepath.Dir(dir)})
	}
	c := make(chan struct{}, 1)
	done := make(chan struct{})
	stop, err := start(ws, c, done)
	if err != nil {
		return nil, fmt.Errorf("watching %s: %w", paths[0], err)
	}
	return &Watcher{C: c, stop: stop, done: done}, nil
}

// Close ends the watch, and returns once C is closed.
func (w *Watcher) Close() error {
	w.once.Do(w.stop)
	<-w.done
	return nil
}

// watched is one file: its name in dir, and dir's parent.
type watched struct {
	name, dir, parent string
}

// path is the file's path.
func (w watched) path() string { return filepath.Join(w.dir, w.name) }

// signal says "look again" without a wait: a value already in c says the
// same.
func signal(c chan<- struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}
