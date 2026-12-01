package titlebar

import (
	"image/color"

	"github.com/danielbodart/mosey/internal/screen"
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

// The Adwaita accent colours that Console uses, and the dark header bar
// colour. The values are libadwaita's CSS variables --accent-red,
// --accent-blue, --accent-purple and, in dark mode, --headerbar-bg-color
// (libadwaita documentation, "CSS Variables").
var (
	AccentRed    = rgb(0xe62d42)
	AccentBlue   = rgb(0x3584e4)
	AccentPurple = rgb(0x9141ac)
	DarkGrey     = rgb(0x2e2e32)
)

// Console's dark-mode rule for a bar colour from an accent colour (§3.1):
// the OKLCH lightness becomes 0.32 and the chroma 32% of the accent's.
const (
	darkLightness = 0.32
	darkChroma    = 0.32
)

// Colour is the bar colour for k, in dark mode. Local is Adwaita's dark
// grey as it is. The others are Console's rule applied to an accent:
// root is red, container is blue and remote is purple (§3.1).
func (k Kind) Colour() color.NRGBA {
	var accent color.NRGBA
	switch k {
	case Root:
		accent = AccentRed
	case Container:
		accent = AccentBlue
	case Remote:
		accent = AccentPurple
	default:
		return DarkGrey
	}
	o := FromSRGB(accent)
	return SRGB(OKLCH{L: darkLightness, C: o.C * darkChroma, H: o.H})
}

// State is the screen state that the bar shows. All of it comes from the
// grid that the server sends (§3.1), except Homes, which the client knows.
type State struct {
	// Title is the grid's Title.
	Title string
	// Cwd is the grid's Cwd: an OSC 7 file: URI, or "".
	Cwd string
	// Container is the grid's container mark.
	Container screen.Container
	// Root is the grid's Root. The server measures it, so no program can
	// set or clear it (docs/spec/screen.md §8.8).
	Root bool
	// FarRemote is the grid's FarRemote: a nested mosey client's host.
	FarRemote string
	// Home is the grid's Home: the far keyboard's home, as the server
	// measured it, or "" (docs/spec/screen.md §4.9).
	Home string
	// Homes is the home directory of each host the client knows, for
	// Directory when Home is "".
	Homes map[string]string
}

// StateOf is the State of grid g, with the homes the client knows.
func StateOf(g *screen.Grid, homes map[string]string) State {
	return State{
		Title:     g.Title,
		Cwd:       g.Cwd,
		Container: g.Container,
		Root:      g.Root,
		FarRemote: g.FarRemote,
		Home:      g.Home,
		Homes:     homes,
	}
}

// Header is what the bar shows: two lines and one colour.
type Header struct {
	// Title is the top line: the title that the program sets.
	Title string
	// Subtitle is the second line: the directory, or "name · directory"
	// in a container.
	Subtitle string
	Kind     Kind
	Colour   color.NRGBA
	// name and dir are the two parts of Subtitle, for Fit.
	name, dir string
}

// separator goes between the container name and the directory, as in
// GNOME Console (§3.1).
const separator = " · "

// Bar is the header for s. remote says the session is on another host:
// the client knows this itself, from DESTINATION (docs/spec/screen.md
// §8.8).
func Bar(s State, remote bool) Header {
	h := Header{Title: Text(s.Title), Kind: kind(s, remote)}
	h.Colour = h.Kind.Colour()
	dir := Directory(s.Cwd, s.Home, s.Homes)
	h.name, h.dir = Text(s.Container.Name), dir
	switch name := h.name; {
	case name == "":
		h.Subtitle = dir
	case dir == "":
		h.Subtitle = name
	default:
		h.Subtitle = name + separator + dir
	}
	return h
}

// kind takes the facts in the priority of docs/spec/screen.md §8.8: root,
// then container, then remote, then local. A forged container or remote
// mark can only add a colour lower than root, so it never hides red. The
// container fact is the mark's name, as Console's container patch reads
// vte.container.name (§8.8). It is the name that the bar shows: a name
// that Text cleans to nothing (a space, U+200B) is no container, so blue
// always has "name · directory" (§3.1). A nested client's FarRemote
// counts as remote.
func kind(s State, remote bool) Kind {
	switch {
	case s.Root:
		return Root
	case Text(s.Container.Name) != "":
		return Container
	case remote || s.FarRemote != "":
		return Remote
	}
	return Local
}

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}
