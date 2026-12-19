package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
)

// The forward role, `mosey --serve=forward` (G21 (3), server.md §1,
// §2.14, jump.md §6): one request on fd 3, one socket connected to that
// request's destination, one answer, then exit. proto cannot make a
// socket, and the spawner keeps network input out of itself, so neither
// can do this. One process for each request is the limit a sandbox
// cannot give: seccomp cannot restrict connect(2) by address, and
// Landlock restricts it only by TCP port (jump.md §6.5). So the role is
// not sandboxed, and holds no key and no pty.

// Limits of the forward role (jump.md §6.2, §6.4, §17).
const (
	// ForwardConnectTimeout bounds the role's connect over all the
	// addresses of a name [choice: sshd has no bound of its own for
	// direct-tcpip; a bound keeps the spawner's count of requests in
	// progress small].
	ForwardConnectTimeout = 15 * time.Second
	// ForwardTimeout is how long the spawner waits for the role's answer
	// before it kills it [derived: ForwardConnectTimeout and 5 s for the
	// process to start and answer].
	ForwardTimeout = 20 * time.Second
	// MaxForwards is how many forward roles run at once for one session
	// [choice: a hand-up needs one at a time, the SSH exec and then the
	// flow].
	MaxForwards = 4
)

// forwardMalformed is the role's exit status for a malformed request
// (server.md §2.14 step 3): the status that means "another error".
const forwardMalformed = int(ipc.ForwardUnavailable)

// minAddrConnect is the least time a TCP connect to one address of
// several gets, so that a long list cannot starve each of them [choice:
// as Go's net.Dialer does].
const minAddrConnect = 2 * time.Second

// RunForward is `mosey --serve=forward`. ipcFD is its fd 3, one end of a
// socketpair from the spawner. It returns the process's exit status: 0
// once it has answered, whatever the answer, forwardMalformed for a
// malformed request, 1 for anything else.
func RunForward(ctx context.Context, ipcFD *os.File, log *slog.Logger) int {
	return runForward(ctx, ipcFD, log, systemNet{})
}

func runForward(ctx context.Context, ipcFD *os.File, log *slog.Logger, n forwardNet) int {
	conn, err := wrapRoleSocket(ipcFD, ipc.ForwardRole, ipc.Spawner)
	if err != nil {
		log.Error("taking over fd 3", "err", err)
		return 1
	}
	defer conn.Close()
	// The spawner writes the request at once; a spawner that does not is
	// gone or broken, and the role must not linger.
	conn.File().SetReadDeadline(time.Now().Add(ForwardTimeout))
	req, err := conn.RecvForwardRequest()
	if err != nil {
		log.Error("reading the request", "err", err)
		if errors.Is(err, ipc.ErrMalformed) {
			return forwardMalformed
		}
		return 1
	}
	ans := forwardOne(ctx, req, n, log)
	if ans.Conn != nil {
		// Closed only after the wait below: see waitForSpawnerClose.
		defer ans.Conn.Close()
	}
	if err := conn.SendForwardAnswer(ans); err != nil {
		log.Error("answering the spawner", "err", err)
		return 1
	}
	waitForSpawnerClose(conn.File())
	return 0
}

// waitForSpawnerClose waits until the spawner closes its end of fd 3, which
// it does once it has read the answer, or until the read deadline. Until
// then the role keeps both fd 3 and its own copy of the socket it sent. On
// darwin, the close of any Unix socket while descriptors are in flight,
// in this process or another, can start the kernel's collector of
// in-flight descriptors. A socket whose only references are in flight
// can then be taken for garbage and flushed, and the spawner's copy
// reads 0 bytes forever. The role's own exit right after the send did
// this in 13 of 200 runs ([M] 2026-12-10, dan-mac, macOS 15). With the
// wait on fd 3 alone and the socket closed before it, 28 of 1200 runs
// still failed, six test processes at once under CPU load; with the
// socket held too, none of 3000 did ([M] 2026-12-19, dan-mac, macOS 15,
// TestTheForwardRoleConnectsOnlyToItsDestination). The spawner writes
// nothing more, so any read ends at its close.
func waitForSpawnerClose(f *os.File) {
	var b [1]byte
	for {
		if _, err := f.Read(b[:]); err != nil {
			return
		}
	}
}

// forwardNet is the network as the role uses it, so that a test can
// stand in for the resolver and the connect.
type forwardNet interface {
	// lookup resolves a name to its addresses, in the resolver's order.
	lookup(ctx context.Context, host string) ([]netip.Addr, error)
	// dial connects one socket of kind to to, and returns it as a file
	// of its own.
	dial(ctx context.Context, kind ipc.ForwardKind, to netip.AddrPort) (*os.File, error)
}

// forwardOne does the role's one request (jump.md §6): it resolves the
// host if it is a name, drops each address A refuses, connects to the
// first address it can, and says what came of it.
func forwardOne(ctx context.Context, req ipc.ForwardRequest, n forwardNet, log *slog.Logger) ipc.ForwardAnswer {
	// One deadline covers the lookup and every connect: ForwardConnectTimeout
	// is for the request (jump.md §6.2), and ForwardTimeout is derived from
	// it, so a slow resolver must not get a budget of its own.
	deadline := time.Now().Add(ForwardConnectTimeout)
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(req.Host); err == nil {
		// An IP literal is used as it is (§6.2).
		addrs = []netip.Addr{a}
	} else {
		lctx, cancel := context.WithDeadline(ctx, deadline)
		addrs, err = n.lookup(lctx, req.Host)
		cancel()
		if err != nil || len(addrs) == 0 {
			log.Info("resolving the name", "err", err)
			return ipc.ForwardAnswer{Status: lookupStatus(err)}
		}
	}
	var allowed []netip.Addr
	for _, a := range addrs {
		if a = a.Unmap(); !forwardRefuses(a) {
			allowed = append(allowed, a)
		}
	}
	if len(allowed) == 0 {
		log.Info("every address is one A refuses", "addresses", len(addrs))
		return ipc.ForwardAnswer{Status: ipc.ForwardForbidden}
	}
	status := ipc.ForwardUnavailable
	for i, a := range allowed {
		// The time left is shared over the addresses left (§6.2), as
		// net.Dialer shares it over the addresses of a name.
		left := time.Until(deadline)
		if left <= 0 {
			status = ipc.ForwardUnreachable
			break
		}
		each := max(left/time.Duration(len(allowed)-i), min(minAddrConnect, left))
		dctx, cancel := context.WithTimeout(ctx, each)
		f, err := n.dial(dctx, req.Kind, netip.AddrPortFrom(a, req.Port))
		cancel()
		if err == nil {
			log.Info("connected", "kind", req.Kind, "to", a)
			return ipc.ForwardAnswer{Status: ipc.ForwardOK, Addr: a.WithZone(""), Conn: f}
		}
		status = connectStatus(err)
		log.Info("connecting", "kind", req.Kind, "to", a, "err", err)
	}
	return ipc.ForwardAnswer{Status: status}
}

// forwardRefuses says whether a is an address that no host can serve, so
// the role connects to none (jump.md §6.3) [derived: the rules of the
// credential line's addr, bootstrap.md §6.3]: unspecified, multicast, the
// limited broadcast, or IPv6 link-local with no zone, which a name or a
// literal from the client cannot carry. Loopback and private addresses
// are permitted, as sshd's direct-tcpip permits them.
func forwardRefuses(a netip.Addr) bool {
	a = a.Unmap()
	return !a.IsValid() || a.IsUnspecified() || a.IsMulticast() ||
		a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) ||
		a.Is6() && a.IsLinkLocalUnicast() && a.Zone() == ""
}

// lookupStatus is the status a failed lookup gives (server.md §2.14): a
// name that does not exist, or has no address, is no-host; a resolver
// that does not answer in time is "no answer in time", not proof that
// the name does not exist.
func lookupStatus(err error) ipc.ForwardStatus {
	var de *net.DNSError
	switch {
	case err == nil, errors.As(err, &de) && de.IsNotFound:
		return ipc.ForwardNoHost
	case errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &de) && (de.IsTimeout || de.IsTemporary):
		return ipc.ForwardUnreachable
	}
	return ipc.ForwardNoHost
}

// connectStatus is the status a failed connect gives (server.md §2.14).
func connectStatus(err error) ipc.ForwardStatus {
	var ne net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return ipc.ForwardRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout(),
		errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH),
		errors.Is(err, syscall.ETIMEDOUT):
		return ipc.ForwardUnreachable
	}
	return ipc.ForwardUnavailable
}

// systemNet is the host's own resolver and sockets.
type systemNet struct{}

// lookup uses Go's own resolver, which reads /etc/hosts and
// /etc/resolv.conf as getaddrinfo does, and no ssh or mosey config: "A
// resolves the name with DNS only" (G21 (2), jump.md §6.2).
func (systemNet) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return (&net.Resolver{PreferGo: true}).LookupNetIP(ctx, "ip", host)
}

func (systemNet) dial(ctx context.Context, kind ipc.ForwardKind, to netip.AddrPort) (*os.File, error) {
	var c interface {
		File() (*os.File, error)
		Close() error
	}
	switch kind {
	case ipc.ForwardTCP:
		tc, err := (&net.Dialer{}).DialContext(ctx, "tcp", to.String())
		if err != nil {
			return nil, err
		}
		c = tc.(*net.TCPConn)
	case ipc.ForwardUDP:
		// connect(2) on a UDP socket sends nothing and waits for nothing:
		// the first address the kernel can route wins (§6.2). Connected,
		// the socket takes datagrams from the destination alone (RFC 1122
		// §4.1.3.4), so a flow cannot relay for other senders (§4.5).
		uc, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(to))
		if err != nil {
			return nil, err
		}
		c = uc
	default:
		return nil, fmt.Errorf("a forward of %s", kind)
	}
	defer c.Close()
	// A copy of its own, for the spawner, which passes it on to proto.
	return c.File()
}
