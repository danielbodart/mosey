package filewatch

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The tests make real file events and wait for the signal they give: the
// order comes from the events, never from a sleep (AGENTS.md). A test
// that waits for a signal that never comes fails at go test's timeout.

// watchIn makes dir/mosey with a file in it, as a config directory with a
// layout file, and watches that file.
func watchIn(t *testing.T, dir string) (*Watcher, string) {
	t.Helper()
	p := filepath.Join(dir, "mosey", "layout.jsonl")
	w, err := Watch(p)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("no file watch on this platform (ui.md §11)")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, p
}

func mkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o700); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// expect waits for a signal, and fails if the watch ended instead.
func expect(t *testing.T, w *Watcher, what string) {
	t.Helper()
	if _, ok := <-w.C; !ok {
		t.Fatalf("the watch ended before %s was seen", what)
	}
}

func TestAWriteToTheWatchedFileIsSeen(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	w, p := watchIn(t, dir)
	write(t, p, "one")
	expect(t, w, "a new file")
	write(t, p, "two")
	expect(t, w, "a write in place")
}

// An agent writes a whole file under another name and renames it into
// place, so a reader never sees half a file (ui.md §11).
func TestAFileRenamedIntoPlaceIsSeen(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	w, p := watchIn(t, dir)
	write(t, p, "one")
	expect(t, w, "a new file")
	tmp := p + ".tmp"
	write(t, tmp, "two")
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	expect(t, w, "a rename into place")
	// The renamed file is a new file: a write to it is seen too.
	write(t, p, "three")
	expect(t, w, "a write to the renamed file")
}

// A removed file is a change too: moseygui then goes back to its
// built-in layout (layout.Load).
func TestARemovedFileIsSeen(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	write(t, filepath.Join(dir, "mosey", "layout.jsonl"), "one")
	w, p := watchIn(t, dir)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	expect(t, w, "a removal")
}

// $XDG_CONFIG_HOME/mosey may not exist when moseygui starts. The watch of
// its parent sees it come, and from the signal on, the directory is
// watched as well.
func TestAFileInADirectoryThatComesLaterIsSeen(t *testing.T) {
	dir := t.TempDir()
	w, p := watchIn(t, dir)
	mkdir(t, filepath.Join(dir, "mosey"))
	expect(t, w, "the directory")
	write(t, p, "one")
	expect(t, w, "a file in the new directory")
}

// A directory that is removed and made again is watched again.
func TestADirectoryRemovedAndMadeAgainIsWatchedAgain(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	w, p := watchIn(t, dir)
	if err := os.Remove(filepath.Join(dir, "mosey")); err != nil {
		t.Fatal(err)
	}
	expect(t, w, "the removed directory")
	mkdir(t, filepath.Join(dir, "mosey"))
	expect(t, w, "the directory made again")
	write(t, p, "one")
	expect(t, w, "a file in the directory made again")
}

func TestAWatchWithNeitherTheDirectoryNorItsParentIsRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "absent", "mosey", "layout.jsonl")
	w, err := Watch(p)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("no file watch on this platform (ui.md §11)")
	}
	if err == nil {
		w.Close()
		t.Fatal("a watch of a file with no directory and no parent was made")
	}
}

// Close ends the watch: C is closed, so a reader's range ends, and a
// second Close does no harm.
func TestCloseClosesTheChannel(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	w, _ := watchIn(t, dir)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for range w.C {
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
