package sshclient

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
)

// Bounds of the stub on the bootstrap's own agent channels (ssh.md §6.4)
// [choice]. The launcher's trigger opens one channel and sends one frame
// (agent.Trigger).
const (
	maxStubChannels = 4
	maxStubFrames   = 16
)

// Agent protocol message numbers [ssh: PROTOCOL.agent].
const (
	agentFailure           = 5
	agentRequestIdentities = 11
	agentIdentitiesAnswer  = 12
)

// agentChannelType is the channel sshd opens for each connection to the
// forwarded agent [ssh: PROTOCOL, draft-miller-ssh-agent].
const agentChannelType = "auth-agent@openssh.com"

// serveStub answers the agent frames on one auth-agent@openssh.com
// channel of the bootstrap's own connection (ssh.md §6.4). The launcher's
// trigger opens the far side's forwarded agent to make the client's ssh
// send its bind (bootstrap.md §8). On this path the bind is already made
// from the key exchange (ssh.md §6.3), so the channel never reaches the
// user's agent: the bootstrap connection is short, and mosey's own agent
// channel does the forwarding (agent.md §3). Identities get an answer
// with 0 keys, and every other message SSH_AGENT_FAILURE. Frames are read
// with agent.MaxCaptureFrame as the bound, and at most maxStubFrames.
func serveStub(rw io.ReadWriter) error {
	identities := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 5, agentIdentitiesAnswer}, 0)
	failure := []byte{0, 0, 0, 1, agentFailure}
	for range maxStubFrames {
		f, err := agent.ReadFrame(rw, agent.MaxCaptureFrame)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		answer := failure
		if len(f) == 5 && f[4] == agentRequestIdentities {
			answer = identities
		}
		if _, err := rw.Write(answer); err != nil {
			return err
		}
	}
	return fmt.Errorf("over %d agent messages on one channel", maxStubFrames)
}

// serveStubChannels accepts the first maxStubChannels agent channels the
// server opens, and answers each with serveStub. Later ones are refused.
func serveStubChannels(chans <-chan ssh.NewChannel) {
	n := 0
	for nc := range chans {
		if n == maxStubChannels {
			nc.Reject(ssh.Prohibited, "no more agent channels")
			continue
		}
		n++
		ch, reqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go ssh.DiscardRequests(reqs)
		go func() {
			serveStub(ch)
			ch.Close()
		}()
	}
}

// authAgent is the user's agent for authentication (ssh.md §4.3). Before
// its first signature it sends a session-bind with is_forwarding 0 on the
// same connection, as ssh does [ssh: PROTOCOL.agent]. Without it an
// agent refuses a key with destination constraints. With no verified
// signature it sends no bind, and the agent decides.
type authAgent struct {
	sshagent.ExtendedAgent
	// bind gives the bind's contents for the session identifier that a
	// signature covers, or an error.
	bind func(sessionID []byte) ([]byte, error)

	once sync.Once
	err  error // why no bind was sent, for the log
}

// Signers wraps each of the agent's signers, so that a signature first
// sends the bind.
func (a *authAgent) Signers() ([]ssh.Signer, error) {
	ss, err := a.ExtendedAgent.Signers()
	if err != nil {
		return nil, err
	}
	for i, s := range ss {
		// x/crypto's agent signers can sign with each algorithm. A
		// wrapper that could not would change which algorithm x/crypto
		// picks, so such a signer is left as it is.
		if as, ok := s.(ssh.AlgorithmSigner); ok {
			ss[i] = bindingSigner{as, a}
		}
	}
	return ss, nil
}

// bindFor sends the bind once, before the first signature. The data a
// public-key signature covers starts with string session identifier [RFC
// 4252 §7], so that is where it is read from.
func (a *authAgent) bindFor(data []byte) {
	a.once.Do(func() {
		sid, _, ok := sshString(data)
		if !ok || len(sid) == 0 {
			a.err = errors.New("the data to sign has no session identifier")
			return
		}
		contents, err := a.bind(sid)
		if err != nil {
			a.err = err
			return
		}
		// An agent that does not know the extension answers with a
		// failure, which ssh also carries on past.
		_, a.err = a.Extension(agent.SessionBindExtension, contents)
	})
}

// bindingSigner is one of the agent's signers, wrapped by authAgent.
type bindingSigner struct {
	ssh.AlgorithmSigner
	a *authAgent
}

func (s bindingSigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	s.a.bindFor(data)
	return s.AlgorithmSigner.Sign(rand, data)
}

func (s bindingSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	s.a.bindFor(data)
	return s.AlgorithmSigner.SignWithAlgorithm(rand, data, algorithm)
}
