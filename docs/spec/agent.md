# Agent forwarding: the bind, the channel, and the stream under it

Owner: **agent** slice. Packages:

- `internal/channel`: the reliable byte stream over
  `transport.KindChannel`.
- `internal/agent`: the session-bind, the known_hosts pin, the replay and
  the relay.
- The agent parts of `internal/client`, `internal/server` and
  `internal/transport`.

Other documents give the adjacent parts:

- The bootstrap's side: `bootstrap.md` §5 and §8.
- The processes and their sockets: `server.md` §2.7 and §3.3.
- The wire under the stream: `transport.md` §4.2 and §4.4.

Decisions that this document implements:

- D15: typed channels, negotiated in the hello.
- D16: an agent's questions to the user work as they do over `ssh -A`.
- D17: any agent that speaks the protocol works.
- D25: replay the bind of the bootstrap's SSH connection. Without a
  trustworthy bind, the agent is off.
- D28: no dependency on a particular agent. mosey uses plain `ssh -A`
  semantics. Extension messages pass through. mosey has no
  agent-specific code.

PLAN §2 is locked. If this document and PLAN disagree, PLAN wins.

*Changed 2026-12-03 (D6 as amended): mosey's own SSH is the only SSH. It
makes the bind from its key exchange and verifies it (`ssh.md` §6.3,
§6.5). The capture of a bind from the system ssh is removed. The
launcher's trigger is removed (`bootstrap.md` §8). Git history keeps
their text.*

Provenance tags:

- **[D*n*]**: a locked decision.
- **[S3]**, **[S7]**: our spikes (`docs/spikes/`).
- **[ssh]**: black-box behaviour of OpenSSH 10.6p1, or its documents
  (`ssh_config(5)`, `PROTOCOL.agent`, draft-miller-ssh-agent).
- **[RFC n]**: an RFC.
- **[derived]**: calculated in this document.
- **[choice]**: our choice, not tuned.

We did not read Mosh source. Mosh has no agent forwarding (PLAN §1:
issues #696 and #1297 are open). Thus there is nothing of theirs to
avoid here.

---

## 1. What the user gets

`mosey host` forwards the user's agent when `ssh host` forwards it, and
only then. That is when the ssh config sets `forwardagent yes`. `-A` and
`-a` change that setting (`bootstrap.md` §5).

In the session, the `SSH_AUTH_SOCK` of the login shell names a socket of
mosey's. mosey carries each connection on that socket to the client. The
client carries it to the user's agent. The agent then sees what it sees under
`ssh -A`:

1. **The session-bind** of the bootstrap's SSH connection, with
   `is_forwarding = 1` (§3). `ssh -A` sends the same bind.
2. Then all that the far program sends, unchanged. This includes
   requests and more binds from an onward `ssh`. It also includes
   extension messages, such as the agent's own extensions [D28], and any
   message that a later agent adds.

mosey does not parse the stream after the replayed bind. Any agent that
speaks the protocol works: OpenSSH's `ssh-agent`, gpg-agent, 1Password,
KeePassXC, a TPM-backed agent [D17]. An agent that does not know
`session-bind@openssh.com` answers the bind with a failure. mosey reads
that failure and ignores it, as ssh does ([ssh]: `ssh -A` to an agent
without the extension still forwards).

The agent is off, and the session continues without it, in these
conditions:

- The config says no.
- The server refuses forwarding (`AllowAgentForwarding no`).
- There is no trustworthy bind (§2.4).

The client says why one time on stderr, before the screen is up.

## 2. The bind (client)

`bootstrap.md` §8 gives the procedure. This section gives the exact rules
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

- Integers are big-endian. This is the rule of the agent protocol. The
  little-endian rule of the transport (`transport.md` §2.3) applies only
  to mosey's own datagrams.
- A `bool` is one byte, 0 or 1. Any other value is malformed [ssh: RFC
  4251 §5].
- The signature is an SSH signature blob (`string format ‖ string blob`).
  `hostkey` makes it over `session-id`. `golang.org/x/crypto/ssh`
  verifies it (D19: no crypto of ours).

mosey reads exactly three items of the agent wire:

- the bind;
- the length prefix of the one reply to its replayed bind (§3);
- the length and the type of each request on a connection that proto
  refuses (§4.3).

mosey parses nothing more.

### 2.2 The bind frame

mosey reads a bind frame whole. It compares the length with
`MaxBindFrame` = 16 KiB before it reads a byte of the body [derived: an
RSA-16384 host key is 2 KiB, its signature is 2 KiB, and a SHA-512
session id is 64 B. Thus a real bind is less than 5 KiB. 16 KiB is three
times that].

The parse (`ParseBind`) is strict:

- The frame must be type 27 with the name `session-bind@openssh.com`.
- The contents must parse exactly, with no bytes after them.
- `is_forwarding` must be 1.
- The signature must verify.

A `Bind` keeps the bytes of the frame exactly, with the length prefix. It
also keeps the parsed host key for the pin.

*Until 2026-12-03 this section was the state machine that captured the
bind from the system ssh (D6, D25 as amended). The capture is removed.
`MaxCaptureFrame` is now `MaxBindFrame`.*

### 2.3 The pin (D25)

A valid signature proves only that some host key signed some session id.
The pin ties the key to the destination. The host key of the bind must
be a key that the user's own `known_hosts` lists for the host that SSH
checked. The pin uses the resolved ssh_config values (`ssh.md` §3):

- **Host:** `hostkeyalias`, if the config sets one. mosey looks up an
  alias bare, on all ports, as ssh does [ssh: the e2e harness checks
  this. Its known_hosts names the host by its alias with no port].
- Otherwise, `hostname` at `port`. On port 22 the lookup is bare. On all
  other ports it is `[host]:port` (`known_hosts` format,
  `knownhosts.Normalize`).
- **Files:** each path in `userknownhostsfile`, then each path in
  `globalknownhostsfile`, expanded [ssh]. mosey skips a file that does
  not exist. A file that mosey cannot read or parse is an error (no
  bind).
- **Entries:** hashed entries match. `@revoked` refuses. A key listed
  only under `@cert-authority` does not match, because mosey does not
  handle certificates yet (`bootstrap.md` §14). Thus a host known only by
  its CA has no agent.

`golang.org/x/crypto/ssh/knownhosts` does the matching (D19).

**A known limit:** that matcher compares a plain (not hashed) host
pattern byte for byte. ssh compares host names without regard to case.
The config gives `hostname` and `hostkeyalias` in lower case, as
`ssh -G` prints them [ssh: checked black-box]. ssh writes its new
entries in lower case. Thus the limit applies only to an entry that a
person or another tool wrote with capital letters in the name
(`MyHost.example ssh-ed25519 …`). Then ssh connects, but the pin fails.
mosey says that the host key is not in `known_hosts`, and runs without
the agent. To correct this, write the name in lower case. The limit does
not apply to hashed entries, because ssh hashes the lower-case name.

### 2.4 When the agent is off

| Cause | What the client says (one time, stderr, before raw mode) |
|---|---|
| `forwardagent` no, or `-a` | nothing: the user asked for no agent |
| the socket of `bootstrap.md` §5 is empty because `$SSH_AUTH_SOCK` is not set | `mosey: not forwarding the agent: SSH_AUTH_SOCK is not set` |
| `forwardagent yes` with `identityagent $VAR`, and `VAR` is not set | `mosey: not forwarding the agent: VAR is not set` (the name of the variable) |
| `forwardagent yes` with `identityagent none` | `mosey: not forwarding the agent: IdentityAgent is none in the ssh config` |
| the server refuses the agent request | `mosey: not forwarding the agent: the server refused agent forwarding: <why>` |
| no verified bind (`ssh.md` §6.5) | `mosey: not forwarding the agent: <reason>` |
| the pin fails: no `known_hosts` file exists | `mosey: not forwarding the agent: no known_hosts file lists HOST` |
| the pin fails: the key is `@revoked` | `mosey: not forwarding the agent: the bind's host key is revoked in FILE` |
| the pin fails: `known_hosts` lists other keys for the host | `mosey: not forwarding the agent: the bind's host key is not the one known_hosts lists for HOST` |
| the pin fails: `known_hosts` lists no key for the host | `mosey: not forwarding the agent: the bind's host key is not in known_hosts for HOST` |
| the hello of the server has no agent channel | the log only: the remote mosey forwards no agent |

In the pin lines, HOST is the name that the pin looked up (§2.3). It is
bare, or `[host]:port` (`knownhosts.Normalize`). In the first pin line,
HOST is the host without the port. `agent.Pin`
(`internal/agent/pin.go`) makes these messages.

When the agent is off, the client does not put `ChannelAgent` in its
hello. Thus no agent channel can exist on the connection. The transport
drops each `CHANNEL` frame of a connection that negotiated only the
terminal (`transport.md` §4.4). This is how the client "refuses any
agent channel the server opens anyway" [S3 E7b].

## 3. The replay (client, per agent channel)

For each agent channel that the server opens (§4), the client does these
steps:

1. Connect to the agent socket that `bootstrap.md` §5 chose. The limit
   is `agent.DialTimeout` = 5 s [choice] (`internal/agent/relay.go`).
2. Write the bind frame, byte for byte.
3. Read exactly one reply frame in the same 5 s. Its length is at most
   `MaxBindReply` = 4 KiB [choice: the defined replies are 1 byte].
   Discard the reply, whatever its type: `SUCCESS`, `FAILURE` or
   `EXTENSION_FAILURE` [ssh: ssh -A continues after a failed bind].
4. Accept the channel only after step 3. Relay in the two directions
   until the two directions have ended (§5.6).

A failure in steps 1–3 refuses the channel (`RESET unavailable`). The
far program then sees its connection close. This is also what it sees
under `ssh -A` when the agent is not reachable. ssh also makes a new
connection to the local agent for each channel [ssh]. Thus an agent that
keys state to a connection sees the same shape: binds, constraint
checks, and the agent's decisions for each connection.

**Destination constraints** (`ssh-add -h`) then work as under `ssh -A`.
The agent sees the bind of the bootstrap host with `is_forwarding = 1`.
Then it sees the bind of an onward ssh. It judges the hop as it does
under `ssh -A` [S3 E8].

**A session on this machine** (`mosey localhost`, `bootstrap.md` §2.2,
no SSH) has no bind. There is no SSH connection, and no far host for a
bind to name. Its forwarder is `Unbound`, and skips steps 2 and 3. Thus
each connection gets to the agent as the connection of a local process
does. This gives the shell nothing more than it has: the shell runs as
the same user, on the same machine as the agent socket. All other
forwarders with no bind refuse each agent channel (D25).

## 4. Server side

### 4.1 Where the socket lives

The `SSH_AUTH_SOCK` of the login shell is `R/mosey/SID-HEX/agent.sock`,
in the session directory of `server.md` §2.6. The **spawner** makes it.

proto runs under Landlock deny-all and seccomp. Thus it cannot bind,
listen, accept or connect. It must not be able to, because it holds the
keys. The spawner already accepts on `attach.sock` in the same
directory. It also accepts on the agent socket. It sends each accepted
connection to proto in an `AgentConn` IPC message that carries its fd
(`server.md` §3.3). proto does not need `accept4`, so its policy does not
change.

- **When:** the spawner makes the socket only when the first
  `ClientLine` of the session says `!agent=yes`. It makes it after the
  credential has named the session, and before the shell starts. The
  shell's environment needs the path. If this fails, the spawner logs
  the failure, and the shell starts with no `SSH_AUTH_SOCK`. `ssh`
  without `-A` gives the same. The client says `!agent=yes` only when it
  forwards the agent: the server allowed it, and the bind is verified
  and pinned (`bootstrap.md` §8).
- **How:** `SOCK_STREAM`, mode 0600, in the 0700 directory. The spawner
  binds it at `agent.sock.tmp`, listens, then renames it. It does the
  same for `attach.sock`.
- **Who:** the `SO_PEERCRED` uid of each accepted connection must be the
  spawner's own uid or root's (0). If not, the spawner closes the
  connection and does not answer. The spawner lets root in, because the
  forwarded socket of sshd also lets root in (only its file mode guards
  it). Thus `sudo -E ssh-add -l` works as under `ssh -A`. Root can get
  to the user's processes and files in any case [ssh]. The attach socket
  stays for the user only (`server.md` §2.6).
- **State:** the spawner keeps no state for a connection. It accepts the
  connection, checks the peer, sends the fd to proto, and closes its own
  copy. proto limits the number of live connections (§4.2). proto
  answers a connection that it refuses as an agent with no keys (§4.3).
- **Teardown:** the socket goes when the session directory goes.

A resume does not change the socket. The shell keeps its
`SSH_AUTH_SOCK` for all of its life. Each connection goes to the client
that is attached at that time. proto refuses the connection (§4.3) if no
client is attached, or if that client did not negotiate the agent. The
one exception is the start of the session (§4.2): a connection made
before the first client attaches waits for that client.

A session started without `!agent=yes` has no socket. A later resume
with `!agent=yes` does not add one, because the shell's environment was
fixed when the shell started [derived].

### 4.2 proto

**Start of the session.** proto holds each `AgentConn` until the first
client attaches. It holds it for a maximum of `AgentStartupHold` = 10 s
[choice] from the start of proto. It holds a maximum of
`channel.MaxStreams` (16, `internal/channel/mux.go`) connections, and
refuses more (§4.3). When the first client attaches, proto serves the
held connections as this section gives. When the time ends, proto
refuses the connections that it still holds.

The reason: the shell starts before the client has completed its
handshake. Without the hold, a login rc that runs `ssh-add -l` or
keychain finds no agent. Under `ssh -A`, the agent is there from the
first line of the shell. 10 s is sufficient for the handshake over a
slow path with loss, with a margin.

**After the start**, proto refuses an `AgentConn` (§4.3) in these
conditions:

- No client is attached.
- The attached connection did not negotiate `ChannelAgent`.
- `channel.MaxStreams` = 16 [choice] agent channels are already open on
  the attached connection (§5.2).

If not, proto opens an agent channel (§5). It relays the bytes of the fd
into the channel, and the bytes of the channel out to the fd. It does
not read them in either direction. It continues until the two directions
have ended, or until the channel is reset.

proto cannot use `shutdown(2)`, because its policy does not have that
call. Thus, when the direction from the client ends, proto writes the
bytes that it has, and then closes the fd fully. Far programs read
replies by their length prefix. They do not use a half-close [ssh].

When the attached connection goes (detach, takeover), proto resets its
channels and closes their fds. The far program sees its connection end.
This is also what it sees under `ssh -A` when the connection drops.

### 4.3 Refused connections

proto does not close a connection that it refuses. It answers it as an
agent with no keys (`agent.Refuse`, `internal/agent/refuse.go`):

- `SSH_AGENTC_REQUEST_IDENTITIES` gets `SSH_AGENT_IDENTITIES_ANSWER`
  with zero keys.
- All other requests get `SSH_AGENT_FAILURE`.

proto reads only the length and the type of each request. It discards
the remainder of the request, and does not keep it in memory. It
continues until the far program closes the connection.

The reason: OpenSSH reports a closed agent connection as a fault of the
agent. An agent with no keys is the true state, and OpenSSH reports it
clearly. We measured OpenSSH 10.6 [M]:

| Command | Closed connection | Agent with no keys |
|---|---|---|
| `ssh-add -l`, `ssh-add -L` | `error fetching identities: communication with agent failed` | `The agent has no identities.` |
| `ssh-add KEY` | `Could not add identity …: communication with agent failed` | `Could not add identity …: agent refused operation` |
| `ssh-add -D` | killed by `SIGPIPE`, no message | `Failed to remove all identities.` |
| `ssh-keygen -Y sign -U -f KEY.pub` (git signing) | `Couldn't find key in agent` | the same |
| `ssh-keygen -Y sign -f KEY.pub`, no private key | `No private key found for public key …` | the same |
| `ssh HOST` | tries its other keys; `ssh -v` shows `communication with agent failed` | tries its other keys |

We also measured an answer of `SSH_AGENT_FAILURE` to all requests. Then
`ssh-add -l` prints `error fetching identities: agent refused
operation`. That reads as a fault of the agent, so we do not use it.

An agent answer cannot carry text. Thus the reason for the refusal goes
to the server log, one line for each connection:

| Reason | Log message |
|---|---|
| no client is attached | `refusing an agent connection: no client is attached` |
| `AgentStartupHold` ended with no client | `refusing an agent connection: no client attached in time` |
| the client did not negotiate `ChannelAgent` | `refusing an agent connection: the attached client forwards no agent` |
| `channel.MaxStreams` agent channels are open | `refusing an agent connection: the attached client has the most agent channels open`, with `limit=16` |
| `MaxRefusedAgentConns` refused connections are open | `closing an agent connection unanswered: too many refused connections are open`, with `limit=16` |

**Limits.** A refused connection has no time limit, because a real agent
connection has no time limit. These limits apply:

- proto answers a maximum of `MaxRefusedAgentConns` =
  `channel.MaxStreams` (16) [choice] refused connections at the same
  time. It closes more connections without an answer, as it did before
  this section.
- A request is a maximum of `agent.MaxRefusedRequest` = 256 KiB [ssh:
  the agent of OpenSSH accepts no larger message]. A larger request, or
  a request of zero bytes, closes the connection.
- One connection gets a maximum of `agent.MaxRefusedRequests` = 16
  [choice] answers. Then proto closes it. `ssh-add -l` sends one
  request.
- proto closes all refused connections when the session ends.

## 5. The stream protocol (`internal/channel`)

`ssp.md` §1.2 gives the reliability of the agent channel to this slice.
The **stream protocol** is a small, reliable byte stream for each
channel, with flow control. It is multiplexed over the `CHANNEL` frames
of the transport. It follows the sequence-and-window design of TCP
[RFC 9293] and the stream ids of QUIC [RFC 9000 §2.1]. It is as simple
as agent traffic permits. Agent traffic is requests and answers of a few
hundred bytes to a few KiB [S7: provenance statements are up to 9.2 KB].
Usually there is a maximum of one request in flight.

### 5.1 Frame body

The body of a `CHANNEL` frame (`transport.md` §4.2) is:

```
off  len  field
0    4    stream id (u32, little-endian, transport.md §2.3)
4    1    op
5    …    the op's fields, then the tail: zero padding to the body's
          length, or fields of a later release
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

- **The tail** (`versioning.md` §8, Dan, 2026-12-06). After the fields
  that the receiver knows, the rest of the body is the tail. The
  receiver skips it, whatever it holds. The padding is part of the
  tail, so the parser no longer checks it for zeros. A later release
  can add a field after an op's fields. The padding is zeros, so such a
  field must read all zeros as "absent" (`versioning.md` §8.2, rule 8).
  The tail costs nothing: the fields were self-delimiting already, and
  the padding was there already.
- **No critical length.** Every field of OPEN, ACCEPT, DATA and ACK is
  critical, and RESET's reason is optional. No op needs a critical
  length: a later critical meaning is a spare flag bit of DATA or ACK, a
  new channel type in OPEN, or a new critical op, and a receiver
  refuses each of these.
- **RESET's reason** is an open set: a reason that the receiver does not
  know is a stream that is over, as every reason is.

- **Ops are open** (`versioning.md` §2, §3). Each frame is one op, and
  the transport delimits the frame. Thus a receiver can drop a frame of
  an unknown op, and not read it. Bit 7 of the op is its critical
  marking:
  - An unknown op with bit 7 set: the receiver drops the frame and
    counts it. The frame changes nothing, not even the stream that it
    names.
  - An unknown op with bit 7 clear: the frame is malformed. This resets
    the stream that it names (§5.7).

  All ops in the table are part of protocol 1. The header (stream id and
  op) is the envelope (`versioning.md` §5). The flag bits and the padding
  of a known op belong to that op, and the parser checks them fully. A
  reserved flag bit that is set is malformed, because a flag can change
  the meaning of the other fields.
- **Padding.** Zero bytes pad each body, so that the sealed plaintext
  (the kind byte and the body) is a minimum of `wire.PadFloor` = 64
  bytes. Above that, Padmé rounds the size up, to a maximum of
  the connection's `Conn.MaxPayload()` + 1: 1203, or 1171 with the
  feature `jumped` (`jump.md` §7.3). This is the rule of `ssp.md` §9.2. We
  apply it here so that the exact size does not identify an agent
  request [derived]. The sender writes the padding as zeros. The parser
  skips it as part of the tail, and does not check it.
- **Limits.** `offset + length` and `next` are less than 2^62 [derived:
  no stream gets near this value, and the limit keeps each sum in an
  int64]. The `length` of DATA fits in the body. A window is a maximum of
  `MaxWindow` = 1 MiB [choice]. A larger window is a protocol error.
- **Stream ids.** The side that opens a stream chooses its id. The
  **server** opens odd ids, 1, 3, 5, …, and each id is larger than the
  one before. The **client** opens even ids, 2, 4, 6, …, in the same
  way, for `direct-tcp` and `direct-udp` (G21, `jump.md` §4). Thus the
  two sides cannot use the same id [RFC 9000 §2.1]. An opener may skip
  ids. The client skips an id whose low 16 bits are those of a live
  stream, because a `direct-udp` flow is named by those bits
  (`jump.md` §4.5). The receiver answers RESET protocol to a
  `direct-udp` OPEN whose low 16 bits equal those of a live
  `direct-udp` stream on that connection, and changes nothing else.
- **The fields of a type.** An OPEN of `direct-tcp` or `direct-udp`
  carries a destination after the window: port (2, u16 LE, 1..65535),
  host length n (1, 1..253), host (n) (`jump.md` §4.2). Their ACCEPT
  carries the address that the destination was reached on after the
  window: n (1, 4 or 16), the address (n) (`jump.md` §4.3). Then the
  tail starts. A receiver that does not serve the type answers RESET
  refused and does not read them. A receiver that serves it checks them
  in full; a bad one is malformed. Every other type has no fields of
  its own.
- **RESET reasons:**
  1. refused: the type is not negotiated, or this side does not serve it.
  2. limit: too many streams.
  3. unavailable: this side cannot get to its local end.
  4. protocol: the peer did not obey the rules of §5.
  5. gone: no such stream.
  6. aborted: the local end failed.
  7. no-host: the destination's name does not resolve (`jump.md` §4.3).
  8. forbidden: the destination is one that this side refuses.
  9. connect-refused: the destination refused the connection.
  10. unreachable: no answer from the destination in time, or no
      route.

  A receiver handles all values the same: the stream is over.

`channel.ParseFrame` is the only parser. Its fuzz target checks these
conditions:

- The parser marshals each frame that it accepts to the same bytes
  again, less its tail; zero padding takes the tail's place.
- Any bytes in the tail change nothing.
- Each refusal leaves the mux unchanged (§5.7).
- `versioning.md` §7 is true: the parser reports a frame of an unknown
  op with bit 7 set as one to drop (`channel.ErrIgnored`), and this
  frame changes nothing. A frame of an unknown op with bit 7 clear is
  malformed.

### 5.2 Opening

The opener sends OPEN(type, its receive window). It sends OPEN again on
the RTO (§5.5), until ACCEPT or RESET arrives. It stops after
`OpenTimeout` = 30 s [choice: more than the 5 s agent dial of the
client, with a margin for a path with loss]. The receiver does these
actions:

- It answers RESET refused to an OPEN whose type it does not serve, or
  whose id has the wrong parity for the sender.
- It answers RESET limit when it already has `MaxStreams` = 16 live
  streams [choice].
- If not, it makes the stream (state *Opening*), and asks its owner in
  the background: the agent forwarder of the client (§3), or proto's
  forwarder for `direct-tcp` and `direct-udp`, which gets the
  destination too and accepts only once the socket is connected
  (`jump.md` §4.3). It ignores an
  OPEN sent again for an *Opening* stream. It answers ACCEPT again to an
  OPEN sent again for an open stream.
- It sends ACCEPT(window) when the owner accepts the stream. It sends
  RESET when the owner refuses the stream.

The opener sends no DATA before ACCEPT. This costs one round trip for
each agent connection. An SSH channel open costs the same [RFC 4254
§5.1].

### 5.3 Sending

Each direction of a stream is a sequence of bytes, numbered from 0. The
sender keeps each byte that it has sent and that the peer has not
acknowledged. It keeps a maximum of `SendBuffer` = 64 KiB [choice: a
large agent answer in a few windows]. A larger write blocks the local
reader. This is the back-pressure into the local socket.

The sender sends DATA that covers bytes from `next-to-send` while the
two conditions that follow are true:

- The bytes are in the window of the peer: `offset + length ≤ peerNext +
  peerWindow`, from the newest ACK.
- The unacknowledged bytes of the mux, for all streams, stay at a
  maximum of `MaxInFlight` = 32 KiB [choice: a burst of a maximum of 28
  datagrams next to the traffic of the terminal].

Each DATA carries a maximum of `MaxData` = `Conn.MaxPayload()` − 16
bytes: 1186, or 1154 on a connection with the feature `jumped`
(`jump.md` §7.3). The end of the local input is a FIN: the flag on the last
DATA, or a DATA of length 0 at the end offset.

### 5.4 Receiving

The receiver keeps `next`, the first byte that it has not received. It
also keeps a buffer of bytes that it has received and not yet written to
the local end. The buffer holds a maximum of `RecvBuffer` = 64 KiB. The
window of the receiver is `RecvBuffer − buffered`.

- **DATA with `offset ≤ next < offset + length`:** the receiver adds the
  bytes from `next` to the buffer, up to the window, and moves `next`
  forward.
- **DATA fully below `next`:** a duplicate.
- **DATA that starts above `next`:** out of order. The receiver drops
  it. There is no reassembly: the go-back resend of the sender fills the
  gap (§5.5). The receiver also acknowledges duplicates and out-of-order
  DATA.
- **FIN at offset `f`:** the end of the stream is `f`. A second FIN at a
  different offset, or a byte at or after `f`, is a protocol error
  (RESET protocol). When `next = f` and the buffer is empty, the
  receiver tells the local end (§5.6).
- **Each DATA** gets an ACK(next, window, FIN received if `next = f`)
  immediately. Agent traffic is too sparse for delayed ACKs to save
  anything. An immediate ACK also keeps the RTT sample clean.
- **Window update:** the receiver sends an ACK without a request in two
  conditions:
  - A write to the local end makes free a minimum of half the buffer.
  - The write opens a window that was less than one `MaxData`.

An ACK whose `next` is above the bytes sent, or moves back, is a
protocol error. An ACK that repeats causes no problem.

### 5.5 Retransmission

Each mux has one RTO, from RFC 6298:

- SRTT and RTTVAR come from ACKs of DATA sent one time (Karn's rule:
  never from a byte sent again).
- `RTO = SRTT + 4·RTTVAR`. The initial RTO is 1 s.
- The minimum is `MinRTO` = 200 ms [choice: above the effective ~150 ms
  minimum of D11, because this peer does not delay its ACKs].
- The maximum is `MaxRTO` = 4 s [choice].

When the oldest unacknowledged byte of a stream has waited one RTO, the
sender goes back: `next-to-send` = the oldest unacknowledged byte. The
RTO then doubles, up to the maximum. An ACK that moves forward stops the
doubling.

The same timer also does these actions:

- It sends an unanswered OPEN again.
- It sends a DATA of length 0 at the next offset as a probe, while a
  peer window of 0 stops data. The peer answers the probe with an ACK.

There is no stall limit. A stream lives as long as the connection under
it, through outages. An `ssh -A` channel also lives as long as its TCP
connection. When the connection ends (detach, takeover, the shell
exits), each stream on it ends.

### 5.6 Closing

A stream is **done** when the two directions have ended. That is:

- the peer has acknowledged the FIN of this side;
- this side has received the FIN of the peer, and has written out all
  bytes before it.

The mux keeps a done stream for `Linger` = 10 s [choice: more than two
maximum RTOs]. During that time, it answers DATA sent again with ACKs.
Thus a lost last ACK does not cause the peer to send again and again.
The mux keeps a maximum of `MaxLinger` = 64 done streams. It forgets the
oldest first.

The mux answers a frame for an id that it does not know (never seen, or
forgotten) with RESET gone. The exception is a RESET: the mux does not
answer a RESET.

- The **client** (not sandboxed) gives the FIN of the peer to its agent
  connection as `shutdown(SHUT_WR)`. ssh does the same with a channel
  EOF [ssh]. The **server** cannot do this. It closes as §4.2 gives.
- `Stream.Close` before the two directions have ended sends RESET
  aborted. The stream is then gone immediately.

### 5.7 What the mux guarantees

- A frame that does not parse, or that does not obey a rule above,
  changes no stream state, except the RESET that it causes. A frame that
  parses but names no stream changes nothing.
- Memory has a limit: `MaxStreams` × (`SendBuffer` + `RecvBuffer`) =
  2 MiB for each connection, plus `MaxLinger` small records.
- While the connection is alive, nothing waits for the peer forever. The
  exception is the data of a stream, which the window of the peer
  controls.

## 6. Constants

| Name | Value | Provenance |
|---|---|---|
| `MaxBindFrame` (was `MaxCaptureFrame`) | 16 KiB | [derived] §2.2 |
| `agent.DialTimeout` (connect, write the bind, read its reply; `internal/agent/relay.go`) | 5 s | [choice] |
| `MaxBindReply` | 4 KiB | [choice] |
| `channel.MaxStreams` for each connection (`internal/channel/mux.go`); proto also uses it for agent connections (§4.2) | 16 | [choice] |
| `server.MaxRefusedAgentConns`, refused connections answered at the same time (§4.3) | 16 | [choice] `channel.MaxStreams` |
| `agent.MaxRefusedRequest`, largest request on a refused connection | 256 KiB | [ssh] |
| `agent.MaxRefusedRequests`, answers for each refused connection | 16 | [choice] |
| `SendBuffer`, `RecvBuffer` for each stream | 64 KiB each | [choice] |
| `MaxInFlight` for each connection | 32 KiB | [choice] |
| `MaxData` | 1186 B; 1154 B with `jumped` | [derived] `Conn.MaxPayload()` − 16 (`jump.md` §7.3) |
| `MaxWindow` | 1 MiB | [choice] |
| Initial RTO, `MinRTO`, `MaxRTO` | 1 s, 200 ms, 4 s | [RFC 6298 §2]; [choice] |
| `OpenTimeout` | 30 s | [choice] |
| `Linger`, `MaxLinger` | 10 s, 64 | [choice] |
| Padding | sealed plaintext ≥ 64 B, Padmé above, ≤ `Conn.MaxPayload()` + 1 (D5; smaller with `jumped`, `jump.md` §7.3) | `ssp.md` §9.2 |

## 7. Tests

- **`internal/agent`:**
  - `ParseBind` and `NewBind` with a bind without forwarding, a bad
    signature, and bytes after the contents.
  - The pin with plain, hashed, `[host]:port`, alias, `@revoked` and
    `@cert-authority` entries (`FuzzPin`).
  - `internal/sshclient` fuzzes the source of the bind, the key exchange
    (`FuzzKexTap`, `ssh.md` §9).
  - `Refuse` gives an empty list and `SSH_AGENT_FAILURE`. It closes on a
    bad length and after `MaxRefusedRequests`. It ends with its context.
    `FuzzRefuse` compares its answers with a reference parse. A real
    `ssh-add -l` against it prints `The agent has no identities.`
- **`internal/channel`:**
  - `FuzzParseFrame`: round trip; padding must be zero; unknown ops by
    their bit 7.
  - `FuzzMux`: with all frames from the peer, all limits stay true.
  - Streams over a seeded simulated path under synctest (D18). channel
    needs no addresses, so the path is a small link, not netsim. With
    loss, reordering and duplication, the streams deliver exactly the
    bytes written, in order, in the two directions, with many streams at
    the same time.
  - Windows keep the buffer of a slow reader to `RecvBuffer`.
  - RESETs and limits. A done stream lingers, and then the mux forgets
    it.
- **`internal/transport`:** `CHANNEL` frames get to `RecvChannel` only
  on a connection that negotiated a channel type other than the
  terminal.
- **`internal/e2e`, in process over netsim:**
  - An agent channel carries a request and an extension message that
    mosey does not know (`unheard-of@example.com`) byte for byte to a
    fake agent. The fake agent sees the replayed bind first.
  - Each refusal of §4.3 gets an empty list, and `SSH_AGENT_FAILURE` for
    a sign request. Each refusal logs its own line.
  - The limits of `channel.MaxStreams` and `MaxRefusedAgentConns` stay
    true.
- **`internal/e2e`, real binaries through a throwaway sshd,** with a
  throwaway `ssh-agent` and key:
  - remote `ssh-add -l`;
  - an ssh to a second throwaway sshd, signed through the forwarded
    agent;
  - a key added with `ssh-add -h A -h 'A>B'` works for the hop as under
    `ssh -A`, and a key constrained to a different hop does not work;
  - no `SSH_AUTH_SOCK` with `ForwardAgent no` or `-a`;
  - a resume by a client with no agent: `ssh-add -l` prints `The agent
    has no identities.` (§4.3);
  - the session continues with the agent off when the server has
    `AllowAgentForwarding no`.

## 8. No agent-specific code (D17, D28)

D28, as amended on 2026-11-15, makes agent forwarding independent of a
particular agent. mosey forwards the agent as `ssh -A` does. It has no
code for quoin or for any other agent. Each agent channel is the
replayed bind (§3), and then an opaque byte stream. Thus the extension
messages of an agent pass through unchanged (§1). §7 tests this byte for
byte with an extension that we made up.

If an agent or its host-side tools need more than the semantics of
`ssh -A`, they do it on their own side. mosey does not wait for them.
Such a tool can use the documented process shape of mosey
(`bootstrap.md` §8, `server.md` §2), as all programs can.

The reference for "works as under `ssh -A`" is the `ssh-agent` of
OpenSSH. The e2e tests use a throwaway `ssh-agent`, with destination
constraints (`ssh-add -h`), through a throwaway sshd (§7). A test
against a different agent belongs in the test suite of that agent.
