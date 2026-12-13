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
