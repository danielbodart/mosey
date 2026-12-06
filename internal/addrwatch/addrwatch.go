package addrwatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
)

// readSize is the largest datagram one read takes [D: four times the
// kernel's NLMSG_GOODSIZE, at most 8 KiB, which bounds one rtnetlink
// notification]. A longer one is cut short, does not parse, and so is
// reported as a change.
const readSize = 32 << 10

// source is the platform's socket: Read gives one datagram and whether
// the kernel sent it. Close makes a blocked Read return.
type source interface {
	Read(b []byte) (n int, kernel bool, err error)
	Close() error
}

// errMissed is a source's report that the kernel dropped messages it had
// for the socket (ENOBUFS): one of them may have been a change.
var errMissed = errors.New("addrwatch: the kernel dropped messages")

// Watch starts to watch this machine's addresses and default routes. Each
// change puts a report on the channel, which holds at most one: a burst
// is one report, or two if the reader takes the first before the burst
// ends. The channel is closed when ctx is done, or if the socket fails,
// which the log says.
//
// It returns errors.ErrUnsupported where there is no watcher (anywhere but
// Linux), and the socket's error where one cannot be opened (an Android
// app, which may not bind a route socket). The caller then goes on
// without one.
func Watch(ctx context.Context, log *slog.Logger) (<-chan struct{}, error) {
	src, err := open()
	if err != nil {
		return nil, fmt.Errorf("opening a route socket: %w", err)
	}
	out := make(chan struct{}, 1)
	go run(ctx, src, out, log)
	return out, nil
}

// run reads src until ctx is done or a read fails, and reports each
// change on out without waiting for its reader.
func run(ctx context.Context, src source, out chan<- struct{}, log *slog.Logger) {
	defer close(out)
	defer src.Close()
	stop := context.AfterFunc(ctx, func() { src.Close() })
	defer stop()
	buf := make([]byte, readSize)
	for {
		n, kernel, err := src.Read(buf)
		switch {
		case errors.Is(err, errMissed):
			report(out)
		case err != nil:
			if ctx.Err() == nil {
				log.Warn("no longer watching for address changes", "err", err)
			}
			return
		case !kernel:
			// Another process on this machine may send to the socket;
			// only the kernel speaks for the network.
		case changed(buf[:n]):
			report(out)
		}
	}
}

// report puts one report on out unless one is already waiting.
func report(out chan<- struct{}) {
	select {
	case out <- struct{}{}:
	default:
	}
}
