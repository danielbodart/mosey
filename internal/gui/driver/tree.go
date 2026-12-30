package driver

import "github.com/danielbodart/mosey/internal/screen"

// The view tree (docs/spec/driver.md §5): what each moseygui window
// shows, as the last frame drew it. It holds what a user sees and no
// more: an obscured TextField's value is its dots. The same data is
// what an AT-SPI bridge needs later (each component's kind is its role,
// and Accessibility holds A2UI's accessibility attributes), so the tree
// is built once, for both.

// Tree is every window of the process.
type Tree struct {
	Windows []Window `json:"windows"`
}

// Window is one native window.
type Window struct {
	// Name is MainWindow, or the seq of the surface that has the window.
	Name string `json:"name"`
	// Kind is "session" for the session's window, "surface" for a
	// surface's own window.
	Kind string `json:"kind"`
	// Title is the title that the window gives the compositor.
	Title string `json:"title,omitempty"`
	// Focused is the compositor's keyboard focus.
	Focused bool `json:"focused"`
	// Focus is the seq of the surface that has the keys inside the
	// window, or 0: the terminal in a session's window.
	Focus uint64 `json:"focus"`
	Size  Size   `json:"size"`
	// Stale says that the window drew no frame when asked, for example
	// while it is minimised: the rest is its last frame.
	Stale bool `json:"stale,omitempty"`
	// Bar is the title bar that moseygui draws: the terminal's frame.
	Bar *Bar `json:"bar,omitempty"`
	// Terminal is the session's terminal, in a session's window.
	Terminal *Terminal `json:"terminal,omitempty"`
	// Layout is the components of the local layout, surface 0.
	Layout []Component `json:"layout,omitempty"`
	// Surfaces are the surfaces that the window shows, in the order
	// that it drew them.
	Surfaces []Surface `json:"surfaces,omitempty"`
}

// Size is a size in pixels.
type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

// Rect is a rectangle in the window's pixels, from its top left.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Contains says whether the point (x, y) is in r.
func (r Rect) Contains(x, y float64) bool {
	return x >= float64(r.X) && y >= float64(r.Y) && x < float64(r.X+r.W) && y < float64(r.Y+r.H)
}

// Bar is the title bar: the terminal's trusted frame (ui.md §13). Its
// facts are typed, from the same function as a surface's frame
// (frame.TerminalFacts), so a reader such as AT-SPI never parses the
// drawn text [D: Dan, 2026-12-28].
type Bar struct {
	// Hops is the chain: the hops that the client measured, then the
	// claims, each with its name, role and claim flag.
	Hops []Hop `json:"hops"`
	// RootClaim says that a nested client claims root and the chain has
	// no claim to put the role on.
	RootClaim bool `json:"rootClaim,omitempty"`
	// Kind and Colour are the trust colour's kind and colour.
	Kind   string `json:"kind"`
	Colour string `json:"colour"`
	// App is the program status app, cleaned as the bar shows it, or "".
	App string `json:"app,omitempty"`
	// Title is the program's title (OSC 2), cleaned as the bar shows it.
	Title string `json:"title"`
	// Dir is the directory that the bar shows, or "".
	Dir string `json:"dir,omitempty"`
	// Line and Subtitle are the two lines as the bar draws them, before
	// they are cut to fit.
	Line     string `json:"line"`
	Subtitle string `json:"subtitle"`
	// Mark is the program status mark, if the bar shows one.
	Mark string `json:"mark,omitempty"`
	// Focus says that the terminal has the keys: the bar draws at full
	// strength.
	Focus  bool `json:"focus"`
	Height int  `json:"height"`
	// Buttons are the window buttons: minimize, maximize and close, as
	// the desktop's layout places them.
	Buttons []Component `json:"buttons,omitempty"`
}

// Terminal is the session's terminal in a window.
type Terminal struct {
	Rect Rect `json:"rect"`
	Cols int  `json:"cols"`
	Rows int  `json:"rows"`
	// Cell is one cell's size: its width is a fraction of a pixel.
	Cell struct {
		W float32 `json:"w"`
		H int     `json:"h"`
	} `json:"cell"`
	// Side is the margin left and right of the cells, in pixels.
	Side int `json:"side"`
	// Scrolled is how many rows the view is above the bottom.
	Scrolled int `json:"scrolled,omitempty"`
	// Screen is the rows that the frame drew, for the AT-SPI bridge's
	// Text interface (accessibility.md §4). It is not in the tree's
	// JSON: the driver's screen op gives the terminal's text.
	Screen *TerminalScreen `json:"-"`
}

// TerminalScreen is the terminal's rows as a frame drew them: the
// history's rows when the view is scrolled back, the screen's rows,
// local-echo predictions included [D: Dan, 2026-12-28], and the white
// bar over the top row when it shows.
type TerminalScreen struct {
	// Rows are the cells of each row, top first. They are shared with
	// the screen state and the history, which never write them again.
	Rows [][]screen.Cell
	// CursorX and CursorY are the cursor's cell in Rows. A CursorY
	// outside Rows says that the cursor is not in the view.
	CursorX, CursorY int
	// Top is the number of Rows[0] in the scrollback. It grows by one
	// for each line that scrolls off the top, so a reader of two
	// screens knows how far the text moved up.
	Top uint64
	// Wraps is how each row ends: row y's is Wraps[y], and a hard end
	// past the slice's end. A soft-wrapped row carries on in the next
	// one, so the text has no line feed between them
	// (accessibility.md §4.1).
	Wraps []screen.Wrap
}

// Surface is one surface that a window shows.
type Surface struct {
	// ID is the surface's seq: the number that names it to the driver.
	ID    uint64 `json:"id"`
	Group string `json:"group,omitempty"`
	// Place is the layout's place, or "window" for a window of its own.
	Place string `json:"place"`
	Rect  *Rect  `json:"rect,omitempty"`
	// Focus says that the surface has the keys.
	Focus bool  `json:"focus"`
	Frame Frame `json:"frame"`
	// Root is the surface's tree from its root, or nil when it has none
	// or is unreadable.
	Root *Component `json:"root,omitempty"`
}

// Frame is a surface's frame: the trust facts that moseygui draws round
// it (ui.md §8, §13). The owner cannot change them.
type Frame struct {
	Hops []Hop `json:"hops"`
	// Unknown says that the chain stopped at a hop that this build
	// cannot read.
	Unknown    bool   `json:"unknown,omitempty"`
	Label      string `json:"label,omitempty"`
	Kind       string `json:"kind"`
	Colour     string `json:"colour"`
	Off        bool   `json:"off,omitempty"`
	Unreadable bool   `json:"unreadable,omitempty"`
	// Spoken is what a screen reader says for the frame.
	Spoken string `json:"spoken"`
}

// Hop is one hop of a frame's chain.
type Hop struct {
	Name string `json:"name"`
	// Role is the hop's role: "host", "root" or "container".
	Role string `json:"role,omitempty"`
	// Claim says that the hop is a claim, not a hop that the client or
	// the server measured: it draws dimmed.
	Claim bool `json:"claim,omitempty"`
}

// Component is one node of a surface's tree, or a window button.
type Component struct {
	// ID is the component's id in its surface. A template gives each
	// row's node the same id; Node tells them apart.
	ID string `json:"id"`
	// Node is the node's key: it stays while the node keeps its place.
	Node uint64 `json:"node"`
	// Kind is the component's type in catalog v1 (Text, Button,
	// TextField, Row, Column, List, Image, Icon, Card, Divider,
	// CheckBox, Slider, ChoicePicker, Tabs, Modal, DateTimeInput,
	// ColorPicker, ProgressBar, FileChooser), or WindowButton.
	Kind    string `json:"kind"`
	Variant string `json:"variant,omitempty"`
	// Axis is a Divider's axis or a List's direction: "horizontal" or
	// "vertical".
	Axis string `json:"axis,omitempty"`
	// Icon is the icon that an Icon or a TextField's eye draws: its name,
	// or "svgPath" for an Icon that draws its own path. An Icon whose
	// bound value is neither has none, and draws nothing.
	Icon string `json:"icon,omitempty"`
	// Image is an Image's picture: its type and its size in pixels from
	// its header. Fit is how it fits its box. Its Text is its
	// description.
	Image *Picture `json:"image,omitempty"`
	Fit   string   `json:"fit,omitempty"`
	// Align is a Row's, a Column's or a List's alignment across (B32):
	// "stretch", "start", "center" or "end".
	Align string `json:"align,omitempty"`
	// Text is a Text's text, a TextField's or a CheckBox's label, or a
	// Button's label: the text of its children. A Text's is its plain
	// text, without the marks of its Markdown.
	Text string `json:"text,omitempty"`
	// Runs is a Text's text in runs of one style each, when it has a
	// mark (B12): bold, italic or code. A Text with no mark has none, so
	// its Text says all.
	Runs []Run `json:"runs,omitempty"`
	// Value is a TextField's value as the window shows it: an obscured
	// one's is a dot for each character, also while its eye shows the
	// text (docs/spec/driver.md §6), and a number field's is the text
	// that the user typed, also while it is no number. Invalid says that
	// a number field's text is no number: it has the error edge, and the
	// field does not write it (ui.md §7). A ColorPicker's Value is its
	// value as it is, and Invalid says that it is no "#rrggbb": its
	// swatch has the error edge. Its Children are its parts: a Slider
	// each for L, C and h, and the TextField of its hex, whose Invalid
	// says that its text is no colour, which it does not write. Invalid
	// is also true for a component with a failed check of severity
	// error (Checks).
	Value   string `json:"value,omitempty"`
	Invalid bool   `json:"invalid,omitempty"`
	// Placeholder is a TextField's placeholder: the text that its empty
	// field shows, or "" for none (B36). With one, its label shows above
	// the field.
	Placeholder string `json:"placeholder,omitempty"`
	// Checks are the failed checks of the component's @checks, in the
	// surface's order (ui.md §7, "A check"): what each says, as an
	// input shows it under itself, and its severity.
	Checks []Check `json:"checks,omitempty"`
	// Caret is a TextField's caret, as a character offset into its
	// Value, and Selection its selection, when it has one (B34). An
	// obscured field has them too: they count its dots.
	Caret     *int  `json:"caret,omitempty"`
	Selection *Span `json:"selection,omitempty"`
	// Checked is a CheckBox's state, or whether the file of a
	// FileChooser's row is chosen, and absent for every other kind.
	Checked *bool `json:"checked,omitempty"`
	// Slider is a Slider's value and range, and absent for every other
	// kind.
	Slider *Range `json:"slider,omitempty"`
	// Progress is a determinate ProgressBar's value, held to 0 to 1, and
	// absent for an indeterminate one, which has no value, and for every
	// other kind. Its Variant says which it is.
	Progress *float64 `json:"progress,omitempty"`
	// Choices are a ChoicePicker's options, each with its rect when it
	// showed, and Filter the text of its filter. Its Variant is its
	// variant and Style its displayStyle. A FileChooser's Choices are
	// its entries, each with its path and whether it is chosen, with no
	// rect: its rows are its List's children. Its Text is its directory,
	// its Variant its mode, and Multiple says that the user chooses any
	// number of files. Other kinds have none.
	Choices  []Choice `json:"choices,omitempty"`
	Filter   string   `json:"filter,omitempty"`
	Style    string   `json:"style,omitempty"`
	Multiple bool     `json:"multiple,omitempty"`
	// Date is a DateTimeInput's field and grid, and absent for every
	// other kind. Its Value is the text that its field shows, and
	// Invalid says that the field does not write it: a draft in part, a
	// day that its month does not have, a value out of the range, or a
	// value from the owner that is no date (ui.md §7).
	Date *DateField `json:"date,omitempty"`
	// Tabs are a Tabs's tabs, each with its title, whether it is the
	// active one, and its rect when it showed. Its Children are the
	// child of each tab, in the same order: only the active one's shows.
	// Other kinds have none.
	Tabs []Tab `json:"tabs,omitempty"`
	// Open says whether a Modal is open, and is absent for every other
	// kind. A Modal's Rect is its trigger's, and its Children are its
	// trigger and then its content, which shows only while it is open.
	// Dialog is where the last frame drew the open dialog, and Close its
	// close button; a closed Modal has neither.
	Open   *bool `json:"open,omitempty"`
	Dialog *Rect `json:"dialog,omitempty"`
	Close  *Rect `json:"close,omitempty"`
	// Obscured says that the TextField hides its text, and Revealed that
	// its eye shows it now.
	Obscured bool `json:"obscured,omitempty"`
	Revealed bool `json:"revealed,omitempty"`
	// Selected says that the keyboard selection is on it (ui.md §12).
	Selected bool `json:"selected,omitempty"`
	// Editing says that the keys type into it: a field with the
	// selection, which in a List's row means after Enter or Tab, or a
	// click on it (B35). A field selected on its row only is Selected
	// and not Editing.
	Editing bool `json:"editing,omitempty"`
	// Enabled says that the component takes input. A Button with a
	// failed check of severity error is disabled (ui.md §7); every
	// other component is enabled. AT-SPI's "enabled" state follows it.
	Enabled bool `json:"enabled"`
	// Action is a Button's action name.
	Action string `json:"action,omitempty"`
	// Rect is where the last frame drew a component that takes presses:
	// a Button, a TextField, its eye, a CheckBox, a List. It is nil for
	// the others, and for one that did not show, for example a row out of
	// its List's view.
	Rect          *Rect          `json:"rect,omitempty"`
	Accessibility *Accessibility `json:"accessibility,omitempty"`
	Children      []Component    `json:"children,omitempty"`
}

// Picture is an Image's picture as the driver shows it: not its bytes,
// which the surface's owner sent.
type Picture struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Accessibility is A2UI's accessibility attributes of a component, for
// a screen reader [A2UI common_types.json, AccessibilityAttributes].
// moseygui fills Label from what the component shows, and the owner's
// @accessibility replaces it: a label or a description that the owner
// gives, and its live and hidden (B36).
type Accessibility struct {
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	// Live is how a screen reader reads a change: "", "polite" or
	// "assertive".
	Live   string `json:"live,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

// Run is a piece of a Text in one style (B12).
type Run struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Code   bool   `json:"code,omitempty"`
}

// Range is a Slider's value, held to its range, and its min, max and
// steps as the surface says them: steps is 0 when it has none [A2UI
// Slider].
type Range struct {
	Value float64 `json:"value"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Steps float64 `json:"steps,omitempty"`
}

// Choice is one option of a ChoicePicker: its label and value, whether
// it is chosen, and where the last frame drew it: nil when its filter
// hides it.
type Choice struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Chosen bool   `json:"chosen"`
	Rect   *Rect  `json:"rect,omitempty"`
}

// Tab is one tab of a Tabs: its title, whether it is the active one,
// and where the last frame drew its title in the strip.
type Tab struct {
	Title  string `json:"title"`
	Active bool   `json:"active"`
	Rect   *Rect  `json:"rect,omitempty"`
}

// DateField is a DateTimeInput's state: the segments of its field in
// order ("year", "month", "day", "hour", "minute"), the one under the
// cursor, its min and max as the surface says them, and, when it has a
// date, the month that its grid shows ("2026-12"), each day of it, and
// where the last frame drew the grid's arrows to the month before and
// after.
type DateField struct {
	Parts []string `json:"parts"`
	Part  string   `json:"part"`
	Min   string   `json:"min,omitempty"`
	Max   string   `json:"max,omitempty"`
	Month string   `json:"month,omitempty"`
	Days  []Day    `json:"days,omitempty"`
	Prev  *Rect    `json:"prev,omitempty"`
	Next  *Rect    `json:"next,omitempty"`
}

// Day is one day of a DateTimeInput's grid: its number, whether it is
// the field's date, today, and in the range (Enabled: a day out of it
// takes no click), and where the last frame drew it.
type Day struct {
	Day     int   `json:"day"`
	Chosen  bool  `json:"chosen,omitempty"`
	Today   bool  `json:"today,omitempty"`
	Enabled bool  `json:"enabled"`
	Rect    *Rect `json:"rect,omitempty"`
}

// Span is a selection of a field's text: Start and End are character
// offsets, Start first.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Check is one failed check of a component (Component.Checks): its
// message and its severity, "error", "warning" or "info" [A2UI
// ValidationResult].
type Check struct {
	Message  string `json:"message"`
	Severity string `json:"severity"`
}
