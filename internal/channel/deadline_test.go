package channel

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

// A stream's deadlines are a net.Conn's: a Read or a Write that would wait
// past one returns os.ErrDeadlineExceeded at that moment, and a later one
// lets it go on. The jump host's SSH connection to B needs them for
// ConnectTimeout (jump.md §7.1, ssh.md §4.1).
func TestAReadThatWaitsPastItsDeadlineTimesOutAndALaterDeadlineLetsItGoOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLink(3, 10*time.Millisecond)
		hold := make(chan struct{})
		p := newPair(l, serving(func(s *Stream) {
			<-hold
			s.Write([]byte("late"))
		}))
		defer p.stop()
		s, err := p.server.Open(context.Background(), agentStream)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		s.SetReadDeadline(start.Add(5 * time.Second))
		_, err = s.Read(make([]byte, 8))
		if !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) != 5*time.Second {
			t.Fatalf("after %v: %v, want a timeout at 5s", time.Since(start), err)
		}
		// A deadline already past fails at once.
		if _, err := s.Read(make([]byte, 8)); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("a second read: %v", err)
		}
		s.SetReadDeadline(time.Time{})
		close(hold)
		buf := make([]byte, 8)
		n, err := s.Read(buf)
		if err != nil || string(buf[:n]) != "late" {
			t.Fatalf("after the deadline was cleared: %q, %v", buf[:n], err)
		}
	})
}

// A deadline set while a Read waits counts at once.
func TestANewDeadlineWakesAWaitingRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLink(3, 10*time.Millisecond)
		p := newPair(l, serving(func(s *Stream) {}))
		defer p.stop()
		s, err := p.server.Open(context.Background(), agentStream)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := s.Read(make([]byte, 1))
			done <- err
		}()
		synctest.Wait()
		s.SetReadDeadline(time.Now())
		if err := <-done; !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("the waiting read: %v", err)
		}
	})
}

// A Write that waits for room in a full SendBuffer past its deadline
// returns what it queued, and the timeout.
func TestAWriteThatWaitsPastItsDeadlineReturnsWhatItQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLink(3, 10*time.Millisecond)
		hold := make(chan struct{})
		p := newPair(l, serving(func(s *Stream) { <-hold }))
		defer p.stop()
		defer close(hold)
		s, err := p.server.Open(context.Background(), agentStream)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		s.SetWriteDeadline(start.Add(2 * time.Second))
		// The peer reads nothing, so its window and then the SendBuffer
		// fill.
		n, err := s.Write(bytes.Repeat([]byte{1}, RecvBuffer+SendBuffer+1))
		if !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(start) != 2*time.Second {
			t.Fatalf("after %v: %d bytes, %v; want a timeout at 2s", time.Since(start), n, err)
		}
		if n <= 0 || n > RecvBuffer+SendBuffer {
			t.Errorf("queued %d bytes", n)
		}
	})
}
