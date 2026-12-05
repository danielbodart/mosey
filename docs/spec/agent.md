# Agent forwarding: the bind, the channel, and the stream under it

Owner: **agent** slice. Packages:

- `internal/channel`: the reliable byte stream over
  `transport.KindChannel`.
- `internal/agent`: the session-bind, the known_hosts pin, the replay and
  the relay.
- The agent parts of `internal/client`, `internal/server` and
  `internal/transport`.

Other documents give the adjacent parts. The bootstrap's side is
`bootstrap.md` §5 and §8. The processes and their sockets are `server.md`
§2.7 and §3.3. The wire under the stream is `transport.md` §4.2 and §4.4.

Decisions implemented:

- D15: typed channels, negotiated in the hello.
- D16: an agent's questions to the user work exactly as over `ssh -A`.
- D17: any agent that speaks the protocol works.
- D25: replay the bind of the bootstrap's SSH connection. The agent is off
  without a trustworthy bind.
- D28: orthogonal to any particular agent. mosey uses plain `ssh -A`
  semantics, extension messages pass through, and there is no
  agent-specific code.

PLAN §2 is locked. Where this text and PLAN disagree, PLAN wins.

*Changed 2026-12-03 (D6 as amended): mosey's own SSH is the only SSH. It
makes the bind from its key exchange and verifies it (`ssh.md` §6.3,
§6.5). The capture of a bind from the system ssh, and the launcher's
trigger, are removed (`bootstrap.md` §8). Git history keeps their text.*

Provenance tags:

- **[D*n*]**: a locked decision.
- **[S3]**, **[S7]**: our spikes (`docs/spikes/`).
- **[ssh]**: OpenSSH 10.6p1's black-box behaviour or its documents
  (`ssh_config(5)`, `PROTOCOL.agent`, draft-miller-ssh-agent).
- **[RFC n]**: an RFC.
- **[derived]**: worked out here.
- **[choice]**: ours, not tuned.

No Mosh source was consulted. Mosh has no agent forwarding (PLAN §1: #696
and #1297 are open), so there is nothing of theirs to avoid here.

---

## 1. What the user gets

`mosey host` forwards the user's agent exactly when `ssh host` does. That
is when the ssh config sets `forwardagent` on (`yes`, a socket path or
`$VAR`), with `-A` and `-a` on top (`bootstrap.md` §5).

In the session, the login shell's `SSH_AUTH_SOCK` names a socket of
mosey's. mosey carries every connection to that socket to the client and
into the user's own agent. The agent then sees what it sees under
`ssh -A`:

1. **The session-bind** of the bootstrap's SSH connection, with
   `is_forwarding = 1` (§3), as `ssh -A` sends it.
2. Then all that the program on the far host sends, unchanged: requests,
   more binds from an onward `ssh`, extension messages such as an agent's
   own extensions [D28], and anything a later agent invents.

mosey never parses the stream after the replayed bind. Any agent that
speaks the protocol works: OpenSSH's `ssh-agent`, gpg-agent, 1Password,
KeePassXC, a TPM-backed agent [D17]. An agent that does not know
`session-bind@openssh.com` answers it with a failure. mosey reads that
failure and ignores it, as ssh does ([ssh]: `ssh -A` to an agent without
the extension still forwards).

The agent is off, and the session continues without it, when:

- the config says no;
- the server refuses forwarding (`AllowAgentForwarding no`);
- there is no trustworthy bind (§2.4).

The client says why once on stderr, before the screen is up.

## 2. The bind (client)

`bootstrap.md` §8 is the procedure. This section gives the exact rules
that `internal/agent` implements.

### 2.1 The agent wire, as far as mosey reads it

From `PROTOCOL.agent` and draft-miller-ssh-agent [ssh]:

```
frame   = uint32 length ‖ byte type ‖ body      ; length counts type+body, ≥ 1
string  = uint32 n ‖ n bytes
SSH_AGENTC_REQUEST_IDENTITIES  11   (body empty)
SSH_AGENT_IDENTITIES_ANSWER    12   uint32 nkeys ‖ nkeys × (string key, string comment)
SSH_AGENTC_EXTENSION           27   string name ‖ contents
SSH_AGENT_FAILURE               5
SSH_AGENT_SUCCESS               6
SSH_AGENT_EXTENSION_FAILURE    28
session-bind@openssh.com contents:
        string hostkey ‖ string session-id ‖ string signature ‖ bool is_forwarding
```

- Integers are big-endian. This is the agent protocol's own rule. The
  transport's little-endian rule (`transport.md` §2.3) is for mosey's own
  datagrams.
- A `bool` is one byte, 0 or 1. Any other value is malformed [ssh: RFC
  4251 §5].
- The signature is an SSH signature blob (`string format ‖ string blob`)
  by `hostkey` over `session-id`. `golang.org/x/crypto/ssh` verifies it
  (D19: no crypto of ours).

mosey reads exactly three things of the agent wire: the bind, the
length prefix of the one reply to its replayed bind (§3), and the length
and type of each request on a connection that proto refuses (§4.3). It
parses nothing else.

### 2.2 The bind frame

mosey reads a bind frame whole. It checks the length against
`MaxBindFrame` = 16 KiB before it reads any byte of the body [derived: an
RSA-16384 host key is 2 KiB, its signature 2 KiB, a SHA-512 session id
64 B, so a real bind is less than 5 KiB; 16 KiB is three times that].

The parse is strict (`ParseBind`). The frame must be type 27 with the name
`session-bind@openssh.com`. The contents must parse exactly, with no
trailing bytes. `is_forwarding` must be 1, and the signature must verify.

A `Bind` keeps the frame's bytes exactly (length prefix included), and
the parsed host key for the pin.

*Until 2026-12-03 this section was the state machine that captured the
bind from the system ssh (D6, D25 as amended). The capture is removed;
`MaxCaptureFrame` is now `MaxBindFrame`.*

### 2.3 The pin (D25)

A valid signature proves only that some host key signed some session id.
The pin ties the key to the destination. The bind's host key must be a key
that the user's own `known_hosts` lists for the host that SSH just
checked. The pin uses the resolved ssh_config values (`ssh.md` §3):

- **Host:** `hostkeyalias` if the config sets one. An alias is looked up
  bare, whatever the port, as ssh looks an alias up [ssh: checked by the
  e2e harness, whose known_hosts names the host by its alias with no
  port].
- Otherwise `hostname` at `port`. On port 22 the lookup is bare. On any
  other port it is `[host]:port` (`known_hosts` format,
  `knownhosts.Normalize`).
- **Files:** every path in `userknownhostsfile`, then
  `globalknownhostsfile`, expanded [ssh]. mosey skips a file that does not
  exist. A file that mosey cannot read or parse is an error (no bind).
- **Entries:** hashed entries match. `@revoked` refuses. A key listed only
  under `@cert-authority` does not match, because mosey does not handle
  certificates yet (`bootstrap.md` §14). So a host known only by its CA
  has no agent.

`golang.org/x/crypto/ssh/knownhosts` does the matching (D19).

**A known limitation:** that matcher compares a plain (not hashed) host
pattern byte for byte. ssh compares host names without regard to case,
and the config gives `hostname` and `hostkeyalias` in lower case, as
`ssh -G` prints them [ssh: checked black-box]. ssh writes the entries it
adds in lower case. So this affects only entries written by hand or by
another tool with capitals in the name (`MyHost.example ssh-ed25519 …`).
Then ssh connects but the pin fails: mosey says the host key is not in
`known_hosts`, and runs without the agent. To fix it, write the name in
lower case. Hashed entries are not affected: ssh hashes the lower-case
name.

### 2.4 When the agent is off

| Cause | What the client says (once, stderr, before raw mode) |
|---|---|
| `forwardagent` no, or `-a` | nothing: the user asked for none |
| `bootstrap.md` §5's socket is empty because `$SSH_AUTH_SOCK` is not set | `mosey: not forwarding the agent: SSH_AUTH_SOCK is not set` |
| `forwardagent $VAR`, and `VAR` is not set | `mosey: not forwarding the agent: VAR is not set` (the name of the variable) |
| the server refuses the agent request | `mosey: not forwarding the agent: the server refused agent forwarding: <why>` |
| no verified bind (`ssh.md` §6.5) | `mosey: not forwarding the agent: <reason>` |
| the pin fails: no `known_hosts` file exists | `mosey: not forwarding the agent: no known_hosts file lists HOST` |
| the pin fails: the key is `@revoked` | `mosey: not forwarding the agent: the bind's host key is revoked in FILE` |
| the pin fails: `known_hosts` lists other keys for the host | `mosey: not forwarding the agent: the bind's host key is not the one known_hosts lists for HOST` |
| the pin fails: `known_hosts` lists no key for the host | `mosey: not forwarding the agent: the bind's host key is not in known_hosts for HOST` |
| the server's hello has no agent channel | logged only: the remote mosey forwards no agent |

In the pin lines, HOST is the name that the pin looked up (§2.3): bare,
or `[host]:port` (`knownhosts.Normalize`). In the first pin line it is
the host without the port. `agent.Pin` (`internal/agent/pin.go`) makes
these messages.

With the agent off, the client leaves `ChannelAgent` out of its hello. So
no agent channel can exist on the connection. The transport drops every
`CHANNEL` frame of a connection that negotiated only the terminal
(`transport.md` §4.4). This is how the client "refuses any agent channel
the server opens anyway" [S3 E7b].

## 3. The replay (client, per agent channel)

For each agent channel that the server opens (§4), the client does these
steps:

1. Connect to the agent socket that `bootstrap.md` §5 chose, within
   `agent.DialTimeout` = 5 s [choice] (`internal/agent/relay.go`).
2. Write the bind frame, byte for byte.
3. Read exactly one reply frame within the same 5 s. Its length is at most
   `MaxBindReply` = 4 KiB [choice: the defined replies are 1 byte].
   Discard it whatever its type: `SUCCESS`, `FAILURE` or
   `EXTENSION_FAILURE` [ssh: ssh -A continues after a failed bind].
4. Only then accept the channel. Relay both ways until both directions
   have ended (§5.6).

Any failure in steps 1–3 refuses the channel (`RESET unavailable`). The
far program then sees its connection close, as when an agent is not
reachable under `ssh -A`. ssh also makes a new connection to the local
agent per channel [ssh]. So an agent that keys state to a connection
(binds, constraint checks, an agent's per-connection judgement) sees the
same shape.

**Destination constraints** (`ssh-add -h`) then work as under `ssh -A`.
The agent sees the bootstrap host's bind with `is_forwarding = 1`, then an
onward ssh's own bind. It judges the hop as it does under `ssh -A` [S3 E8].

**A session on this machine** (`mosey localhost`, `bootstrap.md` §2.2, no
SSH) has no bind: there is no SSH connection and no far host for a bind
to name. Its forwarder is `Unbound` and skips steps 2 and 3. So each
connection reaches the agent exactly as a local process's own connection
does. This gives the shell no more than it has already: it runs as the
same user on the same machine as the agent's socket. Every other
forwarder with no bind refuses every agent channel (D25).

## 4. Server side

### 4.1 Where the socket lives

The login shell's `SSH_AUTH_SOCK` is `R/mosey/SID-HEX/agent.sock`, in the
session directory of `server.md` §2.6. The **spawner** makes it.

proto runs under Landlock deny-all and seccomp. So it cannot bind, listen,
accept or connect, and it must not be able to: it holds the keys. The
spawner already accepts on `attach.sock` in the same directory. It also
accepts here, and passes each accepted connection to proto as an
`AgentConn` IPC message that carries its fd (`server.md` §3.3). proto
never needs `accept4`, so its policy is unchanged.

- **When:** the spawner makes the socket only when the session's first
  `ClientLine` says `!agent=yes`. It does this after the credential has
  named the session and before the shell starts, because the shell's
  environment needs the path. A failure is logged, and the shell starts
  with no `SSH_AUTH_SOCK`. This is what `ssh` without `-A` gives. The
  client says `!agent=yes` only when it forwards the agent: the server
  allowed it, and the bind is verified and pinned (`bootstrap.md` §8).
- **How:** `SOCK_STREAM`, mode 0600, in the 0700 directory. The spawner
  binds it at `agent.sock.tmp`, listens, then renames it, as it does
  `attach.sock`.
- **Who:** the `SO_PEERCRED` uid of every accepted connection must be the
  spawner's own uid or root's (0). Otherwise the spawner closes the
  connection and does not answer. Root is let in because sshd's forwarded
  socket admits root too (only its file mode guards it). So
  `sudo -E ssh-add -l` works as under `ssh -A`. Root can reach the user's
  processes and files anyway [ssh]. The attach socket stays the user's
  alone (`server.md` §2.6).
- **State:** the spawner keeps nothing per connection. It accepts, checks
  the peer, sends the fd to proto and closes its own copy. proto bounds
  the live connections (§4.2). proto answers a connection that it
  refuses as an agent with no keys (§4.3).
- **Teardown:** the socket goes with the session directory.

A resume does not change the socket. The shell keeps its `SSH_AUTH_SOCK`
for its whole life. Each connection goes to the client that is attached
at the time. It is refused (§4.3) if no client is attached, or if that
client did not negotiate the agent. The one exception is the session's start (§4.2):
a connection made before the first client attaches waits for it.

A session started without `!agent=yes` has no socket. A later
`!agent=yes` resume does not add one, because the shell's environment was
fixed when the shell started [derived].

### 4.2 proto

**Start of the session.** proto holds each `AgentConn` until the first
client attaches, or for at most `AgentStartupHold` = 10 s [choice] from
proto's start. It holds at most `channel.MaxStreams` (16,
`internal/channel/mux.go`) of them and refuses any more (§4.3). When that
client attaches, proto serves the held connections as below. When the
time is up, proto refuses those it still holds.

The reason: the shell starts before the client has finished its
handshake. Without the hold, a login rc that runs `ssh-add -l` or
keychain finds no agent. Under `ssh -A` the agent is there from the
shell's first line. 10 s covers the handshake over a slow, lossy path with
room to spare.

**After the start**, proto refuses an `AgentConn` (§4.3) when:

- no client is attached;
- the attached connection did not negotiate `ChannelAgent`;
- `channel.MaxStreams` = 16 [choice] agent channels are already open on
  it (§5.2).

Otherwise proto opens an agent channel (§5). It relays the fd's bytes into
the channel and the channel's bytes out to the fd, opaque both ways. It
continues until both directions have ended or the channel is reset.

proto cannot `shutdown(2)`, because that call is not in its policy. So
when the client's direction ends, proto finishes writing what it has and
then closes the fd fully. Agent requesters read replies by their length
prefix and never rely on a half-close [ssh].

When the attached connection goes (detach, takeover), proto resets its
channels and closes their fds. A requester sees its connection end, as
under `ssh -A` when the connection drops.

### 4.3 Refused connections

proto does not close a connection that it refuses. It answers it as an
agent with no keys (`agent.Refuse`, `internal/agent/refuse.go`):

- `SSH_AGENTC_REQUEST_IDENTITIES` gets `SSH_AGENT_IDENTITIES_ANSWER`
  with zero keys.
- Every other request gets `SSH_AGENT_FAILURE`.

proto reads only the length and the type of each request. It drops the
rest of the request unread into memory. It continues until the requester
closes the connection.

The reason: OpenSSH reports a closed agent connection as a fault of the
agent. An empty agent is the true state, and OpenSSH reports it clearly.
We measured OpenSSH 10.6 [M]:

| Command | Closed connection | Agent with no keys |
|---|---|---|
| `ssh-add -l`, `ssh-add -L` | `error fetching identities: communication with agent failed` | `The agent has no identities.` |
| `ssh-add KEY` | `Could not add identity …: communication with agent failed` | `Could not add identity …: agent refused operation` |
| `ssh-add -D` | killed by `SIGPIPE`, no message | `Failed to remove all identities.` |
| `ssh-keygen -Y sign -U -f KEY.pub` (git signing) | `Couldn't find key in agent` | the same |
| `ssh-keygen -Y sign -f KEY.pub`, no private key | `No private key found for public key …` | the same |
| `ssh HOST` | tries its other keys; `ssh -v` shows `communication with agent failed` | tries its other keys |

An answer of `SSH_AGENT_FAILURE` to every request was measured too.
Then `ssh-add -l` prints `error fetching identities: agent refused
operation`. That reads as a fault of the agent, so we do not use it.

No agent answer can carry text. So the reason for the refusal goes to
the server log, one line per connection:

| Reason | Log message |
|---|---|
| no client is attached | `refusing an agent connection: no client is attached` |
| `AgentStartupHold` ended with no client | `refusing an agent connection: no client attached in time` |
| the client did not negotiate `ChannelAgent` | `refusing an agent connection: the attached client forwards no agent` |
| `channel.MaxStreams` agent channels are open | `refusing an agent connection: the attached client has the most agent channels open`, with `limit=16` |
| `MaxRefusedAgentConns` refused connections are open | `closing an agent connection unanswered: too many refused connections are open`, with `limit=16` |

**Bounds.** A refused connection has no time limit, because a real
agent connection has none either. These bounds apply instead:

- proto answers at most `MaxRefusedAgentConns` = `channel.MaxStreams`
  (16) [choice] refused connections at once. It closes any more without
  an answer, as before this section.
- A request is at most `agent.MaxRefusedRequest` = 256 KiB [ssh:
  OpenSSH's agent takes no larger message]. A larger request, or one of
  zero bytes, closes the connection.
- One connection gets at most `agent.MaxRefusedRequests` = 16 [choice]
  answers. Then proto closes it. `ssh-add -l` sends one request.
- proto closes every refused connection when the session ends.

## 5. The stream protocol (`internal/channel`)

`ssp.md` §1.2 leaves the agent channel's reliability to this slice. The
**stream protocol** is a small, reliable, flow-controlled byte stream per
channel. It is multiplexed over the transport's `CHANNEL` frames. It
follows TCP's sequence-and-window design [RFC 9293] and QUIC's stream ids
[RFC 9000 §2.1]. It is as simple as agent traffic allows: requests and
answers of a few hundred bytes to a few KiB [S7: provenance statements
reach 9.2 KB], rarely more than one in flight.

### 5.1 Frame body

A `CHANNEL` frame's body (`transport.md` §4.2) is:

```
off  len  field
0    4    stream id (u32, little-endian, transport.md §2.3)
4    1    op
5    …    the op's fields, then zero padding to the body's length
```

| op | name | fields after the op | fixed part | Critical | Why |
|---|---|---|---|---|---|
| `0x01` | OPEN | type (1, a `handshake.ChannelType`), window (4) | 10 | yes | it creates a stream |
| `0x02` | ACCEPT | window (4) | 9 | yes | it grants a window |
| `0x03` | DATA | flags (1: bit 0 FIN, others 0), offset (8), length (2), `length` bytes | 16 + length | yes | it carries the stream's bytes |
| `0x04` | ACK | flags (1: bit 0 FIN received, others 0), next (8), window (4) | 18 | yes | it moves the window and ends retransmission |
| `0x05` | RESET | reason (1) | 6 | yes | it ends a stream |
| `0x06`–`0x7F` | | | | yes: unknown, the frame is malformed | |
| `0x80`–`0xFF` | | | | no: unknown, the frame is dropped | |

- **Ops are open** (`versioning.md` §2, §3). Each frame is one op, and the
  transport delimits the frame. So a receiver can drop a frame of an
  unknown op without reading it. Bit 7 of the op is its critical marking:
  - An unknown op with bit 7 set: the frame is dropped and counted. It
    changes nothing, not even the stream it names.
  - An unknown op with bit 7 clear: the frame is malformed, which resets
    the stream it names (§5.7).

  Every op above is part of protocol 1. The header (stream id and op) is
  the envelope (`versioning.md` §5). A known op's flag bits and padding
  are its own, and the parser checks them in full. A reserved flag bit
  that is set is malformed, because a flag can change what the rest
  means.
- **Padding.** Every body is padded with zero bytes so that the sealed
  plaintext (the kind byte plus the body) is at least `wire.PadFloor` = 64
  bytes. Above that it is rounded up with Padmé, capped at
  `transport.MaxPayload` + 1 [`ssp.md` §9.2's rule, applied here so that
  the exact size does not identify an agent request; derived]. The parser
  refuses a body whose bytes after the fixed part (and DATA's payload) are
  not all zero.
- **Bounds.** `offset + length` and `next` are less than 2^62 [derived: no
  stream comes near it, and the bound keeps every sum in an int64]. DATA's
  `length` fits the body. A window is at most `MaxWindow` = 1 MiB
  [choice]. A larger window is a protocol error.
- **Stream ids.** The side that opens a stream chooses its id. The
  **server** opens odd ids, 1, 3, 5, …, strictly increasing. The client's
  even ids are reserved for a later channel type that the client opens
  (port forwarding, D15). So the two sides can never collide [RFC 9000
  §2.1].
- **RESET reasons:**
  1. refused: the type is not negotiated or not served by this side.
  2. limit: too many streams.
  3. unavailable: the local end could not be reached.
  4. protocol: the peer broke §5's rules.
  5. gone: no such stream.
  6. aborted: the local end failed.

  A receiver treats all values the same: the stream is over.

`channel.ParseFrame` is the one parser. Its fuzz target checks that:

- anything it accepts re-marshals to the same bytes;
- every refusal leaves the mux unchanged (§5.7);
- `versioning.md` §7 holds: a frame of an unknown op with bit 7 set is
  reported as one to drop (`channel.ErrIgnored`) and changes nothing at
  all, and one with bit 7 clear is malformed.

### 5.2 Opening

The opener sends OPEN(type, its receive window). It sends OPEN again on
the RTO (§5.5) until ACCEPT or RESET arrives, or until `OpenTimeout` = 30 s
[choice: above the client's 5 s agent dial, with room for a lossy path]
passes. The receiver:

- answers RESET refused to an OPEN whose type it does not serve, or whose
  id has the wrong parity for the sender;
- answers RESET limit when it already has `MaxStreams` = 16 live streams
  [choice];
- otherwise makes the stream (state *Opening*) and asks its owner (the
  client's agent forwarder, §3) in the background. It ignores a resent
  OPEN for an *Opening* stream. It answers a resent OPEN for an open
  stream with ACCEPT again;
- sends ACCEPT(window) when the owner takes the stream, and RESET when the
  owner refuses it.

The opener sends no DATA before ACCEPT. This costs one round trip per
agent connection, as an SSH channel open does [RFC 4254 §5.1].

### 5.3 Sending

Each direction of a stream is a byte sequence numbered from 0. The sender
keeps every byte that it has sent and the peer has not acknowledged, at
most `SendBuffer` = 64 KiB [choice: a large agent answer in a few
windows]. A write of more blocks the local reader. This is the
back-pressure into the local socket.

The sender sends DATA that covers bytes from `next-to-send` while both
conditions are true:

- The bytes are in the peer's window: `offset + length ≤ peerNext +
  peerWindow`, from the newest ACK.
- The mux's unacknowledged bytes across all streams stay within
  `MaxInFlight` = 32 KiB [choice: a burst of at most 28 datagrams next to
  the terminal's traffic].

Each DATA carries at most `MaxData` = `transport.MaxPayload` − 16 = 1186
bytes. A local end of input is a FIN: the flag on the last DATA, or a DATA
of length 0 at the end offset.

### 5.4 Receiving

The receiver keeps `next`, the first byte that it has not received. It
also keeps a buffer of bytes received and not yet written to the local
end, at most `RecvBuffer` = 64 KiB. Its window is `RecvBuffer − buffered`.

- **DATA with `offset ≤ next < offset + length`:** the receiver appends
  the bytes from `next` on, up to the window, and advances `next`.
- **DATA fully below `next`:** a duplicate.
- **DATA that starts above `next`:** out of order, and dropped. There is
  no reassembly: the sender's go-back resend fills the gap (§5.5). The
  receiver acknowledges duplicates and out-of-order DATA too.
- **FIN at offset `f`:** the stream's end is `f`. A second FIN at another
  offset, or any byte at or after `f`, is a protocol error (RESET
  protocol). When `next = f` and the buffer is empty, the receiver tells
  the local end (§5.6).
- **Every DATA** gets an ACK(next, window, FIN received if `next = f`) at
  once. Agent traffic is too sparse for delayed acks to save anything, and
  an immediate ACK keeps the RTT sample clean.
- **Window update:** the receiver sends an ACK without a request when a
  write to the local end frees at least half the buffer, or opens a window
  that was less than one `MaxData`.

An ACK whose `next` is above what was sent, or that moves backwards, is a
protocol error. An ACK that repeats is harmless.

### 5.5 Retransmission

Each mux has one RTO, from RFC 6298:

- SRTT and RTTVAR come from ACKs of DATA sent once (Karn's rule: never
  from a resent byte).
- `RTO = SRTT + 4·RTTVAR`. The initial RTO is 1 s.
- The floor is `MinRTO` = 200 ms [choice: above D11's effective ~150 ms
  floor, because this peer acks without delay].
- The cap is `MaxRTO` = 4 s [choice].

When the oldest unacknowledged byte of a stream has waited an RTO, the
sender goes back: `next-to-send` = the oldest unacknowledged byte. The RTO
then doubles, up to the cap. An ACK that advances resets the doubling.

The same timer also:

- sends an unanswered OPEN again;
- sends a DATA of length 0 at the next offset as a probe, while a peer
  window of 0 holds back data. The peer answers the probe with an ACK.

There is no stall limit. A stream lives as long as the connection under
it, through outages, as an `ssh -A` channel lives as long as its TCP
connection. When the connection ends (detach, takeover, the shell exits),
every stream on it ends.

### 5.6 Closing

A stream is **done** when both directions have ended. That is: the peer
has acknowledged this side's FIN, and this side has received the peer's
FIN and written out all bytes before it.

The mux keeps a done stream for `Linger` = 10 s [choice: several maximum
RTOs]. In that time it answers resent DATA with ACKs, so a lost last ACK
does not leave the peer resending. It keeps at most `MaxLinger` = 64 done
streams, and forgets the oldest first.

The mux answers a frame for an id that it does not know (never seen, or
forgotten) with RESET gone. The exception is a RESET, which it never
answers.

- The **client** (not sandboxed) passes the peer's FIN to its agent
  connection as `shutdown(SHUT_WR)`, as ssh does with a channel EOF
  [ssh]. The **server** cannot, and closes as §4.2 says.
- `Stream.Close` before both directions have ended sends RESET aborted.
  The stream is then gone at once.

### 5.7 What the mux guarantees

- A frame that does not parse, or that breaks a rule above, changes no
  stream state other than the RESET it causes. A frame that parses but
  names no stream changes nothing at all.
- Memory is bounded: `MaxStreams` × (`SendBuffer` + `RecvBuffer`) =
  2 MiB per connection, plus `MaxLinger` small records.
- While the connection is alive, nothing waits on the peer forever, except
  a stream's own data, which the peer's window controls.

## 6. Constants

| Name | Value | Provenance |
|---|---|---|
| `MaxBindFrame` (was `MaxCaptureFrame`) | 16 KiB | [derived] §2.2 |
| `agent.DialTimeout` (connect, write the bind, read its reply; `internal/agent/relay.go`) | 5 s | [choice] |
| `MaxBindReply` | 4 KiB | [choice] |
| `channel.MaxStreams` per connection (`internal/channel/mux.go`); proto uses it for agent connections too (§4.2) | 16 | [choice] |
| `server.MaxRefusedAgentConns`, refused connections answered at once (§4.3) | 16 | [choice] `channel.MaxStreams` |
| `agent.MaxRefusedRequest`, largest request on a refused connection | 256 KiB | [ssh] |
| `agent.MaxRefusedRequests`, answers per refused connection | 16 | [choice] |
| `SendBuffer`, `RecvBuffer` per stream | 64 KiB each | [choice] |
| `MaxInFlight` per connection | 32 KiB | [choice] |
| `MaxData` | 1186 B | [derived] `transport.MaxPayload` − 16 |
| `MaxWindow` | 1 MiB | [choice] |
| Initial RTO, `MinRTO`, `MaxRTO` | 1 s, 200 ms, 4 s | [RFC 6298 §2]; [choice] |
| `OpenTimeout` | 30 s | [choice] |
| `Linger`, `MaxLinger` | 10 s, 64 | [choice] |
| Padding | sealed plaintext ≥ 64 B, Padmé above, ≤ D5 | `ssp.md` §9.2 |

## 7. Tests

- **`internal/agent`:**
  - `ParseBind` and `NewBind` against a bind without forwarding, a bad
    signature and trailing bytes.
  - The pin against plain, hashed, `[host]:port`, alias, `@revoked` and
    `@cert-authority` entries (`FuzzPin`).
  - The bind's source, the key exchange, is fuzzed in `internal/sshclient`
    (`FuzzKexTap`, `ssh.md` §9).
  - `Refuse` gives an empty list and `SSH_AGENT_FAILURE`, closes on a bad
    length and after `MaxRefusedRequests`, and ends with its context.
    `FuzzRefuse` checks its answers against a reference parse. A real
    `ssh-add -l` against it prints `The agent has no identities.`
- **`internal/channel`:**
  - `FuzzParseFrame`: round trip; padding must be zero; unknown ops by
    their bit 7.
  - `FuzzMux`: any frames from the peer keep every bound.
  - Streams over a seeded simulated path under synctest (D18; channel
    needs no addresses, so a small link and not netsim). With loss,
    reordering and duplication they deliver exactly the bytes written, in
    order, both ways, with many streams at once.
  - Windows hold a slow reader's buffer to `RecvBuffer`.
  - RESETs and limits. A done stream lingers and then forgets.
- **`internal/transport`:** `CHANNEL` frames reach `RecvChannel` only on a
  connection that negotiated a channel type other than the terminal.
- **`internal/e2e`, in process over netsim:** an agent channel carries a
  request and an extension message that mosey does not know
  (`unheard-of@example.com`) byte for byte to a fake agent. The fake agent
  sees the replayed bind first. Each refusal of §4.3 gets an empty list
  and `SSH_AGENT_FAILURE` for a sign request, and logs its own line. The
  limits of `channel.MaxStreams` and `MaxRefusedAgentConns` hold.
- **`internal/e2e`, real binaries through a throwaway sshd,** with a
  throwaway `ssh-agent` and key:
  - remote `ssh-add -l`;
  - an ssh to a second throwaway sshd, signed through the forwarded agent;
  - a key added with `ssh-add -h A -h 'A>B'` works for the hop as under
    `ssh -A`, and a key constrained to another hop does not;
  - no `SSH_AUTH_SOCK` with `ForwardAgent no` or `-a`;
  - a resume by a client with no agent: `ssh-add -l` prints `The agent
    has no identities.` (§4.3);
  - the session continues with the agent off when the server has
    `AllowAgentForwarding no`.

## 8. No agent-specific code (D17, D28)

D28, as amended on 2026-11-15, makes agent forwarding orthogonal to any
particular agent. mosey forwards the agent as `ssh -A` does, and has no
code for quoin or any other agent. Every agent channel is the replayed
bind (§3) and then an opaque byte stream. So an agent's own extension
messages pass through unchanged (§1; §7 tests this byte for byte with a
made-up extension).

If an agent or its host-side tools need more than `ssh -A`'s semantics,
they do it on their own side. mosey waits on nothing from them. Such a
tool can rely on mosey's documented process shape (`bootstrap.md` §8,
`server.md` §2), as anything can.

The reference for "works as under `ssh -A`" is OpenSSH's own `ssh-agent`.
The e2e tests drive a throwaway one, with destination constraints
(`ssh-add -h`), through a throwaway sshd (§7). A test against any other
agent belongs in that agent's own suite.
