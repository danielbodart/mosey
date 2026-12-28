package emu_test

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// A far-side program that prints mosey's root mark sets only the claim
// FarRoot: the grid's measured Root stays false, and what the screen
// shows is untouched. A claim can only add red, so a printed clear
// cannot hide a measured root (screen.md §4.6, §8.8)
// [D: Dan, 2026-12-28].
func TestAPrintedRootMarkIsOnlyAClaim(t *testing.T) {
	for w, claim := range map[string]bool{
		"\x1b]666;vte.ext.mosey.root=1\x1b\\":    true,
		"\x1b]666;vte.ext.mosey.root=TRUE\x1b\\": true,
		"\x1b]666;vte.ext.mosey.root=0\x1b\\":    false,
		"\x1b]666;vte.ext.mosey.root\x1b\\":      false,
		"\x1b]666;vte.ext.mosey.\x1b\\":          false,
	} {
		e := newEmu(t, 80, 24)
		before := snapshot(t, e)
		e.Write([]byte(w))
		g := snapshot(t, e)
		if g.Root || g.FarRoot != claim || g.Container.Set() || g.FarRemote != "" {
			t.Errorf("%q: Root %v, FarRoot %v, container %+v, far remote %q", w, g.Root, g.FarRoot, g.Container, g.FarRemote)
		}
		g.FarRoot = false
		if !g.Equal(before) {
			t.Errorf("%q: the screen changed", w)
		}
	}
	// Beside a container mark and a remote mark, all three are carried,
	// and Root is still not set.
	e := newEmu(t, 80, 24)
	e.Write([]byte("\x1b]666;vte.ext.mosey.root=1;vte.container.name=box;vte.ext.mosey.remote=blade\x1b\\"))
	g := snapshot(t, e)
	if g.Root || !g.FarRoot || g.Container != (screen.Container{Name: "box"}) || g.FarRemote != "blade" {
		t.Fatalf("beside other marks: Root %v, FarRoot %v, container %+v, far remote %q", g.Root, g.FarRoot, g.Container, g.FarRemote)
	}
	// A value that is not a VTE bool refuses the whole sequence.
	e.Write([]byte("\x1b]666;vte.ext.mosey.remote=other;vte.ext.mosey.root=yes\x1b\\"))
	if g := snapshot(t, e); !g.FarRoot || g.FarRemote != "blade" {
		t.Fatalf("a bad bool changed the marks: FarRoot %v, far remote %q", g.FarRoot, g.FarRemote)
	}
	// The nested client's Leave clears the claim.
	e.Write([]byte("\x1b]666;vte.ext.mosey.\x1b\\"))
	if g := snapshot(t, e); g.FarRoot || g.FarRemote != "" {
		t.Fatalf("after Leave: FarRoot %v, far remote %q", g.FarRoot, g.FarRemote)
	}
}

// The directory that the local shell wrote names this machine. When a
// nested client marks the session remote, that directory goes, so no
// window shows this machine's directory for the other host; the same
// when the nested client leaves (screen.md §4.7) [D: Dan, 2026-12-28].
func TestARemoteMarkChangeClearsTheDirectory(t *testing.T) {
	e := newEmu(t, 80, 24)
	e.Write([]byte("\x1b]7;file://dan-desktop/home/dan\x1b\\"))
	if g := snapshot(t, e); g.Cwd != "file://dan-desktop/home/dan" {
		t.Fatalf("the shell's directory: %q", g.Cwd)
	}
	e.Write([]byte("\x1b]666;vte.ext.mosey.remote=server\x1b\\"))
	if g := snapshot(t, e); g.Cwd != "" || g.FarRemote != "server" {
		t.Fatalf("after the nested mark: cwd %q, far remote %q", g.Cwd, g.FarRemote)
	}
	// The nested client writes the far directory after its mark.
	e.Write([]byte("\x1b]7;file://server/srv\x1b\\"))
	// The same mark again is no change, and keeps the far directory.
	e.Write([]byte("\x1b]666;vte.ext.mosey.remote=server\x1b\\"))
	if g := snapshot(t, e); g.Cwd != "file://server/srv" {
		t.Fatalf("the far directory: %q", g.Cwd)
	}
	e.Write([]byte("\x1b]666;vte.ext.mosey.\x1b\\"))
	if g := snapshot(t, e); g.Cwd != "" || g.FarRemote != "" {
		t.Fatalf("after Leave: cwd %q, far remote %q", g.Cwd, g.FarRemote)
	}
	// A container mark alone does not change the remote mark, and keeps
	// the directory.
	e.Write([]byte("\x1b]7;file://dan-desktop/home/dan\x1b\\" + flongMark))
	if g := snapshot(t, e); g.Cwd != "file://dan-desktop/home/dan" {
		t.Fatalf("beside a container mark: %q", g.Cwd)
	}
}

func farRemoteAfter(t *testing.T, writes ...string) string {
	t.Helper()
	e := newEmu(t, 80, 24)
	for _, w := range writes {
		e.Write([]byte(w))
	}
	return snapshot(t, e).FarRemote
}

// A mosey client nested in this session writes its remote mark on its
// first frame and the prefix on Leave (screen.md §8.8); the grid carries
// the host while the nested client runs, and none after it leaves.
func TestANestedMoseysRemoteMarkIsCarriedUntilItLeaves(t *testing.T) {
	mark := "\x1b]666;vte.ext.mosey.remote=dan-desktop\x1b\\"
	leave := "\x1b]666;vte.ext.mosey.\x1b\\"
	if h := farRemoteAfter(t, mark); h != "dan-desktop" {
		t.Fatalf("after the mark: %q", h)
	}
	if h := farRemoteAfter(t, mark, leave); h != "" {
		t.Fatalf("after Leave: %q", h)
	}
	if h := farRemoteAfter(t, mark, "\x1b]666;vte.ext.mosey.remote\x1b\\"); h != "" {
		t.Fatalf("after the bare name: %q", h)
	}
	// The prefix clears mosey's marks and leaves the container mark alone,
	// as in VTE.
	e := newEmu(t, 80, 24)
	e.Write([]byte(flongMark + mark + leave))
	if g := snapshot(t, e); g.FarRemote != "" || !g.Container.Set() {
		t.Fatalf("the prefix beside a container mark: %q, %+v", g.FarRemote, g.Container)
	}
	// Escaped as the client escapes it.
	if h := farRemoteAfter(t, "\x1b]666;vte.ext.mosey.remote=a\\sb\\\\c\x1b\\"); h != `a;b\c` {
		t.Fatalf("escaped: %q", h)
	}
}

// A remote mark that fails the allow-list, or is badly escaped, changes
// nothing, not even the other items in its sequence (screen.md §4.6).
func TestARefusedRemoteMarkChangesNothing(t *testing.T) {
	good := "\x1b]666;vte.ext.mosey.remote=blade\x1b\\"
	for name, item := range map[string]string{
		"a newline escape":  "vte.ext.mosey.remote=a\\nb",
		"an unknown escape": "vte.ext.mosey.remote=a\\tb",
		"a C1 ST":           "vte.ext.mosey.remote=a\u009cb",
		"a bidi override":   "vte.ext.mosey.remote=a\u202eb",
		"invalid UTF-8":     "vte.ext.mosey.remote=a\xffb",
		"over the bound":    "vte.ext.mosey.remote=" + strings.Repeat("a", screen.MaxContainerValue+1),
		"beside a clear":    "vte.container.;vte.ext.mosey.remote=a\\nb",
		"after a good one":  "vte.ext.mosey.remote=ok;vte.ext.mosey.remote=a\\nb",
	} {
		e := newEmu(t, 80, 24)
		e.Write([]byte(flongMark + good))
		before := snapshot(t, e)
		e.Write([]byte("\x1b]666;" + item + "\x1b\\"))
		if g := snapshot(t, e); !g.Equal(before) {
			t.Errorf("%s: far remote %q, container %+v", name, g.FarRemote, g.Container)
		}
	}
}
