package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/ui"
	"github.com/danielbodart/mosey/spikes/s9-herdr-mods/world"
)

func defaults(t *testing.T) string {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, "Projects/herdrdev/herdr-app/defaults")
	if _, err := os.Stat(d); err != nil {
		t.Skip("herdr-app's defaults are not here")
	}
	return d
}

func fakeShell(t *testing.T) *Shell {
	d := defaults(t)
	w, err := world.New(d)
	if err != nil {
		t.Fatal(err)
	}
	w.Fake(time.Now())
	s, err := New(w, d, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.Frame(1100, 520)
	for _, e := range s.Errs {
		t.Error(e)
	}
	return s
}

func texts(n *ui.Node) string {
	var b strings.Builder
	n.Walk(func(m *ui.Node) {
		if m.Kind == ui.Text {
			b.WriteString(m.Text + "|")
		}
	})
	return b.String()
}

// The shipped mods, unchanged, run in goja with no method or export the
// spike lacks.
func TestTabsAndAgentsRunWithNothingMissing(t *testing.T) {
	s := fakeShell(t)
	if len(s.H.Missing) > 0 || len(s.H.HerdrMissing) > 0 {
		t.Errorf("missing: %v %v", s.H.Missing, s.H.HerdrMissing)
	}
}

// The agents mod groups by priority and shows a blocked agent's tab name;
// the tabs mod shows an agent's live title with its status glyph cut off
// by the mod's Unicode-property regex.
func TestTheModsShowWhatTheirSourceSays(t *testing.T) {
	s := fakeShell(t)
	got := texts(s.Root)
	for _, want := range []string{"Agents|", "Needs you|", "Done|", "Working|", "Idle|", "fix login|", "Port the flexbox layer|", "layout-tests|"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if strings.Contains(got, "✳") {
		t.Errorf("the status glyph was not cut from the title: %s", got)
	}
}

// A click on a tab reaches the mod's handler, which runs tab.select, and
// the next frame shows that tab active.
func TestAClickOnATabSelectsIt(t *testing.T) {
	s := fakeShell(t)
	tab := s.Root.Find("tab-1.3")
	if tab == nil {
		t.Fatal("no tab-1.3")
	}
	path := ui.HitTest(s.Root, tab.X+tab.W/2, tab.Y+tab.H/2)
	s.H.Dispatch(path, "down:left", map[string]any{"click_count": 1})
	s.H.Dispatch(path, "up:left", map[string]any{})
	s.Frame(1100, 520)
	for _, sp := range s.W.Snapshot("spaces").([]map[string]any) {
		for _, tb := range sp["tabs"].([]map[string]any) {
			if tb["id"] == "1.3" && tb["active"] != true {
				t.Errorf("tab 1.3 is not active after a click; log %v", s.H.Log)
			}
		}
	}
}
