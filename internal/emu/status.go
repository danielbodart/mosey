package emu

import (
	"strings"

	"tuios.dev/progstatus"

	"github.com/danielbodart/mosey/internal/screen"
)

// applyStatus is the program status records after one event from tuios'
// ProgramStatus callback (docs/spec/screen.md §4.11). tuios has already
// parsed the report with progstatus, which discards a report that breaks
// any of the protocol's rules or limits whole. The result is always a new
// slice: a grid may still hold the old one (screen.Grid.Status).
func applyStatus(recs []screen.StatusRecord, ev progstatus.Event) []screen.StatusRecord {
	if ev.Reset {
		// A full reset removes every record; a soft reset never reaches
		// here [7501 Records and ids].
		return nil
	}
	r := ev.Report
	if r.State == progstatus.Clear {
		return clearStatus(recs, r.ID)
	}
	rec, ok := statusRecord(r)
	if !ok {
		return recs
	}
	out := make([]screen.StatusRecord, 0, len(recs)+1)
	for _, o := range recs {
		if o.ID != rec.ID {
			out = append(out, o)
		}
	}
	// A report replaces its record whole, and it is now the one updated
	// most recently, so it goes last.
	out = append(out, rec)
	// The least recently updated go first while the set is over its
	// count or its body's budget [7501 Limits]. The new record alone is
	// always under MaxStatus, so it stays.
	for len(out) > screen.MaxStatusRecords || screen.StatusSize(out) > screen.MaxStatus {
		out = out[1:]
	}
	return out
}

// clearStatus removes the record id and every record below it; id ""
// removes them all [7501 Records and ids].
func clearStatus(recs []screen.StatusRecord, id string) []screen.StatusRecord {
	if id == "" {
		return nil
	}
	var out []screen.StatusRecord
	for _, o := range recs {
		if o.ID != id && !strings.HasPrefix(o.ID, id+"/") {
			out = append(out, o)
		}
	}
	return out
}

// dropTransient removes working, blocked and idle records: what a shell's
// prompt mark does (OSC 133 A). The protocol requires it for working and
// blocked and allows it for idle; done and error stay [7501 States].
func dropTransient(recs []screen.StatusRecord) []screen.StatusRecord {
	var out []screen.StatusRecord
	for _, o := range recs {
		if o.State == screen.StatusDone || o.State == screen.StatusError {
			out = append(out, o)
		}
	}
	if len(out) == len(recs) {
		return recs
	}
	return out
}

// statusRecord is the record a report sets, through the allow-list: the
// texts lose any bidi control, which progstatus does not refuse, and an
// app or id outside the grammar is not carried. progstatus already
// enforces both, so those checks only guard against a change in it.
func statusRecord(r progstatus.Report) (screen.StatusRecord, bool) {
	rec := screen.StatusRecord{
		ID:       r.ID,
		Progress: screen.NoProgress,
		Title:    screen.SanitizeStatusText(r.Title, screen.MaxStatusTitle),
		Msg:      screen.SanitizeStatusText(r.Msg, screen.MaxStatusMsg),
	}
	if screen.ValidStatusApp(r.App) {
		rec.App = r.App
	}
	switch r.State {
	case progstatus.Idle:
		rec.State = screen.StatusIdle
	case progstatus.Working:
		rec.State = screen.StatusWorking
	case progstatus.Done:
		rec.State = screen.StatusDone
	case progstatus.Blocked:
		rec.State = screen.StatusBlocked
		switch r.Kind {
		case progstatus.Permission:
			rec.Kind = screen.StatusPermission
		case progstatus.Question:
			rec.Kind = screen.StatusQuestion
		case progstatus.Auth:
			rec.Kind = screen.StatusAuth
		}
	case progstatus.Error:
		rec.State = screen.StatusError
	default:
		return rec, false
	}
	if (rec.State == screen.StatusWorking || rec.State == screen.StatusBlocked) && r.Progress >= 0 && r.Progress <= 100 {
		rec.Progress = uint8(r.Progress)
	}
	return rec, screen.ValidStatusRecord(rec)
}

// Summary is the record a pane shows of rs, a grid's Status, oldest update
// first: progstatus's rule, so mosey -list and a terminal with tabs agree
// (bootstrap.md §9.2.1). The most urgent state wins; among equals the
// root, then the record updated last. Its App is its own or its nearest
// ancestor's. It reports false for no records.
func Summary(rs []screen.StatusRecord) (screen.StatusRecord, bool) {
	recs := make([]progstatus.Record, len(rs))
	for i, r := range rs {
		// Seq orders updates: rs is oldest first.
		recs[i] = progstatus.Record{ID: r.ID, State: progstatus.State(r.State.String()), App: r.App, Seq: uint64(i) + 1}
	}
	progstatus.InheritApp(recs)
	best, ok := progstatus.Summary(recs)
	if !ok {
		return screen.StatusRecord{}, false
	}
	i := int(best.Seq) - 1
	r := rs[i]
	r.App = best.EffectiveApp
	return r, true
}
