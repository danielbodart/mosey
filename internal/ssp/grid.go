package ssp

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

// Channel is an SSP channel's place in the order of a tick
// (docs/spec/ssp.md §9.1.1, §9.1.4).
type Channel uint8

const (
	// Terminal goes first on each tick.
	Terminal Channel = iota
	// UI goes when the terminal has nothing to send (ui.md §3.3).
	UI
)

// Grid is the chaff grid of one side of a connection (ssp.md §9.1.1,
// §9.1.4): one for the connection, shared by its SSP endpoints, because
// the observer sees the connection and not the channel, whose frame kind
// is encrypted [D: Dan, 2026-12-12]. While it chaffs, each tick sends
// exactly one datagram, the terminal's, else the UI's, else one CHAFF
// frame: two datagrams on one tick would show that the terminal had a
// key.
//
// The grid has no goroutine of its own. The Run of whichever endpoint
// takes mu first at a tick does the tick for every endpoint on it.
// Every decision to send, on the grid or not, is made with mu held, so
// a mode that starts cannot meet a datagram that goes outside the grid.
// The lock order is the grid's mu, then an endpoint's.
type Grid struct {
	role  Role
	local bool

	mu sync.Mutex
	// ch is the mode and the tick grid (chaff.go).
	ch chaffing
	// members are the endpoints on the grid, in Channel order.
	members []member
}

// member is an Endpoint as the grid sees it, without its type
// parameters.
type member interface {
	channel() Channel
	// turn is the endpoint's place on a tick: it queues what §6.3 has
	// due, or an owed ack early, and gives back what sends it, or nil if
	// it queued nothing. The grid's mu is held.
	turn(now time.Time) func()
	// wakeUp makes the endpoint's Run look at its timers again, without
	// blocking.
	wakeUp()
}

// NewGrid makes the grid of one side of a connection. role and local are
// that side's, as in Config. A nil c, or a local client, gives a grid
// that never chaffs: on loopback there is no wire for an observer to read
// key timing off (§6.2.1). The server still chaffs whenever chaff
// arrives, so whether a session hides its keys is the client's decision
// alone, made on the address it dials (§9.1.2).
func NewGrid(c Chaffer, role Role, local bool) *Grid {
	g := &Grid{role: role, local: local}
	if c != nil && !(local && role == Client) {
		size := clientChaffSize
		if role == Server {
			size = serverChaffSize
		}
		g.ch = chaffing{c: c, tick: chaffTick, size: size}
	}
	return g
}

// join puts m on the grid in its Channel's place. A second endpoint of
// one Channel, or a Config of another side, is a programming error.
func (g *Grid) join(m member, cfg Config) {
	if cfg.Role != g.role || cfg.Local != g.local {
		panic(fmt.Sprintf("ssp: an endpoint (role %d, local %v) on a grid of role %d, local %v", cfg.Role, cfg.Local, g.role, g.local))
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	i, found := slices.BinarySearchFunc(g.members, cfg.Channel, func(m member, c Channel) int { return int(m.channel()) - int(c) })
	if found {
		panic(fmt.Sprintf("ssp: two endpoints of channel %d on one grid", cfg.Channel))
	}
	g.members = slices.Insert(g.members, i, m)
}

// leave takes m off the grid, when its Run ends, so that no tick sends
// for an endpoint that is gone.
func (g *Grid) leave(m member) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.members = slices.DeleteFunc(g.members, func(o member) bool { return o == m })
}

// extend keeps the grid chaffing until at least now+linger (§9.1.1). If
// that starts the mode, every endpoint on the grid is woken, so each one
// sets its timer to the ticks. mu is held.
func (g *Grid) extend(now time.Time, linger time.Duration) {
	if g.ch.c == nil {
		return
	}
	started := !g.ch.active(now)
	g.ch.extend(now, linger)
	if started {
		for _, m := range g.members {
			m.wakeUp()
		}
	}
}

// tick is one tick of the grid (§9.1.1): the first endpoint, in Channel
// order, that queues something sends it, all of it, so a burst of
// fragments goes whole; an endpoint after it keeps what it has due for a
// later tick. If none queues anything, one CHAFF frame of this side's
// chaff size goes, which every datagram is padded to while chaffing, so
// that it looks like a keystroke or an echo. mu is held, and the tick is
// due. It gives back what sends the tick's datagrams, to call once the
// locks are released.
func (g *Grid) tick(now time.Time) func() {
	defer g.ch.advance(now)
	for _, m := range g.members {
		if send := m.turn(now); send != nil {
			return send
		}
	}
	c, size := g.ch.c, g.ch.size
	// A failed send is a loss, as for Send.
	return func() { _ = c.SendChaff(size) }
}
