package theme

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/gui/bell"
	"github.com/danielbodart/mosey/internal/screen"
)

// FileName is the theme file in the user's config directory, under
// mosey/ (ui.md §7.2).
const FileName = "theme.json"

// Path is the theme file's path, from userenv.Dirs.Config, or "" when
// there is no config directory. Only main reads the environment, so the
// caller passes the directory down (AGENTS.md, internal/userenv).
func Path(configDir string) string {
	if configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "mosey", FileName)
}

// Theme is one checked theme, each token that moseygui draws with
// resolved to its value. It is never changed in place: a new file gives
// a new Theme, so a window's frame can hold one while the watch reads
// the next.
type Theme struct {
	// The terminal's colours (G6, G7).
	Foreground, Background, Cursor, Selection, Match color.NRGBA
	// Palette is the 256 colours of the indexed palette: the theme's 16
	// ANSI colours, then xterm's 6x6x6 cube and its grey ramp, which a
	// theme does not change.
	Palette [256]color.NRGBA
	// The surfaces' colours, by Material Design 3's names (ui.md §7.2).
	// Focus is the colour of the focus ring and of a selected row's tint.
	Surface, SurfaceContainer, SurfaceContainerHigh, OnSurface, OnSurfaceVariant color.NRGBA
	Primary, OnPrimary, SecondaryContainer, OnSecondaryContainer                 color.NRGBA
	Focus, Outline, OutlineVariant                                               color.NRGBA
	// The sizes, in dp: Pad is the space around each Text and Button,
	// Gap the space between the surfaces of one place, RowHeight a row's
	// least height, the radii the corners of a window, a row, a button
	// and a chip, Ring the width of the focus ring and Edge the width of
	// the hairline edge.
	Pad, Gap, RowHeight                               float64
	WindowRadius, RowRadius, ButtonRadius, ChipRadius float64
	Ring, Edge                                        float64
	// The text of each variant of Text (ui.md §7).
	Body, Caption, Title TextStyle
	// The font families: the UI's (surfaces, frames and the title bar)
	// and the terminal's, each one name or "system-ui" (Font).
	UIFamily, TerminalFamily string
	// LineHeight is a line's height as a multiple of the text's size:
	// the side of a TextField's eye.
	LineHeight float64

	// The effects and the states (B15). GlowSteps rings of the focus
	// colour, the first at GlowAlpha, fade out round the surface with
	// the focus. ButtonHover is how far a filled Button goes toward
	// white under the pointer. SelectedAlpha and HoverAlpha are the
	// strength of the focus colour in the tint of a selected row and of
	// a row under the pointer (Tint, HoverTint).
	GlowSteps, GlowAlpha      float64
	ButtonHover               float64
	SelectedAlpha, HoverAlpha float64
	// DisabledAlpha is the strength of a disabled Button: one whose
	// checks fail (ui.md §7, internal/gui/checks).
	DisabledAlpha float64
	// The space round the label of a chip, a row, a Button and a
	// TextField, as multiples of Pad, so that a file that changes
	// spacing.pad changes them all.
	ChipPad, RowPad, ButtonPad, FieldPad Padding
	// A Card's corner and shape, and the space round its child, as a
	// multiple of Pad; a Divider's line width (Card, Divider).
	CardRadius       float64
	CardShape        string
	CardPad          Padding
	DividerThickness float64
	// The marks of a Text's Markdown (B12): the weight of a bold run,
	// and an inline code run's fill, its corner and the space at its
	// sides, as a multiple of Pad (Code).
	StrongWeight int
	CodeFill     color.NRGBA
	CodeRadius   float64
	CodePad      Padding
	// The icons: the set that draws an Icon's name, from the registry of
	// internal/gui/icons, and the side of an Icon's square (B11, §4.4 of
	// plans/base-catalog-and-themes.md).
	IconSet  string
	IconSize float64
	// The box of an Image of each variant (B2, ui.md §7.2), as A2UI's
	// guide suggests: the side of the square of icon, avatar,
	// smallFeature and mediumFeature, the most height of largeFeature,
	// and the height of header. largeFeature and header take the width
	// of their place.
	ImageIcon, ImageAvatar, ImageSmall, ImageMedium float64
	ImageLarge, ImageHeader                         float64
	// A CheckBox (CheckBox): its shape, a box or a switch
	// (control.checkbox.shape, §4.4 of plans/base-catalog-and-themes.md);
	// the box's side, corner and edge width; the switch's track and the
	// space between the track and its thumb; and the gap between the
	// control and its label, all in dp.
	CheckBoxShape                              string
	CheckBoxSize, CheckBoxRadius, CheckBoxEdge float64
	SwitchWidth, SwitchHeight, SwitchInset     float64
	CheckBoxGap                                float64
	// A Slider (Slider): the height of its track, the side of its round
	// thumb, and the least gap between its label and the value that it
	// shows at the end of the label's line, all in dp.
	SliderTrack, SliderThumb, SliderGap float64
	// A ChoicePicker (ChoicePicker): the look of each of A2UI's display
	// styles, as a closed enum (choice.list.shape, choice.chips.shape);
	// the side of a radio button's dot; the gap between two options; a
	// chip's height, the space at its sides and its corner, all in dp.
	// The surface chooses the style with displayStyle, as A2UI says; the
	// theme only styles it (§4.1 of plans/base-catalog-and-themes.md).
	ChoiceListShape, ChoiceChipsShape                 string
	RadioDot, ChoiceGap                               float64
	ChoiceChipHeight, ChoiceChipPad, ChoiceChipRadius float64
	// A Tabs (Tabs): the look of its strip, a closed enum (tabs.shape);
	// the strip's height, the space at each title's sides, the height
	// of the underline under the active title, the corner of a pill or
	// of the segments, and the gap between the strip and the active
	// tab's content, all in dp.
	TabsShape                                      string
	TabsHeight, TabsPad, TabsIndicator, TabsRadius float64
	TabsGap                                        float64
	// A Modal (Modal): the look of its dialog, a closed enum
	// (modal.shape); the scrim over its surface's panel and the dialog's
	// fill; the dialog's corner, the space inside its edge, the least
	// space between it and the panel's edge, its least and most width,
	// and the side of its close button, all in dp.
	ModalShape                                   string
	Scrim, ModalFill                             color.NRGBA
	ModalRadius, ModalPad, ModalMargin           float64
	ModalMinWidth, ModalMaxWidth, ModalCloseSize float64
	// A TextField's error (§4.1 of plans/base-catalog-and-themes.md): the
	// colour of the edge of a number field whose text is no number, and
	// the edge's width in dp.
	Error          color.NRGBA
	FieldErrorEdge float64
	// A longText TextField: the least number of lines that its box is
	// high, and the distance between two tab stops in its text, in
	// characters (CSS's tab-size). Both are whole numbers.
	FieldLongLines, FieldTabSize float64
	// A TextField's caret (B34 of plans/base-catalog-and-themes.md): its
	// width as a share of the text's line height, and the fill behind
	// its selected text.
	FieldCaret     float64
	FieldSelection color.NRGBA
	// FieldPlaceholder is the colour of the text in an empty TextField:
	// its placeholder, or its label when it has none (B36).
	FieldPlaceholder color.NRGBA
	// A DateTimeInput (Date): the side of a day's cell in its grid and
	// the gap between its field, the row of its month and the grid, in
	// dp, and the share of its alpha that a day out of the range keeps.
	DateCell, DateGap, DateDisabled float64
	// A ColorPicker (Colour): the height of its swatch and its corner,
	// and the gap between its label, its swatch and its parts, in dp.
	ColourSwatch, ColourRadius, ColourGap float64
	// A FileChooser (File): the most height that it takes, in dp.
	FileHeight float64
	// A List that has rows is never laid out shorter than its first
	// ListMinRows rows, or all of them when it has fewer (ui.md §7).
	ListMinRows float64
	// A ProgressBar (Progress): the height of its track and its corner,
	// in dp; the share of the track that an indeterminate fill takes;
	// and the time that the fill takes to slide once across it.
	ProgressTrack, ProgressRadius, ProgressShare float64
	ProgressCycle                                time.Duration

	// The title bar that moseygui draws itself, and its status mark
	// (B15).
	Bar    BarStyle
	Status StatusStyle
	// The terminal's right-click menu.
	Menu MenuStyle
	// The trust colours (B16) and the frame of a surface (ui.md §13).
	Trust TrustStyle
	Frame FrameStyle
	// SidePad is the margin left and right of the terminal's cells, in
	// dp. LineRatio is an underline's, a strike's and a line cursor's
	// thickness as a share of the cell's height, and CurlHeight a curly
	// underline's height above and below its middle, as a share of the
	// cell's height too. WrapShow is how long the search bar shows
	// "wrapped".
	SidePad, LineRatio, CurlHeight float64
	WrapShow                       time.Duration
}

// TrustStyle is the trust colours (trust.*, B16, ui.md §13): what the
// title bar and a surface's frame show for each kind of what has the
// keys (titlebar.Kind). Root, Container and Remote are accents: the bar
// colour is the accent at the OKLCH lightness Lightness and at Chroma of
// its chroma, as Console's dark mode makes it. Local is the bar colour
// as it is. The parser does not check that the four stay apart (B16):
// the theme is the user's own file, on the client.
type TrustStyle struct {
	Root, Container, Remote, Local color.NRGBA
	Lightness, Chroma              float64
}

// FrameStyle is the look of a surface's frame (frame.*, ui.md §13): the
// colours of its text, of a dimmed piece and of the panel that a frame
// without the focus mixes with, and how far it mixes; its text size in
// sp; the space round its text in dp; and its status dot: its diameter
// and the space after it in dp, and how far its colour goes from the
// trust colour toward Text.
type FrameStyle struct {
	Text, Dim, Panel color.NRGBA
	DimMix, TextSize float64
	PadX, PadY       float64
	DotSize, DotGap  float64
	DotMix           float64
}

// MenuStyle is the look of the terminal's right-click menu (menu.*): the
// colours of its edge, its shadow and a row under the pointer, the
// strength of a shortcut's colour against a label's, the edge's width in
// dp and the shadow's drop in edge widths, and its shape in cells: the
// margin round the rows and a row's height, as shares of a cell's
// height, and the least gap between a label and its shortcut, in cells.
type MenuStyle struct {
	Edge, Shadow, Hover     color.NRGBA
	ShortcutAlpha           float64
	EdgeWidth, ShadowOffset float64
	Pad, Row, Gap           float64
}

// BarStyle is the look of the title bar (bar.*): the colours of its two
// lines, their size in sp and their weights, the space above and below
// them in dp, how far a bell's flash takes the bar toward Text and for
// how long, and the window buttons.
type BarStyle struct {
	Text, Dim                   color.NRGBA
	TextSize                    float64
	TitleWeight, SubtitleWeight int
	Pad, BellFlash              float64
	BellTime                    time.Duration
	Button                      BarButtonStyle
}

// BarButtonStyle is the look of the window buttons (bar.button.*): the
// side of a button's square, which takes its clicks, the diameter of the
// circle in it, the space between two squares and between the window's
// edge and the outer one, and the width of an icon's line, in dp; the
// strength of white over the bar's colour in the circle at rest, under
// the pointer and pressed; and the shape.
type BarButtonStyle struct {
	Box, Circle, Gap, Inset, Stroke float64
	Fill, Hover, Press              float64
	Shape                           string
}

// StatusStyle is the look of the program status mark (status.*): its
// diameter and the space after it, and its line width, in dp; the
// colours of done and of an error or a block, and of the "!" and the
// "×" on them; how far a spinner's oldest spoke fades; the strength of
// white in a progress ring's track; and the spinner's spokes, which are
// also its steps, and the time of one turn.
type StatusStyle struct {
	Size, Gap, Stroke  float64
	OK, Error, Glyph   color.NRGBA
	SpinnerFade, Track float64
	SpinnerSteps       float64
	SpinnerTurn        time.Duration
}

// barButtonShapes are the shapes of bar.button.shape: only the circle,
// libadwaita's, which is the one that moseygui draws. A native look adds
// its own with its drawing (plans/base-catalog-and-themes.md §4.4).
var barButtonShapes = []string{"circle"}

// cardShapes are the shapes of card.shape: a fill, or an edge with no
// fill (§4.1 of plans/base-catalog-and-themes.md).
var cardShapes = []string{"filled", "outlined"}

// checkBoxShapes are the shapes of control.checkbox.shape: a box with a
// check mark, or a switch with a track and a thumb (§4.1 and §4.4 of
// plans/base-catalog-and-themes.md). A native look picks one; the
// built-in theme draws a box.
var checkBoxShapes = []string{"box", "switch"}

// choiceListShapes are the looks of a ChoicePicker whose displayStyle is
// checkbox (choice.list.shape): marks, a check box or a radio button
// beside each label, as A2UI's guide says. choiceChipsShapes are the
// looks of one whose displayStyle is chips (choice.chips.shape):
// outlined chips, filled when chosen. Each has one value in v1, so that
// a native look can add its own later without a new token (Dan: "one
// look in v1, never preclude native looks").
var (
	choiceListShapes  = []string{"marks"}
	choiceChipsShapes = []string{"outlined"}
)

// tabsShapes are the looks of a Tabs strip (tabs.shape): an underline
// under the active title, a pill round it, or segments in one outlined
// strip with the active one filled (§4.1 and §4.4 of
// plans/base-catalog-and-themes.md). A native look picks one; the
// built-in theme draws an underline, as A2UI's guide suggests ("colored
// bottom border").
var tabsShapes = []string{"underline", "pill", "segmented"}

// modalShapes are the looks of a Modal (modal.shape): a dialog in the
// centre of its surface's panel, as A2UI's guide says for a desktop
// ("a centered popup ... with a dimmed backdrop"). A native look adds
// its own, such as the bottom sheet that the guide gives for a phone, to
// this list and to moseygui; the scrim stays clipped to the panel either
// way (B6).
var modalShapes = []string{"dialog"}

// iconSets are the names that icon.set takes: the sets of the registry
// in internal/gui/icons, which a test holds this list to. v1 has one
// (B11); a native look adds its set to both.
var iconSets = []string{"material-symbols"}

// Padding is the space at each side (X) and above and below (Y), as a
// multiple of Theme.Pad.
type Padding struct{ X, Y float64 }

// TextStyle is the size, in sp, and the weight, from 1 to 1000 as in
// CSS, of a variant of text.
type TextStyle struct {
	Size   float64
	Weight int
}

// known is each token that moseygui draws with, its type, and where it
// goes in a Theme. A file can hold other tokens, for its references, but
// it cannot give one of these another type. A Number token has its own
// range, and a Shape token its own closed set of names, which build
// holds the resolved value to (knownToken.admit).
var known = func() []knownToken {
	k := []knownToken{
		col("terminal.foreground", func(t *Theme) *color.NRGBA { return &t.Foreground }),
		col("terminal.background", func(t *Theme) *color.NRGBA { return &t.Background }),
		col("terminal.cursor", func(t *Theme) *color.NRGBA { return &t.Cursor }),
		col("terminal.selection", func(t *Theme) *color.NRGBA { return &t.Selection }),
		col("terminal.match", func(t *Theme) *color.NRGBA { return &t.Match }),
		col("color.surface", func(t *Theme) *color.NRGBA { return &t.Surface }),
		col("color.surface-container", func(t *Theme) *color.NRGBA { return &t.SurfaceContainer }),
		col("color.surface-container-high", func(t *Theme) *color.NRGBA { return &t.SurfaceContainerHigh }),
		col("color.on-surface", func(t *Theme) *color.NRGBA { return &t.OnSurface }),
		col("color.on-surface-variant", func(t *Theme) *color.NRGBA { return &t.OnSurfaceVariant }),
		col("color.primary", func(t *Theme) *color.NRGBA { return &t.Primary }),
		col("color.on-primary", func(t *Theme) *color.NRGBA { return &t.OnPrimary }),
		col("color.secondary-container", func(t *Theme) *color.NRGBA { return &t.SecondaryContainer }),
		col("color.on-secondary-container", func(t *Theme) *color.NRGBA { return &t.OnSecondaryContainer }),
		col("color.focus", func(t *Theme) *color.NRGBA { return &t.Focus }),
		col("color.outline", func(t *Theme) *color.NRGBA { return &t.Outline }),
		col("color.outline-variant", func(t *Theme) *color.NRGBA { return &t.OutlineVariant }),
		dim("spacing.pad", func(t *Theme) *float64 { return &t.Pad }),
		dim("spacing.gap", func(t *Theme) *float64 { return &t.Gap }),
		dim("size.row", func(t *Theme) *float64 { return &t.RowHeight }),
		dim("radius.window", func(t *Theme) *float64 { return &t.WindowRadius }),
		dim("radius.row", func(t *Theme) *float64 { return &t.RowRadius }),
		dim("radius.button", func(t *Theme) *float64 { return &t.ButtonRadius }),
		dim("radius.chip", func(t *Theme) *float64 { return &t.ChipRadius }),
		dim("border.focus", func(t *Theme) *float64 { return &t.Ring }),
		dim("border.edge", func(t *Theme) *float64 { return &t.Edge }),
		dim("typography.body.size", func(t *Theme) *float64 { return &t.Body.Size }),
		wgt("typography.body.weight", func(t *Theme) *int { return &t.Body.Weight }),
		dim("typography.caption.size", func(t *Theme) *float64 { return &t.Caption.Size }),
		wgt("typography.caption.weight", func(t *Theme) *int { return &t.Caption.Weight }),
		dim("typography.title.size", func(t *Theme) *float64 { return &t.Title.Size }),
		wgt("typography.title.weight", func(t *Theme) *int { return &t.Title.Weight }),
		num("typography.line-height", 1, 4, func(t *Theme) *float64 { return &t.LineHeight }),
		family("font.ui.family", func(t *Theme) *string { return &t.UIFamily }),
		family("font.terminal.family", func(t *Theme) *string { return &t.TerminalFamily }),
		whole("effect.glow.steps", 1, 32, func(t *Theme) *float64 { return &t.GlowSteps }),
		num("effect.glow.alpha", 0, 1, func(t *Theme) *float64 { return &t.GlowAlpha }),
		num("state.button.hover", 0, 1, func(t *Theme) *float64 { return &t.ButtonHover }),
		num("state.selected.alpha", 0, 1, func(t *Theme) *float64 { return &t.SelectedAlpha }),
		num("state.hover.alpha", 0, 1, func(t *Theme) *float64 { return &t.HoverAlpha }),
		num("state.disabled.alpha", 0, 1, func(t *Theme) *float64 { return &t.DisabledAlpha }),
		dim("radius.card", func(t *Theme) *float64 { return &t.CardRadius }),
		shape("card.shape", cardShapes, func(t *Theme) *string { return &t.CardShape }),
		dim("divider.thickness", func(t *Theme) *float64 { return &t.DividerThickness }),
		wgt("typography.strong.weight", func(t *Theme) *int { return &t.StrongWeight }),
		col("code.fill", func(t *Theme) *color.NRGBA { return &t.CodeFill }),
		dim("radius.code", func(t *Theme) *float64 { return &t.CodeRadius }),
		shape("icon.set", iconSets, func(t *Theme) *string { return &t.IconSet }),
		dim("icon.size", func(t *Theme) *float64 { return &t.IconSize }),
		dim("image.icon.size", func(t *Theme) *float64 { return &t.ImageIcon }),
		dim("image.avatar.size", func(t *Theme) *float64 { return &t.ImageAvatar }),
		dim("image.small.size", func(t *Theme) *float64 { return &t.ImageSmall }),
		dim("image.medium.size", func(t *Theme) *float64 { return &t.ImageMedium }),
		dim("image.large.height", func(t *Theme) *float64 { return &t.ImageLarge }),
		dim("image.header.height", func(t *Theme) *float64 { return &t.ImageHeader }),
		shape("control.checkbox.shape", checkBoxShapes, func(t *Theme) *string { return &t.CheckBoxShape }),
		dim("control.checkbox.size", func(t *Theme) *float64 { return &t.CheckBoxSize }),
		dim("radius.checkbox", func(t *Theme) *float64 { return &t.CheckBoxRadius }),
		dim("control.checkbox.edge", func(t *Theme) *float64 { return &t.CheckBoxEdge }),
		dim("control.switch.width", func(t *Theme) *float64 { return &t.SwitchWidth }),
		dim("control.switch.height", func(t *Theme) *float64 { return &t.SwitchHeight }),
		dim("control.switch.inset", func(t *Theme) *float64 { return &t.SwitchInset }),
		dim("control.checkbox.gap", func(t *Theme) *float64 { return &t.CheckBoxGap }),
		dim("control.slider.track", func(t *Theme) *float64 { return &t.SliderTrack }),
		dim("control.slider.thumb", func(t *Theme) *float64 { return &t.SliderThumb }),
		dim("control.slider.gap", func(t *Theme) *float64 { return &t.SliderGap }),
		shape("choice.list.shape", choiceListShapes, func(t *Theme) *string { return &t.ChoiceListShape }),
		shape("choice.chips.shape", choiceChipsShapes, func(t *Theme) *string { return &t.ChoiceChipsShape }),
		dim("choice.radio.dot", func(t *Theme) *float64 { return &t.RadioDot }),
		dim("choice.gap", func(t *Theme) *float64 { return &t.ChoiceGap }),
		dim("choice.chip.height", func(t *Theme) *float64 { return &t.ChoiceChipHeight }),
		dim("choice.chip.padding", func(t *Theme) *float64 { return &t.ChoiceChipPad }),
		dim("radius.choice-chip", func(t *Theme) *float64 { return &t.ChoiceChipRadius }),
		shape("tabs.shape", tabsShapes, func(t *Theme) *string { return &t.TabsShape }),
		dim("tabs.height", func(t *Theme) *float64 { return &t.TabsHeight }),
		dim("tabs.padding", func(t *Theme) *float64 { return &t.TabsPad }),
		dim("tabs.indicator", func(t *Theme) *float64 { return &t.TabsIndicator }),
		dim("radius.tabs", func(t *Theme) *float64 { return &t.TabsRadius }),
		dim("tabs.gap", func(t *Theme) *float64 { return &t.TabsGap }),
		shape("modal.shape", modalShapes, func(t *Theme) *string { return &t.ModalShape }),
		col("color.scrim", func(t *Theme) *color.NRGBA { return &t.Scrim }),
		col("modal.fill", func(t *Theme) *color.NRGBA { return &t.ModalFill }),
		dim("radius.modal", func(t *Theme) *float64 { return &t.ModalRadius }),
		dim("modal.padding", func(t *Theme) *float64 { return &t.ModalPad }),
		dim("modal.margin", func(t *Theme) *float64 { return &t.ModalMargin }),
		dim("modal.min-width", func(t *Theme) *float64 { return &t.ModalMinWidth }),
		dim("modal.max-width", func(t *Theme) *float64 { return &t.ModalMaxWidth }),
		dim("modal.close.size", func(t *Theme) *float64 { return &t.ModalCloseSize }),
		col("color.error", func(t *Theme) *color.NRGBA { return &t.Error }),
		dim("control.field.error-edge", func(t *Theme) *float64 { return &t.FieldErrorEdge }),
		whole("control.field.long.lines", 1, 20, func(t *Theme) *float64 { return &t.FieldLongLines }),
		whole("control.field.tab-size", 1, 16, func(t *Theme) *float64 { return &t.FieldTabSize }),
		num("control.field.caret", 0, 0.5, func(t *Theme) *float64 { return &t.FieldCaret }),
		col("control.field.selection", func(t *Theme) *color.NRGBA { return &t.FieldSelection }),
		col("control.field.placeholder", func(t *Theme) *color.NRGBA { return &t.FieldPlaceholder }),
		dim("control.date.cell", func(t *Theme) *float64 { return &t.DateCell }),
		dim("control.date.gap", func(t *Theme) *float64 { return &t.DateGap }),
		num("control.date.disabled", 0, 1, func(t *Theme) *float64 { return &t.DateDisabled }),
		dim("control.colour.swatch", func(t *Theme) *float64 { return &t.ColourSwatch }),
		dim("radius.swatch", func(t *Theme) *float64 { return &t.ColourRadius }),
		dim("control.colour.gap", func(t *Theme) *float64 { return &t.ColourGap }),
		dim("control.file.height", func(t *Theme) *float64 { return &t.FileHeight }),
		whole("control.list.min-rows", 1, 16, func(t *Theme) *float64 { return &t.ListMinRows }),
		dim("control.progress.track", func(t *Theme) *float64 { return &t.ProgressTrack }),
		dim("radius.progress", func(t *Theme) *float64 { return &t.ProgressRadius }),
		// A share of 0 would draw no fill, so an indeterminate bar would
		// look like an empty determinate one.
		num("control.progress.share", 0.05, 1, func(t *Theme) *float64 { return &t.ProgressShare }),
		durIn("control.progress.cycle", 100*time.Millisecond, MaxDuration, func(t *Theme) *time.Duration { return &t.ProgressCycle }),
	}
	k = append(k,
		col("bar.text", func(t *Theme) *color.NRGBA { return &t.Bar.Text }),
		col("bar.text-dim", func(t *Theme) *color.NRGBA { return &t.Bar.Dim }),
		dim("bar.text-size", func(t *Theme) *float64 { return &t.Bar.TextSize }),
		wgt("bar.title-weight", func(t *Theme) *int { return &t.Bar.TitleWeight }),
		wgt("bar.subtitle-weight", func(t *Theme) *int { return &t.Bar.SubtitleWeight }),
		dim("bar.padding", func(t *Theme) *float64 { return &t.Bar.Pad }),
		num("bar.bell-flash", 0, 1, func(t *Theme) *float64 { return &t.Bar.BellFlash }),
		// A flash ends before the next one may start (bell.MinGap).
		durIn("bar.bell-time", 0, bell.MinGap-time.Millisecond, func(t *Theme) *time.Duration { return &t.Bar.BellTime }),
		dim("bar.button.box", func(t *Theme) *float64 { return &t.Bar.Button.Box }),
		dim("bar.button.circle", func(t *Theme) *float64 { return &t.Bar.Button.Circle }),
		dim("bar.button.gap", func(t *Theme) *float64 { return &t.Bar.Button.Gap }),
		dim("bar.button.inset", func(t *Theme) *float64 { return &t.Bar.Button.Inset }),
		dim("bar.button.stroke", func(t *Theme) *float64 { return &t.Bar.Button.Stroke }),
		num("bar.button.fill", 0, 1, func(t *Theme) *float64 { return &t.Bar.Button.Fill }),
		num("bar.button.hover", 0, 1, func(t *Theme) *float64 { return &t.Bar.Button.Hover }),
		num("bar.button.press", 0, 1, func(t *Theme) *float64 { return &t.Bar.Button.Press }),
		shape("bar.button.shape", barButtonShapes, func(t *Theme) *string { return &t.Bar.Button.Shape }),
		dim("status.size", func(t *Theme) *float64 { return &t.Status.Size }),
		dim("status.gap", func(t *Theme) *float64 { return &t.Status.Gap }),
		dim("status.stroke", func(t *Theme) *float64 { return &t.Status.Stroke }),
		col("status.ok", func(t *Theme) *color.NRGBA { return &t.Status.OK }),
		col("status.error", func(t *Theme) *color.NRGBA { return &t.Status.Error }),
		col("status.glyph", func(t *Theme) *color.NRGBA { return &t.Status.Glyph }),
		num("status.spinner-fade", 0, 1, func(t *Theme) *float64 { return &t.Status.SpinnerFade }),
		num("status.track", 0, 1, func(t *Theme) *float64 { return &t.Status.Track }),
		whole("status.spinner-steps", 2, 60, func(t *Theme) *float64 { return &t.Status.SpinnerSteps }),
		durIn("status.spinner-turn", 100*time.Millisecond, MaxDuration, func(t *Theme) *time.Duration { return &t.Status.SpinnerTurn }),
	)
	k = append(k,
		col("menu.edge", func(t *Theme) *color.NRGBA { return &t.Menu.Edge }),
		col("menu.shadow", func(t *Theme) *color.NRGBA { return &t.Menu.Shadow }),
		col("menu.hover", func(t *Theme) *color.NRGBA { return &t.Menu.Hover }),
		num("menu.shortcut-alpha", 0, 1, func(t *Theme) *float64 { return &t.Menu.ShortcutAlpha }),
		dim("menu.edge-width", func(t *Theme) *float64 { return &t.Menu.EdgeWidth }),
		num("menu.shadow-offset", 0, 16, func(t *Theme) *float64 { return &t.Menu.ShadowOffset }),
		num("menu.padding", 0, 4, func(t *Theme) *float64 { return &t.Menu.Pad }),
		num("menu.row-height", 1, 4, func(t *Theme) *float64 { return &t.Menu.Row }),
		whole("menu.gap", 0, 16, func(t *Theme) *float64 { return &t.Menu.Gap }),
		dim("terminal.side-pad", func(t *Theme) *float64 { return &t.SidePad }),
		num("terminal.line-ratio", 0, 0.5, func(t *Theme) *float64 { return &t.LineRatio }),
		num("terminal.curl-height", 0, 0.5, func(t *Theme) *float64 { return &t.CurlHeight }),
		dur("history.wrap-show", func(t *Theme) *time.Duration { return &t.WrapShow }),
	)
	k = append(k,
		col("trust.root", func(t *Theme) *color.NRGBA { return &t.Trust.Root }),
		col("trust.container", func(t *Theme) *color.NRGBA { return &t.Trust.Container }),
		col("trust.remote", func(t *Theme) *color.NRGBA { return &t.Trust.Remote }),
		col("trust.local", func(t *Theme) *color.NRGBA { return &t.Trust.Local }),
		num("trust.lightness", 0, 1, func(t *Theme) *float64 { return &t.Trust.Lightness }),
		num("trust.chroma", 0, 1, func(t *Theme) *float64 { return &t.Trust.Chroma }),
		col("frame.text", func(t *Theme) *color.NRGBA { return &t.Frame.Text }),
		col("frame.text-dim", func(t *Theme) *color.NRGBA { return &t.Frame.Dim }),
		col("frame.panel", func(t *Theme) *color.NRGBA { return &t.Frame.Panel }),
		num("frame.dim", 0, 1, func(t *Theme) *float64 { return &t.Frame.DimMix }),
		dim("frame.text-size", func(t *Theme) *float64 { return &t.Frame.TextSize }),
		dim("frame.padding.x", func(t *Theme) *float64 { return &t.Frame.PadX }),
		dim("frame.padding.y", func(t *Theme) *float64 { return &t.Frame.PadY }),
		dim("frame.dot.size", func(t *Theme) *float64 { return &t.Frame.DotSize }),
		dim("frame.dot.gap", func(t *Theme) *float64 { return &t.Frame.DotGap }),
		num("frame.dot.mix", 0, 1, func(t *Theme) *float64 { return &t.Frame.DotMix }),
	)
	k = append(k, padding("chip.padding", func(t *Theme) *Padding { return &t.ChipPad })...)
	k = append(k, padding("control.padding.row", func(t *Theme) *Padding { return &t.RowPad })...)
	k = append(k, padding("control.padding.button", func(t *Theme) *Padding { return &t.ButtonPad })...)
	k = append(k, padding("control.padding.field", func(t *Theme) *Padding { return &t.FieldPad })...)
	k = append(k, padding("card.padding", func(t *Theme) *Padding { return &t.CardPad })...)
	k = append(k, padding("code.padding", func(t *Theme) *Padding { return &t.CodePad })...)
	for i := range 16 {
		k = append(k, col(ansiPath(i), func(t *Theme) *color.NRGBA { return &t.Palette[i] }))
	}
	return k
}()

type knownToken struct {
	path string
	typ  Type
	set  func(*Theme, any)
	get  func(*Theme) any
	// lo and hi are a Number's range, and whole says that it is a whole
	// number, such as a count; dlo and dhi are a Duration's, when dhi is
	// not 0; shapes are a Shape's names.
	lo, hi   float64
	dlo, dhi time.Duration
	whole    bool
	shapes   []string
}

// admit refuses a value of the right type that is outside the token's
// range or set. The parser cannot hold a value to them, since it reads
// a file's tokens before it knows which token names which.
func (k knownToken) admit(v any) error {
	switch k.typ {
	case Number:
		if f := v.(float64); f < k.lo || f > k.hi {
			return refuse("%s is %g, not a number from %g to %g", k.path, f, k.lo, k.hi)
		} else if k.whole && f != math.Trunc(f) {
			return refuse("%s is %g, not a whole number", k.path, f)
		}
	case Duration:
		if d := v.(time.Duration); k.dhi != 0 && (d < k.dlo || d > k.dhi) {
			return refuse("%s is %v, not a duration from %v to %v", k.path, d, k.dlo, k.dhi)
		}
	case Shape:
		if s := v.(string); !slices.Contains(k.shapes, s) {
			return refuse("%s is %q, not one of %s", k.path, s, strings.Join(k.shapes, ", "))
		}
	}
	return nil
}

func col(p string, f func(*Theme) *color.NRGBA) knownToken {
	return knownToken{path: p, typ: Color, set: func(t *Theme, v any) { *f(t) = v.(color.NRGBA) }, get: func(t *Theme) any { return *f(t) }}
}

func dim(p string, f func(*Theme) *float64) knownToken {
	return knownToken{path: p, typ: Dimension, set: func(t *Theme, v any) { *f(t) = v.(float64) }, get: func(t *Theme) any { return *f(t) }}
}

func wgt(p string, f func(*Theme) *int) knownToken {
	return knownToken{path: p, typ: FontWeight, set: func(t *Theme, v any) { *f(t) = v.(int) }, get: func(t *Theme) any { return *f(t) }}
}

// num is a Number token in [lo, hi].
func num(p string, lo, hi float64, f func(*Theme) *float64) knownToken {
	return knownToken{path: p, typ: Number, lo: lo, hi: hi,
		set: func(t *Theme, v any) { *f(t) = v.(float64) }, get: func(t *Theme) any { return *f(t) }}
}

// whole is a Number token that is a whole number in [lo, hi]. It stays
// a float64 in the Theme, so that a file's value draws as itself (the
// fuzz target's invariant); the drawing turns it into an int.
func whole(p string, lo, hi float64, f func(*Theme) *float64) knownToken {
	k := num(p, lo, hi, f)
	k.whole = true
	return k
}

// padding is the two Number tokens p.x and p.y of a Padding, each a
// multiple of spacing.pad from 0 to 16.
func padding(p string, f func(*Theme) *Padding) []knownToken {
	return []knownToken{
		num(p+".x", 0, 16, func(t *Theme) *float64 { return &f(t).X }),
		num(p+".y", 0, 16, func(t *Theme) *float64 { return &f(t).Y }),
	}
}

func dur(p string, f func(*Theme) *time.Duration) knownToken {
	return knownToken{path: p, typ: Duration, set: func(t *Theme, v any) { *f(t) = v.(time.Duration) }, get: func(t *Theme) any { return *f(t) }}
}

// durIn is a Duration token in [lo, hi].
func durIn(p string, lo, hi time.Duration, f func(*Theme) *time.Duration) knownToken {
	k := dur(p, f)
	k.dlo, k.dhi = lo, hi
	return k
}

func family(p string, f func(*Theme) *string) knownToken {
	return knownToken{path: p, typ: FontFamily, set: func(t *Theme, v any) { *f(t) = v.(string) }, get: func(t *Theme) any { return *f(t) }}
}

// shape is a Shape token that takes one of names.
func shape(p string, names []string, f func(*Theme) *string) knownToken {
	return knownToken{path: p, typ: Shape, shapes: names,
		set: func(t *Theme, v any) { *f(t) = v.(string) }, get: func(t *Theme) any { return *f(t) }}
}

// builtinTheme is the built-in theme, resolved once.
var builtinTheme = func() *Theme {
	t, err := build(builtin())
	if err != nil {
		panic("the built-in theme is refused: " + err.Error())
	}
	return t
}()

// Builtin is the built-in theme: Dracula (G6) for the terminal, and
// direction B for the surfaces. The caller must not
// change it.
func Builtin() *Theme { return builtinTheme }

// Load reads the theme file under configDir (Path). With no config
// directory, or no file, the theme is the built-in one. A refused file
// gives an error and no theme: the caller keeps the theme that it shows,
// and shows the error (ui.md §7.2).
func Load(configDir string) (*Theme, error) {
	p := Path(configDir)
	if p == "" {
		return Builtin(), nil
	}
	// Only a regular file, opened with no wait, as layout.Load reads the
	// layout file: a FIFO in its place would stop every later read of
	// the watch.
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return Builtin(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the theme file: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading the theme file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("reading the theme file: %s is not a regular file", p)
	}
	t, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("reading the theme file %s: %w", p, err)
	}
	return t, nil
}

// Parse reads a theme file, puts its tokens over the built-in ones, and
// resolves each token (ui.md §7.2). A reference to a token that does not
// exist, a cycle of references, a path that is both a token and a group,
// and a token that moseygui draws with of another type are refused. It
// holds nothing between calls, so a refused file changes no state.
func Parse(r io.Reader) (*Theme, error) {
	file, err := ParseTokens(r)
	if err != nil {
		return nil, err
	}
	all := builtin()
	for p, t := range file {
		all[p] = t
	}
	return build(all)
}

// build resolves all and makes the Theme of its known tokens.
func build(all Tokens) (*Theme, error) {
	// A path that is a token and also a group, such as a file's
	// spacing.pad.x over the built-in spacing.pad: the format has no
	// token with children. Sorted, so that the error names one path
	// whatever the map's order.
	paths := slices.Sorted(func(yield func(string) bool) {
		for p := range all {
			if !yield(p) {
				return
			}
		}
	})
	for _, p := range paths {
		for i := range len(p) {
			if p[i] == '.' {
				if _, ok := all[p[:i]]; ok {
					return nil, refuse("%s is a token, and %s is in it", p[:i], p)
				}
			}
		}
	}
	memo := map[string]Token{}
	for _, p := range paths {
		if _, err := resolve(all, p, memo); err != nil {
			return nil, err
		}
	}
	t := &Theme{}
	for _, k := range known {
		v := memo[k.path]
		if v.Type != k.typ {
			return nil, refuse("%s is a %v, not a %v", k.path, v.Type, k.typ)
		}
		if err := k.admit(v.Value); err != nil {
			return nil, err
		}
		k.set(t, v.Value)
	}
	cube(&t.Palette)
	return t, nil
}

// resolve is p's value: its own, or the one of the token that its
// reference names, to the end of the chain. A token with a type and a
// reference must name a token of that type. memo holds each token
// already resolved, so the work is linear in the tokens.
func resolve(all Tokens, p string, memo map[string]Token) (Token, error) {
	if v, ok := memo[p]; ok {
		return v, nil
	}
	var chain []string
	cur := p
	var v Token
	for {
		if m, ok := memo[cur]; ok {
			v = m
			break
		}
		if slices.Contains(chain, cur) {
			return Token{}, refuse("a cycle of references: %s", strings.Join(append(chain, cur), " -> "))
		}
		t, ok := all[cur]
		if !ok {
			return Token{}, refuse("%s names %s, which is not a token", chain[len(chain)-1], cur)
		}
		chain = append(chain, cur)
		if t.Ref == "" {
			v = t
			break
		}
		cur = t.Ref
	}
	for _, c := range chain {
		if want := all[c].Type; want != NoType && want != v.Type {
			return Token{}, refuse("%s is a %v, and names a %v", c, want, v.Type)
		}
		memo[c] = v
	}
	return v, nil
}

// cube sets the colours past the 16 of the theme: xterm's 6x6x6 cube and
// its grey ramp.
func cube(p *[256]color.NRGBA) {
	// xterm's cube levels: 0, then 95 to 255 in steps of 40.
	level := func(i int) uint8 {
		if i == 0 {
			return 0
		}
		return uint8(55 + 40*i)
	}
	for i := range 216 {
		p[16+i] = color.NRGBA{R: level(i / 36), G: level(i / 6 % 6), B: level(i % 6), A: 0xff}
	}
	// xterm's grey ramp: 8 to 238 in steps of 10.
	for i := range 24 {
		v := uint8(8 + 10*i)
		p[232+i] = color.NRGBA{R: v, G: v, B: v, A: 0xff}
	}
}

// AppendJSON appends t as a theme file: each token that moseygui draws
// with, as a value with its type. Parse reads it back to t.
func (t *Theme) AppendJSON(b []byte) []byte {
	root := map[string]any{}
	for _, k := range known {
		names := strings.Split(k.path, ".")
		g := root
		for _, n := range names[:len(names)-1] {
			next, ok := g[n].(map[string]any)
			if !ok {
				next = map[string]any{}
				g[n] = next
			}
			g = next
		}
		g[names[len(names)-1]] = map[string]any{"$type": k.typ.String(), "$value": jsonValue(k.typ, k.get(t))}
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic("encoding a theme: " + err.Error())
	}
	return append(append(b, out...), '\n')
}

// jsonValue is v, a value of type typ, as AppendJSON writes it: a form
// that readValue reads back to v.
func jsonValue(typ Type, v any) any {
	switch typ {
	case Color:
		x := v.(color.NRGBA)
		return fmt.Sprintf("#%02x%02x%02x%02x", x.R, x.G, x.B, x.A)
	case Dimension:
		return map[string]any{"value": v.(float64), "unit": "px"}
	case Duration:
		// In ms: a duration is at most MaxDuration, so the float holds
		// it to well under a nanosecond, and readDuration rounds back
		// to the same one.
		return map[string]any{"value": float64(v.(time.Duration)) / float64(time.Millisecond), "unit": "ms"}
	}
	// A weight, a number, a family and a shape are JSON scalars.
	return v
}

// Resolve is the colour a pixel gets for c, with def for DefaultColor.
func (t *Theme) Resolve(c screen.Color, def color.NRGBA) color.NRGBA {
	if i, ok := c.IsPalette(); ok {
		return t.Palette[i]
	}
	if r, g, b, ok := c.IsRGB(); ok {
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}
	}
	return def
}

// Reported is the theme as screen colours: the foreground, the
// background, the 16 ANSI colours and the cursor, as the client reports
// them to the server (G7), so that a program's OSC 10, 11, 4 and 12
// queries get what the window draws [D: Dan, 2026-12-13].
func (t *Theme) Reported() screen.Colors {
	c := screen.Colors{Foreground: toScreen(t.Foreground), Background: toScreen(t.Background), Cursor: toScreen(t.Cursor)}
	for i := range c.Palette {
		c.Palette[i] = toScreen(t.Palette[i])
	}
	return c
}

func toScreen(c color.NRGBA) screen.Color { return screen.RGB(c.R, c.G, c.B) }
