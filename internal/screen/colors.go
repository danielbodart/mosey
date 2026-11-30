package screen

// Colors are a terminal's own colours: its default foreground and
// background and the 16 colours of its palette. They are what a program
// asks for with OSC 10, 11 and 4, to choose a light or a dark scheme. The
// client gives the server its terminal's colours on each attach, and the
// server's emulator answers with them (G7, bootstrap.md §6.2 colors).
//
// DefaultColor is a colour that is not known; the emulator then gives its
// own default.
type Colors struct {
	Foreground, Background Color
	Palette                [16]Color
}

// Known says whether any of the colours is known: a line or a message
// leaves out colours that are all DefaultColor.
func (c Colors) Known() bool {
	return c != Colors{}
}

// Valid says whether each colour is in one of the three forms of Color,
// with no other bits set (G6).
func (c Colors) Valid() bool {
	if !c.Foreground.valid() || !c.Background.valid() {
		return false
	}
	for _, p := range c.Palette {
		if !p.valid() {
			return false
		}
	}
	return true
}
