package sshclient

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// kexOver runs one key exchange with method kex between an x/crypto
// server with hostKey and an x/crypto client over a tap, on a loopback
// TCP connection (a net.Pipe has no buffer for the two version lines).
// It returns the tap, the host key the client accepted, and the session
// identifier of each side.
func kexOver(t *testing.T, kex string, hostKey ssh.Signer) (tap *kexTap, accepted ssh.PublicKey, clientSID, serverSID []byte) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	type side struct {
		sid []byte
		err error
	}
	server := make(chan side, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			server <- side{err: err}
			return
		}
		cfg := &ssh.ServerConfig{NoClientAuth: true}
		cfg.KeyExchanges = []string{kex}
		cfg.AddHostKey(hostKey)
		sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
		if err != nil {
			c.Close()
			server <- side{err: err}
			return
		}
		go ssh.DiscardRequests(reqs)
		go func() {
			for nc := range chans {
				nc.Reject(ssh.Prohibited, "no")
			}
		}()
		server <- side{sid: sc.SessionID()}
		t.Cleanup(func() { sc.Close() })
	}()
	conn, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	tap = newKexTap(conn)
	cfg := &ssh.ClientConfig{
		User: "u",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			accepted = key
			return nil
		},
	}
	cfg.KeyExchanges = []string{kex}
	sc, chans, reqs, err := ssh.NewClientConn(tap, "box:22", cfg)
	if err != nil {
		t.Fatalf("%s: %v", kex, err)
	}
	client := ssh.NewClient(sc, chans, reqs)
	t.Cleanup(func() { client.Close() })
	s := <-server
	if s.err != nil {
		t.Fatalf("%s: the server: %v", kex, s.err)
	}
	return tap, accepted, sc.SessionID(), s.sid
}

// The tap's verified signature is the one the x/crypto server made, for
// each key exchange method of ssh.md §4.2 and for group exchange, whose
// reply is message 33 (ssh.md §6.3), and for a post-quantum host key. Ed25519 and RSA PKCS #1 v1.5
// signatures are deterministic [RFC 8032 §5.1.6, RFC 8017 §8.2], so the
// test signs the session identifier with the server's key and compares.
func TestTheTapsSignatureIsTheServersForEachKeyExchange(t *testing.T) {
	ed, _ := newKey(t)
	methods := append(append([]string(nil), kexAlgorithms...), ssh.KeyExchangeDHGEXSHA256)
	for _, kex := range methods {
		t.Run(kex, func(t *testing.T) {
			tap, accepted, sid, serverSID := kexOver(t, kex, ed)
			if !bytes.Equal(sid, serverSID) {
				t.Fatal("the two sides have different session identifiers")
			}
			sig, err := tap.signature(accepted, sid)
			if err != nil {
				t.Fatal(err)
			}
			want, err := ed.Sign(rand.Reader, sid)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(sig, ssh.Marshal(want)) {
				t.Error("the tap's signature is not the server's")
			}
		})
	}
	// An ML-DSA signature is hedged, not deterministic [FIPS 204 §3.4],
	// so the test checks the tap's signature against the key instead.
	t.Run("an ssh-mldsa44-ed25519 host key", func(t *testing.T) {
		pq, _ := newCompositeKey(t)
		tap, accepted, sid, _ := kexOver(t, ssh.KeyExchangeMLKEM768X25519, pq)
		sig, err := tap.signature(accepted, sid)
		if err != nil {
			t.Fatal(err)
		}
		var got ssh.Signature
		if err := ssh.Unmarshal(sig, &got); err != nil {
			t.Fatal(err)
		}
		if got.Format != ssh.KeyAlgoMLDSA44Ed25519 || pq.PublicKey().Verify(sid, &got) != nil {
			t.Errorf("the tap's signature (%s) is not the server's", got.Format)
		}
	})
	t.Run("an RSA host key", func(t *testing.T) {
		priv, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		host, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		tap, accepted, sid, _ := kexOver(t, ssh.KeyExchangeCurve25519, host)
		sig, err := tap.signature(accepted, sid)
		if err != nil {
			t.Fatal(err)
		}
		var got ssh.Signature
		if err := ssh.Unmarshal(sig, &got); err != nil {
			t.Fatal(err)
		}
		want, err := host.(ssh.AlgorithmSigner).SignWithAlgorithm(rand.Reader, sid, got.Format)
		if err != nil {
			t.Fatal(err)
		}
		if got.Format == ssh.KeyAlgoRSA || !bytes.Equal(sig, ssh.Marshal(want)) {
			t.Errorf("the tap's signature (%s) is not the server's", got.Format)
		}
	})
}

// A key exchange whose reply carries another host key than the one
// accepted gives no signature: a bind must carry the key known_hosts
// accepted (ssh.md §6.3).
func TestTheTapGivesNoSignatureForAnotherHostKey(t *testing.T) {
	ed, _ := newKey(t)
	other, _ := newKey(t)
	tap, _, sid, _ := kexOver(t, ssh.KeyExchangeCurve25519, ed)
	if _, err := tap.signature(other.PublicKey(), sid); err == nil {
		t.Error("a signature for another host key")
	}
	if _, err := tap.signature(ed.PublicKey(), append(bytes.Clone(sid), 0)); err == nil {
		t.Error("a signature over another session identifier")
	}
}

// tapPacket is a plain binary packet [RFC 4253 §6] with padding to a
// multiple of 8, at least 4 bytes.
func tapPacket(payload ...byte) []byte {
	pad := 8 - (5+len(payload))%8
	if pad < 4 {
		pad += 8
	}
	b := binary.BigEndian.AppendUint32(nil, uint32(1+len(payload)+pad))
	b = append(b, byte(pad))
	b = append(b, payload...)
	return append(b, make([]byte, pad)...)
}

func wireString(s []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...)
}

// replyPacket is a key exchange reply of type typ: K_S, Q_S and the
// signature [RFC 4253 §8].
func replyPacket(typ byte, hostKey, q, sig []byte) []byte {
	return tapPacket(replyPayload(typ, hostKey, q, sig)...)
}

func replyPayload(typ byte, hostKey, q, sig []byte) []byte {
	p := []byte{typ}
	p = append(p, wireString(hostKey)...)
	p = append(p, wireString(q)...)
	return append(p, wireString(sig)...)
}

// serverStream is what a server sends up to and after its NEWKEYS: lines,
// its version, a KEXINIT stand-in, the reply, NEWKEYS, and bytes that
// stand for the encrypted rest.
func serverStream(parts ...[]byte) []byte {
	s := []byte("a line before the version\r\nSSH-2.0-test\r\n")
	s = append(s, tapPacket(20, 1, 2, 3)...)
	for _, p := range parts {
		s = append(s, p...)
	}
	return s
}

var (
	newKeys   = tapPacket(msgNewKeys)
	encrypted = bytes.Repeat([]byte{0xff}, 100)
)

// fed reads b through a tap, chunk bytes at a time, and checks that the
// tap passed on every byte unchanged.
func fed(t testing.TB, b []byte, chunk int) *kexTap {
	t.Helper()
	tap := newKexTap(&readConn{r: bytes.NewReader(b)})
	out, err := io.ReadAll(&chunkReader{tap, max(chunk, 1)})
	if err != nil || !bytes.Equal(out, b) {
		t.Fatalf("the tap changed the stream: %v", err)
	}
	return tap
}

// The tap reads a reply from the plain stream, and it gives the
// signature only if every check of ssh.md §6.3 holds. Anything else gives
// none, so the agent is off (D25).
func TestTheTapKeepsOnlyAReplyThatVerifies(t *testing.T) {
	host, _ := newKey(t)
	other, _ := newKey(t)
	sid := []byte(strings.Repeat("h", 32))
	sig, err := host.Sign(rand.Reader, sid)
	if err != nil {
		t.Fatal(err)
	}
	good := ssh.Marshal(sig)
	tampered := bytes.Clone(good)
	tampered[len(tampered)-1] ^= 1
	key := host.PublicKey().Marshal()
	reply := replyPacket(msgKexReply, key, []byte("Q_S"), good)

	for _, chunk := range []int{1, 7, 1 << 20} {
		if got, err := fed(t, serverStream(reply, newKeys, encrypted), chunk).signature(host.PublicKey(), sid); err != nil || !bytes.Equal(got, good) {
			t.Fatalf("chunks of %d: %v", chunk, err)
		}
	}
	if _, err := fed(t, serverStream(replyPacket(msgKexGexReply, key, []byte{1}, good), newKeys), 3).signature(host.PublicKey(), sid); err != nil {
		t.Errorf("a group exchange reply: %v", err)
	}

	for name, c := range map[string]struct {
		stream []byte
		key    ssh.PublicKey
	}{
		"a tampered signature":      {serverStream(replyPacket(msgKexReply, key, []byte("Q"), tampered), newKeys), host.PublicKey()},
		"another accepted host key": {serverStream(reply, newKeys), other.PublicKey()},
		"another key in the reply": {serverStream(replyPacket(msgKexReply, other.PublicKey().Marshal(), []byte("Q"), good), newKeys),
			host.PublicKey()},
		"no reply":               {serverStream(newKeys, reply), host.PublicKey()},
		"no NEWKEYS":             {serverStream(reply), host.PublicKey()},
		"another message number": {serverStream(replyPacket(32, key, []byte("Q"), good), newKeys), host.PublicKey()},
		"a byte after the reply": {serverStream(tapPacket(append(replyPayload(msgKexReply, key, []byte("Q"), good), 0)...), newKeys),
			host.PublicKey()},
		"padding under 4 bytes":     {serverStream(reply, []byte{0, 0, 0, 8, 3, 21, 0, 0, 0, 0, 0, 0}, newKeys), host.PublicKey()},
		"padding over the packet":   {serverStream(reply, []byte{0, 0, 0, 6, 9, 21, 0, 0, 0, 0}, newKeys), host.PublicKey()},
		"a packet over 35000 bytes": {serverStream(reply, binary.BigEndian.AppendUint32(nil, maxTapPacket+1)), host.PublicKey()},
		"a packet under 6 bytes":    {serverStream(reply, []byte{0, 0, 0, 5}, newKeys), host.PublicKey()},
		"no version line":           {append(bytes.Repeat([]byte("x"), maxTapVersion), '\n'), host.PublicKey()},
	} {
		if _, err := fed(t, c.stream, 5).signature(c.key, sid); err == nil {
			t.Errorf("%s: a signature", name)
		}
	}
}

// After the server's NEWKEYS the tap reads nothing more: the bytes are
// encrypted [RFC 4253 §7.3]. So its memory stays bounded however long the
// connection runs.
func TestTheTapStopsAtNewKeys(t *testing.T) {
	tap := fed(t, serverStream(newKeys, bytes.Repeat([]byte{0, 0, 0x88, 0xb8}, 1<<16)), 1<<20)
	if tap.state != tapDone || len(tap.pending) != 0 {
		t.Errorf("state %d, %d bytes held", tap.state, len(tap.pending))
	}
}

// readConn is a net.Conn that reads r: the tap needs only Read.
type readConn struct {
	net.Conn
	r io.Reader
}

func (c *readConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// chunkReader reads at most n bytes at a time.
type chunkReader struct {
	r io.Reader
	n int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(p) > c.n {
		p = p[:c.n]
	}
	return c.r.Read(p)
}
