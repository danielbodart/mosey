package sim

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/mosey/spikes/s14-key-echo/ssp"
)

// Cell is one cell of the tables: everything a run is but its seed.
type Cell struct {
	Typist   string
	Profile  string
	Rate     int
	Design   Design
	Hold     time.Duration
	Starve   time.Duration
	Workload Workload
}

// Pool is the runs of one cell over its seeds, pooled as S5 pooled them
// (S5 FINDINGS §3).
type Pool struct {
	Cell
	Seeds      int
	Keys       []Key
	UIDelay    []time.Duration
	UIChanges  int
	UIHeld     int
	Down, Up   int
	DownUI     int
	Dropped    int
	Span       time.Duration
	BigChanges int
	Collisions int
	Server     ssp.Counts
	UI         ssp.Counts
}

// Add pools one run.
func (p *Pool) Add(r Result) {
	p.Seeds++
	p.Keys = append(p.Keys, r.Keys...)
	p.UIDelay = append(p.UIDelay, r.UIDelay...)
	p.UIChanges += r.UIChanges
	p.UIHeld += r.UIHeld
	p.Down += r.DownBytes
	p.Up += r.UpBytes
	p.DownUI += r.DownUIBytes
	p.Dropped += r.Dropped
	p.Span += r.Span
	p.BigChanges += r.BigChanges
	p.Collisions += r.Collisions
	p.Server.Minted += r.Server.Minted
	p.Server.MultiFragment += r.Server.MultiFragment
	p.UI.Minted += r.UI.Minted
	p.UI.MultiFragment += r.UI.MultiFragment
}

// Row is a pool's numbers, as the tables print them.
type Row struct {
	Cell
	Seeds                                    int
	Main, Overlap, InFlight, Outage, UIDelay summary
	Lost                                     int
	UIChanges, UIHeld                        int
	BigChanges, Collisions                   int
	// DownKBMin and UpKBMin are kB a minute of typing each way.
	DownKBMin, UpKBMin, DownUIKBMin float64
	Dropped                         int
	Server, UI                      ssp.Counts
}

// Row summarises the pool. Main is the keys outside outages; Overlap and
// InFlight the keys outside outages whose echo overlapped a large UI
// change, from its making or from its first send; Outage the keys typed in
// or just before an outage (S5 FINDINGS §3).
func (p *Pool) Row() Row {
	r := Row{Cell: p.Cell, Seeds: p.Seeds, UIChanges: p.UIChanges, UIHeld: p.UIHeld,
		BigChanges: p.BigChanges, Collisions: p.Collisions, Dropped: p.Dropped, Server: p.Server, UI: p.UI}
	r.Main = summarise(p.Keys, func(k Key) bool { return !k.Outage })
	r.Overlap = summarise(p.Keys, func(k Key) bool { return !k.Outage && k.Overlap })
	r.InFlight = summarise(p.Keys, func(k Key) bool { return !k.Outage && k.InFlight })
	r.Outage = summarise(p.Keys, func(k Key) bool { return k.Outage })
	for _, k := range p.Keys {
		if k.Lost {
			r.Lost++
		}
	}
	r.UIDelay = percentiles(p.UIDelay)
	if mins := p.Span.Minutes(); mins > 0 {
		r.DownKBMin = float64(p.Down) / 1000 / mins
		r.UpKBMin = float64(p.Up) / 1000 / mins
		r.DownUIKBMin = float64(p.DownUI) / 1000 / mins
	}
	return r
}

// designOrder is the order of the designs in the tables: the three under
// decision first, then the two references.
var designOrder = map[Design]int{Terminal: 0, Separate: 1, SeparatePaced: 2, SeparateLedbat: 3, SharedNoFit: 4, SharedFit: 5}

// SortRows orders rows by typist, profile, rate, workload and design.
func SortRows(rows []Row, typists, profiles []string) {
	index := func(xs []string) map[string]int {
		m := map[string]int{}
		for i, x := range xs {
			m[x] = i
		}
		return m
	}
	ty, pr := index(typists), index(profiles)
	workloads := map[Workload]int{}
	for i, w := range Workloads {
		workloads[w] = i
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(ty[a.Typist], ty[b.Typist]),
			cmp.Compare(pr[a.Profile], pr[b.Profile]),
			cmp.Compare(a.Rate, b.Rate),
			cmp.Compare(workloads[a.Workload], workloads[b.Workload]),
			cmp.Compare(designOrder[a.Design], designOrder[b.Design]),
		)
	})
}

// ms prints a duration in milliseconds, or "-" for none.
func ms(d time.Duration, n int) string {
	if n == 0 {
		return "-"
	}
	return strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 0, 64)
}

func rateName(r int) string {
	if r == 0 {
		return "as is"
	}
	if r < 1_000_000 {
		return fmt.Sprintf("%g kbit/s", float64(r)/1e3)
	}
	return fmt.Sprintf("%g Mbit/s", float64(r)/1e6)
}

// WriteCSV writes every row with every number.
func WriteCSV(w io.Writer, rows []Row) error {
	c := csv.NewWriter(w)
	head := []string{"typist", "profile", "rate_bps", "design", "hold_ms", "starve_ms", "workload", "seeds",
		"keys", "p50_ms", "p95_ms", "p99_ms", "max_ms",
		"inflight_keys", "inflight_p50_ms", "inflight_p95_ms", "inflight_p99_ms", "big_changes", "collisions",
		"overlap_keys", "overlap_p50_ms", "overlap_p95_ms", "overlap_p99_ms",
		"outage_keys", "outage_p50_ms", "outage_p95_ms", "lost",
		"ui_changes", "ui_held", "ui_delay_p50_ms", "ui_delay_p95_ms", "ui_delay_p99_ms",
		"down_kB_min", "down_ui_kB_min", "up_kB_min", "queue_dropped",
		"minted", "multi_fragment", "ui_minted", "ui_multi_fragment"}
	if err := c.Write(head); err != nil {
		return fmt.Errorf("writing the CSV header: %w", err)
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	i := strconv.Itoa
	for _, r := range rows {
		rec := []string{r.Typist, r.Profile, i(r.Rate), string(r.Design), i(int(r.Hold.Milliseconds())), i(int(r.Starve.Milliseconds())), string(r.Workload), i(r.Seeds),
			i(r.Main.n), ms(r.Main.p50, r.Main.n), ms(r.Main.p95, r.Main.n), ms(r.Main.p99, r.Main.n), ms(r.Main.max, r.Main.n),
			i(r.InFlight.n), ms(r.InFlight.p50, r.InFlight.n), ms(r.InFlight.p95, r.InFlight.n), ms(r.InFlight.p99, r.InFlight.n), i(r.BigChanges), i(r.Collisions),
			i(r.Overlap.n), ms(r.Overlap.p50, r.Overlap.n), ms(r.Overlap.p95, r.Overlap.n), ms(r.Overlap.p99, r.Overlap.n),
			i(r.Outage.n), ms(r.Outage.p50, r.Outage.n), ms(r.Outage.p95, r.Outage.n), i(r.Lost),
			i(r.UIChanges), i(r.UIHeld), ms(r.UIDelay.p50, r.UIDelay.n), ms(r.UIDelay.p95, r.UIDelay.n), ms(r.UIDelay.p99, r.UIDelay.n),
			f(r.DownKBMin), f(r.DownUIKBMin), f(r.UpKBMin), i(r.Dropped),
			i(r.Server.Minted), i(r.Server.MultiFragment), i(r.UI.Minted), i(r.UI.MultiFragment)}
		if err := c.Write(rec); err != nil {
			return fmt.Errorf("writing a CSV row: %w", err)
		}
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return fmt.Errorf("writing the CSV: %w", err)
	}
	return nil
}

// Reference is the hold and the starve time of the one shared-fit row
// (Dan, 2026-12-11, S14 round 2): shared-fit is a reference now, not a
// design under decision.
var Reference = struct{ Hold, Starve time.Duration }{time.Second, 5 * time.Second}

// Decision says whether a profile's rows decide (lan, lte-driving and
// the calm profiles) or only stress (hotel-wifi, train and hsr as they
// are, whose delay spikes are drawn for each packet: see Calm).
func Decision(profile string) bool {
	return profile == "lan" || strings.HasPrefix(profile, "lte-driving") || strings.HasSuffix(profile, "-calm")
}

// WriteMarkdown writes the decision table, then the stress table.
func WriteMarkdown(w io.Writer, rows []Row, intro string) error {
	p := func(format string, args ...any) { fmt.Fprintf(w, format, args...) }
	p("%s\n", intro)
	table := func(title, note string, keep func(Row) bool) {
		if !slices.ContainsFunc(rows, keep) {
			return
		}
		p("\n## %s\n\n%s\n\n", title, note)
		p("| typist | profile | rate | workload | design | keys | p50 | p95 | p99 | in-flight keys | in-flight p50 | in-flight p95 | in-flight p99 | collisions / big changes | overlap keys | overlap p99 | outage keys | lost | UI delay p50 | UI delay p95 | UI delay p99 | down kB/min | up kB/min | dropped |\n")
		p("|%s\n", strings.Repeat("---|", 24))
		for _, r := range rows {
			if !keep(r) {
				continue
			}
			p("| %s | %s | %s | %s | %s | %d | %s | %s | %s | %d | %s | %s | %s | %d / %d | %d | %s | %d | %d | %s | %s | %s | %.0f | %.0f | %d |\n",
				r.Typist, r.Profile, rateName(r.Rate), r.Workload, r.Design, r.Main.n,
				ms(r.Main.p50, r.Main.n), ms(r.Main.p95, r.Main.n), ms(r.Main.p99, r.Main.n),
				r.InFlight.n, ms(r.InFlight.p50, r.InFlight.n), ms(r.InFlight.p95, r.InFlight.n), ms(r.InFlight.p99, r.InFlight.n),
				r.Collisions, r.BigChanges, r.Overlap.n, ms(r.Overlap.p99, r.Overlap.n),
				r.Outage.n, r.Lost,
				ms(r.UIDelay.p50, r.UIDelay.n), ms(r.UIDelay.p95, r.UIDelay.n), ms(r.UIDelay.p99, r.UIDelay.n),
				r.DownKBMin, r.UpKBMin, r.Dropped)
		}
	}
	legend := fmt.Sprintf("Latencies in ms, pooled over the seeds, outage keys left out. shared-fit is at UIHold %v and UIStarve %v. "+
		"\"in-flight\" is the keys whose echo the server made between the first send of a UI change of more than one fragment and its ack; "+
		"\"collisions\" is the large changes with at least one such key; \"overlap\" counts from the making of the change, so also while it waits. "+
		"UI delay is from a surface change at the server until the client holds it or a later change.", Reference.Hold, Reference.Starve)
	table("Decision rows: lan, lte-driving and the calm profiles", legend, func(r Row) bool { return Decision(r.Profile) })
	table("Stress rows: hotel-wifi, train and hsr as they are", "As above. netsim draws a delay spike for each packet on these links, so a design that sends more packets meets more spikes (see Calm in sim/run.go).",
		func(r Row) bool { return !Decision(r.Profile) })
	return nil
}
