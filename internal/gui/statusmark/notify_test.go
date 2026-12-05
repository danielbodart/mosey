package statusmark

import (
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

func markOf(t *testing.T, rs ...screen.StatusRecord) Mark {
	t.Helper()
	var w Watch
	return w.Mark(rs, false)
}

var t0 = time.Unix(2_000_000, 0)

func TestAWindowWithTheFocusNeverNotifies(t *testing.T) {
	var n Notifier
	m := markOf(t, rec("", screen.StatusBlocked))
	if a := n.Update(t0, m, true, "frisket"); a.Send != nil {
		t.Fatalf("%+v", a)
	}
	// The user saw it, so losing the focus later tells nothing.
	if a := n.Update(t0.Add(time.Minute), m, false, "frisket"); a.Send != nil {
		t.Errorf("after the focus went: %+v", a)
	}
}

func TestBlockedWithoutTheFocusNotifiesOnce(t *testing.T) {
	var n Notifier
	r := rec("", screen.StatusBlocked)
	r.Kind, r.App = screen.StatusPermission, "claude"
	m := markOf(t, r)
	a := n.Update(t0, m, false, "frisket")
	if a.Send == nil || a.Send.Summary != "Waiting for permission" || a.Send.Body != "claude · frisket" || a.Send.State != screen.StatusBlocked {
		t.Fatalf("%+v", a.Send)
	}
	if a := n.Update(t0.Add(time.Hour), m, false, "frisket"); a.Send != nil {
		t.Errorf("the same record again: %+v", a.Send)
	}
}

func TestWorkingAndIdleNeverNotify(t *testing.T) {
	var n Notifier
	for _, s := range []screen.StatusState{screen.StatusWorking, screen.StatusIdle} {
		if a := n.Update(t0, markOf(t, rec("", s)), false, "h"); a.Send != nil || !a.Wake.IsZero() {
			t.Errorf("%v: %+v", s, a)
		}
	}
}

func TestDoneAndErrorNotifyToo(t *testing.T) {
	var n Notifier
	if a := n.Update(t0, markOf(t, rec("", screen.StatusDone)), false, ""); a.Send == nil || a.Send.Summary != "Done" || a.Send.Body != "" {
		t.Fatalf("done: %+v", a.Send)
	}
	a := n.Update(t0.Add(RateLimit), markOf(t, rec("", screen.StatusError)), false, "")
	if a.Send == nil || a.Send.Summary != "Failed" {
		t.Errorf("error: %+v", a.Send)
	}
}

func TestANoteWithinTheRateLimitWaitsAndGoesIfStillTrue(t *testing.T) {
	var n Notifier
	n.Update(t0, markOf(t, rec("", screen.StatusDone)), false, "")
	blocked := markOf(t, rec("", screen.StatusBlocked))
	a := n.Update(t0.Add(time.Second), blocked, false, "")
	if a.Send != nil || !a.Wake.Equal(t0.Add(RateLimit)) {
		t.Fatalf("within the limit: %+v", a)
	}
	if a := n.Update(a.Wake, blocked, false, ""); a.Send == nil || a.Send.Summary != "Waiting" {
		t.Errorf("at the wake: %+v", a)
	}
}

func TestAWaitingNoteThatIsNoLongerTrueDoesNotGo(t *testing.T) {
	var n Notifier
	n.Update(t0, markOf(t, rec("", screen.StatusDone)), false, "")
	n.Update(t0.Add(time.Second), markOf(t, rec("", screen.StatusBlocked)), false, "")
	// The program works again before the limit ends.
	if a := n.Update(t0.Add(RateLimit), markOf(t, rec("", screen.StatusWorking)), false, ""); a.Send != nil {
		t.Errorf("%+v", a)
	}
}

func TestTheFocusClosesTheOpenNote(t *testing.T) {
	var n Notifier
	m := markOf(t, rec("", screen.StatusBlocked))
	n.Update(t0, m, false, "")
	if a := n.Update(t0.Add(time.Second), m, true, ""); !a.Close {
		t.Fatalf("%+v", a)
	}
	if a := n.Update(t0.Add(2*time.Second), m, true, ""); a.Close {
		t.Errorf("closed twice: %+v", a)
	}
}

func TestTheBodyIsPlainTextAndBounded(t *testing.T) {
	n := NoteFor(Mark{State: screen.StatusDone, App: "x"}, "<b>a&b</b>"+strings.Repeat("é", 200))
	if strings.ContainsAny(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(n.Body, "&amp;", ""), "&lt;", ""), "&gt;", ""), "<>&") {
		t.Errorf("markup left: %q", n.Body)
	}
	if !strings.HasPrefix(n.Body, "x · &lt;b&gt;a&amp;b&lt;/b&gt;") || !strings.HasSuffix(n.Body, "…") {
		t.Errorf("%q", n.Body)
	}
}
