package sim

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/wire"
)

// The frame tags in front of each payload, as the transport's frame kind
// is (transport.md §4). A UI channel's frame also has a channel id after
// its tag, as a later D15 channel has (ssp.md §1.2).
const (
	tagTerminal = 0x00
	tagChannel  = 0x01
	tagChaff    = 0x07
	// uiChannel is the id of the UI's own channel in design 3.
	uiChannel = 0x01
)

// sealOverhead is what the transport adds to the sealed plaintext on the
// wire: its 13-byte clear header and 16-byte tag (transport.md §4.1). The
// path writes that many bytes more than the frame, so netsim's MTU, its
// trace queues and the rate limit all see the real datagram size.
const sealOverhead = 29

// ipUDPOverhead is the IPv4 and UDP headers, 20 + 8 bytes (RFC 791,
// RFC 768): a rate limit counts them too, as a real link does.
const ipUDPOverhead = 28

// MaxPayload is the terminal channel's Config.MaxPayload: the D5 datagram
// less the transport's 30 bytes, as transport.MaxPayload is.
const MaxPayload = wire.MaxDatagram - sealOverhead - 1

// QueueBytes is the drop-tail limit of the rate limit's queue [D]: room
// for one full SSP burst of 16 fragments (Burst × 1,260 bytes on the wire
// ≈ 20 KB) and the other channel's datagrams beside it. Less would drop
// part of every large burst at the limiter itself, which no real link
// sized for bulk traffic does. At 1 Mbit/s it is 262 ms of queue, near
// the bufferbloat of a home router [D].
const QueueBytes = 32 << 10

// Path is one host's end of the UDP path: a netsim socket, an optional
// rate limit with a drop-tail queue in front of it, and a demultiplexer
// for the channels that share it. In design 3 the terminal and the UI
// endpoints of one host send through one Path, so they share its rate and
// its queue as two D15 channels on one UDP path do.
//
// internal/channel.Mux is not used: it is a reliable byte stream, and SSP
// needs datagrams that may be lost.
type Path struct {
	conn *netsim.Conn
	// rate is the limit in bit/s, or 0 for none.
	rate int

	mu        sync.Mutex
	peer      netip.AddrPort
	busyUntil time.Time
	// Sent is the wire bytes (sealed, as UDP payload) each tag sent, and
	// Dropped the datagrams the queue dropped.
	sent    map[byte]int
	dropped int

	// term and ui are each channel's received payloads. They are
	// buffered, as a socket is, so one channel's slow reader never holds
	// the other's datagrams back in the demultiplexer.
	term, ui chan []byte
	chaffed  chan struct{}
	done     chan struct{}
}

// NewPath starts reading conn. peer is where to send until a datagram
// arrives from somewhere else: the server follows the client's roams, as
// the transport does after path validation (D21).
func NewPath(conn *netsim.Conn, peer netip.AddrPort, rate int) *Path {
	p := &Path{
		conn: conn, rate: rate, peer: peer, sent: map[byte]int{},
		term: make(chan []byte, 256), ui: make(chan []byte, 256), chaffed: make(chan struct{}, 1), done: make(chan struct{}),
	}
	go p.read()
	return p
}

// Close stops the reader.
func (p *Path) Close() { close(p.done) }

func (p *Path) read() {
	buf := make([]byte, 2048)
	for {
		n, from, err := p.conn.ReadFromAddrPort(buf)
		if err != nil {
			return
		}
		p.mu.Lock()
		p.peer = from
		p.mu.Unlock()
		if n < 1+sealOverhead {
			continue
		}
		frame := buf[:n-sealOverhead]
		var to chan []byte
		switch {
		case frame[0] == tagChaff:
			select {
			case p.chaffed <- struct{}{}:
			default:
			}
			continue
		case frame[0] == tagTerminal:
			to, frame = p.term, frame[1:]
		case frame[0] == tagChannel && len(frame) >= 2 && frame[1] == uiChannel:
			to, frame = p.ui, frame[2:]
		default:
			continue
		}
		select {
		case to <- append([]byte(nil), frame...):
		case <-p.done:
			return
		}
	}
}

// write sends frame, sealed size and all, through the rate limit.
func (p *Path) write(tag byte, frame []byte) error {
	b := make([]byte, len(frame)+sealOverhead)
	copy(b, frame)
	now := time.Now()
	p.mu.Lock()
	peer := p.peer
	if p.rate == 0 {
		p.sent[tag] += len(b)
		p.mu.Unlock()
		_, err := p.conn.WriteToAddrPort(b, peer)
		return err
	}
	start := now
	if p.busyUntil.After(now) {
		start = p.busyUntil
	}
	queued := int(start.Sub(now).Seconds() * float64(p.rate) / 8)
	size := len(b) + ipUDPOverhead
	if queued+size > QueueBytes {
		p.dropped++
		p.mu.Unlock()
		// Lost at the queue, as at a full router: SSP counts it as a loss.
		return nil
	}
	p.sent[tag] += len(b)
	p.busyUntil = start.Add(txTime(size, p.rate))
	at := p.busyUntil.Sub(now)
	p.mu.Unlock()
	// The datagram leaves when its last bit is out. Each leaves strictly
	// after the one before, so they stay in order.
	time.AfterFunc(at, func() {
		p.mu.Lock()
		peer := p.peer
		p.mu.Unlock()
		_, _ = p.conn.WriteToAddrPort(b, peer)
	})
	return nil
}

// txTime is how long size bytes take at rate bit/s.
func txTime(size, rate int) time.Duration {
	return time.Duration(int64(size) * 8 * int64(time.Second) / int64(rate))
}

// Sent is the wire bytes the path sent for the terminal channel (with its
// chaff) and for the UI channel, and the datagrams its queue dropped.
func (p *Path) Sent() (terminal, ui, dropped int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sent[tagTerminal] + p.sent[tagChaff], p.sent[tagChannel], p.dropped
}

func recv(ctx context.Context, ch chan []byte) ([]byte, error) {
	select {
	case b := <-ch:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Terminal is the terminal channel's Datagrams: a Chaffer, as
// transport.Conn is, so its endpoint chaffs as production's does.
func (p *Path) Terminal() *TerminalChannel { return &TerminalChannel{p} }

// UI is the UI channel's Datagrams in design 3. It does not chaff: chaff
// hides key timing, and keys go on the terminal channel.
func (p *Path) UI() *UIChannel { return &UIChannel{p} }

// TerminalChannel is the terminal channel of a Path.
type TerminalChannel struct{ p *Path }

func (c *TerminalChannel) Send(b []byte) error {
	return c.p.write(tagTerminal, append([]byte{tagTerminal}, b...))
}
func (c *TerminalChannel) Recv(ctx context.Context) ([]byte, error) { return recv(ctx, c.p.term) }
func (c *TerminalChannel) SendChaff(size int) error {
	return c.p.write(tagChaff, append([]byte{tagChaff}, make([]byte, size-1)...))
}
func (c *TerminalChannel) ChaffArrived() <-chan struct{} { return c.p.chaffed }

// UIChannel is the UI channel of a Path.
type UIChannel struct{ p *Path }

func (c *UIChannel) Send(b []byte) error {
	return c.p.write(tagChannel, append([]byte{tagChannel, uiChannel}, b...))
}
func (c *UIChannel) Recv(ctx context.Context) ([]byte, error) { return recv(ctx, c.p.ui) }
