# Jump hosts and hand-up (G21)

Owner: **jump** slice. Packages:

- `internal/jump`: the client's jump connection, the stream and
  datagram adapters over it, and proto's side of the two forwarding
  channel types.
- `internal/handup`: the hand-up request on the session socket, the
  `handup` channel's messages, and the client's checks.
- The jump and hand-up parts of `internal/sshconfig`, `internal/sshclient`,
  `internal/transport`, `internal/handshake`, `internal/channel`,
  `internal/server`, `internal/ipc`, `internal/client`, `internal/app` and
  `cmd/moseygui`.

This document implements G21 (`docs/plans/gui-and-platforms.md` §2,
Dan, 2026-12-09). It also uses G20 items 2, 4 and 5, D7, D15, D21, D25
and D26. PLAN §2 and G21 win over this document.

Other documents give the adjacent parts:

- `ssh.md` §3.10: the `ProxyJump` directive and `-J`, faithful to
  OpenSSH.
- `transport.md` §3.6, §4.2, §4.5: the channel types, the feature
  `jumped`, and the DATAGRAM frame.
- `agent.md` §5.1, §5.2: the stream protocol, which the `direct-tcp`
  and `handup` channels use.
- `server.md` §1, §2.12, §2.13, §3: the forwarding role, the jump
  session, the session socket and the IPC.
- `bootstrap.md` §2, §6.2, §7.2: `-J`, `!attach=jump` and the address
  through a jump.

The document has two slices. Do slice 1 first. Slice 2 uses all of it.

- **Slice 1, ProxyJump:** §2 to §9.
- **Slice 2, hand-up:** §10 to §15.

Provenance tags:

- **[G21]**, **[G20]**, **[D*n*]**: a locked decision.
- **[ssh]**: OpenSSH 10.6p2, its man pages, or its black-box behaviour.
  The black-box facts come from `ssh -G` with test config files, run on
  2026-12-09.
- **[RFC n]**: an RFC.
- **[P §x]**: the Mosh paper (Winstein and Balakrishnan, USENIX ATC
  2012).
- **[M]**: our own measurement.
- **[derived]**: calculated here from other cited values.
- **[choice]**: our choice, not tuned.

We did not read Mosh source. Mosh has no jump host support. Its man page
offers only a choice of the address that UDP goes to
(`--experimental-remote-ip`).

---

## 1. What the user gets

- `mosey -J A B` connects to B through A. The SSH to B and the UDP to
  B both go through A. B can be on a private network that only A can
  reach.
- `ProxyJump A` in `~/.ssh/config` for B does the same. mosey reads it
  as OpenSSH reads it.
- In a window on A, `mosey B` opens B in the same window, on top of A.
  The client connects to B through its connection to A. When B ends,
  A comes back. The command on A waits, and then exits with B's status.
  This is **hand-up**.
- Hand-up happens only when the client's session to A forwards the
  agent. Then a program on A could already log in to B as the user, so
  hand-up gives A nothing new. mosey asks no question of its own. The
  agent decides about the login to B with its own rules (§14.2).
- If hand-up is not possible, `mosey B` runs nested in A's session, as
  it does today. It prints nothing about this: hand-up is an
  optimisation. The reason goes to the debug log (§15).
- A cannot read the session on B. The keys of B's session exist only on
  the client and on B. The agent on B comes from the client, over B's
  own agent channel. A does not get the agent.

## 2. Terms

| Term | Meaning |
|---|---|
| **A** | the jump host |
| **B** | the destination |
| **jump connection** | a mosey connection from the client to A that has no terminal. It carries only `direct-tcp` and `direct-udp` (§4) |
| **jump session** | the server side of a jump connection: a spawner with no pty, no emu and no shell (`server.md` §2.12) |
| **carrier** | the connection to A that carries B's traffic. For `-J`, it is a jump connection. For a hand-up, it is the terminal connection to A's session |
| **flow** | one `direct-udp` channel: datagrams between the client and one UDP address that A reaches |
| **forward role** | `mosey --serve=forward`: the short process on A that resolves one destination and connects one socket to it (§6) |
| **hand-up** | `mosey B` typed in a session on A, done by the client through its connection to A (§10) |
| **stack** | the sessions of one window, B on top of A (§14) |

---

# Slice 1: ProxyJump

## 3. `-J` and `ProxyJump`

`ssh.md` §3.10 gives the directive in full. In short:

- `ProxyJump` and `-J` take `none`, or a comma list of
  `[user@]host[:port]` or `ssh://[user@]host[:port]`. IPv6 goes in
  brackets [ssh].
- `ProxyJump` and `ProxyCommand` compete. The first one that is set
  wins [ssh].
- The client resolves each jump host with its own config, not with the
  destination's config [ssh].
- The client resolves B with its own config. A gets only the `HostName`
  and the `Port` of B. A resolves the name with its own resolver, DNS
  and `/etc/hosts`, and with no ssh config [G21 (2)].

**One jump host only, in this slice.** A list of more than one host
parses, and `%j` and `%C` follow it as in OpenSSH. But the client stops
before it connects:

```
mosey: ProxyJump through more than one host is not supported yet
```

§8 gives the reason: B's handshake does not fit through two jump
connections. A chain of hops that comes from a jump host's own
`ProxyJump` is the same case: one hop only (§16, decision 1).

## 4. The channel types

Two new channel types go in the hello (`transport.md` §3.6). Both are
opened only by the client. Both name a destination.

| Type | Value | Semantics |
|---|---|---|
| `direct-tcp` | `0x02` | a reliable byte stream to a TCP host and port, as SSH's `direct-tcpip` [RFC 4254 §7.2]. It uses the stream protocol of `agent.md` §5 |
| `direct-udp` | `0x03` | datagrams to a UDP host and port. A stream of the stream protocol opens and closes it. The datagrams go in DATAGRAM frames (`transport.md` §4.5) |
| `handup` | `0x04` | slice 2 (§12) |

These are D15's port forwarding types. A later `-L` style forward can
use them with no change on the wire [D15: port forwarding must not be
ruled out].

### 4.1 When they are offered

- The **client** offers `direct-tcp` and `direct-udp` on every
  connection. A hand-up uses the connection that exists (G21 (3)), and a
  hello is fixed for the life of a connection (`transport.md` §8.1).
- A **terminal server** offers them when its platform has the forward
  role (§6.5). Then a hand-up can use any session.
- A **jump server** offers only these two. It refuses a hello that has
  the terminal.
- A side does not open a stream of a type that was not negotiated. The
  receiver refuses it with RESET refused (`agent.md` §5.2).
- The server never opens `direct-tcp` or `direct-udp`. The client
  refuses such an OPEN with RESET refused.

Cost in the hello: two bytes in the channels element [derived]. The
largest hello of this build is 15 bytes: the protocol byte (1), attach
(3), channels with six types (8), `ui` included (`ui.md` §3.4), and
features with one code (3). `MaxHello` is 34.

### 4.2 OPEN with a destination

The OPEN of `direct-tcp` and `direct-udp` has fields of its type after
the window. The tail rule (`agent.md` §5.1) does not apply to them: a
receiver that does not know the type refuses the stream, so it never
skips them.

```
off  len  field
0    4    stream id
4    1    op = 0x01 OPEN
5    1    type: 0x02 or 0x03
6    4    window
10   2    port, u16 LE: 1..65535
12   1    n: the length of the host, 1..253
13   n    host
13+n …    tail: zero padding, or fields of a later release
```

- **host** is an IPv4 literal, an IPv6 literal without brackets and
  without a zone, or a DNS name. A name is labels of 1 to 63 bytes, each
  of letters, digits, `-` and `_`, joined by `.`, 1 to 253 bytes in all
  [RFC 1035 §2.3.4; `_` because ssh_config permits it in `HostName`]. A
  label does not start or end with `-` [RFC 952; RFC 1123 §2.1]. A
  trailing `.` is permitted, but `.` alone is not. Nothing else is
  permitted.
- The parser checks the host and the port in full. A bad one is a
  malformed frame. It resets the stream with RESET protocol and changes
  nothing else (`agent.md` §5.7).
- The `Accept` function of the mux gets the type, the host and the port.

### 4.3 ACCEPT and the RESET reasons

The receiver sends ACCEPT only after the forward role has connected
(§6). So ACCEPT means "connected", as an SSH channel open confirmation
does [RFC 4254 §5.1].

The ACCEPT of `direct-tcp` and `direct-udp` has a field of its type
after the window: the address that the role connected to. As in OPEN,
the tail starts after it.

```
off  len  field
0    4    stream id
4    1    op = 0x02 ACCEPT
5    4    window
9    1    n: 4 or 16
10   n    the IP address, IPv4 or IPv6, network order
10+n …    tail
```

Any other n is a malformed frame. The client uses the address of a
`direct-tcp` stream to send B's UDP (§7.2). The address is A's view.
It tells the client nothing that it could not learn from B's own
`SSH_CONNECTION`.

Four RESET reasons are added to `agent.md` §5.1. Reasons are an open
set, so this needs no feature.

| Reason | Name | Meaning | Client's words |
|---|---|---|---|
| 7 | no-host | the name does not resolve on A | `A cannot find HOST` |
| 8 | forbidden | the destination is one that A refuses (§6.3) | `A may not connect to HOST:PORT` |
| 9 | connect-refused | the destination refused the connection | `HOST:PORT refused the connection from A` |
| 10 | unreachable | no answer in time, or no route | `A cannot reach HOST:PORT` |

Reason 3, unavailable, means that A could not start the forward role.
Reason 2, limit, means that A has too many forwards in progress (§6.4).

### 4.4 `direct-tcp`

After ACCEPT, the stream is the TCP connection. Bytes go both ways as on
any stream of `agent.md` §5. A FIN from the client is a `shutdown(SHUT_WR)`
of the TCP socket on A, after proto has written all the bytes before it.
Bytes from the destination keep coming until its own EOF. EOF from the
TCP socket is a FIN to the client. An error on either side is a RESET
aborted. These are the semantics of `direct-tcpip` [RFC 4254 §5.3: a
channel EOF becomes a half-close; G21 (3)].

proto relays the stream as it relays an agent connection (`agent.md`
§4.2). For the half-close, proto's seccomp policy gets `shutdown`
(`server.md` §6.3). The call acts only on an fd that proto already
holds, so it gives proto no new reach. Without it, a protocol that
half-closes (an HTTP/1.0 client, `nc -N`, rsync over a later `-L`
forward) would lose the destination's last bytes.

The stream protocol is tuned for agent traffic (`agent.md` §5): 32 KiB
in flight. At a round trip of 100 ms, that is 320 KiB/s [derived]. The
D7 upload of a 10 MiB mosey to B then takes about 32 s. This happens
once for each host. The constants do not change in this slice.

### 4.5 `direct-udp`

A `direct-udp` stream is a control stream. It carries no bytes. Its
life is the flow's life:

- The client opens the stream. After ACCEPT, the flow is open. The A
  side has a UDP socket that is connected to the destination.
- The client sends no DATA on it. DATA on it is a protocol error:
  RESET protocol.
- A FIN or a RESET from either side closes the flow. The A side closes
  the socket.
- When the carrier ends, every flow on it ends.

**The flow id** is the low 16 bits of the stream id. The DATAGRAM frame
carries it (`transport.md` §4.5). The client never opens a stream whose
low 16 bits are those of a live stream: it skips that id. Ids only
increase, so a skip is permitted (`agent.md` §5.1). The receiver checks
this too. It answers RESET protocol to a `direct-udp` OPEN whose low 16
bits equal those of a live `direct-udp` stream on that connection, and
it changes nothing else. So A's map from flow id to socket always has
one entry for each id.

**Datagrams.** Each DATAGRAM frame carries one UDP payload of 0 to
`MaxDatagramBody` = 1200 bytes [derived: `transport.MaxPayload` 1202
less the 2-byte flow id; equal to `wire.MaxHandshake`, so every
handshake and rekey message of B fits, §8].

- **The client to the destination.** proto writes each datagram of an
  open flow to the flow's socket with `write`. A full socket buffer drops the
  datagram. A frame for a flow that is not open is dropped and counted.
- **The destination to the client.** proto reads the flow's socket with
  `read` and a buffer of 1233 bytes. On a connected UDP socket each
  `read` returns one datagram, so a result over 1200 bytes shows a
  datagram that is too large. That datagram is dropped and
  counted. Otherwise proto sends it in a DATAGRAM frame. When the
  transport holds a frame back (`ErrBlocked`), proto drops it.
- **No retransmission, no order, no padding.** SSP and the transport
  of B own these. B pads its own datagrams (`ssp.md` §9.2). A DATAGRAM
  frame adds no padding: the outer size is the inner size plus 2
  [derived], and the inner size is already padded.
- **A connected socket.** The A side uses `connect(2)` on the UDP
  socket. Then the kernel delivers only datagrams from the destination
  address [RFC 1122 §4.1.3.4 and `connect(2)`]. A flow cannot become a
  relay for other senders.

## 5. The jump connection

A jump connection is a mosey connection to A with no terminal [G21 (3),
G20 (2)].

### 5.1 How it starts

The client bootstraps A over SSH as for a session (D6, D7): the probe,
the upload if needed, and the launcher. The `ClientLine` says
`!attach=jump` (`bootstrap.md` §6.2). Then:

- The launcher takes no lock and chooses no session. It starts a
  spawner in jump mode.
- The spawner binds UDP and starts proto, as for a session. It opens no
  pty, starts no emu and no shell, and makes no attach, agent or
  session socket (`server.md` §2.12).
- The credential line is as usual. Its `name` is `jump`.
- The client dials with a hello of `{direct-tcp, direct-udp}`, no
  terminal and no agent.

`-remote` and `-upload` apply to A as they apply to B: they say which
mosey the far hosts run, and what to do when one has none.

A server that does not know `jump` refuses the line (the attach value is
critical). The client then says:

```
mosey: A's mosey is older and cannot be a jump host
```

A server that does not offer `direct-tcp` and `direct-udp` (a platform
with no forward role, §6.5) knows `jump` but refuses the line with an
`ErrorLine` of code `platform` (`bootstrap.md` §6.4, `server.md` §2.12). A jump session
there would have no channel type for its hello. The client then says:

```
mosey: A cannot be a jump host on this platform yet
```

### 5.2 No agent on A

The client never forwards the agent to A on a jump connection. It sends
no `!agent=yes`, and its SSH to A asks for no agent forwarding. A jump
session has no shell, so nothing on A could use the agent [derived;
G21 rationale: fewer hosts hold the agent]. The SSH login to A still
uses the client's local agent to authenticate, as any login does.

### 5.3 Liveness

A jump connection has no SSP, so it has no heartbeat.

- **The client** sends KEEPALIVE(answer requested) when it has sent
  nothing on the connection for `JumpKeepalive` = 3 s [P §2.3, D11: the
  SSP heartbeat]. The answer is one KEEPALIVE(none), so this amplifies
  nothing (`transport.md` §4.2). While a flow carries B's SSP, B's
  heartbeats already pass every 3 s, so the keepalive rarely goes.
- **The client** counts the carrier silent after `SilentAfter` (15 s,
  `bootstrap.md` §9.2) with nothing authentic from A. Then it replaces
  the carrier (§7.5).
- **The server** ends a jump session that has heard nothing authentic
  for `JumpIdle` = 5 min [choice: much longer than a dead spot on a
  train, short enough that a jump session of a client that went away
  does not stay]. It also ends when the client sends END, and when no
  client confirms a credential in `handshake.CredentialTTL`, as a
  session does.
- A jump session is not resumable. A new jump connection is a new jump
  session.

### 5.4 Roaming

The carrier is an ordinary connection to A. When the client's address
changes, the client calls `LocalAddressChanged` on the carrier, and A
validates the new path (D21, `transport.md` §7). B's connection does
not roam: B sees only A's flow socket.

## 6. The forward role on A

`mosey --serve=forward` [G21 (3)]. Its argv has nothing else. It reads
one request on fd 3: KIND (`tcp` or `udp`), HOST and PORT
(`server.md` §2.14). It does that one request:

1. It resolves HOST, if HOST is a name.
2. It checks each address (§6.3).
3. It connects one socket to the first address that it can connect to.
4. It sends the spawner a status, and on success the address that it
   connected to and the socket. Then it exits.

It holds no keys. It parses only the request on fd 3 and the
resolver's answers. One process does one request, so it can connect
only to the destination of that request [G21 (3)].

The destination is not in argv. On A, another local user can read a
process's argv in `/proc/PID/cmdline`, unless `hidepid` is set
[`proc(5)`]. sshd's `direct-tcpip` does not show the destination
there, so mosey does not either.

### 6.1 Who starts it

proto cannot make sockets (`server.md` §6.3), and must not be able to.
The spawner starts the forward role and passes the socket on:

```
client ── OPEN(direct-*, HOST, PORT) ──► proto
proto ── Forward{id, kind, HOST, PORT} ──► spawner
spawner ── exec mosey --serve=forward; KIND, HOST, PORT on fd 3 ──► forward
forward ── status (+ address, + the connected socket) on fd 3 ──► spawner
spawner ── ForwardConn{id, status, address} (+ the socket) ──► proto
proto ── ACCEPT with the address, or RESET with the reason ──► client
```

The spawner does not resolve or connect. It only checks the fields of
`Forward` (`server.md` §3.3) and writes them to fd 3. This keeps network
input out of the spawner (`server.md` §1.2). The spawner checks the fd
that the role sends: it must be a socket of the kind asked for
(`SO_TYPE` `SOCK_STREAM` for `tcp`, `SOCK_DGRAM` for `udp`) and of the
family of the address (`SO_DOMAIN`). Any other fd is closed, and the
status is 6. The role parses DNS answers, so the spawner does not trust
what it sends. proto cannot make this check: its policy has no
`getsockopt` (§6.5).

### 6.2 Resolution

- An IP literal is used as it is.
- A name is resolved with Go's resolver (`net.Resolver`, pure Go). It
  reads `/etc/hosts` and `/etc/resolv.conf`, as `getaddrinfo` does. It
  reads no ssh config and no mosey config [G21 (2): "A resolves the
  name with DNS only"; A sends no hints].
- The addresses are tried in the resolver's order. For `tcp`, the role
  uses `net.Dialer{Timeout: ForwardConnectTimeout}`, which divides the
  time over the addresses. `ForwardConnectTimeout` = 15 s for the
  request [choice: OpenSSH's sshd has no limit of its own for
  `direct-tcpip`; a bound keeps the spawner's count of requests in
  progress small].
- For `udp`, `connect(2)` sends no packet and does not wait. So the
  first address that is not refused (§6.3) and that the kernel can
  route wins.

### 6.3 Which destinations A refuses

The role refuses an address that no host can serve [derived: the
rules of the credential line's `addr`, `bootstrap.md` §6.3]:

- unspecified (`0.0.0.0`, `::`),
- multicast (`224.0.0.0/4`, `ff00::/8`),
- the limited broadcast `255.255.255.255`,
- IPv6 link-local with no zone (a name or a literal from the client
  cannot carry a zone).

An IPv4-mapped IPv6 address is unmapped first. If every address is
refused, the status is `forbidden`.

The role permits loopback and private addresses. B can be a service on
A itself, or on A's private network. sshd's `direct-tcpip` permits them
too, by default [ssh: `sshd_config(5)` `PermitOpen any`].

**Why this gives the client nothing new.** The client has logged in to
A with SSH. It can run any program on A, and so connect anywhere that A
can reach. `sshd_config(5)` says the same of `AllowTcpForwarding`: to
disable it does not improve security while users have shell access
[ssh]. The forward role connects only where the user could already
connect from A.

### 6.4 Limits

- At most `MaxForwards` = 4 forward roles run at once for one session
  [choice: a hand-up needs one at a time, the SSH exec and then the
  flow]. Another request gets RESET limit.
- The spawner kills a forward role that has not answered in
  `ForwardTimeout` = 20 s [derived: `ForwardConnectTimeout` and 5 s for
  the process to start and answer]. The status is then `unreachable`.
- `direct-tcp` streams count against `channel.MaxStreams` (16), with
  the agent's streams. A hand-up uses at most two at once [derived:
  one SSH exec at a time, and the flow's control stream].
- At most `MaxFlows` = 4 flows are open on one connection [choice: one
  for each B, and a margin]. Another gets RESET limit.

### 6.5 Sandbox and platforms

The forward role is **not sandboxed**, as the launcher and `install`
are not. Its whole job is `socket(2)` and `connect(2)`, which seccomp
cannot restrict by address and Landlock restricts only by TCP port
(`server.md` §6.2). One process for each request gives the limit that a
sandbox cannot: the role exits after one connect.

proto gets the connected socket as it gets an agent connection
(`server.md` §3.3, `AgentConn`): one fd, in non-blocking mode. It wraps
the fd with `os.NewFile`, as it does for `AgentConn`. It never uses
`net.FileConn` or `net.FilePacketConn`: they call `getsockopt`,
`getsockname` and `getpeername`, which proto's policy does not have, and
under `Kill` that kills proto (`server.md` §3.3; S4 §3.3;
`internal/server/protorole.go` wraps the UDP socket before the sandbox
for this reason). On both kinds of socket proto uses only `read` and
`write`. The UDP socket is connected, so it needs no `recvfrom` or
`sendto`. For the half-close of `direct-tcp` (§4.4), proto uses
`shutdown`. That one call is added to proto's seccomp policy
(`server.md` §6.3). proto makes no socket and connects nothing, so its
Landlock policy does not change. A test under the policy shows this
(§18).

**macOS.** The forward role runs as on Linux. proto's Seatbelt profile
(`server.md` §10) needs no new rule for a forwarded socket [M: dan-mac,
macOS 15.7.4, arm64, 2026-12-10]:

- Under proto's real profile, a child read, wrote and shut down
  (`SHUT_WR`) a TCP socket, and wrote and read a connected UDP socket.
  The test made and connected both sockets, and passed them over a Unix
  socket with `SCM_RIGHTS`. The UDP socket's local port is not the port
  that the profile names. The destinations were on `127.0.0.1` and on
  the Mac's LAN address. In the same child, a new TCP connect, a new
  UDP bind and a send from a new UDP socket were still refused.
  (`TestProtoUnderItsProfileUsesSocketsTheForwardRoleConnected`,
  `internal/sandbox`.)
- So Seatbelt checks `network-outbound` and `network-bind` when a
  socket connects, binds or sends to an address. It does not check a
  read, a write or a `shutdown` on a socket that is already connected.
  proto still cannot make or connect a socket of its own.
- The real binary served a jump session with proto in its sandbox: a
  `direct-tcp` stream and a `direct-udp` flow to `127.0.0.1`, 200 of
  200 runs (`TestAJumpSessionServesDirectTCPAndUDPInProtosSandbox`,
  `internal/server`). This needed the spawner's order of `server.md`
  §2.14 step 5. Without it, 26 of 30 runs failed, also with the
  sandbox off.
- The session socket works on darwin. `LOCAL_PEERCRED` gives the
  peer's uid, as `SO_PEERCRED` does on Linux (§11.1). The longest path
  is `/tmp/mosey-UID/SID-HEX/ui.sock.tmp`: 60 bytes with the NUL for
  uid 501, and 67 for the largest uid. `sun_path` holds 104.

So a darwin server offers `direct-tcp`, `direct-udp` and `handup`, as a
Linux server does. A platform with no forward role offers none of the
three. Nothing here rules macOS out (D22).

## 7. The client through a jump

### 7.1 SSH to B

The client resolves B with its own config (`ssh.md` §2.1). It then runs
each SSH exec of the bootstrap (the probe, the upload, the launcher,
`-list`, `-kill`, R3's reconnect) over a new `direct-tcp` stream to
B's `HostName` and `Port`, in place of a TCP dial.

- `sshclient.Transport` gets a `Jump` dialer (`ssh.md` §2.2). It returns
  a `net.Conn` over the stream.
- The adapter has deadlines, so `ConnectTimeout` works (`ssh.md` §4.1).
- Its `RemoteAddr` is `[HostName]:Port` with the network name `jump`,
  so x/crypto's known_hosts check can parse it (`ssh.md` §7).
- The host key check uses the client's `known_hosts` for B, as for a
  direct connection [G21 (4)]. The client knows before it opens a
  stream whether it knows B's host key (`ssh.md` §5).
- The agent bind for B comes from this SSH connection and B's host key
  (D25, `agent.md` §2.3). Thus B's agent channel works as without a
  jump, and A never sees the agent [G21 (4)].

### 7.2 UDP to B

After B's credential line, the client opens a flow on the carrier to
**the IP address that the SSH stream reached**, and the line's `port`.
That address is in the ACCEPT of the `direct-tcp` stream that carried
the launcher exec (§4.3). So B's UDP goes to the host whose host key
the client checked (§7.1).

- The line's `addr` is not used. If it is present and is not that IP
  address, the client logs both and goes on. B supplies `addr`. Through
  a jump, a hostile or wrong B could point the flow at any UDP service
  that A reaches, such as a resolver on A's loopback.
- The client does not resolve B's `HostName` again for UDP. Another
  resolution could give another family or another host, and a UDP
  connect never fails, so the forward role could not try the next
  address.
- The loopback rule of `bootstrap.md` §7.2 does not apply: it is the
  client's view, and the flow uses A's. A loopback address means that B
  is A.

Then the client dials B with `transport.Dial` over a **flow
PacketConn**:

- It implements `ReadFromAddrPort` and `WriteToAddrPort`
  (`internal/transport` `engine.go`), so the transport needs no change
  below it.
- `WriteToAddrPort` sends one DATAGRAM frame on the carrier. The
  address is ignored: a flow has one destination.
- `ReadFromAddrPort` returns the next datagram of the flow, with the
  zero `AddrPort` as its source. The client accepts its peer's packets
  from any source (`transport.md` §7.1), so this is harmless.
- `Close` closes the flow's stream.

### 7.3 The feature `jumped`

B's data packets must fit in a DATAGRAM frame: at most 1200 bytes, not
1232 (§8). B must also know that the path is not local.

- The client offers the feature `jumped` (`transport.md` §3.6,
  `versioning.md` §4) on its connection to B, and only on it.
- A server that knows the feature answers with it. Then the
  connection's `MaxPayload` is `JumpedMaxPayload` = 1170 at both ends
  [derived: 1200 − 30, the data packet overhead]. SSP's
  `Config.MaxPayload` and `Chunk` (`ssp.md` §3, §11), the stream
  protocol's `MaxData` (`agent.md` §5.3) and every padding cap
  (`ssp.md` §9.2, `agent.md` §5.1) use the connection's value,
  `Conn.MaxPayload()`.
- With `jumped`, `ssp.Config.Local` is false at both ends, whatever the
  peer's address is (D11 as amended: local means the peer is on the
  same machine; through A it is not). B sees A's address, which can be
  loopback.
- A server that does not answer with `jumped` would send packets that
  do not fit. The client fails Dial at once:

```
mosey: B's mosey is older and cannot be reached through a jump host
```

### 7.4 Roaming and paths

- B never sees the client's address. It sees the address of A's flow
  socket. B's server validates paths as usual (D21). A path change on
  B's side happens only when the flow moves (§7.5).
- When the client's own address changes, the client calls
  `LocalAddressChanged` on the carrier only. It calls it on B's
  connection only when the flow moves to a new carrier (§7.5).

### 7.5 When the carrier goes

A carrier ends when A's session ends, when it is revoked, or when the
client counts it silent (§5.3) and replaces it.

1. The client gets a new carrier. For `-J`, this is a new jump
   connection (§5). For a hand-up, it is the connection that R3 gives
   to A's session; if A's session has ended, a new jump connection to A.
2. It opens a new flow to the same destination.
3. It moves B's flow PacketConn onto the new flow, and calls
   `LocalAddressChanged` on B's connection.
4. To B, this is a roam: a new source address. B validates it with a
   PATH_CHALLENGE (D21). SSP and its keys do not change.

So a dead spot that ends a carrier does not end B's connection. If B's
connection itself is silent for `SilentAfter`, R3 resumes B as usual
(`bootstrap.md` §9.2.2), over a stream on the carrier.

### 7.6 What the client shows

- The remote mark (`screen.md` §8.8) is B, as without a jump.
  moseygui's bar shows the chain `A › B` (§14.3): A as the user typed
  it in `-J`, `ProxyJump` or the command line to A, then B's host as
  B's server measures it. The client measured both hops [G20 (4)]. The
  relay claim of G20 (4) (FARREMOTE) stays only for nesting.
  Ctrl+Shift+N in a window whose top is through a jump host opens the
  new window through the same chain (§14.4). B's name is the one that A
  resolves, so a window that started B from the client could reach
  another machine.
- No UDP notice is printed for B: B's UDP goes through A. The notice of
  `bootstrap.md` §7.2 still applies to A's own UDP when A has a
  `ProxyCommand`.
- **The detach hint** (`bootstrap.md` §9.3) for a jump host from the
  command line repeats the jump: `mosey -s NAME -J A B`, with the jump
  host in normal form. A hint without the jump would resume a session
  somewhere else. A jump host from the config needs no `-J`: the config
  gives it again.

## 8. Sizes, and why one hop

| Message | Size | Provenance |
|---|---|---|
| carrier's largest frame body | 1202 | `transport.MaxPayload` |
| DATAGRAM body of one hop | 2 + 1200 | §4.5 |
| B's msg1 | exactly 1200 | `transport.md` §3.5, D5 |
| B's msg2 | at most 1180 | `transport.md` §2.1 |
| B's largest rekey message | 1154 | `transport.md` §4.2 |
| B's data packets with `jumped` | at most 1200 | §7.3 |

So every message of B fits through one hop, with no fragment.

Through two hops (`-J A1,A2 B`), the connection to A2 rides on a flow of
A1. Its packets are then at most 1200 bytes. B's msg1 rides in a
DATAGRAM frame on the connection to A2: 2 + 1200 = 1202 bytes of body,
so a packet of 1232 bytes. That does not fit in A1's flow, which takes
at most 1200 [derived]. D5 fixes the outer limit at 1232. The wire
version fixes msg1 at 1200. Only fragmentation could carry it, and the
transport has none (`transport.md` §1). So mosey allows one hop (§16,
decision 1).

## 9. Errors (slice 1)

Each error is one line on stderr. The exit status is as in
`bootstrap.md` §10: 2 for a usage error, 1 for the others.

| When | Line |
|---|---|
| two `-J` | `mosey: only one -J is allowed; separate jump hosts with commas` |
| `-o ProxyCommand=…` before `-J` | `mosey: -J cannot be used with a ProxyCommand given before it` |
| a jump host list with more than one host | `mosey: ProxyJump through more than one host is not supported yet` |
| `-J` or `-o ProxyJump` with no `DESTINATION` | `mosey: -J needs a destination` (exit 2) |
| A refuses `!attach=jump` | `mosey: A's mosey is older and cannot be a jump host` |
| A refuses `!attach=jump` with code `platform` | `mosey: A cannot be a jump host on this platform yet` |
| A's hello lacks the two types | `mosey: A's mosey does not offer forwarding` |
| a RESET from A | `mosey: A cannot find HOST` and the other words of §4.3 |
| B lacks `jumped` | `mosey: B's mosey is older and cannot be reached through a jump host` |
| B's handshake gets no reply through A | `mosey: no reply from B through the jump host` (no UDP port of the client's applies: B's UDP goes through A) |
| the SSH login or the host key of A or B fails | as without a jump (`ssh.md` §4, §5), naming the host |

A and B are the names as the user typed them.

---

# Slice 2: hand-up

## 10. What hand-up is

`mosey B`, typed in a session on A that has an attached client, is the
same as `mosey -J A B` on the client [G21 (1)]. The difference is that
the client uses its connection to A that exists, so A is the same
session, not a jump session.

```
shell on A                proto on A           client               agent
 mosey B ── JSON line ──►  checks
          (MOSEY_UI)       opens handup ───► REQUEST
                                              agent forwarded to A?
                                              known_hosts for B?
                                              SSH to B through A:
                                              binds A (forwarding),
                                              then B ──────────────► sign?
                                              ◄──────────────────── signature
                                              UDP to B through A
                           ◄─── ANSWER started
 ◄── started ──────────────                   B goes on the stack
                  … B runs in the same window, on top of A …
                           ◄─── EXIT status   B ends; A comes back
 ◄── exit status ─────────
 mosey exits with B's status
```

## 11. The session socket (G20 item 5, minimal form)

G21 (6) puts the request on the session socket, so this slice builds it
first. This slice builds only what hand-up needs. The UI slice (G20)
adds the A2UI messages on the same socket and lines.

**From G20 slice B, `ui.md` §5 grows this section, and wins where they
differ.** A connection stays open for many lines. `MaxUIConns` becomes
32. `MaxUILine` becomes 131,072 bytes, and 262,144 bytes with the
pictures of `ui.md` §7. A `mosey_handup` line keeps the
bound of 8192 bytes, as `MaxHandupLine`. A well-formed line that is
refused gets `error` and the connection stays open; a framing error
still closes it. Each `error` line carries `code` and `surfaceId`
(`ui.md` §5.3): `"unsupported"` for "unsupported message",
`"too-large"` for "message too long", and `"invalid"` for "invalid
message". `surfaceId` is `""`. A `mosey_handup` on an origin's
listener is refused with `"not-allowed"` (`ui.md` §5.2). proto's
first line on each connection is the capabilities line (`ui.md` §5.4).
The command on A skips it when it is the first line. In any other place
it is not an answer (§12.1). The last
paragraph of §12.2 is replaced: step 3 there is the only hand-up limit.
The rest of this section, and the rest of §12 and §13, stay.

### 11.1 The socket

- The spawner of a terminal session makes `R/mosey/SID-HEX/ui.sock`,
  beside `attach.sock` and `agent.sock`, with the same checks
  (`server.md` §2.6). It is `SOCK_STREAM`, mode 0600.
- The shell gets `MOSEY_UI` = its path (`server.md` §2.5).
- The spawner accepts each connection and checks `SO_PEERCRED`: its own
  uid gives the origin kind **user**; uid 0 gives the kind **root**; any
  other uid is closed with no answer [G20 (6)].
- It sends the fd to proto in `UIConn` with the kind (`server.md` §3.3),
  and closes its own copy. proto parses the lines, in its sandbox. The
  spawner parses nothing on this socket.
- proto serves at most `MaxUIConns` = 4 connections at once [choice: as
  `MaxAttachConns`]. It closes more at once.
- Origin listeners for containers (G20 (6)) come with the UI slice
  (`ui.md` §14, slice D). A request on them will carry their origin
  [G21 (6)].

### 11.2 The lines

Each line is one JSON object [RFC 8259], then LF. A line is at most
`MaxUILine` = 8192 bytes [derived: as `MaxClientLine`; the largest
hand-up request that mosey writes is about 6.3 KiB, below].

The mosey client on A writes the request with Go's `json.Encoder` and
`SetEscapeHTML(false)`. Then each byte of a string value becomes at
most 2 bytes: `\"`, `\\` and `\t` are 2 bytes for 1, and `\u2028` and
`\u2029` are 6 bytes for 3. The control characters other than TAB are
not in the grammars (`bootstrap.md` §6.2). The largest request is thus
2 × (1024 + 32 + 1024 + 1024) = 6208 bytes of values [derived:
`destination`, `session`, `dir`, and one of `type` and `command`], and
less than 150 bytes of names, quotes and envelope. A test checks that
the largest valid request fits. A program that escapes more can make a
valid request too long. proto answers it with `error`.

```
{"version":"1.0","mosey_handup":{…}}
```

- `version` is A2UI's version, `"1.0"`, as in S13. The line has exactly
  one other member. Its name is the message type.
- mosey's own message types start with `mosey_`, as mosey's A2UI
  extensions do (G18, G20). A2UI's own types (`createSurface` and the
  rest) come with the UI slice.
- In this slice, proto answers any other type with
  `{"version":"1.0","error":{"message":"unsupported message"}}` and
  closes. `error` is the A2UI message that G20 (5) names.
- A line that is not valid JSON, is over `MaxUILine`, has a duplicate
  member or an unknown member inside `mosey_handup`, is answered with
  `error` and closed. The message is `"message too long"` for a line
  over `MaxUILine`, and `"invalid message"` for the others [choice].
  These texts are for a person. Nothing reads them as codes.
  JSON has no critical marking (`versioning.md` §3).
  So every member of a mosey message is critical, and a later member is
  added only with a new message type.

## 12. The request

### 12.1 On A: `mosey B`

`app.Main` on A parses `MOSEY_UI` once, as a typed value
(`internal/userenv`, AGENTS.md: only main reads the environment). The
client then tries hand-up when **all** of these are true:

- `MOSEY_UI` is set and is an absolute path.
- There is a `DESTINATION`, and it is not `localhost` (`bootstrap.md`
  §2.2).
- There is no `-list`, `-kill`, `-completion` or `-version`.

If the command has a flag or option that hand-up does not carry, the
client does not ask. It runs nested, and logs the reason at debug level
(§15). Hand-up
carries only these:

| On A | In the request | Why only these |
|---|---|---|
| `DESTINATION` | `destination` | the destination; the client resolves it with its own config [G21 (2)] |
| `-s NAME` | `session` | how B's session is chosen |
| `-new` | `new` | as above |
| `-dir DIR` | `dir` | how a new session starts |
| `-type TEXT` | `type` | as above |
| `COMMAND` | `command` | as above |

Ssh options after `--`, `-A`, `-a`, `-remote`, `-upload`, `-predict`,
`-J` and `-close-if-idle` are not carried. An option from A must not
change how the client authenticates or what it runs locally. A
`ProxyCommand` from A, for one, would run a command on the client
[derived].

The request line:

```
{"version":"1.0","mosey_handup":{"destination":"B","session":"work","dir":"src","command":"htop"}}
```

Each value has the grammar of its flag (`bootstrap.md` §2, §6.2):
`destination` as `DESTINATION`, `session` as `sname`, `new` as `true`,
`dir` as `dirtext`, `type` as `typetext`, `command` as `cmdtext`.
`session` and `new` are not both present; `type` and `command` are not
both present. proto checks all of it before it does anything.

The client on A then waits for lines from proto:

| Line from proto | What the command on A does |
|---|---|
| `{"state":"started"}` | waits |
| `{"state":"nest","reason":R}` | logs R at debug level (§15), then runs nested, as today, with no line on stderr |
| `{"state":"exit","status":N}` | exits with N |
| `{"state":"gone"}` | prints `mosey: the client that took B has gone; the session on B goes on`, exits 1 |

Each of these is the member `mosey_handup` of a line. If the socket
cannot be reached, or it closes or sends a line that is not one of
these before an answer, the command runs nested, and logs the reason
`socket` at debug level. After `started`, the same is `gone`: the
client has taken B, so a nested session would be a second one
[choice]. Ctrl+C on A ends the command.
That closes the socket, and proto withdraws the request (§12.3). A
signal while the command waits (Ctrl+C, SIGTERM, SIGHUP) ends it with
exit 0 and no line on stderr, as a client that detaches on a signal
(`bootstrap.md` §9.3) [choice: B's session, if the client took it,
goes on, as a detached session does].

### 12.2 In proto

proto reads one request on a connection. Then, in this order:

1. If no client is attached: `nest`, reason `no-client`.
2. If the attached connection did not negotiate `handup`,
   `direct-tcp` and `direct-udp`: `nest`, reason `old-client`.
3. If `MaxHandups` = 4 hand-ups are pending in the session [choice]:
   `nest`, reason `busy`.
4. Otherwise proto gives the request a random 16-byte id, opens a
   `handup` stream to the client and sends REQUEST (§13). It relays
   each ANSWER and EXIT to the command as the lines above.

A pending hand-up holds its command's connection, and `MaxUIConns` is
`MaxHandups`. So the limit of §11.1 closes a fifth connection first, and
step 3 is a second check. From G20 slice B, `MaxUIConns` is 32, and
step 3 is the only hand-up limit (`ui.md` §5.1).

### 12.3 Lifetimes

- **The command goes** (Ctrl+C, a closed socket): proto RESETs the
  stream, aborted. The client ends B's connect if it is still in
  progress. If B is already on the stack, B
  stays: it is a session of its own. Its end then goes nowhere.
- **The connection to the client goes** (detach, silence, takeover):
  the stream ends with the mux (`agent.md` §5.6). proto keeps the
  pending hand-up and its command. When a client attaches again and
  negotiates `handup`, proto opens a stream with REJOIN(id) for each
  pending hand-up. The client that holds B answers `held`, and later
  EXIT. Any other client answers `unknown`, and proto tells the command
  `gone`. The loss of the connection does not stop a connect to B that
  is in progress. A REJOIN that comes during the connect takes the
  hand-up's place: the client answers `held` when B is on the stack, or
  `unknown` if the connect fails, because §13 has no `nest` after a
  REJOIN.
  If the connection goes before proto sends the REQUEST, no client was
  asked. The next client then gets the REQUEST, not REJOIN.
- **The stream limit** (`agent.md` §5): proto cannot open the stream
  when `MaxStreams` are live, or the client RESETs it, `limit`. For a
  REQUEST, the command gets `nest`, reason `busy`. A REJOIN is not
  `gone`, because the client can hold B. proto sends it again after
  `Linger`, or when a client attaches [choice].
- **B ends while the client is away from A.** The client pops B, as
  always. It keeps the id and the exit status of each hand-up whose
  session ended, in memory, for at most `MaxHandups` hand-ups (the
  oldest goes first). It keeps them even when its write of EXIT
  succeeds: a write into a stream is not delivery, and proto sends
  REJOIN only for a hand-up whose EXIT it did not get. To a REJOIN of
  such an id it answers `held` and sends EXIT at once. It keeps the id
  after that too, for the same reason: if the connection goes again,
  proto sends REJOIN again. So the command on A still exits with B's
  status [G21 (1)].
- **A's session ends**: the command ends with the shell. B stays on the
  client's stack, and the client moves it to a jump connection (§7.5).

## 13. The `handup` channel

Channel type `handup` = `0x04`. The **server** opens it (odd ids). The
client offers it when it can keep a stack (§14): `mosey` and
`moseygui` both can. Each stream is one hand-up. A REQUEST that comes on
the connection of a session below the top of the stack gets `nest`,
reason `not-top` (§14.1).

The stream carries messages:

```
type   1 byte; bit 7 set: a receiver that does not know it skips it
len    2 bytes, u16 LE: 0..MaxHandupMessage − 3
value  len bytes
```

`MaxHandupMessage` = 8192 bytes [derived: `MaxUILine` of this slice,
which G20 slice B keeps for `mosey_handup` lines as `MaxHandupLine`]. A message over it,
or a stream that ends inside a message, is a protocol error: RESET
protocol.

| Type | Name | From | Value | Critical |
|---|---|---|---|---|
| `0x01` | REQUEST | server | id (16), then elements | yes |
| `0x02` | REJOIN | server | id (16) | yes |
| `0x03` | ANSWER | client | state (1), then for `nest` a reason (1) | yes |
| `0x04` | EXIT | client | status (1): 0..255 | yes |

An unknown critical type is a protocol error. Each side sends the first
message of its own once: the server REQUEST or REJOIN, the client one
ANSWER. The client sends EXIT once, after `started` or `held`, and then
FIN.

A protocol error ends the hand-up, and so does a RESET from the client
while the connection stays. A command that got `started` then gets
`gone`. proto closes any other command with no answer, so it nests,
reason `socket` [choice].

The values of REJOIN, ANSWER and EXIT take a tail (`versioning.md` §8):
a receiver skips the bytes after the fields that it knows. A REQUEST's
id is followed by its elements, which fill the value.

**REQUEST elements** (`versioning.md` §8): type (1), length (u16 LE),
value. Types strictly increase. Bit 7 set: optional.

| Type | Element | Value | Mandatory | Critical | Why |
|---|---|---|---|---|---|
| `0x01` | destination | as `DESTINATION`, 1..1024 | yes | yes | it selects where to connect |
| `0x02` | origin | kind (1): 0 user, 1 root; then a tail | yes | yes | the debug log shows it; a later kind (a container) must not pass as the user [G21 (6)] |
| `0x03` | session | `sname` | no | yes | it selects B's session |
| `0x04` | new | 1 byte, `1` | no | yes | as above |
| `0x05` | dir | `dirtext` | no | yes | it instructs |
| `0x06` | type | `typetext` | no | yes | it instructs |
| `0x07` | command | `cmdtext` | no | yes | it instructs |

A REQUEST with an unknown critical element, or an unknown origin kind,
is answered `nest`, reason `unsupported`.

The value of each string element (destination, session, dir, type,
command) fills the element. A later field goes in a new element.

**ANSWER states:** 0 `started`, 1 `nest`, 2 `held`, 3 `unknown`.
**Reasons:** 1 `no-agent`, 2 `unknown-host-key`, 3 `chain`,
4 `connect-failed`, 5 `unsupported`, 6 `busy`, 7 `not-top`.
proto writes a reason byte N that it does not know as the string
`"reason-N"`, with N in decimal. The command logs any reason, known or
not, at debug level (§15).

`handup.ParseMessage` and `handup.ParseRequest` are the parsers. Each has
a fuzz target. Its invariant is the hello's (`transport.md` §3.6): an
accepted message re-encodes to the same bytes, less its unknown
optional elements and its tails; a refused input changes no state.

## 14. The client: checks, the agent, the stack

*Changed 2026-12-10 (Dan): mosey asks no question of its own for a
hand-up. G21 (5) as amended.*

### 14.1 Checks, in order

When a REQUEST arrives, the client:

1. **Rate.** If this carrier has had `MaxQuietAnswers` = 3 answers other
   than `started` in the last `QuietWindow` = 1 min: `nest`, reason
   `busy`, until that minute ends [choice]. A `busy` answer from this
   step does not count. The count is kept for the session to A, so a
   connection that R3 gives to the session (§7.5) does not reset it. A
   REQUEST that passes this step counts until its answer goes, so
   REQUESTs that arrive together cannot all pass. A
   REQUEST with an unknown critical element (§13) is answered
   `unsupported` after this step.
2. **Top.** If the connection that the REQUEST came on is not the
   connection of the session at the top of the stack: `nest`, reason
   `not-top`. A session below the top cannot put a session on top of
   the one that the user types in. No document can hide the frame
   [G20 (1)], so no session that the user cannot see can change what is
   under the frame. The client checks this again at step 8: another
   B can go on top while this connect is in progress.
3. **Chain.** If that connection is itself through a jump: `nest`,
   reason `chain` (§3, §8).
4. **Agent.** If that connection does not carry the agent channel (it
   has no pinned bind, `bootstrap.md` §8): `nest`, reason `no-agent`.
   A program on A may use the user's key only if the user forwarded the
   agent to A, as with `ssh -A`. So hand-up gives A no power that A does
   not have already [G21 (5) as amended]. Without the agent, `mosey B` on
   A nests and uses A's own keys, as `ssh B` on A would.
   **A session on this machine** (`mosey localhost`, `bootstrap.md`
   §2.2) skips this step. Its shell already holds the user's own agent
   and keys, so a hand-up from it adds no power. Thus `mosey B` in a
   local shell gives the same window as the start screen
   [D: Dan, 2026-12-28]. The origin is still the user or root (§13): any
   other kind nests, `unsupported`.
5. **Config.** It resolves `destination` with its own config
   (`ssh.md` §2.1), as for `mosey -J A destination`. A is a `-J` on the
   command line, so a `ProxyJump` or `ProxyCommand` in B's config does
   not apply (`ssh.md` §3.10). If the config refuses B: `nest`, reason
   `connect-failed`. From a session on this machine, the client resolves
   `destination` as for `mosey destination` typed here. B's own config
   applies in full, a `ProxyJump` included (§3), and `localhost` is
   this machine.
6. **Host key.** It loads `known_hosts` for B. If B's host key is not
   known: `nest`, reason `unknown-host-key` [G21 (7)].
7. **Connect.** It connects to B through the connection to A that
   exists (§7), with the flags of the request, and logs in through the
   agent as §14.2 says. From a session on this machine, it connects to
   B directly, not through A, with its own agent and keys, as
   `mosey B` would. A is this machine, so a route through A adds a hop
   and no fact. B then goes on the stack with no jump host: the bar
   shows B, as for the start screen [D: Dan, 2026-12-28]. No wire format
   changes: a stack session offers `handup`, `direct-tcp` and
   `direct-udp` already (§13), and the direct connect uses none of the
   last two. On failure, a refusal by the agent included:
   `nest`, reason `connect-failed`. The client's log has the error.
8. **Push.** It answers `started`, and puts B on top of the stack.

**What A learns, and the limits.** Steps 5 and 6 answer at once. A
known B gives a connect, which takes longer. So a hostile A, or any
process on A, can send REQUESTs for a list of names and learn from the
reasons and the times which hosts are in the client's config and
`known_hosts`. This defeats `HashKnownHosts` for those names. Step 1
limits it to 3 names a minute on each carrier. It does not close it
[accepted: the alternative, a fixed delay on every answer, makes each
fallback slow]. A process on A that holds the forwarded agent can
already try logins to those names itself.

### 14.2 The login to B and the agent

The client logs in to B with its local agent, as for `mosey -J A B`
(§7.1). For a hand-up, the agent must also see that A asked for the
login. A hand-up from a session on this machine is not a forwarded
sign: the client logs in to B as `mosey B` would, and sends no bind for
A (§14.1 step 7). So, before the first sign of the login, the client opens a new
connection to its local agent and sends, in this order:

1. The pinned bind of its session to A (`bootstrap.md` §8): A's host
   key, the session id and its signature, with `is_forwarding=1`.
2. The bind of the SSH to B, which the client makes from its own key
   exchange (`ssh.md` §6.5), with `is_forwarding=0`.

Then it signs the login on that agent connection. If the client cannot
send B's bind, or the agent refuses it, the client does not sign: the
agent would see a sign after A's bind with no destination. The connect
then fails (§14.1 step 7). Both are
`session-bind@openssh.com` messages [OpenSSH `PROTOCOL.agent`]. The
agent thus sees the same chain as for `ssh -A A`, then `ssh B` on A: a
forwarded sign, through A, for a login to B. mosey already sends a bind
at the head of every agent channel (`bootstrap.md` §8, step 5). This is
the same message.

- **The agent decides.** quoin-signer, for one, applies its rules for
  forwarded signs (`forwardedThrough`), and asks the user in galley when
  its rules say so. mosey adds no question, no grant and no rule
  [G21 (5) as amended; Dan, 2026-12-10].
- **A plain `ssh-agent`** signs with no question, as for `ssh -A`.
- **The agent on B** comes from B's own agent channel, with B's bind
  (§7.1). A does not get it.
- **Which agent, which keys.** The agent connection is to the agent that
  the client forwards to A, not to B's `IdentityAgent`: a program on A
  signs through that agent. Only the agent's keys sign. A key file of the
  client is not something that A could use, so a key that the agent does
  not have gives no signer.
- **B's options.** Of the command line's ssh options only `-F` applies to
  B, as for a hop (`ssh.md` §3.10): the others were given for A.

### 14.3 The stack

One window, or one terminal client, has a stack of sessions [G21 (1)].

- The bottom is the session that the client started. A hand-up pushes
  B. When B ends, it is popped, and the session under it comes back.
- **The top** gets the keys, the size, the frame (the title bar and the
  marks, G20 (1)) and the bell. The sessions under it stay attached:
  their SSP runs, and their screens stay new. They get the same size as
  the top.
- **Each session keeps its own** grid, scrollback (`gui-and-platforms.md`
  §3.2), search, title and marks. Pop draws the next session's grid in
  full.
- **The frame** shows the measured chain: `A › B`. The client measured
  both hops [G20 (4)]. In moseygui each session draws on a layer of its
  own (`client.Layered`). The stack tells the window which layer is the
  top, and the window shows that layer's grid, title and marks. A layer
  under the top goes on taking its session's screens, so a pop shows it
  whole at once.
- **The terminal client** does the same on the local tty. On push and
  pop it draws the new top's screen in full, and sets the remote mark
  (`screen.md` §8.8) for the new top.
- **Exit.** The client exits when the stack is empty. Its status is the
  status of the session that ended last (`bootstrap.md` §10). A detach
  ends every session at once; then the status and the line are the
  bottom's, the session that the user started.
- **Detach.** Closing the window detaches every session of the stack
  (G8). The command on A then gets `gone` when the next client attaches
  (§12.3), or waits until then.
- **When B ends**, the client sends EXIT with the status that it would
  exit with for B alone (`bootstrap.md` §10), and FIN. A detach is not
  an end: B goes on, and the client sends no EXIT.
- **When A ends while B is on top**, A leaves the stack. B stays, on a
  new carrier (§7.5).

### 14.4 Ctrl+Shift+N through the chain

A new window from a window whose top is B opens through the same chain
[G21 (1)]. This changes the rule of 2026-12-02 for such a window
(`gui-and-platforms.md` §3.6).

- `internal/gui/newwindow` gets the chain of the top session: the jump
  host A, B as typed or as the request named it, and B's own ssh
  options.
- The new process gets the arguments
  `-J USER@HOST:PORT -new [-dir DIR] -- [OPTIONS] B`. HOST is A's
  host as the user typed it, so that A's `Host` blocks match as before.
  USER and PORT are the values that the client resolved for A, so that
  a `-l` or `-p` given for A, or `user@` and `:port` in its text, still
  apply: a hop's own text wins over its config (`ssh.md` §3.10).
  An IPv6 HOST is in brackets. The hop has no `ssh://`, because the
  `ssh://` form takes no brackets (`ssh.md` §3.10).
- OPTIONS are B's own ssh options, so they go after `--`. For `-J` and
  `ProxyJump` they are the first command's ssh options: `-F`, `-l`,
  `-p`, `-i` and `-o`, then `-A` or `-a`. They do not include `-J`,
  `-o ProxyJump` or `-o ProxyCommand`, which say how to reach B: the
  new `-J` says that. So `mosey -J a -l root -p 2022 b` gives
  `-J dan@a:22 -new -- -l root -p 2022 b`. After a hand-up, OPTIONS
  are only `-F FILE`, as for B's SSH (§14.1): the other options were
  given for A. `-F` applies to the hop too, as in OpenSSH (`ssh.md`
  §3.10).
- The hop must read back as the same user, host and port. OPTIONS must
  read back as the same ssh options after the `-J`, with no other jump
  host, and B must not start with `-`. If not, the key opens no window:
  B is a name that A resolves, so the rule of 2026-12-02 could reach
  another machine.
- DIR is the OSC 7 path when its host is B: no host, `localhost`, the
  name that B's server measured (`screen.md` §4.10), or B's host as
  named. A shell in a container or in a nested client gives no DIR. The
  new process does not use `MOSEY_FROM`, which names a host and no
  chain.
- **A known limit.** A hop's text cannot carry `-i FILE` or `-o`
  options. If the user reached A with them, the new window's hop uses
  A's config without them, and can fail to log in. A `Host` block for A
  in the ssh config is the way to give A an `IdentityFile` that every
  window uses. B keeps its own options (above), so the limit is only
  for A.
- The new window is a new process with its own jump connection to A
  (§5). A process cannot share the first window's connection to A.
- A window whose top is not through a jump keeps the rule of
  2026-12-02.

## 15. Fallback reasons

When hand-up does not happen, `mosey B` on A runs nested, as today
[G21 (7)]. **It prints nothing about this.** Hand-up is an optimisation,
and nesting gives the same session. The command logs the reason at
debug level, for debugging (Dan, 2026-12-10):

| Reason | Meaning |
|---|---|
| `no-client` | no client is attached to this session |
| `old-client` | the attached client cannot hand up |
| `busy` | too many hand-ups were asked for |
| `no-agent` | the client's session to A does not forward the agent; a session on this machine never gives it (§14.1 step 4) |
| `unknown-host-key` | the client does not know B's host key |
| `chain` | this session is reached through a jump host already |
| `not-top` | this session is not in front |
| `connect-failed` | the client cannot connect to B through A |
| `unsupported` | the client cannot do what was asked |
| `socket` | the session socket does not answer |
| `option` | hand-up does not carry an option of the command |
| any other, `reason-N` included | the client did not take B |

A reason is 1 to 32 bytes of `a`–`z`, `0`–`9` and `-` [choice: the
longest name above is 16 bytes, and `reason-255` is 10]. The command
logs a reason as it is, so it needs no escaping.

The client's log (`bootstrap.md` §7.4) writes debug lines only when
debug logging is on. mosey has no switch for this yet. **Open item:** a
typed log level, parsed once in `internal/userenv` (such as
`MOSEY_LOG=debug`), given to the client's log.

The lines that remain on stderr are for errors, not for the choice of
path: the line for `gone` (§12.1), and the lines of §9 for `-J`.

## 16. Decisions by Dan (2026-12-10)

1. **Chains (§8).** One jump host only. A list of jump hosts gives the
   line of §9. A hand-up from a session that is already behind a jump
   host nests, through one check (§14.1, step 3). DATAGRAM fragments are
   a possible later named feature, if chains are ever needed.
2. **Consent (§14).** mosey asks no question of its own. Hand-up
   happens only when the session to A forwards the agent, and the agent
   sees a bind for A, then one for B (§14.2). A session on this machine
   is the one exception: it hands up with no forwarded agent (§14.1
   step 4) [D: Dan, 2026-12-28]. The agent, such as
   quoin-signer, decides with its own rules. So there is no galley
   dependency, no admission in galley's settings and no grant in mosey.
3. **No lines for the choice of path (§15).** Hand-up and nesting are
   two ways to give the same session, so the user sees no message about
   which one ran. The reason goes to the debug log.

## 17. Constants

| Name | Value | Provenance |
|---|---|---|
| `handshake.ChannelDirectTCP` | `0x02` | [G21 (3)], D15 registry |
| `handshake.ChannelDirectUDP` | `0x03` | as above |
| `handshake.ChannelHandup` | `0x04` | [G21 (6)] |
| feature `jumped` | code `0x01` | `versioning.md` §4 |
| `transport.KindDatagram` | `0x0B` | `transport.md` §4.2 |
| `MaxDatagramBody` | 1200 B | [derived] §4.5 |
| `JumpedMaxPayload` | 1170 B | [derived] §7.3 |
| `datagramQueue` | 64 datagrams | [choice]: as `recvQueue`, sized for 1200-byte bodies |
| `JumpKeepalive` | 3 s | [P §2.3], D11 |
| `JumpIdle` | 5 min | [choice] §5.3 |
| `ForwardConnectTimeout` | 15 s | [choice] §6.2 |
| `ForwardTimeout` | 20 s | [derived] §6.4 |
| `MaxForwards` | 4 per session | [choice] |
| `MaxFlows` | 4 per connection | [choice] |
| `MaxUIConns` | 4; 32 from G20 slice B (`ui.md` §5.1) | [choice] |
| `MaxUILine` | 8192 B; 131,072 B from G20 slice B, in `uisock`; 262,144 B with the pictures (`ui.md` §15) | [derived] §11.2; then [derived] `ui.md` §15 |
| `MaxHandupLine` | 8192 B: a `mosey_handup` line, from G20 slice B, in `handup` | [derived] §11.2 |
| `MaxHandups` | 4 per session; also the ended hand-ups that a client keeps for REJOIN (§12.3) | [choice] |
| `MaxQuietAnswers` | 3 per `QuietWindow` per carrier | [choice] §14.1 |
| `QuietWindow` | 1 min | [choice] §14.1 |
| `MaxHandupMessage` | 8192 B | [derived] §13 |

## 18. Tests

Network behaviour runs on netsim inside `testing/synctest` (D18). SSH
end to end runs on a throwaway `sshd` (`internal/testkit/sshdtest`),
with one sshd as A and B under two names. Each test name says what is
true.

**Slice 1**

- `sshconfig`: the agreement test against `ssh -G` for every
  black-box fact of `ssh.md` §3.10, `%j` and `%C`; a fuzz target for the
  `ProxyJump` value: it either refuses, or gives hops that print in
  normal form, and the normal form reads back as the same hops.
- `bootstrap`: `-J` as a mosey flag and after `--`; two `-J` refused;
  `-o ProxyCommand=x -J a` and `-o ProxyCommand=none -J a` refused;
  `-J` with no destination refused; `-J a localhost` accepted;
  completion knows `-J`; the ClientLine fuzz target accepts
  `!attach=jump` and refuses it with `!agent`, `!cmd`, `!dir` or
  `!type`; `TestAServerThatCannotForwardRefusesAJumpLineWithPlatform`.
- `handshake`: a jump hello with no terminal is accepted by a jump
  server and refused by a terminal server; the reverse too; the hello
  fuzz target with the new types and the feature.
- `transport`: `TestADatagramFrameIsDroppedUnlessDirectUDPWasNegotiated`;
  `TestAJumpedConnectionNeverSendsAPacketOver1200Bytes`;
  `TestDatagramsDoNotWaitBehindAStream`; DATAGRAM in `FuzzReceive`: a
  body under 2 bytes, or a frame on a connection without `direct-udp`,
  is dropped and changes no state.
- `channel`: the OPEN destination and the ACCEPT address in the fuzz
  target of `ParseFrame`: a bad host, port or address resets only that
  stream and changes nothing else; a second live `direct-udp` OPEN with
  the same low 16 bits gets RESET protocol and changes nothing;
  `TestTheClientSkipsAnIdWhoseLow16BitsAreLive`.
- `ipc`: `Forward`, `ForwardConn` and `UIConn` in the ipc fuzz target:
  a refused message changes no state; an accepted one marshals to the
  same bytes. The spawner refuses a `Forward` with a bad host, an id
  that is not larger than the one before, or an fd. The forward role's
  request and status messages on fd 3 have a fuzz target with the same
  invariant.
- `server`: `TestTheForwardRoleConnectsOnlyToItsDestination`;
  `TestTheForwardRoleRefusesMulticastAndBroadcast`;
  `TestTheForwardRolesArgvHasNoDestination`;
  `TestTheSpawnerRefusesAForwardedFdOfTheWrongKind`;
  `TestProtoUsesAForwardedSocketUnderItsPolicy` (Linux, under `Kill`:
  `read`, `write` and `shutdown` on a forwarded TCP socket, `read` and
  `write` on a forwarded UDP socket, all through `os.NewFile`);
  `TestAHalfCloseFromTheClientStillDeliversTheDestinationsBytes`;
  `TestAJumpSessionHasNoPtyNoEmuAndNoShell`;
  `TestAJumpSessionEndsAfterJumpIdle`; `TestServeRole` for `forward`.
- `jump` (netsim): `TestAFlowCarriesBsHandshakeAndData`;
  `TestBRoamsWhenTheCarrierIsReplaced`;
  `TestTheFlowGoesToTheAddressThatTheSSHStreamReached`.
- `e2e` (sshd): `TestMoseyDashJReachesBThroughA`;
  `TestProxyJumpInTheConfigReachesB`;
  `TestMoseyDashJToLocalhostReachesA`;
  `TestTheAgentOnBDoesNotPassThroughA`;
  `TestAnOldBIsRefusedWithOneLine`.

**Slice 2**

- `handup` (`line.go`): a fuzz target for the line reader: a refused
  line changes no state; for an accepted line, parse(marshal(parse(x)))
  equals parse(x), and marshal gives the canonical form;
  `TestTheLargestValidRequestFitsInMaxHandupLine` (`MaxUILine` before G20 slice B).
- `handup`: fuzz targets for `ParseMessage` and `ParseRequest` (§13).
- `server`: `TestMoseyUIIsInTheShellsEnvironment`;
  `TestAnotherUsersConnectionToTheUISocketIsClosed`;
  `TestAHandupWithNoClientNests`;
  `TestAPendingHandupRejoinsAfterAReconnect`;
  `TestAnUnknownReasonReachesTheCommandAsReasonN`.
- `client` (agent): against a fake agent in `t.TempDir()`:
  `TestAHandupLoginBindsAAsForwardingThenB`;
  `TestAHandupWithoutAgentForwardingNests`;
  `TestAnAgentRefusalNestsWithConnectFailed`.
- `app`: `TestANestedFallbackPrintsNothingOnStderr`.
- `client` (netsim): `TestAHandupPushesBAndPopsBackToA`;
  `TestKeysGoOnlyToTheTop`; `TestAnUnknownHostKeyNestsWithoutAQuestion`;
  `TestOnlyTheTopSessionCanHandUp`;
  `TestRepeatedHandupsAreThrottledWithoutQuestions`;
  `TestTheCommandOnAExitsWithBsStatus`;
  `TestBEndingWhileDetachedStillGivesItsStatusToA`.
- `e2e` (sshd): `TestMoseyBInASessionOnAHandsUp`;
  `TestMoseyBNestsWhenNoClientIsAttached`.
- `newwindow`: table tests for a window through a jump, with A on a
  port that is not 22, with a user, and with `-F`.
- `moseygui` harness: a hand-up shows `A › B` in the bar and A again
  after `exit`; Ctrl+Shift+N in B opens B through A, with A on a port
  that is not 22.
