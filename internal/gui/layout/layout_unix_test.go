//go:build unix

package layout

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A FIFO in the file's place would block a plain open until a writer
// comes, so Load opens it without a wait and refuses it as not a regular
// file (ui.md §11). A read of a FIFO with no writer would give an empty
// file and also an error, so the test checks that the refusal is the
// regular-file check.
func TestLoadRefusesAFIFOInTheLayoutFilesPlaceWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "mosey"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(Path(dir), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Load(dir)
	if err == nil || l != nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a FIFO in the file's place gave %v, %v", l, err)
	}
}
