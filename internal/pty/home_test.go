package pty

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// fakeEnviron is a /proc with one process, pid, whose environ file is
// body.
func fakeEnviron(t *testing.T, pid int, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, strconv.Itoa(pid)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid), "environ"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The home is the first HOME of the leader's environment, as getenv(3)
// reads it: an entry that only ends in HOME= is another variable, and a
// later HOME is not the one the program sees.
func TestTheHomeIsTheFirstHOMEOfTheLeadersEnvironment(t *testing.T) {
	for env, want := range map[string]string{
		"HOME=/home/dan\x00": "/home/dan",
		"PATH=/bin\x00HOME=/home/a b/漢\x00TERM=xterm\x00": "/home/a b/漢",
		"XHOME=/x\x00HOME=/root\x00":                      "/root",
		"HOME=/first\x00HOME=/second\x00":                 "/first",
		"HOME=/\x00":                                      "/",
		"HOME=/home/dan=x\x00":                            "/home/dan=x",
	} {
		got, err := homeIn(fakeEnviron(t, 4242, env), 4242)
		if err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", env, got, err, want)
		}
	}
	at := "/" + strings.Repeat("a", MaxHome-1)
	if got, err := environHome([]byte("HOME=" + at + "\x00")); err != nil || got != at {
		t.Errorf("a home of MaxHome bytes: %v", err)
	}
	if _, err := environHome([]byte("HOME=" + at + "a\x00")); err == nil {
		t.Error("a home over MaxHome was taken")
	}
}

// What is not an absolute path of printable text is no home, so nothing
// the far program put in HOME can reach the title bar as a control: a
// relative or empty HOME, a control character, invalid UTF-8, a HOME cut
// off without its NUL, or one past the bound on the read. A leader that
// has gone has no home either.
func TestAHomeThatIsNotAnAbsolutePathOfTextIsNone(t *testing.T) {
	if _, err := homeIn(t.TempDir(), 4242); err == nil {
		t.Error("a missing process has a home")
	}
	for name, env := range map[string]string{
		"none":           "PATH=/bin\x00",
		"empty":          "HOME=\x00",
		"relative":       "HOME=home/dan\x00",
		"escape":         "HOME=/home/\x1b[2Jdan\x00",
		"newline":        "HOME=/home/a\nb\x00",
		"DEL":            "HOME=/home/a\x7f\x00",
		"C1":             "HOME=/home/a\u009b\x00",
		"not UTF-8":      "HOME=/home/\xff\x00",
		"no NUL":         "PATH=/bin\x00HOME=/home/dan",
		"past the bound": strings.Repeat("x", maxEnviron) + "\x00HOME=/home/dan\x00",
		"nothing":        "",
	} {
		if got, err := homeIn(fakeEnviron(t, 4242, env), 4242); err == nil {
			t.Errorf("%s: home %q", name, got)
		}
	}
}

// environHome reference: split at every NUL, drop the part after the
// last one, take the first entry that starts HOME=.
func referenceHome(env []byte) (string, bool) {
	parts := bytes.Split(env, []byte{0})
	for _, p := range parts[:len(parts)-1] {
		if v, ok := bytes.CutPrefix(p, []byte("HOME=")); ok {
			return string(v), true
		}
	}
	return "", false
}

// Any environment gives a home that is the reference's first HOME, and
// only when that is an absolute path of 1..MaxHome bytes of UTF-8 with no
// control; anything else is errNoHome and nothing more.
func FuzzEnvironHome(f *testing.F) {
	f.Add([]byte("HOME=/home/dan\x00"))
	f.Add([]byte("PATH=/bin\x00HOME=/root\x00TERM=xterm-256color\x00"))
	f.Add([]byte("HOME=/a\u009bb\x00HOME=/c\x00"))
	f.Add([]byte("HOME=relative\x00"))
	f.Add([]byte("HOME=/no-nul"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, env []byte) {
		got, err := environHome(env)
		want, found := referenceHome(env)
		if err != nil {
			if !errors.Is(err, errNoHome) || got != "" {
				t.Fatalf("%q: %q, %v", env, got, err)
			}
			if found && validHome([]byte(want)) {
				t.Fatalf("%q: refused the valid home %q", env, want)
			}
			return
		}
		if !found || got != want {
			t.Fatalf("%q: %q; the reference gives %q, %v", env, got, want, found)
		}
		if got == "" || got[0] != '/' || len(got) > MaxHome || !utf8.ValidString(got) {
			t.Fatalf("%q: home %q", env, got)
		}
		for _, r := range got {
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				t.Fatalf("%q: home %q holds %U", env, got, r)
			}
		}
	})
}
