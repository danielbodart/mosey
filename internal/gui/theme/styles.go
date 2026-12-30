package theme

import (
	"image/color"
	"math"
	"time"
)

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

// Tint is the fill of a selected row: the focus colour, light
// (state.selected.alpha). It follows color.focus, so a theme that
// changes the focus colour changes the tint too.
func (t *Theme) Tint() color.NRGBA { return alpha(t.Focus, t.SelectedAlpha) }

// HoverTint is the fill of a row under the pointer or pressed: the focus
// colour, lighter than Tint (state.hover.alpha).
func (t *Theme) HoverTint() color.NRGBA { return alpha(t.Focus, t.HoverAlpha) }

// alpha is c with its alpha at the share a of its own.
func alpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(math.Round(float64(c.A) * a))
	return c
}

// CardStyle is the look of a Card: its fill and its edge, each with A = 0
// for none, the edge's width and the corner in dp, and the space round
// its child.
type CardStyle struct {
	Fill, Edge    color.NRGBA
	Radius, Width float64
	Pad           Padding
}

// Card is the look of a Card, from card.shape: "filled" is a fill of
// color.surface-container-high, and "outlined" an edge of border.edge in
// color.outline-variant with no fill (§4.1 of
// plans/base-catalog-and-themes.md). A surface cannot choose it: it is
// the theme's.
func (t *Theme) Card() CardStyle {
	s := CardStyle{Radius: t.CardRadius, Pad: t.CardPad}
	if t.CardShape == "outlined" {
		s.Edge, s.Width = t.OutlineVariant, t.Edge
	} else {
		s.Fill = t.SurfaceContainerHigh
	}
	return s
}

// DividerColour is a Divider's colour: color.outline-variant, the
// hairline of a surface without the focus. Its width is
// divider.thickness.
func (t *Theme) DividerColour() color.NRGBA { return t.OutlineVariant }

// CodeStyle is the look of an inline code run of a Text (B12): its fill
// and corner, and the space at its sides and above and below it, as a
// multiple of Pad. Its text is in the terminal's font
// (font.terminal.family), in the colour of the Text round it.
type CodeStyle struct {
	Fill   color.NRGBA
	Radius float64
	Pad    Padding
}

// Code is the look of an inline code run: code.fill, radius.code and
// code.padding.
func (t *Theme) Code() CodeStyle {
	return CodeStyle{Fill: t.CodeFill, Radius: t.CodeRadius, Pad: t.CodePad}
}

// Strong is the weight of a bold run in a Text of weight w: the heavier
// of w and typography.strong.weight, so that bold in a title is never
// lighter than the title.
func (t *Theme) Strong(w int) int { return max(w, t.StrongWeight) }

// SliderStyle is the look of a Slider: the height of its track and the
// side of its thumb, in dp; the colour of the track from its start to the
// thumb, of the rest of the track and of the thumb; and the least gap
// between its label and the value at the end of the label's line.
type SliderStyle struct {
	Track, Thumb       float64
	Done, Rest, Handle color.NRGBA
	Gap                float64
}

// Slider is the look of a Slider (§4.1 of
// plans/base-catalog-and-themes.md): a track of color.primary up to the
// thumb and color.secondary-container after it, with a thumb of
// color.primary, as Material 3's slider.
func (t *Theme) Slider() SliderStyle {
	return SliderStyle{Track: t.SliderTrack, Thumb: t.SliderThumb, Done: t.Primary,
		Rest: t.SecondaryContainer, Handle: t.Primary, Gap: t.SliderGap}
}

// ChoiceMarkStyle is the mark beside an option of a ChoicePicker whose
// displayStyle is checkbox: a box (Round false) or a radio button's
// circle, its side, corner and edge width in dp, its fill and edge (A = 0
// for none), the colour of its check mark or its dot, and the dot's side.
type ChoiceMarkStyle struct {
	Round               bool
	Size, Radius, Width float64
	Fill, Edge, Mark    color.NRGBA
	Dot, Gap, Between   float64
}

// ChoiceMark is the mark of an option, chosen or not, in a picker of one
// (radio) or many (check box) choices [A2UI's guide: "checkboxes (for
// multipleSelection) or radio buttons (for mutuallyExclusive)"]. A check
// box is the CheckBox's box, whatever control.checkbox.shape is: A2UI
// asks for check boxes here. A radio button is a circle of the same side:
// an edge of color.primary with a dot of color.primary when chosen, and
// an edge of color.on-surface-variant when not. Gap is the space to the
// label, and Between the space between two options.
func (t *Theme) ChoiceMark(many, chosen bool) ChoiceMarkStyle {
	s := ChoiceMarkStyle{Size: t.CheckBoxSize, Width: t.CheckBoxEdge, Gap: t.CheckBoxGap, Between: t.ChoiceGap}
	if many {
		s.Radius = t.CheckBoxRadius
		if chosen {
			s.Fill, s.Mark = t.Primary, t.OnPrimary
		} else {
			s.Edge = t.OnSurfaceVariant
		}
		return s
	}
	s.Round, s.Radius, s.Dot = true, t.CheckBoxSize/2, t.RadioDot
	if chosen {
		s.Edge, s.Mark = t.Primary, t.Primary
	} else {
		s.Edge = t.OnSurfaceVariant
	}
	return s
}

// ChipStyle is the look of an option of a ChoicePicker whose
// displayStyle is chips: its height, the space at its sides, its corner
// and its edge's width in dp, its fill and edge (A = 0 for none), the
// colour of its text and of its check icon, the icon's side, and the
// gap between two chips.
type ChipStyle struct {
	H, Pad, Radius, Width float64
	Fill, Edge, Text      color.NRGBA
	Icon, Gap             float64
}

// Chip is the look of a chip, chosen or not: an edge of color.outline
// with text of color.on-surface-variant, or when chosen a fill of
// color.secondary-container with text and a check icon of
// color.on-secondary-container, as Material 3's filter chip.
func (t *Theme) Chip(chosen bool) ChipStyle {
	s := ChipStyle{H: t.ChoiceChipHeight, Pad: t.ChoiceChipPad, Radius: t.ChoiceChipRadius,
		Icon: t.CheckBoxSize, Gap: t.ChoiceGap}
	if chosen {
		s.Fill, s.Text = t.SecondaryContainer, t.OnSecondaryContainer
	} else {
		s.Edge, s.Width, s.Text = t.Outline, t.Edge, t.OnSurfaceVariant
	}
	return s
}

// TabsStyle is the look of a Tabs strip: its shape (tabs.shape), its
// height, the space at each title's sides, the underline's height, the
// corner of a pill or of the segments, the width of a line, and the gap
// to the content, in dp; and the colour of the line along the strip
// (A = 0 for none): under an underline strip, round a segmented one.
type TabsStyle struct {
	Shape                          string
	H, Pad, Indicator, Radius, Gap float64
	Width                          float64
	Line                           color.NRGBA
}

// Tabs is the look of a Tabs strip. An underline strip has a line of
// color.outline-variant along its bottom, and a segmented one an edge of
// color.outline, each of border.edge, as Material 3's tabs and its
// segmented button; a pill strip has no line.
func (t *Theme) Tabs() TabsStyle {
	s := TabsStyle{Shape: t.TabsShape, H: t.TabsHeight, Pad: t.TabsPad, Indicator: t.TabsIndicator,
		Radius: t.TabsRadius, Gap: t.TabsGap, Width: t.Edge}
	switch s.Shape {
	case "underline":
		s.Line = t.OutlineVariant
	case "segmented":
		s.Line = t.Outline
	}
	return s
}

// TabStyle is the look of one tab's title: the colour of its text, its
// fill (A = 0 for none) and its underline (A = 0 for none).
type TabStyle struct {
	Text, Fill, Mark color.NRGBA
}

// Tab is the look of a title, active or not. An active title of an
// underline strip is in color.primary over an underline of
// color.primary, as Material 3's primary tabs; of a pill or a segmented
// strip it is in color.on-secondary-container on a fill of
// color.secondary-container, as its segmented button. An inactive title
// is in color.on-surface-variant.
func (t *Theme) Tab(active bool) TabStyle {
	if !active {
		return TabStyle{Text: t.OnSurfaceVariant}
	}
	if t.TabsShape == "underline" {
		return TabStyle{Text: t.Primary, Mark: t.Primary}
	}
	return TabStyle{Text: t.OnSecondaryContainer, Fill: t.SecondaryContainer}
}

// ModalStyle is the look of a Modal: its shape (modal.shape); the scrim
// over its surface's panel; the dialog's fill, its edge (A = 0 for none)
// and the edge's width; the colour of the close button's icon; and the
// dialog's corner, the space inside its edge, its least space from the
// panel's edge, its least and most width, and the side of its close
// button and of the icon in it, in dp.
type ModalStyle struct {
	Shape                            string
	Scrim, Fill, Edge, Icon          color.NRGBA
	Width, Radius, Pad, Margin       float64
	MinWidth, MaxWidth, Close, Glyph float64
}

// Modal is the look of a Modal. The dialog has an edge of border.edge in
// color.outline-variant, as a surface's panel without the focus, because
// v1 draws no shadow to lift it off the scrim (§4.1 of
// plans/base-catalog-and-themes.md). The close button's icon is
// icon.size in color.on-surface-variant, as Material 3's standard icon
// button.
func (t *Theme) Modal() ModalStyle {
	return ModalStyle{
		Shape: t.ModalShape, Scrim: t.Scrim, Fill: t.ModalFill, Edge: t.OutlineVariant, Icon: t.OnSurfaceVariant,
		Width: t.Edge, Radius: t.ModalRadius, Pad: t.ModalPad, Margin: t.ModalMargin,
		MinWidth: t.ModalMinWidth, MaxWidth: t.ModalMaxWidth, Close: t.ModalCloseSize, Glyph: t.IconSize,
	}
}

// CheckBoxStyle is the look of a CheckBox in one state: its shape, "box"
// or "switch" (control.checkbox.shape); the size of the box or the
// switch's track and its corner, in dp; the fill and the edge of the box
// or the track, each with A = 0 for none, and the edge's width; the
// colour of the check mark or of the switch's thumb, and the space
// between the track and the thumb; and the gap to the label.
type CheckBoxStyle struct {
	Shape               string
	W, H, Radius, Width float64
	Fill, Edge, Mark    color.NRGBA
	Inset, Gap          float64
}

// CheckBox is the look of a CheckBox, checked or not (§4.1 of
// plans/base-catalog-and-themes.md). A checked box is a fill of
// color.primary with a check mark of color.on-primary; a clear one is an
// edge of color.on-surface-variant, the dim text, with no fill. A switch
// is a track with a round end: color.primary with a thumb of
// color.on-primary at its end when checked, and
// color.secondary-container inside an edge of color.outline with a
// thumb of color.on-surface-variant at its start when clear. A surface
// cannot choose the shape: it is the theme's.
func (t *Theme) CheckBox(checked bool) CheckBoxStyle {
	s := CheckBoxStyle{Shape: t.CheckBoxShape, Gap: t.CheckBoxGap}
	if t.CheckBoxShape == "switch" {
		s.W, s.H, s.Radius, s.Inset = t.SwitchWidth, t.SwitchHeight, t.SwitchHeight/2, t.SwitchInset
		if checked {
			s.Fill, s.Mark = t.Primary, t.OnPrimary
		} else {
			s.Fill, s.Edge, s.Width, s.Mark = t.SecondaryContainer, t.Outline, t.Edge, t.OnSurfaceVariant
		}
		return s
	}
	s.W, s.H, s.Radius = t.CheckBoxSize, t.CheckBoxSize, t.CheckBoxRadius
	if checked {
		s.Fill, s.Mark = t.Primary, t.OnPrimary
	} else {
		s.Edge, s.Width = t.OnSurfaceVariant, t.CheckBoxEdge
	}
	return s
}

// DateStyle is the look of a DateTimeInput (§4.1 of
// plans/base-catalog-and-themes.md): the side of a day's cell, the gap
// between its parts and the width of today's ring, in dp; the fill and
// the text of the chosen day, the ring of today, the text of a day and
// of a day out of the range, and the fill behind the segment under the
// cursor.
type DateStyle struct {
	Cell, Gap, Width        float64
	Chosen, OnChosen, Today color.NRGBA
	Text, Disabled, Segment color.NRGBA
}

// Date is the look of a DateTimeInput: the chosen day on a circle of
// color.primary with text of color.on-primary, today in a ring of
// color.primary of border.edge, as Material 3's date picker, and a day
// out of the range in color.on-surface at control.date.disabled. The
// segment under the cursor takes the selection's tint (Tint), as a
// selected row does (ui.md §12).
func (t *Theme) Date() DateStyle {
	return DateStyle{Cell: t.DateCell, Gap: t.DateGap, Width: t.Edge,
		Chosen: t.Primary, OnChosen: t.OnPrimary, Today: t.Primary,
		Text: t.OnSurface, Disabled: alpha(t.OnSurface, t.DateDisabled), Segment: t.Tint()}
}

// ProgressStyle is the look of a ProgressBar: the height of its track
// and its corner, in dp; the colour of the fill and of the rest of the
// track; the share of the track that an indeterminate fill takes; and
// the time that it takes to slide once across the track.
type ProgressStyle struct {
	Track, Radius float64
	Fill, Rest    color.NRGBA
	Share         float64
	Cycle         time.Duration
}

// Progress is the look of a ProgressBar (§4.1 of
// plans/base-catalog-and-themes.md): a fill of color.primary on a track
// of color.secondary-container, as Material 3's linear progress
// indicator, and as a Slider's track.
func (t *Theme) Progress() ProgressStyle {
	return ProgressStyle{Track: t.ProgressTrack, Radius: t.ProgressRadius, Fill: t.Primary,
		Rest: t.SecondaryContainer, Share: t.ProgressShare, Cycle: t.ProgressCycle}
}

// ColourStyle is the look of a ColorPicker: the height of its swatch and
// its corner, and the gap between its label, its swatch and its parts,
// in dp; the swatch's edge and its width in dp, and the edge of a swatch
// whose value is no colour and its width. Its parts are Sliders and a
// TextField, with their own looks.
type ColourStyle struct {
	Swatch, Radius, Gap float64
	Edge, Error         color.NRGBA
	Width, ErrorWidth   float64
}

// Colour is the look of a ColorPicker (§4.1 of
// plans/base-catalog-and-themes.md): a swatch with the edge of a
// TextField (color.outline, border.edge), and the error edge of a field
// (color.error, control.field.error-edge) when the value is no colour.
func (t *Theme) Colour() ColourStyle {
	return ColourStyle{Swatch: t.ColourSwatch, Radius: t.ColourRadius, Gap: t.ColourGap,
		Edge: t.Outline, Width: t.Edge, Error: t.Error, ErrorWidth: t.FieldErrorEdge}
}

// FileStyle is the look of a FileChooser: the most height that it takes,
// in dp, so that a long directory scrolls in its List. Its parts are a
// Text, a List of rows, a TextField and a Button, with their own looks.
type FileStyle struct {
	Height float64
}

// File is the look of a FileChooser (§4.1 of
// plans/base-catalog-and-themes.md).
func (t *Theme) File() FileStyle {
	return FileStyle{Height: t.FileHeight}
}
