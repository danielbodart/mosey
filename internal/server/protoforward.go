package server

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/jump"
)

// proto's half of forwarding (server.md §2.14 steps 1 and 6, jump.md
// §6.1): for each direct-tcp or direct-udp OPEN it sends the spawner a
// Forward, waits for the ForwardConn with the same id, and turns it into
// the ACCEPT's socket and address, or the RESET's reason. proto makes no
// socket and connects nothing itself (server.md §6.3).

// protoForwards matches proto's Forwards with the spawner's answers.
type protoForwards struct {
	send func(ipc.Forward) error
	log  *slog.Logger

	// sendMu orders the Forwards: an id is taken and sent under it, so
	// the spawner sees each id larger than the last (server.md §3.4) even
	// when the mux runs two OPENs' Accepts at once. A smaller id is a
	// violation that ends proto, and the session with it.
	sendMu sync.Mutex
	// last is the id of the last Forward, under sendMu.
	last uint32

	mu sync.Mutex
	// waiting is the Forwards that wait for their answer, and abandoned
	// those whose OPEN went away first: their answer's socket is closed
	// when it comes.
	waiting   map[uint32]chan ipc.ForwardConn
	abandoned map[uint32]bool
}

func newProtoForwards(send func(ipc.Forward) error, log *slog.Logger) *protoForwards {
	return &protoForwards{send: send, log: log, waiting: map[uint32]chan ipc.ForwardConn{}, abandoned: map[uint32]bool{}}
}

// dial is a jump.Dial: one Forward to the spawner for r, and its answer.
func (p *protoForwards) dial(ctx context.Context, r channel.Request) (jump.Dialed, error) {
	kind := ipc.ForwardTCP
	if r.Type == channel.TypeDirectUDP {
		kind = ipc.ForwardUDP
	}
	answer := make(chan ipc.ForwardConn, 1)
	// The answer can come as soon as the Forward is sent, so it waits
	// before the send. deliver takes only mu, never sendMu, so it is not
	// held up by a send.
	p.sendMu.Lock()
	p.last++
	id := p.last
	p.mu.Lock()
	p.waiting[id] = answer
	p.mu.Unlock()
	err := p.send(ipc.Forward{ID: id, Kind: kind, Port: r.Port, Host: r.Host})
	p.sendMu.Unlock()
	if err != nil {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
		return jump.Dialed{}, fmt.Errorf("asking the spawner for a forward: %w", err)
	}
	select {
	case a := <-answer:
		return forwardResult(a, kind)
	case <-ctx.Done():
		p.mu.Lock()
		defer p.mu.Unlock()
		select {
		case a := <-answer:
			// The answer came as the OPEN went: its socket is not used.
			if a.Conn != nil {
				a.Conn.Close()
			}
		default:
			delete(p.waiting, id)
			p.abandoned[id] = true
		}
		return jump.Dialed{}, ctx.Err()
	}
}

// deliver is the spawner's ForwardConn. An answer to no Forward proto sent
// is a bug in the spawner, a more trusted process, and an error (server.md
// §5.3); its socket is closed all the same.
func (p *protoForwards) deliver(a ipc.ForwardConn) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if w, ok := p.waiting[a.ID]; ok {
		delete(p.waiting, a.ID)
		w <- a
		return nil
	}
	if a.Conn != nil {
		a.Conn.Close()
	}
	if p.abandoned[a.ID] {
		delete(p.abandoned, a.ID)
		return nil
	}
	return fmt.Errorf("a ForwardConn for id %d, which no Forward asked for", a.ID)
}

// forwardResult is a ForwardConn as the ACCEPT's socket and address, or
// the error whose RESET reason server.md §2.14's table gives.
func forwardResult(a ipc.ForwardConn, kind ipc.ForwardKind) (jump.Dialed, error) {
	if a.Status == ipc.ForwardOK {
		if a.Conn == nil || !a.Addr.IsValid() {
			// ipc refuses a ForwardConn like this; a bug, all the same.
			if a.Conn != nil {
				a.Conn.Close()
			}
			return jump.Dialed{}, fmt.Errorf("a forward connected with no socket or address")
		}
		return jump.Dialed{Conn: forwardedSocket(a.Conn, kind), Reached: a.Addr}, nil
	}
	if a.Conn != nil {
		a.Conn.Close()
	}
	return jump.Dialed{}, forwardError(a.Status)
}

// forwardError is the error a channel.Accept gives for a status other than
// ForwardOK: its RESET reason is the one server.md §2.14's table gives.
func forwardError(st ipc.ForwardStatus) error {
	switch st {
	case ipc.ForwardNoHost:
		return &channel.ResetError{Reason: channel.ReasonNoHost}
	case ipc.ForwardForbidden:
		return &channel.ResetError{Reason: channel.ReasonForbidden}
	case ipc.ForwardRefused:
		return &channel.ResetError{Reason: channel.ReasonConnectRefused}
	case ipc.ForwardUnreachable:
		return &channel.ResetError{Reason: channel.ReasonUnreachable}
	case ipc.ForwardLimit:
		return channel.ErrLimit
	}
	return &channel.ResetError{Reason: channel.ReasonUnavailable}
}
