//go:build windows

package main

// Question 4: can a client find this user's sessions by listing the pipe
// namespace, and what else does the listing show it?

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func listPipes() ([]string, error) {
	p, _ := windows.UTF16PtrFromString(`\\.\pipe\*`)
	var fd windows.Win32finddata
	h, err := windows.FindFirstFile(p, &fd)
	if err != nil {
		return nil, err
	}
	defer windows.FindClose(h)
	var names []string
	for {
		names = append(names, windows.UTF16ToString(fd.FileName[:]))
		if err := windows.FindNextFile(h, &fd); err != nil {
			break
		}
	}
	return names, nil
}

func cmdListPipes(args []string) error {
	fs := newFlags("listpipes")
	prefix := fs.String("prefix", "mosey-", "prefix to report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	names, err := listPipes()
	if err != nil {
		return err
	}
	os.WriteFile(filepath.Join(hbDir(), "pipes.txt"), []byte(strings.Join(names, "\n")), 0o600)
	var mine, sids, known []string
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, *prefix):
			mine = append(mine, n)
		case strings.Contains(n, "S-1-5-"):
			sids = append(sids, n)
		}
		switch strings.ToLower(n) {
		case "lsass", "ntsvcs", "openssh-ssh-agent", "srvsvc", "winreg":
			known = append(known, n)
		}
	}
	logf("listpipes: %d pipes in \\\\.\\pipe\\; with prefix %q: %v; system pipes seen: %v; names holding a SID: %d, e.g. %v",
		len(names), *prefix, mine, known, len(sids), first(sids, 4))
	return nil
}

func first(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
