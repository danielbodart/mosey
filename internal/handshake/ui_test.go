package handshake

import (
	"errors"
	"slices"
	"testing"
)

// The UI channel is the channel type ui (G20 (2), (10), ui.md §3.4): a
// client with a renderer offers it, and the server answers with the
// intersection, as for every channel type (transport.md §3.6).

// withUI is a client with a renderer: the terminal and ui.
var withUI = Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelTerminal, ChannelUI}}

func TestTheUIChannelTypeIsFive(t *testing.T) {
	// The value is on the wire, in transport.md §3.6's registry: a change
	// would make two builds disagree on what the channel is.
	if ChannelUI != 0x05 {
		t.Fatalf("ChannelUI = %#02x, want 0x05", uint8(ChannelUI))
	}
}

func TestAClientThatOffersUIGetsItFromAServerThatHasIt(t *testing.T) {
	answer, p, serr, cerr := helloExchange(t, terminalServer, withUI)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if !slices.Equal(answer.Channels, withUI.Channels) || !slices.Equal(p.Answer.Channels, withUI.Channels) {
		t.Errorf("the server answered %v, and its pending records %v; want %v", answer.Channels, p.Answer.Channels, withUI.Channels)
	}
}

// A server without ui answers without it, and the client still connects:
// ui is an offer, not a need (ui.md §3.4).
func TestAServerWithoutUIAnswersWithoutItAndTheClientConnects(t *testing.T) {
	answer, _, serr, cerr := helloExchange(t, noUIServer, withUI)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if answer.Supports(ChannelUI) {
		t.Errorf("a server without ui answered %v", answer.Channels)
	}
}

// A client that did not offer ui gets no ui, from any server.
func TestAClientThatDidNotOfferUIGetsNoUI(t *testing.T) {
	answer, _, serr, cerr := helloExchange(t, terminalServer, terminalyAgent)
	if serr != nil || cerr != nil {
		t.Fatalf("server %v, client %v", serr, cerr)
	}
	if answer.Supports(ChannelUI) {
		t.Errorf("the server answered %v to a client without ui", answer.Channels)
	}
}

// A server hello that names ui to a client that did not offer it fails
// Dial, as for every channel type (G20 (10), transport.md §3.6).
func TestAClientRefusesAnAnswerWithUIThatItDidNotOffer(t *testing.T) {
	answer := Hello{Protocol: ProtocolVersion, Channels: []ChannelType{ChannelTerminal, ChannelUI}}
	if err := answer.agrees(terminalyAgent); !errors.Is(err, ErrIncompatible) {
		t.Errorf("an answer with ui to a client without it: %v", err)
	}
	if err := answer.agrees(withUI); err != nil {
		t.Errorf("an answer with ui to a client that offered it: %v", err)
	}
}

// The same rule on the client's whole path: ReadMsg2, which Dial calls,
// gets a genuine msg2 whose answer names ui. The server was sent a hello
// with ui, but the client's own record says it offered none. ReadMsg2
// fails and gives no keys (G20 (10), transport.md §3.6).
func TestReadMsg2RefusesAGenuineAnswerWithUIThatTheClientDidNotOffer(t *testing.T) {
	w := newWorldServing(t, terminalServer)
	i := initiatorWith(t, w, terminalyAgent, MarshalHello(withUI))
	msg2, p, err := w.resp.ReadMsg1(i.Msg1())
	if err != nil || !p.Answer.Supports(ChannelUI) {
		t.Fatalf("the server did not answer with ui: %v, %v", err, p.Answer.Channels)
	}
	keys, _, err := i.ReadMsg2(msg2)
	if !errors.Is(err, ErrIncompatible) {
		t.Fatalf("the client took an answer with ui it did not offer: %v", err)
	}
	if keys != (Keys{}) {
		t.Errorf("the refused answer gave keys")
	}
}
