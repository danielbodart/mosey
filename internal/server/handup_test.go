package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync/atomic"

	"testing"
	"testing/synctest"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/handup"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/jump"
)

// proto's side of a hand-up (jump.md §12.2, §12.3, §13), on the forward
// rig: a Session in this process and clients on netsim, in a synctest
// bubble (D18). Each test's client answers the handup streams itself,
// as the far client would.

// handsUpOffer is the offer of a client that can hand up (jump.md §12.2
// step 2).
var handsUpOffer = []handshake.ChannelType{
	handshake.ChannelTerminal, handshake.ChannelDirectTCP, handshake.ChannelDirectUDP, handshake.ChannelHandup,
}

// secondClientAddr is where a second client dials from.
var secondClientAddr = netip.MustParseAddrPort("198.51.100.7:40001")

// handupLine is the command's request for B.
const handupLine = `{"version":"1.0","mosey_handup":{"destination":"B","session":"work"}}` + "\n"

// answerHandups is a client's Accept that serves each handup stream with
// serve, and refuses every other stream.
func answerHandups(serve func(*channel.Stream)) channel.Accept {
	return func(_ context.Context, r channel.Request) (channel.Accepted, error) {
		if r.Type != uint8(handshake.ChannelHandup) {
			return channel.Accepted{}, channel.ErrRefused
		}
		return channel.Accepted{Serve: serve}, nil
	}
}

// command is `mosey B` on A: its connection to the session socket.
type command struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
	// past says that the capabilities line came (ui.md §5.4).
	past bool
}

// run sends line on a new session-socket connection, as the command does.
func run(t *testing.T, s *Session, line string) *command {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close() })
	s.UIConn(theirs, ipc.OriginUser)
	go ours.Write([]byte(line))
	return &command{t: t, c: ours, r: bufio.NewReader(ours)}
}

// next is proto's next line to the command, or "EOF" once it closed.
func (c *command) next() string {
	c.t.Helper()
	l, err := readAnswer(c.t, c.r, &c.past)
	if errors.Is(err, io.EOF) && l == "" {
		return "EOF"
	}
	if err != nil {
		c.t.Fatalf("reading proto's answer: %q, %v", l, err)
	}
	return l
}

// stillServed checks that proto serves the connection still: its next
// line answers the probe, so no other line came after the hand-up's last
// (ui.md §5.1).
func (c *command) stillServed() {
	c.t.Helper()
	go c.c.Write([]byte(probe + "\n"))
	if got := c.next(); got != errorLine("invalid", "probe_", "invalid message") {
		c.t.Errorf("after the hand-up's last line: %q", got)
	}
}

// answerLine is proto's line to the command with the member body.
func answerLine(body string) string {
	return `{"version":"1.0","mosey_handup":` + body + "}\n"
}

// read is the next message on st, or the test fails.
func read(t *testing.T, st *channel.Stream) handup.Message {
	m, err := handup.ReadMessage(st)
	if err != nil {
		t.Errorf("reading a handup message: %v", err)
	}
	return m
}

// send writes m on st.
func send(t *testing.T, st *channel.Stream, m handup.Message) {
	if err := handup.WriteMessage(st, m); err != nil {
		t.Errorf("writing a %v: %v", m.Type, err)
	}
}

// jump.md §12.2 step 2: a client that did not negotiate handup, direct-tcp
// and direct-udp gets no stream; the command nests, reason old-client.
func TestAClientThatCannotHandUpNestsAsOldClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRig(t, clean, everyType, refuseEvery)
		defer rig.stop()
		synctest.Wait()
		if got := run(t, rig.s, handupLine).next(); got != answerLine(`{"state":"nest","reason":"old-client"}`) {
			t.Errorf("the answer is %q", got)
		}
	})
}

// jump.md §12.2: proto asks the client in a REQUEST with a random id, the
// request's elements and the origin the spawner measured; the client's
// started and EXIT reach the command as started and exit, and then the
// connection stays open for more lines (ui.md §5.1).
func TestAHandupRelaysStartedAndTheExitStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := make(chan handup.Message, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			asked <- read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted})
			send(t, st, handup.Message{Type: handup.MsgExit, Status: 42})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		if got := cmd.next(); got != answerLine(`{"state":"started"}`) {
			t.Errorf("first %q", got)
		}
		if got := cmd.next(); got != answerLine(`{"state":"exit","status":42}`) {
			t.Errorf("then %q", got)
		}
		cmd.stillServed()
		m := <-asked
		a, err := handup.ParseRequest(m.Elements)
		if m.Type != handup.MsgRequest || m.ID == (handup.ID{}) || err != nil ||
			a != (handup.Asked{Request: handup.Request{Destination: "B", Session: "work"}, Origin: handup.OriginUser}) {
			t.Errorf("the client was asked %+v: %+v, %v", m, a, err)
		}
	})
}

// jump.md §13: proto writes a reason byte that it does not know as
// reason-N, so a later client's reason still reaches the command's log.
func TestAnUnknownReasonReachesTheCommandAsReasonN(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerNest, Reason: 200})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		if got := cmd.next(); got != answerLine(`{"state":"nest","reason":"reason-200"}`) {
			t.Errorf("the answer is %q", got)
		}
		cmd.stillServed()
	})
}

// jump.md §12.3: when the connection to the client goes, proto keeps the
// pending hand-up and its command; the next client that negotiates
// handup gets REJOIN with the same id, and its held and EXIT reach the
// command, which was told started once.
func TestAPendingHandupRejoinsAfterAReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := make(chan handup.Message, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			asked <- read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted})
			io.Copy(io.Discard, st) // until the connection goes
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		if got := cmd.next(); got != answerLine(`{"state":"started"}`) {
			t.Fatalf("first %q", got)
		}
		id := (<-asked).ID

		// The client comes back from elsewhere, as a new connection that
		// takes the session over (D26).
		sock, err := rig.host.Listen(secondClientAddr)
		if err != nil {
			t.Fatal(err)
		}
		rejoined := make(chan handup.Message, 1)
		rig.connect(sock, handsUpOffer, answerHandups(func(st *channel.Stream) {
			rejoined <- read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerHeld})
			send(t, st, handup.Message{Type: handup.MsgExit, Status: 7})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		}))
		if got := cmd.next(); got != answerLine(`{"state":"exit","status":7}`) {
			t.Errorf("after the reconnect %q", got)
		}
		if m := <-rejoined; m.Type != handup.MsgRejoin || m.ID != id {
			t.Errorf("the new client was asked %+v; want REJOIN of %x", m, id)
		}
	})
}

// jump.md §12.3: a client that attaches again and does not hold the
// hand-up answers unknown, and proto tells the command gone.
func TestARejoinThatTheClientDoesNotHoldTellsTheCommandGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted})
			io.Copy(io.Discard, st)
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		if got := cmd.next(); got != answerLine(`{"state":"started"}`) {
			t.Fatalf("first %q", got)
		}
		sock, err := rig.host.Listen(secondClientAddr)
		if err != nil {
			t.Fatal(err)
		}
		rig.connect(sock, handsUpOffer, answerHandups(func(st *channel.Stream) {
			read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerUnknown})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		}))
		if got := cmd.next(); got != answerLine(`{"state":"gone"}`) {
			t.Errorf("after the reconnect %q", got)
		}
	})
}

// jump.md §12.3: the command going (Ctrl+C on A) resets its stream,
// aborted, and frees its place among MaxHandups.
func TestTheCommandGoingResetsItsHandupStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked, ended := make(chan struct{}, 1), make(chan error, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			read(t, st)
			asked <- struct{}{}
			_, err := io.Copy(io.Discard, st)
			ended <- err
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		<-asked
		cmd.c.Close()
		var re *channel.ResetError
		if err := <-ended; !errors.As(err, &re) || re.Reason != channel.ReasonAborted || !re.Remote {
			t.Errorf("the client's stream ended with %v", err)
		}
		synctest.Wait()
		rig.s.mu.Lock()
		n := rig.s.handups
		rig.s.mu.Unlock()
		if n != 0 {
			t.Errorf("%d hand-ups pending after the command went", n)
		}
	})
}

// jump.md §12.2 step 3: with MaxHandups pending, one more nests, reason
// busy, and the client is not asked. A pending hand-up holds its
// command's connection, and MaxUIConns is MaxHandups, so the socket's own
// limit is met first (§11.1); the count is set here to test the check
// behind it.
func TestAHandupPastMaxHandupsNestsAsBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := make(chan struct{}, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			asked <- struct{}{}
		}))
		defer rig.stop()
		synctest.Wait()
		rig.s.mu.Lock()
		rig.s.handups = handup.MaxHandups
		rig.s.mu.Unlock()
		if got := run(t, rig.s, handupLine).next(); got != answerLine(`{"state":"nest","reason":"busy"}`) {
			t.Errorf("hand-up %d: %q", handup.MaxHandups+1, got)
		}
		synctest.Wait()
		if len(asked) != 0 {
			t.Error("the client was asked")
		}
		rig.s.mu.Lock()
		if rig.s.handups != handup.MaxHandups {
			t.Errorf("%d pending after a busy answer", rig.s.handups)
		}
		rig.s.mu.Unlock()
	})
}

// jump.md §13: a client that breaks the order of the messages, here an
// EXIT before its ANSWER, gets RESET protocol; the command, not told
// started, is closed with no answer and so nests, reason socket (§12.1).
func TestAHandupStreamOutOfOrderIsResetProtocol(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ended := make(chan error, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			read(t, st)
			send(t, st, handup.Message{Type: handup.MsgExit, Status: 0})
			_, err := io.Copy(io.Discard, st)
			ended <- err
		}))
		defer rig.stop()
		synctest.Wait()
		if got := run(t, rig.s, handupLine).next(); got != "EOF" {
			t.Errorf("the command got %q", got)
		}
		var re *channel.ResetError
		if err := <-ended; !errors.As(err, &re) || re.Reason != channel.ReasonProtocol || !re.Remote {
			t.Errorf("the client's stream ended with %v", err)
		}
	})
}

// handup.Origin is ipc.Origin on the wire of a REQUEST (jump.md §13):
// proto converts one to the other by value.
func TestTheOriginKindsAgreeWithIPC(t *testing.T) {
	if handup.Origin(ipc.OriginUser) != handup.OriginUser || handup.Origin(ipc.OriginRoot) != handup.OriginRoot ||
		ipc.OriginUser.String() != handup.OriginUser.String() || ipc.OriginRoot.String() != handup.OriginRoot.String() {
		t.Error("ipc.Origin and handup.Origin disagree")
	}
}

// jump.md §12.3: a client that goes before proto's REQUEST goes out on
// its stream was never asked, so the next client that attaches gets the
// REQUEST itself, not a REJOIN that it would answer unknown; the command
// gets that client's started and exit, never gone.
func TestARequestThatNeverWentOutGoesToTheNextClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opening := make(chan struct{}, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, func(ctx context.Context, r channel.Request) (channel.Accepted, error) {
			// The client holds the OPEN until its connection goes.
			opening <- struct{}{}
			<-ctx.Done()
			return channel.Accepted{}, channel.ErrRefused
		})
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		<-opening

		sock, err := rig.host.Listen(secondClientAddr)
		if err != nil {
			t.Fatal(err)
		}
		asked := make(chan handup.Message, 1)
		rig.connect(sock, handsUpOffer, answerHandups(func(st *channel.Stream) {
			asked <- read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted})
			send(t, st, handup.Message{Type: handup.MsgExit, Status: 3})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		}))
		if got := cmd.next(); got != answerLine(`{"state":"started"}`) {
			t.Errorf("first %q", got)
		}
		if got := cmd.next(); got != answerLine(`{"state":"exit","status":3}`) {
			t.Errorf("then %q", got)
		}
		if m := <-asked; m.Type != handup.MsgRequest {
			t.Errorf("the next client was asked %+v; want the REQUEST", m)
		}
	})
}

// jump.md §12.2: with MaxStreams live on the client's connection, such as
// its own streams, proto cannot open a handup stream; the client was
// never asked, so the command nests, reason busy, not socket.
func TestAHandupOnAFullConnectionNestsAsBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := make(chan struct{}, 1)
		rig := newForwardRigAccepting(t, clean, handsUpOffer, func(ctx context.Context, r channel.Request) (jump.Dialed, error) {
			proto, dest := memTCPPair()
			go func() {
				io.Copy(io.Discard, dest)
				dest.Close()
			}()
			return jump.Dialed{Conn: proto, Reached: fwdReached}, nil
		}, answerHandups(func(st *channel.Stream) {
			asked <- struct{}{}
		}))
		defer rig.stop()
		synctest.Wait()
		for range channel.MaxStreams {
			defer rig.open(channel.TypeDirectTCP, "b.example", 22).Close()
		}
		if got := run(t, rig.s, handupLine).next(); got != answerLine(`{"state":"nest","reason":"busy"}`) {
			t.Errorf("the answer is %q", got)
		}
		synctest.Wait()
		if len(asked) != 0 {
			t.Error("the client was asked")
		}
	})
}

// jump.md §12.3, G21 (1): a REJOIN that the client refuses, limit, because
// its connection is full, does not tell the command gone: the client may
// hold B. proto asks again once a stream may be free, and B's exit status
// still reaches the command.
func TestARejoinRefusedForTheStreamLimitIsAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newForwardRigAccepting(t, clean, handsUpOffer, refuseEvery, answerHandups(func(st *channel.Stream) {
			read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerStarted})
			io.Copy(io.Discard, st)
		}))
		defer rig.stop()
		synctest.Wait()
		cmd := run(t, rig.s, handupLine)
		if got := cmd.next(); got != answerLine(`{"state":"started"}`) {
			t.Fatalf("first %q", got)
		}
		sock, err := rig.host.Listen(secondClientAddr)
		if err != nil {
			t.Fatal(err)
		}
		var refused atomic.Bool
		rejoined := make(chan handup.Message, 1)
		serve := answerHandups(func(st *channel.Stream) {
			rejoined <- read(t, st)
			send(t, st, handup.Message{Type: handup.MsgAnswer, State: handup.AnswerHeld})
			send(t, st, handup.Message{Type: handup.MsgExit, Status: 9})
			st.CloseWrite()
			io.Copy(io.Discard, st)
		})
		rig.connect(sock, handsUpOffer, func(ctx context.Context, r channel.Request) (channel.Accepted, error) {
			if refused.CompareAndSwap(false, true) {
				return channel.Accepted{}, channel.ErrLimit
			}
			return serve(ctx, r)
		})
		if got := cmd.next(); got != answerLine(`{"state":"exit","status":9}`) {
			t.Errorf("after the reconnect %q", got)
		}
		if m := <-rejoined; m.Type != handup.MsgRejoin || !refused.Load() {
			t.Errorf("the client was asked %+v, refused first %v", m, refused.Load())
		}
	})
}
