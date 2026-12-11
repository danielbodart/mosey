package sim

import (
	"bytes"
	"context"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// pathPair is two Paths joined by a netsim link with no delay each way.
func pathPair(t *testing.T, rate int) (a, b *Path) {
	t.Helper()
	n := netsim.New(1)
	t.Cleanup(n.Close)
	ha, hb := n.NewHost("a"), n.NewHost("b")
	aa, ba := netip.MustParseAddrPort("10.0.0.2:1"), netip.MustParseAddrPort("10.0.0.1:2")
	ca, err := ha.Listen(aa)
	if err != nil {
		t.Fatal(err)
	}
	cb, err := hb.Listen(ba)
	if err != nil {
		t.Fatal(err)
	}
	l := netsim.LinkParams{MTU: netsim.ProfileMTU}
	n.Connect(ha, hb, l)
	n.Connect(hb, ha, l)
	a, b = NewPath(ca, ba, rate), NewPath(cb, aa, rate)
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func TestTheRateLimitSendsEachDatagramInItsSizeTimesEightOverTheRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pathPair(t, 1_000_000)
		start := time.Now()
		payload := make([]byte, 1000)
		for range 5 {
			if err := a.Terminal().Send(payload); err != nil {
				t.Fatal(err)
			}
		}
		// Each is 1 tag + 1000 + 29 sealed + 28 IP and UDP = 1058 bytes:
		// 8,464 µs at 1 Mbit/s.
		each := txTime(1+1000+sealOverhead+ipUDPOverhead, 1_000_000)
		if each != 8464*time.Microsecond {
			t.Fatalf("one datagram takes %v, want 8.464ms", each)
		}
		for i := 1; i <= 5; i++ {
			if _, err := b.Terminal().Recv(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got, want := time.Since(start), time.Duration(i)*each; got != want {
				t.Errorf("datagram %d arrived at %v, want %v", i, got, want)
			}
		}
	})
}

func TestTheRateLimitDropsWhatDoesNotFitItsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, _ := pathPair(t, 1_000_000)
		payload := make([]byte, 1000)
		const sent = 40
		for range sent {
			_ = a.Terminal().Send(payload)
		}
		// The first goes on the wire at once; the queue holds what fits in
		// QueueBytes behind it.
		_, _, dropped := a.Sent()
		if want := sent - QueueBytes/1058 - 1; dropped < want-1 || dropped > want+1 {
			t.Errorf("dropped %d of %d, want about %d", dropped, sent, want)
		}
	})
}

func TestWithoutARateEveryDatagramGoesAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pathPair(t, 0)
		start := time.Now()
		for range 50 {
			_ = a.Terminal().Send(make([]byte, 1000))
		}
		for range 50 {
			if _, err := b.Terminal().Recv(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("50 datagrams took %v, want no time", d)
		}
	})
}

func TestTheTwoChannelsAndTheChaffShareOnePathAndArriveApart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pathPair(t, 1_000_000)
		chaffed := b.Terminal().ChaffArrived()
		_ = a.UI().Send([]byte("surface"))
		_ = a.Terminal().SendChaff(64)
		_ = a.Terminal().Send([]byte("echo"))
		ctx := t.Context()
		got, err := b.Terminal().Recv(ctx)
		if err != nil || !bytes.Equal(got, []byte("echo")) {
			t.Fatalf("terminal got %q, %v", got, err)
		}
		got, err = b.UI().Recv(ctx)
		if err != nil || !bytes.Equal(got, []byte("surface")) {
			t.Fatalf("ui got %q, %v", got, err)
		}
		select {
		case <-chaffed:
		default:
			t.Error("the chaff did not arrive as chaff")
		}
		// The terminal's datagram waited for the UI's and the chaff's on
		// the one rate: they share the queue.
		term, ui, _ := a.Sent()
		if ui != 2+7+sealOverhead || term != 64+sealOverhead+1+4+sealOverhead {
			t.Errorf("sent terminal %d and ui %d bytes", term, ui)
		}
	})
}

func TestTheUIChannelWaitsBehindTheTerminalOnTheSharedRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := pathPair(t, 1_000_000)
		start := time.Now()
		_ = a.UI().Send(make([]byte, 1000))
		_ = a.Terminal().Send([]byte("k"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if _, err := b.Terminal().Recv(ctx); err != nil {
			t.Fatal(err)
		}
		ui := txTime(2+1000+sealOverhead+ipUDPOverhead, 1_000_000)
		if got := time.Since(start); got <= ui {
			t.Errorf("the key arrived at %v, before the UI datagram ahead of it was out (%v)", got, ui)
		}
	})
}
