// Package sshclient is mosey's own SSH client (plan §5, spike S10). It
// implements bootstrap.Transport with golang.org/x/crypto/ssh, so the
// bootstrap runs on a host with no system ssh: Android, and Windows
// (plan §6.1). The other platforms get it too ("batteries included").
//
// The behaviour is the same as `ssh -A` today: the user's config (through
// internal/sshconfig), pinned host keys, and no prompt to accept a new
// key. An unknown host is a hard failure (ssh.md §5.3).
//
// Its shape follows the seam in internal/bootstrap (ssh.md §2.3).
// Transport.Resolve writes the same keywords that `ssh -G` prints, and
// Transport.Exec reads them back, so the Config is the one source of the
// settings on both paths. Cmd has the shape of *exec.Cmd: Start returns at
// once, every failure arrives through Wait, and Wait gives the numbers
// ssh exits with (ssh.md §4.5).
//
// The host-key check is agent.KnownHosts, the one that agent.Pin uses
// (plan §5). HostKeyAlgorithms comes from the keys known_hosts lists for
// the host, so a server that prefers another key type does not fail as a
// mismatch (ssh.md §5.2).
//
// Agent forwarding is off. D25 allows it only with a trustworthy
// session-bind, and x/crypto does not expose the server's signature over
// the exchange hash that a bind needs (ssh.md §6.2). Which way to get it
// is a question for Dan (ssh.md §10, question 1). Until he answers, a
// request to forward the agent gives one line on stderr, and no
// auth-agent-req@openssh.com is sent. The agent still signs for
// authentication, as ssh's does, with no bind (ssh.md §6.3).
package sshclient
