package titlebar

import (
	"image"
	"strings"
)

// Button is one window button.
type Button uint8

const (
	Minimize Button = iota + 1
	Maximize
	Close
)

func (b Button) String() string {
	switch b {
	case Minimize:
		return "minimize"
	case Maximize:
		return "maximize"
	case Close:
		return "close"
	}
	return "?"
}

// Buttons is which window buttons show, and where: Left from the left
// edge inwards, Right from the inside out to the right edge, as GNOME's
// button-layout setting writes them.
type Buttons struct {
	Left, Right []Button
}

// DefaultButtons is GNOME's own default of the button-layout setting
// (org.gnome.desktop.wm.preferences, gsettings-desktop-schemas):
// "appmenu:close", only a close button, on the right. moseygui uses it
// when it cannot read the setting.
const DefaultButtons = "appmenu:close"

// maxLayout bounds the setting's length. Another process gives the value
// (the settings portal), so it is bounded before it is split. A real
// layout is some tens of bytes.
const maxLayout = 256

// ParseButtons reads a value of GNOME's button-layout setting: the left
// side, a colon, then the right side, each a list of names that commas
// separate. The names are minimize, maximize and close. The schema says
// that unknown names are ignored and that a button may show only once,
// so a second one is dropped. appmenu, menu and icon are names for
// things the window does not draw, and spacer is ignored too: GTK 4's
// window controls draw no gap for it [D]. With no colon, all the buttons
// are on the left. A value longer than maxLayout gives no buttons.
func ParseButtons(s string) Buttons {
	var b Buttons
	if len(s) > maxLayout {
		return b
	}
	left, right, _ := strings.Cut(s, ":")
	// A third part, after a second colon, is not in the format: it is
	// part of the right side's last name, so it is ignored with it.
	seen := map[Button]bool{}
	b.Left = names(left, seen)
	b.Right = names(right, seen)
	return b
}

func names(side string, seen map[Button]bool) []Button {
	var out []Button
	for name := range strings.SplitSeq(side, ",") {
		var b Button
		switch strings.TrimSpace(name) {
		case "minimize":
			b = Minimize
		case "maximize":
			b = Maximize
		case "close":
			b = Close
		default:
			continue
		}
		if seen[b] {
			continue
		}
		seen[b] = true
		out = append(out, b)
	}
	return out
}

// String writes b in the setting's form, with only the names that show:
// ParseButtons gives b again.
func (b Buttons) String() string {
	join := func(bs []Button) string {
		s := make([]string, len(bs))
		for i, x := range bs {
			s[i] = x.String()
		}
		return strings.Join(s, ",")
	}
	return join(b.Left) + ":" + join(b.Right)
}

// Metrics is the size of the window buttons in pixels. libadwaita draws
// each button in a header bar as a round image of 24 px, a 16 px icon with
// 4 px of padding, in a button with 5 px of padding; the buttons are 3 px
// apart, and the header bar's box has 7 px of padding at each end
// (libadwaita's src/stylesheet/widgets/_header-bar.scss: windowcontrols
// border-spacing 3px, button min-width 24px and padding 5px, image
// padding 4px; headerbar box padding 6px 7px 7px 7px). So a button is 34 px
// square, a circle of 24 px in its middle, and the circles are 13 px
// apart.
type Metrics struct {
	// Box is the side of one button's square, which takes its clicks;
	// Circle is the diameter of the circle drawn in its middle.
	Box, Circle int
	// Gap is the space between two boxes, and Inset the space between
	// the window's edge and the outer box.
	Gap, Inset int
}

// AdwaitaMetrics is libadwaita's metrics in pixels: dp turns a size in
// device-independent pixels into pixels at the display's scale.
func AdwaitaMetrics(dp func(float32) int) Metrics {
	return Metrics{Box: dp(34), Circle: dp(24), Gap: dp(3), Inset: dp(7)}
}

// Placed is one button and the square that takes its clicks, in the bar's
// pixels.
type Placed struct {
	Button Button
	Rect   image.Rectangle
}

// Place puts the buttons on a bar width pixels wide and height pixels
// high: each box centred on the bar's height, Left from the left edge and
// Right up to the right edge. It also gives the width that each side
// takes, with its inset, so that the title can stay clear of both.
func (b Buttons) Place(width, height int, m Metrics) (placed []Placed, left, right int) {
	top := (height - m.Box) / 2
	side := func(n int) int {
		if n == 0 {
			return 0
		}
		return m.Inset + n*m.Box + (n-1)*m.Gap
	}
	left, right = side(len(b.Left)), side(len(b.Right))
	x := m.Inset
	for _, btn := range b.Left {
		placed = append(placed, Placed{btn, image.Rect(x, top, x+m.Box, top+m.Box)})
		x += m.Box + m.Gap
	}
	x = width - right
	for _, btn := range b.Right {
		placed = append(placed, Placed{btn, image.Rect(x, top, x+m.Box, top+m.Box)})
		x += m.Box + m.Gap
	}
	return placed, left, right
}
