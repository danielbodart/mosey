package client

import (
	"testing"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/userinput"
)

// Pending input counts from the lesser of what the server says it consumed
// and what it has acknowledged (ssp.md §10.1): an honest server's
// InputConsumed is the base, and a server that claims to have consumed
// more than it acknowledged cannot shrink the count below the diff SSP
// would send next.
func TestPendingInputCountsFromTheLesserOfConsumedAndAcked(t *testing.T) {
	in := userinput.NewStream()
	for range 10 {
		in.Type(make([]byte, 1000)) // 1 + 2 + 1000 encoded bytes each
	}
	const event = 1003
	for _, c := range []struct {
		name               string
		consumed, ackedLen uint64
		want               int
	}{
		{"nothing consumed or acked", 0, 0, 10 * event},
		{"an honest server consumes behind its acks", 4, 7, 6 * event},
		{"a server claiming more than it acked", 9, 3, 7 * event},
		{"a server claiming more than was ever sent", 1 << 40, 5, 5 * event},
		{"everything consumed", 10, 10, 0},
	} {
		if got := pendingSince(in, c.consumed, c.ackedLen); got != c.want {
			t.Errorf("%s: consumed %d, acked %d: pending %d, want %d", c.name, c.consumed, c.ackedLen, got, c.want)
		}
	}
}

// Flow control's thresholds hold together (ssp.md §10.1): a read started
// below MaxPendingInput can never make a diff past MaxDiffBytes, and
// the stream retains every event a diff from the acknowledged version
// could need.
func TestTheFlowControlBoundsAreConsistent(t *testing.T) {
	const header, resize = 20, 7
	if worst := userinput.MaxPendingInput + 2*userinput.MaxRead + resize + header; worst > userinput.MaxDiffBytes {
		t.Errorf("a diff may be %d bytes, past MaxDiffBytes %d", worst, userinput.MaxDiffBytes)
	}
	if userinput.RetainBytes < 2*userinput.MaxDiffBytes {
		t.Errorf("RetainBytes %d is under twice MaxDiffBytes", userinput.RetainBytes)
	}
}

// The stream layer's largest body is the transport's largest payload:
// channel never imports transport (architecture.md §1), so the two are
// checked to agree here, where both are used.
func TestAChannelBodyIsExactlyATransportPayload(t *testing.T) {
	if channel.MaxBody != transport.MaxPayload {
		t.Errorf("channel.MaxBody %d, transport.MaxPayload %d", channel.MaxBody, transport.MaxPayload)
	}
}

// R3's status line takes the whole top row, in reverse video, and leaves
// the rest of the screen, and the screen it was drawn over, as they were.
func TestTheStatusLineCoversOnlyTheTopRowOfACopy(t *testing.T) {
	g := screen.NewGrid(10, 2)
	for y := range 2 {
		for x := range 10 {
			g.SetCell(x, y, screen.Cell{Text: "a", Width: 1})
		}
	}
	v := statusLine(g, "hi")
	for x := range 10 {
		want := ""
		if x < 2 {
			want = "hi"[x : x+1]
		}
		if c := v.Cell(x, 0); c.Text != want || c.Width != 1 || c.Style.Attrs != screen.Reverse {
			t.Errorf("top row, column %d: %+v", x, c)
		}
		if c := v.Cell(x, 1); c.Text != "a" {
			t.Errorf("second row, column %d: %+v", x, c)
		}
		if c := g.Cell(x, 0); c.Text != "a" {
			t.Errorf("the original's top row changed at %d: %+v", x, c)
		}
	}
	if err := v.Valid(); err != nil {
		t.Errorf("not a valid grid: %v", err)
	}
	if statusLine(nil, "hi") != nil {
		t.Error("a status line over no screen yet")
	}
}

type remotePainter struct {
	Painter
	host string
	set  bool
}

func (p *remotePainter) SetRemote(host string) { p.host, p.set = host, true }

func TestAPainterThatShowsTheRemoteFactGetsTheClientsOwn(t *testing.T) {
	p := &remotePainter{}
	markRemote(p, "dan@blade")
	if !p.set || p.host != "dan@blade" {
		t.Errorf("the painter got set=%v host=%q, want dan@blade", p.set, p.host)
	}
	// A painter that does not show it is left alone.
	markRemote(struct{ Painter }{}, "blade")
}
