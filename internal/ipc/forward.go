package ipc

import (
	"fmt"
	"net/netip"
	"os"

	"github.com/danielbodart/mosey/internal/hostname"
)

// The forwarding of G21 (server.md §2.14, jump.md §6): proto asks the
// spawner for a connection with Forward, the spawner starts the forward
// role and writes it a ForwardRequest on its fd 3, the role answers with a
// ForwardAnswer and the connected socket, and the spawner hands that to
// proto in ForwardConn. The request and the answer are not Messages: they
// have no type byte, because the role's socket carries nothing else, one
// of each, and then the role exits.

// ForwardKind is what a forward connects: a TCP stream or a connected UDP
// socket.
type ForwardKind uint8

const (
	ForwardTCP ForwardKind = 1
	ForwardUDP ForwardKind = 2
)

func (k ForwardKind) String() string {
	switch k {
	case ForwardTCP:
		return "tcp"
	case ForwardUDP:
		return "udp"
	}
	return fmt.Sprintf("kind %d", uint8(k))
}

// ForwardStatus is the result of a forward, server.md §2.14's table. Each
// becomes the RESET reason beside it there; 0 is an ACCEPT.
type ForwardStatus uint8

const (
	ForwardOK ForwardStatus = 0
	// ForwardNoHost: the name does not resolve.
	ForwardNoHost ForwardStatus = 1
	// ForwardForbidden: every address is one the role refuses (jump.md
	// §6.3).
	ForwardForbidden ForwardStatus = 2
	// ForwardRefused: the destination refused the connection.
	ForwardRefused ForwardStatus = 3
	// ForwardUnreachable: no answer in time, or no route.
	ForwardUnreachable ForwardStatus = 4
	// ForwardLimit: too many forwards in progress. Only the spawner says
	// it, never the role.
	ForwardLimit ForwardStatus = 5
	// ForwardUnavailable: the role could not start, or another error.
	ForwardUnavailable ForwardStatus = 6
)

// Forward is proto's request for one connection to a destination that a
// client's direct-tcp or direct-udp OPEN named (server.md §3.3). ID is
// larger than every earlier Forward's in the session; the spawner checks
// that, since ipc sees one message at a time.
type Forward struct {
	ID   uint32
	Kind ForwardKind
	// Port is 1..65535.
	Port uint16
	// Host is a hostname.ValidDestination: an IP literal or a DNS name.
	Host string
}

// ForwardConn is the spawner's one answer to a Forward with the same ID:
// on ForwardOK, the address the role connected to and the connected
// socket, non-blocking, whose kind and family the spawner checked; on any
// other status, neither.
type ForwardConn struct {
	ID     uint32
	Status ForwardStatus
	Addr   netip.Addr
	Conn   *os.File
}

// ForwardRequest is what the spawner writes to the forward role's fd 3:
// Forward's fields without the id (server.md §2.14 step 2). The
// destination goes here, not in argv, which other users can read.
type ForwardRequest struct {
	Kind ForwardKind
	Port uint16
	Host string
}

// ForwardAnswer is the role's one answer on fd 3 (server.md §2.14 step
// 3): a status, and on ForwardOK the address it connected to and the
// socket.
type ForwardAnswer struct {
	Status ForwardStatus
	Addr   netip.Addr
	Conn   *os.File
}

// The bounds of the two records [derived: their layouts].
const (
	// MaxForwardRequest is kind, port, the host's length and the longest
	// host.
	MaxForwardRequest = 1 + 2 + 1 + hostname.MaxDestination
	// MaxForwardAnswer is a status, an address length and an IPv6 address.
	MaxForwardAnswer = 1 + 1 + 16
)

// appendForwardRequest writes kind (1), port (2), the host's length (1)
// and the host: Forward's layout after its id.
func appendForwardRequest(b []byte, r ForwardRequest) []byte {
	b = append(b, byte(r.Kind), byte(r.Port>>8), byte(r.Port), byte(len(r.Host)))
	return append(b, r.Host...)
}

// parseForwardRequest reads appendForwardRequest's layout, which must be
// all of b, every field in its range: the spawner is not sandboxed, and
// the role is the one that resolves, so a host gets there only if it is
// one the client's OPEN could name (jump.md §4.2).
func parseForwardRequest(b []byte, what string) (ForwardRequest, error) {
	if len(b) < 4 {
		return ForwardRequest{}, malformed("%s is short", what)
	}
	r := ForwardRequest{Kind: ForwardKind(b[0]), Port: uint16(b[1])<<8 | uint16(b[2])}
	if r.Kind != ForwardTCP && r.Kind != ForwardUDP {
		return ForwardRequest{}, malformed("%s of kind %d", what, b[0])
	}
	if r.Port == 0 {
		return ForwardRequest{}, malformed("%s to port 0", what)
	}
	if n := int(b[3]); n != len(b)-4 {
		return ForwardRequest{}, malformed("%s's host is %d bytes, said to be %d", what, len(b)-4, n)
	}
	r.Host = string(b[4:])
	if !hostname.ValidDestination(r.Host) {
		return ForwardRequest{}, malformed("%s's host is not a host", what)
	}
	return r, nil
}

// appendForwardResult writes a status, and for ForwardOK the address's
// length (4 or 16) and the address.
func appendForwardResult(b []byte, status ForwardStatus, addr netip.Addr) []byte {
	b = append(b, byte(status))
	if status != ForwardOK {
		return b
	}
	if addr.Is4() {
		v := addr.As4()
		return append(append(b, 4), v[:]...)
	}
	v := addr.As16()
	return append(append(b, 16), v[:]...)
}

// parseForwardResult reads appendForwardResult's layout, which must be all
// of b: a known status; for ForwardOK an address of 4 or 16 bytes that a
// connected socket can have, so not unspecified, not IPv4-mapped, and
// never multicast or the limited broadcast, which the role refuses
// (jump.md §6.3); and for any other status nothing more.
func parseForwardResult(b []byte, what string) (ForwardStatus, netip.Addr, error) {
	if len(b) < 1 {
		return 0, netip.Addr{}, malformed("%s has no status", what)
	}
	status := ForwardStatus(b[0])
	if status > ForwardUnavailable {
		return 0, netip.Addr{}, malformed("%s status %d", what, b[0])
	}
	if status != ForwardOK {
		if len(b) != 1 {
			return 0, netip.Addr{}, malformed("%s with status %d is %d bytes", what, status, len(b))
		}
		return status, netip.Addr{}, nil
	}
	if len(b) < 2 || int(b[1]) != len(b)-2 {
		return 0, netip.Addr{}, malformed("%s's address is cut", what)
	}
	var a netip.Addr
	switch b[1] {
	case 4:
		a = netip.AddrFrom4([4]byte(b[2:]))
	case 16:
		a = netip.AddrFrom16([16]byte(b[2:]))
	default:
		return 0, netip.Addr{}, malformed("%s's address is %d bytes", what, b[1])
	}
	if a.Is4In6() || a.IsUnspecified() || a.IsMulticast() || a == broadcast4 {
		return 0, netip.Addr{}, malformed("%s's address is %s", what, a)
	}
	return status, a, nil
}

var broadcast4 = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// MarshalForwardRequest encodes r, refusing what ParseForwardRequest
// would.
func MarshalForwardRequest(r ForwardRequest) ([]byte, error) {
	b := appendForwardRequest(nil, r)
	if _, err := ParseForwardRequest(b); err != nil {
		return nil, fmt.Errorf("ipc: refusing to send a forward request: %w", err)
	}
	return b, nil
}

// ParseForwardRequest reads the request on the forward role's fd 3, as
// Parse reads Forward after its id (server.md §2.14 step 3).
func ParseForwardRequest(b []byte) (ForwardRequest, error) {
	if len(b) > MaxForwardRequest {
		return ForwardRequest{}, malformed("a forward request of %d bytes", len(b))
	}
	return parseForwardRequest(b, "the forward request")
}

// MarshalForwardAnswer encodes a without its socket, refusing what
// ParseForwardAnswer would.
func MarshalForwardAnswer(a ForwardAnswer) ([]byte, error) {
	if a.Status != ForwardOK && a.Addr.IsValid() {
		return nil, fmt.Errorf("ipc: a forward answer with status %d has an address", a.Status)
	}
	b := appendForwardResult(nil, a.Status, a.Addr)
	if _, err := ParseForwardAnswer(b); err != nil {
		return nil, fmt.Errorf("ipc: refusing to send a forward answer: %w", err)
	}
	return b, nil
}

// ParseForwardAnswer reads the forward role's answer, without its socket.
// The role never says ForwardLimit, which is the spawner's alone.
func ParseForwardAnswer(b []byte) (ForwardAnswer, error) {
	if len(b) > MaxForwardAnswer {
		return ForwardAnswer{}, malformed("a forward answer of %d bytes", len(b))
	}
	status, addr, err := parseForwardResult(b, "the forward answer")
	if err != nil {
		return ForwardAnswer{}, err
	}
	if status == ForwardLimit {
		return ForwardAnswer{}, malformed("the forward role said limit")
	}
	return ForwardAnswer{Status: status, Addr: addr}, nil
}

// SendForwardRequest is the spawner's write of r to the forward role.
func (c *Conn) SendForwardRequest(r ForwardRequest) error {
	if c.self != Spawner || c.peer != ForwardRole {
		return fmt.Errorf("ipc: %s does not send a forward request to %s", c.self, c.peer)
	}
	b, err := MarshalForwardRequest(r)
	if err != nil {
		return err
	}
	return c.send(b, nil, r)
}

// RecvForwardRequest is the forward role's read of its one request. A
// request that comes with an fd is refused, and the fd closed.
func (c *Conn) RecvForwardRequest() (ForwardRequest, error) {
	if c.self != ForwardRole || c.peer != Spawner {
		return ForwardRequest{}, fmt.Errorf("ipc: %s does not receive a forward request from %s", c.self, c.peer)
	}
	b, fds, err := c.recvRecord()
	if err != nil {
		return ForwardRequest{}, err
	}
	if len(fds) > 0 {
		closeFDs(fds)
		return ForwardRequest{}, malformed("a forward request came with %d fds", len(fds))
	}
	return ParseForwardRequest(b)
}

// SendForwardAnswer is the forward role's answer: a.Conn goes with it on
// ForwardOK, and must be nil otherwise.
func (c *Conn) SendForwardAnswer(a ForwardAnswer) error {
	if c.self != ForwardRole || c.peer != Spawner {
		return fmt.Errorf("ipc: %s does not send a forward answer to %s", c.self, c.peer)
	}
	b, err := MarshalForwardAnswer(a)
	if err != nil {
		return err
	}
	var fs []*os.File
	if a.Status == ForwardOK {
		fs = []*os.File{a.Conn}
	} else if a.Conn != nil {
		return fmt.Errorf("ipc: a forward answer with status %d carries no file", a.Status)
	}
	return c.send(b, fs, a)
}

// RecvForwardAnswer is the spawner's read of the role's answer: exactly
// one fd with ForwardOK, none with any other status. Anything else is
// refused, and every fd that came is closed. The caller still checks
// what kind of fd it is (server.md §2.14 step 4).
func (c *Conn) RecvForwardAnswer() (ForwardAnswer, error) {
	if c.self != Spawner || c.peer != ForwardRole {
		return ForwardAnswer{}, fmt.Errorf("ipc: %s does not receive a forward answer from %s", c.self, c.peer)
	}
	b, fds, err := c.recvRecord()
	if err != nil {
		return ForwardAnswer{}, err
	}
	a, err := ParseForwardAnswer(b)
	if err != nil {
		closeFDs(fds)
		return ForwardAnswer{}, err
	}
	want := 0
	if a.Status == ForwardOK {
		want = 1
	}
	if len(fds) != want {
		closeFDs(fds)
		return ForwardAnswer{}, malformed("a forward answer with status %d came with %d fds", a.Status, len(fds))
	}
	if want == 1 {
		fs, err := wrapFDs(fds, c.peer)
		if err != nil {
			return ForwardAnswer{}, err
		}
		a.Conn = fs[0]
	}
	return a, nil
}

// recvRecord reads one record that is not a Message, with any fds that
// came with it, and copies it out of the Conn's buffer.
func (c *Conn) recvRecord() ([]byte, []int, error) {
	n, fds, err := c.read()
	if err != nil {
		return nil, nil, err
	}
	if n > MaxMessage {
		closeFDs(fds)
		return nil, nil, malformed("over %d bytes", MaxMessage)
	}
	b := append([]byte(nil), c.buf[:n]...)
	clear(c.buf[:n])
	return b, fds, nil
}
