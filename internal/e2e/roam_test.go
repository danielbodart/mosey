//go:build linux

package e2e

import (
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
)

// D21, transport.md §7.4: when the operating system tells an idle client
// that its address changed, the client sends at once, and the server
// challenges the new address one trip after the change. A client that is
// not told is found only at its next send, when SSP next has a reason to
// send (for an idle client on a real network, often its 3 s heartbeat:
// S5 measured a 2.2–2.5 s repair tail from that wait). In both, the
// session then goes on from the new address.
func TestAClientToldOfItsNewAddressIsFollowedAtOnce(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	roamed := netip.MustParseAddrPort("10.0.0.9:50001")
	// [D] a LAN's one-way delay is 250 µs, so a told client is
	// challenged after 250 µs. soon is four round trips: an untold one
	// waits for a send that SSP schedules for its own reasons (11.25 ms
	// here, in virtual time, which is the same on every run).
	const soon = 2 * time.Millisecond
	for _, told := range []bool{true, false} {
		name := "told"
		if !told {
			name = "not told"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := newSimNet(t, netsim.LAN())
				// The tap runs with the network's lock held; mu guards
				// what it saw for the test's goroutine.
				var mu sync.Mutex
				var challenged time.Time
				n.net.Tap = func(p *netsim.TapPacket) []netsim.Injection {
					mu.Lock()
					defer mu.Unlock()
					if p.From == serverAddr && p.To == roamed && challenged.IsZero() {
						challenged = p.At
					}
					return nil
				}
				if told {
					// The test plays the operating system: netlink on
					// Linux (internal/addrwatch).
					changes := make(chan struct{}, 1)
					n.net.Rebound = func(*netsim.Conn, netip.AddrPort, netip.AddrPort) {
						select {
						case changes <- struct{}{}:
						default:
						}
					}
					n.clientHook = func(s *client.Session) { s.AddressChanged = changes }
				}
				sh := newShell()
				s := startSimSessionOn(t, n, "lan", sh, nil)
				s.prog = sh
				s.wait("prompt", func() bool { return strings.Contains(s.clientScreen(), "$") })
				// Idle, so nothing SSP sends is due soon.
				time.Sleep(time.Second)

				moved := time.Now()
				if err := s.cc.Rebind(roamed); err != nil {
					t.Fatal(err)
				}
				time.Sleep(5 * time.Second)
				mu.Lock()
				at := challenged
				mu.Unlock()
				t.Logf("the server first sent to the new address %v after the roam", at.Sub(moved))
				switch {
				case at.IsZero():
					t.Fatal("the server never sent to the new address")
				case told && at.Sub(moved) > soon:
					t.Errorf("a told client was first answered at its new address after %v, not within %v", at.Sub(moved), soon)
				case !told && at.Sub(moved) <= soon:
					t.Errorf("a client not told was answered at its new address after %v: the test does not tell the two apart", at.Sub(moved))
				}
				s.typeLine("echo moved")
				s.wait("answer from the new address", func() bool { return strings.Contains(s.clientScreen(), "MOVED") })
				s.converge()
				s.exit()
			})
		})
	}
}
