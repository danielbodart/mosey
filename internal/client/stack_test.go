package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/screen"
)

// stackTerm is the user's terminal under a stack: what the test types
// arrives through keys, and out is everything that reached it.
type stackTerm struct {
	keys     chan []byte
	resized  chan struct{}
	mu       sync.Mutex
	out      strings.Builder
	raw      int
	restored int
	closed   bool
}

func newStackTerm() *stackTerm {
	return &stackTerm{keys: make(chan []byte), resized: make(chan struct{}, 1)}
}

func (t *stackTerm) Read(p []byte) (int, error) {
	k, ok := <-t.keys
	if !ok {
		return 0, io.EOF
	}
	return copy(p, k), nil
}

func (t *stackTerm) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.out.Write(p)
}

func (t *stackTerm) Size() (int, int, error)  { return 100, 30, nil }
func (t *stackTerm) Resized() <-chan struct{} { return t.resized }
func (t *stackTerm) Raw() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.raw++
	return nil
}
func (t *stackTerm) Restore() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.restored++
	return nil
}

func (t *stackTerm) written() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.out.String()
}

// close ends the terminal's input: the window closed.
func (t *stackTerm) close() {
	if !t.closed {
		t.closed = true
		close(t.keys)
	}
}

// type_ types k and lets everything settle.
func (t *stackTerm) type_(k string) {
	t.keys <- []byte(k)
	synctest.Wait()
}

// namePainter is a session's own painter: it writes its name and what it
// did, so the terminal shows which session reached it. Enter is "+",
// Leave "-", and a frame ";".
type namePainter struct {
	name string
	w    io.Writer
}

func (p *namePainter) Render(*screen.Grid) error {
	_, err := io.WriteString(p.w, p.name+";")
	return err
}
func (p *namePainter) Invalidate()     {}
func (p *namePainter) Enter() error    { _, err := io.WriteString(p.w, p.name+"+"); return err }
func (p *namePainter) Leave() error    { _, err := io.WriteString(p.w, p.name+"-"); return err }
func (p *namePainter) Resize(int, int) {}

// fakeStacked is a session on the stack: it draws a frame at its start,
// on each resize and on draw, records what it reads, and ends when the
// test sends its end, or detaches as Session.Run does.
type fakeStacked struct {
	name string
	// paint, if set, is the session's own painter, a window's layer, in
	// place of a namePainter on the terminal.
	paint   Painter
	end     chan error
	draw    chan struct{}
	resizes atomic.Int32
	mu      sync.Mutex
	typed   []string
}

func newFakeStacked(name string) *fakeStacked {
	return &fakeStacked{name: name, end: make(chan error), draw: make(chan struct{})}
}

func (f *fakeStacked) run(ctx context.Context, v *stackView) error {
	inner := Painter(&namePainter{name: f.name, w: v})
	if f.paint != nil {
		inner = f.paint
	}
	p := v.gate(inner)
	if err := v.Raw(); err != nil {
		return err
	}
	defer v.Restore()
	p.Enter()
	defer p.Leave()
	p.Render(nil)
	readErr := make(chan error, 1)
	go func() {
		buf := make([]byte, MaxRead)
		for {
			n, err := v.Read(buf)
			if err != nil {
				readErr <- err
				return
			}
			f.mu.Lock()
			f.typed = append(f.typed, string(buf[:n]))
			f.mu.Unlock()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return &DetachedError{Name: f.name}
		case <-readErr:
			return &DetachedError{Name: f.name}
		case err := <-f.end:
			return err
		case <-v.Resized():
			f.resizes.Add(1)
			p.Invalidate()
			p.Render(nil)
		case <-f.draw:
			p.Render(nil)
		}
	}
}

func (f *fakeStacked) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.typed)
}

// fakeHandupStream is a handup stream to A: it records what the client
// writes, and fails every write once A's connection has gone.
type fakeHandupStream struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	fin    bool
	broken bool
}

var errConnGone = errors.New("the connection to A has gone")

func (s *fakeHandupStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken {
		return 0, errConnGone
	}
	return s.buf.Write(p)
}

func (s *fakeHandupStream) CloseWrite() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken {
		return errConnGone
	}
	s.fin = true
	return nil
}

func (s *fakeHandupStream) breakIt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = true
}

// messages is what the client sent, each as "ANSWER started", "EXIT 1",
// and so on, then "FIN" if it ended its side.
func (s *fakeHandupStream) messages(t *testing.T) []string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := bytes.NewReader(s.buf.Bytes())
	var out []string
	for {
		m, err := handup.ReadMessage(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("the client wrote a bad handup message: %v", err)
		}
		switch m.Type {
		case handup.MsgAnswer:
			out = append(out, "ANSWER "+m.State.String())
		case handup.MsgExit:
			out = append(out, "EXIT "+string(rune('0'+m.Status)))
		default:
			out = append(out, m.Type.String())
		}
	}
	if s.fin {
		out = append(out, "FIN")
	}
	return out
}

type stackHarness struct {
	st   *stack
	term *stackTerm
	a    *fakeStacked
	done chan error
}

// startStack runs a stack with A at its bottom, inside the test's bubble.
func startStack(t *testing.T) *stackHarness {
	t.Helper()
	h := &stackHarness{term: newStackTerm(), a: newFakeStacked("A"), done: make(chan error, 1)}
	h.st = newStack(h.term, nil)
	go func() { h.done <- h.st.run(t.Context(), h.a) }()
	synctest.Wait()
	return h
}

// push puts a fake B on top for the hand-up id, on a fresh stream.
func (h *stackHarness) push(t *testing.T, name string, id byte) (*fakeStacked, *fakeHandupStream) {
	t.Helper()
	b, stream := newFakeStacked(name), &fakeHandupStream{}
	if err := h.pushOn(h.topView(), b, handup.ID{id}, stream); err != nil {
		t.Fatalf("push: %v", err)
	}
	synctest.Wait()
	return b, stream
}

// topView is the view at the top of the stack.
func (h *stackHarness) topView() *stackView {
	h.st.mu.Lock()
	defer h.st.mu.Unlock()
	return h.st.top()
}

// pushOn is a hand-up of id from the session of from, on stream: begin,
// then push, as the client's serve does once it has connected.
func (h *stackHarness) pushOn(from *stackView, b stackSession, id handup.ID, stream handupStream) error {
	hu := h.st.begin(id, stream, func() {})
	return h.st.push(from, b, hu)
}

// result is run's error once the stack is empty.
func (h *stackHarness) result(t *testing.T) error {
	t.Helper()
	synctest.Wait()
	select {
	case err := <-h.done:
		return err
	default:
		t.Fatal("the stack did not end")
		return nil
	}
}

// finish closes the terminal and waits for the stack to end.
func (h *stackHarness) finish(t *testing.T) error {
	t.Helper()
	h.term.close()
	return h.result(t)
}

func (f *fakeStacked) ends(err error) {
	f.end <- err
	synctest.Wait()
}

func TestKeysGoOnlyToTheTop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		h.term.type_("a1")
		b, _ := h.push(t, "B", 1)
		h.term.type_("b1")
		h.term.type_("b2")
		b.ends(nil)
		h.term.type_("a2")
		if got, want := h.a.got(), []string{"a1", "a2"}; !slices.Equal(got, want) {
			t.Errorf("A read %q, want %q", got, want)
		}
		if got, want := b.got(), []string{"b1", "b2"}; !slices.Equal(got, want) {
			t.Errorf("B read %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestPushingBCoversAAndBsEndDrawsAAgainInFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, _ := h.push(t, "B", 1)
		// A goes on drawing under B, into nothing.
		h.a.draw <- struct{}{}
		synctest.Wait()
		b.ends(nil)
		// A: set up and drawn. Push: A leaves the terminal, B sets it up
		// and draws. Pop: B leaves, A sets it up again and draws in full.
		if got, want := h.term.written(), "A+A;A-B+B;B-A+A;"; got != want {
			t.Errorf("the terminal got %q, want %q", got, want)
		}
		if err := h.finish(t); err != nil {
			// The terminal's end detaches A.
			var d *DetachedError
			if !errors.As(err, &d) || d.Name != "A" {
				t.Errorf("the stack ended with %v, want A detached", err)
			}
		}
		if h.term.raw != 1 || h.term.restored != 1 {
			t.Errorf("the terminal went raw %d times and was restored %d times, want once each", h.term.raw, h.term.restored)
		}
	})
}

func TestOnlyTheTopIsTheTop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		h.st.mu.Lock()
		a := h.st.top()
		h.st.mu.Unlock()
		if !h.st.isTop(a) {
			t.Error("A alone is not the top")
		}
		b, _ := h.push(t, "B", 1)
		if h.st.isTop(a) {
			t.Error("A is the top under B")
		}
		b.ends(nil)
		if !h.st.isTop(a) {
			t.Error("A is not the top after B ended")
		}
		h.finish(t)
	})
}

func TestEverySessionOnTheStackGetsTheSizeChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, _ := h.push(t, "B", 1)
		h.term.resized <- struct{}{}
		synctest.Wait()
		if h.a.resizes.Load() != 1 || b.resizes.Load() != 1 {
			t.Errorf("A saw %d resizes and B %d, want 1 each", h.a.resizes.Load(), b.resizes.Load())
		}
		if got := h.term.written(); strings.Count(got, "A;") != 1 {
			t.Errorf("A, under B, drew on the terminal: %q", got)
		}
		h.finish(t)
	})
}

func TestBEndingSendsItsStatusAndTheFIN(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, stream := h.push(t, "B", 1)
		b.ends(&TakenOverError{})
		if got, want := stream.messages(t), []string{"ANSWER started", "EXIT 3", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestTheStatusIsTheSessionThatEndedLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, _ := h.push(t, "B", 1)
		b.ends(&Failure{Msg: "B failed"})
		h.a.end <- nil
		if err := h.result(t); err != nil {
			t.Errorf("the stack ended with %v, want A's nil", err)
		}
		h.term.close()
	})
}

func TestWhenAEndsUnderBBStaysOnTopAndEndsTheStack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, _ := h.push(t, "B", 1)
		h.a.ends(nil)
		h.term.type_("b1")
		if got := b.got(); !slices.Equal(got, []string{"b1"}) {
			t.Errorf("B read %q, want b1", got)
		}
		b.end <- &Failure{Msg: "B failed"}
		var f *Failure
		if err := h.result(t); !errors.As(err, &f) || f.Msg != "B failed" {
			t.Errorf("the stack ended with %v, want B's failure", err)
		}
		h.term.close()
	})
}

func TestClosingTheTerminalDetachesEverySessionAndSendsNoExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		_, stream := h.push(t, "B", 1)
		err := h.finish(t)
		var d *DetachedError
		if !errors.As(err, &d) || d.Name != "A" {
			t.Errorf("the stack ended with %v, want the bottom, A, detached", err)
		}
		if got, want := stream.messages(t), []string{"ANSWER started"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want only %q: B goes on", got, want)
		}
	})
}

func TestBEndingWhileDetachedStillGivesItsStatusToA(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, first := h.push(t, "B", 1)
		// The connection to A goes; B ends while the client is away.
		first.breakIt()
		b.ends(&Failure{Msg: "B failed"})
		// A client attaches again, and proto asks for the hand-up.
		again := &fakeHandupStream{}
		if _, err := h.st.rejoin(handup.ID{1}, again); err != nil {
			t.Fatalf("rejoin: %v", err)
		}
		if got, want := again.messages(t), []string{"ANSWER held", "EXIT 1", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		// That write is not delivery either: if the connection goes
		// again, proto asks again, and gets B's status again.
		third := &fakeHandupStream{}
		if _, err := h.st.rejoin(handup.ID{1}, third); err != nil {
			t.Fatalf("rejoin: %v", err)
		}
		if got, want := third.messages(t), []string{"ANSWER held", "EXIT 1", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("a second rejoin got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestARejoinOfBStillOnTheStackIsHeldAndGetsBsExitLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b, first := h.push(t, "B", 1)
		first.breakIt()
		again := &fakeHandupStream{}
		if _, err := h.st.rejoin(handup.ID{1}, again); err != nil {
			t.Fatalf("rejoin: %v", err)
		}
		if got, want := again.messages(t), []string{"ANSWER held"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		b.ends(nil)
		if got, want := again.messages(t), []string{"ANSWER held", "EXIT 0", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestARejoinOfAnUnknownIDIsAnsweredUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		s := &fakeHandupStream{}
		if _, err := h.st.rejoin(handup.ID{9}, s); err != nil {
			t.Fatalf("rejoin: %v", err)
		}
		if got, want := s.messages(t), []string{"ANSWER unknown", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestTheClientKeepsAtMostMaxHandupsEndedHandups(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		for id := range byte(handup.MaxHandups + 1) {
			b, s := h.push(t, "B", id+1)
			s.breakIt()
			b.ends(nil)
		}
		oldest, newest := &fakeHandupStream{}, &fakeHandupStream{}
		h.st.rejoin(handup.ID{1}, oldest)
		h.st.rejoin(handup.ID{handup.MaxHandups + 1}, newest)
		if got, want := oldest.messages(t), []string{"ANSWER unknown", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("the oldest got %q, want %q: it went first", got, want)
		}
		if got, want := newest.messages(t), []string{"ANSWER held", "EXIT 0", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("the newest got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

func TestAPushAfterTheStackEndedIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		h.finish(t)
		s := &fakeHandupStream{}
		if err := h.pushOn(nil, newFakeStacked("B"), handup.ID{1}, s); !errors.Is(err, errStackDone) {
			t.Errorf("push after the end gave %v, want errStackDone", err)
		}
		if got := s.messages(t); len(got) != 0 {
			t.Errorf("A got %q, want nothing", got)
		}
	})
}

// A key typed right after a push reaches B, never A, though A was waiting
// for keys when B was pushed (§14.3).
func TestAKeyTypedRightAfterAPushReachesOnlyB(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		b := newFakeStacked("B")
		if err := h.pushOn(h.topView(), b, handup.ID{1}, &fakeHandupStream{}); err != nil {
			t.Fatalf("push: %v", err)
		}
		h.term.type_("b1")
		if got := h.a.got(); len(got) != 0 {
			t.Errorf("A read %q, want nothing", got)
		}
		if got, want := b.got(), []string{"b1"}; !slices.Equal(got, want) {
			t.Errorf("B read %q, want %q", got, want)
		}
		h.finish(t)
	})
}

// A key typed after B's session ended, but before the stack popped it,
// waits for A: B takes no keys once its session has ended (§14.3).
func TestAKeyTypedBetweenBsEndAndItsPopReachesA(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		term := newStackTerm()
		st := newStack(term, nil)
		a, b := newFakeStacked("A"), newFakeStacked("B")
		// The test plays run's loop, so it can hold B's end before the
		// pop.
		st.mu.Lock()
		st.ctx = t.Context()
		st.start(a, nil)
		st.start(b, &stackHandup{id: handup.ID{1}, stream: &fakeHandupStream{}})
		st.mu.Unlock()
		go st.read(t.Context())
		synctest.Wait()
		b.end <- nil
		synctest.Wait()
		term.type_("a2")
		if got := b.got(); len(got) != 0 {
			t.Errorf("B, whose session has ended, read %q", got)
		}
		if got := a.got(); len(got) != 0 {
			t.Errorf("A read %q while B was still the top", got)
		}
		st.remove(<-st.ends)
		synctest.Wait()
		if got, want := a.got(), []string{"a2"}; !slices.Equal(got, want) {
			t.Errorf("A read %q, want %q", got, want)
		}
		term.close()
		synctest.Wait()
		st.remove(<-st.ends)
	})
}

// Two hand-ups from A that connect at the same time cannot both go on top
// of A (jump.md §14.1 step 2): once B1 is on top, the push of B2, which A
// asked for, is refused, and B2's stream gets nothing from the stack.
func TestAPushFromASessionThatIsNoLongerTheTopIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		a := h.topView()
		s1, s2 := &fakeHandupStream{}, &fakeHandupStream{}
		h1 := h.st.begin(handup.ID{1}, s1, func() {})
		h2 := h.st.begin(handup.ID{2}, s2, func() {})
		if err := h.st.push(a, newFakeStacked("B1"), h1); err != nil {
			t.Fatalf("the first push: %v", err)
		}
		if err := h.st.push(a, newFakeStacked("B2"), h2); !errors.Is(err, errNotTop) {
			t.Errorf("the second push gave %v, want errNotTop", err)
		}
		synctest.Wait()
		h.st.mu.Lock()
		depth := len(h.st.views)
		h.st.mu.Unlock()
		if depth != 2 {
			t.Errorf("the stack holds %d sessions, want A and B1", depth)
		}
		if got := s2.messages(t); len(got) != 0 {
			t.Errorf("B2's stream got %q, want nothing yet", got)
		}
		if err := h.st.settle(h2, handup.ReasonNotTopCode); err != nil {
			t.Fatal(err)
		}
		if got, want := s2.messages(t), []string{"ANSWER nest", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("B2's stream got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

// A REJOIN that comes while the connect to B is still in progress takes
// the hand-up's place (jump.md §12.3): it gets held when B is pushed, and
// B's EXIT later, and nothing goes on the old stream.
func TestARejoinDuringTheConnectIsHeldWhenBIsPushed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		first := &fakeHandupStream{}
		hu := h.st.begin(handup.ID{1}, first, func() {})
		first.breakIt()
		again := &fakeHandupStream{}
		if got, err := h.st.rejoin(handup.ID{1}, again); got != hu || err != nil {
			t.Fatalf("rejoin: %v, %v; want the hand-up in progress", got, err)
		}
		if got := again.messages(t); len(got) != 0 {
			t.Errorf("the rejoin got %q before the connect ended", got)
		}
		b := newFakeStacked("B")
		if err := h.st.push(h.topView(), b, hu); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		b.ends(nil)
		if got, want := again.messages(t), []string{"ANSWER held", "EXIT 0", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		h.finish(t)
	})
}

// A REJOIN during a connect that then fails gets unknown, since §13 has no
// nest after a REJOIN; and a reset of the old stream no longer ends the
// connect: the hand-up is the new stream's (§12.3).
func TestARejoinDuringAConnectThatFailsGetsUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startStack(t)
		first := &fakeHandupStream{}
		aborted := 0
		hu := h.st.begin(handup.ID{1}, first, func() { aborted++ })
		again := &fakeHandupStream{}
		h.st.rejoin(handup.ID{1}, again)
		if h.st.abort(hu, first) || aborted != 0 {
			t.Error("a reset of the old stream ended the connect")
		}
		if !h.st.abort(hu, again) || aborted != 1 {
			t.Error("a reset of the new stream did not end the connect")
		}
		if err := h.st.settle(hu, handup.ReasonConnectFailedCode); err != nil {
			t.Fatal(err)
		}
		if got, want := again.messages(t), []string{"ANSWER unknown", "FIN"}; !slices.Equal(got, want) {
			t.Errorf("A got %q, want %q", got, want)
		}
		if got := first.messages(t); len(got) != 0 {
			t.Errorf("the old stream got %q", got)
		}
		if h.st.abort(hu, again) {
			t.Error("a settled hand-up was ended again")
		}
		h.finish(t)
	})
}

// fakeWindow is a window's painter (Layered): one layer for each session,
// and a record of which layer it showed, in order, and with which marks
// ("remote through jump") it showed it.
type fakeWindow struct {
	mu     sync.Mutex
	shown  *fakeLayer
	shows  []string
	marked []string
	made   int
}

// fakeLayer is one session's layer of a fakeWindow: its frames, and the
// marks its session gave it.
type fakeLayer struct {
	w            *fakeWindow
	name         string
	frames       int
	remote, jump string
	// chain is the whole Jump that SetJump gave (jump.md §14.4).
	chain Jump
}

var (
	_ Layered      = (*fakeLayer)(nil)
	_ RemoteMarker = (*fakeLayer)(nil)
	_ JumpMarker   = (*fakeLayer)(nil)
)

func (l *fakeLayer) Render(*screen.Grid) error {
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	l.frames++
	return nil
}
func (l *fakeLayer) Invalidate()     {}
func (l *fakeLayer) Enter() error    { return nil }
func (l *fakeLayer) Leave() error    { return nil }
func (l *fakeLayer) Resize(int, int) {}

func (l *fakeLayer) SetRemote(host string) {
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	l.remote = host
}

func (l *fakeLayer) SetJump(j Jump) {
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	l.jump, l.chain = j.Mark, j
}

// Layer is a new layer, named L1, L2 and so on.
func (l *fakeLayer) Layer() Layered {
	w := l.w
	w.mu.Lock()
	defer w.mu.Unlock()
	w.made++
	return &fakeLayer{w: w, name: "L" + string(rune('0'+w.made))}
}

func (l *fakeLayer) Show() {
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	l.w.shown = l
	l.w.shows = append(l.w.shows, l.name)
	l.w.marked = append(l.w.marked, l.remote+" through "+l.jump)
}

// showing is the name of the layer the window shows, and every layer it
// showed, in order.
func (w *fakeWindow) showing() (string, []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	name := ""
	if w.shown != nil {
		name = w.shown.name
	}
	return name, slices.Clone(w.shows)
}

// framesOf is how many frames l got.
func (l *fakeLayer) framesOf() int {
	l.w.mu.Lock()
	defer l.w.mu.Unlock()
	return l.frames
}

// In a window each session of the stack draws on a layer of its own, and
// the window shows the top's (jump.md §14.3): a push shows B's layer, A
// goes on drawing into its own hidden one, and B's end shows A's again.
// Nothing reaches the terminal, which only gives the keys and the size.
func TestAWindowShowsTheTopsLayerAndTheOneUnderItAfterAPop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		win := &fakeWindow{}
		a := &fakeLayer{w: win, name: "A"}
		h := &stackHarness{term: newStackTerm(), a: newFakeStacked("A"), done: make(chan error, 1)}
		h.a.paint = a
		h.st = newStack(h.term, nil)
		go func() { h.done <- h.st.run(t.Context(), h.a) }()
		synctest.Wait()
		if name, _ := win.showing(); name != "A" {
			t.Fatalf("the window shows %q, want A", name)
		}

		bLayer := a.Layer().(*fakeLayer)
		b := newFakeStacked("B")
		b.paint = bLayer
		if err := h.pushOn(h.topView(), b, handup.ID{1}, &fakeHandupStream{}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if name, _ := win.showing(); name != "L1" {
			t.Fatalf("after the push the window shows %q, want B's layer", name)
		}
		before := a.framesOf()
		h.a.draw <- struct{}{}
		synctest.Wait()
		if a.framesOf() != before+1 {
			t.Error("A's frame under B did not reach A's own layer")
		}
		if name, _ := win.showing(); name != "L1" {
			t.Errorf("a frame of A under B showed %q", name)
		}

		b.ends(nil)
		name, shows := win.showing()
		if name != "A" || !slices.Equal(shows, []string{"A", "L1", "A"}) {
			t.Errorf("the window shows %q after B's end, and showed %q, want A, and A, B, A", name, shows)
		}
		if got := h.term.written(); got != "" {
			t.Errorf("the terminal got %q from a window's layers", got)
		}
		h.finish(t)
	})
}

// A terminal's painter has no layers: a hand-up's B draws on the terminal,
// through the stack's gate.
func TestATerminalHasNoLayerForB(t *testing.T) {
	if p := layerOf(nil); p != nil {
		t.Errorf("the terminal client got the layer %v", p)
	}
	if p := layerOf(&namePainter{}); p != nil {
		t.Errorf("a painter with no layers gave %v", p)
	}
	win := &fakeWindow{}
	if p, ok := layerOf(&fakeLayer{w: win, name: "A"}).(*fakeLayer); !ok || p.name != "L1" {
		t.Errorf("a window gave %v, want a new layer", p)
	}
}
