package client

import (
	"bytes"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/screen"
)

// partKeys is a keyCoder that cuts each read into parts of one byte,
// sends each in upper case and shows prediction the byte as it came, and
// records the screens it is given.
type partKeys struct {
	mu     sync.Mutex
	frames []string
}

func (p *partKeys) Frame(g *fakeScreen) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.frames = append(p.frames, g.text)
}

func (p *partKeys) Chunk(b []byte) (keyRead, int) {
	return keyRead{send: bytes.ToUpper(b[:1]), view: append([]byte(nil), b[:1]...)}, 1
}

func TestEachPartOfAReadIsAnEventAndPredictionSeesItsView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pr := &fakePredict{}
		kc := &partKeys{}
		h := startKeys(t, pr, kc)
		h.sync.show("$ ")
		synctest.Wait()
		h.term.keys <- []byte("ab")
		synctest.Wait()
		ev := h.input.events
		if len(ev) != 3 || string(ev[1].Keys) != "A" || string(ev[2].Keys) != "B" {
			t.Errorf("events %v", ev)
		}
		if pr.typed != "ab" || !slices.Equal(pr.keys, []uint64{2, 3}) {
			t.Errorf("prediction saw %q as events %v", pr.typed, pr.keys)
		}
		if !slices.Equal(kc.frames, []string{"$ "}) {
			t.Errorf("the coder was given screens %q", kc.frames)
		}
		h.stop(t)
	})
}

// Flow control asks before each part, as it asked before each read
// (ssp.md §10.1): a paused client holds the rest of a read, and reads the
// terminal again only once the rest is gone.
func TestAPausedClientHoldsTheRestOfARead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := startKeys(t, nil, &partKeys{})
		h.paused = true
		h.term.keys <- []byte("abc") // the read already asked for
		synctest.Wait()
		if n := len(h.input.events); n != 2 {
			t.Fatalf("events while paused: %v", h.input.events)
		}
		sent := make(chan struct{})
		go func() { h.term.keys <- []byte("d"); close(sent) }()
		h.paused = false
		h.sync.show("consumed")
		synctest.Wait()
		<-sent
		synctest.Wait()
		var got strings.Builder
		for _, e := range h.input.events[1:] {
			got.Write(e.Keys)
		}
		if got.String() != "ABCD" || len(h.input.events) != 5 {
			t.Errorf("events after resuming: %v", h.input.events)
		}
		h.stop(t)
	})
}

// gridOf is a screen with the program's kitty flags.
func gridOf(flags uint8) *screen.Grid {
	g := screen.NewGrid(1, 1)
	g.Modes.KittyKeyboard = flags
	return g
}

func TestATerminalWithoutKittyKeysHasItsKeysTranslatedForTheProgramsFlags(t *testing.T) {
	k := &gridKeys{}
	r, n := k.Chunk([]byte("\x1b"))
	if string(r.send) != "\x1b" || string(r.view) != "\x1b" || n != 1 {
		t.Errorf("with no screen: sent %q, viewed %q, took %d", r.send, r.view, n)
	}
	k.Frame(gridOf(1))
	r, n = k.Chunk([]byte("\x1b"))
	if string(r.send) != "\x1b[27u" || string(r.view) != "\x1b" || n != 1 {
		t.Errorf("with flags 1: sent %q, viewed %q, took %d", r.send, r.view, n)
	}
	k.Frame(gridOf(0))
	r, _ = k.Chunk([]byte("\x1b"))
	if string(r.send) != "\x1b" {
		t.Errorf("after the program turned kitty keys off: sent %q", r.send)
	}
}

func TestATerminalWithKittyKeysIsForwardedAndPredictionReadsItsText(t *testing.T) {
	k := &gridKeys{local: true}
	k.Frame(gridOf(1 | 8))
	r, n := k.Chunk([]byte("\x1b[97u\x1b[98;1:3u"))
	if string(r.send) != "\x1b[97u\x1b[98;1:3u" || string(r.view) != "a" || n != 14 {
		t.Errorf("sent %q, viewed %q, took %d", r.send, r.view, n)
	}
	k.Frame(gridOf(0))
	r, _ = k.Chunk([]byte("\x1bx"))
	if string(r.send) != "\x1bx" || string(r.view) != "\x1bx" {
		t.Errorf("with flags 0: sent %q, viewed %q", r.send, r.view)
	}
}

func TestOnePartSendsAtMostMaxRead(t *testing.T) {
	k := &gridKeys{}
	k.Frame(gridOf(31))
	in := bytes.Repeat([]byte{0x01}, MaxRead)
	total := 0
	for b := in; len(b) > 0; {
		r, n := k.Chunk(b)
		if len(r.send) > MaxRead || n <= 0 {
			t.Fatalf("sent %d bytes for %d", len(r.send), n)
		}
		total += n
		b = b[n:]
	}
	if total != len(in) {
		t.Errorf("took %d of %d bytes", total, len(in))
	}
}
