package server

import (
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
)

// churnInFlight makes Unix sockets with an fd in flight and closes them,
// as other processes on the host do, so darwin's collector of in-flight
// fds runs often.
func churnInFlight(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		c, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err != nil {
			continue
		}
		if x, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0); err == nil {
			unix.Sendmsg(c[0], []byte{1}, unix.UnixRights(x[0]), nil, 0)
			unix.Close(x[0])
			unix.Close(x[1])
		}
		unix.Close(c[0])
		unix.Close(c[1])
	}
}

// Each connection the spawner passes reaches proto alive while the
// collector runs (passed.go). With the spawner's copy closed at once, 2115
// of 12000 passed connections read EOF in proto ([M] 2026-12-19, dan-mac,
// macOS 15); with it held until Received, none of 39000 did.
func TestAPassedConnectionSurvivesDarwinsCollectorOfInFlightFDs(t *testing.T) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { churnInFlight(stop) })
	}
	defer func() { close(stop); wg.Wait() }()
	ctl, protoEnd := controlPair(t)
	s := &spawner{ctl: ctl, log: discardLog()}
	dead := 0
	const runs = 3000
	for range runs {
		conn, peer, err := ipc.Pair()
		if err != nil {
			t.Fatal(err)
		}
		s.passUIConn(uiConn{f: conn, origin: ipc.OriginUser})
		m, err := protoEnd.Recv()
		if err != nil {
			t.Fatal(err)
		}
		got := m.(ipc.UIConn).Conn
		acknowledge(protoEnd, m, discardLog())
		r, err := ctl.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.passed.release(r.(ipc.Received)); err != nil {
			t.Fatal(err)
		}
		var b [1]byte
		if _, err := peer.Write([]byte("x")); err != nil {
			dead++
		} else if n, _ := got.Read(b[:]); n != 1 {
			dead++
		}
		got.Close()
		peer.Close()
	}
	if dead > 0 {
		t.Errorf("%d of %d passed connections were dead in proto", dead, runs)
	}
}
