package statusmark

import (
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

func rec(id string, s screen.StatusState) screen.StatusRecord {
	return screen.StatusRecord{ID: id, State: s, Progress: screen.NoProgress}
}

func TestNoRecordsAndIdleShowNoMark(t *testing.T) {
	var w Watch
	if m := w.Mark(nil, false); m.Shows() {
		t.Errorf("no records: %+v", m)
	}
	if m := w.Mark([]screen.StatusRecord{rec("", screen.StatusIdle)}, false); m.Shows() || m.Label() != "" {
		t.Errorf("idle: %+v", m)
	}
}

func TestTheAppStaysWhileIdle(t *testing.T) {
	r := rec("", screen.StatusIdle)
	r.App = "claude"
	var w Watch
	if m := w.Mark([]screen.StatusRecord{r}, false); m.Shows() || m.App != "claude" {
		t.Errorf("%+v", m)
	}
}

func TestTheAppStaysAfterADoneIsSeen(t *testing.T) {
	for _, s := range []screen.StatusState{screen.StatusDone, screen.StatusError} {
		r := rec("", s)
		r.App = "claude"
		var w Watch
		w.Mark([]screen.StatusRecord{r}, true)
		if m := w.Mark([]screen.StatusRecord{r}, false); m.Shows() || m.App != "claude" {
			t.Errorf("%v seen: %+v", s, m)
		}
	}
}

func TestASeenDoneGivesItsAppToARecordWithNone(t *testing.T) {
	done := rec("a", screen.StatusDone)
	done.App = "claude"
	rs := []screen.StatusRecord{done, rec("b", screen.StatusWorking)}
	var w Watch
	if m := w.Mark(rs, true); m.State != screen.StatusWorking || m.App != "claude" {
		t.Errorf("%+v", m)
	}
}

func TestTheAppGoesWithTheLastRecord(t *testing.T) {
	r := rec("", screen.StatusWorking)
	r.App = "cargo"
	var w Watch
	w.Mark([]screen.StatusRecord{r}, false)
	if m := w.Mark(nil, false); m != (Mark{}) {
		t.Errorf("%+v", m)
	}
}

func TestTheBarShowsTheRecordThatListShows(t *testing.T) {
	// blocked is more urgent than working, whatever the order.
	rs := []screen.StatusRecord{rec("a", screen.StatusBlocked), rec("", screen.StatusWorking)}
	rs[0].Kind, rs[0].App = screen.StatusQuestion, "claude"
	var w Watch
	m := w.Mark(rs, false)
	if m.State != screen.StatusBlocked || m.Kind != screen.StatusQuestion || m.App != "claude" {
		t.Fatalf("%+v", m)
	}
	if m.Label() != "Waiting for an answer" {
		t.Errorf("label %q", m.Label())
	}
}

func TestAChildTakesItsAncestorsApp(t *testing.T) {
	root := rec("a", screen.StatusIdle)
	root.App = "cargo"
	var w Watch
	if m := w.Mark([]screen.StatusRecord{root, rec("a/b", screen.StatusWorking)}, false); m.App != "cargo" {
		t.Errorf("app %q", m.App)
	}
}

func TestWorkingSpinsUntilItSaysHowFar(t *testing.T) {
	var w Watch
	r := rec("", screen.StatusWorking)
	m := w.Mark([]screen.StatusRecord{r}, false)
	if !m.Spins() || m.HasProgress() {
		t.Errorf("no progress: %+v", m)
	}
	r.Progress = 40
	m = w.Mark([]screen.StatusRecord{r}, false)
	if m.Spins() || !m.HasProgress() || m.Progress != 40 {
		t.Errorf("40%%: %+v", m)
	}
}

func TestBlockedShowsItsMarkWithOrWithoutProgress(t *testing.T) {
	var w Watch
	r := rec("", screen.StatusBlocked)
	r.Progress = 70
	m := w.Mark([]screen.StatusRecord{r}, false)
	if m.Spins() || m.HasProgress() || m.Progress != 70 || m.Label() != "Waiting" {
		t.Errorf("%+v", m)
	}
}

func TestEachKindHasItsOwnWords(t *testing.T) {
	for k, want := range map[screen.StatusKind]string{
		screen.StatusNoKind:     "Waiting",
		screen.StatusPermission: "Waiting for permission",
		screen.StatusQuestion:   "Waiting for an answer",
		screen.StatusAuth:       "Waiting for authentication",
	} {
		if got := (Mark{State: screen.StatusBlocked, Kind: k}).Label(); got != want {
			t.Errorf("kind %v: %q, not %q", k, got, want)
		}
	}
}

func TestDoneShowsUntilTheWindowHasTheFocus(t *testing.T) {
	var w Watch
	rs := []screen.StatusRecord{rec("", screen.StatusDone)}
	if m := w.Mark(rs, false); m.State != screen.StatusDone {
		t.Fatalf("before the focus: %+v", m)
	}
	if m := w.Mark(rs, true); m.Shows() {
		t.Fatalf("with the focus: %+v", m)
	}
	if m := w.Mark(rs, false); m.Shows() {
		t.Errorf("after the focus went again: %+v", m)
	}
}

func TestDoneThatComesWithTheFocusIsSeenAtOnce(t *testing.T) {
	var w Watch
	if m := w.Mark([]screen.StatusRecord{rec("", screen.StatusError)}, true); m.Shows() {
		t.Errorf("%+v", m)
	}
}

func TestASeenDoneLetsTheNextRecordShow(t *testing.T) {
	var w Watch
	rs := []screen.StatusRecord{rec("", screen.StatusWorking), rec("a", screen.StatusDone)}
	if m := w.Mark(rs, false); m.State != screen.StatusDone {
		t.Fatalf("%+v", m)
	}
	if m := w.Mark(rs, true); m.State != screen.StatusWorking {
		t.Errorf("after the focus: %+v", m)
	}
}

func TestANewDoneReportShowsAgain(t *testing.T) {
	var w Watch
	r := rec("", screen.StatusDone)
	w.Mark([]screen.StatusRecord{r}, true)
	r.App = "make"
	if m := w.Mark([]screen.StatusRecord{r}, false); m.State != screen.StatusDone {
		t.Errorf("%+v", m)
	}
}

func TestWatchForgetsRecordsThatGo(t *testing.T) {
	var w Watch
	r := rec("", screen.StatusDone)
	w.Mark([]screen.StatusRecord{r}, true)
	w.Mark(nil, false)
	if len(w.seen) != 0 {
		t.Fatalf("seen %v", w.seen)
	}
	// The same report after a clear is a new event.
	if m := w.Mark([]screen.StatusRecord{r}, false); m.State != screen.StatusDone {
		t.Errorf("%+v", m)
	}
}

func TestBlockedDoesNotGoWithTheFocus(t *testing.T) {
	var w Watch
	rs := []screen.StatusRecord{rec("", screen.StatusBlocked)}
	w.Mark(rs, true)
	if m := w.Mark(rs, true); m.State != screen.StatusBlocked {
		t.Errorf("%+v", m)
	}
}

func TestAppKeepsOnlyItsGrammarAndIsCut(t *testing.T) {
	for in, want := range map[string]string{
		"cargo":                   "cargo",
		"a<b>&c\x1b[31m‮":         "abc31m",
		"":                        "",
		strings.Repeat("x", 16):   strings.Repeat("x", 16),
		strings.Repeat("y", 17):   strings.Repeat("y", 15) + "…",
		"claude-code_1.0+beta.2a": "claude-code_1.0…",
	} {
		if got := App(in); got != want {
			t.Errorf("App(%q) = %q, not %q", in, got, want)
		}
	}
}

func TestIsAppTakesOnlyWhatAppGives(t *testing.T) {
	for s, want := range map[string]bool{
		"":                             true,
		"cargo":                        true,
		App(strings.Repeat("y", 40)):   true,
		strings.Repeat("y", 16):        true,
		strings.Repeat("y", 17):        false,
		"cargo…":                       false,
		"a b":                          false,
		"a · b":                        false,
		strings.Repeat("y", 14) + "…":  false,
		strings.Repeat("y", 15) + "…x": false,
	} {
		if got := IsApp(s); got != want {
			t.Errorf("IsApp(%q) = %v", s, got)
		}
	}
}

func TestTheSpinnerStepsTwelveTimesASecond(t *testing.T) {
	base := time.Unix(1_000_000, 0)
	s0, next := Spin(base, SpinSteps, SpinTurn)
	if d := next.Sub(base); s0 != 0 || d < SpinTurn/SpinSteps || d > SpinTurn/SpinSteps+time.Nanosecond {
		t.Fatalf("step %d next %v", s0, next.Sub(base))
	}
	s, n2 := Spin(next, SpinSteps, SpinTurn)
	if s != 1 || !n2.After(next) {
		t.Errorf("step %d", s)
	}
	if s, _ := Spin(base.Add(SpinTurn-time.Nanosecond), SpinSteps, SpinTurn); s != SpinSteps-1 {
		t.Errorf("last step %d", s)
	}
	if s, _ := Spin(base.Add(SpinTurn), SpinSteps, SpinTurn); s != 0 {
		t.Errorf("a turn later %d", s)
	}
}
