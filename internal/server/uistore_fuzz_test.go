package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// fuzzListeners are the listeners of FuzzUIStoreLines's eight owners:
// three on the session's own listener, and five on three origins'. So the
// lines can reach every limit of §15 and every share of §5.1: the
// connection's, one origin's, all the origins' and the session's.
var fuzzListeners = [8]uiListener{
	ownListener, ownListener, ownListener,
	originListener(1), originListener(1),
	originListener(2),
	originListener(3), originListener(3),
}

// FuzzUIStoreLines feeds the session socket's lines to proto's uiLine,
// the routing of every line (ui.md §5.2), from eight owners. The first
// byte of each line says which owner sends the rest. The lines are
// hostile: a refused line, which proto answers with a line, changes no
// state (ui.md §5.3). A line that proto stops reading at closes its
// owner, as serveUI does. After every line the store holds its bounds and
// its books agree: each surface has one owner, which names it; no
// connection owns more than MaxConnSurfaces, no origin more than
// MaxOriginSurfaces, all origins no more than half of MaxSurfaces, the
// session no more than MaxSurfaces; and no surface is over MaxSurface.
// Each line counts at most one write, and an updateDataModel that proto
// takes counts one exactly when it reaches a TextField's path (ui.md
// §4.1). When the owners close, every surface
// goes (ui.md §5.5). A line whose
// first byte has bit 7 set is instead an action from the client for the
// surface whose seq is its second byte: it goes only to that surface's
// owner, or nowhere (ui.md §5.4, §6).
func FuzzUIStoreLines(f *testing.F) {
	f.Add([]byte("\x00" + create("s") + "\n\x01" + create("s") + "\n\x80\x01\n\x81\x02\n\x80\x03\n" +
		"\x00" + `{"version":"1.0","deleteSurface":{"surfaceId":"s"}}` + "\n\x80\x01\n"))
	f.Add([]byte("\x00" + create("s") + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":2}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Text","text":"bye"}]}}` + "\n" +
		"\x00" + `{"version":"1.0","deleteSurface":{"surfaceId":"s"}}` + "\n"))
	// A login field beside a status area, in a template too: writes that
	// reach a field count, and the status writes do not (ui.md §4.1).
	f.Add([]byte("\x00" + `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `",` +
		`"components":[{"id":"root","component":"Column","children":["p","l"]},` +
		`{"id":"p","component":"TextField","label":"Password","value":{"@path":"/password"},"variant":"obscured"},` +
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},` +
		`{"id":"r","component":"TextField","label":"Name","value":{"@path":"name"}}],` +
		`"dataModel":{"password":"","rows":[{"name":"a"}],"status":0}}}` + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/status","value":2}}` + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/password","value":""}}` + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/rows/0/name","value":"b"}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Text","text":"bye"}]}}` + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/password","value":"x"}}` + "\n"))
	// A surface under the basic catalog, one with no default, and the
	// updates whose items take that default (§3.7 of
	// docs/plans/base-catalog-and-themes.md).
	f.Add([]byte("\x00" + `{"version":"1.0","createSurface":{"surfaceId":"b","catalogId":"` + a2ui.BasicCatalogID + `"}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"b","components":[{"id":"root","component":"Text","text":{"@call":"formatString","args":{"value":"${/n}"}}}]}}` + "\n" +
		"\x00" + `{"version":"1.0","createSurface":{"surfaceId":"n"}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"n","components":[{"id":"root","component":"Text","text":"x"}]}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"n","components":[{"id":"root","@catalogId":"` + a2ui.BasicCatalogID + `","component":"Text","text":"x"}]}}` + "\n"))
	f.Add([]byte("\x00" + create("s") + "\n\x03" + create("s") + "\n\x03" + create("s") + "\n" +
		"\x03" + `{"version":"1.0","deleteSurface":{"surfaceId":"s"}}` + "\n"))
	f.Add([]byte("\x05" + create("s") + "\n" +
		"\x05" + `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Column","children":["x"]}]}}` + "\n" +
		"\x05" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/","value":1}}` + "\n"))
	f.Add([]byte("\x00" + `{"version":"1.0","mosey_handup":{"destination":"b"}}` + "\n" +
		"\x03" + `{"version":"1.0","mosey_handup":{"destination":"b"}}` + "\n" +
		"\x01" + `{"version":"1.0","mosey_origin":{"name":"work","kind":"container"}}` + "\n" +
		"\x02" + `{"version":"1.0",` + "\n"))
	// Every share full: the session's own two connections and two origins
	// at their limits make the session's 64. Then a third origin meets the
	// all-origins share, the own listener the session's limit, a full
	// connection its own limit, and a full origin's other connection the
	// origin's share.
	var full strings.Builder
	for _, o := range []byte{0, 1, 3, 5} {
		for i := range MaxConnSurfaces {
			fmt.Fprintf(&full, "%c%s\n", o, create(fmt.Sprint("s", i)))
		}
	}
	fmt.Fprintf(&full, "%c%s\n%c%s\n%c%s\n%c%s\n", 6, create("x"), 2, create("x"), 0, create("x"), 4, create("x"))
	f.Add([]byte(full.String()))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := newUISession()
		var owners []*uiOwner
		for _, l := range fuzzListeners {
			if !s.ui.admit(l) {
				t.Fatal("the store refused a connection under its limits")
			}
			u := newUIOwner(&fuzzSink{}, l, s.Host)
			owners = append(owners, u)
		}
		closed := map[*uiOwner]bool{}
		var handups sync.WaitGroup
		for _, line := range bytes.SplitAfter(b, []byte("\n")) {
			if len(line) < 2 {
				continue
			}
			if line[0]&0x80 != 0 {
				// An action from the client for the surface of seq line[1]
				// (ui.md §6): it goes only to that surface's owner, as one
				// action line with the owner's surfaceId, or nowhere when
				// no surface has the seq (§5.5).
				fuzzAction(t, s, owners, uint64(line[1]))
				continue
			}
			u := owners[int(line[0])%len(owners)]
			line = line[1:]
			if closed[u] {
				continue
			}
			s.ui.mu.Lock()
			before, seq := s.ui.state, s.ui.seq
			ids := make([]map[string]uint64, len(owners))
			for i, o := range owners {
				ids[i] = maps.Clone(o.ids)
			}
			origin := maps.Clone(s.ui.originSurfaces)
			s.ui.mu.Unlock()

			more := s.uiLine(u, line, &handups)

			s.ui.mu.Lock()
			refused := answered(u) > 0
			if refused {
				changed := s.ui.state != before || s.ui.seq != seq || !maps.Equal(origin, s.ui.originSurfaces)
				for i, o := range owners {
					changed = changed || !maps.Equal(ids[i], o.ids)
				}
				if changed {
					t.Fatalf("a refused line changed the store: %q", line)
				}
			}
			checkStoreBooks(t, s, owners)
			checkWrites(t, before, s.ui.state, line, refused, u.ids)
			s.ui.mu.Unlock()
			if !more {
				s.ui.drop(u)
				s.ui.release(u)
				closed[u] = true
			}
		}
		// No client is attached, so every hand-up nests at once, on the
		// reader's goroutine: none is left to wait for.
		handups.Wait()
		for _, u := range owners {
			if !closed[u] {
				s.ui.drop(u)
				s.ui.release(u)
			}
		}
		if n := state(s).Len(); n != 0 || len(s.ui.owner) != 0 || s.ui.conns != 0 {
			t.Fatalf("after every owner closed: %d surfaces, %d owned, %d connections", n, len(s.ui.owner), s.ui.conns)
		}
	})
}

// fuzzSink is an owner's connection in FuzzUIStoreLines. No writer runs:
// proto's answers wait in the owner's out queue, and answered takes them.
type fuzzSink struct{}

func (fuzzSink) Read([]byte) (int, error)    { return 0, io.EOF }
func (fuzzSink) Write(b []byte) (int, error) { return len(b), nil }
func (fuzzSink) Close() error                { return nil }

// answered takes the lines that wait in u's out queue, as its writer
// would, and says how many there were.
func answered(u *uiOwner) int { return len(takeLines(u)) }

func takeLines(u *uiOwner) [][]byte {
	q := u.out
	q.mu.Lock()
	defer q.mu.Unlock()
	lines := q.lines
	q.lines, q.held = nil, 0
	return lines
}

// fuzzAction gives the store an action for the surface of seq and checks
// where it went: one action line to the surface's owner, naming the
// owner's own id for it, and nothing to any other owner (ui.md §5.4,
// §5.5, §6). Every queue is empty before: each owner's answers are taken
// after its own line.
func fuzzAction(t *testing.T, s *Session, owners []*uiOwner, seq uint64) {
	t.Helper()
	s.ui.mu.Lock()
	want := s.ui.owner[seq]
	var id string
	if want != nil {
		for name, n := range want.ids {
			if n == seq {
				id = name
			}
		}
	}
	s.ui.mu.Unlock()
	err := s.ui.action(a2ui.ActionEvent{Seq: seq, Name: "go", Source: "root", Context: a2ui.ObjectOf()}, time.Time{})
	if (err == nil) != (want != nil) {
		t.Fatalf("the action for seq %d: %v, with owner %v", seq, err, want != nil)
	}
	for _, o := range owners {
		lines := takeLines(o)
		if o != want {
			if len(lines) != 0 {
				t.Fatalf("an action for seq %d went to another owner: %q", seq, lines)
			}
			continue
		}
		var got struct {
			Action struct {
				SurfaceID string `json:"surfaceId"`
			} `json:"action"`
		}
		if len(lines) != 1 || json.Unmarshal(lines[0], &got) != nil || got.Action.SurfaceID != id {
			t.Fatalf("the owner of seq %d (%q) got %q", seq, id, lines)
		}
	}
}

// checkWrites holds proto's write counts to the rule of ui.md §4.1: one
// line counts at most one write, and an updateDataModel that proto took
// counted one exactly when it reached a TextField's path (Covers). So the
// client sees every write that can replace an edit (ui.md §7), and a
// write that reaches no field takes none of the MaxWrites counts. ids are
// the sender's surface ids after the line.
func checkWrites(t *testing.T, before, after *a2ui.Surfaces, line []byte, refused bool, ids map[string]uint64) {
	t.Helper()
	for x := range after.All() {
		y, ok := before.Get(x.Seq)
		if !ok {
			if len(x.Writes) != 0 {
				t.Fatalf("a new surface %d has write counts %v", x.Seq, x.Writes)
			}
			continue
		}
		if len(x.Writes) > a2ui.MaxWrites {
			t.Fatalf("surface %d has %d write counts", x.Seq, len(x.Writes))
		}
		if d := x.Writes.Last() - y.Writes.Last(); x.Writes.Last() < y.Writes.Last() || d > 1 {
			t.Fatalf("surface %d: the last write went from %d to %d: %q", x.Seq, y.Writes.Last(), x.Writes.Last(), line)
		}
	}
	m, err := a2ui.CheckJSONLine(line, a2ui.Remote)
	if refused || err != nil || m.Kind != a2ui.UpdateDataModel {
		return
	}
	seq, ok := ids[m.SurfaceID]
	if !ok {
		return
	}
	x, _ := after.Get(seq)
	y, _ := before.Get(seq)
	if x == nil || y == nil {
		return
	}
	if want, got := y.Covers(m.Path), x.Writes.Last() == y.Writes.Last()+1; got != want {
		t.Fatalf("surface %d: a write at %s that reaches a field %v counted %v: %v to %v: %q",
			seq, m.Path, want, got, y.Writes, x.Writes, line)
	}
}

// checkStoreBooks holds the store to its bounds and its books; the caller
// holds its mu.
func checkStoreBooks(t *testing.T, s *Session, owners []*uiOwner) {
	t.Helper()
	st := &s.ui
	named := 0
	origins := map[uint8]int{}
	for _, u := range owners {
		named += len(u.ids)
		if u.from.origin() {
			origins[u.from.id] += len(u.ids)
		}
	}
	if n := st.state.Len(); n > a2ui.MaxSurfaces || n != len(st.owner) || n != named {
		t.Fatalf("%d surfaces, %d owned, %d named", n, len(st.owner), named)
	}
	for _, u := range owners {
		if len(u.ids) > MaxConnSurfaces {
			t.Fatalf("a connection owns %d surfaces", len(u.ids))
		}
		for id, seq := range u.ids {
			x, ok := st.state.Get(seq)
			if !ok || st.owner[seq] != u {
				t.Fatalf("surface %q, seq %d: in the state %v, owned by its namer %v", id, seq, ok, st.owner[seq] == u)
			}
			if !x.Hops.Equal(u.hops) {
				t.Fatalf("surface %d has hops %v, not its owner's", seq, x.Hops)
			}
			if seq > st.seq {
				t.Fatalf("surface seq %d past the counter %d", seq, st.seq)
			}
		}
	}
	for id, n := range origins {
		if st.originSurfaces[id] != n || n > MaxOriginSurfaces {
			t.Fatalf("origin %d counts %d surfaces and owns %d", id, st.originSurfaces[id], n)
		}
	}
	if n := sum(origins); n > maxOriginsSurfaces {
		t.Fatalf("the origins own %d surfaces", n)
	}
	for x := range st.state.All() {
		if n := x.Size(); n > a2ui.MaxSurface {
			t.Fatalf("surface %d is %d bytes", x.Seq, n)
		}
	}
}
