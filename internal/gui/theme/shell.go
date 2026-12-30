package theme

import (
	"image/color"
	"time"

	"github.com/danielbodart/mosey/internal/gui/bell"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
)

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
	// The UI's font is the terminal's in v1, so that nothing looks
	// different (B14); a native look can name "system-ui".
	b.ref("font.ui.family", FontFamily, "font.terminal.family")
	// A line is half again as high as its text.
	b.num("typography.line-height", 1.5)

	// The glow round the surface with the focus: 6 rings, the first at
	// 18%, that fade out [D: Claude, 2026-12-16: the mockup's soft
	// glow].
	b.num("effect.glow.steps", 6)
	b.num("effect.glow.alpha", 0.18)
	// A filled Button under the pointer goes 10% toward white [D:
	// Claude, 2026-12-16: as faint as a window button's circle].
	b.num("state.button.hover", 0.10)
	// A selected row's tint is the focus colour at 12% [D: Claude,
	// 2026-12-16: the mockup's 12%]. A row under the pointer has half
	// of it, so that the keyboard's selection and the pointer never look
	// the same [D: Dan, 2026-12-16, step 26 (8): hover has a lighter
	// tint of its own; the half is D: Claude].
	b.num("state.selected.alpha", 0.12)
	b.num("state.hover.alpha", 0.06)
	// A disabled Button draws at half strength [A2UI web_core's Button:
	// opacity 0.5 while its checks fail].
	b.num("state.disabled.alpha", 0.5)

	// The space round a label, as multiples of spacing.pad [D: Claude,
	// 2026-12-16, from the mockup: a row 12 px at the sides, a button
	// 16 px at the sides and 8 px above and below; each a step of the
	// scale]. A chip is 8 px at the sides and 2 px above and below, and
	// a TextField 12 px and 8 px.
	b.num("chip.padding.x", 2)
	b.num("chip.padding.y", 0.5)
	b.num("control.padding.row.x", 3)
	b.num("control.padding.row.y", 1)
	b.num("control.padding.button.x", 4)
	b.num("control.padding.button.y", 2)
	b.num("control.padding.field.x", 3)
	b.num("control.padding.field.y", 2)

	// A Card is a fill of the chip's colour with a row's corner, 12 px
	// round its child; a Divider is a hairline, as wide as an edge (§4.1
	// of docs/plans/base-catalog-and-themes.md) [D: Claude, 2026-12-27:
	// the values that the panel already uses, so a card reads as a part
	// of its surface].
	b.ref("radius.card", Dimension, "radius.row")
	b.shape("card.shape", "filled")
	b.num("card.padding.x", 3)
	b.num("card.padding.y", 3)
	b.ref("divider.thickness", Dimension, "border.edge")

	// The marks of a Text's Markdown (B12): a bold run is as heavy as a
	// title; inline code is on the chip's fill with the chip's corner,
	// 4 px at its sides and none above and below, so that a line with
	// code is no higher than one without [D: Claude, 2026-12-28: the
	// values that a chip already uses].
	b.wt("typography.strong.weight", 700)
	b.ref("code.fill", Color, "color.surface-container-high")
	b.ref("radius.code", Dimension, "radius.chip")
	b.num("code.padding.x", 1)
	b.num("code.padding.y", 0)

	// The icons: Material Symbols (B11), in a square of 24 px, the size
	// that A2UI's guide suggests [A2UI basic_catalog_implementation_guide.md,
	// Icon: "24dp size and inherit the current text color"].
	b.shape("icon.set", "material-symbols")
	b.px("icon.size", 24)

	// The boxes of an Image's variants, as A2UI's guide suggests [A2UI
	// basic_catalog_implementation_guide.md, Image: icon 24x24dp, avatar
	// 40x40dp, smallFeature 100x100dp, mediumFeature 200x200dp,
	// largeFeature a max height of 400dp, header a height of 200dp].
	b.ref("image.icon.size", Dimension, "icon.size")
	b.px("image.avatar.size", 40)
	b.px("image.small.size", 100)
	b.px("image.medium.size", 200)
	b.px("image.large.height", 400)
	b.px("image.header.height", 200)

	// A CheckBox is a box of 18 px with a corner of 4 px and an edge of
	// 2 px, as Material 3's checkbox (an 18 dp box, a 2 dp corner and a
	// 2 dp edge), with the corner one step rounder to match the Shell's
	// rounder buttons; 8 px from its label. A theme that says "switch"
	// gets a track of 36 by 20 px with its thumb 3 px inside it [D:
	// Claude, 2026-12-28: close to libadwaita's switch, 46 by 26, at the
	// Shell's smaller row].
	b.shape("control.checkbox.shape", "box")
	b.px("control.checkbox.size", 18)
	b.px("radius.checkbox", 4)
	b.ref("control.checkbox.edge", Dimension, "border.focus")
	b.px("control.switch.width", 36)
	b.px("control.switch.height", 20)
	b.px("control.switch.inset", 3)
	b.ref("control.checkbox.gap", Dimension, "spacing.2")

	// A Slider is a track of 4 px with a round thumb of 20 px, as
	// Material 3's slider before its 2024 change (a 4 dp track, a 20 dp
	// handle), and its value at least 8 px after its label [D: Claude,
	// 2026-12-28].
	b.px("control.slider.track", 4)
	b.px("control.slider.thumb", 20)
	b.ref("control.slider.gap", Dimension, "spacing.2")

	// A ChoicePicker's options are 8 px apart. A radio button is the
	// CheckBox's box as a circle, with a dot of 8 px when chosen. A chip
	// is 32 px high with 12 px at its sides and a corner of 8 px, as
	// Material 3's filter chip [D: Claude, 2026-12-28].
	b.shape("choice.list.shape", "marks")
	b.shape("choice.chips.shape", "outlined")
	b.px("choice.radio.dot", 8)
	b.ref("choice.gap", Dimension, "spacing.2")
	b.px("choice.chip.height", 32)
	b.px("choice.chip.padding", 12)
	b.px("radius.choice-chip", 8)

	// A Tabs strip is 48 px high with 16 px at each title's sides, and
	// an underline of 3 px under the active title, as Material 3's
	// primary tabs (a 48 dp container, 16 dp of padding, a 3 dp active
	// indicator). A pill or a segment has a full corner, half the
	// strip's height, as Material 3's segmented button. The active
	// tab's content is 8 px below the strip [D: Claude, 2026-12-28].
	b.shape("tabs.shape", "underline")
	b.px("tabs.height", 48)
	b.px("tabs.padding", 16)
	b.px("tabs.indicator", 3)
	b.px("radius.tabs", 24)
	b.ref("tabs.gap", Dimension, "spacing.2")

	// A Modal is a dialog in the centre of its surface's panel, over a
	// scrim of black at 32%, as Material 3's dialog (a scrim at 32%
	// opacity, 24 dp of padding, 280 to 560 dp wide, a close icon button
	// of 40 dp). Its fill is the chip's colour over the panel, and its
	// corner the window's, so that it reads as a window of the Shell; it
	// stays at least 16 px from the panel's edge [D: Claude, 2026-12-29].
	b.shape("modal.shape", "dialog")
	b.rgba("color.scrim", color.NRGBA{A: 0x52})
	b.ref("modal.fill", Color, "color.surface-container-high")
	b.ref("radius.modal", Dimension, "radius.window")
	b.px("modal.padding", 24)
	b.ref("modal.margin", Dimension, "spacing.4")
	b.px("modal.min-width", 280)
	b.px("modal.max-width", 560)
	b.px("modal.close.size", 40)

	// A number TextField whose text is no number has an edge of the
	// error colour, as Material 3's text field in its error state (the
	// error colour on the outline, 2 dp while focused). The colour is
	// Adwaita's red, as the status mark's error; the edge is as wide as
	// the focus ring, so that it shows beside the ring [D: Claude,
	// 2026-12-29].
	b.ref("color.error", Color, "adwaita.red")
	b.ref("control.field.error-edge", Dimension, "border.focus")
	// A longText TextField is at least 3 lines high, as A2UI's Flutter
	// renderer draws it (minLines: 3), and its tab stops are every 8
	// characters, CSS's initial tab-size, which a textarea has.
	b.num("control.field.long.lines", 3)
	b.num("control.field.tab-size", 8)
	// A TextField's caret is a line as wide as GTK's text caret, a share
	// of the line's height (gtk-cursor-aspect-ratio), as the terminal's
	// line cursor is; its selected text has the terminal's selection
	// behind it, so that a selection looks the same in the whole window
	// [D: Claude, 2026-12-29].
	b.ref("control.field.caret", Number, "terminal.line-ratio")
	b.ref("control.field.selection", Color, "terminal.selection")
	// The text in an empty TextField, its placeholder or its label, is
	// in the caption's colour, as the label was before the placeholder
	// came (B36) [D: Claude, 2026-12-30].
	b.ref("control.field.placeholder", Color, "color.on-surface-variant")

	// A DateTimeInput's day grid has cells of 40 px, as Material 3's
	// date picker draws its days (a 40 dp container), 8 px below its
	// field and its row of the month. A day out of the range draws at
	// 38%, Material 3's opacity of disabled content [D: Claude,
	// 2026-12-29].
	b.px("control.date.cell", 40)
	b.ref("control.date.gap", Dimension, "spacing.2")
	b.num("control.date.disabled", 0.38)

	// A ColorPicker's swatch is 40 px high, the height of a DateTimeInput's
	// cell, with the corner of a Button, and an edge of the outline so
	// that a colour close to the surface still shows its bounds. Its
	// parts are 8 px apart [D: Claude, 2026-12-29].
	b.px("control.colour.swatch", 40)
	b.ref("radius.swatch", Dimension, "radius.button")
	b.ref("control.colour.gap", Dimension, "spacing.2")

	// A FileChooser is at most 360 px high, so that a directory of many
	// entries scrolls in its List (B33) and its button stays in view
	// [D: Claude, 2026-12-29: about five rows of the List show, with the
	// path above and the button below].
	b.px("control.file.height", 360)

	// A List that has rows shows at least its first row, also in a
	// place too small for it, such as a FileChooser that shares its
	// place with other surfaces: a List that shows no row cannot be
	// used. One row is enough to use it, and more would cut the parts
	// after it, such as a FileChooser's confirm Button, out of a small
	// place [D: Claude, 2026-12-29: with 3, the gui-smoke chooser lost
	// its Save Button]. What does not fit is cut, as a surface taller
	// than its share is (ui.md §11).
	b.num("control.list.min-rows", 1)

	// A ProgressBar is a track of 4 px with round ends, the fill in the
	// primary colour on the secondary container, as Material 3's linear
	// progress indicator (a 4 dp track; the active indicator primary,
	// the track secondary container). The indeterminate fill is 40% of
	// the track and slides across it once in 2 s, as Material
	// Components' linear progress takes 2 s for a cycle; Material draws
	// two eased bars, and v1 draws one at one speed [D: Claude,
	// 2026-12-29].
	b.px("control.progress.track", 4)
	b.px("radius.progress", 2)
	b.num("control.progress.share", 0.4)
	b.ms("control.progress.cycle", 2*time.Second)

	// The title bar (docs/spec/terminal.md §1), as
	// Console's header bar in dark mode draws it: white text, and the
	// subtitle dimmer (libadwaita's "dim-label" class, 55% opacity), at
	// the terminal's normal size, which does not zoom; the top line bold.
	b.rgba("bar.text", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
	b.rgba("bar.text-dim", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x8c})
	b.px("bar.text-size", FontSize)
	b.wt("bar.title-weight", 700)
	b.wt("bar.subtitle-weight", 400)
	// The space above and below the two lines.
	b.px("bar.padding", 4)
	// A bell's flash takes the bar this far toward bar.text: plain to
	// see, and the white text still reads on it [D].
	b.num("bar.bell-flash", 0.35)
	b.ms("bar.bell-time", bell.FlashTime)
	// The window buttons are libadwaita's: each a round image of 24 px,
	// a 16 px icon with 4 px of padding, in a button with 5 px of
	// padding; the buttons are 3 px apart, and the header bar's box has
	// 7 px of padding at each end (libadwaita's
	// src/stylesheet/widgets/_header-bar.scss: windowcontrols
	// border-spacing 3px, button min-width 24px and padding 5px, image
	// padding 4px; headerbar box padding 6px 7px 7px 7px). So a button is
	// 34 px square with a circle of 24 px in its middle.
	b.px("bar.button.box", 34)
	b.px("bar.button.circle", 24)
	b.px("bar.button.gap", 3)
	b.px("bar.button.inset", 7)
	b.px("bar.button.stroke", 1.5)
	// libadwaita draws each circle at all times, a little stronger under
	// the pointer and stronger again while pressed. The three strengths,
	// as white over the bar's colour, are ours [D], for Dan to compare
	// with Console by eye.
	b.num("bar.button.fill", 0.10)
	b.num("bar.button.hover", 0.15)
	b.num("bar.button.press", 0.30)
	b.shape("bar.button.shape", "circle")

	// The program status mark: a circle as tall as a line of the bar's
	// text, with 7 px between it and the text [D]. An error or a block
	// is Adwaita's accent red at full strength, not the bar's dark form:
	// the mark must stand out on every bar colour, the red root bar too.
	// Done is Adwaita's green 3. The "!" and the "×" are the bar's text
	// colour. A spinner's oldest spoke is 85% fainter than its newest,
	// and a progress ring's track is white at 25% [D].
	b.px("status.size", 16)
	b.px("status.gap", 7)
	b.px("status.stroke", 2)
	b.ref("status.ok", Color, "adwaita.green-3")
	b.ref("status.error", Color, "adwaita.red")
	b.ref("status.glyph", Color, "bar.text")
	b.num("status.spinner-fade", 0.85)
	b.num("status.track", 0.25)
	b.num("status.spinner-steps", statusmark.SpinSteps)
	b.ms("status.spinner-turn", statusmark.SpinTurn)

	// The trust colours (B16, ui.md §13): root is red, container is blue
	// and remote is purple, as accents that Console's dark-mode rule
	// makes a bar colour of (docs/spec/terminal.md §1.2):
	// the OKLCH lightness becomes 0.32 and the chroma 32% of the
	// accent's. Local is Adwaita's dark header bar grey as it is.
	b.ref("trust.root", Color, "adwaita.red")
	b.ref("trust.container", Color, "adwaita.blue")
	b.ref("trust.remote", Color, "adwaita.purple")
	b.ref("trust.local", Color, "adwaita.headerbar-dark")
	b.num("trust.lightness", 0.32)
	b.num("trust.chroma", 0.32)

	// A surface's frame (ui.md §13): Dracula's foreground for its text,
	// at 55% for a dimmed piece, and a frame without the focus half
	// way to Dracula's current line. Its text is the title bar's size.
	// More space at the sides than above [D: Claude, 2026-12-16, from
	// the mockup of direction B]. The status dot leads the line: the
	// trust colour 55% of the way to the frame's text, so the kind shows
	// also where the frame is dimmed [D: Claude, 2026-12-16].
	b.ref("frame.text", Color, "dracula.foreground")
	b.rgba("frame.text-dim", color.NRGBA{R: 0xf8, G: 0xf8, B: 0xf2, A: 0x8c})
	b.ref("frame.panel", Color, "dracula.current-line")
	b.num("frame.dim", 0.5)
	b.ref("frame.text-size", Dimension, "bar.text-size")
	b.px("frame.padding.x", 12)
	b.px("frame.padding.y", 6)
	b.px("frame.dot.size", 8)
	b.px("frame.dot.gap", 8)
	b.num("frame.dot.mix", 0.55)

	// The terminal's right-click menu, over terminal.selection: a thin
	// light edge, a soft shadow two edges down, a light hover on a row,
	// and the shortcuts dimmer than the labels, as libadwaita's
	// "dim-label" (55%). Its shape is close to a libadwaita popover
	// menu: a margin round the rows, rows taller than a line of text,
	// and a gap between a label and its shortcut [D: Dan, 2026-12-02,
	// "some padding"].
	b.rgba("menu.edge", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c})
	b.rgba("menu.shadow", color.NRGBA{A: 0x60})
	b.rgba("menu.hover", color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c})
	b.num("menu.shortcut-alpha", 0.55)
	b.px("menu.edge-width", 1)
	b.num("menu.shadow-offset", 2)
	b.num("menu.padding", 0.4)
	b.num("menu.row-height", 1.75)
	b.num("menu.gap", 3)
}
