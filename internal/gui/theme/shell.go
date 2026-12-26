package theme

import "image/color"

// shell adds the look of direction B, "Shell" (ui.md §7.2, §7.3): the
// tokens that moseygui draws the surfaces with, over the palettes.
func shell(b tokens) {
	// The surfaces, by Material Design 3's names. The focus colour is
	// never red, blue or purple: those are trust colours of the frame
	// (ui.md §13). So color.primary is the focus colour, not Dracula's
	// purple, which marks a remote session [D: Dan, 2026-12-16].
	b.ref("color.focus", Color, "shell.mint")
	b.ref("color.surface", Color, "shell.ink")
	// The panel is a little translucent: a window that the compositor
	// shows with its alpha lets the desktop through (ui.md §7.2).
	b.rgba("color.surface-container", color.NRGBA{R: 0x14, G: 0x16, B: 0x1d, A: 0xf0})
	// A chip's fill: white at 8% over the panel, as in the mockup.
	b.rgba("color.surface-container-high", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14})
	b.ref("color.on-surface", Color, "shell.text")
	b.ref("color.on-surface-variant", Color, "shell.dim")
	b.ref("color.primary", Color, "color.focus")
	b.ref("color.on-primary", Color, "shell.ink")
	b.rgba("color.secondary-container", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0f})
	b.ref("color.on-secondary-container", Color, "shell.text")
	// The edge of a default button, and the hairline edge of a surface
	// without the focus: white at 14% and at 7%.
	b.rgba("color.outline", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x24})
	b.rgba("color.outline-variant", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x12})

	// The scale, in steps of 4 px, as Tailwind's.
	b.px("spacing.1", 4)
	b.px("spacing.2", 8)
	b.px("spacing.3", 12)
	b.px("spacing.4", 16)
	b.ref("spacing.pad", Dimension, "spacing.1")
	b.ref("spacing.gap", Dimension, "spacing.3")
	// The sizes of the mockup.
	b.px("size.row", 44)
	b.px("radius.window", 14)
	b.px("radius.row", 10)
	b.px("radius.button", 9)
	b.px("radius.chip", 6)
	b.px("border.focus", 2)
	b.px("border.edge", 1)

	// The text: the terminal's size (FontSize) for the body, and the
	// sizes that moseygui drew before the theme for the others.
	b.px("typography.body.size", FontSize)
	b.wt("typography.body.weight", 400)
	b.px("typography.caption.size", FontSize*0.85)
	b.wt("typography.caption.weight", 400)
	b.px("typography.title.size", FontSize*1.25)
	b.wt("typography.title.weight", 700)
}
