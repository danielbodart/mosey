package titlebar

import (
	"image/color"
	"strings"

	"github.com/danielbodart/mosey/internal/gui/statusmark"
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

// State is the screen state that the bar shows. Most of it comes from the
// grid that the server sends (§3.1). Homes, Remote and Here are what the
// client knows itself.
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
	// Server is the grid's Host: the name of the machine the mosey server
	// runs on, as the server measured it (docs/spec/screen.md §4.10). It
	// is "" only before the first screen.
	Server string
	// Homes is the home directory of each host the client knows, for
	// Directory when Home is "".
	Homes map[string]string
	// Remote is the client's own remote fact: the host as the user typed
	// it, or "" for a session on this machine (client.RemoteMarker).
	Remote string
	// Here is this machine's host name.
	Here string
	// Jump is the jump host the client reached the session through, as
	// the user typed it, or "" for none (client.JumpMarker, jump.md
	// §7.6, §14.3). The client made that hop itself, so it is a measured
	// hop [G20 (4)], as the server's host is.
	Jump string
	// App is the program status app that the bar shows before the
	// title: statusmark.Mark's App, or "" (§3.1, "Program status"). It
	// is far-side text that statusmark.App made safe; Bar checks it
	// again with statusmark.IsApp.
	App string
}

// StateOf is the State of grid g, with what the client knows: the homes,
// its remote host ("" for this machine) and this machine's name.
func StateOf(g *screen.Grid, homes map[string]string, remote, here string) State {
	return State{
		Title:     g.Title,
		Cwd:       g.Cwd,
		Container: g.Container,
		Root:      g.Root,
		FarRemote: g.FarRemote,
		Home:      g.Home,
		Server:    g.Host,
		Homes:     homes,
		Remote:    remote,
		Here:      here,
	}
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
// puts it between a container name and the directory (§3.1). It also
// goes between the app and the title, as herdr puts it between an
// agent's name and its title.
const separator = " · "

// Bar is the header for s. The client's remote fact is s.Remote: the
// client knows it itself, from DESTINATION (docs/spec/screen.md §8.8).
func Bar(s State) Header {
	h := Header{Kind: kind(s), title: Text(s.Title)}
	if statusmark.IsApp(s.App) {
		h.app = s.App
	}
	h.Title, h.app, h.title = top(h.app, h.title)
	h.Colour = h.Kind.Colour()
	dir := Directory(s.Cwd, s.Home, s.Homes)
	h.name, h.dir = Host(s), dir
	switch host := h.name; {
	case host == "":
		h.Subtitle = dir
	case dir == "":
		h.Subtitle = host
	default:
		h.Subtitle = host + separator + dir
	}
	return h
}

// Host is the host part of the second line, so that the user can always
// see where a window is connected (Dan, 2026-12-02). It starts with the
// server's host, which the server measures (docs/spec/screen.md §4.10).
// Before the first screen, it is the client's own remote host, or this
// machine's name.
//
// The shell may be on another host: in a container, after a plain ssh,
// or in a nested mosey. Then the host part is "server › shell". The
// shell's host is the first of these that shows something:
//
//  1. The host of the OSC 7 URI, when it names a host and not
//     "localhost". A chase container writes its own name, such as
//     chase-trusted.
//  2. The container name. Inside a container, "" and "localhost" are
//     the container itself.
//  3. A nested client's FarRemote.
//
// The server's host comes from the server the client authenticated. The
// shell's host comes from output, so a program may write any name there,
// as it may in its prompt. HopName cleans it, so it cannot fake a hop, a
// separator or a tick. Thus the host part has one " › " or none after
// the server. A new window opens from the same facts
// (internal/gui/newwindow).
//
// Through a jump host the measured chain leads: "A › server", then the
// shell's host as above (jump.md §7.6, §14.3). The client made both hops
// itself [G20 (4)]. A is the client's own text, cleaned with Text as the
// server's host is.
func Host(s State) string {
	server := ""
	for _, h := range []string{s.Server, s.Remote, s.Here} {
		if server = Text(h); server != "" {
			break
		}
	}
	shell := ShellHost(s)
	host := server
	switch {
	case shell == "" || strings.EqualFold(shell, server):
	case server == "":
		host = shell
	default:
		host = server + hop + shell
	}
	if jump := Text(s.Jump); jump != "" && host != "" {
		return jump + hop + host
	}
	return host
}

// hop goes between the server's host and the shell's, when they differ.
const hop = " › "

// ShellHost is the host the shell says it is on, cleaned with HopName,
// or "" when it says nothing (Host). A source that HopName cleans to ""
// says nothing, so the next source counts.
func ShellHost(s State) string {
	if h, ok := uriHost(s.Cwd); ok && h != "" && !strings.EqualFold(h, "localhost") {
		if h = HopName(h); h != "" {
			return h
		}
	}
	for _, h := range []string{s.Container.Name, s.FarRemote} {
		if h = HopName(h); h != "" {
			return h
		}
	}
	return ""
}

// kind takes the facts in the priority of docs/spec/screen.md §8.8: root,
// then container, then remote, then local. A forged container or remote
// mark can only add a colour lower than root, so it never hides red. The
// container fact is the mark's name, as Console's container patch reads
// vte.container.name (§8.8). A name that HopName cleans to nothing (a
// space, U+200B, "✓") is no container, so blue always has a host to show
// (Host). A
// nested client's FarRemote counts as remote.
func kind(s State) Kind {
	switch {
	case s.Root:
		return Root
	case HopName(s.Container.Name) != "":
		return Container
	case s.Remote != "" || s.Jump != "" || s.FarRemote != "":
		return Remote
	}
	return Local
}

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}
