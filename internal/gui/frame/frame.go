package frame

import (
	"image/color"
	"strings"

	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// Path is the client's own path to the server of a connection, as the
// client knows it itself (ui.md §8, "The client's hops"). FactsOf and
// TerminalFacts both start from it, so a surface's frame and the
// terminal's title bar name the server in the same way.
type Path struct {
	// Here is this machine's host name.
	Here string
	// Remote is the host as the user typed it, or "" for a session on
	// this machine (client.RemoteMarker; bootstrap.md §2.2).
	Remote string
	// Jump is the jump host as the user typed it, or "" for none
	// (client.JumpMarker, jump.md §7.6). The client made that hop
	// itself, so it is measured [G20 (4)].
	Jump string
	// Server is the server's host as the server measured it, from the
	// terminal's grid (docs/spec/screen.md §4.10), or "" before the first
	// screen and on a connection with no terminal (ui.md §3.7).
	Server string
}

// Surface is what the frame needs from one surface: its hop chain, as
// proto wrote it, and its frame fields (a2ui.Surface). The package does
// not import a2ui (architecture.md §1), so the caller copies them.
type Surface struct {
	// Hops is the surface's hop chain (a2ui.Surface.Hops).
	Hops hop.Chain
	// UnknownHop is true when the chain stopped at a hop of a role that
	// this build does not know, so Hops holds the hops before it
	// (a2ui.Surface.UnknownHop, ui.md §8).
	UnknownHop bool
	// Label is the surface's mosey_label, as it came, or "".
	Label string
	// FrameOff is the surface's mosey_frame = "off".
	FrameOff bool
	// Focus is true when the surface has the keyboard focus (ui.md §12).
	Focus bool
	// Unreadable is a2ui.Surface.Unreadable: the surface came from a
	// later release, so its frame says NeedsNewer (ui.md §4.2).
	Unreadable bool
}

// Hop is one hop of the chain that the frame draws.
type Hop struct {
	// Name is safe to draw and never "": the client's own text cleaned
	// with titlebar.Text, or a name from the wire cleaned with
	// titlebar.HopName. A wire name that cleans to nothing is Unnamed.
	Name string
	// Role is the hop's role. The client's own hops are hop.Host, but its
	// last hop takes the role of the surface's first hop (ui.md §8).
	Role hop.Role
	// Claim is true for a hop that a relay added. The frame draws it
	// dimmed, after the measured hops (G20 (4)).
	Claim bool
}

// Facts is what the frame of one surface shows (ui.md §13).
type Facts struct {
	// Hops is the chain: the client's path, then the surface's hops after
	// its first. The server shows once, as the client measured it (§8).
	Hops []Hop
	// Unknown is true when the chain stopped at a hop that this build
	// cannot read: the frame shows UnknownMark after the hops.
	Unknown bool
	// Label is the surface's label cleaned with titlebar.HopName, or "".
	// It shows after the chain, never as a hop (G20 (4)).
	Label string
	// Kind is the trust colour's kind.
	Kind titlebar.Kind
	// Focus is true when the surface has the keyboard focus. The frame
	// with the focus draws at full strength; the others draw dimmed
	// (ui.md §13) [choice].
	Focus bool
	// Off is true when the frame is off: the surface asked for it and it
	// is a local surface (FactsOf). OffIgnored is true when the surface
	// asked for it and is not, so moseygui logs it (ui.md §13).
	Off, OffIgnored bool
	// Unreadable is true when the surface came from a later release:
	// the frame shows NeedsNewer (ui.md §4.2).
	Unreadable bool
	// RootClaim is true for a terminal whose nested client claims root
	// when the chain has no claim to put the role on (TerminalFacts).
	RootClaim bool
	// Dir is the terminal's directory, as titlebar.Directory gives it,
	// or "" when it does not show (TerminalFacts). A surface has none.
	Dir string
}

// The text the frame draws besides the names.
const (
	// Separator goes between two hops, as in the title bar.
	Separator = " › "
	// LabelSeparator goes between the chain and the label, as the title
	// bar puts it between the host and the directory
	// [D: Claude, 2026-12-13, Dan's standing call].
	LabelSeparator = " · "
	// UnknownMark shows after the hops of a chain that stopped at a hop
	// of a role that this build does not know (ui.md §8). It holds a
	// space, so no cleaned name can be it.
	UnknownMark = "unknown hop"
	// Unnamed shows for a hop whose name from the wire cleans to nothing,
	// so the hop still shows and the chain keeps its length. U+FFFD is a
	// symbol, so titlebar.HopName never keeps it, and no real name can be
	// it [D: Claude, 2026-12-13, Dan's standing call].
	Unnamed = "�"
	// NeedsNewer is the frame's text for an unreadable surface
	// (ui.md §4.2).
	NeedsNewer = "This surface needs a newer moseygui"
	// ClaimWord and the role words mark a hop in Spoken, where no colour
	// or dimming can show. Each starts with a space, so no cleaned name
	// can make one (ui.md §13).
	ClaimWord     = " (claim)"
	RootWord      = " (root)"
	ContainerWord = " (container)"
)

// FactsOf is the frame of surface s on a connection with path p
// (ui.md §8, §13).
//
// The chain starts with the client's own hops: the jump host, if any,
// then the server, named as TerminalFacts names it (the server's
// measured host, else the host the user typed, else this machine). The
// surface's first hop is that same server, so its name does not show
// again: only its role does, on the client's last hop, so a root first
// hop makes that hop root. The surface's other hops follow.
//
// FactsOf does not trust that s.Hops passed hop.Read. A hop of a role
// that this build does not know stops the chain there, as Read stops it,
// and a hop after a claim counts as a claim. So no input makes a frame
// show less alarm than its hops ask for.
func FactsOf(p Path, s Surface) Facts {
	f := Facts{Unknown: s.UnknownHop, Label: titlebar.HopName(s.Label), Focus: s.Focus, Unreadable: s.Unreadable}
	if jump := titlebar.Text(p.Jump); jump != "" {
		f.Hops = append(f.Hops, Hop{Name: jump, Role: hop.Host})
	}
	server := ""
	for _, h := range []string{p.Server, p.Remote, p.Here} {
		if server = titlebar.Text(h); server != "" {
			break
		}
	}
	if server == "" {
		server = Unnamed
	}
	f.Hops = append(f.Hops, Hop{Name: server, Role: hop.Host})

	claim := false
	for i, h := range s.Hops {
		if !h.Role.Known() {
			f.Unknown = true
			break
		}
		claim = claim || h.Claim
		if i == 0 {
			if !claim {
				f.Hops[len(f.Hops)-1].Role = h.Role
			}
			continue
		}
		name := titlebar.HopName(h.Name)
		if name == "" {
			name = Unnamed
		}
		f.Hops = append(f.Hops, Hop{Name: name, Role: h.Role, Claim: claim})
	}
	f.Kind = kind(p, f)

	if s.FrameOff {
		f.Off = local(p, s, f)
		f.OffIgnored = !f.Off
	}
	return f
}

// kind is the colour in titlebar's order (ui.md §13): an unreadable chain
// or a measured root hop gives root; a measured container hop gives
// container; a session on another host gives remote. A claim never
// changes it (G20 (4)).
func kind(p Path, f Facts) titlebar.Kind {
	k := titlebar.Local
	if p.Remote != "" || p.Jump != "" {
		k = titlebar.Remote
	}
	if f.Unknown {
		return titlebar.Root
	}
	for _, h := range f.Hops {
		switch {
		case h.Claim:
		case h.Role == hop.Root:
			return titlebar.Root
		case h.Role == hop.Container:
			k = titlebar.Container
		}
	}
	return k
}

// local says whether s is a local surface whose frame may go off (ui.md
// §13, G20 (1)): the session runs on this machine (mosey localhost, so
// no remote host and no jump host, bootstrap.md §2.2), and the surface's
// only hop is a measured host or root hop, so it came from the session's
// own listener.
func local(p Path, s Surface, f Facts) bool {
	if p.Remote != "" || p.Jump != "" || f.Unknown || len(s.Hops) != 1 {
		return false
	}
	h := s.Hops[0]
	return !h.Claim && (h.Role == hop.Host || h.Role == hop.Root)
}

// Colour is the frame's trust colour in the theme th
// (titlebar.Kind.Colour).
func (f Facts) Colour(th *theme.Theme) color.NRGBA { return f.Kind.Colour(th) }

// Claims is the number of claims in the chain.
func (f Facts) Claims() int {
	n := 0
	for _, h := range f.Hops {
		if h.Claim {
			n++
		}
	}
	return n
}

// Chain is the hop chain as one line of text: the names joined by
// Separator, then UnknownMark if the chain stopped at an unknown hop. A
// claim shows in it as a name; moseygui dims it when it draws Hops.
func (f Facts) Chain() string {
	names := make([]string, 0, len(f.Hops)+1)
	for _, h := range f.Hops {
		names = append(names, h.Name)
	}
	if f.Unknown {
		names = append(names, UnknownMark)
	}
	return strings.Join(names, Separator)
}

// Line is the frame as one line: the chain, then the label after
// LabelSeparator. It is the text of the `line` shape (ui.md §13): the
// colour and the dimming of claims show the other facts, so Line does
// not hold them. Spoken does.
func (f Facts) Line() string {
	if f.Label == "" {
		return f.Chain()
	}
	return f.Chain() + LabelSeparator + f.Label
}

// Spoken is the frame as text with every fact in words, for the key log
// and the screen reader (ui.md §13): the colour's kind first, then each
// hop with RootWord or ContainerWord for its role and ClaimWord for a
// claim, then UnknownMark, the label and NeedsNewer. A user who cannot
// see the colour or the dimming gets the same trust facts.
func (f Facts) Spoken() string {
	words := make([]string, 0, len(f.Hops)+1)
	for _, h := range f.Hops {
		w := h.Name
		switch h.Role {
		case hop.Root:
			w += RootWord
		case hop.Container:
			w += ContainerWord
		}
		if h.Claim {
			w += ClaimWord
		}
		words = append(words, w)
	}
	if f.RootClaim {
		words[len(words)-1] += RootWord + ClaimWord
	}
	if f.Unknown {
		words = append(words, UnknownMark)
	}
	s := f.Kind.String() + ": " + strings.Join(words, Separator)
	if f.Label != "" {
		s += LabelSeparator + f.Label
	}
	if f.Dir != "" {
		s += LabelSeparator + f.Dir
	}
	if f.Unreadable {
		s += ". " + NeedsNewer
	}
	return s
}
