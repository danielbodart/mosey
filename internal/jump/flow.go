package jump

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
	"github.com/danielbodart/mosey/internal/transport"
)

// Flow is B's UDP through A as a net.PacketConn, which transport.Dial runs
// B's connection over (jump.md §7.2). It has ReadFromAddrPort and
// WriteToAddrPort, which the transport uses, so nothing below the
// transport changes.
//
// A flow has one destination, so the address of a write is ignored, and a
// read's source is the zero AddrPort: the client takes its peer's packets
// from any source (transport.md §7.1). It outlives its carrier: when the
// carrier ends, writes are dropped and reads wait, as on a path in a dead
// spot, until Move puts the flow on another (§7.5).
type Flow struct {
	// to is where the flow goes: the address the SSH stream reached, and
	// B's port (§7.2). A move opens the new flow to the same place.
	to     netip.AddrPort
	q      chan []byte
	closed chan struct{}
	// wake tells a waiting read that its deadline changed.
	wake chan struct{}
	once sync.Once

	mu      sync.Mutex
	carrier *Carrier
	stream  *channel.Stream
	id      uint16
	// lost is closed when the stream of the flow's current carrier ends:
	// A closed it, or the carrier ended.
	lost   chan struct{}
	readBy time.Time
	// dropped counts the datagrams from A that the reader was too slow
	// for (jump.md §4.5).
	dropped uint64
}

var _ net.PacketConn = (*Flow)(nil)

// attach opens a direct-udp stream to f.to on c and makes it the flow's,
// in place of the one before, which is closed (jump.md §7.5 step 2).
func (f *Flow) attach(ctx context.Context, c *Carrier) error {
	s, err := c.open(ctx, channel.TypeDirectUDP, f.to.Addr().String(), f.to.Port())
	if err != nil {
		return err
	}
	id := uint16(s.ID())
	lost := make(chan struct{})
	f.mu.Lock()
	select {
	case <-f.closed:
		f.mu.Unlock()
		s.CloseWrite()
		s.Close()
		return net.ErrClosed
	default:
	}
	oldCarrier, oldStream, oldID := f.carrier, f.stream, f.id
	f.carrier, f.stream, f.id, f.lost = c, s, id, lost
	// The carrier learns of the flow before f.mu lets Close see the
	// stream, so a Close that runs now finds the entry and removes it.
	// c.mu is taken inside f.mu here, and never the other way round.
	added := c.add(id, f)
	f.mu.Unlock()
	go f.watch(c, id, s, lost)
	if !added {
		// The carrier ended between the OPEN and here: its mux has
		// failed s, and watch says the flow is lost.
		c.log.Info("the carrier ended as a flow opened on it")
	}
	if oldStream != nil {
		oldCarrier.remove(oldID, f)
		// A FIN closes the old flow on A (§4.5); on a carrier that has
		// ended there is nothing to close.
		oldStream.CloseWrite()
	}
	c.log.Info("a flow is open", "flow", id, "to", f.to)
	return nil
}

// watch waits for the end of s, the flow's control stream on c with id,
// which carries no bytes (jump.md §4.5). It then makes c forget the flow,
// if id is still the flow's there, and closes lost: datagrams for a flow
// that A has closed are dropped (§4.5).
func (f *Flow) watch(c *Carrier, id uint16, s *channel.Stream, lost chan struct{}) {
	_, err := io.Copy(io.Discard, s)
	if err == nil {
		// A's FIN, or the answer to ours: end ours too, so the stream
		// finishes cleanly (agent.md §5.6).
		s.CloseWrite()
	}
	s.Close()
	c.remove(id, f)
	close(lost)
}

// deliver queues one datagram from A for the reader, if it came on the
// flow's current carrier. When the queue is full it is dropped.
func (f *Flow) deliver(c *Carrier, p []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.carrier != c {
		return
	}
	select {
	case f.q <- p:
	default:
		f.dropped++
	}
}

// Move puts the flow on carrier c, with a new flow to the same destination
// (jump.md §7.5 steps 2 and 3). B sees a new source address, which it
// validates as a roam (D21), so the caller then calls LocalAddressChanged
// on B's connection. SSP and its keys do not change.
func (f *Flow) Move(ctx context.Context, c *Carrier) error {
	select {
	case <-f.closed:
		return net.ErrClosed
	default:
	}
	return f.attach(ctx, c)
}

// Closed says whether Close was called: B's connection is done with the
// flow, and a Move would return net.ErrClosed.
func (f *Flow) Closed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

// Lost is closed when the flow's stream on its current carrier ends: A
// closed the flow, or the carrier ended. The flow then waits for a Move.
// After a Move, Lost is a new channel.
func (f *Flow) Lost() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lost
}

// To is where the flow goes: the IP address and port A sends B's
// datagrams to.
func (f *Flow) To() netip.AddrPort { return f.to }

// Dropped is how many datagrams from A came while the reader's queue was
// full.
func (f *Flow) Dropped() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dropped
}

// ReadFromAddrPort returns the next datagram of the flow, cut to len(b) as
// a UDP read is, with the zero AddrPort as its source (jump.md §7.2).
func (f *Flow) ReadFromAddrPort(b []byte) (int, netip.AddrPort, error) {
	for {
		f.mu.Lock()
		by := f.readBy
		f.mu.Unlock()
		var deadline <-chan time.Time
		var t *time.Timer
		if !by.IsZero() {
			d := time.Until(by)
			if d <= 0 {
				return 0, netip.AddrPort{}, os.ErrDeadlineExceeded
			}
			t = time.NewTimer(d)
			deadline = t.C
		}
		stop := func() {
			if t != nil {
				t.Stop()
			}
		}
		select {
		case p := <-f.q:
			stop()
			return copy(b, p), netip.AddrPort{}, nil
		case <-f.closed:
			stop()
			return 0, netip.AddrPort{}, net.ErrClosed
		case <-deadline:
			return 0, netip.AddrPort{}, os.ErrDeadlineExceeded
		case <-f.wake:
			stop()
		}
	}
}

// WriteToAddrPort sends b to the flow's destination in one DATAGRAM frame
// on the carrier (jump.md §7.2); the address is ignored. A datagram that
// the carrier holds back, or that finds no carrier, is dropped, as a full
// socket buffer drops one: B's transport repairs a loss.
func (f *Flow) WriteToAddrPort(b []byte, _ netip.AddrPort) (int, error) {
	f.mu.Lock()
	c, id, open := f.carrier, f.id, f.stream != nil
	f.mu.Unlock()
	select {
	case <-f.closed:
		return 0, net.ErrClosed
	default:
	}
	if !open {
		return len(b), nil
	}
	if err := c.sendDatagram(id, b); err != nil && !errors.Is(err, transport.ErrBlocked) && !errors.Is(err, net.ErrClosed) {
		return 0, err
	}
	return len(b), nil
}

func (f *Flow) ReadFrom(b []byte) (int, net.Addr, error) {
	n, _, err := f.ReadFromAddrPort(b)
	return n, f.LocalAddr(), err
}

func (f *Flow) WriteTo(b []byte, _ net.Addr) (int, error) {
	return f.WriteToAddrPort(b, netip.AddrPort{})
}

// Close closes the flow's stream, so A closes its socket (jump.md §4.5),
// and ends the flow. A read waiting on it returns net.ErrClosed.
func (f *Flow) Close() error {
	f.once.Do(func() {
		close(f.closed)
		f.mu.Lock()
		c, s, id := f.carrier, f.stream, f.id
		f.mu.Unlock()
		if s != nil {
			c.remove(id, f)
			s.CloseWrite()
		}
	})
	return nil
}

// LocalAddr names the flow for messages: it has no address of its own.
func (f *Flow) LocalAddr() net.Addr { return Addr("flow to " + f.to.String()) }

func (f *Flow) SetDeadline(t time.Time) error { return f.SetReadDeadline(t) }

// SetReadDeadline makes a read that waits past t return
// os.ErrDeadlineExceeded. A write never waits, so it has no deadline.
func (f *Flow) SetReadDeadline(t time.Time) error {
	f.mu.Lock()
	f.readBy = t
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
	return nil
}

func (f *Flow) SetWriteDeadline(time.Time) error { return nil }
