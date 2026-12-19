// Package sshclient is mosey's own SSH client (plan §5, spike S10), and
// the only SSH mosey uses (D6 as amended 2026-12-03). It implements
// bootstrap.Transport with golang.org/x/crypto/ssh, so the bootstrap runs
// on a host with no system ssh too: Android, and Windows (plan §6.1).
//
// The behaviour is the same as `ssh -A` today: the user's config (through
// internal/sshconfig), pinned host keys, and no prompt to accept a new
// key. An unknown host is a hard failure (ssh.md §5.3).
//
// An encrypted key file signs after a passphrase prompt, as with ssh
// (ssh.md §4.3.1): only once the server accepts the key, through a lazy
// signer, since x/crypto asks the server before it signs. After a decline,
// ClientConfig.AuthCallback goes on with the next key on the same
// connection. A KeyStore that every copy of the Transport shares keeps the
// unlocked keys for the process, so a reconnect, which never asks, uses
// them (keys.go).
//
// Its shape follows the seam in internal/bootstrap (ssh.md §2.3).
// Transport.Resolve gives the typed sshconfig.Resolved, and
// Transport.Exec takes it as it is, so it is the one source of the
// settings for the client and the connection. Cmd has the shape of *exec.Cmd: Start returns at
// once, every failure arrives through Wait, and Wait gives the numbers
// ssh exits with (ssh.md §4.5).
//
// Through a jump host, Transport.Jump gives each run's connection: a
// direct-tcp stream on the client's connection to A, in place of a TCP
// dial or a ProxyCommand (jump.md §7.1). Everything above the connection
// is the same, the host-key check by B's HostName and Port included.
//
// The host-key check is agent.KnownHosts, the one that agent.Pin uses
// (plan §5). HostKeyAlgorithms comes from the keys known_hosts lists for
// the host, in the order of the config's HostKeyAlgorithms, so a server
// that prefers another key type does not fail as a mismatch (ssh.md
// §5.2).
//
// The connection is post-quantum (ssh.md §4.2): the key exchange is
// mlkem768x25519-sha256 only, with no classical fallback, and the
// ciphers are 256-bit AEAD ciphers. An ssh-mldsa44-ed25519 host key is
// preferred when known_hosts lists one, and no ssh-rsa host key is
// accepted. KexAlgorithms, Ciphers, MACs, HostKeyAlgorithms and
// PubkeyAcceptedAlgorithms in the config can only narrow or reorder these
// lists (ssh.md §3.9).
//
// Agent forwarding follows D25: only with a trustworthy session-bind.
// x/crypto does not expose the server's signature over the exchange hash
// that a bind needs (ssh.md §6.2). So a read-only tap under x/crypto
// (kextap.go) reads it from the first key exchange, which is not
// encrypted [RFC 4253 §6, §7.3]. The signature counts only if the host
// key that known_hosts accepted verifies it over the session identifier
// (ssh.md §6.3, option (a), chosen by Dan on 2026-12-02). With it, the
// login's agent gets a bind with is_forwarding 0 before it signs, as
// ssh's does, and Cmd.SessionBind gives the bind with is_forwarding 1,
// which the client replays as it replays a captured one (agent.md §3).
// The client refuses every agent channel the server opens on the
// bootstrap's own connection: mosey's own agent channel does the
// forwarding (ssh.md §6.4). With no verified
// signature the agent is not asked for, and the agent is off.
package sshclient
