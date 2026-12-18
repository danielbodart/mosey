package galleyask

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeGalley listens on a socket in a directory of its own, 0700, as
// galley's is, and gives each connection to serve. The directory is
// short, so the socket's path fits in a unix address.
func fakeGalley(t *testing.T, serve func(c net.Conn, hello string)) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("galley is a Linux program; elsewhere moseygui always asks its own question")
	}
	dir, err := os.MkdirTemp("", "galley")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				line, err := bufio.NewReader(c).ReadString('\n')
				if err != nil {
					return
				}
				serve(c, line)
			}()
		}
	}()
	return path
}

// answering is a window that answers each question with line.
func answering(line string) func(net.Conn, string) {
	return func(c net.Conn, _ string) { c.Write([]byte(line + "\n")) }
}

func TestOnlyAllowGrantsTheWindow(t *testing.T) {
	for line, want := range map[string]bool{
		`{"answer":"ok"}`:     true,
		`{"answer":"cancel"}`: false,
		`{"answer":"close"}`:  false,
		`{"answer":"always"}`: false,
		`{}`:                  false,
	} {
		allowed, err := Grant(context.Background(), fakeGalley(t, answering(line)), "blade wants to show a window.")
		if err != nil || allowed != want {
			t.Errorf("%s: %v, %v; want %v", line, allowed, err, want)
		}
	}
}

func TestTheQuestionIsGalleysQuestionWithRefuseAndAllow(t *testing.T) {
	// What galley's own client sends for `galley --question
	// --title="Show a window?" --no-markup --ok-label=Allow
	// --cancel-label=Refuse --text="blade wants to show a window."`,
	// read from galley's zenity.Parse at galley 8e5ed01: Allow is the
	// default button [D: Dan, 2026-12-17].
	const want = `{"galley":5,"item":{"kind":"question","title":"Show a window?","text":"blade wants to show a window.","icon":"dialog-question","buttons":[{"answer":"cancel","label":"Refuse","key":"r","underline":0},{"answer":"ok","label":"Allow","key":"a","underline":0}],"default":1}}` + "\n"
	got := make(chan string, 1)
	path := fakeGalley(t, func(c net.Conn, hello string) {
		got <- hello
		c.Write([]byte(`{"answer":"ok"}` + "\n"))
	})
	if _, err := Grant(context.Background(), path, "blade wants to show a window."); err != nil {
		t.Fatal(err)
	}
	if h := <-got; h != want {
		t.Errorf("sent\n%s\nwant\n%s", h, want)
	}
}

func TestTheTextIsSentAsItIs(t *testing.T) {
	got := make(chan string, 1)
	path := fakeGalley(t, func(c net.Conn, hello string) { got <- hello })
	Grant(context.Background(), path, "<b>x</b>\n\"y\"")
	var h struct{ Item struct{ Text string } }
	if err := json.Unmarshal([]byte(<-got), &h); err != nil || h.Item.Text != "<b>x</b>\n\"y\"" {
		t.Errorf("%q, %v", h.Item.Text, err)
	}
}

func TestAWindowThatClosesWithNoAnswerRefuses(t *testing.T) {
	allowed, err := Grant(context.Background(), fakeGalley(t, func(net.Conn, string) {}), "q")
	if allowed || err == nil || errors.Is(err, ErrNotThere) {
		t.Errorf("%v, %v", allowed, err)
	}
}

func TestAQuestionThatGalleyRefusesMeansGalleyIsNotThere(t *testing.T) {
	path := fakeGalley(t, answering(`{"error":"protocol version 5 is not 6"}`))
	allowed, err := Grant(context.Background(), path, "q")
	if allowed || !errors.Is(err, ErrNotThere) {
		t.Errorf("%v, %v", allowed, err)
	}
}

func TestNoSocketMeansGalleyIsNotThere(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "sock"), filepath.Join(t.TempDir(), "no", "sock")} {
		allowed, err := Grant(context.Background(), path, "q")
		if allowed || !errors.Is(err, ErrNotThere) {
			t.Errorf("%q: %v, %v", path, allowed, err)
		}
	}
}

func TestASocketInADirectoryOthersCanOpenIsNotGalley(t *testing.T) {
	asked := make(chan bool, 1)
	path := fakeGalley(t, func(c net.Conn, _ string) {
		asked <- true
		c.Write([]byte(`{"answer":"ok"}` + "\n"))
	})
	if err := os.Chmod(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	allowed, err := Grant(context.Background(), path, "q")
	if allowed || !errors.Is(err, ErrNotThere) {
		t.Errorf("%v, %v", allowed, err)
	}
	select {
	case <-asked:
		t.Error("the question went to the socket")
	default:
	}
}

func TestTheEndOfTheContextWithdrawsTheQuestion(t *testing.T) {
	withdrawn := make(chan bool, 1)
	ctx, cancel := context.WithCancel(context.Background())
	path := fakeGalley(t, func(c net.Conn, _ string) {
		cancel()
		var b [1]byte
		_, err := c.Read(b[:])
		withdrawn <- err != nil
	})
	allowed, err := Grant(ctx, path, "q")
	if allowed || !errors.Is(err, context.Canceled) {
		t.Errorf("%v, %v", allowed, err)
	}
	if !<-withdrawn {
		t.Error("the connection stayed open")
	}
}

func TestLinesBeforeTheAnswerArePassedOver(t *testing.T) {
	allowed, err := ReadAnswer(strings.NewReader(`{"queued":true}` + "\n" + `{"partial":3}` + "\n" + `{"answer":"ok"}` + "\n"))
	if !allowed || err != nil {
		t.Errorf("%v, %v", allowed, err)
	}
}

func TestALineThatIsNotAnAnswerRefuses(t *testing.T) {
	for _, in := range []string{
		"",
		`{"answer":"ok"}`, // no end of line: the window went in the line
		"nonsense\n" + `{"answer":"ok"}` + "\n",
		`{"answer":"ok","text":"` + strings.Repeat("x", maxLine) + `"}` + "\n",
	} {
		allowed, err := ReadAnswer(strings.NewReader(in))
		if allowed || err == nil || errors.Is(err, ErrNotThere) {
			t.Errorf("%.40q: %v, %v", in, allowed, err)
		}
	}
}

func TestTheSocketIsWhereGalleysClientLooks(t *testing.T) {
	for _, c := range []struct{ galley, runtime, want string }{
		{"/t/s", "/run/user/1", "/t/s"},
		{"", "/run/user/1", "/run/user/1/galley/sock"},
		{"", "", ""},
	} {
		if got := Socket(c.galley, c.runtime); got != c.want {
			t.Errorf("Socket(%q, %q) = %q, want %q", c.galley, c.runtime, got, c.want)
		}
	}
}

// FuzzReadAnswer reads any lines a window could send. Allow comes only
// with no error, and nothing after the line that decides changes the
// answer: the reader reads no further than that line.
func FuzzReadAnswer(f *testing.F) {
	f.Add([]byte(`{"answer":"ok"}` + "\n"))
	f.Add([]byte(`{"queued":true}` + "\n" + `{"answer":"ok"}` + "\n"))
	f.Add([]byte(`{"error":"no"}` + "\n"))
	f.Add([]byte(`{"answer":"cancel"}` + "\n" + `{"answer":"ok"}` + "\n"))
	f.Add([]byte(`{"partial":null}` + "\n" + `{"answer":"ok"}` + "\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		allowed, err := ReadAnswer(bytes.NewReader(in))
		if allowed && err != nil {
			t.Fatalf("%q: allowed with %v", in, err)
		}
		if err != nil && !errors.Is(err, ErrNotThere) {
			return
		}
		more, err2 := ReadAnswer(bytes.NewReader(append(append([]byte{}, in...), `{"answer":"ok"}`+"\n"...)))
		if more != allowed || (err2 == nil) != (err == nil) {
			t.Fatalf("%q: %v, %v; with a line after it: %v, %v", in, allowed, err, more, err2)
		}
	})
}
