package handshake

import (
	"errors"
	"slices"
	"testing"
)

// The hellos of jump.md §4.1 and transport.md §3.6: what this build's
// client offers on a terminal connection, on a jump connection and on a
// connection through a jump host, and what a terminal server and a jump
// server offer. terminalServer is the server of the UI slice, with ui
// (transport.md §4.4); noUIServer is one without it.
var (
	jumpHello = Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelDirectTCP, ChannelDirectUDP}}
	// fullTerminal is the largest hello of this build: every channel type,
	// ui included (a client with a renderer, ui.md §3.4), and the one
	// feature.
	fullTerminal = Hello{Protocol: ProtocolVersion,
		Channels: []ChannelType{ChannelTerminal, ChannelAgent, ChannelDirectTCP, ChannelDirectUDP, ChannelHandup, ChannelUI},
		Features: []Feature{FeatureJumped}}
	terminalServer = Hello{Protocol: ProtocolVersion,
		Channels: []ChannelType{ChannelTerminal, ChannelAgent, ChannelDirectTCP, ChannelDirectUDP, ChannelHandup, ChannelUI},
		Features: []Feature{FeatureJumped}}
	noUIServer = Hello{Protocol: ProtocolVersion,
		Channels: []ChannelType{ChannelTerminal, ChannelAgent, ChannelDirectTCP, ChannelDirectUDP, ChannelHandup},
		Features: []Feature{FeatureJumped}}
	jumpServer = Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelDirectTCP, ChannelDirectUDP}, Features: []Feature{FeatureJumped}}
)

// helloExchange runs msg1 and msg2 between a client offering client and a
// server offering server. It returns the server's refusal, or the
// client's, or the two hellos.
func helloExchange(t *testing.T, server, client Hello) (answer Hello, p *Pending, serverErr, clientErr error) {
	t.Helper()
	w := newWorldServing(t, server)
	i, err := NewInitiator(w.cred, w.key, client, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer i.Wipe()
	before := w.snapshot()
	msg2, p, err := w.resp.ReadMsg1(i.Msg1())
	if err != nil {
		if !w.snapshot().equal(before) || len(w.drawn) != 0 {
			t.Errorf("a refused hello (%v) left state behind", err)
		}
		return Hello{}, nil, err, nil
	}
	_, answer, err = i.ReadMsg2(msg2)
	return answer, p, nil, err
}

func TestAJumpHelloIsAcceptedByAJumpServer(t *testing.T) {
	answer, p, serr, cerr := helloExchange(t, jumpServer, jumpHello)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if !slices.Equal(answer.Channels, jumpHello.Channels) || len(answer.Features) != 0 {
		t.Errorf("the jump server answered %+v", answer)
	}
	if !slices.Equal(p.Answer.Channels, answer.Channels) || p.Version != ProtocolVersion {
		t.Errorf("the pending records %+v at version %d, the client read %+v", p.Answer, p.Version, answer)
	}
}

func TestAJumpHelloIsRefusedByATerminalServer(t *testing.T) {
	for _, server := range []Hello{terminalOnly, terminalyAgent, terminalServer} {
		if _, _, serr, _ := helloExchange(t, server, jumpHello); !errors.Is(serr, ErrIncompatible) {
			t.Errorf("a terminal server %v took a jump hello: %v", server.Channels, serr)
		}
	}
}

func TestATerminalHelloIsRefusedByAJumpServer(t *testing.T) {
	for _, client := range []Hello{terminalOnly, terminalyAgent, fullTerminal} {
		if _, _, serr, _ := helloExchange(t, jumpServer, client); !errors.Is(serr, ErrIncompatible) {
			t.Errorf("a jump server took a terminal hello %v: %v", client.Channels, serr)
		}
	}
}

func TestATerminalHelloIsAcceptedByATerminalServer(t *testing.T) {
	answer, _, serr, cerr := helloExchange(t, terminalServer, terminalyAgent)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if !slices.Equal(answer.Channels, terminalyAgent.Channels) || len(answer.Features) != 0 {
		t.Errorf("the terminal server answered %+v", answer)
	}
}

// A jump server needs both forwarding types from the client (jump.md
// §4.1): a hello with one, built as a buggy client would, is refused.
func TestAJumpServerRefusesAHelloWithOneForwardingType(t *testing.T) {
	w := newWorldServing(t, jumpServer)
	half := Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelDirectTCP}}
	msg1, st, err := buildMsg1(&w.cred, w.key.PublicKey(), MarshalHello(half), 1)
	st.wipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.resp.ReadMsg1(msg1); !errors.Is(err, ErrIncompatible) {
		t.Errorf("got %v", err)
	}
	if len(w.drawn) != 0 {
		t.Error("a refused hello drew an index")
	}
}

// The client of a jump connection refuses an answer without both
// forwarding types with ErrNoForwarding, which the client words as "A's
// mosey does not offer forwarding" (jump.md §9).
func TestAJumpClientRefusesAnAnswerWithoutForwarding(t *testing.T) {
	for _, answer := range []Hello{
		{Protocol: 1, Channels: []ChannelType{ChannelDirectTCP}},
		{Protocol: 1, Channels: []ChannelType{ChannelDirectUDP}},
	} {
		if err := answer.agrees(jumpHello); !errors.Is(err, ErrNoForwarding) || !errors.Is(err, ErrIncompatible) {
			t.Errorf("%v: %v", answer.Channels, err)
		}
	}
	if err := terminalOnly.agrees(jumpHello); !errors.Is(err, ErrIncompatible) {
		t.Errorf("a terminal answer to a jump hello: %v", err)
	}
}

// A client through a jump host offers jumped; a server that knows it
// answers with it, and one that does not is refused by the client with
// ErrNotJumped (jump.md §7.3).
func TestAClientThroughAJumpHostNeedsJumpedInTheAnswer(t *testing.T) {
	through := Hello{Protocol: ProtocolVersion, Channels: terminalyAgent.Channels, Features: []Feature{FeatureJumped}}
	answer, p, serr, cerr := helloExchange(t, terminalServer, through)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if !answer.Understands(FeatureJumped) || !p.Answer.Understands(FeatureJumped) {
		t.Errorf("a server that knows jumped answered %+v", answer)
	}

	older := Hello{Protocol: ProtocolVersion, Channels: terminalyAgent.Channels}
	if _, _, serr, cerr := helloExchange(t, older, through); serr != nil || !errors.Is(cerr, ErrNotJumped) || !errors.Is(cerr, ErrIncompatible) {
		t.Errorf("an older server: server %v, client %v", serr, cerr)
	}
}

// A server answers jumped only to a client that offered it, so a direct
// connection keeps the full payload (transport.md §4.5).
func TestJumpedIsAnsweredOnlyWhenOffered(t *testing.T) {
	answer, p, serr, cerr := helloExchange(t, terminalServer, terminalOnly)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if len(answer.Features) != 0 || len(p.Answer.Features) != 0 {
		t.Errorf("answered features %v to a client that offered none", answer.Features)
	}
}

// The largest hello of this build is 15 bytes, within MaxHello: six
// channel types and jumped (jump.md §4.1, ui.md §3.4 [derived: 1 + 3 +
// 2 + 6 + 2 + 1]). Every hello in this file round-trips.
func TestTheLargestHelloOfThisBuildFits(t *testing.T) {
	if n := len(MarshalHello(fullTerminal)); n != 15 {
		t.Errorf("the largest hello is %d bytes, want 15", n)
	}
	for _, h := range []Hello{jumpHello, fullTerminal, terminalServer, noUIServer, jumpServer} {
		if err := h.own(); err != nil {
			t.Errorf("%+v: %v", h, err)
		}
		got, err := ParseHello(MarshalHello(h))
		if err != nil || !slices.Equal(got.Channels, h.Channels) || !slices.Equal(got.Features, h.Features) {
			t.Errorf("%+v came back as %+v, %v", h, got, err)
		}
	}
}

// A side's own hello is a terminal hello or a jump hello: a server with
// neither is a bug and panics.
func TestAServerHelloWithNeitherTheTerminalNorForwardingPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	NewResponder(NewCredentials(nil), Hello{Protocol: 1, Channels: []ChannelType{ChannelAgent, ChannelDirectTCP}}, func() uint32 { return 1 })
}
