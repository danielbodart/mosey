package sshclient

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Bounds of the tap (ssh.md §6.3).
const (
	// maxTapVersion bounds the bytes before the first binary packet: the
	// lines a server may send before its version, and the version line
	// itself [RFC 4253 §4.2] [choice].
	maxTapVersion = 64 << 10
	// maxTapPacket is the largest packet_length the tap reads. RFC 4253
	// §6.1 says an implementation must take 35000 bytes in all; a key
	// exchange reply is far smaller, even with an RSA-16384 host key and
	// ML-KEM's 1088-byte ciphertext [derived].
	maxTapPacket = 35000
	// maxTapCandidates bounds the replies kept. A server sends one
	// [RFC 4253 §8, RFC 4419 §3] [choice].
	maxTapCandidates = 4
)

// The message numbers the tap reads [RFC 4253 §12, RFC 4419 §5].
const (
	msgNewKeys = 21
	// msgKexReply is the server's reply for every method of ssh.md §4.2:
	// SSH_MSG_KEXDH_REPLY [RFC 4253 §8], SSH_MSG_KEX_ECDH_REPLY [RFC 5656
	// §4], the curve25519 and mlkem768x25519 replies, which take its
	// number and shape [RFC 8731 §3; x/crypto mlkem.go].
	msgKexReply = 31
	// msgKexGexReply is SSH_MSG_KEX_DH_GEX_REPLY [RFC 4419 §3]. Group
	// exchange is not in ssh.md §4.2's list, but the tap reads its reply
	// too, so a change of that list needs no change here. Its message 31
	// is the group (two mpints), which is not three strings, so it gives
	// no candidate.
	msgKexGexReply = 33
)

// kexCandidate is one reply's host key K_S and signature of H, as the
// server sent them: SSH wire blobs [RFC 4253 §8].
type kexCandidate struct {
	hostKey, signature []byte
}

type tapState uint8

const (
	tapVersion tapState = iota // before the end of the version line
	tapPackets                 // reading plain binary packets
	tapDone                    // the server's NEWKEYS came: candidates are final
	tapFailed                  // something was malformed: no candidate, for ever
)

// kexTap is a read-only tap on the connection under x/crypto (ssh.md
// §6.3). x/crypto does not expose the server's signature over the
// exchange hash H, which a session-bind needs (ssh.md §6.2). Until each
// side sends NEWKEYS the packets are not encrypted and have no MAC [RFC
// 4253 §6, §7.3]. So the tap reads a copy of what the server sends: the
// version line, then binary packets, and it keeps the host key and the
// signature of each key exchange reply. At the server's NEWKEYS it stops
// for ever, because what comes after is encrypted.
//
// The tap never changes a byte, never holds a byte back, and never
// returns an error of its own: x/crypto reads and checks the same bytes
// on its own. A malformed packet only stops the tap with no candidate, so
// there is no bind and the agent is off (D25). A candidate is used only
// after it verifies against the host key known_hosts accepted, over the
// session identifier (signature).
type kexTap struct {
	net.Conn

	mu      sync.Mutex
	state   tapState
	seen    int    // bytes read in tapVersion
	pending []byte // the current line, or the current packet; at most 4+maxTapPacket bytes
	cands   []kexCandidate
}

func newKexTap(c net.Conn) *kexTap { return &kexTap{Conn: c} }

// Read is the connection's Read. The tap reads a copy of what it returns.
func (t *kexTap) Read(p []byte) (int, error) {
	n, err := t.Conn.Read(p)
	if n > 0 {
		t.feed(p[:n])
	}
	return n, err
}

// feed reads b, the next bytes from the server. It copies what it keeps,
// and never more than one packet, so its memory is bounded whatever the
// size of b.
func (t *kexTap) feed(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for len(b) > 0 {
		switch t.state {
		case tapVersion:
			b = t.version(b)
		case tapPackets:
			b = t.packet(b)
		default:
			return
		}
	}
}

// version skips lines up to and including the one that starts "SSH-"
// [RFC 4253 §4.2]. It keeps at most the first 4 bytes of each line: all
// it needs to know.
func (t *kexTap) version(b []byte) []byte {
	for i, c := range b {
		t.seen++
		if t.seen > maxTapVersion {
			t.fail()
			return nil
		}
		if c == '\n' {
			isVersion := bytes.HasPrefix(t.pending, []byte("SSH-"))
			t.pending = t.pending[:0]
			if isVersion {
				t.state = tapPackets
				return b[i+1:]
			}
			continue
		}
		if len(t.pending) < 4 {
			t.pending = append(t.pending, c)
		}
	}
	return nil
}

// packet adds bytes of the current packet [RFC 4253 §6]: first its
// 4-byte packet_length, then exactly the rest of it, so pending never
// holds more than one packet. A whole packet is read and dropped.
func (t *kexTap) packet(b []byte) []byte {
	if len(t.pending) < 4 {
		take := min(4-len(t.pending), len(b))
		t.pending = append(t.pending, b[:take]...)
		b = b[take:]
		if len(t.pending) < 4 {
			return b
		}
		// At least the padding_length byte, 4 bytes of padding and a
		// message number [RFC 4253 §6]; at most maxTapPacket.
		if n := binary.BigEndian.Uint32(t.pending); n < 6 || n > maxTapPacket {
			t.fail()
			return nil
		}
	}
	need := 4 + int(binary.BigEndian.Uint32(t.pending))
	take := min(need-len(t.pending), len(b))
	t.pending = append(t.pending, b[:take]...)
	b = b[take:]
	if len(t.pending) < need {
		return b
	}
	t.whole(t.pending[4:])
	t.pending = t.pending[:0]
	if t.state != tapPackets {
		return nil
	}
	return b
}

// whole reads one packet after its packet_length: padding_length, the
// payload and the padding [RFC 4253 §6]. The padding is at least 4 bytes
// and the payload at least the message number.
func (t *kexTap) whole(p []byte) {
	if len(p) < 1 {
		t.fail()
		return
	}
	pad := int(p[0])
	if pad < 4 || 1+pad >= len(p) {
		t.fail()
		return
	}
	payload := p[1 : len(p)-pad]
	switch payload[0] {
	case msgNewKeys:
		t.state = tapDone
	case msgKexReply, msgKexGexReply:
		hostKey, rest, ok1 := sshString(payload[1:])
		_, rest, ok2 := sshString(rest) // Q_S, or the mpint f
		sig, rest, ok3 := sshString(rest)
		if ok1 && ok2 && ok3 && len(rest) == 0 && len(t.cands) < maxTapCandidates {
			t.cands = append(t.cands, kexCandidate{
				hostKey:   bytes.Clone(hostKey),
				signature: bytes.Clone(sig),
			})
		}
	}
}

// fail stops the tap with no candidate (ssh.md §6.3: any doubt fails
// closed).
func (t *kexTap) fail() {
	t.state = tapFailed
	t.cands = nil
	t.pending = nil
}

// errNoKexSignature is why there is no verified signature.
var errNoKexSignature = errors.New("the server's key exchange reply was not read")

// signature is the server's signature blob over sessionID by hostKey:
// the candidate whose K_S is byte for byte hostKey, and whose signature
// hostKey verifies over sessionID (ssh.md §6.3). hostKey is the key that
// known_hosts accepted, and sessionID is H of the first key exchange [RFC
// 4253 §7.2], so a candidate that passes is the server's own signature
// over H. Candidates count only once the server's NEWKEYS has come.
func (t *kexTap) signature(hostKey ssh.PublicKey, sessionID []byte) ([]byte, error) {
	t.mu.Lock()
	state, cands := t.state, t.cands
	t.mu.Unlock()
	if state != tapDone || len(cands) == 0 {
		return nil, errNoKexSignature
	}
	if hostKey == nil || len(sessionID) == 0 {
		return nil, errors.New("no accepted host key or no session identifier")
	}
	want := hostKey.Marshal()
	err := errors.New("no key exchange reply carries the accepted host key")
	for _, c := range cands {
		if !bytes.Equal(c.hostKey, want) {
			continue
		}
		var sig struct {
			Format string
			Blob   []byte
			Rest   []byte `ssh:"rest"`
		}
		if e := ssh.Unmarshal(c.signature, &sig); e != nil || len(sig.Rest) != 0 {
			err = errors.New("the key exchange reply's signature is malformed")
			continue
		}
		if e := hostKey.Verify(sessionID, &ssh.Signature{Format: sig.Format, Blob: sig.Blob}); e != nil {
			err = fmt.Errorf("the key exchange reply's signature does not verify: %w", e)
			continue
		}
		return bytes.Clone(c.signature), nil
	}
	return nil, err
}

// sshString splits an RFC 4251 string off the front of b.
func sshString(b []byte) (s, rest []byte, ok bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}
