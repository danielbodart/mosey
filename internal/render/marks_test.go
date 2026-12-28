package render_test

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
)

// mosey's own termprops, exactly as docs/spec/screen.md §8.8 gives them.
const (
	remoteSet = "\x1b]666;vte.ext.mosey.remote=dan@blade\x1b\\"
	rootSet   = "\x1b]666;vte.ext.mosey.root=1\x1b\\"
	rootUnset = "\x1b]666;vte.ext.mosey.root\x1b\\"
	unmarkOwn = "\x1b]666;vte.ext.mosey.\x1b\\"
)

// The remote mark is the client's own fact: written on the first frame,
// not again while it holds, unset by Leave with the prefix, and written
// again on the next Enter's first frame.
func TestARemoteSessionIsMarkedOnceAndUnmarkedOnLeave(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.SetRemote("dan@blade")
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	_ = r.Render(g)
	if s := written(&out); s != remoteSet {
		t.Fatalf("first frame: %q, want %q", s, remoteSet)
	}
	next := g.Clone()
	next.Title = "x"
	_ = r.Render(next)
	if s := written(&out); s != "" {
		t.Fatalf("a second frame wrote %q", s)
	}
	_ = r.Leave()
	if s := written(&out); s != unmarkOwn {
		t.Fatalf("Leave: %q, want %q", s, unmarkOwn)
	}
	_ = r.Enter()
	_ = r.Render(g)
	if s := written(&out); s != remoteSet {
		t.Fatalf("after a reattach: %q", s)
	}
}

// A session on this machine is not marked at all, and Leave unsets
// nothing it did not set.
func TestALocalSessionWritesNoMarkOfItsOwn(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.SetRemote("")
	r.Resize(10, 3)
	_ = r.Enter()
	_ = r.Render(screen.NewGrid(10, 3))
	_ = r.Leave()
	if s := written(&out); s != "" {
		t.Fatalf("a local session wrote %q", s)
	}
}

// Root follows the grid: set when it rises, the bare name when it falls,
// nothing while it holds, and Leave unsets it.
func TestRootIsMarkedWhileTheGridSaysSoAndUnmarkedAfter(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	_ = r.Render(g)
	written(&out)
	root := g.Clone()
	root.Root = true
	_ = r.Render(root)
	if s := written(&out); s != rootSet {
		t.Fatalf("rise: %q, want %q", s, rootSet)
	}
	still := root.Clone()
	still.Title = "vim"
	_ = r.Render(still)
	if s := written(&out); s != "" {
		t.Fatalf("held: %q", s)
	}
	_ = r.Render(g)
	if s := written(&out); s != rootUnset {
		t.Fatalf("fall: %q, want %q", s, rootUnset)
	}
	_ = r.Render(root)
	written(&out)
	_ = r.Leave()
	if s := written(&out); s != unmarkOwn {
		t.Fatalf("Leave while root: %q", s)
	}
}

// The far side's container mark and mosey's own are separate termprops:
// a container mark set or cleared never touches root or remote, and
// clearing it never clears them (§8.8: a printed mark cannot hide root).
func TestAContainerMarkNeverTouchesTheRootOrRemoteMarks(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.SetRemote("dan@blade")
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	g.Root = true
	_ = r.Render(g)
	written(&out)
	boxed := g.Clone()
	boxed.Container = screen.Container{Name: "box", Runtime: "flong"}
	_ = r.Render(boxed)
	if s, want := written(&out), unmark+"\x1b]666;vte.container.name=box;vte.container.runtime=flong\x1b\\"; s != want {
		t.Fatalf("container set: %q, want %q", s, want)
	}
	_ = r.Render(g)
	if s := written(&out); s != unmark {
		t.Fatalf("container cleared: %q, want only %q", s, unmark)
	}
}

// The host is a termprop value: VTE's escapes for ';' and '\', '?' for
// non-ASCII without UTF-8, and a host that is not a valid value at all
// is marked "?" so the fact is still told.
func TestTheRemoteHostIsEscapedAndAnInvalidOneIsAQuestionMark(t *testing.T) {
	for _, c := range []struct {
		host string
		caps render.Capabilities
		want string
	}{
		{`a;b\c`, allCaps, `a\sb\\c`},
		{"漢.example", allCaps, "漢.example"},
		{"漢.example", render.Capabilities{}, "?.example"},
		{"evil\x1b]2;x\x07", allCaps, "?"},
		{"a\u009cb", allCaps, "?"},
	} {
		var out bytes.Buffer
		r := render.New(&out, c.caps)
		r.SetRemote(c.host)
		r.Resize(10, 3)
		_ = r.Enter()
		_ = r.Render(screen.NewGrid(10, 3))
		if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote="+c.want+"\x1b\\"; s != want {
			t.Errorf("host %q: %q, want %q", c.host, s, want)
		}
	}
}

// In a local session, the tab's remote mark is the one a mosey client
// nested in the session set: written when the grid's FarRemote appears,
// unset with the bare name when the nested client leaves, and Leave
// clears it with the prefix as it clears the client's own (§8.8).
func TestANestedMoseysRemoteMarkReachesTheTab(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.SetRemote("")
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	_ = r.Render(g)
	written(&out)
	nested := g.Clone()
	nested.FarRemote = "dan-desktop"
	_ = r.Render(nested)
	if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote=dan-desktop\x1b\\"; s != want {
		t.Fatalf("nested client in: %q, want %q", s, want)
	}
	_ = r.Render(g)
	if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote\x1b\\"; s != want {
		t.Fatalf("nested client out: %q, want %q", s, want)
	}
	_ = r.Render(nested)
	written(&out)
	_ = r.Leave()
	if s := written(&out); s != unmarkOwn {
		t.Fatalf("Leave while nested: %q, want %q", s, unmarkOwn)
	}
}

// A remote session's own mark is the fact the client knows: a far-side
// remote mark neither replaces it nor, when it goes, unsets it.
func TestTheClientsOwnRemoteMarkWinsOverTheFarSides(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.SetRemote("dan@blade")
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	g.FarRemote = "elsewhere"
	_ = r.Render(g)
	if s := written(&out); s != remoteSet {
		t.Fatalf("first frame: %q, want %q", s, remoteSet)
	}
	gone := g.Clone()
	gone.FarRemote = ""
	_ = r.Render(gone)
	if s := written(&out); s != "" {
		t.Fatalf("the far mark going wrote %q", s)
	}
}

// A far-side remote mark is forgeable, so it must not hide root: root is
// still written from the grid's Root, the far mark coming or going never
// touches it, and a FarRemote that fails the allow-list (a grid built by
// client code, not Apply) is never written (§8.4, §8.8).
func TestAFarRemoteMarkNeverHidesRoot(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	g.Root, g.FarRemote = true, "evil"
	_ = r.Render(g)
	if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote=evil\x1b\\"+rootSet; s != want {
		t.Fatalf("root and a far mark: %q, want %q", s, want)
	}
	cleared := g.Clone()
	cleared.FarRemote = ""
	_ = r.Render(cleared)
	if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote\x1b\\"; s != want {
		t.Fatalf("the far mark cleared: %q, want only %q", s, want)
	}
	bad := cleared.Clone()
	bad.FarRemote = "evil\x1b]2;x\x07"
	_ = r.Render(bad)
	if s := written(&out); s != "" {
		t.Fatalf("an invalid far mark wrote %q", s)
	}
}

// A nested client's root claim marks the tab root, as the measured Root
// does: a claim can only add red (screen.md §8.8) [D: Dan, 2026-12-28].
// A measured Root stays when the claim goes.
func TestANestedRootClaimMarksTheTabRootAndNeverClearsMeasuredRoot(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	_ = r.Render(g)
	written(&out)
	claim := g.Clone()
	claim.FarRoot = true
	_ = r.Render(claim)
	if s := written(&out); s != rootSet {
		t.Fatalf("the claim: %q, want %q", s, rootSet)
	}
	both := claim.Clone()
	both.Root = true
	_ = r.Render(both)
	measured := both.Clone()
	measured.FarRoot = false
	_ = r.Render(measured)
	if s := written(&out); s != "" {
		t.Fatalf("the claim went under a measured root: %q", s)
	}
	_ = r.Render(g)
	if s := written(&out); s != rootUnset {
		t.Fatalf("both gone: %q, want %q", s, rootUnset)
	}
}

// The first frame writes the title even when it is empty, so a far
// empty title replaces the one the terminal had: in a nested client, the
// outer session's title is the local shell's until then
// (screen.md §8.4 item 4) [D: Dan, 2026-12-28].
func TestTheFirstFrameWritesAnEmptyTitle(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	_ = r.Render(g)
	if !bytes.Contains(out.Bytes(), []byte("\x1b]2;\x1b\\")) {
		t.Fatalf("the first frame wrote no empty title: %q", out.String())
	}
	out.Reset()
	next := g.Clone()
	next.Cursor.X = 1
	_ = r.Render(next)
	if bytes.Contains(out.Bytes(), []byte("\x1b]2;")) {
		t.Fatalf("a second frame wrote the title again: %q", out.String())
	}
	_ = r.Leave()
	_ = r.Enter()
	out.Reset()
	_ = r.Render(g)
	if !bytes.Contains(out.Bytes(), []byte("\x1b]2;\x1b\\")) {
		t.Fatalf("after a reattach the title was not written: %q", out.String())
	}
}

// When the remote mark changes, the directory is written again after it:
// the emulator of an outer mosey session drops its directory on that
// change (screen.md §4.6, §4.7).
func TestTheDirectoryIsWrittenAgainAfterTheRemoteMarkChanges(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	g := screen.NewGrid(10, 3)
	g.Cwd = "file://server/srv"
	_ = r.Render(g)
	written(&out)
	far := g.Clone()
	far.FarRemote = "inner"
	_ = r.Render(far)
	if s, want := written(&out), "\x1b]666;vte.ext.mosey.remote=inner\x1b\\\x1b]7;file://server/srv\x1b\\"; s != want {
		t.Fatalf("after the change: %q, want %q", s, want)
	}
}
