package screen

// Colors are a terminal's own colours: its default foreground and
// background, the 16 colours of its palette and its cursor colour. They
// are what a program asks for with OSC 10, 11, 4 and 12, to choose a
// light or a dark scheme, or a cursor that shows. The client gives the
// server its terminal's colours on each attach, and the server's emulator
// answers with them (G7, bootstrap.md §6.2 colors and cursor).
//
// DefaultColor is a colour that is not known; the emulator then gives its
// own default.
type Colors struct {
	Foreground, Background Color
	Palette                [16]Color
	// Cursor is the cursor's colour: the answer to OSC 12 while the
	// program has set none of its own [D: Dan, 2026-12-13].
	Cursor Color
}

// Known says whether any of the colours is known: a line or a message
// leaves out colours that are all DefaultColor.
func (c Colors) Known() bool {
	return c != Colors{}
}

// Valid says whether each colour is in one of the three forms of Color,
// with no other bits set (G6).
func (c Colors) Valid() bool {
	if !c.Foreground.valid() || !c.Background.valid() || !c.Cursor.valid() {
		return false
	}
	for _, p := range c.Palette {
		if !p.valid() {
			return false
		}
	}
	return true
}
