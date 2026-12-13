package server

import (
	"sync"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
)

// colorsToIPC and colorsFromIPC carry screen.Colors over IPC, which
// imports nothing of screen's (architecture §1): each colour is a
// screen.Color value either way.
func colorsToIPC(c screen.Colors) ipc.Colors {
	out := ipc.Colors{Foreground: uint32(c.Foreground), Background: uint32(c.Background), Cursor: uint32(c.Cursor)}
	for i, p := range c.Palette {
		out.Palette[i] = uint32(p)
	}
	return out
}

func colorsFromIPC(c ipc.Colors) screen.Colors {
	out := screen.Colors{Foreground: screen.Color(c.Foreground), Background: screen.Color(c.Background), Cursor: screen.Color(c.Cursor)}
	for i, p := range c.Palette {
		out.Palette[i] = screen.Color(p)
	}
	return out
}

// MaxColorCredentials is how many credentials' colours proto keeps
// (server.md §3.6) [derived: handshake.MaxUnused, 2, the credential in
// use, and one spare].
const MaxColorCredentials = 4

// credentialColors are the colours of the clients proto minted the
// newest credentials for, so that a client's colours apply only when a
// connection made with its credential is accepted (G7, server.md §3.6): a
// resume whose client never connects changes nothing. It is safe for
// concurrent use: proto's control reader mints, and the Session reads.
type credentialColors struct {
	mu  sync.Mutex
	ids [][8]byte
	by  map[[8]byte]screen.Colors
}

// put keeps c for credential id, forgetting the oldest beyond
// MaxColorCredentials.
func (cc *credentialColors) put(id [8]byte, c screen.Colors) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if cc.by == nil {
		cc.by = map[[8]byte]screen.Colors{}
	}
	if _, ok := cc.by[id]; !ok {
		cc.ids = append(cc.ids, id)
	}
	cc.by[id] = c
	for len(cc.ids) > MaxColorCredentials {
		delete(cc.by, cc.ids[0])
		cc.ids = cc.ids[1:]
	}
}

// get is the colours kept for credential id.
func (cc *credentialColors) get(id [8]byte) (screen.Colors, bool) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	c, ok := cc.by[id]
	return c, ok
}
