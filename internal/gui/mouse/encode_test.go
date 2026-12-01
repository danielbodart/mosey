package mouse

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

var (
	clicks    = screen.Modes{Mouse: screen.MouseClicks}
	drag      = screen.Modes{Mouse: screen.MouseDrag}
	all       = screen.Modes{Mouse: screen.MouseAll}
	clicksSGR = screen.Modes{Mouse: screen.MouseClicks, MouseEncoding: screen.MouseSGR}
	dragSGR   = screen.Modes{Mouse: screen.MouseDrag, MouseEncoding: screen.MouseSGR}
	allSGR    = screen.Modes{Mouse: screen.MouseAll, MouseEncoding: screen.MouseSGR}
)

func TestMouseReportingIsOffByDefault(t *testing.T) {
	var m screen.Modes
	for _, e := range []Event{
		{Kind: Press, Button: Left},
		{Kind: Release, Button: Left},
		{Kind: Press, Button: WheelUp},
		{Kind: Motion, Button: Left},
		{Kind: Motion},
	} {
		if b := Encode(m, e); b != nil {
			t.Errorf("%+v sends %q with mouse reporting off", e, b)
		}
	}
	if Route(m, 0) != Local {
		t.Error("a click goes to the program with mouse reporting off")
	}
}

func TestTheDefaultEncodingIsXtermsNormalTracking(t *testing.T) {
	cases := []struct {
		name string
		m    screen.Modes
		e    Event
		want string
	}{
		{"left press at the origin", clicks, Event{Kind: Press, Button: Left}, "\x1b[M !!"},
		{"middle press", clicks, Event{Kind: Press, Button: Middle, Col: 1, Row: 2}, "\x1b[M!\"#"},
		{"Ctrl+right press", clicks, Event{Kind: Press, Button: Right, Mod: Ctrl, Col: 9, Row: 4}, "\x1b[M2*%"},
		{"Alt+Shift+left press", clicks, Event{Kind: Press, Button: Left, Mod: Alt | Shift}, "\x1b[M,!!"},
		{"a release does not say which button", clicks, Event{Kind: Release, Button: Right}, "\x1b[M#!!"},
		{"Ctrl release", clicks, Event{Kind: Release, Button: Left, Mod: Ctrl}, "\x1b[M3!!"},
		{"wheel up", clicks, Event{Kind: Press, Button: WheelUp}, "\x1b[M`!!"},
		{"wheel down", clicks, Event{Kind: Press, Button: WheelDown}, "\x1b[Ma!!"},
		{"wheel left", clicks, Event{Kind: Press, Button: WheelLeft}, "\x1b[Mb!!"},
		{"wheel right", clicks, Event{Kind: Press, Button: WheelRight}, "\x1b[Mc!!"},
		{"back", clicks, Event{Kind: Press, Button: Back}, "\x1b[M\xa0!!"},
		{"forward", clicks, Event{Kind: Press, Button: Forward}, "\x1b[M\xa1!!"},
		{"drag with left", drag, Event{Kind: Motion, Button: Left, Col: 3}, "\x1b[M@$!"},
		{"drag with right", all, Event{Kind: Motion, Button: Right}, "\x1b[MB!!"},
		{"move with no button", all, Event{Kind: Motion}, "\x1b[MC!!"},
		{"the last column that fits", clicks, Event{Kind: Press, Button: Left, Col: 222, Row: 222}, "\x1b[M \xff\xff"},
	}
	for _, c := range cases {
		if got := Encode(c.m, c.e); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSGREncodingIsXtermsMode1006(t *testing.T) {
	cases := []struct {
		name string
		m    screen.Modes
		e    Event
		want string
	}{
		{"left press", clicksSGR, Event{Kind: Press, Button: Left}, "\x1b[<0;1;1M"},
		{"a release keeps its button", clicksSGR, Event{Kind: Release, Button: Right, Col: 4, Row: 6}, "\x1b[<2;5;7m"},
		{"Alt+middle press", clicksSGR, Event{Kind: Press, Button: Middle, Mod: Alt}, "\x1b[<9;1;1M"},
		{"Ctrl+Shift+left press", clicksSGR, Event{Kind: Press, Button: Left, Mod: Ctrl | Shift}, "\x1b[<20;1;1M"},
		{"wheel down", clicksSGR, Event{Kind: Press, Button: WheelDown, Col: 79, Row: 23}, "\x1b[<65;80;24M"},
		{"wheel right", clicksSGR, Event{Kind: Press, Button: WheelRight}, "\x1b[<67;1;1M"},
		{"back", clicksSGR, Event{Kind: Press, Button: Back}, "\x1b[<128;1;1M"},
		{"forward release", clicksSGR, Event{Kind: Release, Button: Forward}, "\x1b[<129;1;1m"},
		{"drag with right", dragSGR, Event{Kind: Motion, Button: Right, Col: 2}, "\x1b[<34;3;1M"},
		{"move with no button", allSGR, Event{Kind: Motion, Col: 1, Row: 1}, "\x1b[<35;2;2M"},
		{"far past 223", clicksSGR, Event{Kind: Press, Button: Left, Col: 999, Row: 4999}, "\x1b[<0;1000;5000M"},
	}
	for _, c := range cases {
		if got := Encode(c.m, c.e); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAPositionPast223IsNotSentInTheDefaultEncoding(t *testing.T) {
	for _, e := range []Event{
		{Kind: Press, Button: Left, Col: 223},
		{Kind: Press, Button: Left, Row: 223},
		{Kind: Release, Button: Left, Col: 1 << 40},
	} {
		if b := Encode(clicks, e); b != nil {
			t.Errorf("%+v sends %q; the default encoding cannot express it", e, b)
		}
	}
}

func TestANegativePositionIsNeverSent(t *testing.T) {
	for _, m := range []screen.Modes{all, allSGR} {
		for _, e := range []Event{{Kind: Press, Button: Left, Col: -1}, {Kind: Motion, Row: -1}} {
			if b := Encode(m, e); b != nil {
				t.Errorf("%+v sends %q", e, b)
			}
		}
	}
}

func TestEachModeSendsOnlyTheEventsItAsksFor(t *testing.T) {
	press := Event{Kind: Press, Button: Left}
	release := Event{Kind: Release, Button: Left}
	dragMove := Event{Kind: Motion, Button: Left}
	hover := Event{Kind: Motion}
	cases := []struct {
		mode screen.MouseMode
		e    Event
		want bool
	}{
		{screen.MouseClicks, press, true},
		{screen.MouseClicks, release, true},
		{screen.MouseClicks, dragMove, false},
		{screen.MouseClicks, hover, false},
		{screen.MouseDrag, dragMove, true},
		{screen.MouseDrag, hover, false},
		{screen.MouseAll, dragMove, true},
		{screen.MouseAll, hover, true},
	}
	for _, c := range cases {
		if got := Wants(c.mode, c.e); got != c.want {
			t.Errorf("mode %d, %+v: %v, want %v", c.mode, c.e, got, c.want)
		}
	}
}

func TestAWheelStepHasNoRelease(t *testing.T) {
	for _, m := range []screen.Modes{clicks, clicksSGR} {
		if b := Encode(m, Event{Kind: Release, Button: WheelUp}); b != nil {
			t.Errorf("a wheel release sends %q", b)
		}
	}
}

func TestAnUnknownModeOrEncodingSendsNothing(t *testing.T) {
	e := Event{Kind: Press, Button: Left}
	if b := Encode(screen.Modes{Mouse: screen.MouseAll + 1}, e); b != nil {
		t.Errorf("an unknown mode sends %q", b)
	}
	if b := Encode(screen.Modes{Mouse: screen.MouseClicks, MouseEncoding: screen.MouseSGR + 1}, e); b != nil {
		t.Errorf("an unknown encoding sends %q", b)
	}
	if b := Encode(clicks, Event{Kind: Press, Button: Forward + 1}); b != nil {
		t.Errorf("an unknown button sends %q", b)
	}
}
