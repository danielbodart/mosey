package render_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
)

var statusSeq = regexp.MustCompile("\x1b\\]7501;[^\x1b]*\x1b\\\\")

// statusWritten is the OSC 7501 sequences written since the last call.
func statusWritten(out *bytes.Buffer) string {
	s := strings.Join(statusSeq.FindAllString(out.String(), -1), "")
	out.Reset()
	return s
}

func osc7501(body string) string { return "\x1b]7501;" + body + "\x1b\\" }

func statusFrame(recs ...screen.StatusRecord) *screen.Grid {
	g := screen.NewGrid(10, 3)
	g.Status = recs
	return g
}

var (
	rootWorking = screen.StatusRecord{State: screen.StatusWorking, Progress: 42, App: "cargo", Title: "Build"}
	build       = screen.StatusRecord{ID: "build", State: screen.StatusBlocked, Kind: screen.StatusQuestion, Progress: screen.NoProgress, Msg: "May I?"}
	buildTest   = screen.StatusRecord{ID: "build/test", State: screen.StatusError, Progress: screen.NoProgress}
	other       = screen.StatusRecord{ID: "other", State: screen.StatusIdle, Progress: screen.NoProgress}
)

// A terminal that did not answer the probe gets no program status at
// all, on any frame or on Leave (screen.md §8.4 item 7a).
func TestATerminalThatDidNotAnswerTheProbeGetsNoStatus(t *testing.T) {
	var out bytes.Buffer
	caps := allCaps
	caps.ProgramStatus = false
	r := render.New(&out, caps)
	r.Resize(10, 3)
	_ = r.Enter()
	_ = r.Render(statusFrame(rootWorking, build))
	_ = r.Render(statusFrame(build))
	_ = r.Leave()
	if bytes.Contains(out.Bytes(), []byte("7501")) {
		t.Fatalf("wrote %q", out.String())
	}
}

// The first frame writes every record, each pair only when set and the
// texts in base64; a frame that changes one writes only that one; and
// Leave clears what was written (screen.md §8.4 item 7a, §8.6 item 12).
func TestStatusIsWrittenOnceThenOnlyWhatChangedAndClearedOnLeave(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	_ = r.Render(statusFrame(build, rootWorking))
	want := osc7501("state=blocked:id=build:kind=question:msg=TWF5IEk/") +
		osc7501("state=working:progress=42:app=cargo:title=QnVpbGQ=")
	if s := statusWritten(&out); s != want {
		t.Fatalf("first frame %q, want %q", s, want)
	}
	g := statusFrame(build, rootWorking)
	g.Title = "x"
	_ = r.Render(g)
	if s := statusWritten(&out); s != "" {
		t.Fatalf("an unchanged status was written again: %q", s)
	}
	done := screen.StatusRecord{State: screen.StatusDone, Progress: screen.NoProgress, App: "cargo"}
	_ = r.Render(statusFrame(build, done))
	if s, want := statusWritten(&out), osc7501("state=done:app=cargo"); s != want {
		t.Fatalf("a change wrote %q, want %q", s, want)
	}
	_ = r.Leave()
	if s, want := statusWritten(&out), osc7501("state=clear"); s != want {
		t.Fatalf("Leave with the root record wrote %q, want %q", s, want)
	}
	// A new Enter writes them again on its first frame: status is state.
	_ = r.Enter()
	_ = r.Render(statusFrame(build))
	if s, want := statusWritten(&out), osc7501("state=blocked:id=build:kind=question:msg=TWF5IEk/"); s != want {
		t.Fatalf("after a reattach %q", s)
	}
}

// A record that goes is cleared, and a clear also removes the records
// below it in the terminal, so those are written again (screen.md §8.4
// item 7a). Leave clears only the records with no ancestor written.
func TestAClearedParentsChildrenAreWrittenAgain(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	_ = r.Render(statusFrame(other, build, buildTest))
	statusWritten(&out)
	_ = r.Render(statusFrame(other, buildTest))
	if s, want := statusWritten(&out), osc7501("state=clear:id=build")+osc7501("state=error:id=build/test"); s != want {
		t.Fatalf("parent gone: %q, want %q", s, want)
	}
	_ = r.Render(statusFrame(other, buildTest, build))
	statusWritten(&out)
	_ = r.Leave()
	if s, want := statusWritten(&out), osc7501("state=clear:id=other")+osc7501("state=clear:id=build"); s != want {
		t.Fatalf("Leave: %q, want %q", s, want)
	}
}

// A record that fails its rule, which only client code could build, is
// never written (screen.md §8.4, defence in depth).
func TestAnInvalidStatusRecordIsNeverWritten(t *testing.T) {
	var out bytes.Buffer
	r := render.New(&out, allCaps)
	r.Resize(10, 3)
	_ = r.Enter()
	bad := screen.StatusRecord{ID: "a b", State: screen.StatusDone, Progress: screen.NoProgress}
	worse := screen.StatusRecord{ID: "x", State: screen.StatusDone, Progress: screen.NoProgress, Title: "\x1b]0;pwned\a"}
	_ = r.Render(statusFrame(bad, worse, other))
	if s, want := statusWritten(&out), osc7501("state=idle:id=other"); s != want {
		t.Fatalf("wrote %q, want %q", s, want)
	}
	if bytes.Contains(out.Bytes(), []byte("pwned")) {
		t.Fatal("an invalid title reached the terminal")
	}
}
