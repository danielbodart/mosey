package server

import (
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
)

// recolorAnswer answers a Recolor with replies, and anything else
// honestly with none.
func recolorAnswer(replies string) answerFunc {
	return func(f *fakeEmu, req ipc.Message) []ipc.Message {
		if _, ok := req.(ipc.Recolor); ok && replies != "" {
			return []ipc.Message{ipc.Replies{Data: []byte(replies)}, f.update()}
		}
		return honest("")(f, req)
	}
}

// nextReq is the fake's next request other than Init.
func nextReq(t *testing.T, f *fakeEmu) ipc.Message {
	t.Helper()
	for {
		select {
		case m := <-f.reqs:
			if _, ok := m.(ipc.Init); !ok {
				return m
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no request reached emu")
			return nil
		}
	}
}

// A new client's colours reach emu as one Recolor (G7, server.md §3.3),
// and its one colour-scheme notice passes the reply allowance; a second
// token is over it and is dropped.
func TestSetColorsSendsRecolorAndPassesOneNotice(t *testing.T) {
	h := newEmuHarness(t, 20, 5)
	f := h.link(ipc.EmuFirst, recolorAnswer("\x1b[?997;2n\x1b[?997;1n"))
	light := screen.Colors{Background: screen.RGB(0xfa, 0xfa, 0xfa)}
	h.e.SetColors(light)
	m, ok := nextReq(t, f).(ipc.Recolor)
	if !ok || colorsFromIPC(m.Colors) != light {
		t.Fatalf("emu was sent %#v, not the colours", m)
	}
	if r := string(h.e.TakeReplies()); r != "\x1b[?997;2n" {
		t.Errorf("replies %q, want the one notice", r)
	}
	h.wantNoKill()
}

// The colours emu already has are not sent again: the first client's
// came in Init.
func TestSetColorsWithTheSameColoursSendsNothing(t *testing.T) {
	h := newEmuHarness(t, 20, 5)
	f := h.link(ipc.EmuFirst, honest(""))
	h.e.SetColors(screen.Colors{})
	h.e.Write([]byte("x"))
	if _, ok := nextReq(t, f).(ipc.Output); !ok {
		t.Fatal("the same colours were sent again")
	}
}

// While emu is down SetColors does not wait: it records the colours, and
// the next emu's Init carries them, so a rebuilt emu answers as the old
// one did (server.md §3.3).
func TestColoursSetWhileEmuIsDownGoToTheNextInit(t *testing.T) {
	h := newEmuHarness(t, 20, 5)
	dark := screen.Colors{Foreground: screen.RGB(0xd4, 0xd4, 0xd4)}
	done := make(chan struct{})
	go func() { h.e.SetColors(dark); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SetColors waited for an emu")
	}
	f := h.link(ipc.EmuFirst, honest(""))
	select {
	case m := <-f.reqs:
		if init, ok := m.(ipc.Init); !ok || colorsFromIPC(init.Colors) != dark {
			t.Fatalf("the first request was %#v, not an Init with the colours", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no Init")
	}
}

// Proto keeps the colours of the newest MaxColorCredentials credentials
// only, so a session resumed many times holds a bounded few.
func TestCredentialColoursKeepOnlyTheNewest(t *testing.T) {
	var cc credentialColors
	for i := range MaxColorCredentials + 2 {
		cc.put([8]byte{byte(i)}, screen.Colors{Background: screen.RGB(uint8(i), 0, 0)})
	}
	for i := range 2 {
		if _, ok := cc.get([8]byte{byte(i)}); ok {
			t.Errorf("credential %d's colours are still kept", i)
		}
	}
	for i := 2; i < MaxColorCredentials+2; i++ {
		if c, ok := cc.get([8]byte{byte(i)}); !ok || c.Background != screen.RGB(uint8(i), 0, 0) {
			t.Errorf("credential %d's colours are %+v, %v", i, c, ok)
		}
	}
	if len(cc.ids) != MaxColorCredentials || len(cc.by) != MaxColorCredentials {
		t.Errorf("%d ids and %d colours kept", len(cc.ids), len(cc.by))
	}
}

// Colours cross IPC unchanged, each a screen.Color value.
func TestColoursRoundTripThroughIPC(t *testing.T) {
	c := screen.Colors{Foreground: screen.RGB(1, 2, 3), Background: screen.Palette(4)}
	c.Palette[15] = screen.RGB(0xff, 0, 0xff)
	if got := colorsFromIPC(colorsToIPC(c)); got != c {
		t.Fatalf("%+v came back as %+v", c, got)
	}
}
