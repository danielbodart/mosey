package emu_test

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/screen"
)

// report is an OSC 7501 report with body pairs, ended with ST.
func report(pairs string) string { return "\x1b]7501;" + pairs + "\x1b\\" }

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func statusAfter(t *testing.T, writes ...string) []screen.StatusRecord {
	t.Helper()
	e := newEmu(t, 80, 24)
	for _, w := range writes {
		e.Write([]byte(w))
	}
	return snapshot(t, e).Status
}

func ids(rs []screen.StatusRecord) string {
	var s []string
	for _, r := range rs {
		s = append(s, r.ID+"="+r.State.String())
	}
	return strings.Join(s, " ")
}

// A program's report becomes a record with every field it set, through the
// allow-list (screen.md §4.11).
func TestAProgramsReportBecomesAStatusRecord(t *testing.T) {
	got := statusAfter(t, report("state=blocked:id=build:kind=permission:progress=40:app=claude-code:title="+b64("Edit main.go")+":msg="+b64("May I?")))
	want := screen.StatusRecord{
		ID: "build", State: screen.StatusBlocked, Kind: screen.StatusPermission, Progress: 40,
		App: "claude-code", Title: "Edit main.go", Msg: "May I?",
	}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("status %+v, want %+v", got, want)
	}
	// With BEL, with no progress (not known), and the root record.
	got = statusAfter(t, "\x1b]7501;state=working:app=cargo\a")
	if len(got) != 1 || got[0] != (screen.StatusRecord{State: screen.StatusWorking, Progress: screen.NoProgress, App: "cargo"}) {
		t.Fatalf("root record %+v", got)
	}
}

// A report replaces its record whole and moves it last; a clear removes
// the record and every record below it; a clear with no id and RIS
// remove all (screen.md §4.11).
func TestAReportReplacesAndAClearRemovesTheSubtree(t *testing.T) {
	a := report("state=working:id=a:app=x")
	ab := report("state=working:id=a/b")
	abc := report("state=error:id=a/b/c")
	ax := report("state=done:id=ax")
	root := report("state=idle")
	if got := ids(statusAfter(t, a, ab, root, report("state=done:id=a"))); got != "a/b=working =idle a=done" {
		t.Errorf("replaced: %s", got)
	}
	if got := statusAfter(t, a, report("state=done:id=a")); got[0].App != "" {
		t.Errorf("a report kept the app of the record it replaced: %+v", got)
	}
	if got := ids(statusAfter(t, a, ab, abc, ax, root, report("state=clear:id=a/b"))); got != "a=working ax=done =idle" {
		t.Errorf("clear a/b: %s", got)
	}
	if got := ids(statusAfter(t, a, ab, abc, ax, root, report("state=clear:id=a"))); got != "ax=done =idle" {
		t.Errorf("clear a: %s", got)
	}
	if got := statusAfter(t, a, ab, root, report("state=clear")); len(got) != 0 {
		t.Errorf("clear all left %s", ids(got))
	}
	if got := statusAfter(t, a, ab, root, "\x1bc"); len(got) != 0 {
		t.Errorf("RIS left %s", ids(got))
	}
	// A soft reset (DECSTR) does not.
	if got := ids(statusAfter(t, a, "\x1b[!p")); got != "a=working" {
		t.Errorf("DECSTR: %s", got)
	}
	// Nor does the alternate screen: records belong to the terminal.
	if got := ids(statusAfter(t, a, "\x1b[?1049h", ab, "\x1b[?1049l")); got != "a=working a/b=working" {
		t.Errorf("alternate screen: %s", got)
	}
}

// A shell's prompt mark ends working, blocked and idle records and keeps
// done and error, which the user's terminal decides when to hide
// (screen.md §4.11).
func TestAPromptMarkEndsOnlyTheTransientRecords(t *testing.T) {
	got := ids(statusAfter(t,
		report("state=working:id=w"), report("state=blocked:id=b"), report("state=idle:id=i"),
		report("state=done:id=d"), report("state=error:id=e"),
		"\x1b]133;A\x1b\\$ "))
	if got != "d=done e=error" {
		t.Fatalf("after the prompt: %s", got)
	}
}

// A forged or oversized report changes nothing: tuios' parser discards it
// whole, and emu keeps the records it had (screen.md §4.11).
func TestAForgedOrOversizedReportChangesNoRecord(t *testing.T) {
	keep := report("state=working:id=keep:app=make")
	for name, bad := range map[string]string{
		"a control character in the title": report("state=done:title=" + b64("a\x1b[2Jb")),
		"a C1 in the message":              report("state=done:msg=" + b64("a\u009d0;x\u009cb")),
		"a title over 192 bytes":           report("state=done:title=" + b64(strings.Repeat("t", 193))),
		"a message over 2048 bytes":        report("state=done:msg=" + b64(strings.Repeat("m", 2049))),
		"bad base64":                       report("state=done:title=A==="),
		"an id outside the grammar":        report("state=done:id=a b"),
		"an id nine deep":                  report("state=done:id=a/b/c/d/e/f/g/h/i"),
		"no state":                         report("id=keep:app=evil"),
		"an unknown state":                 report("state=evil:id=keep"),
		"a sequence over 4096 bytes":       report("state=done:id=keep:pad=" + strings.Repeat("x", 4100)),
		"not UTF-8":                        report("state=done:title=" + b64("a\xffb")),
	} {
		got := statusAfter(t, keep, bad)
		if len(got) != 1 || got[0] != (screen.StatusRecord{ID: "keep", State: screen.StatusWorking, Progress: screen.NoProgress, App: "make"}) {
			t.Errorf("%s: status %+v", name, got)
		}
	}
}

// Bidi controls, which the protocol does not refuse, are dropped from the
// texts, as from a title (screen.md §4.1, §4.11); an app outside its
// grammar and a kind on a record that is not blocked are not carried.
func TestStatusTextsLoseBidiControls(t *testing.T) {
	got := statusAfter(t, report("state=done:app=a/b:kind=auth:title="+b64("a‮b‏c")+":msg="+b64("⁦x⁩")))
	if len(got) != 1 || got[0] != (screen.StatusRecord{State: screen.StatusDone, Progress: screen.NoProgress, Title: "abc", Msg: "x"}) {
		t.Fatalf("status %+v", got)
	}
}

// The 65th record evicts the one updated least recently; so does a record
// that takes the STATUS body past MaxStatus (screen.md §3, §4.11).
func TestTheOldestRecordGoesWhenTheSetIsFull(t *testing.T) {
	e := newEmu(t, 80, 24)
	for i := range screen.MaxStatusRecords + 1 {
		e.Write([]byte(report("state=idle:id=r" + strconv.Itoa(i))))
	}
	g := snapshot(t, e)
	if len(g.Status) != screen.MaxStatusRecords || g.Status[0].ID != "r1" || g.Status[len(g.Status)-1].ID != "r64" {
		t.Fatalf("%d records, from %q to %q", len(g.Status), g.Status[0].ID, g.Status[len(g.Status)-1].ID)
	}
	// Updating r1 makes r2 the oldest.
	e.Write([]byte(report("state=done:id=r1")))
	e.Write([]byte(report("state=idle:id=new")))
	g = snapshot(t, e)
	if g.Status[0].ID != "r3" || g.Status[len(g.Status)-2].ID != "r1" {
		t.Fatalf("after an update, from %q; second last %q", g.Status[0].ID, g.Status[len(g.Status)-2].ID)
	}

	e = newEmu(t, 80, 24)
	msg := b64(strings.Repeat("m", screen.MaxStatusMsg))
	for i := range 40 {
		e.Write([]byte(report("state=done:id=r" + strconv.Itoa(i) + ":msg=" + msg)))
	}
	g = snapshot(t, e)
	if screen.StatusSize(g.Status) > screen.MaxStatus || g.Status[len(g.Status)-1].ID != "r39" {
		t.Fatalf("%d records of %d bytes, last %q", len(g.Status), screen.StatusSize(g.Status), g.Status[len(g.Status)-1].ID)
	}
	if err := g.Valid(); err != nil {
		t.Fatal(err)
	}
}

// The emulator answers the probe itself, with the answer proto lets
// through (server.md §4.2); a report gets no answer (screen.md §4.11).
func TestTheProbeIsAnsweredAndAReportIsNot(t *testing.T) {
	e := newEmu(t, 80, 24)
	e.Write([]byte("\x1b]7501;?\x1b\\"))
	if r := string(e.TakeReplies()); r != "\x1b]7501;?\x1b\\" {
		t.Fatalf("probe answered %q", r)
	}
	e.Write([]byte(report("state=working:title=" + b64("secret"))))
	if r := e.TakeReplies(); len(r) != 0 {
		t.Fatalf("a report was answered %q", r)
	}
}

// The summary is the record a pane shows (bootstrap.md §9.2.1): the most
// urgent state, then the root, then the record updated last; its app is
// its own or its nearest ancestor's; and no records is none.
func TestTheSummaryIsTheMostUrgentRecordWithItsInheritedApp(t *testing.T) {
	rec := func(id string, st screen.StatusState, app string) screen.StatusRecord {
		return screen.StatusRecord{ID: id, State: st, App: app, Progress: screen.NoProgress}
	}
	for _, tc := range []struct {
		name    string
		rs      []screen.StatusRecord
		id, app string
	}{
		{"blocked beats a working root", []screen.StatusRecord{rec("", screen.StatusWorking, "claude"), rec("tool", screen.StatusBlocked, "")}, "tool", "claude"},
		{"error beats done", []screen.StatusRecord{rec("a", screen.StatusError, "x"), rec("b", screen.StatusDone, "y")}, "a", "x"},
		{"the root wins among equals", []screen.StatusRecord{rec("", screen.StatusWorking, ""), rec("a", screen.StatusWorking, "x")}, "", ""},
		{"then the newest", []screen.StatusRecord{rec("a", screen.StatusWorking, "x"), rec("b", screen.StatusWorking, "y")}, "b", "y"},
		{"an app from a grandparent", []screen.StatusRecord{rec("a", screen.StatusIdle, "cargo"), rec("a/b/c", screen.StatusBlocked, "")}, "a/b/c", "cargo"},
		{"its own app first", []screen.StatusRecord{rec("a", screen.StatusIdle, "cargo"), rec("a/b", screen.StatusBlocked, "rustc")}, "a/b", "rustc"},
	} {
		got, ok := emu.Summary(tc.rs)
		if !ok || got.ID != tc.id || got.App != tc.app {
			t.Errorf("%s: %+v, %v", tc.name, got, ok)
		}
	}
	if _, ok := emu.Summary(nil); ok {
		t.Error("a summary of no records")
	}
	// The grid's own records do not change.
	rs := []screen.StatusRecord{rec("a", screen.StatusIdle, "cargo"), rec("a/b", screen.StatusWorking, "")}
	emu.Summary(rs)
	if rs[1].App != "" {
		t.Errorf("Summary changed the grid's record: %+v", rs[1])
	}
}
