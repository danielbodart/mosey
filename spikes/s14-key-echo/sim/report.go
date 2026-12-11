package sim

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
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
	Seeds     int
	Keys      []Key
	UIDelay   []time.Duration
	UIChanges int
	UIHeld    int
	Down, Up  int
	DownUI    int
	Dropped   int
	Span      time.Duration
	Big       int
	Starved   int
	Server    ssp.Counts
	UI        ssp.Counts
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
	p.Big += r.Big
	p.Starved += r.Starved
	p.Server.Minted += r.Server.Minted
	p.Server.MultiFragment += r.Server.MultiFragment
	p.Server.FitIdle += r.Server.FitIdle
	p.Server.FitPartial += r.Server.FitPartial
	p.UI.Minted += r.UI.Minted
	p.UI.MultiFragment += r.UI.MultiFragment
}

// Row is a pool's numbers, as the tables print them.
type Row struct {
	Cell
	Seeds                          int
	Main, Overlap, Outage, UIDelay summary
	Lost                           int
	UIChanges, UIHeld              int
	// DownKBMin and UpKBMin are kB a minute of typing each way.
	DownKBMin, UpKBMin, DownUIKBMin float64
	Dropped, Big, Starved           int
	Server, UI                      ssp.Counts
}

// Row summarises the pool. Main is the keys outside outages; Overlap the
// keys outside outages whose echo overlapped a large UI change; Outage
// the keys in outages (S5 FINDINGS §3).
func (p *Pool) Row() Row {
	r := Row{Cell: p.Cell, Seeds: p.Seeds, UIChanges: p.UIChanges, UIHeld: p.UIHeld,
		Dropped: p.Dropped, Big: p.Big, Starved: p.Starved, Server: p.Server, UI: p.UI}
	r.Main = summarise(p.Keys, func(k Key) bool { return !k.Outage })
	r.Overlap = summarise(p.Keys, func(k Key) bool { return !k.Outage && k.Overlap })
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

// SortRows orders rows by typist, profile, rate, workload, design, hold
// and starve.
func SortRows(rows []Row, profiles []string) {
	order := map[string]int{}
	for i, p := range profiles {
		order[p] = i
	}
	designs := map[Design]int{Terminal: 0, SharedNoFit: 1, SharedFit: 2, Separate: 3}
	workloads := map[Workload]int{}
	for i, w := range Workloads {
		workloads[w] = i
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(a.Typist, b.Typist),
			cmp.Compare(order[a.Profile], order[b.Profile]),
			cmp.Compare(a.Rate, b.Rate),
			cmp.Compare(workloads[a.Workload], workloads[b.Workload]),
			cmp.Compare(designs[a.Design], designs[b.Design]),
			cmp.Compare(a.Hold, b.Hold),
			cmp.Compare(a.Starve, b.Starve),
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
	return fmt.Sprintf("%g Mbit/s", float64(r)/1e6)
}

func knob(d time.Duration, design Design) string {
	if design != SharedFit {
		return "-"
	}
	return d.String()
}

// WriteCSV writes every row with every number.
func WriteCSV(w io.Writer, rows []Row) error {
	c := csv.NewWriter(w)
	head := []string{"typist", "profile", "rate_bps", "design", "hold_ms", "starve_ms", "workload", "seeds",
		"keys", "p50_ms", "p95_ms", "p99_ms", "max_ms",
		"overlap_keys", "overlap_p50_ms", "overlap_p95_ms", "overlap_p99_ms",
		"outage_keys", "outage_p50_ms", "outage_p95_ms", "lost",
		"ui_changes", "ui_held", "ui_delay_p50_ms", "ui_delay_p95_ms", "ui_delay_p99_ms",
		"down_kB_min", "down_ui_kB_min", "up_kB_min", "queue_dropped",
		"minted", "multi_fragment", "fit_idle", "fit_partial", "big", "starved", "ui_minted", "ui_multi_fragment"}
	if err := c.Write(head); err != nil {
		return fmt.Errorf("writing the CSV header: %w", err)
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	i := strconv.Itoa
	for _, r := range rows {
		rec := []string{r.Typist, r.Profile, i(r.Rate), string(r.Design), i(int(r.Hold.Milliseconds())), i(int(r.Starve.Milliseconds())), string(r.Workload), i(r.Seeds),
			i(r.Main.n), ms(r.Main.p50, r.Main.n), ms(r.Main.p95, r.Main.n), ms(r.Main.p99, r.Main.n), ms(r.Main.max, r.Main.n),
			i(r.Overlap.n), ms(r.Overlap.p50, r.Overlap.n), ms(r.Overlap.p95, r.Overlap.n), ms(r.Overlap.p99, r.Overlap.n),
			i(r.Outage.n), ms(r.Outage.p50, r.Outage.n), ms(r.Outage.p95, r.Outage.n), i(r.Lost),
			i(r.UIChanges), i(r.UIHeld), ms(r.UIDelay.p50, r.UIDelay.n), ms(r.UIDelay.p95, r.UIDelay.n), ms(r.UIDelay.p99, r.UIDelay.n),
			f(r.DownKBMin), f(r.DownUIKBMin), f(r.UpKBMin), i(r.Dropped),
			i(r.Server.Minted), i(r.Server.MultiFragment), i(r.Server.FitIdle), i(r.Server.FitPartial), i(r.Big), i(r.Starved), i(r.UI.Minted), i(r.UI.MultiFragment)}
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

// Reference is the hold and the starve time of shared-fit in the main
// table [D]: a middle value of each sweep, for the comparison of the
// designs. It is not a recommendation: the sweep tables are.
var Reference = struct{ Hold, Starve time.Duration }{500 * time.Millisecond, 5 * time.Second}

// WriteMarkdown writes the tables: the designs side by side at the
// reference values, then the UIHold and the UIStarve sweeps.
func WriteMarkdown(w io.Writer, rows []Row, intro string) error {
	p := func(format string, args ...any) { fmt.Fprintf(w, format, args...) }
	p("%s\n", intro)

	p("## Key echo by design\n\n")
	p("shared-fit at UIHold %v, UIStarve %v. Latencies in ms, pooled over the seeds; ", Reference.Hold, Reference.Starve)
	p("\"overlap\" is the keys whose echo the server made while a UI change of more than room.Fragment bytes was not acked; ")
	p("\"outage\" is the keys typed in an outage or whose echo spans one, left out of the other columns. ")
	p("UI delay is from a surface change at the server until the client holds it or a later change.\n\n")
	head := "| typist | profile | rate | workload | design | keys | p50 | p95 | p99 | overlap keys | overlap p50 | overlap p95 | overlap p99 | outage keys | outage p50 | lost | UI held | UI delay p50 | UI delay p95 | UI delay p99 | down kB/min | up kB/min | dropped |\n"
	p("%s", head)
	p("|%s\n", repeat("---|", 23))
	for _, r := range rows {
		if r.Design == SharedFit && (r.Hold != Reference.Hold || r.Starve != Reference.Starve) {
			continue
		}
		p("| %s | %s | %s | %s | %s | %d | %s | %s | %s | %d | %s | %s | %s | %d | %s | %d | %d/%d | %s | %s | %s | %.0f | %.0f | %d |\n",
			r.Typist, r.Profile, rateName(r.Rate), r.Workload, r.Design, r.Main.n,
			ms(r.Main.p50, r.Main.n), ms(r.Main.p95, r.Main.n), ms(r.Main.p99, r.Main.n),
			r.Overlap.n, ms(r.Overlap.p50, r.Overlap.n), ms(r.Overlap.p95, r.Overlap.n), ms(r.Overlap.p99, r.Overlap.n),
			r.Outage.n, ms(r.Outage.p50, r.Outage.n), r.Lost,
			r.UIHeld, r.UIChanges, ms(r.UIDelay.p50, r.UIDelay.n), ms(r.UIDelay.p95, r.UIDelay.n), ms(r.UIDelay.p99, r.UIDelay.n),
			r.DownKBMin, r.UpKBMin, r.Dropped)
	}

	sweep := func(title, note string, keep func(Row) bool) {
		p("\n## %s\n\n%s\n\n", title, note)
		p("| typist | profile | rate | workload | UIHold | UIStarve | keys | p50 | p95 | p99 | overlap keys | overlap p95 | overlap p99 | UI delay p50 | UI delay p95 | UI delay p99 | big | starved |\n")
		p("|%s\n", repeat("---|", 18))
		for _, r := range rows {
			if r.Design != SharedFit || !keep(r) {
				continue
			}
			p("| %s | %s | %s | %s | %v | %v | %d | %s | %s | %s | %d | %s | %s | %s | %s | %s | %d | %d |\n",
				r.Typist, r.Profile, rateName(r.Rate), r.Workload, r.Hold, r.Starve, r.Main.n,
				ms(r.Main.p50, r.Main.n), ms(r.Main.p95, r.Main.n), ms(r.Main.p99, r.Main.n),
				r.Overlap.n, ms(r.Overlap.p95, r.Overlap.n), ms(r.Overlap.p99, r.Overlap.n),
				ms(r.UIDelay.p50, r.UIDelay.n), ms(r.UIDelay.p95, r.UIDelay.n), ms(r.UIDelay.p99, r.UIDelay.n), r.Big, r.Starved)
		}
	}
	sweep("UIHold sweep (shared-fit)", fmt.Sprintf("UIStarve %v. \"big\" is the UI changes of more than one fragment that the fit let go.", Reference.Starve),
		func(r Row) bool { return r.Starve == Reference.Starve && r.Workload != Flood })
	sweep("UIStarve sweep (shared-fit)", fmt.Sprintf("UIHold %v. \"starved\" is the changes that went by rule 5 of ui.md §3.5.", Reference.Hold),
		func(r Row) bool {
			return r.Hold == Reference.Hold && (r.Workload == Large || r.Workload == Hostile || r.Workload == Flood)
		})
	return nil
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}
