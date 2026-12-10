package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/wire"
)

// On a lossy, reordering path with seeded loss (netsim, D18), a jumped
// connection that carries datagrams and CHANNEL frames together keeps them
// apart: every datagram packet that arrives is queued at once, while the
// CHANNEL queue that nobody reads overflows, and no packet either way is
// over wire.MaxHandshake (transport.md §4.5, jump.md §7.3). The rest of
// the package's tests use memNet, whose adversary they script; this one
// is the check on the full simulator.
func TestDatagramsAndStreamFramesStayApartOnALossyJumpedPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := netsim.New(7)
		defer n.Close()
		ch, sh := n.NewHost("client"), n.NewHost("server")
		clean := netsim.LinkParams{Delay: 20 * time.Millisecond}
		up, down := n.Connect(ch, sh, clean), n.Connect(sh, ch, clean)

		// The trace keeps the largest packet, and the last verdict of
		// each packet the client sends: a packet lost on arrival is
		// traced again with its sequence.
		var mu sync.Mutex
		largest := 0
		fate := map[uint64]struct {
			size int
			v    netsim.Verdict
		}{}
		n.Trace = func(ev netsim.TraceEvent) {
			mu.Lock()
			defer mu.Unlock()
			largest = max(largest, ev.Size)
			if ev.Link == up.Name() {
				fate[ev.Seq] = struct {
					size int
					v    netsim.Verdict
				}{ev.Size, ev.Verdict}
			}
		}

		csock := must(ch.Listen(clientAddr))
		ssock := must(sh.Listen(serverAddr))
		creds := handshake.NewCredentials(nil)
		l := ListenOffering(ssock, creds, terminalServer, nil)
		defer l.Close()
		key := must(handshake.NewOneShotKey())
		cred := must(creds.Mint(must(handshake.NewSessionID()), key.PublicKey(), ""))
		accepted := make(chan *Conn, 1)
		go func() {
			c, _ := l.Accept(context.Background())
			accepted <- c
		}()
		client, err := DialWith(context.Background(), csock, serverAddr, cred, key,
			Offer{Channels: terminalServer, Jumped: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		server := <-accepted
		if server == nil || !server.Jumped() || !server.Carries(handshake.ChannelDirectUDP) {
			t.Fatal("no jumped connection with direct-udp")
		}

		lossy := netsim.LinkParams{Delay: 20 * time.Millisecond, Jitter: 10 * time.Millisecond, Reorder: true, Loss: 0.2}
		up.SetParams(lossy)
		down.SetParams(lossy)
		// msg1 is also wire.MaxHandshake bytes: forget the handshake.
		mu.Lock()
		clear(fate)
		mu.Unlock()

		// The largest datagram a jumped connection sends fills a packet
		// of exactly wire.MaxHandshake; each CHANNEL frame is smaller,
		// so the trace tells them apart by size.
		const sent = 40
		payload := func(i int) []byte {
			p := bytes.Repeat([]byte{byte(i)}, JumpedMaxPayload-flowIDSize)
			binary.LittleEndian.PutUint32(p, uint32(i))
			return p
		}
		// Ten CHANNEL frames to each datagram overflow recvQueue (256)
		// even after the loss.
		for i := range sent {
			for range 10 {
				if err := client.SendChannel(make([]byte, 500)); err != nil {
					t.Fatal(err)
				}
			}
			if err := client.SendDatagram(uint16(i), payload(i)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(time.Second)
		synctest.Wait()

		mu.Lock()
		arrived := 0
		for _, f := range fate {
			if f.size == wire.MaxHandshake && f.v == netsim.Delivered {
				arrived++
			}
		}
		top := largest
		mu.Unlock()
		if top > wire.MaxHandshake {
			t.Errorf("a packet of %d bytes, over %d", top, wire.MaxHandshake)
		}
		if arrived == 0 || arrived == sent {
			t.Fatalf("%d of %d datagrams arrived: the path is not lossy enough to test", arrived, sent)
		}
		if got := server.Stats().ChannelQueueFull; got == 0 {
			t.Fatal("the CHANNEL queue never filled, so nothing could wait behind it")
		}

		// Every datagram that arrived is queued already: none waits.
		got := 0
		for {
			ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
			flow, p, err := server.RecvDatagram(ctx)
			cancel()
			if err != nil {
				break
			}
			if !bytes.Equal(p, payload(int(flow))) {
				t.Errorf("flow %d: the payload changed", flow)
			}
			got++
		}
		if got != arrived {
			t.Errorf("%d datagrams were queued, %d arrived", got, arrived)
		}
		if st := server.Stats(); st.DatagramRefused != 0 || st.DatagramQueueFull != 0 {
			t.Errorf("datagrams dropped by the server: %+v", st)
		}
	})
}
