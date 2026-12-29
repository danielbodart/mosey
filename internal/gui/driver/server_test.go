package driver

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// lockedRecorder is a recorder that the server's goroutines share.
type lockedRecorder struct {
	mu sync.Mutex
	recorder
}

func (r *lockedRecorder) Tree(w string) (Tree, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recorder.Tree(w)
}

func (r *lockedRecorder) Act(q Request) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recorder.Act(q)
}

func (r *lockedRecorder) Screenshot(w string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recorder.Screenshot(w)
}

func (r *lockedRecorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// serve starts a driver in a temporary runtime directory.
func serve(t *testing.T) (*Server, userenv.Dirs, *lockedRecorder) {
	t.Helper()
	dirs := userenv.Dirs{Runtime: shortDir(t)}
	s, err := Listen(dirs, 4242)
	if err != nil {
		t.Fatal(err)
	}
	rec := &lockedRecorder{}
	go s.Serve(rec)
	t.Cleanup(s.Close)
	return s, dirs, rec
}

func TestTheClientFindsTheOneDriverAndReadsTheTree(t *testing.T) {
	_, dirs, rec := serve(t)
	status, out, errOut := client(dirs, "", "tree", "-window", "main")
	if status != 0 || !strings.Contains(out, `"name": "main"`) {
		t.Fatalf("%d %q %q", status, out, errOut)
	}
	if got := rec.seen(); len(got) != 1 || got[0] != "tree main" {
		t.Fatalf("%v", got)
	}
}

func TestTheTreeKeepsEveryBitOfANodesKey(t *testing.T) {
	_, dirs, rec := serve(t)
	rec.mu.Lock()
	rec.tree = Tree{Windows: []Window{{Name: MainWindow, Layout: []Component{{ID: "root", Node: 9963266882742598123}}}}}
	rec.mu.Unlock()
	status, out, _ := client(dirs, "", "tree")
	if status != 0 || !strings.Contains(out, "9963266882742598123") {
		t.Fatalf("%d %q", status, out)
	}
}

func TestEachKeyIsOneActInOrder(t *testing.T) {
	_, dirs, rec := serve(t)
	if status, _, errOut := client(dirs, "", "-pid", "4242", "key", "Ctrl+C", "Enter"); status != 0 {
		t.Fatal(errOut)
	}
	if got := rec.seen(); strings.Join(got, ",") != "key,key" {
		t.Fatalf("%v", got)
	}
}

func TestARefusedCommandActsOnNothing(t *testing.T) {
	_, dirs, rec := serve(t)
	status, _, errOut := client(dirs, "", "key", "ctrl+c")
	if status == 0 || !strings.Contains(errOut, "key grammar") {
		t.Fatalf("%d %q", status, errOut)
	}
	if got := rec.seen(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestTheScreenIsTheNewestOne(t *testing.T) {
	s, dirs, _ := serve(t)
	s.Screen([]string{"old"})
	s.Screen([]string{"$ echo hi", "hi", "$"})
	status, out, _ := client(dirs, "", "screen")
	if status != 0 || out != "$ echo hi\nhi\n$\n" {
		t.Fatalf("%d %q", status, out)
	}
}

// writeCounter counts the writes to it.
type writeCounter struct {
	buf    bytes.Buffer
	writes int
}

func (w *writeCounter) Write(p []byte) (int, error) {
	w.writes++
	return w.buf.Write(p)
}

// A reader such as grep -q closes the pipe at its first match. A second
// write would then get SIGPIPE, so the screen goes in one write.
func TestTheScreenGoesOutInOneWrite(t *testing.T) {
	s, dirs, _ := serve(t)
	s.Screen([]string{"$ echo hi", "hi", "$"})
	var out writeCounter
	var errOut bytes.Buffer
	status := Main([]string{"screen"}, dirs, strings.NewReader(""), &out, &errOut)
	if status != 0 || out.buf.String() != "$ echo hi\nhi\n$\n" || out.writes != 1 {
		t.Fatalf("%d %q in %d writes: %s", status, out.buf.String(), out.writes, errOut.String())
	}
}

func TestAWaitFindsALineThatCameBefore(t *testing.T) {
	s, dirs, _ := serve(t)
	s.Event("keys ready=false")
	s.Event("keys ready=true")
	status, out, errOut := client(dirs, "", "wait", "ready=true$")
	if status != 0 || out != "keys ready=true\n" {
		t.Fatalf("%d %q %q", status, out, errOut)
	}
}

func TestAWaitFromASeqSkipsTheLinesBefore(t *testing.T) {
	s, dirs, _ := serve(t)
	s.Event("bar height=10")
	s.Event("bar height=20")
	status, out, _ := client(dirs, "", "wait", "-from", "2", "bar height")
	if status != 0 || out != "bar height=20\n" {
		t.Fatalf("%d %q", status, out)
	}
}

// TestTheEventsGiveEveryLineToTheEnd: a reader that starts late still
// gets every line from the start, and the last lines before Close are not
// lost.
func TestTheEventsGiveEveryLineToTheEnd(t *testing.T) {
	s, _, _ := serve(t)
	s.Event("first")
	s.Screen([]string{"$"})
	c, err := dialPath(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte(`{"op":"events","screens":true}` + "\n"))
	r := bufio.NewReader(c)
	var got []string
	read := func() answer {
		var a answer
		if err := ReadReply(r, &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	// The first line says that the stream runs.
	if a := read(); a.Line == nil || *a.Line != "first" {
		t.Fatalf("%+v", a)
	}
	if a := read(); strings.Join(a.Screen, ",") != "$" {
		t.Fatalf("%+v", a)
	}
	s.Event("second")
	s.Event("last")
	s.Close()
	for {
		var a answer
		if err := ReadReply(r, &a); err != nil {
			break
		}
		if a.Line != nil {
			got = append(got, *a.Line)
		}
	}
	if strings.Join(got, ",") != "second,last" {
		t.Fatalf("%q", got)
	}
}

func TestTheEventsCommandPrintsTheLinesAndKeepsTheScreen(t *testing.T) {
	replies := `{"seq":1,"line":"one"}` + "\n" + `{"screen":["$ ls","a b"]}` + "\n" + `{"lost":3}` + "\n" + `{"seq":5,"line":"two"}` + "\n"
	screen := filepath.Join(t.TempDir(), "screen")
	c := &command{screenFile: screen}
	var out, errOut bytes.Buffer
	if err := c.events(bufio.NewReader(strings.NewReader(replies)), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if out.String() != "one\ntwo\n" || !strings.Contains(errOut.String(), "3 lines lost") {
		t.Fatalf("%q %q", out.String(), errOut.String())
	}
	if b, err := os.ReadFile(screen); err != nil || string(b) != "$ ls\na b\n" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestARawLineGetsARawReply(t *testing.T) {
	_, dirs, rec := serve(t)
	status, out, _ := client(dirs, `{"op":"press","surface":3,"id":"ok"}`+"\n")
	if status != 0 || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("%d %q", status, out)
	}
	if got := rec.seen(); len(got) != 1 || got[0] != "press" {
		t.Fatalf("%v", got)
	}
}

func TestALineOverTheBoundEndsTheConnection(t *testing.T) {
	s, _, rec := serve(t)
	c, err := dialPath(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go c.Write([]byte(`{"op":"type","text":"` + strings.Repeat("x", MaxLine) + `"}` + "\n"))
	r := bufio.NewReader(c)
	var a answer
	if err := ReadReply(r, &a); err != nil || a.OK || !strings.Contains(a.Error, "over") {
		t.Fatalf("%+v %v", a, err)
	}
	if err := ReadReply(r, &a); err == nil {
		t.Fatal("the connection stayed open")
	}
	if got := rec.seen(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestWithNoDriverTheClientSaysSo(t *testing.T) {
	dirs := userenv.Dirs{Runtime: shortDir(t)}
	status, _, errOut := client(dirs, "", "tree")
	if status != 1 || !strings.Contains(errOut, "MOSEYGUI_DRIVER=1") {
		t.Fatalf("%d %q", status, errOut)
	}
}

// The harness follows a second window into the same screen file as the
// first (scripts/gui-smoke.sh, follow). Each reader writes through a
// temporary file of its own: with one shared name, one reader's rename
// took the file from under the other's, and that reader ended (CI run
// 52473499732).
func TestTwoReadersOfOneScreenFileBothKeepWriting(t *testing.T) {
	screen := filepath.Join(t.TempDir(), "screen")
	errs := make(chan error, 2)
	for _, row := range []string{"first", "second"} {
		go func() {
			for range 2000 {
				if err := writeScreen(screen, []string{row}); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(screen); err != nil || (string(b) != "first\n" && string(b) != "second\n") {
		t.Fatalf("%q %v", b, err)
	}
}
