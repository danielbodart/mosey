package server

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/jump"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
)

// A jump session (server.md §2.12, jump.md §5) in this process, and a
// client on netsim (D18), in a synctest bubble.

// jumpRig is a running JumpSession, the credentials it serves, and what
// its Run returned.
type jumpRig struct {
	t      *testing.T
	s      *JumpSession
	n      *netsim.Network
	creds  *handshake.Credentials
	csock  *netsim.Conn
	ended  chan error
	ending chan error
	cancel context.CancelFunc
}

func newJumpRig(t *testing.T, dial jump.Dial) *jumpRig {
	t.Helper()
	n := netsim.New(7)
	ch, sh := n.NewHost("client"), n.NewHost("a")
	n.Connect(ch, sh, clean)
	n.Connect(sh, ch, clean)
	ssock, err := sh.Listen(fwdServerAddr)
	if err != nil {
		t.Fatal(err)
	}
	csock, err := ch.Listen(fwdClientAddr)
	if err != nil {
		t.Fatal(err)
	}
	r := &jumpRig{t: t, n: n, creds: handshake.NewCredentials(nil), csock: csock,
		ended: make(chan error, 1), ending: make(chan error, 1)}
	r.s = &JumpSession{
		Listener: transport.ListenOffering(ssock, r.creds, jumpChannels, nil),
		Forward:  dial,
		Ending:   func(err error) { r.ending <- err },
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() { r.ended <- r.s.Run(ctx) }()
	return r
}

// dial makes a jump connection to the session, as a client's -J does: no
// terminal, both forwarding types.
func (r *jumpRig) dial() *transport.Conn {
	r.t.Helper()
	session, err := handshake.NewSessionID()
	if err != nil {
		r.t.Fatal(err)
	}
	key, err := handshake.NewOneShotKey()
	if err != nil {
		r.t.Fatal(err)
	}
	cred, err := r.creds.Mint(session, key.PublicKey(), "")
	if err != nil {
		r.t.Fatal(err)
	}
	c, err := transport.DialWith(context.Background(), r.csock, fwdServerAddr, cred, key,
		transport.Offer{Channels: jumpChannels}, nil)
	if err != nil {
		r.t.Fatalf("dialling the jump session: %v", err)
	}
	return c
}

func (r *jumpRig) stop() {
	r.cancel()
	r.s.Listener.Close()
	r.n.Close()
}

// result is what Run returned, and what Ending was told, which must agree.
func (r *jumpRig) result() error {
	r.t.Helper()
	err := <-r.ended
	if told := <-r.ending; told != err {
		r.t.Errorf("Ending was told %v, Run returned %v", told, err)
	}
	return err
}

// running says whether Run has not yet returned.
func (r *jumpRig) running() bool {
	select {
	case err := <-r.ended:
		r.ended <- err
		return false
	default:
		return true
	}
}

func refuseEvery(context.Context, channel.Request) (jump.Dialed, error) {
	return jump.Dialed{}, errors.New("no destinations in this test")
}

// A jump connection has no SSP, so no heartbeat (jump.md §5.3): the client
// keeps it with keepalives. A client that sends nothing for JumpIdle ends
// the session with JumpEnded; one that keeps sending holds it open.
func TestAJumpSessionEndsAfterJumpIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newJumpRig(t, refuseEvery)
		defer r.stop()
		c := r.dial()
		defer c.Close()

		// Keepalives, as the client sends them every JumpKeepalive (3 s),
		// for twice JumpIdle: the session lives on.
		for range int(2 * JumpIdle / (3 * time.Second)) {
			c.LocalAddressChanged()
			time.Sleep(3 * time.Second)
		}
		if !r.running() {
			t.Fatalf("a client that sent keepalives was dropped: %v", r.result())
		}

		// Then silence: the session ends JumpIdle after the last one, and
		// not before.
		time.Sleep(JumpIdle - 5*time.Second)
		synctest.Wait()
		if !r.running() {
			t.Fatalf("the session ended before JumpIdle: %v", r.result())
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if err := r.result(); !errors.Is(err, ErrJumpEnded) {
			t.Fatalf("Run returned %v, not ErrJumpEnded", err)
		}
		if exit, ok := exitFor(context.Background(), ErrJumpEnded); !ok || exit.Code != 6 {
			t.Errorf("ErrJumpEnded becomes %+v", exit)
		}
	})
}

// A client that ends the jump connection with END ends the session with
// JumpEnded at once: nothing can resume it (server.md §2.12).
func TestAJumpSessionEndsWhenTheClientEndsTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newJumpRig(t, refuseEvery)
		defer r.stop()
		c := r.dial()
		time.Sleep(time.Second)
		c.End(transport.EndDetached)
		time.Sleep(time.Second)
		synctest.Wait()
		if err := r.result(); !errors.Is(err, ErrJumpEnded) {
			t.Fatalf("Run returned %v, not ErrJumpEnded", err)
		}
	})
}

// A jump session no client connects to ends with NoClient once its
// credential has expired, as a session does (server.md §2.4).
func TestAJumpSessionNobodyConnectsToEndsWithNoClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newJumpRig(t, refuseEvery)
		defer r.stop()
		time.Sleep(handshake.CredentialTTL - time.Second)
		synctest.Wait()
		if !r.running() {
			t.Fatalf("ended before the credential expired: %v", r.result())
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if err := r.result(); !errors.Is(err, ErrNoClient) {
			t.Fatalf("Run returned %v, not ErrNoClient", err)
		}
	})
}

// A jump session serves direct-tcp as a terminal session does (server.md
// §2.12, §2.14): the stream reaches the destination Forward connected.
func TestAJumpSessionCarriesADirectTCPStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newJumpRig(t, func(ctx context.Context, req channel.Request) (jump.Dialed, error) {
			proto, dest := memTCPPair()
			go func() {
				dest.Write([]byte("SSH-2.0-B\r\n"))
				io.Copy(io.Discard, dest)
				dest.Close()
			}()
			return jump.Dialed{Conn: proto, Reached: fwdReached}, nil
		})
		defer r.stop()
		c := r.dial()
		defer c.Close()
		mux := channel.NewMux(c, channel.Config{Role: channel.Client})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go mux.Run(ctx)
		s, err := mux.Open(ctx, channel.Request{Type: channel.TypeDirectTCP, Host: "b.example", Port: 22})
		if err != nil {
			t.Fatalf("opening direct-tcp: %v", err)
		}
		got := make([]byte, len("SSH-2.0-B\r\n"))
		if _, err := io.ReadFull(s, got); err != nil || string(got) != "SSH-2.0-B\r\n" {
			t.Fatalf("read %q, %v", got, err)
		}
		if s.Reached() != fwdReached {
			t.Errorf("the ACCEPT says %v, not %v", s.Reached(), fwdReached)
		}
		s.Close()
		cancel()
	})
}

// A jump session's listener is a jump server (transport.md §3.6): a
// terminal client's hello is refused, so no terminal can reach it.
func TestAJumpSessionRefusesATerminalClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newJumpRig(t, refuseEvery)
		defer r.stop()
		session, _ := handshake.NewSessionID()
		key, _ := handshake.NewOneShotKey()
		cred, err := r.creds.Mint(session, key.PublicKey(), "")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if c, err := transport.DialWith(ctx, r.csock, fwdServerAddr, cred, key,
			transport.Offer{Channels: everyType}, nil); err == nil {
			c.Close()
			t.Fatal("a terminal client connected to a jump session")
		}
	})
}
