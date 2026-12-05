package agent

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
)

// The agent protocol's message numbers that Refuse uses
// [ssh: draft-miller-ssh-agent].
const (
	agentFailure           = 5  // SSH_AGENT_FAILURE
	agentRequestIdentities = 11 // SSH2_AGENTC_REQUEST_IDENTITIES
	agentIdentitiesAnswer  = 12 // SSH2_AGENT_IDENTITIES_ANSWER
)

// Refuse's two answers: an identities answer with a key count of zero,
// and a failure.
var (
	noIdentities = frame(agentIdentitiesAnswer, 0, 0, 0, 0)
	failure      = frame(agentFailure)
)

// MaxRefusedRequest is the largest request Refuse reads, length prefix
// excluded [ssh: OpenSSH's agent takes no message over 256 KiB]. A larger
// one ends the connection.
const MaxRefusedRequest = 256 << 10

// MaxRefusedRequests is how many requests Refuse answers on one connection
// before it closes it (agent.md §4.3) [choice: ssh-add -l sends one; a
// requester that gets no keys has little more to ask].
const MaxRefusedRequests = 16

// Refuse answers an agent connection that has no agent behind it, as an
// agent with no keys would (agent.md §4.3): a request for the identities
// gets an empty list, and any other request SSH_AGENT_FAILURE. OpenSSH
// then says what is true ("The agent has no identities.") instead of
// "communication with agent failed", and ssh goes on to its other ways
// to log in.
//
// It reads each request's length and type and drops the rest, so no
// request is kept in memory. It returns, and closes conn, when the
// requester closes its end, when a request is malformed or over
// MaxRefusedRequest, after MaxRefusedRequests requests, or when ctx is
// done. It sets no time limit: a requester that holds the connection
// open idle holds one goroutine and one fd, and the caller bounds how
// many of those there are.
func Refuse(ctx context.Context, conn io.ReadWriteCloser) error {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	for range MaxRefusedRequests {
		var head [5]byte
		if _, err := io.ReadFull(conn, head[:4]); err != nil {
			if err == io.EOF {
				return nil // the requester is done
			}
			return fmt.Errorf("reading a request's length: %w", err)
		}
		n := binary.BigEndian.Uint32(head[:4])
		if n == 0 || n > MaxRefusedRequest {
			return fmt.Errorf("an agent request of %d bytes", n)
		}
		if _, err := io.ReadFull(conn, head[4:]); err != nil {
			return fmt.Errorf("reading a request's type: %w", err)
		}
		if _, err := io.CopyN(io.Discard, conn, int64(n)-1); err != nil {
			return fmt.Errorf("reading a request's body: %w", err)
		}
		answer := failure
		if head[4] == agentRequestIdentities {
			answer = noIdentities
		}
		if _, err := conn.Write(answer); err != nil {
			return fmt.Errorf("answering a request: %w", err)
		}
	}
	return fmt.Errorf("more than %d requests on one refused connection", MaxRefusedRequests)
}
