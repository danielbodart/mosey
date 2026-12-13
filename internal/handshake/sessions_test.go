package handshake

import (
	"errors"
	"slices"
	"testing"
)

// The hellos of a sessions connection (transport.md §3.6, server.md
// §2.16): the client offers ui alone, and a sessions server supports ui
// alone, with the feature every server of this build has.
var (
	sessionsHello  = Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelUI}}
	sessionsServer = Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelUI}, Features: []Feature{FeatureJumped}}
)

func TestASessionsHelloIsAcceptedByASessionsServerWithUIAlone(t *testing.T) {
	answer, p, serr, cerr := helloExchange(t, sessionsServer, sessionsHello)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if !slices.Equal(answer.Channels, []ChannelType{ChannelUI}) || !slices.Equal(p.Answer.Channels, answer.Channels) {
		t.Errorf("the sessions server answered %+v", answer)
	}
}

// A sessions server gives no terminal and no forwarding power: it
// refuses a hello with the terminal, with a forwarding type, or without
// ui (server.md §2.16).
func TestASessionsServerRefusesEveryHelloButASessionsHello(t *testing.T) {
	for _, client := range []Hello{
		terminalOnly, terminalyAgent, fullTerminal, jumpHello,
		{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelTerminal, ChannelUI}},
		{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelDirectTCP, ChannelDirectUDP, ChannelUI}},
	} {
		if _, _, serr, _ := helloExchange(t, sessionsServer, client); !errors.Is(serr, ErrIncompatible) {
			t.Errorf("a sessions server took %v: %v", client.Channels, serr)
		}
	}
}

// A hello with one forwarding type and ui is no mode at all: the server
// refuses it before it draws an index.
func TestASessionsServerRefusesUIWithOneForwardingType(t *testing.T) {
	w := newWorldServing(t, sessionsServer)
	half := Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelDirectTCP, ChannelUI}}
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

func TestTerminalAndJumpServersRefuseASessionsHello(t *testing.T) {
	for _, server := range []Hello{terminalServer, noUIServer, jumpServer} {
		if _, _, serr, _ := helloExchange(t, server, sessionsHello); !errors.Is(serr, ErrIncompatible) {
			t.Errorf("server %v took a sessions hello: %v", server.Channels, serr)
		}
	}
}

// The client of a sessions connection refuses an answer without ui with
// ErrNoSessions.
func TestASessionsClientRefusesAnAnswerWithoutUI(t *testing.T) {
	if err := (Hello{Protocol: 1}).agrees(sessionsHello); !errors.Is(err, ErrNoSessions) || !errors.Is(err, ErrIncompatible) {
		t.Errorf("an empty answer: %v", err)
	}
	if err := sessionsServer.agrees(sessionsHello); err == nil {
		t.Error("an answer with jumped, which the client did not offer, was taken")
	}
	if err := (Hello{Protocol: 1, Channels: []ChannelType{ChannelUI}}).agrees(sessionsHello); err != nil {
		t.Errorf("a good answer: %v", err)
	}
}
