package server

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"
	"testing"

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
// When the owners close, every surface goes (ui.md §5.5).
func FuzzUIStoreLines(f *testing.F) {
	f.Add([]byte("\x00" + create("s") + "\n" +
		"\x00" + `{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":2}}` + "\n" +
		"\x00" + `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Text","text":"bye"}]}}` + "\n" +
		"\x00" + `{"version":"1.0","deleteSurface":{"surfaceId":"s"}}` + "\n"))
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
		sinks := map[*uiOwner]*fuzzSink{}
		for _, l := range fuzzListeners {
			if !s.ui.admit(l) {
				t.Fatal("the store refused a connection under its limits")
			}
			sink := &fuzzSink{}
			u := &uiOwner{c: sink, from: l, hops: hopsFor(l, s.Host), gone: make(chan struct{}), ids: map[string]uint64{}}
			owners = append(owners, u)
			sinks[u] = sink
		}
		closed := map[*uiOwner]bool{}
		var handups sync.WaitGroup
		for _, line := range bytes.SplitAfter(b, []byte("\n")) {
			if len(line) < 2 {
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
			written := sinks[u].n

			more := s.uiLine(u, line, &handups)

			s.ui.mu.Lock()
			if sinks[u].n != written {
				changed := s.ui.state != before || s.ui.seq != seq || !maps.Equal(origin, s.ui.originSurfaces)
				for i, o := range owners {
					changed = changed || !maps.Equal(ids[i], o.ids)
				}
				if changed {
					t.Fatalf("a refused line changed the store: %q", line)
				}
			}
			checkStoreBooks(t, s, owners)
			s.ui.mu.Unlock()
			if !more {
				s.ui.close(u)
				closed[u] = true
			}
		}
		// No client is attached, so every hand-up nests at once, on the
		// reader's goroutine: none is left to wait for.
		handups.Wait()
		for _, u := range owners {
			if !closed[u] {
				s.ui.close(u)
			}
		}
		if n := state(s).Len(); n != 0 || len(s.ui.owner) != 0 || s.ui.conns != 0 {
			t.Fatalf("after every owner closed: %d surfaces, %d owned, %d connections", n, len(s.ui.owner), s.ui.conns)
		}
	})
}

// fuzzSink is an owner's connection in FuzzUIStoreLines: it counts the
// bytes of proto's answers.
type fuzzSink struct{ n int }

func (k *fuzzSink) Read([]byte) (int, error)    { return 0, io.EOF }
func (k *fuzzSink) Write(b []byte) (int, error) { k.n += len(b); return len(b), nil }
func (k *fuzzSink) Close() error                { return nil }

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
