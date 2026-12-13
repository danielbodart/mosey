package theme_test

import (
	"image/color"
	"testing"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/gui/decor"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
)

// A program in the session writes 24-bit SGRs, because the shell has
// COLORTERM=truecolor (server.md §2.5). The emulator keeps the colour,
// and moseygui draws it as written: no palette, no 256-colour cube.
func TestATwentyFourBitSGRIsDrawnByMoseyguiUnchanged(t *testing.T) {
	e, err := emu.New(10, 2, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	// 1;2;3 and 254;253;252 are next to no palette or cube colour, so a
	// mapping to either would show.
	e.Write([]byte("\x1b[38;2;1;2;3;48;2;254;253;252mA\x1b[0m\x1b[7;38;2;10;200;30;48;2;123;45;67mB"))
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)

	th := theme.Builtin()
	for _, c := range []struct {
		x      int
		fg, bg color.NRGBA
	}{
		{0, color.NRGBA{R: 1, G: 2, B: 3, A: 0xff}, color.NRGBA{R: 254, G: 253, B: 252, A: 0xff}},
		// Reverse swaps the two colours, still unchanged.
		{1, color.NRGBA{R: 123, G: 45, B: 67, A: 0xff}, color.NRGBA{R: 10, G: 200, B: 30, A: 0xff}},
	} {
		got := th.Cell(g.Cell(c.x, 0).Style)
		if got.Fg != c.fg || got.Bg != c.bg {
			t.Errorf("cell %d: drawn %v on %v, want %v on %v", c.x, got.Fg, got.Bg, c.fg, c.bg)
		}
	}
}

func TestAPaletteColourIsTheThemesAndTheDefaultIsTheThemesDefault(t *testing.T) {
	th := theme.Builtin()
	got := th.Cell(screen.Style{Fg: screen.Palette(1)})
	if got.Fg != th.Palette[1] || got.Bg != th.Background {
		t.Errorf("drawn %v on %v, want %v on %v", got.Fg, got.Bg, th.Palette[1], th.Background)
	}
}

// The emulator keeps the underline's style and colour (SGR 4:2, 4:3 and
// 58), and moseygui draws them: a double or curly line, in the colour
// set, else in the text's colour [D: Dan, 2026-12-13].
func TestUnderlineStylesAndColourAreDrawnAsTheProgramSetThem(t *testing.T) {
	e, err := emu.New(10, 2, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	e.Write([]byte("\x1b[4mA\x1b[4:2mB\x1b[4:3;58;2;9;8;7mC\x1b[0;31;4;7mD\x1b[0;4;8mE\x1b[0mF"))
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)

	th := theme.Builtin()
	for _, c := range []struct {
		x     int
		style decor.Underline
		col   color.NRGBA
	}{
		{0, decor.Single, th.Foreground},
		{1, decor.Double, th.Foreground},
		{2, decor.Curly, color.NRGBA{R: 9, G: 8, B: 7, A: 0xff}},
		// Without a colour of its own the line takes the text's, which
		// reverse made the background.
		{3, decor.Single, th.Background},
		// Concealed text hides its line too.
		{4, decor.NoUnderline, color.NRGBA{}},
		{5, decor.NoUnderline, color.NRGBA{}},
	} {
		got := th.Cell(g.Cell(c.x, 0).Style)
		if got.Underline != c.style || got.UnderlineColor != c.col {
			t.Errorf("cell %d: underline %d in %v, want %d in %v", c.x, got.Underline, got.UnderlineColor, c.style, c.col)
		}
	}
}

func TestStrikethroughIsDrawnUnlessTheTextIsConcealed(t *testing.T) {
	th := theme.Builtin()
	if !th.Cell(screen.Style{Attrs: screen.Strikethrough}).Strike {
		t.Error("SGR 9 is not drawn")
	}
	if th.Cell(screen.Style{Attrs: screen.Strikethrough | screen.Invisible}).Strike {
		t.Error("concealed text shows its strikethrough")
	}
	if th.Cell(screen.Style{}).Strike {
		t.Error("a plain cell is struck through")
	}
}
