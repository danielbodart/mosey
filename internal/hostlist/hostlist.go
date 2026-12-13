package hostlist

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/danielbodart/mosey/internal/sshconfig"
)

const (
	// MaxFile is the largest hosts file, in bytes [choice: 1024 names of
	// 63 bytes; With keeps the file within it].
	MaxFile = 65_536
	// MaxNames is the most names in the file [choice: a2ui's MaxItems,
	// the most rows of one list in the data model (ui.md §15)].
	MaxNames = 1024
	// Localhost is the host that comes first in the list (ui.md §7.1).
	Localhost = "localhost"
)

// Path is the hosts file under stateDir (userenv.Dirs.State), or "" when
// there is no state directory.
func Path(stateDir string) string {
	if stateDir == "" {
		return ""
	}
	return filepath.Join(stateDir, "mosey", "hosts")
}

// Parse reads a hosts file: one name on each line, each line ended by
// "\n" but perhaps the last. An empty line is skipped. Each other line is
// a host that sshconfig.ValidHost takes, with no space round it. A name
// that comes again counts once, at its first place. A file over MaxFile
// bytes or MaxNames names, or with one bad line, is refused whole, so a
// refused file gives no names (ui.md §7.1).
func Parse(b []byte) ([]string, error) {
	if len(b) > MaxFile {
		return nil, fmt.Errorf("the hosts file is larger than %d bytes", MaxFile)
	}
	var names []string
	seen := map[string]bool{}
	for n, line := range bytes.Split(b, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		name := string(line)
		if !sshconfig.ValidHost(name) {
			return nil, fmt.Errorf("the hosts file's line %d is not a host name", n+1)
		}
		if seen[name] {
			continue
		}
		if len(names) == MaxNames {
			return nil, fmt.Errorf("the hosts file has more than %d names", MaxNames)
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}

// Format is the file that holds names, one on each line. Parse gives
// names back when each is valid and comes once.
func Format(names []string) []byte {
	var b []byte
	for _, n := range names {
		b = append(append(b, n...), '\n')
	}
	return b
}

// Load reads the hosts file under stateDir. No state directory and no
// file give no names. Only a regular file is read, opened with no wait:
// a FIFO in its place must not stop moseygui or the client.
func Load(stateDir string) ([]string, error) {
	p := Path(stateDir)
	if p == "" {
		return nil, nil
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the hosts file: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading the hosts file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("reading the hosts file: %s is not a regular file", p)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, fmt.Errorf("reading the hosts file: %w", err)
	}
	names, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("reading the hosts file %s: %w", p, err)
	}
	return names, nil
}

// With is names with name added at the end, if it is not there yet. The
// oldest names, at the top, go until the result is within MaxNames and
// its file within MaxFile, so the file never grows past what Parse
// takes [choice: the hosts that mosey connected to longest ago matter
// least]. names does not change.
func With(names []string, name string) []string {
	if slices.Contains(names, name) {
		return names
	}
	out := append(slices.Clip(names), name)
	size := len(Format(out))
	for len(out) > MaxNames || size > MaxFile {
		size -= len(out[0]) + 1
		out = out[1:]
	}
	return out
}

// Add records that mosey connected to host: it adds host to the hosts
// file under stateDir, if it is not there yet (ui.md §7.1). A file that
// Parse refuses is left as it is, and Add says why: it is the user's,
// and mosey must not lose the names in it. The new file is written
// whole and renamed into place, so a reader never sees half of it. Two
// clients that add at the same moment can lose one add; the next
// connect adds it again [D: Claude, 2026-12-13, Dan's standing call: a
// lock costs more than a host that shows one connect later].
func Add(stateDir, host string) error {
	if !sshconfig.ValidHost(host) {
		return fmt.Errorf("adding to the hosts file: %q is not a host name", host)
	}
	p := Path(stateDir)
	if p == "" {
		return errors.New("adding to the hosts file: there is no state directory")
	}
	names, err := Load(stateDir)
	if err != nil {
		return fmt.Errorf("adding to the hosts file: %w", err)
	}
	if slices.Contains(names, host) {
		return nil
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("adding to the hosts file: %w", err)
	}
	// CreateTemp makes the file 0600: the list says where the user goes.
	tmp, err := os.CreateTemp(dir, ".hosts-*")
	if err != nil {
		return fmt.Errorf("adding to the hosts file: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(Format(With(names, host)))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	if err != nil {
		return fmt.Errorf("adding to the hosts file: %w", err)
	}
	return nil
}

// List is the hosts list (ui.md §7.1): localhost first, then the names
// from ssh_config, then those from the hosts file, each once.
func List(config, file []string) []string {
	out := []string{Localhost}
	seen := map[string]bool{Localhost: true}
	for _, names := range [][]string{config, file} {
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}
