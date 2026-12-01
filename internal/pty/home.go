package pty

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"unicode/utf8"
)

// ForegroundHome is HOME in the environment of the process at the
// keyboard of the pty whose master this is: the leader of the slave's
// foreground process group, read with TIOCGPGRP, as ForegroundRoot reads
// it (screen.md §4.9, server.md §2.10). The home and the directory OSC 7
// gives then come from the same far-side program, so the client can write
// that home as "~" whatever host name OSC 7 carries (Dan, option A,
// 2026-12-01). Linux reads /proc/PGID/environ; the read needs the access
// a ptrace read needs, so a leader of another user (sudo, su) gives an
// error. Outside Linux it returns errors.ErrUnsupported.
func ForegroundHome(master *os.File) (string, error) {
	return foregroundHome(master)
}

// maxEnviron bounds the read of /proc/PID/environ [choice: a login
// shell's environment is about 11 KiB, measured here on NixOS
// 2026-12-01, so 64 KiB holds it with room to spare; a larger one whose
// HOME lies past the bound gives no home].
const maxEnviron = 64 << 10

// MaxHome is the longest home ForegroundHome gives. It is screen.MaxCwd
// [derived: the home is compared with the path of an OSC 7 URI that is
// at most that long, so a longer home can never match it].
const MaxHome = 2048

// errNoHome is a leader whose environment has no usable HOME.
var errNoHome = errors.New("no HOME in the environment")

// homeIn reads the environment of process pid under proc (/proc, or a
// test's fake) and gives its HOME.
func homeIn(proc string, pid int) (string, error) {
	f, err := os.Open(filepath.Join(proc, strconv.Itoa(pid), "environ"))
	if err != nil {
		return "", fmt.Errorf("opening the foreground process's environment: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxEnviron))
	if err != nil {
		return "", fmt.Errorf("reading the foreground process's environment: %w", err)
	}
	return environHome(b)
}

// environHome is HOME in env, a proc(5) environ file: NUL-terminated
// NAME=value strings. The first HOME wins, as getenv(3) and Go's
// os.Getenv take it. Only a string with its NUL counts, so a read cut at
// maxEnviron cannot give half a home. The value must be an absolute
// path of at most MaxHome bytes of valid UTF-8 with no control
// character (C0, DEL or C1): it is shown in the title bar. Anything else
// gives errNoHome; an empty HOME too, since a home of "" hides nothing.
func environHome(env []byte) (string, error) {
	for len(env) > 0 {
		end := bytes.IndexByte(env, 0)
		if end < 0 {
			break
		}
		entry := env[:end]
		env = env[end+1:]
		v, ok := bytes.CutPrefix(entry, []byte("HOME="))
		if !ok {
			continue
		}
		if !validHome(v) {
			return "", errNoHome
		}
		return string(v), nil
	}
	return "", errNoHome
}

// validHome is an absolute path of 1..MaxHome bytes, valid UTF-8, with no
// C0, DEL or C1 control.
func validHome(v []byte) bool {
	if len(v) == 0 || len(v) > MaxHome || v[0] != '/' || !utf8.Valid(v) {
		return false
	}
	for i := 0; i < len(v); {
		r, n := utf8.DecodeRune(v[i:])
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return false
		}
		i += n
	}
	return true
}
