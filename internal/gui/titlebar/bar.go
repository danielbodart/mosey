package titlebar

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/theme"
)

// Kind is what has the keyboard now, as the bar colour shows it.
type Kind uint8

const (
	Local Kind = iota
	Remote
	Container
	Root
)

func (k Kind) String() string {
	switch k {
	case Remote:
		return "remote"
	case Container:
		return "container"
	case Root:
		return "root"
	}
	return "local"
}

// Colour is the bar colour for k in the theme th's trust colours
// (trust.*, B16), in dark mode. Local is trust.local as it is. The
// others are Console's rule applied to an accent: the OKLCH lightness
// becomes trust.lightness and the chroma trust.chroma of the accent's
// (terminal.md §1.2). Root is trust.root, container trust.container and remote
// trust.remote.
func (k Kind) Colour(th *theme.Theme) color.NRGBA {
	tr := th.Trust
	var accent color.NRGBA
	switch k {
	case Root:
		accent = tr.Root
	case Container:
		accent = tr.Container
	case Remote:
		accent = tr.Remote
	default:
		return tr.Local
	}
	o := oklch.FromSRGB(accent)
	return oklch.SRGB(oklch.OKLCH{L: tr.Lightness, C: o.C * tr.Chroma, H: o.H})
}

// Header is what the bar shows: two lines and one colour.
type Header struct {
	// Title is the top line: "app · title", the program status app and
	// the title that the program sets (Top).
	Title string
	// Subtitle is the second line: "host · directory" (Host).
	Subtitle string
	Kind     Kind
	Colour   color.NRGBA
	// app and title are the two parts of Title, for FitTitle (top). A
	// Title of one part has it in app, and title is "". name (the host)
	// and dir are the two parts of Subtitle, for Fit.
	app, title string
	name, dir  string
}

// separator goes between the host and the directory, as GNOME Console
// puts it between a container name and the directory (terminal.md §1). It also
// goes between the app and the title, as herdr puts it between an
// agent's name and its title.
const separator = " · "

// hop goes between two hops of the chain, as frame.Separator.
const hop = " › "

// Bar is the header in the theme th's trust colours: the top line from
// the program's title and the program status app, and the second line
// from host and dir. The caller gives the frame's facts
// (frame.TerminalFacts): host is the hop chain as one line, dir the
// directory, k the colour's kind. So the terminal's bar and a surface's
// frame name the hosts with one function [D: Dan, 2026-12-28].
func Bar(title, app string, k Kind, host, dir string, th *theme.Theme) Header {
	h := Header{Kind: k, title: Text(title)}
	if statusmark.IsApp(app) {
		h.app = app
	}
	h.Title, h.app, h.title = top(h.app, h.title)
	h.Colour = h.Kind.Colour(th)
	h.name, h.dir = host, dir
	switch {
	case host == "":
		h.Subtitle = dir
	case dir == "":
		h.Subtitle = host
	default:
		h.Subtitle = host + separator + dir
	}
	return h
}
