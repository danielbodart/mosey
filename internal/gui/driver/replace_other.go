//go:build !windows

package driver

import "os"

// replace puts the file tmp in the place of path, in one step: a reader
// of path sees the old file or the new one, never neither. tmp must be in
// the directory of path, as the Windows version needs. rename(2) is
// atomic, also when another rename replaces path at the same time.
func replace(tmp, path string) error {
	return os.Rename(tmp, path)
}
