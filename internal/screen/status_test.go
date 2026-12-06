package screen_test

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// record is a STATUS record's bytes (screen.md §5.6): its length, then
// its fields, then any tail.
func record(id string, state, kind, progress byte, app, title, msg string, tail ...byte) []byte {
	str := func(s string) []byte { return cat(uv(uint64(len(s))), []byte(s)) }
	return sp(str(id), []byte{state, kind, progress}, str(app), str(title), str(msg), tail)
}

// statusOp is STATUS with records.
func statusOp(records ...[]byte) []byte {
	return prop(0xeb, cat(append([][]byte{uv(uint64(len(records)))}, records...)...))
}

// §5.11 example 16: one working root record from cargo, then done, then
// none; a kind on a record that is not blocked is dropped from it.
func TestProgramStatusIsTheSpecsBytes(t *testing.T) {
	g := base80x24()
	working := unhex(t, "EB 0E 01 0C 00 02 00 2A 05 63 61 72 67 6F 00 00")
	if err := g.Apply(working); err != nil {
		t.Fatal(err)
	}
	want := []screen.StatusRecord{{State: screen.StatusWorking, Progress: 42, App: "cargo"}}
	if !statusEqual(g.Status, want) {
		t.Fatalf("status %+v, want %+v", g.Status, want)
	}
	to := g.Clone()
	to.Status = []screen.StatusRecord{{State: screen.StatusDone, Progress: screen.NoProgress, App: "cargo"}}
	if d := to.Diff(g); !bytes.Equal(d, unhex(t, "EB 0E 01 0C 00 03 00 FF 05 63 61 72 67 6F 00 00")) {
		t.Fatalf("done is % x", d)
	}
	cleared := g.Clone()
	cleared.Status = nil
	if d := cleared.Diff(g); !bytes.Equal(d, unhex(t, "EB 01 00")) {
		t.Fatalf("a clear is % x", d)
	}
	if err := g.Apply(unhex(t, "EB 0E 01 0C 00 03 01 FF 05 63 61 72 67 6F 00 00")); err != nil {
		t.Fatal(err)
	}
	want = []screen.StatusRecord{{State: screen.StatusDone, Progress: screen.NoProgress, App: "cargo"}}
	if !statusEqual(g.Status, want) {
		t.Fatalf("a done record with a kind gave %+v, want the kind dropped: %+v", g.Status, want)
	}
}

// A value that a later revision of OSC 7501 could add is reduced to what
// this build knows, never refused: STATUS may be ignored, and a refused
// diff ends the session (screen.md §4.11, §5.9). A state this build does
// not know drops its record; an unknown or misplaced kind or progress
// drops only that field.
func TestProgramStatusFromANewerRevisionDoesNotEndTheSession(t *testing.T) {
	for name, c := range map[string]struct {
		op   []byte
		want []screen.StatusRecord
	}{
		"state 6 drops its record": {
			statusOp(record("new", 6, 0, 0xff, "", "", ""), record("old", 2, 0, 0xff, "", "", "")),
			[]screen.StatusRecord{{ID: "old", State: screen.StatusWorking, Progress: screen.NoProgress}},
		},
		"state 255 drops its record": {
			statusOp(record("", 255, 9, 200, "app", "t", "m")),
			nil,
		},
		"kind 4 is dropped": {
			statusOp(record("", 4, 4, 0xff, "", "", "")),
			[]screen.StatusRecord{{State: screen.StatusBlocked, Progress: screen.NoProgress}},
		},
		"a kind on a working record is dropped": {
			statusOp(record("", 2, 1, 7, "", "", "")),
			[]screen.StatusRecord{{State: screen.StatusWorking, Progress: 7}},
		},
		"progress 101 is dropped": {
			statusOp(record("", 2, 0, 101, "", "", "")),
			[]screen.StatusRecord{{State: screen.StatusWorking, Progress: screen.NoProgress}},
		},
		"progress on a done record is dropped": {
			statusOp(record("", 3, 0, 50, "", "", "")),
			[]screen.StatusRecord{{State: screen.StatusDone, Progress: screen.NoProgress}},
		},
		// versioning.md §8: a field of a later release, after a record's
		// message or after the last record, is skipped.
		"a record's tail is skipped": {
			unhex(t, "EB 10 01 0E 00 02 00 2A 05 63 61 72 67 6F 00 00 AA 55"),
			[]screen.StatusRecord{{State: screen.StatusWorking, Progress: 42, App: "cargo"}},
		},
		"bytes after the records are skipped": {
			prop(0xeb, uv(1), record("x", 1, 0, 0xff, "", "", ""), []byte{0, 7}),
			[]screen.StatusRecord{{ID: "x", State: screen.StatusIdle, Progress: screen.NoProgress}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := base80x24()
			if err := g.Apply(c.op); err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !statusEqual(g.Status, c.want) {
				t.Fatalf("status %+v, want %+v", g.Status, c.want)
			}
		})
	}
}

// A record with a state this build does not know is still checked in
// full: its far-side texts and its id cannot carry what the allow-list
// refuses, and it still counts for duplicate ids.
func TestAnUnknownStateDoesNotExcuseTheRestOfTheRecord(t *testing.T) {
	for name, d := range map[string][]byte{
		"a bidi override":        statusOp(record("", 6, 0, 0xff, "", "a‮b", "")),
		"an id with a space":     statusOp(record("a b", 6, 0, 0xff, "", "", "")),
		"two records for one id": statusOp(record("x", 6, 0, 0xff, "", "", ""), record("x", 1, 0, 0xff, "", "", "")),
	} {
		t.Run(name, func(t *testing.T) {
			g := base80x24()
			before := g.Clone()
			if err := g.Apply(d); err == nil || !g.Equal(before) {
				t.Fatalf("not refused cleanly: %v", err)
			}
		})
	}
}

func statusEqual(a, b []screen.StatusRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Every way a STATUS body can break its rule is refused, and the grid is
// exactly as it was (screen.md §4.11, §5.6).
func TestABadProgramStatusIsRefusedAndChangesNothing(t *testing.T) {
	many := [][]byte{}
	for i := range screen.MaxStatusRecords + 1 {
		many = append(many, record("r"+strconv.Itoa(i), 1, 0, 0xff, "", "", ""))
	}
	big := [][]byte{}
	for i := range 32 {
		big = append(big, record("r"+strconv.Itoa(i), 1, 0, 0xff, "", "", strings.Repeat("m", screen.MaxStatusMsg)))
	}
	for name, d := range map[string][]byte{
		"state 0":                       statusOp(record("", 0, 0, 0xff, "", "", "")),
		"an empty id segment":           statusOp(record("a//b", 1, 0, 0xff, "", "", "")),
		"an id with a space":            statusOp(record("a b", 1, 0, 0xff, "", "", "")),
		"an id nine deep":               statusOp(record("a/b/c/d/e/f/g/h/i", 1, 0, 0xff, "", "", "")),
		"an id segment of 33":           statusOp(record(strings.Repeat("a", 33), 1, 0, 0xff, "", "", "")),
		"an id over 128":                statusOp(record(strings.Repeat("abcdefg/", 16)+"x", 1, 0, 0xff, "", "", "")),
		"an app with a slash":           statusOp(record("", 1, 0, 0xff, "a/b", "", "")),
		"an app over 32":                statusOp(record("", 1, 0, 0xff, strings.Repeat("a", 33), "", "")),
		"a C1 in a title":               statusOp(record("", 1, 0, 0xff, "", "a\u009b2Jb", "")),
		"ESC in a message":              statusOp(record("", 1, 0, 0xff, "", "", "a\x1b]0;x\x07")),
		"a bidi override":               statusOp(record("", 1, 0, 0xff, "", "a‮b", "")),
		"a bidi mark":                   statusOp(record("", 1, 0, 0xff, "", "", "a‏b")),
		"a title not UTF-8":             statusOp(record("", 1, 0, 0xff, "", "a\xffb", "")),
		"a title over 192":              statusOp(record("", 1, 0, 0xff, "", strings.Repeat("t", 193), "")),
		"a message over 2048":           statusOp(record("", 1, 0, 0xff, "", "", strings.Repeat("m", 2049))),
		"two records for one id":        statusOp(record("x", 1, 0, 0xff, "", "", ""), record("x", 3, 0, 0xff, "", "", "")),
		"65 records":                    statusOp(many...),
		"a body over MaxStatus":         statusOp(big...),
		"a count past the records":      prop(0xeb, uv(2), record("", 1, 0, 0xff, "", "", "")),
		"a record cut short":            prop(0xeb, uv(1), record("", 1, 0, 0xff, "", "", "")[:4]),
		"a record length past the body": prop(0xeb, uv(1), uv(40), []byte{0, 1, 0, 0xff, 0, 0, 0}),
		"a huge count":                  prop(0xeb, uv(1<<62)),
		"STATUS twice":                  cat(statusOp(), statusOp()),
	} {
		t.Run(name, func(t *testing.T) {
			g := base80x24()
			g.Status = []screen.StatusRecord{{ID: "kept", State: screen.StatusDone, Progress: screen.NoProgress}}
			before := g.Clone()
			if err := g.Apply(d); err == nil {
				t.Fatal("accepted")
			}
			if !g.Equal(before) {
				t.Fatal("a refused STATUS changed the grid")
			}
		})
	}
}

// A body at the bounds' edges is accepted, and survives the round trip:
// 64 records, the longest id, app, title and message, and a blocked record
// with a kind and progress.
func TestProgramStatusAtItsBoundsRoundTrips(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	id := strings.Repeat("a", 32) + "/" + strings.Repeat("b", 32) + "/" + strings.Repeat("c", 32) + "/" + strings.Repeat("d", 29)
	to.Status = []screen.StatusRecord{{
		ID: id, State: screen.StatusBlocked, Kind: screen.StatusAuth, Progress: 100,
		App: strings.Repeat("z", screen.MaxStatusApp), Title: strings.Repeat("漢", 64), Msg: strings.Repeat("m", 20),
	}}
	for i := len(to.Status); i < screen.MaxStatusRecords; i++ {
		to.Status = append(to.Status, screen.StatusRecord{ID: "r" + strconv.Itoa(i), State: screen.StatusIdle, Progress: screen.NoProgress})
	}
	if len(id) != screen.MaxStatusID || len(to.Status[0].Title) != screen.MaxStatusTitle {
		t.Fatalf("id %d, title %d bytes", len(id), len(to.Status[0].Title))
	}
	roundTrip(t, from, to)
	roundTrip(t, to, from)
}

// An older client does not know STATUS and steps over it, as over any
// property op that may be ignored (screen.md §5.4): the largest legal
// STATUS fits the bound such a decoder applies.
func TestTheLargestProgramStatusIsOneAnOlderClientSkips(t *testing.T) {
	if screen.MaxStatus > screen.MaxProperty {
		t.Fatalf("MaxStatus %d is over MaxProperty %d", screen.MaxStatus, screen.MaxProperty)
	}
}

// SanitizeStatusText repairs what ValidStatusText refuses, as
// SanitizeTitle does for a title (screen.md §4.11).
func TestSanitizeStatusTextDropsControlsAndBidiAndCutsOnARune(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                 "plain",
		"a‮b‏c":                 "abc",
		"a\x1b[2Jb\u009dc":      "a[2Jbc",
		"a\xffb":                "ab",
		strings.Repeat("漢", 70): strings.Repeat("漢", 64),
	} {
		got := screen.SanitizeStatusText(in, screen.MaxStatusTitle)
		if got != want {
			t.Errorf("SanitizeStatusText(%q) = %q, want %q", in, got, want)
		}
		if !screen.ValidStatusText(got, screen.MaxStatusTitle) {
			t.Errorf("SanitizeStatusText(%q) is not valid", in)
		}
	}
}

// FuzzStatus wraps any bytes as a STATUS body and applies them to grids
// with and without records (screen.md §10). A refused body leaves the grid
// exactly as it was; an accepted one leaves it valid, encodes back to the
// same grid, and holds the records it read.
func FuzzStatus(f *testing.F) {
	f.Add(uint8(0), cat(uv(1), record("", 2, 0, 42, "cargo", "build", "")))
	f.Add(uint8(1), cat(uv(2), record("build", 4, 1, 10, "claude-code", "Edit?", "May I edit main.go?"), record("build/test", 5, 0, 0xff, "", "", "1 failed")))
	f.Add(uint8(1), uv(0))
	f.Add(uint8(0), cat(uv(1), record("", 3, 1, 0xff, "", "", "")))
	f.Add(uint8(0), cat(uv(2), record("x", 1, 0, 0xff, "", "", ""), record("x", 1, 0, 0xff, "", "", "")))
	f.Add(uint8(1), cat(uv(1), record("", 1, 0, 0xff, "", "a‮b", "")))
	f.Add(uint8(0), cat(uv(1<<40)))
	f.Add(uint8(1), cat(uv(1), []byte{0x80}))
	bases := func() []*screen.Grid {
		with := base80x24()
		with.Status = []screen.StatusRecord{
			{State: screen.StatusWorking, Progress: 3, App: "make"},
			{ID: "a/b", State: screen.StatusBlocked, Kind: screen.StatusQuestion, Progress: screen.NoProgress, Title: "漢"},
		}
		return []*screen.Grid{base80x24(), with}
	}()
	f.Fuzz(func(t *testing.T, which uint8, body []byte) {
		base := bases[int(which)%len(bases)]
		g := base.Clone()
		if err := g.Apply(prop(0xeb, body)); err != nil {
			if !g.Equal(base) {
				t.Fatalf("a refused STATUS changed the grid: %v", err)
			}
			return
		}
		if err := g.Valid(); err != nil {
			t.Fatalf("an accepted STATUS left an invalid grid: %v", err)
		}
		// Values from a newer revision are dropped (§4.11), so the
		// records kept can be smaller than the body, never larger.
		if !screen.ValidStatus(g.Status) || screen.StatusSize(g.Status) > len(body) {
			t.Fatalf("records of %d bytes from a body of %d", screen.StatusSize(g.Status), len(body))
		}
		back := base.Clone()
		if err := back.Apply(g.Diff(base)); err != nil || !back.Equal(g) {
			t.Fatalf("re-encoding the records does not round-trip: %v", err)
		}
		// A tail after the records changes nothing (versioning.md §7
		// item 4).
		if len(body) < screen.MaxStatus {
			tailed := base.Clone()
			if err := tailed.Apply(prop(0xeb, body, []byte{which})); err != nil || !tailed.Equal(g) {
				t.Fatalf("a tail changed the result: %v", err)
			}
		}
	})
}
