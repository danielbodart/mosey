//go:build unix

package hostlist

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Windows has no FIFO in the file system, so this test is for unix only.
func TestLoadRefusesAFIFOWithNoWait(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no FIFO here:", err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("Load read a FIFO")
	}
}
