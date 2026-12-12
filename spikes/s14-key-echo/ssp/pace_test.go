package ssp

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/userinput"
)

func TestAFragmentGapSendsOneFragmentPerGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := symmetric(10 * time.Millisecond)
		server := NewEndpoint[*board, *userinput.Stream](s, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes, FragmentGap: 20 * time.Millisecond},
			newBoard(""), userinput.NewStream())
		client := NewEndpoint[*userinput.Stream, *board](c, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit},
			userinput.NewStream(), newBoard(""))
		var made []int
		server.OnInstruction(func(_ *board, n int) { made = append(made, n) })
		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 2)
		go func() { errs <- server.Run(ctx) }()
		go func() { errs <- client.Run(ctx) }()
		// Random-looking text, so DEFLATE leaves it several fragments.
		var b strings.Builder
		x := uint32(1)
		for range 5000 {
			x = x*1664525 + 1013904223
			b.WriteByte(byte('a' + x>>24%26))
		}
		server.Set(newBoard(b.String()))
		time.Sleep(time.Second)
		cancel()
		for range 2 {
			<-errs
		}
		var at []time.Time
		for _, d := range s.sends(t) {
			if d.data() {
				at = append(at, d.at)
			}
		}
		if len(made) == 0 || made[0] < 2 {
			t.Fatalf("instructions made %v, want one of several fragments", made)
		}
		for i := 1; i < made[0]; i++ {
			if gap := at[i].Sub(at[i-1]); gap != 20*time.Millisecond {
				t.Errorf("fragment %d went %v after the one before, want 20ms", i, gap)
			}
		}
	})
}

// growingGap is a pacer whose each gap is 10 ms longer than the last.
type growingGap struct{ next time.Duration }

func (g *growingGap) Gap(time.Time) time.Duration { g.next += 10 * time.Millisecond; return g.next }

func TestAPacerChoosesTheGapBeforeEachFragmentAndHearsEachRoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := symmetric(10 * time.Millisecond)
		pacer := &growingGap{}
		var rtts []time.Duration
		server := NewEndpoint[*board, *userinput.Stream](s, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes,
			Pacer: pacer, OnRTT: func(_ time.Time, d time.Duration) { rtts = append(rtts, d) }},
			newBoard(""), userinput.NewStream())
		client := NewEndpoint[*userinput.Stream, *board](c, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit},
			userinput.NewStream(), newBoard(""))
		var made []int
		server.OnInstruction(func(_ *board, n int) { made = append(made, n) })
		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 2)
		go func() { errs <- server.Run(ctx) }()
		go func() { errs <- client.Run(ctx) }()
		var b strings.Builder
		x := uint32(1)
		for range 5000 {
			x = x*1664525 + 1013904223
			b.WriteByte(byte('a' + x>>24%26))
		}
		server.Set(newBoard(b.String()))
		time.Sleep(2 * time.Second)
		cancel()
		for range 2 {
			<-errs
		}
		var at []time.Time
		for _, d := range s.sends(t) {
			if d.data() {
				at = append(at, d.at)
			}
		}
		if len(made) == 0 || made[0] < 3 {
			t.Fatalf("instructions made %v, want one of several fragments", made)
		}
		for i := 1; i < made[0]; i++ {
			if gap, want := at[i].Sub(at[i-1]), time.Duration(i)*10*time.Millisecond; gap != want {
				t.Errorf("fragment %d went %v after the one before, want %v", i, gap, want)
			}
		}
		if len(rtts) == 0 {
			t.Fatal("OnRTT heard no round trip")
		}
		for _, d := range rtts {
			if d != 20*time.Millisecond {
				t.Errorf("OnRTT heard %v, want the path's 20ms", d)
			}
		}
	})
}
