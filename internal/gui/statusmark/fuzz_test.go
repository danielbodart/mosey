package statusmark

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzTheMarkSaysOnlyMoseysWords gives Watch a run of record sets and
// focus changes, all from the far side but the focus (gui-and-platforms.md
// §3.8). Whatever they are:
//   - the label is mosey's own words, from a fixed set, and the app
//     keeps only its grammar and MaxApp runes;
//   - a window with the focus never shows a done or error mark;
//   - the app shows while any record is there, in every state, and
//     a Mark with no records is the zero Mark.
func FuzzTheMarkSaysOnlyMoseysWords(f *testing.F) {
	f.Add([]byte{2, 0, 4, 1, 3, 0x80, 5, 0x81}, "claude", "a/b")
	f.Add([]byte{4, 2, 4, 2, 4, 2}, "a<b>&\x1b", "")
	f.Add([]byte{3, 0x83, 3, 3, 0x80}, strings.Repeat("x", 40), "x")
	f.Fuzz(func(t *testing.T, steps []byte, app, id string) {
		labels := map[string]bool{"": true, "Working": true, "Waiting": true, "Waiting for permission": true,
			"Waiting for an answer": true, "Waiting for authentication": true, "Failed": true, "Done": true}
		var w Watch
		var rs []screen.StatusRecord
		for i, b := range steps {
			if i > 64 {
				break
			}
			focused := b&0x80 != 0
			// The low bits add or replace one record, or clear all.
			if st := screen.StatusState(b & 7); st >= screen.StatusIdle && st <= screen.StatusError {
				r := screen.StatusRecord{ID: id, State: st, Kind: screen.StatusKind(b >> 3 & 3), Progress: uint8(b>>2) * 7, App: app}
				if i%2 == 1 {
					r.ID = ""
				}
				out := rs[:0:0]
				for _, o := range rs {
					if o.ID != r.ID {
						out = append(out, o)
					}
				}
				rs = append(out, r)
			} else if b&7 == 0 {
				rs = nil
			}
			m := w.Mark(rs, focused)
			if !labels[m.Label()] {
				t.Fatalf("label %q", m.Label())
			}
			if m.Shows() != (m.Label() != "") {
				t.Fatalf("shows %v with label %q", m.Shows(), m.Label())
			}
			if body, _ := strings.CutSuffix(m.App, "…"); utf8.RuneCountInString(m.App) > MaxApp || App(body) != body || !IsApp(m.App) {
				t.Fatalf("app %q", m.App)
			}
			// Every record has the same app, so the app shows while
			// any record is there, whatever its state and the focus,
			// and goes with the last one.
			if want := App(app); len(rs) > 0 && m.App != want || len(rs) == 0 && m != (Mark{}) {
				t.Fatalf("records %v give %+v, not the app %q", rs, m, want)
			}
			if focused && (m.State == screen.StatusDone || m.State == screen.StatusError) {
				t.Fatalf("a window with the focus shows %v", m.State)
			}
		}
	})
}
