package server

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
)

// stubNet is a network the role's tests control: names resolve to what
// names says, and each connect is recorded and answered by dial.
type stubNet struct {
	names map[string][]netip.Addr
	dial_ func(to netip.AddrPort) error
	tried *[]netip.AddrPort
	// lookup_, if set, answers every lookup instead of names.
	lookup_ func(ctx context.Context, host string) ([]netip.Addr, error)
	// dialCtx, if set, sees the context of each connect.
	dialCtx func(ctx context.Context)
}

func (n stubNet) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if n.lookup_ != nil {
		return n.lookup_(ctx, host)
	}
	if a, ok := n.names[host]; ok {
		return a, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (n stubNet) dial(ctx context.Context, _ ipc.ForwardKind, to netip.AddrPort) (*os.File, error) {
	if n.dialCtx != nil {
		n.dialCtx(ctx)
	}
	*n.tried = append(*n.tried, to)
	if err := n.dial_(to); err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	w.Close()
	return r, nil
}

func TestTheForwardRoleRefusesMulticastAndBroadcast(t *testing.T) {
	var tried []netip.AddrPort
	n := stubNet{
		names: map[string][]netip.Addr{
			"group.example":  {netip.MustParseAddr("224.0.0.251"), netip.MustParseAddr("ff02::fb")},
			"mapped.example": {netip.MustParseAddr("::ffff:239.255.255.250"), netip.MustParseAddr("::ffff:255.255.255.255")},
		},
		dial_: func(netip.AddrPort) error { return nil },
		tried: &tried,
	}
	for _, host := range []string{
		"0.0.0.0", "::", "224.0.0.1", "239.255.255.250", "255.255.255.255",
		"ff02::1", "ff0e::1", "fe80::1", "::ffff:224.0.0.1", "::ffff:0.0.0.0",
		"group.example", "mapped.example",
	} {
		for _, kind := range []ipc.ForwardKind{ipc.ForwardTCP, ipc.ForwardUDP} {
			a := forwardOne(context.Background(), ipc.ForwardRequest{Kind: kind, Port: 22, Host: host}, n, discardLog())
			if a.Status != ipc.ForwardForbidden || a.Conn != nil {
				t.Errorf("%s %s: status %d", kind, host, a.Status)
			}
		}
	}
	if len(tried) != 0 {
		t.Errorf("connected to %v", tried)
	}
}

func TestTheForwardRolePermitsLoopbackAndPrivateAddresses(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "10.0.0.1", "192.168.1.1", "fd00::1", "192.0.2.1", "2001:db8::1"} {
		if forwardRefuses(netip.MustParseAddr(s)) {
			t.Errorf("%s is refused", s)
		}
	}
	if forwardRefuses(netip.MustParseAddr("fe80::1%eth0")) {
		t.Error("a link-local address with a zone, which only the resolver can give, is refused")
	}
}

// A name's addresses are tried in the resolver's order, skipping those A
// refuses, and the first that connects is the answer: one connection, to
// the destination.
func TestAForwardToANameConnectsToTheFirstAddressThatAnswers(t *testing.T) {
	var tried []netip.AddrPort
	n := stubNet{
		names: map[string][]netip.Addr{"b.example": {
			netip.MustParseAddr("ff02::1"),
			netip.MustParseAddr("::ffff:192.0.2.1"),
			netip.MustParseAddr("2001:db8::2"),
			netip.MustParseAddr("192.0.2.3"),
		}},
		dial_: func(to netip.AddrPort) error {
			if to.Addr() == netip.MustParseAddr("192.0.2.1") {
				return syscall.ECONNREFUSED
			}
			return nil
		},
		tried: &tried,
	}
	a := forwardOne(context.Background(), ipc.ForwardRequest{Kind: ipc.ForwardTCP, Port: 2222, Host: "b.example"}, n, discardLog())
	if a.Conn != nil {
		a.Conn.Close()
	}
	if a.Status != ipc.ForwardOK || a.Addr != netip.MustParseAddr("2001:db8::2") {
		t.Fatalf("got status %d, address %s", a.Status, a.Addr)
	}
	want := []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:2222"), netip.MustParseAddrPort("[2001:db8::2]:2222")}
	if !slices.Equal(tried, want) {
		t.Errorf("tried %v, want %v", tried, want)
	}
}

func TestAForwardSaysWhyItFailed(t *testing.T) {
	for _, c := range []struct {
		host   string
		err    error
		status ipc.ForwardStatus
	}{
		{"nowhere.example", nil, ipc.ForwardNoHost},
		{"empty.example", nil, ipc.ForwardNoHost},
		{"slowdns.example", nil, ipc.ForwardUnreachable},
		{"servfail.example", nil, ipc.ForwardUnreachable},
		{"stuck.example", nil, ipc.ForwardUnreachable},
		{"192.0.2.1", syscall.ECONNREFUSED, ipc.ForwardRefused},
		{"192.0.2.1", syscall.EHOSTUNREACH, ipc.ForwardUnreachable},
		{"192.0.2.1", syscall.ENETUNREACH, ipc.ForwardUnreachable},
		{"192.0.2.1", fmt.Errorf("dial: %w", context.DeadlineExceeded), ipc.ForwardUnreachable},
		{"192.0.2.1", syscall.EACCES, ipc.ForwardUnavailable},
	} {
		var tried []netip.AddrPort
		n := stubNet{
			names: map[string][]netip.Addr{"empty.example": {}},
			dial_: func(netip.AddrPort) error { return c.err },
			tried: &tried,
		}
		switch c.host {
		case "slowdns.example":
			n.lookup_ = func(_ context.Context, h string) ([]netip.Addr, error) {
				return nil, &net.DNSError{Err: "i/o timeout", Name: h, IsTimeout: true}
			}
		case "servfail.example":
			n.lookup_ = func(_ context.Context, h string) ([]netip.Addr, error) {
				return nil, &net.DNSError{Err: "server misbehaving", Name: h, IsTemporary: true}
			}
		case "stuck.example":
			n.lookup_ = func(context.Context, string) ([]netip.Addr, error) {
				return nil, fmt.Errorf("lookup: %w", context.DeadlineExceeded)
			}
		}
		a := forwardOne(context.Background(), ipc.ForwardRequest{Kind: ipc.ForwardTCP, Port: 22, Host: c.host}, n, discardLog())
		if a.Status != c.status || a.Conn != nil {
			t.Errorf("%s, %v: status %d, want %d", c.host, c.err, a.Status, c.status)
		}
	}
}

// The lookup and the connects share one ForwardConnectTimeout (jump.md
// §6.2): a slow resolver leaves less time to connect, so the role always
// answers before the spawner's ForwardTimeout kills it.
func TestASlowLookupLeavesLessTimeToConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var tried []netip.AddrPort
		var latest time.Time
		n := stubNet{
			lookup_: func(context.Context, string) ([]netip.Addr, error) {
				time.Sleep(ForwardConnectTimeout - 3*time.Second)
				return []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")}, nil
			},
			dialCtx: func(ctx context.Context) {
				d, ok := ctx.Deadline()
				if !ok {
					t.Error("a connect has no deadline")
				}
				if d.After(latest) {
					latest = d
				}
			},
			dial_: func(netip.AddrPort) error { return syscall.ECONNREFUSED },
			tried: &tried,
		}
		a := forwardOne(context.Background(), ipc.ForwardRequest{Kind: ipc.ForwardTCP, Port: 22, Host: "slow.example"}, n, discardLog())
		if a.Status != ipc.ForwardRefused {
			t.Errorf("status %d, want refused", a.Status)
		}
		if len(tried) == 0 {
			t.Fatal("no connect")
		}
		if limit := start.Add(ForwardConnectTimeout); latest.After(limit) {
			t.Errorf("a connect may run until %v after the start, past %v", latest.Sub(start), ForwardConnectTimeout)
		}
	})
}
