package frame

import (
	"strings"

	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// Terminal is what the terminal's frame, the title bar, needs from the
// newest screen (screen.Grid). The package does not import screen's
// users (architecture.md §1), so the caller copies the fields.
type Terminal struct {
	// Root is the grid's Root: the server measured it
	// (docs/spec/screen.md §4.8).
	Root bool
	// FarRemote is the grid's FarRemote: a nested client's remote mark.
	// A program can write it, so it is a claim (§4.6).
	FarRemote string
	// FarRoot is the grid's FarRoot: a nested client's root mark, a
	// claim that can only add red (§4.6) [D: Dan, 2026-12-28].
	FarRoot bool
	// Cwd is the grid's OSC 7 URI. Its host is a claim (§4.7).
	Cwd string
	// Container is the grid's container name, a claim (§4.6).
	Container string
	// Home is the grid's Home, and Homes the homes the client knows, for
	// the directory (titlebar.Directory).
	Home  string
	Homes map[string]string
}

// TerminalFacts is the frame of the terminal on a connection with path p
// (ui.md §13): the same facts, in the same order, as a surface's frame
// [D: Dan, 2026-12-28].
//
//  1. The hops that the client measured: the jump host, then the server,
//     named as FactsOf names it (the server's measured host, else the host
//     the user typed, else this machine). A measured root makes the
//     server's hop root.
//  2. The claims: a nested client's remote mark, then the host
//     of the OSC 7 URI, then the container name. A claim that names the
//     hop before it does not show again. A nested root mark makes the
//     last claim root, or sets RootClaim when there is no claim.
//
// The remote mark ranks above the OSC 7 host. When a nested client
// marks the session and the OSC 7 URI names a host that is not the one
// the mark names, that host and its directory do not show: they are
// this machine's, or stale. No host, or localhost, is the shell's own
// machine: the emulator drops the directory when the mark changes
// (screen.md §4.7), so that directory came after the mark. Losing a hop
// is acceptable; a wrong host is never [D: Dan, 2026-12-28].
//
// The colour is screen.md §8.8's order: root (measured or claimed: a
// claim can only add red), then a container mark, then remote (the
// client's own remote host or jump host, or a nested client's mark),
// then local.
func TerminalFacts(p Path, t Terminal) Facts {
	f := FactsOf(p, Surface{Focus: true})
	if t.Root {
		f.Hops[len(f.Hops)-1].Role = hop.Root
	}
	far := titlebar.HopName(t.FarRemote)
	osc, dirOK := titlebar.CwdHost(t.Cwd), true
	if far != "" && !titlebar.CwdOwnHost(t.Cwd) && !sameHost(osc, far, t.FarRemote) {
		osc, dirOK = "", false
	}
	cont := titlebar.HopName(t.Container)
	for _, name := range []string{far, osc, cont} {
		if name == "" || strings.EqualFold(name, f.Hops[len(f.Hops)-1].Name) {
			continue
		}
		f.Hops = append(f.Hops, Hop{Name: name, Role: hop.Host, Claim: true})
	}
	if cont != "" && f.Hops[len(f.Hops)-1].Claim && strings.EqualFold(f.Hops[len(f.Hops)-1].Name, cont) {
		f.Hops[len(f.Hops)-1].Role = hop.Container
	}
	if t.FarRoot {
		if last := &f.Hops[len(f.Hops)-1]; last.Claim {
			last.Role = hop.Root
		} else {
			f.RootClaim = true
		}
	}
	if dirOK {
		f.Dir = titlebar.Directory(t.Cwd, t.Home, t.Homes)
	}
	switch {
	case t.Root || t.FarRoot:
		f.Kind = titlebar.Root
	case cont != "":
		f.Kind = titlebar.Container
	case p.Remote != "" || p.Jump != "" || far != "":
		f.Kind = titlebar.Remote
	default:
		f.Kind = titlebar.Local
	}
	return f
}

// sameHost says whether the OSC 7 host osc is the host that a nested
// client's remote mark names: the mark as cleaned, or the host in the
// destination as the user typed it (user@host, ssh://host:port). An
// empty OSC 7 host names no host, so it is not the same.
func sameHost(osc, far, raw string) bool {
	if osc == "" {
		return false
	}
	if strings.EqualFold(osc, far) {
		return true
	}
	h, err := sshconfig.DestinationHost(raw)
	return err == nil && strings.EqualFold(osc, titlebar.HopName(h))
}

// Last is the hop that the keys go to: the last hop of the chain, the
// claims included, or "" for none. A screen reader names it after the
// program (accessibility.md) [D: Dan, 2026-12-28].
func (f Facts) Last() string {
	if len(f.Hops) == 0 {
		return ""
	}
	return f.Hops[len(f.Hops)-1].Name
}
