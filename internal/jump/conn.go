package jump

import (
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/danielbodart/mosey/internal/channel"
)

// Conn is a direct-tcp stream as a net.Conn: the SSH connection to B
// through A (jump.md §7.1). Its deadlines are the stream's, so
// ConnectTimeout bounds B's version and key exchange as on TCP (ssh.md
// §4.1).
type Conn struct {
	s *channel.Stream
}

var _ net.Conn = (*Conn)(nil)

// NewConn is s, a direct-tcp stream the client opened, as a net.Conn.
func NewConn(s *channel.Stream) *Conn { return &Conn{s: s} }

func (c *Conn) Read(p []byte) (int, error)  { return c.s.Read(p) }
func (c *Conn) Write(p []byte) (int, error) { return c.s.Write(p) }

// CloseWrite sends a FIN: A half-closes its TCP socket after the bytes
// before it, and B's bytes keep coming (jump.md §4.4).
func (c *Conn) CloseWrite() error { return c.s.CloseWrite() }

// Close ends the stream: after CloseWrite and a read to EOF it finishes by
// itself, and otherwise it is reset, and A closes the socket (agent.md
// §5.6, jump.md §4.4).
func (c *Conn) Close() error { return c.s.Close() }

// LocalAddr names A's end of the stream only for messages: the client has
// no address of its own on it.
func (c *Conn) LocalAddr() net.Addr { return Addr("") }

// RemoteAddr is [HostName]:Port, the destination the stream was opened
// to, with the network name jump. x/crypto's known_hosts check parses the
// remote address with net.SplitHostPort every time, also when it is given
// a host name (ssh.md §7), so it must parse; the check itself is by the
// name sshclient gives (jump.md §7.1).
func (c *Conn) RemoteAddr() net.Addr {
	return Addr("[" + c.s.Host() + "]:" + strconv.Itoa(int(c.s.Port())))
}

// Reached is the IP address A connected the stream to, which its ACCEPT
// carried (jump.md §4.3). B's UDP goes to it (§7.2).
func (c *Conn) Reached() netip.Addr { return c.s.Reached() }

func (c *Conn) SetDeadline(t time.Time) error {
	c.s.SetReadDeadline(t)
	return c.s.SetWriteDeadline(t)
}
func (c *Conn) SetReadDeadline(t time.Time) error  { return c.s.SetReadDeadline(t) }
func (c *Conn) SetWriteDeadline(t time.Time) error { return c.s.SetWriteDeadline(t) }

// Addr is an address through a jump host, as a net.Addr whose network is
// "jump".
type Addr string

func (a Addr) Network() string { return "jump" }
func (a Addr) String() string  { return string(a) }
