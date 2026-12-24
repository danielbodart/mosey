package filewatch

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// record is one FILE_NOTIFY_INFORMATION record, with next as its
// NextEntryOffset.
func record(next, action uint32, name string) []byte {
	u := utf16.Encode([]rune(name))
	b := make([]byte, 12+2*len(u))
	binary.LittleEndian.PutUint32(b[0:], next)
	binary.LittleEndian.PutUint32(b[4:], action)
	binary.LittleEndian.PutUint32(b[8:], uint32(2*len(u)))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[12+2*i:], c)
	}
	return b
}

func TestTheRecordsOfOneReadAreAllTaken(t *testing.T) {
	first := record(0, windows.FILE_ACTION_RENAMED_OLD_NAME, "layout.jsonl.tmp")
	// Records start on a 4-byte boundary.
	for len(first)%4 != 0 {
		first = append(first, 0)
	}
	binary.LittleEndian.PutUint32(first[0:], uint32(len(first)))
	b := append(first, record(0, windows.FILE_ACTION_RENAMED_NEW_NAME, "layout.jsonl")...)
	got := parseNotify(b)
	if len(got) != 2 || got[0].name != "layout.jsonl.tmp" || got[1].name != "layout.jsonl" || got[1].action != windows.FILE_ACTION_RENAMED_NEW_NAME {
		t.Fatalf("parseNotify = %+v", got)
	}
}

// A record whose name or next offset is past the end of the read is not
// read past the end.
func TestACutRecordEndsTheList(t *testing.T) {
	b := record(0, windows.FILE_ACTION_ADDED, "layout.jsonl")
	if got := parseNotify(b[:len(b)-2]); len(got) != 0 {
		t.Errorf("a cut name gave %+v", got)
	}
	binary.LittleEndian.PutUint32(b[0:], 4096)
	if got := parseNotify(b); len(got) != 1 {
		t.Errorf("a next offset past the end gave %+v", got)
	}
	binary.LittleEndian.PutUint32(b[0:], 4) // inside the header
	if got := parseNotify(b); len(got) != 1 {
		t.Errorf("a next offset inside the record gave %+v", got)
	}
	if got := parseNotify(b[:11]); len(got) != 0 {
		t.Errorf("less than a header gave %+v", got)
	}
}

// Windows names are not case sensitive, so Layout.JSONL is the watched
// file. Another name, and a write in the watched directory's entry
// (its own time), are not changes.
func TestOnlyRecordsAboutTheWatchedNamesMatter(t *testing.T) {
	w := &winWatch{}
	parent := &winNode{path: `C:\p`, files: map[string]bool{}, dirs: map[string]bool{fold("mosey"): true}, h: windows.InvalidHandle}
	dir := &winNode{path: `C:\p\mosey`, files: map[string]bool{fold("layout.jsonl"): true}, dirs: map[string]bool{}, h: windows.InvalidHandle}
	w.nodes = []*winNode{parent, dir}
	for _, c := range []struct {
		n    *winNode
		e    notifyEvent
		want bool
	}{
		{dir, notifyEvent{windows.FILE_ACTION_MODIFIED, "layout.jsonl"}, true},
		{dir, notifyEvent{windows.FILE_ACTION_ADDED, "Layout.JSONL"}, true},
		{dir, notifyEvent{windows.FILE_ACTION_RENAMED_NEW_NAME, "layout.jsonl"}, true},
		{dir, notifyEvent{windows.FILE_ACTION_REMOVED, "layout.jsonl"}, true},
		{dir, notifyEvent{windows.FILE_ACTION_ADDED, "layout.jsonl.tmp"}, false},
		{parent, notifyEvent{windows.FILE_ACTION_ADDED, "mosey"}, true},
		{parent, notifyEvent{windows.FILE_ACTION_REMOVED, "MOSEY"}, true},
		{parent, notifyEvent{windows.FILE_ACTION_MODIFIED, "mosey"}, false},
		{parent, notifyEvent{windows.FILE_ACTION_ADDED, "other"}, false},
	} {
		if got := w.event(c.n, c.e); got != c.want {
			t.Errorf("%s: %+v gave %v, want %v", c.n.path, c.e, got, c.want)
		}
	}
}
