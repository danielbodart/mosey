package driver

import (
	"bufio"
	"bytes"
	"net"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// client runs moseygui -driver with args and gives its exit status,
// stdout and stderr.
func client(dirs userenv.Dirs, stdin string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	status := Main(args, dirs, strings.NewReader(stdin), &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestOffKeepsNothing(t *testing.T) {
	var s Sink = Off{}
	if s.On() {
		t.Fatal("Off is on")
	}
	s.Event("x")
	s.Screen(nil)
	s.Close()
}

// fakeDriver answers each request line on c with one reply line, and an
// events request with two, then closes when told.
func fakeDriver(c net.Conn, end <-chan struct{}) {
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if strings.Contains(line, `"events"`) {
			c.Write([]byte(`{"seq":1,"line":"a"}` + "\n" + `{"seq":2,"line":"b"}` + "\n"))
			<-end
			c.Close()
			return
		}
		c.Write([]byte(`{"ok":true}` + "\n"))
	}
}

// A connection with no half close, a Windows pipe, ends once each
// request line has its reply. The last line needs no newline.
func TestWithNoHalfCloseRawEndsAtTheLastReply(t *testing.T) {
	c, srv := net.Pipe()
	defer srv.Close()
	go fakeDriver(srv, nil)
	var out, errOut bytes.Buffer
	status := raw(c, strings.NewReader(`{"op":"tree"}`+"\n\n"+`{"op":"screen"}`), &out, &errOut)
	if status != 0 || out.String() != `{"ok":true}`+"\n"+`{"ok":true}`+"\n" {
		t.Fatalf("%d %q %q", status, out.String(), errOut.String())
	}
}

// An events request streams until moseygui ends, as on a socket.
func TestWithNoHalfCloseAnEventsStreamRunsToTheEnd(t *testing.T) {
	c, srv := net.Pipe()
	end := make(chan struct{})
	go fakeDriver(srv, end)
	var out, errOut bytes.Buffer
	done := make(chan int)
	go func() { done <- raw(c, strings.NewReader(`{"op":"events"}`+"\n"), &out, &errOut) }()
	close(end)
	if status := <-done; status != 0 || strings.Count(out.String(), "\n") != 2 {
		t.Fatalf("%d %q %q", status, out.String(), errOut.String())
	}
}
