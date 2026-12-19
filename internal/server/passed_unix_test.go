//go:build linux || darwin

package server

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
)

// controlPair is the spawner's and proto's ends of a C.
func controlPair(t *testing.T) (spawnerEnd, protoEnd *ipc.Conn) {
	t.Helper()
	l, r, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	if spawnerEnd, err = ipc.NewConn(l, ipc.Spawner, ipc.Proto); err != nil {
		t.Fatal(err)
	}
	if protoEnd, err = ipc.NewConn(r, ipc.Proto, ipc.Spawner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { spawnerEnd.Close(); protoEnd.Close() })
	return spawnerEnd, protoEnd
}

// socketPair is a connected pair of sockets: one to pass, and its peer,
// which sees EOF once every copy of the one passed is closed.
func socketPair(t *testing.T) (passed, peer *os.File) {
	t.Helper()
	passed, peer, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	return passed, peer
}

// peerOpen says whether some copy of peer's other end is still open: a
// read that does not wait finds no data either way, and EOF only once the
// last copy is closed. A close takes effect at once, so this needs no
// wait.
func peerOpen(t *testing.T, peer *os.File) bool {
	t.Helper()
	raw, err := peer.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var rerr error
	raw.Control(func(fd uintptr) {
		var b [1]byte
		n, _, rerr = unix.Recvfrom(int(fd), b[:], unix.MSG_DONTWAIT)
	})
	switch {
	case errors.Is(rerr, unix.EAGAIN):
		return true
	case rerr == nil && n == 0:
		return false
	}
	t.Fatalf("reading the peer: %d bytes, %v", n, rerr)
	return false
}

// On darwin a socket in flight with no other reference can be flushed by
// the kernel's collector (passed.go), so the spawner keeps its copy of a
// passed connection until proto says it has it, even after proto has
// closed its own.
func TestTheSpawnerHoldsAPassedConnectionUntilProtoSaysItHasIt(t *testing.T) {
	ctl, protoEnd := controlPair(t)
	s := &spawner{ctl: ctl, log: discardLog()}
	conn, peer := socketPair(t)

	s.passUIConn(uiConn{f: conn, origin: ipc.OriginUser})
	m, err := protoEnd.Recv()
	if err != nil {
		t.Fatal(err)
	}
	ui, ok := m.(ipc.UIConn)
	if !ok {
		t.Fatalf("proto got %T", m)
	}
	ui.Conn.Close()
	if !peerOpen(t, peer) {
		t.Fatal("the spawner closed its copy before proto's Received")
	}

	acknowledge(protoEnd, ui, discardLog())
	got, err := ctl.Recv()
	if err != nil {
		t.Fatal(err)
	}
	r, ok := got.(ipc.Received)
	if !ok {
		t.Fatalf("the spawner got %T", got)
	}
	if err := s.passed.release(r); err != nil {
		t.Fatal(err)
	}
	if peerOpen(t, peer) {
		t.Fatal("the spawner kept its copy after proto's Received")
	}
}

// When C ends no Received is to come, so the spawner lets go of every
// fd it holds then, and a proto that died does not leak them.
func TestTheSpawnerLetsGoOfHeldConnectionsWhenProtoIsGone(t *testing.T) {
	ctl, protoEnd := controlPair(t)
	s := &spawner{ctl: ctl, log: discardLog()}
	agent, agentPeer := socketPair(t)
	ui, uiPeer := socketPair(t)
	s.passAgentConn(agent)
	s.passUIConn(uiConn{f: ui, origin: ipc.OriginRoot})
	// proto takes both and closes them, and sends no Received.
	for range 2 {
		m, err := protoEnd.Recv()
		if err != nil {
			t.Fatal(err)
		}
		ipc.CloseFiles(m)
	}
	if !peerOpen(t, agentPeer) || !peerOpen(t, uiPeer) {
		t.Fatal("the spawner let go with no Received")
	}
	s.passed.drop()
	if peerOpen(t, agentPeer) || peerOpen(t, uiPeer) {
		t.Fatal("the spawner still holds a connection after drop")
	}
}

// A Received with nothing held, or for another type than the oldest held,
// is proto's violation (server.md §3.4), and closes nothing.
func TestAReceivedThatMatchesNoHeldConnectionIsRefused(t *testing.T) {
	var p passed
	agentAck, _ := ipc.ReceivedFor(ipc.AgentConn{})
	uiAck, _ := ipc.ReceivedFor(ipc.UIConn{})
	if err := p.release(agentAck); err == nil {
		t.Fatal("a Received with nothing held was accepted")
	}
	conn, peer := socketPair(t)
	p.hold(ipc.AgentConn{Conn: conn}, conn)
	if err := p.release(uiAck); err == nil {
		t.Fatal("a UIConn's Received released an AgentConn")
	}
	if !peerOpen(t, peer) {
		t.Fatal("a refused Received closed the held connection")
	}
	if err := p.release(agentAck); err != nil {
		t.Fatal(err)
	}
	if peerOpen(t, peer) {
		t.Fatal("the matching Received did not release it")
	}
}

// proto's C reader acknowledges each fd it receives, in order: an
// AgentConn in a terminal session, and a ForwardConn in a jump session.
func TestProtoAcknowledgesEachConnectionItReceives(t *testing.T) {
	t.Run("terminal", func(t *testing.T) {
		ctl, protoEnd := controlPair(t)
		sess := &Session{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, cancel := context.WithCancelCause(context.Background())
			readControl(protoEnd, nil, sess, nil, nil, cancel, discardLog())
		}()
		agent, _ := socketPair(t)
		defer agent.Close()
		if err := ctl.Send(ipc.AgentConn{Conn: agent}); err != nil {
			t.Fatal(err)
		}
		wantReceived(t, ctl, ipc.AgentConn{})
		ctl.Close()
		<-done
		for range len(sess.agentIn) {
			(<-sess.agentIn).Close()
		}
	})
	t.Run("jump", func(t *testing.T) {
		ctl, protoEnd := controlPair(t)
		forwards := newProtoForwards(func(ipc.Forward) error { return nil }, discardLog())
		// An answer whose OPEN went away: proto closes its socket.
		forwards.abandoned[7] = true
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, cancel := context.WithCancelCause(context.Background())
			readJumpControl(protoEnd, forwards, nil, cancel, discardLog())
		}()
		conn, _ := socketPair(t)
		defer conn.Close()
		fc := ipc.ForwardConn{ID: 7, Status: ipc.ForwardOK, Addr: netip.MustParseAddr("127.0.0.1"), Conn: conn}
		if err := ctl.Send(fc); err != nil {
			t.Fatal(err)
		}
		wantReceived(t, ctl, fc)
		ctl.Close()
		<-done
	})
}

func wantReceived(t *testing.T, ctl *ipc.Conn, of ipc.Message) {
	t.Helper()
	want, _ := ipc.ReceivedFor(of)
	m, err := ctl.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if m != ipc.Message(want) {
		t.Fatalf("the spawner got %#v, want %#v", m, want)
	}
}
