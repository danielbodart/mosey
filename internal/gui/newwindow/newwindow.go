package newwindow

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// Facts is what the window knows about where its shell is.
type Facts struct {
	// Cwd is the grid's OSC 7 URI, or "". The remote program writes it.
	Cwd string
	// Container is the grid's container name. A path in a container
	// need not exist outside it.
	Container string
	// FarRemote is the grid's FarRemote: a nested client's host. A
	// program in the session can write it.
	FarRemote string
	// Remote is the client's own remote host, as the user typed it, or
	// "" for this machine.
	Remote string
	// Here is this machine's host name.
	Here string
	// Server is the grid's Host: the name of the machine the mosey server
	// runs on, as the server measured it (docs/spec/screen.md §4.10).
	Server string
	// Jump is the chain of the top session, when the client reached it
	// through a jump host: a hand-up or -J (jump.md §14.4).
	Jump *Chain
}

// Chain is how the client reached the top session through a jump host
// (jump.md §14.4). The client made both hops, so these are its own facts
// (client.Jump), except Destination after a hand-up, which A's request
// named.
type Chain struct {
	// Hop is the jump host A: its host as the user typed it, with the
	// user and the port that the client resolved for it. Its Host is ""
	// when the client could not resolve A.
	Hop sshconfig.Hop
	// Options are B's own ssh options as words, for after "--"
	// (client.Jump.Options): -F, -l, -p, -i and -o, -A and -a, but no
	// -J, -o ProxyJump or -o ProxyCommand.
	Options []string
	// Destination is B.
	Destination string
}

// Launch is how to start the new moseygui process.
type Launch struct {
	// Args is moseygui's arguments, after the program name. nil is no
	// new window: Refused says why.
	Args []string
	// Refused is why there is no new window, for the log.
	Refused string
	// From is the value of MOSEY_FROM, or "" for none. The process must
	// lead its own session, or mosey ignores it (§9.2.4).
	From string
	// Dir is the working directory, or "" to keep the window's own. The
	// caller uses it only if it is a directory on this machine.
	Dir string
}

// desktop is the desktop entry's arguments (cmd/moseygui/moseygui.desktop):
// a new session, which stops when it closes at an idle prompt. With
// MOSEY_FROM, mosey ignores -close-if-idle for the remote host (§9.2.4).
var desktop = []string{"-new", "-close-if-idle"}

// For is the launch for a new window from f.
func For(f Facts) Launch {
	if f.Jump != nil {
		// Not the rule of 2026-12-02: B is the name that A resolves,
		// and a window that went straight to it from here could reach
		// another machine (jump.md §14.4).
		return through(*f.Jump, f)
	}
	host, dir, ok := bootstrap.ParseFrom(f.Cwd)
	if !ok {
		host, dir = "", ""
	}
	if hostname.Valid(f.FarRemote) {
		// A nested client's remote mark ranks above the OSC 7 host, as in
		// the bar (frame.TerminalFacts): the keys go to its host. Its
		// directory is used only when the OSC 7 host is that host, or no
		// host or localhost, which name the shell's own machine (the
		// emulator drops the directory when the mark changes, screen.md
		// §4.7); any other is this machine's, or stale
		// [D: Dan, 2026-12-28].
		own := host == "" || strings.EqualFold(host, bootstrap.LocalDestination)
		if !ok || f.Container != "" || !(own || strings.EqualFold(host, f.FarRemote)) {
			dir = ""
		}
		return remote(f.FarRemote, dir)
	}
	if f.Remote != "" && f.Server != "" && strings.EqualFold(host, f.Server) {
		// The shell is on the server's machine, which the user reached by
		// the name they typed. The machine's own name may not resolve
		// from here, so the new window uses the typed name.
		host = ""
	}
	if ok && !bootstrap.SameHost(host, f.Here) {
		// The shell names another host, as after ssh to a host whose
		// shell writes OSC 7: this is Console's MOSEY_FROM.
		return Launch{Args: desktop, From: f.Cwd}
	}
	if host != "" && !strings.EqualFold(host, bootstrap.LocalDestination) {
		// The shell names this machine.
		return Launch{Args: desktop, Dir: dir}
	}
	// The shell names no host, or "localhost": it is on the host that
	// the session or a nested client reached, or here.
	far := ""
	switch {
	case hostname.Valid(f.FarRemote):
		far = f.FarRemote
	case f.Remote != "" && !strings.HasPrefix(f.Remote, "-"):
		far = f.Remote
	}
	if f.Container != "" {
		dir = ""
	}
	if far == "" {
		return Launch{Args: desktop, Dir: dir}
	}
	return remote(far, dir)
}

// remote is the launch for the host far, in dir if it is not "". A host
// that is a plain hostname goes in MOSEY_FROM, so that dir is implicit:
// if it is gone, the session starts in home (§9.2.4). Another host, such
// as user@host, goes on the command line, and the session starts in home.
func remote(far, dir string) Launch {
	if dir != "" && hostname.Valid(far) {
		from := "file://" + far + (&url.URL{Path: dir}).EscapedPath()
		if h, d, ok := bootstrap.ParseFrom(from); ok && h == far && d == dir {
			return Launch{Args: desktop, From: from}
		}
	}
	// After "--", mosey reads ssh's options and then DESTINATION; far
	// does not start with "-", so it is DESTINATION (bootstrap.md §2).
	return Launch{Args: []string{"-new", "--", far}}
}

// through is the launch for a new window on B through the jump host A
// (jump.md §14.4): `-J USER@HOST:PORT -new [-dir DIR] -- [OPTIONS] B`.
// The new process makes its own jump connection to A (§5). It gets no
// MOSEY_FROM, which names a host and no chain. OPTIONS are B's own ssh
// options, so they go after "--": a -l, -p, -i or -o given for B still
// applies to B, and -F applies to the hop too, as in OpenSSH (ssh.md
// §3.10). The hop is in the form of sshconfig.Hop.String, which puts an
// IPv6 host in brackets: the ssh:// form takes no brackets
// (sshconfig.ParseProxyJump).
//
// After a hand-up, A's request named B. So the hop must read back as
// itself, the options must read as ssh options after the -J and give
// no other jump host, and B must start with no "-", or there is no
// window: the new process must read each word as this one meant it.
func through(c Chain, f Facts) Launch {
	if c.Hop.Host == "" || c.Hop.User == "" || c.Hop.Port < 1 || c.Hop.Port > 65535 {
		return Launch{Refused: "the jump host's user and port are not known"}
	}
	hop := c.Hop.String()
	if hops, err := sshconfig.ParseProxyJump(hop); err != nil || len(hops) != 1 || hops[0] != c.Hop {
		return Launch{Refused: fmt.Sprintf("the jump host %q does not read back as itself", hop)}
	}
	if c.Destination == "" || c.Destination[0] == '-' {
		return Launch{Refused: fmt.Sprintf("the destination %q is not one", c.Destination)}
	}
	if !ownOptions(hop, c.Options, c.Destination) {
		return Launch{Refused: fmt.Sprintf("the options %q for %s do not read back as themselves", c.Options, c.Destination)}
	}
	args := []string{"-J", hop, "-new"}
	if dir, ok := onB(c, f); ok {
		args = append(args, "-dir", dir)
	}
	args = append(args, "--")
	args = append(args, c.Options...)
	return Launch{Args: append(args, c.Destination)}
}

// ownOptions says whether opts, after "--" and before dest, read in the
// new process as this one means them (bootstrap.md §2): the split ends
// them just before dest, they parse after the -J of hop, and they keep
// each word, with no other -J, ProxyJump or ProxyCommand.
func ownOptions(hop string, opts []string, dest string) bool {
	words := append(slices.Clip(opts), dest)
	if split, rest := bootstrap.SplitSSHOptions(words); len(split) != len(opts) || len(rest) != 1 {
		return false
	}
	o, err := bootstrap.ParseSSHOptions(append([]string{"-J", hop}, opts...))
	if err != nil || len(o.Args) < 2 {
		return false
	}
	own := o.Args[2:]
	if o.Agent != 0 {
		own = append(slices.Clip(own), "-"+string(o.Agent))
	}
	return slices.Equal(own, opts) && slices.Equal(sshconfig.OwnArgs(o.Args), o.Args[2:])
}

// onB is the OSC 7 path when its host is B (jump.md §14.4): no host or
// localhost, which name the shell's own machine, B's name as the server
// measured it, or B's host as named. A nested client's shell, or a
// container's, is not on B, or its path need not exist there.
func onB(c Chain, f Facts) (string, bool) {
	host, dir, ok := bootstrap.ParseFrom(f.Cwd)
	if !ok || f.Container != "" || hostname.Valid(f.FarRemote) {
		return "", false
	}
	if bootstrap.SameHost(host, f.Server) || bootstrap.SameHost(host, hostOf(c.Destination)) {
		return dir, true
	}
	return "", false
}

// hostOf is the host in a destination as the user types it: user@host or
// ssh://[user@]host[:port] (bootstrap.md §2). An alias is its own host.
func hostOf(d string) string {
	rest, uri := strings.CutPrefix(d, "ssh://")
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		rest = rest[i+1:]
	}
	if uri {
		rest = strings.TrimSuffix(rest, "/")
		if h, _, err := net.SplitHostPort(rest); err == nil {
			rest = h
		}
	}
	return rest
}
