package render_test

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
)

// With a terminal that supports kitty keys, the program's flags are set in
// a level that Enter pushes and Leave pops: a program that turns them off
// gets xterm's bytes again, and the terminal's own flags come back after
// the session (docs/spec/screen.md §8.5, G17 (2)).
func TestKittyFlagsAreMirroredInALevelOfTheirOwn(t *testing.T) {
	tm := newTerm(t, 10, 2)
	if _, err := tm.Write([]byte("\x1b[>5u")); err != nil {
		t.Fatal(err)
	}
	caps := allCaps
	caps.KittyKeys = true
	r := render.New(tm, caps)
	_ = r.Enter()
	if k := tm.screen(t).Modes.KittyKeyboard; k != 0 {
		t.Fatalf("after Enter the terminal has flags %d, want 0", k)
	}
	g := screen.NewGrid(10, 2)
	for _, flags := range []uint8{1, 9, 0, 31} {
		g = g.Clone()
		g.Modes.KittyKeyboard = flags
		_ = r.Render(g)
		if k := tm.screen(t).Modes.KittyKeyboard; k != flags {
			t.Fatalf("the program has flags %d, the terminal %d", flags, k)
		}
	}
	_ = r.Leave()
	if k := tm.screen(t).Modes.KittyKeyboard; k != 5 {
		t.Fatalf("after Leave the terminal has flags %d, want its own 5", k)
	}
}

func TestWithoutKittyKeysNoKittyFlagIsWritten(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	_ = r.Enter()
	g := screen.NewGrid(10, 2)
	g.Modes.KittyKeyboard = 1
	_ = r.Render(g)
	_ = r.Leave()
	for _, s := range []string{"\x1b[>", "\x1b[=", "\x1b[<u"} {
		if bytes.Contains(out.Bytes(), []byte(s)) {
			t.Errorf("wrote %q to a terminal without kitty keys: %q", s, out.String())
		}
	}
}
