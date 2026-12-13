package filewatch

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/unix"
)

// inotify names the entry of each event, so only events about the
// watched file, or about its directory in the parent, make moseygui look
// again. A new regular file is read when its writer closes it, not when
// it is made empty, which would show a refusal for a moment; a new link
// is whole at once.
func TestOnlyEventsAboutTheWatchedNamesMatter(t *testing.T) {
	n := &dirNode{files: map[string]bool{"layout.jsonl": true}, dirs: map[string]bool{"mosey": true}}
	regular := func() bool { return true }
	link := func() bool { return false }
	for _, c := range []struct {
		m       uint32
		name    string
		regular func() bool
		want    bool
	}{
		{unix.IN_CLOSE_WRITE, "layout.jsonl", regular, true},
		{unix.IN_MOVED_TO, "layout.jsonl", regular, true},
		{unix.IN_MOVED_FROM, "layout.jsonl", regular, true},
		{unix.IN_DELETE, "layout.jsonl", regular, true},
		{unix.IN_CREATE, "layout.jsonl", regular, false},
		{unix.IN_CREATE, "layout.jsonl", link, true},
		{unix.IN_CLOSE_WRITE, "other.json", regular, false},
		{unix.IN_MOVED_TO, "layout.jsonl.tmp", regular, false},
		{unix.IN_CREATE | unix.IN_ISDIR, "mosey", regular, true},
		{unix.IN_DELETE | unix.IN_ISDIR, "mosey", regular, true},
		{unix.IN_MOVED_TO | unix.IN_ISDIR, "mosey", regular, true},
		{unix.IN_CREATE | unix.IN_ISDIR, "other", regular, false},
	} {
		if got := matters(c.m, c.name, n, c.regular); got != c.want {
			t.Errorf("mask %#x on %q: %v, want %v", c.m, c.name, got, c.want)
		}
	}
}

// An event list that a short read cut makes the watch look again, and
// reads no byte past the end.
func TestACutEventMakesTheWatchLookAgain(t *testing.T) {
	w := &inotifyWatch{nodes: map[string]*dirNode{}, byWD: map[int]string{}}
	b := make([]byte, unix.SizeofInotifyEvent)
	binary.NativeEndian.PutUint32(b[12:], 200) // a name of 200 bytes that is not there
	if !w.take(b) {
		t.Error("a cut event did not make the watch look again")
	}
	if w.take(b[:unix.SizeofInotifyEvent-1]) {
		t.Error("less than one event made the watch look again")
	}
}

// twoNodes is a watch of mosey/layout.jsonl under parent: watch 1 on
// parent, watch 2 on parent/mosey.
func twoNodes() *inotifyWatch {
	return &inotifyWatch{
		nodes: map[string]*dirNode{
			"/p":       {files: map[string]bool{}, dirs: map[string]bool{"mosey": true}, wd: 1, drop: -1},
			"/p/mosey": {files: map[string]bool{"layout.jsonl": true}, dirs: map[string]bool{}, wd: 2, drop: -1},
		},
		byWD: map[int]string{1: "/p", 2: "/p/mosey"},
	}
}

// inotify keeps a moved directory's watch, which follows it. The watch
// goes, so that arm watches a directory made again at the path.
func TestAMovedDirectoryLosesItsWatch(t *testing.T) {
	w := twoNodes()
	if !w.event(2, unix.IN_MOVE_SELF, "") {
		t.Error("a moved directory did not make the watch look again")
	}
	n := w.nodes["/p/mosey"]
	if n.wd != -1 || n.drop != 2 {
		t.Errorf("after the move wd=%d drop=%d, want -1 and 2", n.wd, n.drop)
	}
	if _, ok := w.byWD[2]; ok {
		t.Error("the moved directory's events are still taken")
	}
}

// An event in the parent about the watched directory's name, such as a
// link to it that is replaced, drops the directory's watch, which is on
// what the name named before. Another name in the parent drops nothing.
func TestAnEventAboutTheDirectorysNameDropsItsWatch(t *testing.T) {
	for _, m := range []uint32{unix.IN_MOVED_TO, unix.IN_CREATE | unix.IN_ISDIR, unix.IN_MOVED_FROM | unix.IN_ISDIR, unix.IN_DELETE | unix.IN_ISDIR} {
		w := twoNodes()
		if !w.event(1, m, "mosey") {
			t.Errorf("mask %#x: the directory's entry did not make the watch look again", m)
		}
		if n := w.nodes["/p/mosey"]; n.wd != -1 || n.drop != 2 {
			t.Errorf("mask %#x: wd=%d drop=%d, want -1 and 2", m, n.wd, n.drop)
		}
	}
	w := twoNodes()
	if w.event(1, unix.IN_CREATE|unix.IN_ISDIR, "other") {
		t.Error("another directory made the watch look again")
	}
	if n := w.nodes["/p/mosey"]; n.wd != 2 {
		t.Errorf("another directory dropped the watch: wd=%d", n.wd)
	}
}
