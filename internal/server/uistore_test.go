package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/uisock"
)

// owner is a program on the session socket: it writes lines and reads
// proto's answers (ui.md §5).
type owner struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
	// past says that the capabilities line came (ui.md §5.4).
	past bool
}

// connect opens a session-socket connection on the listener l.
func connect(t *testing.T, s *Session, l uiListener) *owner {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close() })
	s.takeUIConn(theirs, l)
	return &owner{t: t, c: ours, r: bufio.NewReader(ours)}
}

var (
	ownListener  = uiListener{kind: ipc.OriginUser}
	rootListener = uiListener{kind: ipc.OriginRoot}
)

// send writes one line; proto reads it.
func (o *owner) send(line string) {
	o.t.Helper()
	if _, err := o.c.Write([]byte(line + "\n")); err != nil {
		o.t.Fatalf("writing %.60q: %v", line, err)
	}
}

// next is proto's next line, or "EOF" once it closed the connection.
func (o *owner) next() string {
	o.t.Helper()
	l, err := readAnswer(o.t, o.r, &o.past)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
		if l == "" {
			return "EOF"
		}
	}
	if err != nil {
		o.t.Fatalf("reading proto's line: %q, %v", l, err)
	}
	return l
}

// probe is a line that proto always refuses, naming the surface
// "probe_": its error line says that proto has served every line before
// it, since proto serves a connection's lines in order.
const probe = `{"version":"1.0","deleteSurface":{"surfaceId":"probe_"}}`

// served sends the probe and reads its error line, so every line sent
// before it has been served.
func (o *owner) served() {
	o.t.Helper()
	o.send(probe)
	if got := o.next(); got != errorLine("invalid", "probe_", "invalid message") {
		o.t.Fatalf("the probe's answer: %q", got)
	}
}

// errorLine is A2UI's error line (ui.md §5.3).
func errorLine(code, surfaceID, message string) string {
	return fmt.Sprintf(`{"version":"1.0","error":{"code":%q,"surfaceId":%q,"message":%q}}`+"\n", code, surfaceID, message)
}

// create is a createSurface line for a surface with one Text.
func create(id string) string {
	return `{"version":"1.0","createSurface":{"surfaceId":"` + id + `","catalogId":"` + a2ui.CatalogID +
		`","components":[{"id":"root","component":"Text","text":"hello"}],"dataModel":{"n":1}}}`
}

// state is the store's UI state.
func state(s *Session) *a2ui.Surfaces {
	s.ui.mu.Lock()
	defer s.ui.mu.Unlock()
	return s.ui.state
}

// seqs is the seqs of the surfaces in the store, in order.
func seqs(s *Session) []uint64 {
	var out []uint64
	for x := range state(s).All() {
		out = append(out, x.Seq)
	}
	return out
}

func newUISession() *Session {
	s := &Session{Host: "a", Log: discardLog()}
	s.init()
	return s
}

// ui.md §5.5: when a connection closes, each surface it owns goes, and
// the surfaces of other connections stay.
func TestASurfaceGoesWhenItsOwnerCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		a, b := connect(t, s, ownListener), connect(t, s, ownListener)
		a.send(create("one"))
		a.send(create("two"))
		a.served()
		b.send(create("one"))
		b.served()
		if got := seqs(s); fmt.Sprint(got) != "[1 2 3]" {
			t.Fatalf("the surfaces before a closes: %v", got)
		}
		a.c.Close()
		synctest.Wait()
		if got := seqs(s); fmt.Sprint(got) != "[3]" {
			t.Errorf("after a closes: %v; want only b's", got)
		}
	})
}

// ui.md §5.2: a message names a surface by its id in its own connection,
// so another connection cannot change or delete it; its own surface of
// the same id is a surface of its own.
func TestAnotherConnectionCannotChangeASurface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		a, b := connect(t, s, ownListener), connect(t, s, ownListener)
		a.send(create("s"))
		a.served()
		before, _ := state(s).Get(1)
		for _, line := range []string{
			`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":2}}`,
			`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Text","text":"bye"}]}}`,
			`{"version":"1.0","deleteSurface":{"surfaceId":"s"}}`,
		} {
			b.send(line)
			if got := b.next(); got != errorLine("invalid", "s", "invalid message") {
				t.Errorf("%.40q from another connection: %q", line, got)
			}
		}
		if after, ok := state(s).Get(1); !ok || after != before {
			t.Error("another connection changed the surface")
		}
		b.send(create("s"))
		b.served()
		if got := seqs(s); fmt.Sprint(got) != "[1 2]" {
			t.Errorf("the surfaces: %v; want a's and b's own s", got)
		}
	})
}

// ui.md §5.2: callAgentFunction and callRendererFunction are refused with
// an error, "unsupported", until a real panel needs them [G20 (5)]; the
// connection stays open.
func TestCallAgentFunctionIsRefusedWithAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, ownListener)
		for _, line := range []string{
			`{"version":"1.0","callAgentFunction":{"name":"f","args":{}}}`,
			`{"version":"1.0","callRendererFunction":{"name":"f"}}`,
			`{"version":"1.0","mosey_origin":{"name":"work","kind":"container"}}`,
		} {
			o.send(line)
			if got := o.next(); got != errorLine("unsupported", "", "unsupported message") {
				t.Errorf("%.40q: %q", line, got)
			}
		}
		o.send(create("s"))
		o.served()
		if state(s).Len() != 1 {
			t.Error("the connection did not stay open after its refusals")
		}
	})
}

// ui.md §5.3: a refused message changes nothing, and is answered with an
// error line that names the surface; the connection stays open, so the
// owner keeps its other surfaces.
func TestARefusedMessageChangesNothingAndKeepsTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, ownListener)
		o.send(create("s"))
		o.served()
		before := state(s)
		for line, want := range map[string]string{
			// An id that exists in the connection [A2UI].
			create("s"): errorLine("invalid", "s", "invalid message"),
			// A child that is not there: the catalog's tree rule.
			`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"root","component":"Column","children":["x"]}]}}`: errorLine("invalid", "s", "invalid message"),
			// A data model that stops being an object.
			`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/","value":1}}`: errorLine("invalid", "s", "invalid message"),
			// A duplicate member: not a framing error.
			`{"version":"1.0","deleteSurface":{"surfaceId":"s","surfaceId":"s"}}`: errorLine("invalid", "", "invalid message"),
		} {
			o.send(line)
			if got := o.next(); got != want {
				t.Errorf("%.60q: %q, want %q", line, got, want)
			}
		}
		if !state(s).Equal(before) {
			t.Error("a refused message changed the UI state")
		}
		o.send(`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":2}}`)
		o.served()
		if x, _ := state(s).Get(1); !x.Data.Equal(a2ui.ObjectOf(a2ui.M("n", a2ui.NumberValue(2)))) {
			t.Errorf("the data model after a good update: %v", x.Data)
		}
	})
}

// ui.md §5.3: a framing error closes the connection, after an error line,
// and the owner's surfaces go.
func TestAFramingErrorClosesTheConnectionAndItsSurfacesGo(t *testing.T) {
	for name, line := range map[string]string{
		"not JSON":   "not json",
		"not UTF-8":  "{\"version\":\"1.0\",\"deleteSurface\":{\"surfaceId\":\"\xff\"}}",
		"too long":   strings.Repeat(" ", uisock.MaxUILine),
		"two values": `{"version":"1.0"}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newUISession()
				o := connect(t, s, ownListener)
				o.send(create("s"))
				o.served()
				go o.c.Write([]byte(line + "\n"))
				code, message := "invalid", "invalid message"
				if name == "too long" {
					code, message = "too-large", "message too long"
				}
				if got := o.next(); got != errorLine(code, "", message) {
					t.Errorf("the answer: %q", got)
				}
				if got := o.next(); got != "EOF" {
					t.Errorf("after the error line: %q", got)
				}
				synctest.Wait()
				if state(s).Len() != 0 {
					t.Error("the owner's surface stayed after a framing error")
				}
			})
		})
	}
}

// ui.md §4.1: the seq is a counter that only goes up, and a refused
// createSurface takes none.
func TestTheSeqOnlyGoesUpAndARefusedCreateTakesNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, ownListener)
		o.send(create("a"))
		o.send(`{"version":"1.0","deleteSurface":{"surfaceId":"a"}}`)
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"b","catalogId":"` + a2ui.CatalogID +
			`","components":[{"id":"root","component":"Column","children":["x"]}]}}`)
		if got := o.next(); got != errorLine("invalid", "b", "invalid message") {
			t.Fatalf("a create with no child x: %q", got)
		}
		o.send(create("a"))
		o.served()
		if got := seqs(s); fmt.Sprint(got) != "[2]" {
			t.Errorf("the seqs: %v; want [2]", got)
		}
	})
}

// ui.md §5.3 step 5: a message that would make a surface's create record
// longer than MaxSurface is refused, "too-large".
func TestASurfaceOverMaxSurfaceIsRefusedAsTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		o := connect(t, s, ownListener)
		big := strings.Repeat("x", 4000)
		var data []string
		for i := range 5 {
			data = append(data, fmt.Sprintf(`"k%d":"%s"`, i, big))
		}
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + a2ui.CatalogID +
			`","dataModel":{` + strings.Join(data, ",") + `}}}`)
		if got := o.next(); got != errorLine("too-large", "s", "surface too large") {
			t.Errorf("a create over MaxSurface: %q", got)
		}
		o.send(create("s"))
		for i := range 4 {
			o.send(fmt.Sprintf(`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/k%d","value":"%s"}}`, i, big))
		}
		o.send(`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/k4","value":"` + big + `"}}`)
		if got := o.next(); got != errorLine("too-large", "s", "surface too large") {
			t.Errorf("an update that grows the surface over MaxSurface: %q", got)
		}
		x, _ := state(s).Get(1)
		if n := x.Size(); n > a2ui.MaxSurface {
			t.Errorf("the surface is %d bytes", n)
		}
	})
}

// ui.md §15: a connection owns at most MaxConnSurfaces surfaces, and the
// session holds at most MaxSurfaces; one more is refused, "limit".
func TestTheSurfaceLimitsOfAConnectionAndTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newUISession()
		var owners []*owner
		for c := range a2ui.MaxSurfaces / MaxConnSurfaces {
			o := connect(t, s, ownListener)
			owners = append(owners, o)
			for i := range MaxConnSurfaces {
				o.send(create(fmt.Sprintf("s%d", i)))
			}
			o.send(create("over"))
			if got := o.next(); got != errorLine("limit", "over", "limit reached") {
				t.Errorf("connection %d's surface %d: %q", c, MaxConnSurfaces+1, got)
			}
		}
		if n := state(s).Len(); n != a2ui.MaxSurfaces {
			t.Fatalf("%d surfaces; want %d", n, a2ui.MaxSurfaces)
		}
		o := connect(t, s, rootListener)
		o.send(create("over"))
		if got := o.next(); got != errorLine("limit", "over", "limit reached") {
			t.Errorf("the session's surface %d: %q", a2ui.MaxSurfaces+1, got)
		}
		// A surface that goes leaves room for one more.
		owners[0].send(`{"version":"1.0","deleteSurface":{"surfaceId":"s0"}}`)
		owners[0].served()
		o.send(create("next"))
		o.served()
		if n := state(s).Len(); n != a2ui.MaxSurfaces {
			t.Errorf("%d surfaces after one went and one came", n)
		}
	})
}
