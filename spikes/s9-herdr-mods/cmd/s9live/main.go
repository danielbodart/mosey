// s9live feeds herdr's tabs and agents mods from a real herdr-core (hc),
// carried over a mosey channel stream on a lossy simulated network.
//
// It starts an isolated core (scripts/hc-isolated.sh: its own HC_SESSION,
// HOME and XDG dirs under a scratch dir in /var/tmp, an empty environment,
// no systemd), runs fake agents in it that report OSC 7501 statuses, and
// subscribes to its events through `hc connect` at the far end of the
// path. It writes a screenshot early and one at the end, prints what
// crossed the path, then stops the core and deletes the scratch dir.
//
//	scripts/build.sh ./cmd/s9live /tmp/s9live && /tmp/s9live -loss 0.1
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/live"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/shell"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/shot"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/world"
)

func main() {
	home, _ := os.UserHomeDir()
	defaults := flag.String("defaults", filepath.Join(home, "Projects/herdrdev/herdr-app/defaults"), "herdr-app's defaults folder")
	spike := flag.String("spike", ".", "the spike's folder (scripts/ and .hc/)")
	out := flag.String("o", "live", "PNG name prefix: PREFIX-early.png and PREFIX-end.png")
	loss := flag.Float64("loss", 0.1, "packet loss each way")
	delay := flag.Duration("delay", 60*time.Millisecond, "one-way delay")
	watch := flag.Duration("for", 12*time.Second, "how long to watch the agents change")
	keep := flag.Bool("keep", false, "keep the core and the scratch dir")
	verbose := flag.Bool("v", false, "print every event line")
	flag.Parse()

	spikeDir, _ := filepath.Abs(*spike)
	hcScript := filepath.Join(spikeDir, "scripts/hc-isolated.sh")
	agent := filepath.Join(spikeDir, "scripts/fake-agent.sh")
	scratch, err := os.MkdirTemp("/var/tmp", "s9-hc-")
	if err != nil {
		log.Fatal(err)
	}
	// hc-isolated.sh reads the scratch dir from here; everything else of
	// this environment stays out of the core (env -i).
	os.Setenv("S9_SCRATCH", scratch)
	hc := func(args ...string) (string, error) {
		b, err := exec.Command(hcScript, args...).CombinedOutput()
		return strings.TrimSpace(string(b)), err
	}
	defer func() {
		if *keep {
			fmt.Println("kept the core; scratch:", scratch)
			return
		}
		if o, err := hc("server", "stop"); err != nil {
			fmt.Println("stopping the core:", err, o)
		}
		os.RemoveAll(scratch)
	}()
	if o, err := hc("server", "start"); err != nil {
		log.Fatalf("starting the isolated core: %v: %s", err, o)
	}

	// The session: what world.FakeSpaces names, run as real terminals.
	run := func(tab, parent, name string, argv ...string) string {
		args := []string{"run", "--bg", "--json", "--cwd", scratch}
		if tab != "" {
			args = append(args, "--label", "herdr.space="+tab[:1], "--label", "herdr.tab="+tab)
		}
		if parent != "" {
			args = append(args, "--parent", parent)
		}
		if name != "" {
			args = append(args, "--name", name)
		}
		o, err := hc(append(append(args, "--"), argv...)...)
		if err != nil {
			log.Fatalf("hc run %v: %v: %s", argv, err, o)
		}
		var r struct{ Address string }
		if err := json.Unmarshal([]byte(o[strings.Index(o, "{"):]), &r); err != nil {
			log.Fatalf("hc run said %q", o)
		}
		return r.Address
	}
	fake := func(tab, parent, name, app, title string, steps ...string) string {
		return run(tab, parent, name, append([]string{"sh", agent, app, title}, steps...)...)
	}
	t1 := fake("1.1", "", "", "claude", "✳ Port the flexbox layer", "working:6", "blocked:0")
	t2 := fake("1.2", "", "", "codex", "[ ! ] Run the migration?", "working:2", "blocked:0")
	run("1.3", "", "", "sh", "-c", "exec sleep 100000")
	fake("2.1", "", "", "pi", "Audit the mods", "working:4", "done:0")
	fake("2.2", "", "", "claude", "", "idle:0")
	fake("3.1", "", "", "opencode", "⠋ Bump the mosey pin", "working:0")
	lt := fake("", t1, "layout-tests", "claude", "", "working:0")
	fake("", t1, "svg-icons", "claude", "", "working:3", "done:0")
	fake("", lt, "fuzz", "claude", "", "working:5", "blocked:0")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path, stream, err := live.Carry(ctx, 1, *delay, *loss, []string{hcScript})
	if err != nil {
		log.Fatal(err)
	}
	t0 := time.Now()
	client, err := live.Dial(stream)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("hello over the lossy path in %v\n", time.Since(t0).Round(time.Millisecond))
	snapshot, events, err := client.Subscribe()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("subscribed: %d terminals after %v\n", len(snapshot), time.Since(t0).Round(time.Millisecond))

	w, err := world.New(*defaults)
	if err != nil {
		log.Fatal(err)
	}
	w.FakeSpaces()
	w.SetTerminals(snapshot)
	w.Focus(t2)
	var mu sync.Mutex
	var lags []time.Duration
	n := 0
	go func() {
		for line := range events {
			n++
			if *verbose {
				fmt.Printf("%v event %s", time.Since(t0).Round(time.Millisecond), line)
			}
			w.Apply(line)
			// How late a status change reached the mods: the core stamps
			// it (status_ms) when the word changes.
			var e struct {
				Params struct {
					Type string
					Data struct {
						StatusMS int64 `json:"status_ms"`
					}
				}
			}
			if json.Unmarshal(line, &e) == nil && e.Params.Type == "status" && e.Params.Data.StatusMS > 0 {
				mu.Lock()
				lags = append(lags, time.Since(time.UnixMilli(e.Params.Data.StatusMS)))
				mu.Unlock()
			}
		}
	}()

	s, err := shell.New(w, *defaults, 2)
	if err != nil {
		log.Fatal(err)
	}
	draw := func(name string) {
		s.H.Invalidate()
		s.Frame(1100, 520)
		for _, e := range s.Errs {
			fmt.Println("error:", e)
		}
		if err := shot.PNG(s, 1100, 520, name); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%v: wrote %s (%v)\n", time.Since(t0).Round(time.Millisecond), name, w.Addresses())
	}
	time.Sleep(time.Second)
	draw(*out + "-early.png")
	time.Sleep(*watch)
	draw(*out + "-end.png")

	mu.Lock()
	slices.Sort(lags)
	fmt.Printf("events: %d lines, %d bytes from the core\n", n, client.Bytes)
	if len(lags) > 0 {
		fmt.Printf("status lag (core stamp to the mods): n=%d median %v max %v\n",
			len(lags), lags[len(lags)/2].Round(time.Millisecond), lags[len(lags)-1].Round(time.Millisecond))
	}
	mu.Unlock()
	for name, st := range path.Net.Stats() {
		if st.Sent > 0 {
			fmt.Printf("link %s: sent %d, delivered %d, lost %d, %d bytes\n", name, st.Sent, st.Delivered, st.DroppedLoss, st.Bytes)
		}
	}
	fmt.Println("mod log:", len(s.H.Log), "entries")
}
