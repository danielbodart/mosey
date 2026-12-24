package filewatch

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

// drain takes a signal that is already there, so that the next expect
// waits for the next change's signal. A signal from an event list that
// the kernel gave in two reads may still come later: signals carry no
// name, so a test can only make that less likely.
func drain(w *Watcher) {
	select {
	case <-w.C:
	default:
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
	drain(w)
	mkdir(t, filepath.Join(dir, "mosey"))
	expect(t, w, "the directory made again")
	drain(w)
	write(t, p, "one")
	expect(t, w, "a file in the directory made again")
}

// A directory that is moved away and made again is watched again, at
// its path: not the moved one, which inotify's watch would follow.
func TestADirectoryMovedAwayAndMadeAgainIsWatchedAgain(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "mosey"))
	w, p := watchIn(t, dir)
	if err := os.Rename(filepath.Join(dir, "mosey"), filepath.Join(dir, "mosey.bak")); err != nil {
		t.Fatal(err)
	}
	expect(t, w, "the moved directory")
	drain(w)
	mkdir(t, filepath.Join(dir, "mosey"))
	expect(t, w, "the directory made again")
	drain(w)
	write(t, p, "one")
	expect(t, w, "a file in the directory made again")
}

// A home-manager style link to the directory that is replaced points
// the watch at the new target (ln -sfn makes a link and renames it into
// place).
func TestADirectoryLinkReplacedIsWatchedAtItsNewTarget(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	mkdir(t, a)
	mkdir(t, b)
	link := filepath.Join(dir, "mosey")
	if err := os.Symlink(a, link); err != nil {
		if runtime.GOOS == "windows" {
			// A link needs Developer Mode or the right to make links.
			t.Skipf("no symbolic link on this Windows: %v", err)
		}
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// A rename cannot replace a directory or a link to one on
		// Windows (MoveFileEx), so a tool there removes the link and
		// makes it again. Each change has its own signal, as the new
		// link is made only after the removal's signal, so the write
		// in b comes after the watch has opened b.
		w, _ := watchIn(t, dir)
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		expect(t, w, "the removed link")
		if err := os.Symlink(b, link); err != nil {
			t.Fatal(err)
		}
		expect(t, w, "the new link")
		write(t, filepath.Join(b, "layout.jsonl"), "one")
		expect(t, w, "a file in the link's new target")
		return
	}
	// The new link is made before the watch starts, so that the rename
	// is the only change the watch sees. Made after, its own event could
	// give the signal that expect takes, and the write in b could then
	// come before the watch has opened b: on macOS that write was lost,
	// and the test waited until it timed out.
	if err := os.Symlink(b, link+".tmp"); err != nil {
		t.Fatal(err)
	}
	w, _ := watchIn(t, dir)
	if err := os.Rename(link+".tmp", link); err != nil {
		t.Fatal(err)
	}
	expect(t, w, "the replaced link")
	drain(w)
	write(t, filepath.Join(b, "layout.jsonl"), "one")
	expect(t, w, "a file in the link's new target")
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
