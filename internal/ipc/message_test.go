package ipc

import (
	"bytes"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/screen"
)

func key() []byte { return bytes.Repeat([]byte{0xab}, PublicKeySize) }

// examples is one message of every type at each of its bounds.
func examples() []Message {
	line := func(n int) []byte { return append(bytes.Repeat([]byte{'x'}, n-1), '\n') }
	var pal [16]uint32
	for i := range pal {
		pal[i] = 1<<24 | uint32(i)
	}
	colors := Colors{Foreground: 2<<24 | 0xffffff, Background: 1<<24 | 255, Palette: pal, Cursor: 2<<24 | 0x123456}
	return []Message{
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s"},
		Start{Cols: MaxCols, Rows: MaxRows, Port: 65535, Addr: netip.MustParseAddr("192.0.2.1"), ClientPublic: key(), Name: "s"},
		Start{Cols: 80, Rows: 24, Port: 60001, Addr: netip.MustParseAddr("2001:db8::1"), ClientPublic: key(), Name: strings.Repeat("n", MaxSessionName)},
		Start{Cols: 80, Rows: 24, Port: 60001, Addr: netip.MustParseAddr("2001:db8::1"), ClientPublic: key(), Name: strings.Repeat("n", MaxSessionName), ClientHost: strings.Repeat("h", hostname.Max)},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s", ClientHost: "blade"},
		Start{Sessions: true, Cols: 80, Rows: 24, Port: 60001, ClientPublic: key(), Name: "sessions"},
		Sessions{},
		Sessions{Records: []SessionRecord{{Name: "work", State: SessionDetached, Started: 1765600000}, {Name: "a.b_c-1", State: SessionAttached}}},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s", Colors: colors, ClientHost: "blade"},
		Start{Jump: true, Cols: 80, Rows: 24, Port: 60001, Addr: netip.MustParseAddr("192.0.2.1"), ClientPublic: key(), Name: "jump"},
		EmuLink{Generation: 1, Reason: EmuFirst},
		EmuLink{Generation: 2, Reason: EmuSignalled, Status: -31},
		EmuLink{Generation: 0xffffffff, Reason: EmuKilled, Status: 0x7fffffff},
		ShellExit{Status: 0}, ShellExit{Status: -9}, ShellExit{Status: 255},
		AgentConn{},
		UIConn{Origin: OriginUser}, UIConn{Origin: OriginRoot},
		Resume{ClientPublic: key()}, Resume{ClientPublic: key(), ClientHost: "desktop.lan"},
		Resume{ClientPublic: key(), Colors: colors, ClientHost: "desktop.lan"},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("192.168.1.20")},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("2001:db8::1"), Colors: colors, ClientHost: strings.Repeat("h", hostname.Max)},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("127.0.0.1")},
		EmuPaused{Seconds: 1}, EmuPaused{Seconds: MaxEmuPause},
		Root{Root: false}, Root{Root: true},
		Home{}, Home{Home: "/"}, Home{Home: "/home/dan smith/漢"}, Home{Home: "/" + strings.Repeat("h", screen.MaxCwd-1)},
		Init{Cols: 1, Rows: 1, ScrollbackCells: 1},
		Init{Cols: MaxCols, Rows: MaxRows, ScrollbackCells: MaxScrollbackCells, Colors: colors},
		Output{Data: []byte{0}}, Output{Data: bytes.Repeat([]byte{0x1b}, MaxOutput)},
		Resize{Cols: 1, Rows: 1}, Resize{Cols: MaxCols, Rows: MaxRows},
		Flush{},
		Recolor{}, Recolor{Colors: colors},
		Update{}, Update{More: true, Fragment: bytes.Repeat([]byte{1}, MaxFragment)}, Update{Held: true, Fragment: []byte{2}},
		Replies{Data: []byte{0x1b}}, Replies{Data: bytes.Repeat([]byte{'a'}, MaxReplies)},
		Credential{Line: line(1)}, Credential{Line: line(MaxCredentialLine)},
		Exit{Code: ShellExited}, Exit{Code: ExitError, Reason: strings.Repeat("~", MaxExitReason)},
		Exit{Code: NoClient, Reason: " "}, Exit{Code: NoClient},
		Exit{Code: JumpEnded}, Exit{Code: JumpEnded, Reason: "idle"},
		KillEmu{Generation: 1, Why: KillDeadline}, KillEmu{Generation: 0xffffffff, Why: KillViolation},
		Attached{}, Attached{Credential: [8]byte{1, 2}, Peer: netip.MustParseAddrPort("192.0.2.7:1")},
		Attached{Credential: [8]byte{1, 2}, Peer: netip.MustParseAddrPort("127.0.0.1:41234"), Host: "desktop"},
		Attached{Host: "blade"},
		Hangup{},
		HangupIfIdle{}, HangupIfIdle{Credential: [8]byte{1, 2, 3, 4, 5, 6, 7, 8}},
		Reached{Addr: netip.MustParseAddr("192.168.1.20")}, Reached{Addr: netip.MustParseAddr("2001:db8::1")},
		Reached{Addr: netip.MustParseAddr("127.0.0.1")}, Reached{Addr: netip.MustParseAddr("fe80::1")},
		Attached{Peer: netip.MustParseAddrPort("[2001:db8::7]:65535")},
		Detached{},
		FirstOutput{},
		Received{Of: typeAgentConn}, Received{Of: typeUIConn}, Received{Of: typeForwardConn},
		Describe{Progress: screen.NoProgress},
		Describe{Progress: screen.NoProgress, Title: "dan@blade: ~"},
		Describe{State: screen.StatusIdle, Progress: screen.NoProgress, App: "claude"},
		Describe{State: screen.StatusWorking, Progress: 0},
		Describe{State: screen.StatusBlocked, Progress: 100, App: strings.Repeat("a", screen.MaxStatusApp), Title: strings.Repeat("t", screen.MaxTitle)},
		Describe{State: screen.StatusError, Progress: screen.NoProgress, Title: "漢"},
		ClientLine{Line: line(1)}, ClientLine{Line: line(MaxClientLine)},
		Ready{Line: line(MaxCredentialLine)},
		Failed{Text: "x"}, Failed{Text: strings.Repeat(" ", MaxFailed)},
		Forward{ID: 1, Kind: ForwardTCP, Port: 1, Host: "b"},
		Forward{ID: 0xffffffff, Kind: ForwardUDP, Port: 65535, Host: longHost()},
		Forward{ID: 2, Kind: ForwardTCP, Port: 22, Host: "2001:db8::1"},
		Forward{ID: 3, Kind: ForwardTCP, Port: 22, Host: "192.0.2.1"},
		Forward{ID: 4, Kind: ForwardUDP, Port: 60001, Host: "my_host.example."},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("192.0.2.1")},
		ForwardConn{ID: 0xffffffff, Status: ForwardOK, Addr: netip.MustParseAddr("2001:db8::1")},
		ForwardConn{ID: 2, Status: ForwardOK, Addr: netip.MustParseAddr("127.0.0.1")},
		ForwardConn{ID: 3, Status: ForwardNoHost}, ForwardConn{ID: 4, Status: ForwardForbidden},
		ForwardConn{ID: 5, Status: ForwardRefused}, ForwardConn{ID: 6, Status: ForwardUnreachable},
		ForwardConn{ID: 7, Status: ForwardLimit}, ForwardConn{ID: 8, Status: ForwardUnavailable},
	}
}

// longHost is a DNS name of hostname.MaxDestination bytes: labels of 63.
func longHost() string {
	l := strings.Repeat("a", 63)
	h := l + "." + l + "." + l + "." + strings.Repeat("b", 61)
	if len(h) != hostname.MaxDestination {
		panic(len(h))
	}
	return h
}

func roundTrip(t *testing.T, m Message) []byte {
	t.Helper()
	b, err := Marshal(m)
	if err != nil {
		t.Fatalf("Marshal(%#v): %v", m, err)
	}
	r := routes[b[0]]
	got, err := Parse(r.from, r.to, b)
	if err != nil {
		t.Fatalf("Parse(Marshal(%T)): %v", m, err)
	}
	normalise := func(m Message) Message {
		// nil and empty byte slices are the same message.
		switch v := m.(type) {
		case Update:
			if len(v.Fragment) == 0 {
				v.Fragment = nil
			}
			return v
		}
		return m
	}
	if !reflect.DeepEqual(normalise(got), normalise(m)) {
		t.Fatalf("round trip of %T: got %#v", m, got)
	}
	return b
}

func TestEveryTypeRoundTripsAtItsBounds(t *testing.T) {
	for _, m := range examples() {
		roundTrip(t, m)
	}
}

// tailed are the types that take a tail of fields from a later release
// after their own (server.md §2.8, versioning.md §8): attach messages
// whose fields have fixed sizes.
func tailed(t byte) bool { return t == typeHangup || t == typeHangupIfIdle || t == typeReached }

// One byte more or less than a fixed layout, or past a range, is refused,
// but for a type that takes a tail, where a byte more is skipped.
func TestEveryTypeIsRefusedAtLengthPlusOrMinusOne(t *testing.T) {
	for _, m := range examples() {
		b := roundTrip(t, m)
		r := routes[b[0]]
		if tailed(b[0]) {
			got, err := Parse(r.from, r.to, append(append([]byte{}, b...), 0xa5))
			if err != nil || !reflect.DeepEqual(got, m) {
				t.Errorf("%T with a tail: %#v, %v", m, got, err)
			}
		} else if _, err := Parse(r.from, r.to, append(append([]byte{}, b...), 0)); err == nil {
			// Variable-length types accept one more byte unless at the
			// top of their range; those at the top must refuse it.
			if len(b) >= fixedOrMax(b[0]) {
				t.Errorf("%T of %d bytes + 1 accepted", m, len(b))
			}
		}
		if len(b) > 1 {
			if _, err := Parse(r.from, r.to, b[:len(b)-1]); err == nil && len(b) <= fixedOrMin(b[0]) {
				t.Errorf("%T of %d bytes - 1 accepted", m, len(b))
			}
		}
	}
}

// fixedOrMax and fixedOrMin are a type's longest and shortest valid
// message, for the length test.
func fixedOrMax(t byte) int {
	switch t {
	case typeOutput:
		return 1 + MaxOutput
	case typeUpdate:
		return 2 + MaxFragment
	case typeReplies:
		return 1 + MaxReplies
	case typeCredential, typeReady:
		return 1 + MaxCredentialLine
	case typeExit:
		return 2 + MaxExitReason
	case typeClientLine:
		return 1 + MaxClientLine
	case typeFailed:
		return 1 + MaxFailed
	case typeHome:
		return 1 + screen.MaxCwd
	case typeDescribe:
		return 1 + MaxDescribe
	case typeStart:
		return 27 + PublicKeySize + MaxSessionName + colorsSize + hostname.Max
	}
	return 0
}

func fixedOrMin(t byte) int {
	switch t {
	case typeOutput, typeReplies, typeCredential, typeReady, typeClientLine, typeFailed:
		return 2
	case typeUpdate, typeExit:
		return 2
	case typeHome:
		return 1
	case typeDescribe:
		return 1 + describeHead
	case typeStart:
		return 9 + PublicKeySize + colorsSize
	}
	return 1 << 20
}

func TestFieldsOutOfRangeAreRefused(t *testing.T) {
	bad := []Message{
		Start{Cols: 0, Rows: 1, Port: 1, ClientPublic: key(), Name: "s"},
		Start{Cols: MaxCols + 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: MaxRows + 1, Port: 1, ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 0, ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key()[1:], Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, Addr: netip.MustParseAddr("0.0.0.0"), ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, Addr: netip.MustParseAddr("::"), ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, Addr: netip.MustParseAddr("::ffff:192.0.2.1"), ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, Addr: netip.MustParseAddr("224.0.0.1"), ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, Addr: netip.MustParseAddr("255.255.255.255"), ClientPublic: key(), Name: "s"},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key()},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: strings.Repeat("n", MaxSessionName+1)},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "a b"},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "a\x1b"},
		EmuLink{Generation: 0, Reason: EmuFirst},
		EmuLink{Generation: 1, Reason: EmuExited},
		EmuLink{Generation: 2, Reason: EmuFirst},
		EmuLink{Generation: 1, Reason: EmuFirst, Status: 1},
		EmuLink{Generation: 2, Reason: EmuKilled + 1},
		EmuPaused{Seconds: 0}, EmuPaused{Seconds: MaxEmuPause + 1},
		Init{Cols: 0, Rows: 1, ScrollbackCells: 1},
		Init{Cols: 1, Rows: 1, ScrollbackCells: 0},
		Init{Cols: 1, Rows: 1, ScrollbackCells: MaxScrollbackCells + 1},
		Init{Cols: 1, Rows: 1, ScrollbackCells: 1, Colors: Colors{Foreground: 1}},
		Init{Cols: 1, Rows: 1, ScrollbackCells: 1, Colors: Colors{Background: 1<<24 | 256}},
		Init{Cols: 1, Rows: 1, ScrollbackCells: 1, Colors: Colors{Palette: [16]uint32{15: 3 << 24}}},
		Recolor{Colors: Colors{Foreground: 1}}, Recolor{Colors: Colors{Palette: [16]uint32{0: 2<<24 | 1<<24}}}, Recolor{Colors: Colors{Cursor: 1}},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s", Colors: Colors{Background: 4 << 24}},
		Resume{ClientPublic: key(), Colors: Colors{Palette: [16]uint32{7: 0xff}}},
		Output{}, Output{Data: make([]byte, MaxOutput+1)},
		Resize{Cols: 1, Rows: 0},
		Update{More: true, Held: true},
		Update{Fragment: make([]byte, MaxFragment+1)},
		Replies{}, Replies{Data: make([]byte, MaxReplies+1)},
		Credential{}, Credential{Line: []byte("no newline")},
		Credential{Line: append(make([]byte, MaxCredentialLine), '\n')},
		Resume{ClientPublic: key()[1:]}, Resume{ClientPublic: append(key(), 0)},
		Resume{ClientPublic: key(), ClientHost: "bad_name"},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("0.0.0.0")},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("::ffff:192.0.2.1")},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("224.0.0.1")},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("ff02::1")},
		Resume{ClientPublic: key(), Addr: netip.MustParseAddr("255.255.255.255")},
		Reached{}, Reached{Addr: netip.MustParseAddr("::")}, Reached{Addr: netip.MustParseAddr("0.0.0.0")},
		Reached{Addr: netip.MustParseAddr("::ffff:192.0.2.1")},
		Reached{Addr: netip.MustParseAddr("224.0.0.1")}, Reached{Addr: netip.MustParseAddr("ff02::1")},
		Reached{Addr: netip.MustParseAddr("255.255.255.255")},
		Resume{ClientPublic: key(), ClientHost: strings.Repeat("h", hostname.Max+1)},
		Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s", ClientHost: "-x"},
		Attached{Peer: netip.MustParseAddrPort("192.0.2.7:1"), Host: "a\x1b"},
		Attached{Peer: netip.MustParseAddrPort("192.0.2.7:0")},
		Attached{Peer: netip.MustParseAddrPort("0.0.0.0:1")},
		Attached{Peer: netip.MustParseAddrPort("[::ffff:192.0.2.1]:1")},
		Exit{Code: 0}, Exit{Code: 2}, Exit{Code: 4}, Exit{Code: 7}, Exit{Code: ShellExited, Reason: "a\nb"},
		Exit{Code: ShellExited, Reason: strings.Repeat("x", MaxExitReason+1)},
		KillEmu{Generation: 0, Why: KillDeadline}, KillEmu{Generation: 1, Why: 0}, KillEmu{Generation: 1, Why: 3},
		ClientLine{Line: append(make([]byte, MaxClientLine), '\n')},
		Failed{}, Failed{Text: "tab\t"}, Failed{Text: strings.Repeat("x", MaxFailed+1)},
		Forward{ID: 1, Kind: 0, Port: 22, Host: "b"}, Forward{ID: 1, Kind: 3, Port: 22, Host: "b"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 0, Host: "b"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: longHost() + "c"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "a b"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "-b"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "."},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "[::1]"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "fe80::1%eth0"},
		Forward{ID: 1, Kind: ForwardTCP, Port: 22, Host: "b\x1b"},
		UIConn{Origin: OriginRoot + 1}, UIConn{Origin: 0xff},
		ForwardConn{ID: 1, Status: ForwardUnavailable + 1},
		ForwardConn{ID: 1, Status: ForwardOK},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("0.0.0.0")},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("::")},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("::ffff:192.0.2.1")},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("224.0.0.1")},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("ff02::1")},
		ForwardConn{ID: 1, Status: ForwardOK, Addr: netip.MustParseAddr("255.255.255.255")},
		ForwardConn{ID: 1, Status: ForwardNoHost, Addr: netip.MustParseAddr("192.0.2.1")},
	}
	for _, m := range bad {
		if b, err := Marshal(m); err == nil {
			t.Errorf("Marshal(%T) = %x, want a refusal", m, b[:min(len(b), 16)])
		}
	}
}

func TestReservedBitsAreRefused(t *testing.T) {
	start, _ := Marshal(Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s"})
	start[1] = 4 // bit 0 is a jump session, bit 1 a sessions session; the rest are reserved
	update := []byte{typeUpdate, 1 << 2}
	family, _ := Marshal(Start{Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "s"})
	family[8] = 5
	for _, b := range [][]byte{start, update, family} {
		r := routes[b[0]]
		if _, err := Parse(r.from, r.to, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("Parse(%x...) = %v", b[:min(len(b), 10)], err)
		}
	}
}

// Root is one byte, 0 or 1 (server.md §3.3): a 2, a missing byte or a
// trailing one is refused, never read as true.
func TestARootOtherThanOneByteOfZeroOrOneIsRefused(t *testing.T) {
	for _, b := range [][]byte{{typeRoot, 2}, {typeRoot, 0xff}, {typeRoot}, {typeRoot, 1, 0}} {
		if m, err := Parse(Spawner, Proto, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("Parse(% x) = %v, %v", b, m, err)
		}
	}
}

// Home is an absolute path through screen.ValidHome, or empty (server.md
// §3.3): a relative one, a control, invalid UTF-8 or one over MaxCwd is
// refused, and the spawner cannot send one either.
func TestAHomeOutsideTheAllowListIsRefused(t *testing.T) {
	for _, home := range []string{"home/dan", "/a\x1bb", "/a\u009bb", "/\xff", "/a\u202eb", "/" + strings.Repeat("h", screen.MaxCwd)} {
		b := append([]byte{typeHome}, home...)
		if m, err := Parse(Spawner, Proto, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("Parse(%q) = %v, %v", b, m, err)
		}
		if _, err := Marshal(Home{Home: home}); err == nil {
			t.Errorf("Marshal(%q) sent it", home)
		}
	}
}

// Describe carries only what the greeting can (server.md §3.3): a state
// of the protocol, a progress only for working or blocked, an app on its
// grammar and only with a state, and a title through the allow-list.
// The spawner is not sandboxed, so proto can send no other, and the
// spawner would refuse it.
func TestADescribeOutsideItsRulesIsRefused(t *testing.T) {
	for name, m := range map[string]Describe{
		"state 6":                {State: 6, Progress: screen.NoProgress},
		"progress with no state": {Progress: 40},
		"progress for done":      {State: screen.StatusDone, Progress: 40},
		"progress 101":           {State: screen.StatusWorking, Progress: 101},
		"an app with no state":   {Progress: screen.NoProgress, App: "cargo"},
		"an app with a space":    {State: screen.StatusIdle, Progress: screen.NoProgress, App: "a b"},
		"an app over 32":         {State: screen.StatusIdle, Progress: screen.NoProgress, App: strings.Repeat("a", screen.MaxStatusApp+1)},
		"an escape in the title": {Progress: screen.NoProgress, Title: "a\x1b]0;x\x07"},
		"a bidi in the title":    {Progress: screen.NoProgress, Title: "a\u202eb"},
		"a title not utf-8":      {Progress: screen.NoProgress, Title: "\xff"},
		"a title over 256":       {Progress: screen.NoProgress, Title: strings.Repeat("t", screen.MaxTitle+1)},
	} {
		b := append([]byte{typeDescribe, byte(m.State), m.Progress, byte(len(m.App))}, m.App...)
		b = append(b, m.Title...)
		if got, err := Parse(Proto, Spawner, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: Parse(%q) = %v, %v", name, b, got, err)
		}
		if _, err := Marshal(m); err == nil {
			t.Errorf("%s: Marshal sent it", name)
		}
	}
	// An app length past the end of the message.
	if _, err := Parse(Proto, Spawner, []byte{typeDescribe, 1, screen.NoProgress, 5, 'a'}); !errors.Is(err, ErrMalformed) {
		t.Errorf("an app past the end: %v", err)
	}
}

// Each Conn accepts only its own peer's types: the spawner never even
// parses an Update.
func TestATypeFromTheWrongPeerIsRefused(t *testing.T) {
	peers := []Peer{Launcher, Spawner, Proto, Emu, ForwardRole}
	for _, m := range examples() {
		b, _ := Marshal(m)
		r := routes[b[0]]
		for _, from := range peers {
			for _, to := range peers {
				_, err := Parse(from, to, b)
				if (from == r.from && to == r.to) != (err == nil) {
					t.Errorf("%T from %s to %s: %v", m, from, to, err)
				}
			}
		}
	}
}

func TestUnknownTypesAndTheRetiredExitCodeAreRefused(t *testing.T) {
	for _, typ := range []byte{0x00, 0x08, 0x14, 0x22, 0x35, 0xff} {
		for _, from := range []Peer{Launcher, Spawner, Proto, Emu} {
			for _, to := range []Peer{Launcher, Spawner, Proto, Emu} {
				if _, err := Parse(from, to, []byte{typ, 0, 0, 0, 0}); err == nil {
					t.Errorf("type %#02x accepted from %s to %s", typ, from, to)
				}
			}
		}
	}
}

func TestAMessageOverMaxMessageIsRefusedNotCut(t *testing.T) {
	b := append([]byte{typeUpdate, 0}, make([]byte, MaxMessage-1)...)
	if _, err := Parse(Emu, Proto, b); !errors.Is(err, ErrMalformed) {
		t.Fatalf("Parse of %d bytes: %v", len(b), err)
	}
}

// The attach protocol is open (server.md §2.8, versioning.md §3): between
// a launcher and a spawner a type of 0x48 to 0x4F this build does not
// know is skipped, one of 0x45 to 0x47 is refused, and neither is
// skipped between any other peers, whose IPC is closed.
func TestAnUnknownAttachMessageIsSkippedOnlyWhenItMayBe(t *testing.T) {
	for typ := byte(0x45); typ <= 0x4f; typ++ {
		if _, known := routes[typ]; known {
			continue
		}
		for _, ends := range [][2]Peer{{Launcher, Spawner}, {Spawner, Launcher}} {
			_, err := Parse(ends[0], ends[1], []byte{typ, 1, 2, 3})
			if typ >= 0x48 && !errors.Is(err, ErrSkipped) || typ < 0x48 && !errors.Is(err, ErrMalformed) {
				t.Errorf("%#02x from %s to %s: %v", typ, ends[0], ends[1], err)
			}
		}
		if _, err := Parse(Proto, Spawner, []byte{typ}); !errors.Is(err, ErrMalformed) {
			t.Errorf("%#02x from proto: %v", typ, err)
		}
	}
	for _, typ := range []byte{0x58, 0x08, 0xc8} {
		if _, err := Parse(Launcher, Spawner, []byte{typ}); !errors.Is(err, ErrMalformed) {
			t.Errorf("%#02x is outside the attach range: %v", typ, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, m := range examples() {
		b, _ := Marshal(m)
		if len(b) < 4096 {
			f.Add(b)
		}
	}
	peers := []Peer{Launcher, Spawner, Proto, Emu, ForwardRole}
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, from := range peers {
			for _, to := range peers {
				m, err := Parse(from, to, b)
				if errors.Is(err, ErrSkipped) {
					// Only an unknown, ignorable attach type between a
					// launcher and a spawner (server.md §2.8).
					if !skippable(from, to, b[0]) || b[0] < 0x48 || b[0] > 0x4f {
						t.Fatalf("skipped %x from %s to %s", b, from, to)
					}
					continue
				}
				if err != nil {
					if !errors.Is(err, ErrMalformed) {
						t.Fatalf("refusal not ErrMalformed: %v", err)
					}
					continue
				}
				again, err := Marshal(m)
				if err != nil {
					t.Fatalf("accepted %x but cannot re-marshal: %v", b, err)
				}
				// A type that takes a tail re-marshals without it.
				if !bytes.Equal(again, b) && !(tailed(b[0]) && bytes.HasPrefix(b, again)) {
					t.Fatalf("accepted %x, re-marshals to %x", b, again)
				}
			}
		}
	})
}

// Exit's codes are 1, 3, 5 and 6 (server.md §3.3): 2 and 4 were retired,
// and 6 is a jump session's end.
func TestExitCodesAreOnlyTheAssignedOnes(t *testing.T) {
	for code := range 256 {
		_, err := Parse(Proto, Spawner, []byte{typeExit, byte(code)})
		want := code == 1 || code == 3 || code == 5 || code == 6
		if (err == nil) != want {
			t.Errorf("Exit code %d: %v", code, err)
		}
	}
}

// Reached is an attach message a spawner may ignore (server.md §2.8): a
// spawner of a release before it, whose routes lack it, skips it, so a
// launcher can send it to any session of attach protocol 1.
func TestReachedIsAnAttachMessageAnOlderSpawnerSkips(t *testing.T) {
	b, err := Marshal(Reached{Addr: netip.MustParseAddr("192.168.1.20")})
	if err != nil {
		t.Fatal(err)
	}
	r := routes[typeReached]
	delete(routes, typeReached)
	defer func() { routes[typeReached] = r }()
	if m, err := Parse(Launcher, Spawner, b); !errors.Is(err, ErrSkipped) {
		t.Errorf("a spawner without Reached: %v, %v", m, err)
	}
}

// A Reached whose family byte says none carries no address: a launcher
// with none sends no Reached, so the spawner refuses it rather than read
// it as "advertise nothing".
func TestAReachedWithNoAddressIsRefused(t *testing.T) {
	for _, b := range [][]byte{{typeReached}, {typeReached, 0}, {typeReached, 0, 1, 2}, {typeReached, 4, 10, 0, 0}} {
		if m, err := Parse(Launcher, Spawner, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("Parse(% x) = %v, %v", b, m, err)
		}
	}
}

// Received names only a message that carries an fd proto keeps
// (server.md §3.3): every other type in it is refused, and ReceivedFor
// gives one for exactly those messages.
func TestReceivedNamesOnlyAMessageWhoseFDProtoKeeps(t *testing.T) {
	for of := range 256 {
		_, err := Parse(Proto, Spawner, []byte{typeReceived, byte(of)})
		want := of == typeAgentConn || of == typeUIConn || of == typeForwardConn
		if (err == nil) != want {
			t.Errorf("Received of %#02x: %v", of, err)
		}
	}
	for _, m := range examples() {
		r, ok := ReceivedFor(m)
		want := fdCount(m) == 1 && m.typ() != typeEmuLink && m.typ() != typeStart
		if ok != want || ok && r.Of != m.typ() {
			t.Errorf("ReceivedFor(%T) = %+v, %v", m, r, ok)
		}
	}
}
