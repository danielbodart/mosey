package sshclient

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"

	"github.com/danielbodart/mosey/internal/agent"
)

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
	// strict is a forwarded login's (jump.md §14.2): a bind that cannot be
	// sent fails the signature. The agent has A's bind, for forwarding,
	// on this connection already, so a sign with no bind of B's after it
	// would look to the agent like a sign for A, with no destination.
	strict bool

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
// 4252 §7], so that is where it is read from. It returns why no bind was
// sent, which only a strict agent treats as a failure.
func (a *authAgent) bindFor(data []byte) error {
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
		// failure, which ssh also carries on past; a strict login does
		// not (see strict).
		_, a.err = a.Extension(agent.SessionBindExtension, contents)
	})
	return a.err
}

// check is the error that stops a signature: a strict agent's bind that
// was not sent.
func (a *authAgent) check(data []byte) error {
	if err := a.bindFor(data); err != nil && a.strict {
		return fmt.Errorf("binding the forwarded login to its destination: %w", err)
	}
	return nil
}

// bindingSigner is one of the agent's signers, wrapped by authAgent.
type bindingSigner struct {
	ssh.AlgorithmSigner
	a *authAgent
}

func (s bindingSigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	if err := s.a.check(data); err != nil {
		return nil, err
	}
	return s.AlgorithmSigner.Sign(rand, data)
}

func (s bindingSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	if err := s.a.check(data); err != nil {
		return nil, err
	}
	return s.AlgorithmSigner.SignWithAlgorithm(rand, data, algorithm)
}
