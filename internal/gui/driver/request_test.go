package driver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestARequestOfEachOpParses(t *testing.T) {
	for _, line := range []string{
		`{"op":"tree"}`,
		`{"op":"tree","window":"main"}`,
		`{"op":"tree","window":"12"}`,
		`{"op":"screen"}`,
		`{"op":"events","from":3,"screens":true}`,
		`{"op":"wait","match":"keys ready=true","timeout_ms":500}`,
		`{"op":"focus"}`,
		`{"op":"focus","surface":4,"id":"pass"}`,
		`{"op":"type","text":"echo hello £"}`,
		`{"op":"key","key":"Ctrl+Shift+N"}`,
		`{"op":"press","surface":4,"node":123}`,
		`{"op":"press","surface":18446744073709551486,"node":18446744073709551615}`,
		`{"op":"press","id":"close"}`,
		`{"op":"press","surface":4,"id":"pass.eye"}`,
		`{"op":"click","x":10.5,"y":20,"button":"right"}`,
		`{"op":"scroll","x":0,"y":0,"steps":-3}`,
		`{"op":"click","x":1,"y":2,"clicks":3}`,
		`{"op":"drag","x":1,"y":2,"to_x":30,"to_y":2.5}`,
		`{"op":"buttons","layout":"appmenu:minimize,maximize,close"}`,
		`{"op":"buttons","layout":""}`,
		`{"op":"screenshot","window":"main"}`,
	} {
		if _, err := Parse([]byte(line + "\n")); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestARequestGetsItsMembers(t *testing.T) {
	r, err := Parse([]byte(`{"op":"press","window":"7","surface":7,"id":"ok"}`))
	if err != nil || r.Op != OpPress || r.Window != "7" || !r.HasSurface || r.Surface != 7 || r.ID != "ok" || r.HasNode {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Parse([]byte(`{"op":"wait","match":"a+b","from":9}`))
	if err != nil || r.Timeout != DefaultWait || r.From != 9 || !r.Match.MatchString("xaab") {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Parse([]byte(`{"op":"click","x":1,"y":2}`))
	if err != nil || r.Button != Left || r.X != 1 || r.Y != 2 || r.Clicks != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Parse([]byte(`{"op":"click","x":1,"y":2,"clicks":2}`))
	if err != nil || r.Clicks != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = Parse([]byte(`{"op":"drag","x":1,"y":2,"to_x":3,"to_y":4}`))
	if err != nil || r.X != 1 || r.Y != 2 || r.ToX != 3 || r.ToY != 4 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestALineOutsideTheGrammarIsRefused(t *testing.T) {
	for _, line := range []string{
		``,
		`[]`,
		`{"op":"tree"} {}`,
		`{"op":"tree","op":"tree"}`,
		`{"op":"nothing"}`,
		`{"op":"tree","text":"x"}`,
		`{"op":"tree","window":"0"}`,
		`{"op":"tree","window":"main2"}`,
		`{"op":"tree","window":null}`,
		`{"op":"focus","surface":-1}`,
		`{"op":"focus","surface":1.5}`,
		`{"op":"focus","surface":18446744073709551616}`,
		`{"op":"focus","id":"a\u007fb"}`,
		`{"op":"focus","id":"a","node":1}`,
		`{"op":"type"}`,
		`{"op":"type","text":""}`,
		`{"op":"type","text":"a\u0003"}`,
		`{"op":"type","text":"a\nb"}`,
		`{"op":"type","text":"` + strings.Repeat("x", MaxText+1) + `"}`,
		`{"op":"key","key":"ctrl+c"}`,
		`{"op":"key","key":"Ctrl+c"}`,
		`{"op":"key","key":"Shift+Ctrl+A"}`,
		`{"op":"press"}`,
		`{"op":"click","x":1}`,
		`{"op":"click","x":-1,"y":0}`,
		`{"op":"click","x":1e9,"y":0}`,
		`{"op":"click","x":1,"y":1,"button":"back"}`,
		`{"op":"click","x":1,"y":1,"clicks":0}`,
		`{"op":"click","x":1,"y":1,"clicks":4}`,
		`{"op":"drag","x":1,"y":1,"to_x":2}`,
		`{"op":"drag","x":1,"y":1,"to_x":2,"to_y":-1}`,
		`{"op":"drag","x":1,"y":1,"to_x":2,"to_y":2,"button":"left"}`,
		`{"op":"scroll","x":1,"y":1}`,
		`{"op":"scroll","x":1,"y":1,"steps":0}`,
		`{"op":"scroll","x":1,"y":1,"steps":101}`,
		`{"op":"wait"}`,
		`{"op":"wait","match":"("}`,
		`{"op":"wait","match":"a","timeout_ms":0}`,
		`{"op":"buttons"}`,
		`{"op":"buttons","layout":"close\u00e9"}`,
		`{"op":"events","screens":1}`,
		`{"op":"events","from":{"a":1}}`,
		"{\"op\":\"tree\",\"window\":\"\xff\"}",
	} {
		if r, err := Parse([]byte(line)); !errors.Is(err, ErrRequest) {
			t.Errorf("%s: %+v, %v", line, r, err)
		}
	}
}

// recorder is a Target that keeps each call.
type recorder struct {
	calls []string
	// tree is the tree that Tree gives, if it has a window.
	tree Tree
}

func (r *recorder) Tree(window string) (Tree, error) {
	r.calls = append(r.calls, "tree "+window)
	if len(r.tree.Windows) > 0 {
		return r.tree, nil
	}
	return Tree{Windows: []Window{{Name: MainWindow, Kind: "session"}}}, nil
}

func (r *recorder) Act(q Request) error {
	r.calls = append(r.calls, string(q.Op))
	return nil
}

func (r *recorder) Screenshot(window string) ([]byte, error) {
	r.calls = append(r.calls, "screenshot "+window)
	return []byte("png"), nil
}

// closedServer is a Server with no socket whose log is closed, so that
// events and wait answer at once.
func closedServer() *Server {
	s := newServer()
	s.Event("a line")
	s.closed = true
	return s
}

// FuzzRequest: a line that Parse refuses gets one failure reply and calls
// nothing of the target, so it changes no state; a line that it takes
// gets one reply line of JSON, and the target sees at most one call.
func FuzzRequest(f *testing.F) {
	for _, s := range []string{
		`{"op":"tree"}`, `{"op":"key","key":"Ctrl+C"}`, `{"op":"type","text":"x"}`,
		`{"op":"press","surface":1,"id":"ok"}`, `{"op":"click","x":1,"y":2,"button":"left"}`,
		`{"op":"scroll","x":1,"y":2,"steps":3}`, `{"op":"drag","x":1,"y":2,"to_x":3,"to_y":4}`, `{"op":"wait","match":"a"}`, `{"op":"events","from":1}`,
		`{"op":"tree","op":"tree"}`, `{"op":"focus","surface":1,"node":2}`, `{"op":"buttons","layout":"close:"}`,
		`{"op":"screenshot"}`, `{"op":"screen"}`, `{"op":"events","from":2}`,
		// B36: ids of any text with no control character.
		`{"op":"press","surface":1,"id":"send-it.now"}`, `{"op":"press","surface":1,"id":"\u00e9 a\"b.eye"}`,
		`{"op":"focus","surface":1,"id":"a\u0085b"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		s, rec := closedServer(), &recorder{}
		var out bytes.Buffer
		w := bufio.NewWriter(&out)
		_, perr := Parse(line)
		s.handle(line, w, rec)
		replies := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		if perr != nil {
			if len(rec.calls) != 0 {
				t.Fatalf("%q was refused (%v) but called %v", line, perr, rec.calls)
			}
			var a struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if len(replies) != 1 || json.Unmarshal([]byte(replies[0]), &a) != nil || a.OK || a.Error == "" {
				t.Fatalf("%q was refused but the reply is %q", line, out.String())
			}
			return
		}
		if len(rec.calls) > 1 {
			t.Fatalf("%q called %v", line, rec.calls)
		}
		// An events stream from past the last line has nothing to give
		// before the log closes. Every other request gets a reply.
		if out.Len() == 0 {
			if req, _ := Parse(line); req.Op != OpEvents {
				t.Fatalf("%q got no reply", line)
			}
			return
		}
		for _, r := range replies {
			if !json.Valid([]byte(r)) {
				t.Fatalf("%q: a reply is not JSON: %q", line, r)
			}
		}
	})
}

func TestAWaitEndsWhenItsTimeoutPasses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServer()
		var out bytes.Buffer
		w := bufio.NewWriter(&out)
		r, _ := Parse([]byte(`{"op":"wait","match":"never","timeout_ms":5000}`))
		start := time.Now()
		s.wait(r, w)
		if !strings.Contains(out.String(), `"ok":false`) || time.Since(start) != 5*time.Second {
			t.Fatalf("%q after %v", out.String(), time.Since(start))
		}
	})
}

// B36: a component's id is any text of 1 to a2ui.MaxID bytes with no
// control character, as A2UI's ids are, and an eye is such an id with
// ".eye".
func TestAnIDOfAnyTextWithoutAControlIsAComponentsID(t *testing.T) {
	for _, id := range []string{"a-b.c", "é 名前", `a/b "q"`, "\u202ertl", "x.eye", strings.Repeat("x", 64) + ".eye"} {
		line, _ := json.Marshal(map[string]any{"op": "press", "surface": 7, "id": id})
		if r, err := Parse(append(line, '\n')); err != nil || r.ID != id {
			t.Errorf("%q: %+v, %v", id, r, err)
		}
	}
	for _, id := range []string{"a\u0085b", "a\x7fb", strings.Repeat("x", 65)} {
		line, _ := json.Marshal(map[string]any{"op": "press", "surface": 7, "id": id})
		if _, err := Parse(append(line, '\n')); !errors.Is(err, ErrRequest) {
			t.Errorf("%q: %v", id, err)
		}
	}
}
