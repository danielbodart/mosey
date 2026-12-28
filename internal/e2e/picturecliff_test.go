//go:build linux

package e2e

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/predict"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The picture cliff, end to end (docs/spikes/s14-picture-cliff/
// FINDINGS.md §3). A real client and server cross a profile. The user
// types S14's keys and the program prints a tick each 250 ms. Ten
// seconds into the typing, a test owner makes one surface with pictures,
// as a2ui's TestASurfaceWithPicturesArrivesWhole does. The test measures
// key echo, the delay of each tick, and when the client holds the
// surface. A run with no pictures, on the same seed, types the same keys
// at the same times: it is the control. These tests measure; they hold
// SSP to no number.

// cliffTickEvery is how often the program prints a tick: a clock or a
// progress line, output that the user does not cause.
const cliffTickEvery = 250 * time.Millisecond

// cliffPicturesAt is when, after the typing starts, the owner makes the
// surface.
const cliffPicturesAt = 10 * time.Second

// tickCounter is counter with a tick: after each key, and each
// cliffTickEvery, it prints the count of keys and of ticks at the start
// of the top row. It keeps when it made each tick.
type tickCounter struct {
	*counter
	tick  *time.Ticker
	mu    sync.Mutex
	ticks []time.Time
}

func newTickCounter() *tickCounter {
	return &tickCounter{counter: newCounter(), tick: time.NewTicker(cliffTickEvery)}
}

func (c *tickCounter) Read(p []byte) (int, error) {
	select {
	case <-c.ready:
	case <-c.tick.C:
		c.mu.Lock()
		c.ticks = append(c.ticks, time.Now())
		c.mu.Unlock()
	case <-c.done:
		return 0, io.EOF
	}
	c.counter.mu.Lock()
	n := c.n
	c.counter.mu.Unlock()
	c.mu.Lock()
	k := len(c.ticks)
	c.mu.Unlock()
	return copy(p, fmt.Appendf(nil, "\r%0*d %0*d", counterDigits, n, counterDigits, k)), nil
}

func (c *tickCounter) Close() error {
	c.tick.Stop()
	return c.counter.Close()
}

func (c *tickCounter) made() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.ticks)
}

// tickPainter is countPainter that reads the tick count too.
type tickPainter struct {
	countPainter
	tmu   sync.Mutex
	ticks []time.Time
}

func (c *tickPainter) Render(g *screen.Grid) error {
	if err := c.countPainter.Render(g); err != nil {
		return err
	}
	cols, rows := g.Size()
	if rows == 0 || cols < 2*counterDigits+1 {
		return nil
	}
	n := 0
	for x := counterDigits + 1; x < 2*counterDigits+1; x++ {
		t := g.Cell(x, 0).Text
		if len(t) != 1 || t[0] < '0' || t[0] > '9' {
			return nil
		}
		n = n*10 + int(t[0]-'0')
	}
	c.tmu.Lock()
	for len(c.ticks) < n {
		c.ticks = append(c.ticks, time.Now())
	}
	c.tmu.Unlock()
	return nil
}

func (c *tickPainter) shown() []time.Time {
	c.tmu.Lock()
	defer c.tmu.Unlock()
	return slices.Clone(c.ticks)
}

// arrivalSurfaces is simSurfaces that keeps when the client first held a
// surface.
type arrivalSurfaces struct {
	mu sync.Mutex
	at time.Time
}

func (a *arrivalSurfaces) Surfaces(s *a2ui.Surfaces) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.at.IsZero() && s.Len() > 0 {
		a.at = time.Now()
	}
}

func (a *arrivalSurfaces) Actions() <-chan a2ui.ActionEvent { return nil }

func (a *arrivalSurfaces) arrived() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.at
}

// picturesLine is the createSurface line of a surface with n PNG
// pictures of MaxSurfaceImageBytes/MaxImages bytes each: a 1 by 1 PNG
// with random bytes after its end, which DEFLATE cannot make smaller, as
// in a2ui's pictureSurface.
func picturesLine(t *testing.T, n int) string {
	t.Helper()
	r := rand.New(rand.NewPCG(3, 4))
	var head bytes.Buffer
	if err := png.Encode(&head, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	var ids, comps []string
	for i := range n {
		b := append([]byte(nil), head.Bytes()...)
		for len(b) < a2ui.MaxSurfaceImageBytes/a2ui.MaxImages {
			b = append(b, byte(r.Uint32()))
		}
		id := string(rune('a' + i))
		ids = append(ids, `"`+id+`"`)
		comps = append(comps, `{"id":"`+id+`","component":"Image","url":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(b)+`"}`)
	}
	return createLine("pictures", `[{"id":"root","component":"Column","children":[`+strings.Join(ids, ",")+`]},`+strings.Join(comps, ",")+`]`, `{}`)
}

// cliffE2E is one run's result.
type cliffE2E struct {
	// keys and ticks are each one's time from made to shown. typed is
	// when each key was typed, made when each tick was made, from the
	// network's start.
	keys, ticks  []time.Duration
	typed, made  []time.Duration
	sent, landed time.Duration
	// dropped is how many datagrams the server's link dropped at its
	// queue.
	dropped int
}

// runCliffE2E is one run on p with seed: keys keys typed, and, unless
// line is empty, the owner's line written cliffPicturesAt into the
// typing.
func runCliffE2E(t *testing.T, p netsim.Profile, seed uint64, keys int, line string) cliffE2E {
	var out cliffE2E
	synctest.Test(t, func(t *testing.T) {
		n := newSimNetSeeded(t, p, seed)
		attached := &attachLog{}
		n.log = slog.New(attached)
		ctx, cancel := context.WithCancel(context.Background())
		term := &gateTerminal{keys: make(chan byte), resized: make(chan struct{})}
		paint := &tickPainter{countPainter: countPainter{changed: make(chan struct{}, 1)}}
		prog := newTickCounter()
		surf := &arrivalSurfaces{}
		var srv *server.Session
		served := n.serveWith(t, ctx, prog, func(s *server.Session) { srv = s })
		connected := n.connectWith(ctx, term, func(s *client.Session) {
			s.Painter = paint
			s.Predict = predict.Never
			s.Surfaces = surf
		})
		var owner net.Conn
		var ownerDone sync.WaitGroup
		defer func() {
			if owner != nil {
				owner.Close()
				ownerDone.Wait()
			}
			cancel()
			close(term.keys)
			prog.Close()
			<-served
			<-connected
		}()
		time.Sleep(5 * time.Second)
		if !attached.carriesUI() {
			t.Fatal("the connection does not carry ui")
		}
		start := n.net.Start()
		if line != "" {
			mine, proto := net.Pipe()
			srv.UIConn(proto, ipc.OriginUser)
			owner = mine
			ownerDone.Add(2)
			go func() {
				defer ownerDone.Done()
				lines := bufio.NewScanner(mine)
				lines.Buffer(nil, 1<<20)
				for first := true; lines.Scan(); first = false {
					if first && uisock.IsCapabilities([]byte(lines.Text()+"\n")) {
						continue
					}
					t.Errorf("proto refused the owner's line: %.200s", lines.Text())
				}
			}()
			go func() {
				defer ownerDone.Done()
				time.Sleep(cliffPicturesAt)
				out.sent = time.Since(start)
				if _, err := mine.Write([]byte(line + "\n")); err != nil {
					t.Errorf("writing the owner's line: %v", err)
				}
			}()
		}
		for i, gap := range gateTypistGaps(seed, keys) {
			time.Sleep(gap)
			key := byte('a' + i%26)
			if i%40 == 39 {
				key = '\r'
			}
			term.keys <- key
		}
		deadline := time.After(15 * time.Minute)
		for paint.count() < keys || line != "" && surf.arrived().IsZero() {
			select {
			case <-paint.changed:
			case <-time.After(time.Second):
			case <-deadline:
				t.Fatalf("%d of %d keys echoed, surface held %v, after 15 minutes", paint.count(), keys, !surf.arrived().IsZero())
			}
		}
		read, echoed := term.times(), paint.times()
		for i := range keys {
			out.keys = append(out.keys, echoed[i].Sub(read[i]))
			out.typed = append(out.typed, read[i].Sub(start))
		}
		made, shown := prog.made(), paint.shown()
		for i := range min(len(made), len(shown)) {
			out.ticks = append(out.ticks, shown[i].Sub(made[i]))
			out.made = append(out.made, made[i].Sub(start))
		}
		if a := surf.arrived(); !a.IsZero() {
			out.landed = a.Sub(start)
		}
		out.dropped = n.net.Stats()["server->client"].DroppedQueue
	})
	return out
}

// window is the values of ds whose time in at falls in [from, to).
func window(ds, at []time.Duration, from, to time.Duration) []time.Duration {
	var out []time.Duration
	for i, d := range ds {
		if at[i] >= from && at[i] < to {
			out = append(out, d)
		}
	}
	return out
}

// summary is p50 / p95 / max of ds in ms, and how many.
func summary(ds []time.Duration) string {
	if len(ds) == 0 {
		return "none"
	}
	p := percentilesOf(ds)
	ms := func(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d)/float64(time.Millisecond)) }
	return fmt.Sprintf("%s / %s / %s (%d)", ms(p[0]), ms(p[1]), ms(slices.Max(ds)), len(ds))
}

// TestTheTerminalWhileAPictureSurfaceCrossesASlowLink measures question 1
// of the picture cliff: the terminal's key echo and tick delay while a
// surface of four pictures crosses train, train-1mbit and train-256k,
// against the same seed with no surface.
func TestTheTerminalWhileAPictureSurfaceCrossesASlowLink(t *testing.T) {
	if os.Getenv("MOSEY_MEASURE_CLIFF") == "" {
		t.Skip("a measurement for docs/spikes/s14-picture-cliff; set MOSEY_MEASURE_CLIFF=1 to run it")
	}
	skipUntilBuilt(t, allPackages...)
	const seeds, keys = 8, 1200
	line := picturesLine(t, a2ui.MaxImages)
	profiles := []netsim.Profile{netsim.Train()}
	profiles = append(profiles, netsim.GateProfiles()...)
	type pair struct{ with, without cliffE2E }
	res := make([][]pair, len(profiles))
	t.Run("measure", func(t *testing.T) {
		for i, p := range profiles {
			res[i] = make([]pair, seeds)
			for s := range seeds {
				seed := uint64(s + 1)
				t.Run(fmt.Sprintf("%s/seed-%d", p.Name, seed), func(t *testing.T) {
					t.Parallel()
					res[i][s] = pair{runCliffE2E(t, p, seed, keys, line), runCliffE2E(t, p, seed, keys, "")}
				})
			}
		}
	})
	var b strings.Builder
	b.WriteString("ms, p50 / p95 / max (count). The window is from the owner's line until the client holds the surface; the control is the same seed with no surface, in the same window.\n")
	b.WriteString("| profile | seed | surface took | keys in window | control | ticks in window | control | keys, the 60 s after | control | queue drops | control |\n|---|---|---|---|---|---|---|---|---|---|---|\n")
	for i, p := range profiles {
		for s, r := range res[i] {
			w, c := r.with, r.without
			from, to := w.sent, w.landed
			fmt.Fprintf(&b, "| %s | %d | %v | %s | %s | %s | %s | %s | %s | %d | %d |\n", p.Name, s+1, (to - from).Round(10*time.Millisecond),
				summary(window(w.keys, w.typed, from, to)), summary(window(c.keys, c.typed, from, to)),
				summary(window(w.ticks, w.made, from, to)), summary(window(c.ticks, c.made, from, to)),
				summary(window(w.keys, w.typed, to, to+time.Minute)), summary(window(c.keys, c.typed, to, to+time.Minute)),
				w.dropped, c.dropped)
		}
	}
	t.Logf("the terminal while four pictures cross:\n%s", b.String())
}

// burstProgram is tickCounter that also prints a burst once, at
// cliffPicturesAt into the run: a full redraw or a run of scrollback.
// Each print homes the cursor first, so the counts stay on the top row
// whatever the burst scrolled. It reads out what it has to print in as
// many reads as the reader asks for.
type burstProgram struct {
	*tickCounter
	burst   <-chan []byte
	pending []byte
	sentAt  time.Time
}

func (b *burstProgram) Read(p []byte) (int, error) {
	if len(b.pending) == 0 {
		select {
		case burst := <-b.burst:
			b.sentAt = time.Now()
			b.pending = burst
		case <-b.ready:
		case <-b.tick.C:
			b.mu.Lock()
			b.ticks = append(b.ticks, time.Now())
			b.mu.Unlock()
		case <-b.done:
			return 0, io.EOF
		}
		b.counter.mu.Lock()
		n := b.n
		b.counter.mu.Unlock()
		b.mu.Lock()
		k := len(b.ticks)
		b.mu.Unlock()
		b.pending = append(b.pending, fmt.Appendf(nil, "\x1b[H%0*d %0*d", counterDigits, n, counterDigits, k)...)
	}
	c := copy(p, b.pending)
	b.pending = b.pending[c:]
	return c, nil
}

// endPainter is tickPainter that keeps when the bottom row first starts
// with burstEnd: when the client holds the end of the burst.
type endPainter struct {
	tickPainter
	emu sync.Mutex
	end time.Time
}

const burstEnd = "#END#"

func (c *endPainter) Render(g *screen.Grid) error {
	if err := c.tickPainter.Render(g); err != nil {
		return err
	}
	cols, rows := g.Size()
	if rows == 0 || cols < len(burstEnd) {
		return nil
	}
	for x := range len(burstEnd) {
		if t := g.Cell(x, rows-1).Text; t != burstEnd[x:x+1] {
			return nil
		}
	}
	c.emu.Lock()
	if c.end.IsZero() {
		c.end = time.Now()
	}
	c.emu.Unlock()
	return nil
}

func (c *endPainter) ended() time.Time {
	c.emu.Lock()
	defer c.emu.Unlock()
	return c.end
}

// sizedTerminal is gateTerminal at a size of its own.
type sizedTerminal struct {
	*gateTerminal
	cols, rows int
}

func (s sizedTerminal) Size() (int, int, error) { return s.cols, s.rows, nil }

// randomRedraw is a full screen of cols by rows of random printable text,
// each cell in a random one of the 256 colours, then burstEnd at the
// start of the bottom row.
func randomRedraw(seed uint64, cols, rows int) []byte {
	r := rand.New(rand.NewPCG(seed, 0x7264))
	var b bytes.Buffer
	b.WriteString("\x1b[H")
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[%d;1H", y+1)
		for range cols {
			fmt.Fprintf(&b, "\x1b[38;5;%dm%c", r.IntN(256), rune(0x21+r.IntN(0x7e-0x21)))
		}
	}
	fmt.Fprintf(&b, "\x1b[0m\x1b[%d;1H%s", rows, burstEnd)
	return b.Bytes()
}

// randomLog is lines lines of cols random printable characters, as a
// build log scrolls them, then burstEnd on the line after.
func randomLog(seed uint64, cols, lines int) []byte {
	r := rand.New(rand.NewPCG(seed, 0x6c6f67))
	var b bytes.Buffer
	b.WriteString("\x1b[999;1H\r\n")
	for range lines {
		for range cols {
			b.WriteByte(byte(0x21 + r.IntN(0x7e-0x21)))
		}
		b.WriteString("\r\n")
	}
	b.WriteString(burstEnd)
	return b.Bytes()
}

// runBurstE2E is runCliffE2E with the terminal alone, of cols by rows,
// and the program's burst in place of the owner's surface. With burst
// nil it is the control.
func runBurstE2E(t *testing.T, p netsim.Profile, seed uint64, keys, cols, rows int, burst []byte) cliffE2E {
	var out cliffE2E
	synctest.Test(t, func(t *testing.T) {
		n := newSimNetSeeded(t, p, seed)
		ctx, cancel := context.WithCancel(context.Background())
		term := sizedTerminal{&gateTerminal{keys: make(chan byte), resized: make(chan struct{})}, cols, rows}
		paint := &endPainter{tickPainter: tickPainter{countPainter: countPainter{changed: make(chan struct{}, 1)}}}
		bursts := make(chan []byte, 1)
		prog := &burstProgram{tickCounter: newTickCounter(), burst: bursts}
		served := n.serveWith(t, ctx, prog, nil)
		connected := n.connectWith(ctx, term, func(s *client.Session) {
			s.Painter = paint
			s.Predict = predict.Never
		})
		defer func() {
			cancel()
			close(term.keys)
			prog.Close()
			<-served
			<-connected
		}()
		time.Sleep(5 * time.Second)
		start := n.net.Start()
		if burst != nil {
			go func() {
				time.Sleep(cliffPicturesAt)
				out.sent = time.Since(start)
				bursts <- burst
			}()
		}
		for i, gap := range gateTypistGaps(seed, keys) {
			time.Sleep(gap)
			key := byte('a' + i%26)
			if i%40 == 39 {
				key = '\r'
			}
			term.keys <- key
		}
		deadline := time.After(15 * time.Minute)
		for paint.count() < keys || burst != nil && paint.ended().IsZero() {
			select {
			case <-paint.changed:
			case <-time.After(time.Second):
			case <-deadline:
				t.Fatalf("%d of %d keys echoed, burst shown %v, after 15 minutes", paint.count(), keys, !paint.ended().IsZero())
			}
		}
		read, echoed := term.times(), paint.times()
		for i := range keys {
			out.keys = append(out.keys, echoed[i].Sub(read[i]))
			out.typed = append(out.typed, read[i].Sub(start))
		}
		made, shown := prog.made(), paint.shown()
		for i := range min(len(made), len(shown)) {
			out.ticks = append(out.ticks, shown[i].Sub(made[i]))
			out.made = append(out.made, made[i].Sub(start))
		}
		if e := paint.ended(); !e.IsZero() {
			out.landed = e.Sub(start)
		}
		out.dropped = n.net.Stats()["server->client"].DroppedQueue
	})
	return out
}

// burstDiffSize is the size of the screen diff that burst makes on an
// emulator of cols by rows, after DEFLATE, as SSP compresses it
// (ssp.md §4.1): what one instruction would carry if it all went in one.
func burstDiffSize(t *testing.T, cols, rows int, burst []byte) (raw, deflated int) {
	t.Helper()
	em, err := emu.New(cols, rows, emu.Options{ScrollbackCells: emu.DefaultScrollbackCells})
	if err != nil {
		t.Fatal(err)
	}
	defer em.Close()
	var before, after screen.Grid
	em.Snapshot(&before)
	em.Write(burst)
	em.Snapshot(&after)
	d := after.Diff(&before)
	var z bytes.Buffer
	w, err := flate.NewWriter(&z, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(d)
	_ = w.Close()
	return len(d), z.Len()
}

// TestTheTerminalAloneWithALargeScreenDiff measures question 5 of the
// picture cliff: with no UI channel, a full redraw of a large terminal
// or a run of scrollback, on train, train-1mbit and train-256k: how long
// the client takes to show it, and what key echo and the ticks cost
// meanwhile, against the same seed with no burst.
func TestTheTerminalAloneWithALargeScreenDiff(t *testing.T) {
	if os.Getenv("MOSEY_MEASURE_CLIFF") == "" {
		t.Skip("a measurement for docs/spikes/s14-picture-cliff; set MOSEY_MEASURE_CLIFF=1 to run it")
	}
	skipUntilBuilt(t, allPackages...)
	const seeds, keys = 4, 600
	type workload struct {
		name       string
		cols, rows int
		burst      []byte
	}
	works := []workload{
		{"redraw 80x24", 80, 24, randomRedraw(1, 80, 24)},
		{"redraw 200x60", 200, 60, randomRedraw(1, 200, 60)},
		{"redraw 300x90", 300, 90, randomRedraw(1, 300, 90)},
		{"log 1000 lines at 120", 120, 40, randomLog(1, 120, 1000)},
		{"log 1000 lines at 200", 200, 60, randomLog(1, 200, 1000)},
	}
	var sizes strings.Builder
	for _, w := range works {
		raw, z := burstDiffSize(t, w.cols, w.rows, w.burst)
		fmt.Fprintf(&sizes, "| %s | %d | %d |\n", w.name, raw, z)
	}
	profiles := []netsim.Profile{netsim.Train()}
	profiles = append(profiles, netsim.GateProfiles()...)
	type pair struct{ with, without cliffE2E }
	res := make([][][]pair, len(profiles))
	t.Run("measure", func(t *testing.T) {
		for i, p := range profiles {
			res[i] = make([][]pair, len(works))
			for j, w := range works {
				res[i][j] = make([]pair, seeds)
				for s := range seeds {
					seed := uint64(s + 1)
					t.Run(fmt.Sprintf("%s/%s/seed-%d", p.Name, w.name, seed), func(t *testing.T) {
						t.Parallel()
						res[i][j][s] = pair{runBurstE2E(t, p, seed, keys, w.cols, w.rows, w.burst), runBurstE2E(t, p, seed, keys, w.cols, w.rows, nil)}
					})
				}
			}
		}
	})
	var b strings.Builder
	b.WriteString("the burst's one diff from the screen before, in bytes:\n| burst | diff | DEFLATE |\n|---|---|---|\n" + sizes.String())
	b.WriteString("\nms, p50 / p95 / max (count). The window is from the burst until the client shows its end; the control is the same seed with no burst.\n")
	b.WriteString("| profile | burst | seed | took | keys in window | control | ticks in window | control | queue drops | control |\n|---|---|---|---|---|---|---|---|---|---|\n")
	for i, p := range profiles {
		for j, w := range works {
			for s, r := range res[i][j] {
				x, c := r.with, r.without
				from, to := x.sent, x.landed
				fmt.Fprintf(&b, "| %s | %s | %d | %v | %s | %s | %s | %s | %d | %d |\n", p.Name, w.name, s+1, (to - from).Round(10*time.Millisecond),
					summary(window(x.keys, x.typed, from, to)), summary(window(c.keys, c.typed, from, to)),
					summary(window(x.ticks, x.made, from, to)), summary(window(c.ticks, c.made, from, to)),
					x.dropped, c.dropped)
			}
		}
	}
	t.Logf("the terminal alone with a large screen diff:\n%s", b.String())
}
