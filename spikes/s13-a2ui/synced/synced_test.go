package synced

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/userinput"
	"github.com/danielbodart/mosey/internal/wire"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/samples"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/tlv"
)

// datagrams is SSP's Datagrams over a bare netsim socket, counting the
// bytes it sends.
type datagrams struct {
	conn *netsim.Conn
	mu   sync.Mutex
	peer netip.AddrPort
	sent int
	in   chan []byte
	done chan struct{}
}

func newDatagrams(c *netsim.Conn, peer netip.AddrPort) *datagrams {
	d := &datagrams{conn: c, peer: peer, in: make(chan []byte), done: make(chan struct{})}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromAddrPort(buf)
			if err != nil {
				return
			}
			d.mu.Lock()
			d.peer = from
			d.mu.Unlock()
			select {
			case d.in <- append([]byte(nil), buf[:n]...):
			case <-d.done:
				return
			}
		}
	}()
	return d
}

func (d *datagrams) Send(p []byte) error {
	d.mu.Lock()
	peer := d.peer
	d.sent += len(p)
	d.mu.Unlock()
	_, err := d.conn.WriteToAddrPort(p, peer)
	return err
}

func (d *datagrams) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-d.in:
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func key(p *Panels) string { return string(p.Diff(New())) }

// TestTheClientOnlyEverHoldsAStateTheServerHadAndEndsOnTheNewest runs an
// agent's task panel for ten minutes on every netsim profile (train: S5
// §2's fades, tunnels of up to 45 s, address changes), with a progress
// update every 200 ms. The client must only ever show a state the server
// really had, never a half-applied one, and must end on the server's
// newest.
func TestTheClientOnlyEverHoldsAStateTheServerHadAndEndsOnTheNewest(t *testing.T) {
	for _, profile := range netsim.Profiles() {
		t.Run(profile.Name, func(t *testing.T) { runPanel(t, profile) })
	}
}

func runPanel(t *testing.T, profile netsim.Profile) {
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(1)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		ca, sa := netip.MustParseAddrPort("10.0.0.2:40000"), netip.MustParseAddrPort("10.0.0.1:60001")
		cc, err := ch.Listen(ca)
		if err != nil {
			t.Fatal(err)
		}
		sc, err := sh.Listen(sa)
		if err != nil {
			t.Fatal(err)
		}
		profile.Setup(n, ch, sh, cc)
		cd, sd := newDatagrams(cc, sa), newDatagrams(sc, ca)
		defer close(cd.done)
		defer close(sd.done)
		maxPayload := wire.MaxDatagram - 30
		state := &Panels{samples.State()}
		server := ssp.NewEndpoint(sd, ssp.Config{Role: ssp.Server, MaxPayload: maxPayload, FrameOverhead: 1, MaxRemoteBytes: userinput.MaxDiffBytes},
			New(), userinput.NewStream()) // version 0 is empty on both sides
		client := ssp.NewEndpoint(cd, ssp.Config{Role: ssp.Client, MaxPayload: maxPayload, FrameOverhead: 1, MaxRemoteBytes: 1 << 20},
			userinput.NewStream(), New())
		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 2)
		go func() { errs <- server.Run(ctx) }()
		go func() { errs <- client.Run(ctx) }()

		server.Set(state.Clone())
		var mu sync.Mutex
		had := map[string]bool{key(state): true}
		// The client side: check every version that arrives.
		seen, bad := 0, 0
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			for {
				select {
				case <-client.RemoteChanged():
					r, _ := client.Remote()
					mu.Lock()
					if !had[key(r)] && len(r.S.S) > 0 {
						bad++
					}
					seen++
					mu.Unlock()
				case <-ctx.Done():
					return
				}
			}
		}()

		const steps = 3000 // ten minutes at 200 ms
		diffBytes := 0
		for i := 1; i <= steps; i++ {
			next := state.Clone()
			ms := []a2ui.Message{{Kind: a2ui.MUpdateDataModel, Surface: "agent_tasks", Path: "/progress", Value: a2ui.NumV(float64(i) / steps)}}
			if i%300 == 0 {
				ms = append(ms, a2ui.Message{Kind: a2ui.MUpdateDataModel, Surface: "agent_tasks", Path: fmt.Sprintf("/tasks/%d/status", (i/300)%5), Value: a2ui.StrV([]string{"done", "working"}[i/300%2])})
			}
			if err := next.S.ApplyAll(ms); err != nil {
				t.Fatal(err)
			}
			diffBytes += len(next.Diff(state))
			state = next
			mu.Lock()
			had[key(state)] = true
			mu.Unlock()
			server.Set(state.Clone())
			time.Sleep(200 * time.Millisecond)
		}
		// Then wait, in virtual time, for the newest to arrive.
		deadline := time.After(2 * time.Minute)
		for {
			r, _ := client.Remote()
			if r.Equal(state) {
				break
			}
			select {
			case <-client.RemoteChanged():
			case err := <-errs:
				t.Fatalf("an endpoint stopped: %v", err)
			case <-deadline:
				t.Fatal("the client did not reach the newest state in two minutes")
			}
		}
		cancel()
		<-watchDone
		for range 2 {
			if err := <-errs; !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		}
		if bad > 0 {
			t.Errorf("the client held %d states the server never had", bad)
		}
		sd.mu.Lock()
		sent := sd.sent
		sd.mu.Unlock()
		t.Logf("%s, 10 min: %d server states, %d seen by the client; one-step diffs total %d bytes (%.1f each); server sent %d bytes of datagrams",
			profile.Name, steps, seen, diffBytes, float64(diffBytes)/steps, sent)
	})
}

// TestADiffFromAnOlderBaseCoversALostOne is the loss case without a
// network: the client misses one diff; the next diff, made from the base
// the client acknowledged, still brings it to the newest state.
func TestADiffFromAnOlderBaseCoversALostOne(t *testing.T) {
	v0 := &Panels{samples.State()}
	v1 := v0.Clone()
	p := samples.Progress()
	if err := v1.S.Apply(&p); err != nil {
		t.Fatal(err)
	}
	v2 := v1.Clone()
	d := samples.TaskDone()
	if err := v2.S.Apply(&d); err != nil {
		t.Fatal(err)
	}
	client := v0.Clone()
	// v1's diff is lost. The server, acknowledged at v0, sends v2 - v0.
	if err := client.Apply(v2.Diff(v0)); err != nil {
		t.Fatal(err)
	}
	if !client.Equal(v2) {
		t.Fatal("not at the newest state")
	}
	ms, _, _ := tlv.Decode(v2.Diff(v0))
	t.Logf("v2-v0 is %d messages, %d bytes", len(ms), len(v2.Diff(v0)))
}
