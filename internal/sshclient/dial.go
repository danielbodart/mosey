package sshclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
)

// ConnectError is a failure to reach the host: ssh's "connect to host H
// port P" (ssh.md §4.5).
type ConnectError struct {
	Host string
	Port int
	Err  error
}

func (e *ConnectError) Error() string {
	return fmt.Sprintf("connect to host %s port %d: %v", e.Host, e.Port, e.Err)
}
func (e *ConnectError) Unwrap() error { return e.Err }

// dialDirect resolves name and dials each address in turn, in the order
// the resolver gives. timeout applies to each address on its own, as ssh
// applies ConnectTimeout [ssh: ssh_config(5)]; one net.Dialer would divide
// it among the addresses (ssh.md §4.1).
func (t Transport) dialDirect(ctx context.Context, host, name string, port int, timeout time.Duration) (net.Conn, error) {
	dial := t.dial
	if dial == nil {
		dial = func(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, "tcp", addr)
		}
	}
	addrs, err := net.DefaultResolver.LookupHost(ctx, name)
	if err != nil {
		return nil, &ConnectError{Host: host, Port: port, Err: plain(err)}
	}
	var last error
	for _, a := range addrs {
		c, err := dial(ctx, net.JoinHostPort(a, strconv.Itoa(port)), timeout)
		if err == nil {
			return c, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		last = err
	}
	return nil, &ConnectError{Host: host, Port: port, Err: plain(last)}
}

// plain is the innermost cause of a dial error, so the message reads as
// ssh's does: "connection refused", not "dial tcp 1.2.3.4:22: connect:
// connection refused".
func plain(err error) error {
	var se *os.SyscallError
	if errors.As(err, &se) {
		return se.Err
	}
	var de *net.DNSError
	if errors.As(err, &de) {
		return errors.New(de.Err)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errors.New("timed out")
	}
	return err
}
