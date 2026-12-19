package server

import (
	"fmt"
	"os"

	"github.com/danielbodart/mosey/internal/ipc"
)

// passed is the spawner's copies of the fds it has sent proto in an
// AgentConn, a UIConn or a ForwardConn, oldest first. Each is held until
// proto's Received for it comes, or until proto's C ends (server.md
// §3.3, "Received").
//
// Why: on darwin, while a socket is in flight in an SCM_RIGHTS message,
// the message may hold its only reference. A close of any Unix socket by
// any process can then start the kernel's collector of in-flight
// descriptors, which can flush that socket, and proto gets a dead one.
// The forward role and the emu link had this fault ([M] 2026-12-19,
// dan-mac, macOS 15: the forward role failed 28 of 1200 runs under load
// before it held its copy, and none of 3000 after; see forward.go's
// waitForSpawnerClose and child.link). These three sends had it too.
//
// Proto acknowledges in the order the messages came on C, so a FIFO is
// enough. Only the supervision loop touches it.
type passed struct {
	held []passedFD
}

type passedFD struct {
	of byte
	f  *os.File
}

// hold keeps f, sent in m, until proto's Received for m.
func (p *passed) hold(m ipc.Message, f *os.File) {
	r, ok := ipc.ReceivedFor(m)
	if !ok {
		// A message proto does not acknowledge: nothing would release it.
		f.Close()
		return
	}
	p.held = append(p.held, passedFD{r.Of, f})
}

// release closes the oldest held fd, for proto's Received r. A Received
// with nothing held, or for another type than the oldest, is a violation
// by proto (server.md §3.4), and changes nothing.
func (p *passed) release(r ipc.Received) error {
	if len(p.held) == 0 {
		return fmt.Errorf("a Received of type %#02x with no fd in flight", r.Of)
	}
	if p.held[0].of != r.Of {
		return fmt.Errorf("a Received of type %#02x for a message of type %#02x", r.Of, p.held[0].of)
	}
	p.held[0].f.Close()
	p.held[0] = passedFD{}
	p.held = p.held[1:]
	return nil
}

// drop closes every held fd: proto's C has ended, so no Received is to
// come, and an fd still in flight is proto's loss, not a leak here.
func (p *passed) drop() {
	for _, h := range p.held {
		h.f.Close()
	}
	p.held = nil
}
