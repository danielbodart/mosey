package sim

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/userinput"
	"github.com/danielbodart/mosey/spikes/s14-key-echo/layers"
	"github.com/danielbodart/mosey/spikes/s14-key-echo/ssp"
)

// Design is one of the ways S14 compares (ui.md §3.9).
type Design string

const (
	// Terminal is design 1: the terminal alone, as today. It has no UI.
	Terminal Design = "terminal"
	// SharedNoFit is design 2 numbered whole, as SSP numbers any object
	// today (Dan, 2026-12-11).
	SharedNoFit Design = "shared-nofit"
	// SharedFit is design 2: the container with the fit and the hold of
	// ui.md §3.5.
	SharedFit Design = "shared-fit"
	// Separate is design 3: the UI on its own SSP instance, on its own
	// D15 channel of the same UDP path.
	Separate Design = "separate"
)

// Workload is what the GUI surface does while the person types. Each runs
// alone, so that its cost shows.
type Workload string

const (
	None     Workload = "none"
	Progress Workload = "progress"
	List     Workload = "list"
	Large    Workload = "large"
	Hostile  Workload = "hostile"
	Flood    Workload = "flood"
)

// Workloads is every workload, in the order of the tables.
var Workloads = []Workload{None, Progress, List, Large, Hostile, Flood}

// surfaceChange is one surface's changes: its id, its size, and how often
// all of it changes.
type surfaceChange struct {
	id    uint8
	size  int
	every time.Duration
}

// changes is what each workload changes (Dan, 2026-12-11):
//   - progress: a 33-byte change each 200 ms, S13 FINDINGS §5.1 and §6 [M];
//   - list: 40 rows of about 4 KiB, all of them each 2 s [D];
//   - large: a surface of MaxSurface bytes each 10 s [D]; "most of it
//     changes", and the toy's change is the whole surface, so all of it;
//   - hostile: the large surface each 10 ms [D]: faster than the 20 ms
//     floor of the frame interval (ssp.md §6.2), so each mint finds a new
//     surface, as fast as the server takes it;
//   - flood: the large surface each 10 s while the terminal prints
//     without a stop.
func (w Workload) changes() []surfaceChange {
	switch w {
	case Progress:
		return []surfaceChange{{id: 1, size: 33, every: 200 * time.Millisecond}}
	case List:
		return []surfaceChange{{id: 2, size: 4096, every: 2 * time.Second}}
	case Large, Flood:
		return []surfaceChange{{id: 3, size: layers.MaxSurface, every: 10 * time.Second}}
	case Hostile:
		return []surfaceChange{{id: 3, size: layers.MaxSurface, every: 10 * time.Millisecond}}
	}
	return nil
}

// changes is the surface changes of the run: none in design 1, which has
// no UI.
func (cfg Config) changes() []surfaceChange {
	if cfg.Design == Terminal {
		return nil
	}
	return cfg.Workload.changes()
}

// Config is one run.
type Config struct {
	Profile netsim.Profile
	// Rate is the limit in bit/s each way, or 0 for the profile as it is.
	Rate     int
	Design   Design
	Hold     time.Duration
	Starve   time.Duration
	Workload Workload
	Typist   TypistSource
	Seed     uint64
	// Duration is how long the person types and the surface changes.
	Duration time.Duration
}

// Warmup is the time before the first key [D]: the server's first screen
// and the first round-trip samples are not part of the case.
const Warmup = 2 * time.Second

// Drain is the longest a run waits after the last key for every echo
// [D]: longer than any profile's outages but the train's longest (45 s).
const Drain = time.Minute

// Key is one read of the keyboard, measured.
type Key struct {
	Latency time.Duration
	// Lost is a key never echoed by the end of the drain.
	Lost bool
	// Outage is a key typed while the path was in an outage, or whose echo
	// spans one: S5 kept them apart (S5 FINDINGS §3).
	Outage bool
	// Overlap is a key whose echo the server made while a UI change of
	// more than room.Fragment bytes was not acked (ui.md §3.9).
	Overlap bool
}

// Result is what one run measured.
type Result struct {
	Keys []Key
	// UIDelay is, for each surface change the client came to hold, the
	// time from the change at the server until the client held it or a
	// later change of the same surface.
	UIDelay []time.Duration
	// UIChanges is the surface changes the server made, UIHeld those the
	// client came to hold.
	UIChanges, UIHeld int
	// DownBytes and UpBytes are the wire bytes each way, all channels and
	// chaff; DownUIBytes is the UI channel's part in design 3. Dropped is
	// the datagrams the rate limit's queues dropped.
	DownBytes, UpBytes, DownUIBytes, Dropped int
	// Span is the typing time, for rates.
	Span time.Duration
	// Server is the server endpoint's Counts (the terminal's, or the
	// container's), UI the UI endpoint's in design 3.
	Server, UI ssp.Counts
	// Big and Starved are the fit's counts (layers.Policy.Counts).
	Big, Starved int
}

// recorder is what both ends write down while the run goes.
type recorder struct {
	mu                  sync.Mutex
	typed, echoed, made []time.Time
	changes             map[uint8][]*uiChange
	nextHeld, nextAcked map[uint8]int
}

type uiChange struct {
	at, acked, held time.Time
	big             bool
}

func newRecorder() *recorder {
	return &recorder{changes: map[uint8][]*uiChange{}, nextHeld: map[uint8]int{}, nextAcked: map[uint8]int{}}
}

// marker is the change number at the start of each surface: the bytes are
// otherwise opaque, so the client can say which change it holds.
func marker(data []byte) uint64 {
	if len(data) < 8 {
		return 0
	}
	return binary.BigEndian.Uint64(data)
}

// mark sets the time of each change of id up to change m that next has not
// passed yet.
func (r *recorder) mark(id uint8, m uint64, now time.Time, next map[uint8]int, set func(*uiChange)) {
	cs := r.changes[id]
	for next[id] < len(cs) && uint64(next[id]) < m {
		set(cs[next[id]])
		next[id]++
	}
}

// wiring is one design's endpoints, as the two ends' programs see them.
type wiring struct {
	runs []func(context.Context) error
	// The server.
	keys         <-chan struct{}
	stream       func() *userinput.Stream
	push         func()
	setSurface   func(id uint8, data []byte, now time.Time)
	termAcked    <-chan struct{}
	ackedHistory func() uint64
	uiAcked      <-chan struct{}
	ackedSurface func(id uint8) []byte
	typed        func(now time.Time)
	room         ssp.Room
	// The client.
	send        func(*userinput.Stream)
	termChanged <-chan struct{}
	echoed      func() uint64
	uiChanged   <-chan struct{}
	surface     func(id uint8) []byte
	counts      func() (server, ui ssp.Counts)
	pol         *layers.Policy
}

func serverConfig(maxPayload, overhead int) ssp.Config {
	return ssp.Config{Role: ssp.Server, MaxPayload: maxPayload, FrameOverhead: overhead, MaxRemoteBytes: userinput.MaxDiffBytes}
}

func clientConfig(maxPayload, overhead, maxRemote int) ssp.Config {
	return ssp.Config{Role: ssp.Client, MaxPayload: maxPayload, FrameOverhead: overhead, MaxRemoteBytes: maxRemote}
}

// maxUIDiff bounds the toy's `ui` sub-diff: every surface at its largest
// with its record header [derived: MaxSurfaces × (MaxSurface + 4) + 8].
const maxUIDiff = layers.MaxSurfaces*(layers.MaxSurface+4) + 8

// connect makes cfg.Design's endpoints over the two paths. term is the
// server's terminal.
func connect(cfg Config, cp, sp *Path, term *Term) *wiring {
	w := &wiring{typed: func(time.Time) {}}
	grid := term.Grid()
	termEndpoints := func() {
		server := ssp.NewEndpoint[*screen.Grid, *userinput.Stream](sp.Terminal(), serverConfig(MaxPayload, 1), screen.NewGrid(0, 0), userinput.NewStream())
		client := ssp.NewEndpoint[*userinput.Stream, *screen.Grid](cp.Terminal(), clientConfig(MaxPayload, 1, screen.MaxDiff), userinput.NewStream(), screen.NewGrid(0, 0))
		w.runs = append(w.runs, server.Run, client.Run)
		w.keys = server.RemoteChanged()
		w.stream = func() *userinput.Stream { s, _ := server.Remote(); return s }
		w.push = func() { server.Set(grid) }
		w.termAcked = server.AckedChanged()
		w.ackedHistory = func() uint64 { g, _ := server.Acked(); return g.History.Next }
		w.send = client.Set
		w.termChanged = client.RemoteChanged()
		w.echoed = func() uint64 { g, _ := client.Remote(); return g.EchoApplied }
		w.counts = func() (ssp.Counts, ssp.Counts) { return server.Counts(), ssp.Counts{} }
		w.room = server.Room()
	}
	switch cfg.Design {
	case Terminal:
		termEndpoints()
		w.setSurface = func(uint8, []byte, time.Time) {}
	case SharedNoFit, SharedFit:
		pol := &layers.Policy{Fit: cfg.Design == SharedFit, Hold: cfg.Hold, Starve: cfg.Starve}
		w.pol = pol
		st := layers.New(grid, pol)
		server := ssp.NewEndpoint[*layers.State, *userinput.Stream](sp.Terminal(), serverConfig(MaxPayload, 1), layers.New(screen.NewGrid(0, 0), pol), userinput.NewStream())
		client := ssp.NewEndpoint[*userinput.Stream, *layers.State](cp.Terminal(), clientConfig(MaxPayload, 1, screen.MaxDiff+maxUIDiff+32), userinput.NewStream(), layers.New(screen.NewGrid(0, 0), nil))
		w.runs = append(w.runs, server.Run, client.Run)
		w.keys = server.RemoteChanged()
		w.stream = func() *userinput.Stream { s, _ := server.Remote(); return s }
		w.push = func() { server.Set(st) }
		w.setSurface = func(id uint8, data []byte, now time.Time) { st.SetSurface(id, data, now); server.Set(st) }
		w.termAcked = server.AckedChanged()
		w.uiAcked = w.termAcked
		w.ackedHistory = func() uint64 { s, _ := server.Acked(); return s.Terminal().History.Next }
		w.ackedSurface = func(id uint8) []byte { s, _ := server.Acked(); return s.Surface(id) }
		w.typed = pol.Typed
		w.room = server.Room()
		w.send = client.Set
		w.termChanged = client.RemoteChanged()
		w.uiChanged = w.termChanged
		w.echoed = func() uint64 { s, _ := client.Remote(); return s.Terminal().EchoApplied }
		w.surface = func(id uint8) []byte { s, _ := client.Remote(); return s.Surface(id) }
		w.counts = func() (ssp.Counts, ssp.Counts) { return server.Counts(), ssp.Counts{} }
	case Separate:
		termEndpoints()
		// The UI channel's frames have a channel id after the tag, so its
		// MaxPayload is one less and its frame overhead one more
		// (ssp.md §1.2).
		ui := layers.New(nil, nil)
		server := ssp.NewEndpoint[*layers.State, *userinput.Stream](sp.UI(), serverConfig(MaxPayload-1, 2), layers.New(nil, nil), userinput.NewStream())
		client := ssp.NewEndpoint[*userinput.Stream, *layers.State](cp.UI(), clientConfig(MaxPayload-1, 2, maxUIDiff+16), userinput.NewStream(), layers.New(nil, nil))
		w.runs = append(w.runs, server.Run, client.Run)
		w.setSurface = func(id uint8, data []byte, now time.Time) { ui.SetSurface(id, data, now); server.Set(ui) }
		w.uiAcked = server.AckedChanged()
		w.ackedSurface = func(id uint8) []byte { s, _ := server.Acked(); return s.Surface(id) }
		w.room = server.Room()
		w.uiChanged = client.RemoteChanged()
		w.surface = func(id uint8) []byte { s, _ := client.Remote(); return s.Surface(id) }
		termCounts := w.counts
		w.counts = func() (ssp.Counts, ssp.Counts) { t, _ := termCounts(); return t, server.Counts() }
	default:
		panic(fmt.Sprintf("sim: unknown design %q", cfg.Design))
	}
	return w
}

// Run runs cfg in the calling synctest bubble and returns what it
// measured.
func Run(cfg Config) (Result, error) {
	n := netsim.New(cfg.Seed)
	defer n.Close()
	ch, sh := n.NewHost("client"), n.NewHost("server")
	ca, sa := netip.MustParseAddrPort("10.0.0.2:40000"), netip.MustParseAddrPort("10.0.0.1:60001")
	cc, err := ch.Listen(ca)
	if err != nil {
		return Result{}, fmt.Errorf("listening on the client: %w", err)
	}
	sc, err := sh.Listen(sa)
	if err != nil {
		return Result{}, fmt.Errorf("listening on the server: %w", err)
	}
	cfg.Profile.Setup(n, ch, sh, cc)
	var outages []netsim.Window
	for _, l := range []*netsim.Link{n.Link(ch, sh), n.Link(sh, ch)} {
		outages = append(outages, l.Params().Outages...)
	}
	cp, sp := NewPath(cc, sa, cfg.Rate), NewPath(sc, ca, cfg.Rate)
	defer cp.Close()
	defer sp.Close()

	term := NewTerm(80, 24)
	w := connect(cfg, cp, sp, term)
	rec := newRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, len(w.runs))
	for _, r := range w.runs {
		go func() { errs <- r(ctx) }()
	}
	start := time.Now()
	end := start.Add(Warmup + cfg.Duration)
	var apps sync.WaitGroup
	apps.Go(func() { serve(ctx, cfg, w, term, rec, end) })
	watch(ctx, &apps, cfg, w, rec)

	// The person types from the end of the warm-up to the end.
	input := userinput.NewStream()
	typist := cfg.Typist.New(cfg.Seed)
	time.Sleep(Warmup)
	for {
		gap, keys := typist.Next()
		if time.Now().Add(gap).After(end) {
			break
		}
		time.Sleep(gap)
		if len(keys) > userinput.MaxKeyEvent {
			keys = keys[:userinput.MaxKeyEvent]
		}
		rec.mu.Lock()
		rec.typed = append(rec.typed, time.Now())
		rec.echoed = append(rec.echoed, time.Time{})
		rec.mu.Unlock()
		input.Type(keys)
		w.send(input)
	}
	time.Sleep(time.Until(end))
	// The drain: wait for every echo, or Drain.
	for deadline := end.Add(Drain); time.Now().Before(deadline); {
		rec.mu.Lock()
		all := len(rec.typed) == 0 || !rec.echoed[len(rec.echoed)-1].IsZero()
		rec.mu.Unlock()
		if all {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	apps.Wait()
	var runErr error
	for range w.runs {
		if err := <-errs; !errors.Is(err, context.Canceled) {
			runErr = errors.Join(runErr, fmt.Errorf("an endpoint stopped: %w", err))
		}
	}
	if runErr != nil {
		return Result{}, runErr
	}

	res := Result{Span: cfg.Duration}
	res.Server, res.UI = w.counts()
	if w.pol != nil {
		res.Big, res.Starved = w.pol.Counts()
	}
	down, downUI, d1 := sp.Sent()
	up, upUI, d2 := cp.Sent()
	res.DownBytes, res.DownUIBytes, res.UpBytes, res.Dropped = down+downUI, downUI, up+upUI, d1+d2

	rec.mu.Lock()
	defer rec.mu.Unlock()
	inOutage := func(from, to time.Time) bool {
		for _, o := range outages {
			if from.Before(n.Start().Add(o.End)) && !to.Before(n.Start().Add(o.Start)) {
				return true
			}
		}
		return false
	}
	var big []*uiChange
	for _, cs := range rec.changes {
		for _, c := range cs {
			res.UIChanges++
			if !c.held.IsZero() {
				res.UIHeld++
				res.UIDelay = append(res.UIDelay, c.held.Sub(c.at))
			}
			if c.big {
				big = append(big, c)
			}
		}
	}
	finish := time.Now()
	for i, typed := range rec.typed {
		k := Key{}
		echoed := rec.echoed[i]
		if echoed.IsZero() {
			k.Lost = true
			echoed = finish
		}
		k.Latency = echoed.Sub(typed)
		k.Outage = inOutage(typed, echoed)
		if i < len(rec.made) && !rec.made[i].IsZero() {
			made := rec.made[i]
			for _, c := range big {
				if !made.Before(c.at) && (c.acked.IsZero() || made.Before(c.acked)) {
					k.Overlap = true
					break
				}
			}
		}
		res.Keys = append(res.Keys, k)
	}
	return res, nil
}

// watch starts the client's watchers: the echo of each key, and the
// surfaces it holds.
func watch(ctx context.Context, apps *sync.WaitGroup, cfg Config, w *wiring, rec *recorder) {
	ids := []uint8{}
	for _, c := range cfg.changes() {
		ids = append(ids, c.id)
	}
	onTerm := func() {
		e := w.echoed()
		now := time.Now()
		rec.mu.Lock()
		for i := uint64(0); i < e && i < uint64(len(rec.echoed)); i++ {
			if rec.echoed[i].IsZero() {
				rec.echoed[i] = now
			}
		}
		rec.mu.Unlock()
	}
	onUI := func() {
		now := time.Now()
		for _, id := range ids {
			m := marker(w.surface(id))
			rec.mu.Lock()
			rec.mark(id, m, now, rec.nextHeld, func(c *uiChange) { c.held = now })
			rec.mu.Unlock()
		}
	}
	loop := func(ch <-chan struct{}, f func()) {
		apps.Go(func() {
			for {
				select {
				case <-ch:
					f()
				case <-ctx.Done():
					return
				}
			}
		})
	}
	switch {
	case w.uiChanged == nil || len(ids) == 0:
		loop(w.termChanged, onTerm)
	case w.uiChanged == w.termChanged:
		loop(w.termChanged, func() { onTerm(); onUI() })
	default:
		loop(w.termChanged, onTerm)
		loop(w.uiChanged, onUI)
	}
}

// echoAckDelay is how long the program must have had a key before the
// echo ack names it [P §3.2], ssp.md §11.
const echoAckDelay = 50 * time.Millisecond

// serve is the server's program: proto, the echo server, the workload's
// surfaces and the flood, on one goroutine, as proto is.
func serve(ctx context.Context, cfg Config, w *wiring, term *Term, rec *recorder, end time.Time) {
	grid := term.Grid()
	push := func() {
		term.Sync()
		w.push()
	}
	push()

	// The surfaces: a pool of random bytes, so the DEFLATE of each change
	// saves nothing, and the size of each instruction is the size of the
	// change.
	r := rand.New(rand.NewPCG(cfg.Seed, 0x5375))
	pool := make([]byte, 4*layers.MaxSurface)
	for i := range pool {
		pool[i] = byte(r.Uint32())
	}
	type ticker struct {
		surfaceChange
		next time.Time
		n    uint64
	}
	var ticks []*ticker
	for _, c := range cfg.changes() {
		ticks = append(ticks, &ticker{surfaceChange: c, next: time.Now().Add(Warmup + c.every)})
	}
	change := func(t *ticker, now time.Time) {
		t.n++
		off := int(t.n%4) * layers.MaxSurface
		data := make([]byte, t.size)
		copy(data, pool[off:off+t.size])
		binary.BigEndian.PutUint64(data, t.n)
		big := changeSize(t.size) > w.room.Fragment
		rec.mu.Lock()
		rec.changes[t.id] = append(rec.changes[t.id], &uiChange{at: now, big: big})
		rec.mu.Unlock()
		w.setSurface(t.id, data, now)
	}

	// The flood: proto reads the pty only while the client lacks fewer
	// than a quarter of the history window, and then at most a quarter of
	// it in bytes (screen.md §2.5).
	window := uint64(screen.WindowLines(80))
	flood := func() {
		if cfg.Workload != Flood || !time.Now().Before(end) {
			return
		}
		u := grid.History.Next - w.ackedHistory()
		read := false
		for u < window/4 {
			k := 0
			for term.SeqLineBytes(k+1) <= int(window/4) {
				k++
			}
			term.Seq(k)
			u += uint64(k)
			read = true
			term.Sync()
		}
		if read {
			w.push()
		}
	}
	var applied uint64
	type ack struct {
		at time.Time
		n  uint64
	}
	var acks []ack
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	floodStarted := false
	for {
		now := time.Now()
		next := now.Add(time.Hour)
		for _, t := range ticks {
			for !t.next.After(now) && now.Before(end) {
				change(t, now)
				t.next = t.next.Add(t.every)
			}
			if t.next.Before(next) && t.next.Before(end) {
				next = t.next
			}
		}
		if len(acks) > 0 && !acks[0].at.After(now) {
			for len(acks) > 0 && !acks[0].at.After(now) {
				grid.EchoAck = acks[0].n
				acks = acks[1:]
			}
			push()
		}
		if len(acks) > 0 && acks[0].at.Before(next) {
			next = acks[0].at
		}
		if cfg.Workload == Flood && !floodStarted {
			if !now.Before(start(end, cfg)) {
				floodStarted = true
				flood()
			} else if s := start(end, cfg); s.Before(next) {
				next = s
			}
		}
		timer.Reset(time.Until(next))
		select {
		case <-ctx.Done():
			return
		case <-w.keys:
			events := w.stream().Since(applied)
			now := time.Now()
			for _, e := range events {
				term.Write(e.Keys)
				applied++
				acks = append(acks, ack{at: now.Add(echoAckDelay), n: applied})
				rec.mu.Lock()
				rec.made = append(rec.made, now)
				rec.mu.Unlock()
			}
			if len(events) > 0 {
				w.typed(now)
				grid.EchoApplied = applied
				grid.InputConsumed = applied
				push()
			}
		case <-w.termAcked:
			if floodStarted {
				flood()
			}
			if w.uiAcked == w.termAcked {
				ackUI(cfg, w, rec)
			}
		case <-uiAckedOnly(w):
			ackUI(cfg, w, rec)
		case <-timer.C:
		}
	}
}

// start is when the typing, the surfaces and the flood start.
func start(end time.Time, cfg Config) time.Time { return end.Add(-cfg.Duration) }

// uiAckedOnly is the UI endpoint's AckedChanged when it is not the
// terminal's, else nil, which a select never takes.
func uiAckedOnly(w *wiring) <-chan struct{} {
	if w.uiAcked == w.termAcked {
		return nil
	}
	return w.uiAcked
}

// ackUI marks the surface changes the client has acked.
func ackUI(cfg Config, w *wiring, rec *recorder) {
	now := time.Now()
	for _, c := range cfg.changes() {
		m := marker(w.ackedSurface(c.id))
		rec.mu.Lock()
		rec.mark(c.id, m, now, rec.nextAcked, func(u *uiChange) { u.acked = now })
		rec.mu.Unlock()
	}
}

// changeSize is the size of one surface change of size bytes: its record
// in the `ui` sub-diff (layers.changeLen), id, length and bytes.
func changeSize(size int) int {
	n := 1
	for v := uint64(size); v >= 0x80; v >>= 7 {
		n++
	}
	return 1 + n + size
}
