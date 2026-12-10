package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// goneLine is what the command on A prints when the client that took B
// has gone (jump.md §12.1). It is the only line hand-up prints: the
// choice between hand-up and nesting prints nothing (§15, §16 decision 3).
const goneLine = "mosey: the client that took B has gone; the session on B goes on"

// handUp tries hand-up for c, typed in a session whose socket is ui
// (jump.md §12.1). If done, the command is over and exits with status.
// Otherwise it runs nested, as with no hand-up. It writes nothing to
// stderr except the line for gone: a fallback is an optimisation not
// taken, so its reason goes only to log, at debug level (§15).
func handUp(ctx context.Context, c cli, ui userenv.UI, stderr io.Writer, log *slog.Logger) (status int, done bool) {
	req, ok := handupRequest(c, ui)
	if !ok {
		return 0, false
	}
	if len(c.uncarried) > 0 {
		log.Debug("not handing up: running nested", "reason", handup.ReasonOption, "options", strings.Join(c.uncarried, " "))
		return 0, false
	}
	o, err := handup.Ask(ctx, ui.Socket, req)
	switch {
	case ctx.Err() != nil:
		// Ctrl+C, SIGTERM or SIGHUP while it waited: Ask closed the
		// socket, so proto withdraws the request (§12.3). The command
		// exits 0 and prints nothing, as a client that detaches on a
		// signal does (bootstrap.md §9.3, its exit table): B's session,
		// if the client took it, goes on.
		log.Info("ended while waiting for the hand-up", "err", err)
		return 0, true
	case o.Nest:
		log.Debug("not handing up: running nested", "reason", o.Reason, "err", err)
		return 0, false
	case o.Gone:
		log.Info("the client that took the destination has gone", "err", err)
		fmt.Fprintln(stderr, goneLine)
		return client.StatusFailed, true
	}
	log.Info("handed up", "status", o.Status)
	return int(o.Status), true
}

// handupRequest is the request that c carries, and whether hand-up
// applies to c at all (jump.md §12.1): MOSEY_UI is an absolute path, a
// DESTINATION was typed and is not this machine, and the command is not
// -list or -kill (-version and -completion have returned already). A
// flag that hand-up does not carry is not checked here: the caller logs
// it as a reason.
func handupRequest(c cli, ui userenv.UI) (handup.Request, bool) {
	if ui.Socket == "" || !c.typedDestination || c.ssh.Local() || c.list || c.kill != "" {
		return handup.Request{}, false
	}
	r := handup.Request{Destination: c.ssh.Destination, Type: c.typ, Command: c.command}
	switch c.attach {
	case bootstrap.AttachName:
		r.Session = c.name
	case bootstrap.AttachNew:
		r.New = true
	}
	if !c.dirImplicit {
		r.Dir = c.dir
	}
	return r, true
}
