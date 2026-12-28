package server

import (
	"bufio"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/uisock"
)

// jump.md §11.1: the spawner's own uid is the user, 0 is root, and any
// other uid has no origin. A spawner that runs as root serves root's own
// session, whose processes are the user.
func TestTheUISocketsOriginIsUserOrRootAndNoOneElse(t *testing.T) {
	for _, c := range []struct {
		uid, self int
		origin    ipc.Origin
		ok        bool
	}{
		{1000, 1000, ipc.OriginUser, true},
		{0, 1000, ipc.OriginRoot, true},
		{0, 0, ipc.OriginUser, true},
		{1001, 1000, 0, false},
		{65534, 1000, 0, false},
	} {
		if o, ok := uiOrigin(c.uid, c.self); o != c.origin || ok != c.ok {
			t.Errorf("uid %d to a spawner of %d: %v, %v", c.uid, c.self, o, ok)
		}
	}
}

// The shell's MOSEY_UI is its own session's socket, or unset: one that
// sshd's environment had names another session's socket (server.md
// §2.5).
func TestTheShellGetsOnlyItsOwnSessionsMoseyUI(t *testing.T) {
	base := []string{"PATH=/bin", "MOSEY_UI=/run/user/1/mosey/other/ui.sock"}
	get := func(env []string) []string {
		var got []string
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "MOSEY_UI="); ok {
				got = append(got, v)
			}
		}
		return got
	}
	if got := get(shellEnv(base, nil, "", "", "/run/user/1/mosey/abc/ui.sock", "", discardLog())); len(got) != 1 || got[0] != "/run/user/1/mosey/abc/ui.sock" {
		t.Errorf("MOSEY_UI %q", got)
	}
	if got := get(shellEnv(base, nil, "", "", "", "", discardLog())); len(got) != 0 {
		t.Errorf("with no session socket, MOSEY_UI %q", got)
	}
}

// capabilities is the line that proto writes first on each connection
// (ui.md §5.4): mosey's catalog id, then the basic one.
const capabilities = `{"version":"1.0","rendererCapabilities":{"supportedCatalogIds":["https://github.com/danielbodart/mosey/catalog/v1","https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"]}}` + "\n"

// readAnswer reads r's next line. The first line of a connection is the
// capabilities line (ui.md §5.4): readAnswer checks it and reads past
// it, so a test sees only the answers. past says that it came. An end
// before the first line is a connection closed unanswered, and comes
// back as it is.
func readAnswer(t testing.TB, r *bufio.Reader, past *bool) (string, error) {
	t.Helper()
	l, err := r.ReadString('\n')
	if err != nil || *past {
		return l, err
	}
	*past = true
	if l != capabilities {
		t.Fatalf("proto's first line is %q, not the capabilities line", l)
	}
	return r.ReadString('\n')
}

// ui.md §5.4, B29: proto writes the capabilities line first on each
// connection, before it reads a line. The ids come from the catalog
// table, mosey's first.
func TestEachConnectionGetsTheCapabilitiesLineFirst(t *testing.T) {
	if want, err := uisock.MarshalCapabilities(a2ui.SupportedCatalogIDs); err != nil || string(want) != capabilities {
		t.Fatalf("the table's line is %s, %v", want, err)
	}
	for _, origin := range []ipc.Origin{ipc.OriginUser, ipc.OriginRoot} {
		ours, theirs := net.Pipe()
		s := &Session{}
		s.UIConn(theirs, origin)
		ours.SetDeadline(time.Now().Add(10 * time.Second))
		got, err := bufio.NewReader(ours).ReadString('\n')
		ours.Close()
		if err != nil || got != capabilities {
			t.Errorf("origin %v: the first line is %q, %v", origin, got, err)
		}
	}
}

// ask sends line on a new session-socket connection and returns proto's
// first line in answer.
func ask(t *testing.T, s *Session, line string) string {
	t.Helper()
	ours, theirs := net.Pipe()
	defer ours.Close()
	s.UIConn(theirs, ipc.OriginUser)
	ours.SetDeadline(time.Now().Add(10 * time.Second))
	go ours.Write([]byte(line))
	past := false
	b, err := readAnswer(t, bufio.NewReader(ours), &past)
	if err != nil {
		t.Fatalf("%q: %q, %v", line, b, err)
	}
	return b
}

// jump.md §12.2 step 1: with no client attached a request nests, reason
// no-client; and §11.2: a line proto refuses is answered with A2UI's
// error, then closed.
func TestAHandupWithNoClientNests(t *testing.T) {
	s := &Session{}
	if got, want := ask(t, s, `{"version":"1.0","mosey_handup":{"destination":"B"}}`+"\n"),
		`{"version":"1.0","mosey_handup":{"state":"nest","reason":"no-client"}}`+"\n"; got != want {
		t.Errorf("the answer is %q", got)
	}
	// ui.md §5.3: each error line carries code and surfaceId, here "";
	// a mosey_handup line keeps MaxHandupLine (ui.md §5.2).
	const (
		unsupported = `"code":"unsupported","surfaceId":"","message":"unsupported message"`
		invalid     = `"code":"invalid","surfaceId":"","message":"invalid message"`
		tooLong     = `"code":"too-large","surfaceId":"","message":"message too long"`
	)
	for line, want := range map[string]string{
		`{"version":"1.0","createSurface":{}}` + "\n":                              invalid,
		`{"version":"1.0","callAgentFunction":{}}` + "\n":                          unsupported,
		`{"version":"1.0","mosey_handup":{"destination":"B","agent":true}}` + "\n": invalid,
		"not json\n": invalid,
		strings.Repeat(" ", uisock.MaxUILine) + "\n": tooLong,
		`{"version":"1.0",` + strings.Repeat(" ", handup.MaxHandupLine) + `"mosey_handup":{"destination":"B"}}` + "\n": tooLong,
	} {
		if got := ask(t, s, line); got != `{"version":"1.0","error":{`+want+`}}`+"\n" {
			t.Errorf("%.40q: the answer is %q", line, got)
		}
	}
}

// halfClosed is a connection whose peer wrote in and then closed its
// write side: reads end in EOF, and writes still go to out.
type halfClosed struct {
	io.Reader
	out strings.Builder
}

func (h *halfClosed) Write(b []byte) (int, error) { return h.out.Write(b) }
func (h *halfClosed) Close() error                { return nil }

// ui.md §5.3: a partial line at EOF is a framing error, answered with an
// error line, because the socket still takes one.
func TestAPartialLineAtEOFIsAnsweredWithAnErrorLine(t *testing.T) {
	c := &halfClosed{Reader: strings.NewReader(`{"version":"1.0"`)}
	s := &Session{Log: discardLog()}
	s.init()
	s.serveUI(c, uiListener{kind: ipc.OriginUser})
	if got, want := c.out.String(), capabilities+`{"version":"1.0","error":{"code":"invalid","surfaceId":"","message":"invalid message"}}`+"\n"; got != want {
		t.Errorf("the answer is %q", got)
	}
}

// ui.md §5.1: proto serves MaxUIConns connections at once and closes
// any more at once, unanswered.
func TestProtoClosesASessionSocketConnectionPastMaxUIConns(t *testing.T) {
	s := &Session{}
	var held []net.Conn
	for range MaxUIConns {
		ours, theirs := net.Pipe()
		defer ours.Close()
		held = append(held, ours)
		s.UIConn(theirs, ipc.OriginUser)
	}
	ours, theirs := net.Pipe()
	defer ours.Close()
	s.UIConn(theirs, ipc.OriginRoot)
	ours.SetReadDeadline(time.Now().Add(10 * time.Second))
	if n, err := ours.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Errorf("connection %d read %d bytes, %v; want it closed", MaxUIConns+1, n, err)
	}
	// The ones being served are still open: a request on one is answered.
	held[0].SetDeadline(time.Now().Add(10 * time.Second))
	go held[0].Write([]byte(`{"version":"1.0","mosey_handup":{"destination":"B"}}` + "\n"))
	past := false
	if b, err := readAnswer(t, bufio.NewReader(held[0]), &past); err != nil || !strings.Contains(b, "no-client") {
		t.Errorf("a served connection: %q, %v", b, err)
	}
}
