package handup

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/danielbodart/mosey/internal/uisock"
)

// Outcome is how `mosey B` on A goes on after it asked (jump.md §12.1).
type Outcome struct {
	// Nest says the command runs nested, as it would with no hand-up,
	// and prints nothing about it (§15). Reason says why, for the debug
	// log.
	Nest   bool
	Reason string
	// Gone says the client that took B went, and the one that came back
	// does not hold B (§12.3): the command prints one line and exits 1.
	Gone bool
	// Status is B's exit status when the command neither nests nor is
	// gone: the command exits with it [G21 (1)].
	Status uint8
}

// Ask sends r on the session socket at socket and waits for proto's
// answer (jump.md §12.1). Every way it ends is an Outcome; err, when not
// nil, is only the detail for the debug log, except ctx's error, which
// ends the wait: Ask then closes the socket, and proto withdraws the
// request (§12.3).
//
// A socket that cannot be reached, or that closes or sends a line that
// is not an answer before it answers, is a nest with ReasonSocket. After
// started, the same is Gone: the client already took B, so a nested
// session would be a second one, and the command cannot know B's status
// [choice: §12.1 does not say; proto closes so only when A's session
// ends, and then the shell has ended this command too].
func Ask(ctx context.Context, socket string, r Request) (Outcome, error) {
	line, err := MarshalLine(r)
	if err != nil {
		return Outcome{Nest: true, Reason: ReasonOption}, fmt.Errorf("writing the hand-up request: %w", err)
	}
	var dialer net.Dialer
	c, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		return Outcome{Nest: true, Reason: ReasonSocket}, fmt.Errorf("connecting to the session socket: %w", err)
	}
	defer c.Close()
	// Ctrl+C on A, or a SIGHUP, ends the wait; closing the socket tells
	// proto (§12.3).
	defer context.AfterFunc(ctx, func() { c.Close() })()
	if _, err := c.Write(line); err != nil {
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		return Outcome{Nest: true, Reason: ReasonSocket}, fmt.Errorf("sending the hand-up request: %w", err)
	}
	lines := uisock.NewLineReader(c)
	started := false
	for first := true; ; first = false {
		b, err := lines.Next()
		if err == nil && first && uisock.IsCapabilities(b) {
			// proto's first line on each connection lists its catalogs
			// for an A2UI owner (ui.md §5.4). Hand-up draws nothing, so
			// it skips the line. Anywhere else the line is not an answer.
			continue
		}
		var a Answer
		if err == nil {
			a, err = ParseAnswer(b)
		}
		if ctx.Err() != nil {
			return Outcome{}, ctx.Err()
		}
		if err != nil {
			err = fmt.Errorf("reading the answer on the session socket: %w", err)
			if started {
				return Outcome{Gone: true}, err
			}
			return Outcome{Nest: true, Reason: ReasonSocket}, err
		}
		switch a.State {
		case StateStarted:
			started = true
		case StateNest:
			if started {
				return Outcome{Gone: true}, errors.New("a nest answer after started")
			}
			return Outcome{Nest: true, Reason: a.Reason}, nil
		case StateExit:
			return Outcome{Status: a.Status}, nil
		case StateGone:
			return Outcome{Gone: true}, nil
		}
	}
}
