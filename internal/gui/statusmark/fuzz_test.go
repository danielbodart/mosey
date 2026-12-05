package statusmark

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzTheMarkSaysOnlyMoseysWords gives Watch and Notifier a run of record
// sets and focus changes, all from the far side but the focus and the
// clock (§3.8). Whatever they are:
//   - the label and the title prefix are mosey's own words, from a fixed
//     set, and the app keeps only its grammar and MaxApp runes;
//   - a window with the focus never shows a done or error mark, and
//     never notifies;
//   - two notes are at least RateLimit apart;
//   - a note's body is valid UTF-8 with no markup and no control
//     character, and bounded.
func FuzzTheMarkSaysOnlyMoseysWords(f *testing.F) {
	f.Add([]byte{2, 0, 4, 1, 3, 0x80, 5, 0x81}, "claude", "a/b", "frisket", uint16(3))
	f.Add([]byte{4, 2, 4, 2, 4, 2}, "a<b>&\x1b", "", "<i>h</i>&", uint16(0))
	f.Add([]byte{3, 0x83, 3, 3, 0x80}, strings.Repeat("x", 40), "x", strings.Repeat("é", 100), uint16(20000))
	f.Fuzz(func(t *testing.T, steps []byte, app, id, host string, gap uint16) {
		labels := map[string]bool{"": true, "Working": true, "Waiting": true, "Waiting for permission": true,
			"Waiting for an answer": true, "Waiting for authentication": true, "Failed": true, "Done": true}
		prefixes := map[string]bool{"": true, "! ": true, "× ": true, "• ": true}
		var w Watch
		var n Notifier
		now := time.Unix(3_000_000, 0)
		var last time.Time
		sent := false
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
			if !labels[m.Label()] || !prefixes[m.Prefix()] {
				t.Fatalf("label %q prefix %q", m.Label(), m.Prefix())
			}
			if m.Shows() != (m.Label() != "") {
				t.Fatalf("shows %v with label %q", m.Shows(), m.Label())
			}
			if body, _ := strings.CutSuffix(m.App, "…"); utf8.RuneCountInString(m.App) > MaxApp || App(body) != body {
				t.Fatalf("app %q", m.App)
			}
			if focused && (m.State == screen.StatusDone || m.State == screen.StatusError) {
				t.Fatalf("a window with the focus shows %v", m.State)
			}
			a := n.Update(now, m, focused, host)
			if a.Send != nil {
				if focused {
					t.Fatal("a window with the focus notified")
				}
				if sent && now.Sub(last) < RateLimit {
					t.Fatalf("two notes %v apart", now.Sub(last))
				}
				last, sent = now, true
				body := a.Send.Body
				if !utf8.ValidString(body) || len(body) > 5*MaxBody {
					t.Fatalf("body %q", body)
				}
				plain := strings.NewReplacer("&amp;", "", "&lt;", "", "&gt;", "").Replace(body)
				if strings.ContainsAny(plain, "<>&") {
					t.Fatalf("markup in the body %q", body)
				}
				for _, r := range body {
					if r < 0x20 || r == 0x7f {
						t.Fatalf("a control in the body %q", body)
					}
				}
			}
			now = now.Add(time.Duration(gap) * time.Millisecond)
		}
	})
}
