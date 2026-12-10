package sshclient

import (
	"context"
	"net"
	"net/netip"
	"time"
)

// JumpDialer opens a byte stream to host and port through a jump host:
// a direct-tcp stream on the client's connection to A, which A connects
// before it answers (jump.md §4.3, §7.1). internal/jump's Carrier.DialTCP
// is one. The net.Conn must take deadlines, so that ConnectTimeout bounds
// the version and key exchange (ssh.md §4.1), and its RemoteAddr must
// parse with net.SplitHostPort (ssh.md §7). ctx bounds the wait for A.
type JumpDialer func(ctx context.Context, host string, port uint16) (net.Conn, error)

// dialJump is the dial through the jump host, in place of a TCP dial or a
// ProxyCommand (ssh.md §2.2, jump.md §7.1). B is the client's HostName
// and Port, which A resolves with its own resolver (G21 (2)).
// ConnectTimeout bounds A's connect, as it bounds a TCP connect (ssh.md
// §4.1).
func (t Transport) dialJump(ctx context.Context, hostName string, port int, timeout time.Duration) (net.Conn, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return t.Jump(ctx, hostName, uint16(port))
}

// reachedOf is the IP address that A connected a jump stream to, which
// B's UDP goes to (jump.md §7.2), or the zero Addr for a connection that
// did not go through a jump host.
func reachedOf(c net.Conn) netip.Addr {
	if r, ok := c.(interface{ Reached() netip.Addr }); ok {
		return r.Reached()
	}
	return netip.Addr{}
}
