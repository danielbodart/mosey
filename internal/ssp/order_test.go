package ssp

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

func TestBurstIsThePowerOfTwoThatRoundStartReverses(t *testing.T) {
	if Burst != 1<<burstBits {
		t.Fatalf("Burst is %d, but roundStart reverses %d bits", Burst, burstBits)
	}
}

func TestTheFirstTransmissionStartsAtFragmentZero(t *testing.T) {
	for count := 1; count <= 200; count++ {
		if got := roundStart(0, count); got != 0 {
			t.Errorf("roundStart(0, %d) = %d", count, got)
		}
	}
}

func TestRoundStartsGoThroughTheBurstInBitReversedOrder(t *testing.T) {
	want := []int{0, 8, 4, 12, 2, 10, 6, 14, 1, 9, 5, 13, 3, 11, 7, 15, 0, 8}
	for r, w := range want {
		if got := roundStart(r, 1000); got != w {
			t.Errorf("roundStart(%d, 1000) = %d, want %d", r, got, w)
		}
	}
	// An instruction of fewer fragments than Burst starts inside itself.
	for r := range 2 * Burst {
		for count := 1; count < Burst; count++ {
			if s := roundStart(r, count); s < 0 || s >= count {
				t.Errorf("roundStart(%d, %d) = %d", r, count, s)
			}
		}
	}
}

// TestEveryFragmentIsAtTheHeadOfABurstWithinBurstRounds holds why the
// start moves (§5): if the queue takes only the first k fragments of each
// burst, every fragment is among the first k of its burst in some round of
// the first Burst/m rounds, with m the largest power of two at most k, so
// on a lossless link it arrives.
func TestEveryFragmentIsAtTheHeadOfABurstWithinBurstRounds(t *testing.T) {
	for _, count := range []int{32, 48, 64, 160} {
		for k := 1; k <= Burst; k++ {
			m := 1
			for m*2 <= k {
				m *= 2
			}
			rounds := Burst / m
			for i := range count {
				headed := false
				for r := range rounds {
					place := (i - roundStart(r, count) + count) % count
					if place%Burst < k {
						headed = true
					}
				}
				if !headed {
					t.Errorf("count %d, k %d: fragment %d is never among the first %d of a burst in %d rounds", count, k, i, k, rounds)
				}
			}
		}
	}
}

// TestEachRetransmissionSendsEveryFragmentOnceFromItsStart drops every
// datagram from the server, so the instruction goes again and again, and
// checks each transmission: the same id and bytes, every fragment once, in
// index order from roundStart around to the one before it.
func TestEachRetransmissionSendsEveryFragmentOnceFromItsStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var cut gate
		c, s := link(&path{delay: 20 * time.Millisecond}, &path{delay: 20 * time.Millisecond, drop: cut.drops})
		p := start(t, c, s)
		settle(p)
		const count = 40
		big := randomText(11, count*prodLimits.chunk-InstructionHeaderMax-100)
		from, _ := cut.open(20 * time.Second)
		p.server.Set(newBoard(big))
		time.Sleep(15 * time.Second)

		var frags []*fragment
		for _, d := range dataOf(s.sends(t)) {
			if d.at.Before(from) || d.frag.count == 1 {
				continue
			}
			frags = append(frags, d.frag)
		}
		if len(frags) < 5*count {
			t.Fatalf("%d fragments sent, want at least 5 transmissions of %d", len(frags), count)
		}
		if int(frags[0].count) != count {
			t.Fatalf("the instruction went in %d fragments, not %d", frags[0].count, count)
		}
		chunks := map[uint16][]byte{}
		for r := 0; (r+1)*count <= len(frags); r++ {
			round := frags[r*count : (r+1)*count]
			start := roundStart(r, count)
			var seen []int
			for j, f := range round {
				if f.id != frags[0].id {
					t.Fatalf("transmission %d has id %d, not %d", r, f.id, frags[0].id)
				}
				if want := (start + j) % count; int(f.index) != want {
					t.Fatalf("transmission %d sent fragment %d in place %d, want %d", r, f.index, j, want)
				}
				if c, ok := chunks[f.index]; ok && string(c) != string(f.chunk) {
					t.Fatalf("transmission %d changed the bytes of fragment %d", r, f.index)
				}
				chunks[f.index] = f.chunk
				seen = append(seen, int(f.index))
			}
			slices.Sort(seen)
			for i, x := range seen {
				if x != i {
					t.Fatalf("transmission %d sent %v, not every fragment once", r, seen)
				}
			}
		}
	})
}

// TestAnInstructionLargerThanTheQueueArrivesOnALosslessLink is the picture
// cliff's livelock (docs/spikes/s14-picture-cliff/FINDINGS.md §4.2): four
// pictures' worth, 58 fragments, over a 256 kbit/s link with no loss
// behind a drop-tail queue of 32 KiB. With every transmission in the same
// order it never arrived (10 min); with roundStart it arrives in seconds.
func TestAnInstructionLargerThanTheQueueArrivesOnALosslessLink(t *testing.T) {
	for seed := uint64(1); seed <= 3; seed++ {
		r := runCliff(t, seed, cleanBottleneck(256_000, netsim.GateQueueBytes, 35*time.Millisecond), pictureBytes(4), time.Minute)
		if r.count != 58 {
			t.Fatalf("seed %d: %d fragments, not 58", seed, r.count)
		}
		if !r.done {
			t.Fatalf("seed %d: not delivered in %v:\n%s", seed, r.took, r.table())
		}
		// Measured 6.05 s on each seed [M]; the bound is loose, as the
		// test is about "arrives", not about a number.
		if r.took > 20*time.Second {
			t.Errorf("seed %d: delivered after %v, want seconds:\n%s", seed, r.took, r.table())
		}
		t.Logf("seed %d: delivered after %v in %d rounds", seed, r.took, len(r.rounds))
	}
}
