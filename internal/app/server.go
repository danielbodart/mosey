package app

// `mosey --serve` is the server, started over SSH by the client: with no
// role it is the launcher, which reads the client's line from stdin, starts
// the spawner in a session of its own, prints the credential on stdout and
// exits, so ssh can too. The spawner, `mosey --serve=spawner`, serves the
// session, re-executing this same binary as its sandboxed roles,
// `mosey --serve=proto` and `mosey --serve=emu` (D22, server.md §1), and
// starting the login shell through `mosey --serve=shell` (GO8). For each
// connection a client asks for through a jump, it starts
// `mosey --serve=forward` (G21). A
// launcher given a resume hands it to the session's spawner over its
// attach socket instead (D8), `mosey --serve=list` prints the user's
// sessions for `mosey -list`, and `mosey --serve=kill NAME` ends one for
// `mosey -kill`. None of it is for people to run.
//
// Server mode is a flag, not a word, so it can never collide with a host:
// `mosey server` connects to a host called server. Every plain word on the
// command line belongs to the client.
//
// One binary is both client and server, so the copy D7 sends over is the
// very file the client runs, and a host can carry on to the next hop with
// it.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/install"
	"github.com/danielbodart/mosey/internal/sandbox"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// ipcFD is the fd a role's IPC socket arrives on: the first of exec.Cmd.ExtraFiles.
const ipcFD = 3

// serveFlag selects server mode; serveFlag+"=ROLE" one of its roles.
const serveFlag = "--serve"

// serveRole reports whether arg selects server mode, and which role: ""
// for the launcher.
func serveRole(arg string) (role string, ok bool) {
	if arg == serveFlag {
		return "", true
	}
	if r, found := strings.CutPrefix(arg, serveFlag+"="); found {
		return r, true
	}
	return "", false
}

// runServer runs `mosey --serve[=role]`: args are the arguments, the
// --serve flag first, and e the environment main read, which each role
// parses once into what it needs. h is the host facts main read: each
// role takes only the facts it needs.
func runServer(o Options, role string, self startup.Process, args []string, e userenv.Environ, h userenv.Host) {
	if role == "protocol" || role == "install" {
		// Neither needs the executable's path, and install runs from a
		// file that is about to be renamed.
		runOneShot(role, args, userenv.ParseDirs(e), h.UID)
		return
	}
	if role == "shell" {
		// The spawner starts the login shell through this role, which
		// resets the signals and execs it (GO8). It starts nothing else.
		failServer(server.ExecShell(args[1:], e))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	// proto and emu log to stderr, a pipe the spawner reads into the
	// session log with a prefix of its own (server.md §6.4).
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if self.Path == "" && (role == "" || role == "spawner") {
		failServer(errors.New("cannot find this mosey's own file"))
	}
	var err error
	switch role {
	case "":
		err = (&server.Launcher{
			Stdin:  os.Stdin,
			Stdout: os.Stdout,
			Stderr: os.Stderr,
			Self:   self,
			Env:    server.ParseEnv(e, h.UID),
		}).Run(ctx)
		if err != nil {
			// Run has told the client and the user already.
			os.Exit(1)
		}
		return
	case "spawner":
		env := server.ParseEnv(e, h.UID)
		if h.UTF8Locale != nil {
			env.UTF8Locale = h.UTF8Locale()
		}
		err = server.RunSpawner(ctx, os.NewFile(ipcFD, "ipc"), server.SpawnerConfig{
			Self:    self,
			Version: o.Version,
			Env:     env,
		})
	case "proto":
		err = server.RunProto(ctx, os.NewFile(ipcFD, "ipc"), log, sandbox.ParseAction(e), h.Name)
	case "emu":
		err = server.RunEmu(ctx, os.NewFile(ipcFD, "ipc"), log, sandbox.ParseAction(e))
	case "forward":
		// One connection for proto, to the destination the spawner wrote
		// on fd 3, never in argv (G21, server.md §2.14). Its exit status
		// says whether it answered.
		os.Exit(server.RunForward(ctx, os.NewFile(ipcFD, "ipc"), log))
	case "list":
		// The user's sessions on this host, for mosey -list
		// (bootstrap.md §9.4).
		if err := server.List(os.Stdout, userenv.ParseDirs(e), h.UID); err != nil {
			failServer(err)
		}
		return
	case "kill":
		// mosey -kill NAME (bootstrap.md §9.5): the name is the next
		// argument. No such session has been said on stdout already.
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "mosey --serve=kill: one session name, please")
			os.Exit(2)
		}
		err := server.Kill(os.Stdout, userenv.ParseDirs(e), h.UID, args[1])
		if errors.Is(err, server.ErrNoSuchSession) {
			os.Exit(1)
		}
		if err != nil {
			failServer(err)
		}
		return
	default:
		fmt.Fprintf(os.Stderr, "mosey --serve: unknown role %q\n", role)
		os.Exit(2)
	}
	if errors.Is(err, errors.ErrUnsupported) {
		failServer(errors.New("the server runs on Linux and macOS only"))
	}
	if err != nil {
		failServer(err)
	}
}

// runOneShot runs the roles the probe and the upload run (D7,
// bootstrap.md §4.7): they start nothing and hold no secret.
func runOneShot(role string, args []string, dirs userenv.Dirs, uid int) {
	switch role {
	case "protocol":
		// The probe's question of ~/.local/bin/mosey: does it speak the
		// client's protocol? Its version does not matter (D8 V1,
		// bootstrap.md §4.7.2).
		fmt.Println(bootstrap.ProtocolAnswer(handshake.ProtocolVersion))
	case "install":
		// Run from the copy the client just uploaded, which puts itself
		// at ~/.local/bin/mosey (bootstrap.md §4.7.7).
		if err := install.Run(args[1:], dirs.Home, uid); err != nil {
			fmt.Fprintln(os.Stderr, "mosey --serve=install:", err)
			os.Exit(1)
		}
	}
}

func failServer(err error) {
	fmt.Fprintln(os.Stderr, "mosey --serve:", err)
	os.Exit(1)
}
