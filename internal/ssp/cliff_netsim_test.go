package ssp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// The picture cliff (docs/spikes/s14-picture-cliff/FINDINGS.md). These
// tests measure; they do not hold SSP to a number. They trace one large
// instruction from the server to the client over a link with a rate and
// a drop-tail queue: each fragment sent, the link's verdict on it, and
// what the sender knew when each transmission began.

// cliffPath is a client-server path for the cliff's measurements.
type cliffPath struct {
	name  string
	setup func(n *netsim.Network, client, server *netsim.Host, cc *netsim.Conn)
	// payload is both ends' MaxPayload; 0 is jumpedMaxPayload, the
	// smaller chunk, as a2ui's TestASurfaceWithPicturesArrivesWhole uses.
	payload int
}

// cliffProfile is a netsim profile as a cliffPath.
func cliffProfile(p netsim.Profile) cliffPath { return cliffPath{name: p.Name, setup: p.Setup} }

// cleanBottleneck is a path with no loss, no jitter and no outage: a
// constant rate of bitsPerSecond each way behind a drop-tail queue of
// queueBytes, and delay each way after the queue. It isolates the queue
// from netsim's random losses.
func cleanBottleneck(bitsPerSecond, queueBytes int, delay time.Duration) cliffPath {
	return lossyBottleneck(bitsPerSecond, queueBytes, delay, 0)
}

// lossyBottleneck is cleanBottleneck with independent loss, before the
// queue, of probability loss on each datagram, each way.
func lossyBottleneck(bitsPerSecond, queueBytes int, delay time.Duration, loss float64) cliffPath {
	tr := constantRate(bitsPerSecond)
	return cliffPath{
		name: fmt.Sprintf("clean-%dk-q%d-d%v-loss%g", bitsPerSecond/1000, queueBytes, delay, loss),
		setup: func(n *netsim.Network, client, server *netsim.Host, _ *netsim.Conn) {
			l := netsim.LinkParams{Delay: delay, MTU: netsim.ProfileMTU, Trace: tr, QueueBytes: queueBytes, Loss: loss}
			n.Connect(client, server, l)
			n.Connect(server, client, l)
		},
	}
}

// constantRate is a Mahimahi trace of evenly spaced opportunities for
// bitsPerSecond, as netsim's gate profiles make theirs: the fewest
// opportunities of 1,500 bytes that fill a whole number of milliseconds.
func constantRate(bitsPerSecond int) *netsim.Trace {
	const bitMillis = netsim.OpportunityBytes * 8 * 1000
	g := bitMillis
	for b := bitsPerSecond; b != 0; {
		g, b = b, g%b
	}
	n := bitsPerSecond / g
	period := n * bitMillis / bitsPerSecond
	var s strings.Builder
	for i := range n {
		s.WriteString(strconv.Itoa((i+1)*period/n) + "\n")
	}
	tr, err := netsim.LoadTrace(strings.NewReader(s.String()))
	if err != nil {
		panic(err)
	}
	return tr
}

// cliffRound is one transmission of the instruction: from the send of
// its fragment 0 to the send of its last fragment, and what the link
// did with each fragment.
type cliffRound struct {
	start, end time.Time
	sent       int
	// bytes is what the round's datagrams were, all together.
	bytes int
	// queued is how many the drop-tail queue dropped, lost how many
	// burst loss, independent loss or an outage dropped.
	queued, lost int
	// delivered is how many the link delivered, fresh how many of them
	// had an index the receiver did not hold yet.
	delivered, fresh int
	// missing is how many indices the receiver still lacked after it.
	missing int
	// What the sender knew as fragment 0 went: its SRTT, its RTO, its
	// backoff, its frame interval and the time since it last heard from
	// the client.
	srtt, rto, frame, silence time.Duration
	backoff                   int
	// freshAt are the indices that were fresh.
	freshAt []int
}

// cliffRun is one instruction's trip.
type cliffRun struct {
	path  string
	seed  uint64
	size  int
	count int
	took  time.Duration
	done  bool
	// ups is how many datagrams the client sent while it waited.
	ups    int
	rounds []cliffRound
}

// runCliff sends one board of size random bytes from the server to the
// client over path, after 5 s of idle, and traces it until the client
// holds it or limit passes.
func runCliff(t *testing.T, seed uint64, path cliffPath, size int, limit time.Duration) cliffRun {
	t.Helper()
	run := cliffRun{path: path.name, seed: seed, size: size}
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(seed)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		cc, err := ch.Listen(clientAddr)
		if err != nil {
			t.Fatal(err)
		}
		sc, err := sh.Listen(serverAddr)
		if err != nil {
			t.Fatal(err)
		}
		path.setup(n, ch, sh, cc)
		cd, sd := newSimDatagrams(cc, serverAddr), newSimDatagrams(sc, clientAddr)
		defer close(cd.done)
		defer close(sd.done)
		payload := path.payload
		if payload == 0 {
			payload = jumpedMaxPayload
		}
		cfg := Config{Role: Server, MaxPayload: payload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit}
		server := NewEndpoint(sd, cfg, newBoard(""), newBoard(""))
		ccfg := cfg
		ccfg.Role = Client
		client := NewEndpoint(cd, ccfg, newBoard(""), newBoard(""))
		lim := newLimits(cfg)

		// The Trace is told the link's verdict just before the Tap sees
		// the same packet, under the network's lock (netsim's
		// WriteToAddrPort), so the Tap pairs the two.
		var verdict netsim.Verdict
		n.Trace = func(ev netsim.TraceEvent) { verdict = ev.Verdict }
		// mu guards the trace state: the Tap runs on the endpoints'
		// goroutines, and the test goroutine starts and reads the trace.
		var (
			mu      sync.Mutex
			tracing bool
			have    = map[uint16]bool{}
			rounds  []cliffRound
			ups     int
			count   int
		)
		n.Tap = func(p *netsim.TapPacket) []netsim.Injection {
			mu.Lock()
			defer mu.Unlock()
			if !tracing {
				return nil
			}
			if p.Link != "server->client" {
				ups++
				return nil
			}
			d, err := parseDatagram(p.Data, lim.chunk, lim.maxFragments)
			if err != nil || d.frag == nil {
				return nil
			}
			f := d.frag
			count = int(f.count)
			// A transmission always sends all count fragments, but not
			// always from fragment 0 (roundStart), so a round is each
			// count fragments in turn.
			if len(rounds) == 0 || rounds[len(rounds)-1].sent == count {
				r := cliffRound{start: p.At}
				locked(server, func() {
					r.srtt, r.rto, r.frame, r.backoff = server.rtt.srtt, server.rtt.rto(), server.rtt.frameInterval(), server.backoff
					r.silence = p.At.Sub(server.lastHeard)
				})
				rounds = append(rounds, r)
			}
			r := &rounds[len(rounds)-1]
			r.end = p.At
			r.sent++
			r.bytes += len(p.Data)
			switch verdict {
			case netsim.Delivered:
				r.delivered++
				if !have[f.index] {
					have[f.index] = true
					r.fresh++
					r.freshAt = append(r.freshAt, int(f.index))
				}
			case netsim.DroppedQueue:
				r.queued++
			default:
				r.lost++
			}
			r.missing = int(f.count) - len(have)
			return nil
		}

		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 2)
		go func() { errs <- client.Run(ctx) }()
		go func() { errs <- server.Run(ctx) }()
		defer func() {
			cancel()
			for range 2 {
				if err := <-errs; !errors.Is(err, context.Canceled) {
					t.Errorf("Run: %v", err)
				}
			}
		}()

		time.Sleep(5 * time.Second)
		want := randomText(seed, size)
		mu.Lock()
		tracing = true
		mu.Unlock()
		start := time.Now()
		server.Set(newBoard(want))
		deadline := time.After(limit)
	wait:
		for {
			if got, _ := client.Remote(); got.text == want {
				run.done = true
				break
			}
			select {
			case <-client.RemoteChanged():
			case <-deadline:
				break wait
			}
		}
		run.took = time.Since(start)
		mu.Lock()
		run.rounds, run.ups, run.count = slices.Clone(rounds), ups, count
		mu.Unlock()
	})
	return run
}

// table is the run's rounds as a Markdown table, for the log.
func (r cliffRun) table() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s, seed %d: %d bytes in %d fragments; done %v after %v; %d rounds; the client sent %d datagrams\n",
		r.path, r.seed, r.size, r.count, r.done, r.took.Round(time.Millisecond), len(r.rounds), r.ups)
	b.WriteString("| round | start | gap | sent | queue drops | other drops | delivered | fresh | missing after | srtt | rto | frame | backoff | silence | fresh indices |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for i, x := range r.rounds {
		gap := time.Duration(0)
		if i > 0 {
			gap = x.start.Sub(r.rounds[i-1].end)
		}
		at := x.start.Sub(r.rounds[0].start)
		fmt.Fprintf(&b, "| %d | %v | %v | %d | %d | %d | %d | %d | %d | %v | %v | %v | %d | %v | %v |\n", i+1,
			at.Round(time.Millisecond), gap.Round(time.Millisecond), x.sent, x.queued, x.lost, x.delivered, x.fresh, x.missing,
			x.srtt.Round(time.Millisecond), x.rto.Round(time.Millisecond), x.frame.Round(time.Millisecond), x.backoff,
			x.silence.Round(time.Millisecond), spans(x.freshAt))
	}
	return b.String()
}

// spans writes sorted indices as ranges: 0-15,17,20-22.
func spans(xs []int) string {
	xs = slices.Clone(xs)
	slices.Sort(xs)
	var parts []string
	for i := 0; i < len(xs); {
		j := i
		for j+1 < len(xs) && xs[j+1] == xs[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(xs[i]))
		} else {
			parts = append(parts, strconv.Itoa(xs[i])+"-"+strconv.Itoa(xs[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// pictureBytes is the size of a board that goes in as many fragments as
// a surface with n pictures of 16 KiB does in a2ui's
// TestASurfaceWithPicturesArrivesWhole, with the jumped chunk: 15, 29,
// 44 and 58 for one to four [M: that test]. Each picture is 16,384
// bytes, and the rest of the surface about 200 [derived: those counts].
func pictureBytes(n int) int { return n*16384 + 200 }

// cliffSweeps says whether the long sweeps run: they are measurements for
// the findings, too slow for every check.
func cliffSweeps(t *testing.T) {
	t.Helper()
	if os.Getenv("MOSEY_MEASURE_CLIFF") == "" {
		t.Skip("a measurement for docs/spikes/s14-picture-cliff; set MOSEY_MEASURE_CLIFF=1 to run it")
	}
}

// TestTraceThePictureCliff logs, round by round, how one instruction of
// one to four pictures' size crosses train-256k and a clean 256 kbit/s
// bottleneck with the same 32 KiB queue.
func TestTraceThePictureCliff(t *testing.T) {
	cliffSweeps(t)
	var gate netsim.Profile
	for _, p := range netsim.GateProfiles() {
		if p.Name == "train-256k" {
			gate = p
		}
	}
	paths := []cliffPath{cliffProfile(gate), cleanBottleneck(256_000, netsim.GateQueueBytes, 35*time.Millisecond)}
	for _, path := range paths {
		for pics := 1; pics <= 4; pics++ {
			for seed := uint64(1); seed <= 3; seed++ {
				r := runCliff(t, seed, path, pictureBytes(pics), 10*time.Minute)
				t.Logf("%d pictures:\n%s", pics, r.table())
			}
		}
	}
}

// cliffFits is the cliff's formula for one transmission over a lossless
// link of rate bytes a second behind a drop-tail queue of queue bytes,
// empty when it starts: Burst fragments go each frame interval frame, and
// the queue drains rate×frame between bursts. The count datagrams, of
// total bytes and at most wire bytes each, all go in if
//
//	total ≤ queue + rate×frame×(⌈count/Burst⌉ − 1)
//
// or if the link drains a whole burst within one frame interval, so that
// the queue never holds more than one burst [derived: §5's pacing, the
// drop-tail rule].
func cliffFits(count, total, wire, queue int, rate float64, frame time.Duration) bool {
	drain := rate * frame.Seconds()
	if drain >= float64(Burst*wire) && Burst*wire <= queue {
		return true
	}
	bursts := (count + Burst - 1) / Burst
	return float64(total) <= float64(queue)+drain*float64(bursts-1)
}

// TestSweepThePictureCliff finds, on clean bottlenecks, how the time to
// deliver one instruction changes with its size, the queue, the rate,
// the delay and random loss, and logs it beside cliffFits' answer.
func TestSweepThePictureCliff(t *testing.T) {
	cliffSweeps(t)
	const limit = 5 * time.Minute
	chunk := newLimits(Config{MaxPayload: jumpedMaxPayload, MaxRemoteBytes: boardLimit}).chunk
	// sizeOf is the board whose instruction is count fragments, all full
	// but for the last, which is half full.
	sizeOf := func(count int) int { return (count-1)*chunk + chunk/2 - InstructionHeaderMax }
	type cell struct {
		rate, queue int
		delay       time.Duration
	}
	var b strings.Builder
	sweep := func(title string, cells []cell, counts []int) {
		fmt.Fprintf(&b, "\n%s; seed 1; time to deliver, or never within %v; [F] is cliffFits' answer for the first transmission\n", title, limit)
		b.WriteString("| rate | queue | delay |")
		for _, c := range counts {
			fmt.Fprintf(&b, " %d |", c)
		}
		b.WriteString("\n|---|---|---|" + strings.Repeat("---|", len(counts)) + "\n")
		for _, c := range cells {
			fmt.Fprintf(&b, "| %dk | %d | %v |", c.rate/1000, c.queue, c.delay)
			for _, n := range counts {
				r := runCliff(t, 1, cleanBottleneck(c.rate, c.queue, c.delay), sizeOf(n), limit)
				if r.count != n {
					t.Fatalf("a board of %d bytes went in %d fragments, not %d", sizeOf(n), r.count, n)
				}
				got := "never"
				if r.done {
					got = r.took.Round(10 * time.Millisecond).String()
				}
				f := "no"
				// After 5 s of idle the server has no RTT sample (the
				// heartbeats cross), so the first frame interval is
				// minFrame (§6.2).
				if cliffFits(n, r.rounds[0].bytes, jumpedMaxPayload, c.queue, float64(c.rate)/8, minFrame) {
					f = "yes"
				}
				fmt.Fprintf(&b, " %s [%s] |", got, f)
			}
			b.WriteString("\n")
		}
	}
	counts := []int{16, 20, 24, 26, 27, 28, 29, 30, 32, 40, 48, 59}
	var byQueue []cell
	for _, q := range []int{16 << 10, 32 << 10, 48 << 10, 64 << 10, 128 << 10} {
		byQueue = append(byQueue, cell{256_000, q, 35 * time.Millisecond})
	}
	sweep("By queue, 256 kbit/s, 35 ms each way", byQueue, counts)
	var byRate []cell
	for _, r := range []int{128_000, 256_000, 384_000, 512_000, 768_000, 1_000_000, 2_000_000} {
		byRate = append(byRate, cell{r, 32 << 10, 35 * time.Millisecond})
	}
	sweep("By rate, 32 KiB queue, 35 ms each way", byRate, []int{16, 24, 28, 29, 32, 40, 59, 100})
	var byDelay []cell
	for _, d := range []time.Duration{5 * time.Millisecond, 35 * time.Millisecond, 100 * time.Millisecond, 300 * time.Millisecond} {
		byDelay = append(byDelay, cell{256_000, 32 << 10, d})
	}
	sweep("By delay, 256 kbit/s, 32 KiB queue", byDelay, []int{28, 29, 32, 59})

	// Fragment size: the same bytes in chunks of about half the size.
	// Burst counts fragments, so a burst is half the bytes too.
	fmt.Fprintf(&b, "\nBy fragment size, 256 kbit/s, 32 KiB queue, 35 ms each way; seed 1\n| MaxPayload | 20,000 B | 30,000 B | 33,000 B | 40,000 B | 66,000 B |\n|---|---|---|---|---|---|\n")
	for _, payload := range []int{600, jumpedMaxPayload} {
		fmt.Fprintf(&b, "| %d |", payload)
		for _, size := range []int{20_000, 30_000, 33_000, 40_000, 66_000} {
			path := cleanBottleneck(256_000, 32<<10, 35*time.Millisecond)
			path.payload = payload
			r := runCliff(t, 1, path, size, limit)
			got := "never"
			if r.done {
				got = r.took.Round(10 * time.Millisecond).String()
			}
			f := "no"
			if cliffFits(r.count, r.rounds[0].bytes, payload, 32<<10, 32_000, minFrame) {
				f = "yes"
			}
			fmt.Fprintf(&b, " %s, %d fragments [%s] |", got, r.count, f)
		}
		b.WriteString("\n")
	}

	// Random loss before the queue breaks the livelock: it frees a place
	// in a burst's head for a fragment of its tail.
	fmt.Fprintf(&b, "\nBy independent loss each way, 256 kbit/s, 32 KiB queue, 35 ms each way, 59 fragments; seeds 1 to 8; time to deliver, min / median / max; never counts as %v\n| loss | min | median | max | never |\n|---|---|---|---|---|\n", limit)
	for _, loss := range []float64{0, 0.005, 0.02, 0.05, 0.1, 0.2} {
		var took []time.Duration
		never := 0
		for seed := uint64(1); seed <= 8; seed++ {
			r := runCliff(t, seed, lossyBottleneck(256_000, 32<<10, 35*time.Millisecond, loss), sizeOf(59), limit)
			if !r.done {
				never++
			}
			took = append(took, r.took)
		}
		slices.Sort(took)
		fmt.Fprintf(&b, "| %g | %v | %v | %v | %d of 8 |\n", loss, took[0].Round(10*time.Millisecond), took[len(took)/2].Round(10*time.Millisecond), took[len(took)-1].Round(10*time.Millisecond), never)
	}
	t.Logf("the cliff on clean bottlenecks:%s", b.String())
}

// TestThePictureCliffOnTheGateProfiles logs the time to deliver one to
// four pictures' worth of instruction on train and the two gate
// profiles, over ten seeds, and how many rounds it took.
func TestThePictureCliffOnTheGateProfiles(t *testing.T) {
	cliffSweeps(t)
	const seeds, limit = 10, 10 * time.Minute
	profiles := []netsim.Profile{netsim.Train()}
	profiles = append(profiles, netsim.GateProfiles()...)
	var b strings.Builder
	fmt.Fprintf(&b, "seeds 1 to %d; time to deliver: min / median / max (all seeds); rounds: min / median / max; never counts as %v\n", seeds, limit)
	b.WriteString("| profile | pictures | fragments | min | median | max | over 10 s | rounds | all times |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, p := range profiles {
		for pics := 1; pics <= 4; pics++ {
			var took []time.Duration
			var rounds []int
			over, count := 0, 0
			for seed := uint64(1); seed <= seeds; seed++ {
				r := runCliff(t, seed, cliffProfile(p), pictureBytes(pics), limit)
				count = r.count
				took = append(took, r.took)
				rounds = append(rounds, len(r.rounds))
				if r.took > 10*time.Second {
					over++
				}
			}
			all := make([]string, len(took))
			for i, d := range took {
				all[i] = d.Round(10 * time.Millisecond).String()
			}
			slices.Sort(took)
			slices.Sort(rounds)
			fmt.Fprintf(&b, "| %s | %d | %d | %v | %v | %v | %d of %d | %d / %d / %d | %s |\n", p.Name, pics, count,
				took[0].Round(10*time.Millisecond), took[seeds/2].Round(10*time.Millisecond), took[seeds-1].Round(10*time.Millisecond),
				over, seeds, rounds[0], rounds[seeds/2], rounds[seeds-1], strings.Join(all, ", "))
		}
	}
	t.Logf("the picture cliff on the gate profiles:\n%s", b.String())
}

// TestTraceOneCliffCell logs the rounds of one cell of a clean
// bottleneck, for a look at one case: CLIFF_RATE (bit/s), CLIFF_QUEUE
// (bytes), CLIFF_SIZE (bytes of the board) and CLIFF_LOSS (0 to 1).
func TestTraceOneCliffCell(t *testing.T) {
	cliffSweeps(t)
	rate, _ := strconv.Atoi(os.Getenv("CLIFF_RATE"))
	queue, _ := strconv.Atoi(os.Getenv("CLIFF_QUEUE"))
	size, _ := strconv.Atoi(os.Getenv("CLIFF_SIZE"))
	loss, _ := strconv.ParseFloat(os.Getenv("CLIFF_LOSS"), 64)
	r := runCliff(t, 1, lossyBottleneck(rate, queue, 35*time.Millisecond, loss), size, time.Minute)
	t.Logf("\n%s", r.table())
}
