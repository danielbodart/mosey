package theme

import "image/color"

// The map from each component and variant of catalog v1 to the tokens of
// the theme (ui.md §7.2). A surface names only a variant (§7), so these
// two functions are all that a surface can choose of its look.

// Text is the size and weight of the Text variant v: "body", "caption",
// "title" or "chip". A chip has the caption's size, on a fill of its own
// (color.surface-container-high, radius.chip). Any other variant reads
// as "body", the default (ui.md §7, versioning.md §8.2 rule 5).
func (t *Theme) Text(v string) TextStyle {
	switch v {
	case "caption", "chip":
		return t.Caption
	case "title":
		return t.Title
	}
	return t.Body
}

// MaxTextPx is the largest text size, in pixels, that moseygui draws
// [M: Gio's shaper keeps a glyph's size in 16 bits of 26.6 fixed point,
// so it panics at 1024 px or more; 1000 leaves room for its rounding].
// A font size token can be up to MaxDimension sp, and the display scale
// multiplies it, so no bound on the file alone keeps it under the limit.
const MaxTextPx = 1000

// SizeSp is s's size in sp, held to MaxTextPx at pxPerSp pixels to the
// sp, so a large size in a theme file draws large, not as a crash
// (ui.md §7.2).
func (s TextStyle) SizeSp(pxPerSp float32) float32 {
	if pxPerSp > 0 && float64(pxPerSp)*s.Size > MaxTextPx {
		return MaxTextPx / pxPerSp
	}
	return float32(s.Size)
}

// ButtonStyle is the look of a Button: its fill and its edge, each
// with A = 0 for none, the colours of its text and of a caption in it,
// the corner of its fill, and its least height in dp, 0 for none. Row
// says that it is a row of a list: it takes a tint of the focus colour
// under the pointer (Theme.Tint).
type ButtonStyle struct {
	Fill, Edge, Content, Caption color.NRGBA
	Radius, Height               float64
	Row                          bool
}

// Button is the look of the Button variant v: "default", "primary" or
// "borderless". Any other variant reads as "default". A borderless
// Button is a row: the hosts list and the sessions list are made of
// them (ui.md §7.1).
func (t *Theme) Button(v string) ButtonStyle {
	switch v {
	case "primary":
		return ButtonStyle{Fill: t.Primary, Content: t.OnPrimary, Caption: t.OnPrimary, Radius: t.ButtonRadius}
	case "borderless":
		return ButtonStyle{Content: t.OnSurface, Caption: t.OnSurfaceVariant, Radius: t.RowRadius, Height: t.RowHeight, Row: true}
	}
	return ButtonStyle{Fill: t.SecondaryContainer, Edge: t.Outline, Content: t.OnSecondaryContainer,
		Caption: t.OnSecondaryContainer, Radius: t.ButtonRadius}
}

// TextColour is the colour of a Text of variant v: in the Button whose
// look is in, or outside a Button when in is nil. A caption is dimmer,
// so that it reads as secondary: color.on-surface-variant outside a
// Button and in a borderless one (ui.md §7.2). A chip is on its own
// fill, so it is the same in every Button.
func (t *Theme) TextColour(v string, in *ButtonStyle) color.NRGBA {
	caption := v == "caption"
	switch {
	case v == "chip":
		return t.OnSurfaceVariant
	case in == nil && caption:
		return t.OnSurfaceVariant
	case in == nil:
		return t.OnSurface
	case caption:
		return in.Caption
	}
	return in.Content
}

// tintAlpha is how strong the focus colour is in a selected row's tint
// [D: Claude, 2026-12-16: the mockup's 12%].
const tintAlpha = 0x1f

// Tint is the fill of a selected row: the focus colour, light. It
// follows color.focus, so a theme that changes the focus colour changes
// the tint too.
func (t *Theme) Tint() color.NRGBA {
	c := t.Focus
	c.A = uint8(uint32(c.A) * tintAlpha / 0xff)
	return c
}

// hoverAlpha is how strong the focus colour is in the tint of a row
// under the pointer: half the selection's, so that the keyboard's
// selection and the pointer never look the same [D: Dan, 2026-12-16,
// step 26 (8): hover has a lighter tint of its own; the half is D:
// Claude].
const hoverAlpha = tintAlpha / 2

// HoverTint is the fill of a row under the pointer or pressed: the focus
// colour, lighter than Tint.
func (t *Theme) HoverTint() color.NRGBA {
	c := t.Focus
	c.A = uint8(uint32(c.A) * hoverAlpha / 0xff)
	return c
}
