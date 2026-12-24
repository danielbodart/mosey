package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/nocore"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/sshclient"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/userenv"
)

// usage is the -h text, in Simplified Technical English (ASD-STE100):
// short sentences, one meaning for each word (Dan, 2026-11-18). The
// detail is in README.md and docs/spec/bootstrap.md §2.
var usage = usageText(localSessions)

// guiUsage is the -h text of a frontend that shows the hosts list for
// -list (HostsFrontend): moseygui (ui.md §7.1).
var guiUsage = guiUsageText(localSessions)

// guiUsageText is moseygui's -h text. Without local sessions (Windows)
// every command but the hosts list names a HOST, as for mosey
// (usageText): the hosts list is of this machine, and needs no server
// on it.
func guiUsageText(local bool) string {
	if !local {
		return usageHead + usageClient + guiBare + guiList + usageTail + usageOptions +
			"\nThis moseygui is a client only. Give a HOST that runs Linux or macOS.\n"
	}
	return usageHead + usageLocal + guiList + usageKill + usageTail + usageLocalOption + usageOptions
}

// guiBare is the Windows moseygui with no HOST (hostsFrontend).
const guiBare = "  moseygui           Show your hosts in a window, as -list does.\n"

const guiList = "  moseygui -list     Show your hosts in a window. Click a host to see its sessions.\n"

// usageText is mosey's -h text. Without local sessions (Windows) every
// command names a HOST, as refuseLocal makes it [D: Dan, 2026-12-24].
// parseArgs takes the options before HOST, so the HOST is last.
func usageText(local bool) string {
	if !local {
		return usageHead + usageClient + usageTail + usageOptions +
			"\nThis mosey is a client only. Give a HOST that runs Linux or macOS.\n"
	}
	return usageHead + usageLocal + "  mosey -list        Show your sessions.\n" + usageKill + usageTail + usageLocalOption + usageOptions
}

const usageHead = `mosey: a remote terminal for bad networks.

Usage:
  mosey [OPTIONS] [HOST] [COMMAND]

`

const usageLocal = `  mosey              Open a session on this computer.
  mosey HOST         Open a session on HOST. mosey connects with its own SSH.
  mosey HOST CMD     Run CMD on HOST. The session stops when CMD stops.
  mosey -s NAME      Open the session NAME. If it does not exist, make it.
  mosey -new         Make a new session.
`

const usageKill = `  mosey -kill NAME   Stop the session NAME.
`

// usageClient is the commands of a mosey with no local sessions.
const usageClient = `  mosey HOST              Open a session on HOST. mosey connects with its own SSH.
  mosey HOST CMD          Run CMD on HOST. The session stops when CMD stops.
  mosey -s NAME HOST      Open the session NAME on HOST. If it does not exist, make it.
  mosey -new HOST         Make a new session on HOST.
  mosey -list HOST        Show your sessions on HOST.
  mosey -kill NAME HOST   Stop the session NAME on HOST.
`

const usageTail = `
To detach, close the terminal. To return, run the same command again.
To stop a session, type "exit" in its shell.
A detached session stops after 7 days.

Options:
  -dir DIR        Start a new session in DIR.
  -type TEXT      Type TEXT into a new session, then Enter.
`

const usageOptions = `  -a / -A         Do not send / send your ssh agent.
  -J HOST         Connect through the jump host HOST, as ssh -J.
  -predict M      Show your typing before the host echoes it: adaptive, always or never.
  -- OPTIONS      Use ssh options -o -p -l -i -F -J. Put them before HOST.
`

const usageLocalOption = `  -close-if-idle  End a local session when the terminal closes, if its shell is idle.
`

// Options are what a binary that runs mosey gives Main.
type Options struct {
	// Version is the build's, which cmd/mosey has from scripts/build.sh;
	// a plain go build says "dev" rather than claim a release.
	Version string
	// Frontend is where the client's session is drawn and typed into. Nil
	// is the terminal mosey was started in.
	Frontend Frontend
	// Server, if set, is the file of the mosey that runs the server's
	// roles for this client, in place of this binary: a local session's
	// launcher, and what an upload (D7) copies. Main then refuses to run
	// a role itself. moseygui sets it on Linux to the static mosey next to
	// it (G4 in docs/plans/gui-and-platforms.md): moseygui is built with
	// cgo, and with cgo the sandbox cannot apply its filters to every
	// thread (syscall.AllThreadsSyscall gives ENOTSUP), so it fails closed.
	Server string
}

// Frontend is a session's user interface other than the terminal mosey
// was started in: a GUI's window (spike S8). Open is called once, when the
// session is about to start, after the command line has been read and
// everything that prints to stdout (-h, -list) is done.
type Frontend interface {
	// Open returns the terminal the session takes its keys and size from,
	// and the painter it draws with. The terminal is closed after the
	// session if it is an io.Closer.
	Open() (terminal.Terminal, client.Painter, error)
}

// SurfaceFrontend is a Frontend that also draws the UI's surfaces: the
// optional client.SurfacePainter of ui.md §9. Only with one does the
// client offer the channel type ui [G20 (10)]. The terminal mosey was
// started in has none, so plain mosey never offers ui.
type SurfaceFrontend interface {
	Frontend
	// SurfacePainter is called once, after Open.
	SurfacePainter() client.SurfacePainter
}

// HostsFrontend is a Frontend that shows the hosts list for -list, in
// place of the table of sessions on stdout: moseygui (ui.md §7.1) [D:
// Dan, 2026-12-16: the hosts list starts only on request]. A GUI that a
// desktop starts has no stdout to read the table from.
type HostsFrontend interface {
	Frontend
	// ShowHosts shows the hosts list, with no session, and returns when
	// the user closes it. Main calls it in place of Open.
	ShowHosts() error
}

// hostsFrontend is f as a HostsFrontend when c is -list and f shows the
// hosts list, or nil. The hosts list is of this machine, so a
// DESTINATION or an ssh option with it is a usage error, not something
// to ignore.
//
// Where the OS runs no server (local is false: Windows), a bare command
// with no HOST shows the hosts list too, as -list does [D: Dan,
// 2026-12-24]: there is no session on this machine to open, and a start
// from the Start menu gives no arguments. With local sessions, a bare
// moseygui opens a session on this machine, as before.
func hostsFrontend(c cli, f Frontend, local bool) (HostsFrontend, error) {
	hf, ok := f.(HostsFrontend)
	if !ok || !(c.list || !local && bareLocal(c)) {
		return nil, nil
	}
	if c.typedDestination || slices.Contains(c.uncarried, "--") {
		return nil, &bootstrap.UsageError{Msg: "moseygui: -list shows the hosts of this computer. Do not give a HOST or ssh options with it."}
	}
	return hf, nil
}

// bareLocal says c is a plain command for this machine: no HOST, no
// session named or made, no -kill, no command, and no -dir or -type.
func bareLocal(c cli) bool {
	return c.ssh.Local() && !c.typedDestination && c.attach == bootstrap.AttachAuto &&
		c.name == "" && c.kill == "" && c.command == "" &&
		(c.dir == "" || c.dirImplicit) && c.typ == "" && !slices.Contains(c.uncarried, "--")
}

// Asker is a Frontend that puts D7's copy question itself (bootstrap.md
// §4.7.5), in place of a line on stderr and stdin: moseygui, which may
// have no terminal (ui.md §7.4) [D: Dan, 2026-12-16, option A]. Its
// answer is the line that the user would type, so the client records a
// yes as it does for the terminal's.
type Asker interface {
	Frontend
	Ask(question string) (string, error)
}

// askOf is how the client asks D7's question with the frontend f.
func askOf(f Frontend) func(question string) (string, error) {
	if a, ok := f.(Asker); ok {
		return a.Ask
	}
	// The terminal is still cooked when D7 asks (bootstrap.md §4.7.5),
	// and Open has made sure stdin is one.
	return client.AskLine(os.Stdin, os.Stderr)
}

// Passphraser is a Frontend that asks for a key file's passphrase itself
// (ssh.md §4.3.2): moseygui, which may have no terminal (ui.md §7.5). The
// caller zeroes what it gives back; an empty passphrase declines the key.
type Passphraser interface {
	Frontend
	Passphrase(ctx context.Context, prompt string) ([]byte, error)
}

// promptsOf is how mosey's own SSH asks the user with the frontend f
// (ssh.md §4.3.2, §4.3.4). A Passphraser asks itself, unless
// SSH_ASKPASS_REQUIRE sends the prompt to the askpass program [D: Claude,
// 2026-12-19: PLAN D17, zenity-compatible prompts]. Any other frontend
// asks on the controlling terminal, or through the askpass program by
// ssh's rules. AddKeysToAgent's ask goes the same way: through a
// Passphraser that is an Asker as D7's question goes, else on /dev/tty,
// never on stdin.
func promptsOf(f Frontend, ce clientEnv) sshclient.Prompts {
	if p, ok := f.(Passphraser); ok {
		var ask func(string) (string, error)
		if a, ok := f.(Asker); ok {
			ask = a.Ask
		}
		return frontendPrompts(p.Passphrase, ask, ce)
	}
	ap := client.Askpass{Program: ce.askpass.Program, Environ: ce.environ}
	pass := func(ctx context.Context, prompt string) ([]byte, error) {
		if client.UseAskpass(ce.askpass, true) {
			return ap.Passphrase(ctx, prompt)
		}
		b, err := client.TTYPassphrase(ctx, prompt)
		if errors.Is(err, client.ErrNoTerminal) && client.UseAskpass(ce.askpass, false) {
			return ap.Passphrase(ctx, prompt)
		}
		return b, err
	}
	onTTY := addKeyAsk(client.TTYAsk)
	ask := func(ctx context.Context, q string) (bool, error) {
		if client.UseAskpass(ce.askpass, true) {
			return ap.Confirm(ctx, q)
		}
		ok, err := onTTY(ctx, q)
		if errors.Is(err, client.ErrNoTerminal) && client.UseAskpass(ce.askpass, false) {
			return ap.Confirm(ctx, q)
		}
		return ok, err
	}
	return sshclient.Prompts{Passphrase: pass, Ask: ask}
}

// keys are the key files that a passphrase unlocked, and the declined
// ones, for the life of the process (ssh.md §4.3.1): moseygui's sessions
// lists and its sessions share them.
var keys = sshclient.NewKeyStore()

// ownSSH is mosey's own SSH, the only SSH (D6 as amended 2026-12-03), with
// the process's keys and the frontend's prompts.
func ownSSH(ce clientEnv, h userenv.Host, p sshclient.Prompts) sshclient.Transport {
	t := sshclient.OS(sshconfig.OSEnv(sshEnv(ce, h)), ce.agent, ce.environ).WithPrompts(p)
	t.Keys = keys
	return t
}

// frontendPrompts are the prompts of a frontend that asks itself, pass
// for the passphrase and ask for the add-key question, or nil for none
// (moseygui). With SSH_ASKPASS_REQUIRE force, or prefer with a display,
// the askpass program asks instead (ssh.md §4.3.4): the frontend counts
// as a terminal there, as it asks on one or on a surface of its own.
func frontendPrompts(pass func(ctx context.Context, prompt string) ([]byte, error), ask func(string) (string, error), ce clientEnv) sshclient.Prompts {
	if pass == nil {
		return sshclient.Prompts{}
	}
	if client.UseAskpass(ce.askpass, true) {
		ap := client.Askpass{Program: ce.askpass.Program, Environ: ce.environ}
		return sshclient.Prompts{Passphrase: ap.Passphrase, Ask: ap.Confirm}
	}
	p := sshclient.Prompts{Passphrase: pass}
	if ask != nil {
		// A frontend that asks itself shows a [y/N] question with No as
		// its default (ui.md §7.5).
		p.Ask = addKeyAsk(func(_ context.Context, q string) (string, error) { return ask(q) })
	}
	return p
}

// addKeyAsk is AddKeysToAgent's ask question, put with ask (ssh.md
// §4.3.3): a terminal question that defaults to no, so only y or yes, in
// any case, agrees [D: Dan, 2026-12-19]. moseygui shows a question that
// ends in [y/N] with No as its primary button (ui.md §7.5).
func addKeyAsk(ask func(ctx context.Context, q string) (string, error)) func(ctx context.Context, q string) (bool, error) {
	return func(ctx context.Context, q string) (bool, error) {
		a, err := ask(ctx, "mosey: "+q+" [y/N] ")
		if err != nil {
			return false, err
		}
		a = strings.ToLower(strings.TrimSpace(a))
		return a == "y" || a == "yes", nil
	}
}

// usageOf is the -h text for the frontend f.
func usageOf(f Frontend) string {
	if _, ok := f.(HostsFrontend); ok {
		return guiUsage
	}
	return usage
}

// surfacesOf is f's painter of surfaces, or nil when f draws none.
func surfacesOf(f Frontend) client.SurfacePainter {
	if sf, ok := f.(SurfaceFrontend); ok {
		return sf.SurfacePainter()
	}
	return nil
}

// Main is the mosey command: the server roles (--serve), or the client.
// It returns the exit status; a server role exits by itself.
//
// args and environ are os.Args and os.Environ, and h the host facts,
// which main reads and nothing else does (AGENTS.md, Style). Each is
// parsed here once, into the typed values the packages below take: the
// arguments by parseArgs or the role, the environment by parseClientEnv
// or, for a role, the parse of each concern it needs (userenv,
// server.ParseEnv, sandbox.ParseAction). Each package gets only the host
// facts it needs.
func Main(args, environ []string, h userenv.Host, o Options) int {
	e := userenv.New(environ)
	// Once, here, and handed to whatever starts a program or reads mosey's
	// own file: on Android a linker may stand in front of mosey
	// (internal/startup).
	self, args := startup.Detect(runtime.GOOS, h.Executable, h.Dir, args)
	if len(args) > 1 {
		if role, ok := serveRole(args[1]); ok {
			if o.Server != "" {
				fmt.Fprintf(os.Stderr, "mosey: this binary runs no server roles: %s does\n", o.Server)
				return client.StatusFailed
			}
			runServer(o, role, self, args[1:], e, h)
			return 0
		}
	}
	return runClient(o, clientSelf(o, self), args[1:], e, h)
}

// clientSelf is the mosey the client runs as a local session's server
// and uploads: Options.Server if set, otherwise this binary.
func clientSelf(o Options, self startup.Process) startup.Process {
	if o.Server != "" {
		return startup.Process{Path: o.Server}
	}
	return self
}

// cli is the client's command line, parsed (bootstrap.md §2).
type cli struct {
	ssh         bootstrap.SSH
	upload      client.UploadMode
	predict     predict.Mode
	showVersion bool
	// help is -h or -help: the usage on stdout, and nothing
	// started (bootstrap.md §2).
	help bool
	// attach and name are which session (bootstrap.md §9.2): AttachAuto
	// for a plain mosey DEST, AttachName and the name for -s, AttachNew
	// for -new. list is -list and kill -kill's name (§9.4, §9.5).
	attach bootstrap.Attach
	name   string
	list   bool
	kill   string
	// dir and typ are -dir and -type, for a session this command
	// creates (§9.2.3).
	dir, typ string
	// dirImplicit says dir is the client's own choice, not -dir
	// (bootstrap.md §9.2.4).
	dirImplicit bool
	// closeIfIdle is -close-if-idle: end a local session on SIGHUP/SIGTERM
	// if its shell is idle (bootstrap.md §2.2).
	closeIfIdle bool
	// command is the words after DESTINATION, joined with spaces as ssh
	// joins them, run in place of the interactive shell of a session this
	// command creates (§2, §9.2.3); "" is none.
	command string
	// completion is -completion's shell: its completion script is printed,
	// and nothing started.
	completion string
	// typedDestination says DESTINATION was on the command line, not
	// this machine or MOSEY_FROM's host by default: only a typed one is
	// handed up (jump.md §12.1).
	typedDestination bool
	// uncarried are the flags and options given that a hand-up does not
	// carry (jump.md §12.1): with any, the command nests.
	uncarried []string
}

// uncarriedFlags are the client's flags that a hand-up does not carry
// (jump.md §12.1): an option from A must not change how the client
// authenticates or what it runs locally.
var uncarriedFlags = []string{"A", "a", "remote", "upload", "predict", "J", "close-if-idle"}

// clientFlags are the client's flags that parseArgs reads into something
// other than cli itself.
type clientFlags struct {
	upload, prediction *string
	agent              agentFlag
	fresh              *bool
	// jump is each -J, in order: more than one is refused, as among the
	// ssh options (bootstrap.md §2).
	jump jumpFlag
}

// newFlags is the client's flag set, writing into c and the clientFlags it
// returns. It is a function of its own so that -completion lists the very
// flags parseArgs takes, and the completion scripts cannot drift from them.
func newFlags(c *cli) (*flag.FlagSet, *clientFlags) {
	var f clientFlags
	flags := flag.NewFlagSet("mosey", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // runClient prints the error and usage once
	flags.Usage = func() {}
	// No -remote is D7: whatever mosey the host has, PATH's or the installed
	// copy, and a copy over only if it has none (bootstrap.md §4.7).
	flags.StringVar(&c.ssh.Server, "remote", "", "the remote mosey `binary`, run as PATH --serve")
	f.upload = flags.String("upload", string(client.UploadAsk), "copy mosey to a host without it: ask, yes or no")
	f.prediction = flags.String("predict", predict.Adaptive.String(), "show typing before the echo: adaptive, always or never")
	flags.Var(f.agent.letter('A'), "A", "forward the agent, as ssh -A")
	flags.Var(f.agent.letter('a'), "a", "do not forward the agent, as ssh -a")
	flags.Var(&f.jump, "J", "connect through the jump `HOST`, as ssh -J")
	flags.BoolVar(&c.showVersion, "version", false, "print the version")
	flags.StringVar(&c.name, "s", "", "attach to, take over or start the session called `NAME`")
	f.fresh = flags.Bool("new", false, "start a new session, with a generated name")
	flags.BoolVar(&c.list, "list", false, "list the sessions on DESTINATION")
	flags.StringVar(&c.kill, "kill", "", "end the session called `NAME`")
	flags.StringVar(&c.dir, "dir", "", "start a new session's shell in `DIR`")
	flags.StringVar(&c.typ, "type", "", "type `TEXT` and Enter into a new session's shell")
	flags.BoolVar(&c.closeIfIdle, "close-if-idle", false, "end a local session on SIGHUP if its shell is idle")
	flags.StringVar(&c.completion, "completion", "", "print the completion script for `SHELL`: bash, zsh or fish")
	return flags, &f
}

// parseArgs reads `mosey [-remote PATH] [-upload MODE]
// [-A | -a] [-J HOPS] [-predict MODE] [-- SSH-OPTION...] DESTINATION [COMMAND
// [ARG...]]`. Every plain word belongs to the client (D7): the destination
// is the first one, whatever it is called, and localhost is this machine,
// with no ssh (bootstrap.md §2.2); every word after it is the command's,
// untouched. No DESTINATION is localhost. o is where the terminal started
// the client, for the directory of a session it creates (§9.2.4).
func parseArgs(args []string, o origin) (cli, error) {
	var c cli
	flags, f := newFlags(&c)
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		c.help = true
		return c, nil
	} else if err != nil {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: " + err.Error()}
	}
	mode, err := client.ParseUploadMode(*f.upload)
	if err != nil {
		return cli{}, err
	}
	c.upload = mode
	if c.predict, err = predict.ParseMode(*f.prediction); err != nil {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -predict: " + err.Error()}
	}
	if c.showVersion {
		return c, nil
	}
	// -completion, like -version, starts nothing and so needs no
	// DESTINATION; an empty or unknown shell is a mistake.
	if flagGiven(flags, "completion") {
		if !slices.Contains(completionShells, c.completion) {
			return cli{}, &bootstrap.UsageError{Msg: fmt.Sprintf("mosey: -completion %q: the shell is one of %s", c.completion, strings.Join(completionShells, ", "))}
		}
		return c, nil
	}
	named, kill := c.name != "" || flagGiven(flags, "s"), c.kill != "" || flagGiven(flags, "kill")
	if n := btoi(named) + btoi(*f.fresh) + btoi(c.list) + btoi(kill); n > 1 {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -s, -new, -list and -kill exclude each other"}
	}
	for _, n := range []struct {
		flag, name string
		given      bool
	}{{"-s", c.name, named}, {"-kill", c.kill, kill}} {
		if n.given && !bootstrap.ValidSessionName(n.name) {
			return cli{}, &bootstrap.UsageError{Msg: fmt.Sprintf("mosey: %s %q: a session name is 1 to 32 letters, digits, '-', '_' and '.', starting with a letter or digit", n.flag, n.name)}
		}
	}
	// -dir and -type say how a session starts, so they go with the
	// commands that may start one (§2, §9.2.3). Empty is not given.
	if (c.dir != "" || c.typ != "") && (c.list || kill) {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -dir and -type start a session, so they go with neither -list nor -kill"}
	}
	if c.closeIfIdle && (c.list || kill) {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -close-if-idle goes with neither -list nor -kill"}
	}
	if c.dir != "" && !bootstrap.ValidDir(c.dir) {
		return cli{}, &bootstrap.UsageError{Msg: fmt.Sprintf("mosey: -dir: at most %d bytes of text with no control character", bootstrap.MaxStartText)}
	}
	if c.typ != "" && !bootstrap.ValidType(c.typ) {
		return cli{}, &bootstrap.UsageError{Msg: fmt.Sprintf("mosey: -type: at most %d bytes of text with no control character but tab", bootstrap.MaxStartText)}
	}
	switch {
	case named:
		c.attach = bootstrap.AttachName
	case *f.fresh:
		c.attach = bootstrap.AttachNew
	default:
		c.attach = bootstrap.AttachAuto
	}
	// The flag parser stops at the first plain word, or after a --; what
	// follows a -- is ssh's options up to DESTINATION, found by ssh's own
	// getopt rules (bootstrap.md §2). Without a --, the first word left
	// is DESTINATION itself. The options are read first: an option mosey
	// does not take (-L 80:x:80) is the mistake to name, not what the split
	// made of the words after it.
	sshArgs, rest := bootstrap.SplitSSHOptions(flags.Args())
	flags.Visit(func(fl *flag.Flag) {
		if slices.Contains(uncarriedFlags, fl.Name) {
			c.uncarried = append(c.uncarried, "-"+fl.Name)
		}
	})
	if len(sshArgs) > 0 {
		c.uncarried = append(c.uncarried, "--")
	}
	c.typedDestination = len(rest) > 0
	// mosey's own -J is the first ssh option (bootstrap.md §2), so a -J
	// or a ProxyCommand after -- meets ssh.md §3.10's rules after it.
	var jumps []string
	for _, j := range f.jump {
		jumps = append(jumps, "-J", j)
	}
	opts, err := bootstrap.ParseSSHOptions(append(jumps, sshArgs...))
	if err != nil {
		return cli{}, err
	}
	// The ssh options decide whether localhost is this machine: through a
	// jump host it is the jump host's loopback (§2.2).
	c.ssh.Options = opts
	if len(rest) == 0 && (opts.Jump || opts.HasJ()) {
		// A jump to nowhere: not a jump to this machine (jump.md §9), and
		// not to the jump host's loopback or MOSEY_FROM's host either. A
		// -o ProxyJump counts as a -J does: ssh refuses both with no
		// destination.
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -J needs a destination"}
	}
	if len(rest) == 0 {
		// No DESTINATION is this machine, as with tmux (Dan, 2026-11-18,
		// reversing 2026-11-16; bootstrap.md §2.2): the same as localhost.
		rest = []string{bootstrap.LocalDestination}
		// Unless the terminal opened this window from a tab on another
		// host, and said so in MOSEY_FROM (§9.2.4): then that host, in
		// that tab's directory. -close-if-idle, for local sessions only,
		// is ignored there rather than refused.
		if host, dir, ok := o.remote(); ok && c.dir == "" && !c.list && !kill {
			rest = []string{host}
			c.dir, c.dirImplicit, c.closeIfIdle = dir, true, false
		}
	}
	c.ssh.Destination = rest[0]
	if len(rest) > 1 {
		if err := c.setCommand(rest[1:], kill); err != nil {
			return cli{}, err
		}
	}
	if c.ssh.Local() {
		// localhost is this machine, with no ssh (bootstrap.md §2.2): a
		// flag that only says what to copy to a host over ssh is a mistake
		// here, not something to ignore.
		if flagGiven(flags, "upload") {
			return cli{}, &bootstrap.UsageError{Msg: "mosey: -upload has no use with " + bootstrap.LocalDestination + ", which runs without ssh"}
		}
		// With no -dir, a new local session starts where the client was
		// started, as tmux's new-session does (§9.2.4).
		if c.dir == "" && !c.list && !kill && o.wd != "" {
			c.dir, c.dirImplicit = o.wd, true
		}
	} else if c.closeIfIdle {
		return cli{}, &bootstrap.UsageError{Msg: "mosey: -close-if-idle is for local sessions only"}
	}
	// ssh's last-wins rule: options after -- come after mosey's own flags.
	if c.ssh.Options.Agent == 0 {
		c.ssh.Options.Agent = byte(f.agent)
	}
	if err := c.ssh.Check(); err != nil {
		return cli{}, err
	}
	return c, nil
}

// setCommand takes the words after DESTINATION as the command (bootstrap.md
// §2, §9.2.3): joined with single spaces, as ssh joins them, for the
// user's shell to read with -c. A plain mosey DEST COMMAND stays auto, with
// the command: the launcher returns to a detached session started with
// that same command, or starts one running it (PLAN D8, option C).
func (c *cli) setCommand(words []string, kill bool) error {
	switch {
	case c.list || kill:
		return &bootstrap.UsageError{Msg: "mosey: a command starts a session, so it goes with neither -list nor -kill"}
	case c.typ != "":
		return &bootstrap.UsageError{Msg: "mosey: -type and a command both say what to run; give one"}
	}
	c.command = strings.Join(words, " ")
	if !bootstrap.ValidCommand(c.command) {
		return &bootstrap.UsageError{Msg: fmt.Sprintf("mosey: the command: at most %d bytes of text with no control character but tab", bootstrap.MaxStartText)}
	}
	return nil
}

// flagGiven says whether name was on the command line, even with an empty
// value.
func flagGiven(f *flag.FlagSet, name string) bool {
	given := false
	f.Visit(func(fl *flag.Flag) { given = given || fl.Name == name })
	return given
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// jumpFlag is mosey's -J, each value in order. Go's flag package would
// keep only the last; ParseSSHOptions refuses a second one with ssh's
// message (ssh.md §3.10).
type jumpFlag []string

func (j *jumpFlag) String() string { return "" }
func (j *jumpFlag) Set(v string) error {
	*j = append(*j, v)
	return nil
}

// agentFlag is -A and -a together, so the last one given wins, as in ssh.
type agentFlag byte

type agentLetter struct {
	f *agentFlag
	l byte
}

func (a *agentFlag) letter(l byte) agentLetter { return agentLetter{a, l} }

func (a agentLetter) String() string   { return "" }
func (a agentLetter) IsBoolFlag() bool { return true }
func (a agentLetter) Set(v string) error {
	if v != "true" {
		return errors.New("takes no value")
	}
	*a.f = agentFlag(a.l)
	return nil
}

func runClient(o Options, self startup.Process, args []string, e userenv.Environ, h userenv.Host) int {
	ce := parseClientEnv(e)
	c, err := parseArgs(args, newOrigin(ce.from, h))
	var hosts HostsFrontend
	if err == nil {
		hosts, err = hostsFrontend(c, o.Frontend, localSessions)
	}
	if err != nil {
		var u *bootstrap.UsageError
		if errors.As(err, &u) {
			fmt.Fprintln(os.Stderr, u.Msg)
		}
		fmt.Fprint(os.Stderr, usageOf(o.Frontend))
		return client.StatusUsage
	}
	c.ssh.Self = self
	c.ssh.Environ = ce.environ
	// mosey's own SSH is the only SSH (D6 as amended 2026-12-03).
	c.ssh.Transport = ownSSH(ce, h, promptsOf(o.Frontend, ce))
	if c.help {
		fmt.Print(usageOf(o.Frontend))
		return 0
	}
	if c.showVersion {
		fmt.Println(o.Version)
		return 0
	}
	if c.completion != "" {
		fmt.Print(completionScript(c.completion))
		return 0
	}
	if err := refuseLocal(c, localSessions, hosts != nil); err != nil {
		fmt.Fprintln(os.Stderr, err.Msg)
		fmt.Fprint(os.Stderr, usageOf(o.Frontend))
		return client.StatusUsage
	}
	// Before the one-shot key exists, and for the whole session after it:
	// no core dump and no reading by the user's other processes, since the
	// client holds the PSK, the transport keys and the roots
	// (threat-model.md §4.10, bootstrap.md §4.3).
	if err := nocore.Process(); err != nil {
		fmt.Fprintln(os.Stderr, "mosey: keeping the session's keys out of core dumps:", err)
		return client.StatusFailed
	}

	// On Unix, before raw mode, Ctrl-C's SIGINT is left to kill mosey
	// and ssh alike: nothing local needs restoring yet (bootstrap.md
	// §4.3).
	ctx, stop := signal.NotifyContext(context.Background(), endSignals...)
	defer stop()

	log, closeLog := clientLog(ce.dirs)
	defer closeLog()
	log.Info("starting", "version", o.Version, "destination", c.ssh.Destination, "attach", c.attach, "name", c.name, "list", c.list, "kill", c.kill, "command", c.command != "")

	if hosts != nil {
		// The hosts list, with no session (ui.md §7.1). Each sessions
		// list that it opens makes its own connection.
		if err := hosts.ShowHosts(); err != nil {
			log.Info("ended", "err", err)
			fmt.Fprintln(os.Stderr, "moseygui:", err)
			return client.StatusFailed
		}
		log.Info("ended")
		return 0
	}

	// In a session with a session socket, `mosey B` first asks the
	// attached client to take B through this host (G21, jump.md §12.1).
	if status, done := handUp(ctx, c, ce.ui, os.Stderr, log); done {
		return status
	}

	if c.list || c.kill != "" {
		var err error
		if c.list {
			err = client.List(ctx, client.ListOptions{SSH: c.ssh, Stdout: os.Stdout, Stderr: os.Stderr, Log: log})
		} else {
			err = client.Kill(ctx, client.KillOptions{SSH: c.ssh, Name: c.kill, Stdout: os.Stdout, Stderr: os.Stderr, Log: log})
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "mosey:", err)
			return client.ExitStatus(err)
		}
		return 0
	}

	tty, painter, err := openFrontend(o.Frontend)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mosey: the terminal:", err)
		return client.StatusFailed
	}
	defer closeTerminal(tty)
	var closeIfIdle func([16]byte, [8]byte)
	if c.closeIfIdle {
		closeIfIdle = func(sid [16]byte, cred [8]byte) {
			if err := closeLocalIfIdle(ce.dirs, h.UID, sid, cred); err != nil {
				log.Warn("close-if-idle", "err", err)
			}
		}
	}
	if len(ce.dropped) > 0 {
		log.Debug("environment not sent: values the line cannot carry", "names", ce.dropped)
	}
	err = client.Run(ctx, client.Options{
		SSH:          c.ssh,
		Version:      o.Version,
		Terminal:     tty,
		Painter:      painter,
		Surfaces:     surfacesOf(o.Frontend),
		Stderr:       os.Stderr,
		Log:          log,
		Capabilities: ce.caps,
		LineEnv:      ce.lineEnv,
		Agent:        ce.agent,
		Dirs:         ce.dirs,
		Host:         hostname.Claim(h.Name),
		Attach:       c.attach,
		Name:         c.name,
		Dir:          c.dir,
		DirImplicit:  c.dirImplicit,
		Type:         c.typ,
		Command:      c.command,
		Upload:       c.upload,
		Predict:      c.predict,
		CloseIfIdle:  closeIfIdle,
		Ask:          askOf(o.Frontend),
	})
	closeTerminal(tty)
	if err != nil && !errors.Is(err, context.Canceled) {
		// A detach says how to come back, and exits 0 (bootstrap.md §9.3);
		// a session found gone by R3 says so, and exits 1 (§9.2.2).
		log.Info("ended", "err", err)
		fmt.Fprintln(os.Stderr, "mosey:", err)
		return client.ExitStatus(err)
	}
	log.Info("ended")
	return 0
}

// refuseLocal is the usage error for a session on this machine where
// the OS runs no server (local is false: Windows), else nil. With no
// HOST, mosey is localhost, so a Windows user who gives no HOST reads
// what to give [D: Dan, 2026-12-24]. moseygui's hosts list (hostsList)
// is not refused: it reads this machine's files and runs no server, and
// each sessions list that it opens names its host (ui.md §7.1).
func refuseLocal(c cli, local, hostsList bool) *bootstrap.UsageError {
	if local || hostsList || !c.ssh.Local() {
		return nil
	}
	return &bootstrap.UsageError{Msg: "mosey: this computer runs no mosey server, so there is no session on it. Give a HOST: mosey HOST"}
}

// openFrontend opens f, or the terminal mosey was started in if f is nil;
// that one is drawn on by render, so its painter is nil.
func openFrontend(f Frontend) (terminal.Terminal, client.Painter, error) {
	if f == nil {
		tty, err := terminal.Open(os.Stdin, os.Stdout)
		if err != nil {
			return nil, nil, err
		}
		return tty, nil, nil
	}
	return f.Open()
}

// closeTerminal closes t if it can be closed. Closing twice is safe for
// terminal.TTY, which the session's end and runClient's defer both do.
func closeTerminal(t terminal.Terminal) {
	if c, ok := t.(io.Closer); ok {
		c.Close()
	}
}

// clientLog is the client's log file (bootstrap.md §7.4). It is never the
// terminal, which the session's screen owns once it is up; if the file
// cannot be opened the log is dropped, and the user told once.
func clientLog(d userenv.Dirs) (*slog.Logger, func()) {
	path, err := client.LogPath(d)
	if err == nil {
		var f *client.LogFile
		if f, err = client.OpenLog(path); err == nil {
			return slog.New(slog.NewTextHandler(f, nil)), func() { f.Close() }
		}
	}
	fmt.Fprintln(os.Stderr, "mosey: not logging:", err)
	return slog.New(slog.DiscardHandler), func() {}
}
