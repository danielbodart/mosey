// Package agent is mosey's ssh-agent forwarding (D25; docs/spec/agent.md):
// the session-bind of the bootstrap's SSH connection, the known_hosts pin
// that ties it to the destination, its replay at the head of every agent
// channel, and the relay between a channel and a local agent connection.
//
// mosey's own SSH (internal/sshclient) makes the bind that ssh -A would
// send, from a host-key signature of its own key exchange that it
// verified, through NewBind (D25 as amended, ssh.md §6.3). The client
// replays it to the user's real agent on every forwarded connection. So
// the agent sees what ssh -A would show it, destination constraints and
// any checks of the agent's own included.
//
// After the replayed bind the stream is opaque: mosey parses no agent
// message the far host sends, so an agent's extension messages pass through
// untouched and mosey has no code for any particular agent (D28), and any
// agent that speaks the protocol works (D17). The only agent frames this
// package reads are a bind it builds, the length of the one reply to
// the bind, and the length and type of each request on a connection that
// has no agent behind it, which Refuse answers as an agent with no keys.
package agent
