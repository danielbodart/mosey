package addrwatch

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"
	"testing/synctest"
)

// datagram is one read of a fakeSource.
type datagram struct {
	b      []byte
	kernel bool
	err    error
}

// fakeSource is a route socket the test writes to.
type fakeSource struct {
	in     chan datagram
	closed chan struct{}
	once   sync.Once
}

func newFakeSource() *fakeSource {
	return &fakeSource{in: make(chan datagram), closed: make(chan struct{})}
}

func (s *fakeSource) Read(b []byte) (int, bool, error) {
	select {
	case d := <-s.in:
		return copy(b, d.b), d.kernel, d.err
	case <-s.closed:
		return 0, false, net.ErrClosed
	}
}

func (s *fakeSource) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func startRun(t *testing.T) (*fakeSource, <-chan struct{}, context.CancelFunc) {
	src := newFakeSource()
	out := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	go run(ctx, src, out, slog.New(slog.DiscardHandler))
	return src, out, cancel
}

// reports drains out and counts what was waiting.
func reports(out <-chan struct{}) int {
	synctest.Wait()
	n := 0
	for {
		select {
		case _, ok := <-out:
			if !ok {
				return n
			}
			n++
		default:
			return n
		}
	}
}

func TestABurstOfChangesIsOneReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src, out, cancel := startRun(t)
		defer cancel()
		for range 5 {
			src.in <- datagram{b: addr(rtmNewAddr), kernel: true}
		}
		if n := reports(out); n != 1 {
			t.Errorf("a burst of 5 changes made %d reports", n)
		}
		src.in <- datagram{b: route(rtmNewRoute, 0), kernel: true}
		if n := reports(out); n != 1 {
			t.Errorf("a change after the report was read made %d reports", n)
		}
	})
}

func TestQuietMessagesAndOtherSendersMakeNoReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src, out, cancel := startRun(t)
		defer cancel()
		src.in <- datagram{b: route(rtmNewRoute, 24), kernel: true}
		src.in <- datagram{b: msg(rtmNewLink, nil), kernel: true}
		// Another process's datagram, however it reads, is not the
		// kernel's word.
		src.in <- datagram{b: addr(rtmNewAddr), kernel: false}
		if n := reports(out); n != 0 {
			t.Errorf("%d reports", n)
		}
	})
}

func TestMessagesTheKernelDroppedAreAReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src, out, cancel := startRun(t)
		defer cancel()
		src.in <- datagram{kernel: true, err: errMissed}
		if n := reports(out); n != 1 {
			t.Errorf("%d reports for dropped messages", n)
		}
	})
}

func TestTheReportsEndWithTheContextOrAFailedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src, out, cancel := startRun(t)
		cancel()
		synctest.Wait()
		if _, ok := <-out; ok {
			t.Error("a report after the context ended")
		}
		select {
		case <-src.closed:
		default:
			t.Error("the socket was left open")
		}

		src, out, cancel = startRun(t)
		defer cancel()
		src.in <- datagram{err: errors.New("the socket broke")}
		synctest.Wait()
		if _, ok := <-out; ok {
			t.Error("a report after the socket failed")
		}
	})
}
