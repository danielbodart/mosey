package atspibus

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

// fakeBus is a message bus for tests, on a Unix socket in the test's
// directory. It follows gokit's dbustest (the SASL handshake, framed
// messages, serials written into the encoded header), and adds what an
// AT-SPI test needs: more than one client, each with a unique name, and
// the routing of calls, replies and errors between them by destination.
// A name that a client asks for is its own. A signal goes to every other
// client, whatever match rules it asked for. So a test has the bridge,
// a registry and a screen reader on one bus, each a godbus connection.
type fakeBus struct {
	address string

	mu      sync.Mutex
	clients map[string]*fakeClient
	owners  map[string]string
	next    int
	serial  uint32
}

type fakeClient struct {
	name string
	conn net.Conn
	mu   sync.Mutex
}

const busName = "org.freedesktop.DBus"

// shortDir is a throwaway directory for the bus's socket. A unix
// socket's path must fit in 108 bytes (104 on macOS), and t.TempDir's
// holds the test's name. On macOS it is under /tmp, because $TMPDIR there
// is long too, as in internal/server's tests (server.md §10).
func shortDir(t *testing.T) string {
	t.Helper()
	parent := ""
	if runtime.GOOS == "darwin" {
		parent = "/tmp"
	}
	d, err := os.MkdirTemp(parent, "atspi")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func newFakeBus(t *testing.T) *fakeBus {
	t.Helper()
	path := filepath.Join(shortDir(t), "bus")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeBus{address: "unix:path=" + path, clients: map[string]*fakeClient{}, owners: map[string]string{}, serial: 1000}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		b.closeAll()
	})
	return b
}

// closeAll drops every client, as a bus that ends does.
func (b *fakeBus) closeAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.clients {
		c.conn.Close()
	}
}

func (b *fakeBus) serve(conn net.Conn) {
	defer conn.Close()
	in := bufio.NewReader(conn)
	if !authenticate(conn, in) {
		return
	}
	b.mu.Lock()
	b.next++
	c := &fakeClient{name: ":1." + strconv.Itoa(b.next), conn: conn}
	b.clients[c.name] = c
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.clients, c.name)
		for n, o := range b.owners {
			if o == c.name {
				delete(b.owners, n)
			}
		}
		b.mu.Unlock()
	}()
	for {
		raw, err := readMessage(in)
		if err != nil {
			return
		}
		raw = withSender(raw, c.name)
		msg, err := dbus.DecodeMessage(bytes.NewReader(raw))
		if err != nil {
			return
		}
		b.route(c, msg, raw)
	}
}

// readMessage reads one message's bytes. A message is forwarded as it
// came, but for the sender that the bus adds: godbus decodes a struct as
// []any, which it would encode again as av.
func readMessage(in *bufio.Reader) ([]byte, error) {
	head := make([]byte, 16)
	if _, err := io.ReadFull(in, head); err != nil {
		return nil, err
	}
	order := order(head)
	fields := int(order.Uint32(head[12:16]))
	body := int(order.Uint32(head[4:8]))
	if fields > 1<<20 || body > 1<<24 {
		return nil, io.ErrUnexpectedEOF
	}
	rest := make([]byte, pad8(16+fields)-16+body)
	if _, err := io.ReadFull(in, rest); err != nil {
		return nil, err
	}
	return append(head, rest...), nil
}

func order(head []byte) interface {
	binary.ByteOrder
	binary.AppendByteOrder
} {
	if head[0] == 'B' {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

func pad8(n int) int { return (n + 7) &^ 7 }

// withSender is the message raw with the header field SENDER (7) set to
// name, put after the fields that it has.
func withSender(raw []byte, name string) []byte {
	order := order(raw)
	fields := int(order.Uint32(raw[12:16]))
	body := raw[pad8(16+fields):]
	out := append([]byte{}, raw[:16+fields]...)
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	out = append(out, byte(dbus.FieldSender), 1, 's', 0)
	out = order.AppendUint32(out, uint32(len(name)))
	out = append(out, name...)
	out = append(out, 0)
	order.PutUint32(out[12:16], uint32(len(out)-16))
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	return append(out, body...)
}

// authenticate is the server's half of SASL, as dbustest's.
func authenticate(conn net.Conn, in *bufio.Reader) bool {
	if nul, err := in.ReadByte(); err != nil || nul != 0 {
		return false
	}
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return false
		}
		line = strings.TrimRight(line, "\r\n")
		var reply string
		switch {
		case line == "AUTH":
			reply = "REJECTED EXTERNAL"
		case strings.HasPrefix(line, "AUTH EXTERNAL"):
			reply = "OK 0123456789abcdef0123456789abcdef"
		case line == "BEGIN":
			return true
		default:
			reply = "ERROR"
		}
		if _, err := io.WriteString(conn, reply+"\r\n"); err != nil {
			return false
		}
	}
}

func header[T any](m *dbus.Message, f dbus.HeaderField) T {
	v, _ := m.Headers[f].Value().(T)
	return v
}

func (b *fakeBus) route(from *fakeClient, msg *dbus.Message, raw []byte) {
	dest := header[string](msg, dbus.FieldDestination)
	if msg.Type == dbus.TypeMethodCall && dest == busName {
		b.answer(from, msg)
		return
	}
	b.mu.Lock()
	if owner, ok := b.owners[dest]; ok {
		dest = owner
	}
	to := b.clients[dest]
	var all []*fakeClient
	if dest == "" {
		for _, c := range b.clients {
			if c != from {
				all = append(all, c)
			}
		}
	}
	b.mu.Unlock()
	if dest == "" {
		for _, c := range all {
			c.write(raw)
		}
		return
	}
	if to == nil {
		if msg.Type == dbus.TypeMethodCall {
			b.reply(from, msg, "org.freedesktop.DBus.Error.ServiceUnknown", "no such name")
		}
		return
	}
	to.write(raw)
}

// answer answers a call to the bus itself.
func (b *fakeBus) answer(from *fakeClient, msg *dbus.Message) {
	switch header[string](msg, dbus.FieldMember) {
	case "Hello":
		b.reply(from, msg, "", from.name)
	case "RequestName":
		name, _ := msg.Body[0].(string)
		b.mu.Lock()
		b.owners[name] = from.name
		b.mu.Unlock()
		b.reply(from, msg, "", uint32(1))
		// godbus takes a call to a name only once the bus said that
		// the name is its own, as dbus-daemon does.
		b.send(from, &dbus.Message{Type: dbus.TypeSignal, Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldPath:        dbus.MakeVariant(dbus.ObjectPath("/org/freedesktop/DBus")),
			dbus.FieldInterface:   dbus.MakeVariant(busName),
			dbus.FieldMember:      dbus.MakeVariant("NameAcquired"),
			dbus.FieldDestination: dbus.MakeVariant(from.name),
			dbus.FieldSender:      dbus.MakeVariant(busName),
			dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(name)),
		}, Body: []any{name}})
	case "GetNameOwner":
		name, _ := msg.Body[0].(string)
		b.mu.Lock()
		owner := b.owners[name]
		b.mu.Unlock()
		b.reply(from, msg, "", owner)
	default:
		// AddMatch, RemoveMatch and the rest: done.
		b.reply(from, msg, "")
	}
}

// reply sends to a reply to call from the bus: an error when errName is
// set.
func (b *fakeBus) reply(to *fakeClient, call *dbus.Message, errName string, body ...any) {
	headers := map[dbus.HeaderField]dbus.Variant{
		dbus.FieldReplySerial: dbus.MakeVariant(call.Serial()),
		dbus.FieldDestination: dbus.MakeVariant(to.name),
		dbus.FieldSender:      dbus.MakeVariant(busName),
	}
	m := &dbus.Message{Type: dbus.TypeMethodReply, Headers: headers, Body: body}
	if errName != "" {
		headers[dbus.FieldErrorName] = dbus.MakeVariant(errName)
		m.Type = dbus.TypeError
	}
	if len(body) > 0 {
		headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(body...))
	}
	b.send(to, m)
}

// send sends a message of the bus's own, with the bus's next serial,
// which godbus does not set on a message that it did not send.
func (b *fakeBus) send(to *fakeClient, m *dbus.Message) {
	var buf bytes.Buffer
	if err := m.EncodeTo(&buf, binary.LittleEndian); err != nil {
		panic(err)
	}
	b.mu.Lock()
	b.serial++
	binary.LittleEndian.PutUint32(buf.Bytes()[8:12], b.serial)
	b.mu.Unlock()
	to.write(buf.Bytes())
}

func (c *fakeClient) write(p []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conn.Write(p)
}
