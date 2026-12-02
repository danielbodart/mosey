package sshclient

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/danielbodart/mosey/internal/agent"
)

// referenceTap reads a whole server stream at once, as ssh.md §6.3 says,
// with no state carried between reads: the reference the tap must agree
// with. It returns the candidates, which count only once the server's
// NEWKEYS has come.
func referenceTap(b []byte) []kexCandidate {
	i := 0
	for {
		j := bytes.IndexByte(b[i:], '\n')
		if j < 0 || i+j+1 > maxTapVersion {
			return nil
		}
		line := b[i : i+j]
		i += j + 1
		if bytes.HasPrefix(line, []byte("SSH-")) {
			break
		}
	}
	var cands []kexCandidate
	for {
		if len(b)-i < 4 {
			return nil
		}
		n := int(binary.BigEndian.Uint32(b[i:]))
		if n < 6 || n > maxTapPacket || len(b)-i-4 < n {
			return nil
		}
		p := b[i+4 : i+4+n]
		i += 4 + n
		pad := int(p[0])
		if pad < 4 || 1+pad >= len(p) {
			return nil
		}
		payload := p[1 : len(p)-pad]
		switch payload[0] {
		case msgNewKeys:
			return cands
		case msgKexReply, msgKexGexReply:
			k, rest, ok1 := sshString(payload[1:])
			_, rest, ok2 := sshString(rest)
			s, rest, ok3 := sshString(rest)
			if ok1 && ok2 && ok3 && len(rest) == 0 && len(cands) < maxTapCandidates {
				cands = append(cands, kexCandidate{k, s})
			}
		}
	}
}

// FuzzKexTap: the tap passes on every byte unchanged, in reads of any
// size; its candidates are exactly the reference's, so every one comes
// from a reply packet (31 or 33) before the server's NEWKEYS; and it holds
// at most one packet and maxTapCandidates candidates (ssh.md §9).
func FuzzKexTap(f *testing.F) {
	host, _ := newKey(f)
	key := host.PublicKey().Marshal()
	f.Add(serverStream(replyPacket(msgKexReply, key, []byte("Q_S"), []byte("sig")), newKeys, encrypted), uint16(1))
	f.Add(serverStream(replyPacket(msgKexReply, key, []byte("Q_S"), []byte("sig")), newKeys, encrypted), uint16(4096))
	f.Add(serverStream(tapPacket(31, 0, 0, 0, 1, 2, 0, 0, 0, 1, 2), replyPacket(msgKexGexReply, key, []byte{1}, []byte("s")), newKeys), uint16(9))
	f.Add(serverStream(newKeys, replyPacket(msgKexReply, key, nil, nil)), uint16(3))
	f.Add([]byte("SSH-2.0-x\n\x00\x00\x00\x0c\x0a\x15"), uint16(2))
	f.Fuzz(func(t *testing.T, stream []byte, chunk uint16) {
		tap := newKexTap(&readConn{r: bytes.NewReader(stream)})
		var out []byte
		buf := make([]byte, int(chunk)%8192+1)
		for {
			n, err := tap.Read(buf)
			out = append(out, buf[:n]...)
			if cap(tap.pending) > 2*(4+maxTapPacket) || len(tap.cands) > maxTapCandidates {
				t.Fatalf("the tap holds %d bytes and %d candidates", cap(tap.pending), len(tap.cands))
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(out, stream) {
			t.Fatal("the tap changed the stream")
		}
		var got []kexCandidate
		if tap.state == tapDone {
			got = tap.cands
		}
		want := referenceTap(stream)
		if len(got) != len(want) {
			t.Fatalf("%d candidates, the reference has %d", len(got), len(want))
		}
		for i := range got {
			if !bytes.Equal(got[i].hostKey, want[i].hostKey) || !bytes.Equal(got[i].signature, want[i].signature) {
				t.Fatalf("candidate %d is not the reference's", i)
			}
		}
	})
}

// FuzzAgentStub: on any frames from the far side, the stub answers each
// whole frame within its bounds with an identities answer with 0 keys
// (for exactly a bare identities request) or a failure, and nothing else;
// it answers at most maxStubFrames frames, and none over
// agent.MaxCaptureFrame (ssh.md §6.4, §9).
func FuzzAgentStub(f *testing.F) {
	f.Add([]byte{0, 0, 0, 1, agentRequestIdentities})
	f.Add([]byte{0, 0, 0, 1, agentRequestIdentities, 0, 0, 0, 2, 13, 0, 0, 0})
	f.Add(bytes.Repeat([]byte{0, 0, 0, 1, agentRequestIdentities}, maxStubFrames+2))
	f.Add(binary.BigEndian.AppendUint32(nil, agent.MaxCaptureFrame+1))
	f.Fuzz(func(t *testing.T, in []byte) {
		var out bytes.Buffer
		serveStub(struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(in), &out})
		identities := []byte{0, 0, 0, 5, agentIdentitiesAnswer, 0, 0, 0, 0}
		failure := []byte{0, 0, 0, 1, agentFailure}
		answers := out.Bytes()
		for i := 0; ; i++ {
			// The reference: the next whole frame within the bounds.
			if len(in) < 4 || i == maxStubFrames {
				break
			}
			n := binary.BigEndian.Uint32(in)
			if n == 0 || n > agent.MaxCaptureFrame || uint64(len(in)-4) < uint64(n) {
				break
			}
			frame := in[:4+n]
			in = in[4+n:]
			want := failure
			if bytes.Equal(frame, []byte{0, 0, 0, 1, agentRequestIdentities}) {
				want = identities
			}
			if !bytes.HasPrefix(answers, want) {
				t.Fatalf("answer %d is not %v: %v", i, want, answers)
			}
			answers = answers[len(want):]
		}
		if len(answers) != 0 {
			t.Fatalf("%d bytes more than the answers", len(answers))
		}
	})
}
