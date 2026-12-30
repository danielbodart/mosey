# The UI framework (G20)

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **ui** slice. Packages:

- `internal/ui/a2ui`: the UI model. It holds the values, the
  components, the catalog as a Go table, the checks of A2UI JSON lines,
  the surfaces, the diff and the apply, and the UI event stream (§4,
  §5, §6, §7). It imports `ui/tlv` to write and read the records.
- `internal/ui/tlv`: the primitives of the binary form on the wire:
  varints, strings, values and the element reader (§4.2). It imports
  nothing.
- `internal/ui/hop`: the hop chain of a surface and its records (§8).
  It imports `ui/tlv`.
- `internal/uisock`: the line reader, the envelope and the error line of
  the session socket. `internal/handup` and `internal/ui/a2ui` both use
  it (§5).
- `internal/gui/layout`: placement, focus and key routing in moseygui,
  in pure Go (§11, §12).
- `internal/gui/frame`: the facts of a frame, in pure Go (§13).
- `internal/gui/view`: one surface as the tree that moseygui draws, in
  pure Go (§7.3) [D: Claude, 2026-12-13, Dan's standing call:
  cmd/moseygui is a module of its own that `mise run check` does not
  test, so the part that reads a hostile surface gets tests and a fuzz
  target in the root module].
- `internal/gui/theme`: the built-in theme and the theme file, in pure
  Go (§7.2).
- The UI parts of `internal/ssp` (the shared chaff grid, §3.3),
  `internal/handshake`, `internal/transport`, `internal/testkit/netsim`
  (the gate profiles, §3.9), `internal/server`, `internal/ipc`,
  `internal/client`, `internal/app` and `cmd/moseygui`.

This document implements G20 (`docs/plans/gui-and-platforms.md` §2).
It also uses G11, G18, G19, G21, D9, D11, D15 and D26. PLAN §1 reason
4 applies to the whole UI: a remote program sends data from a fixed
catalog, never code. PLAN §2 and G20 win over this document.

Other documents give the adjacent parts:

- `ssp.md` §1.2, §9.1: the SSP channels of one connection, and the
  chaff grid that they share.
- `transport.md` §3.6, §4.2, §4.4: the channel type `ui` and the frame
  kind `UI`.
- `versioning.md` §8: the element rule that the TLV follows.
- `server.md` §2.13, §2.15, §3: the session socket, the origin
  listeners and the IPC.
- `jump.md` §11: the minimal form of the session socket, which §5 grows.
- `screen.md` §5.8: the first-screen rule of the terminal channel.
- `docs/spikes/s13-a2ui/FINDINGS.md`: the spike that this design comes
  from. Production code does not import the spike. The spike's ideas
  are written again here and in clean code.
- `docs/spikes/s14-key-echo/FINDINGS.md`: spike S14, which measured
  key-echo latency with a GUI surface (§3.9).
- `driver.md`: moseygui's driver, a socket through which a program of
  the user reads the windows and acts on them as the user does.
- `docs/plans/galley-surfaces.md`: stage two, in which galley shows its
  questions as surfaces. Stage one (this document) has no galley change.

Provenance tags:

- **[G20 (n)]**, **[G*n*]**, **[D*n*]**: a locked decision, with the
  item.
- **[A2UI]**: the A2UI v1.0 specification and schemas, read at commit
  aaf3b14 (S13 FINDINGS).
- **[S13 §x]**: a measurement or a fact in the S13 FINDINGS.
- **[S14 §x]**: a measurement or a fact in the S14 FINDINGS.
- **[RFC n]**: an RFC.
- **[M]**: our own measurement. A value marked "[M], to measure" is a
  target until its step records the result here.
- **[derived]**: calculated here from other cited values.
- **[choice]**: our choice, not tuned. It is a bound open to discussion,
  not a locked decision (§15).

---

## 1. What G20 gives, and where

The terminal is one content type in the UI. It is not the host of the
UI. A remote program can show a surface in moseygui. The surface is
data from a fixed catalog, never code. The frame around each surface
shows only facts that mosey measured.

| G20 item | What | Sections | Slice |
|---|---|---|---|
| (1) The frame is facts | the frame, its facts, frame-off | §13 | C |
| (2) Channels | the UI channel, its frame kind, the shared chaff grid | §3 | A |
| (3) Size | `MaxSurface`, never half a surface | §3.5, §4.3 | A, B |
| (4) Provenance | the hop chain, claims, the label | §8 | B (format), C (drawing) |
| (5) The socket | A2UI lines, ownership, actions | §5, §6 | B |
| (6) Origins | origin listeners | §14 | D |
| (7) The wire | the TLV under the element rule | §4.2 | B |
| (8) Placement | `mosey_group`, `Surfaces`, the modes | §11 | C |
| (9) Keys | `mosey_keys`, local actions, focus | §12 | C |
| (10) Clients | who offers `ui` | §3.4, §9 | A, B |
| (11) Stale actions | catalog documentation only | §10 | B |
| (12) Order | the latency gate | §3.9 | A, B |

Dan's review of 2026-12-11 adds three parts that are not G20 items: the
stage-one surfaces, a hosts list and a sessions list (§7.1); the theme
(§7.2); and the namespace fact of a terminal (§14.5).

The work has four slices. Each slice lands as small commits that pass
`mise run check`. Do them in this order. G21 (hand-up) and spike S14
are done, so the conditions of item (12) hold.

- **Slice A, the UI channel:** §3. No surfaces yet. The connection gets
  the channel type `ui`, the frame kind `UI`, the shared chaff grid, the
  gate profiles in netsim, and the UI's SSP endpoints. The latency gate
  (§3.9) must pass before a client offers `ui`.
- **Slice B, the UI state and the socket:** §4 to §8 (§8 for the
  format only), §9 and §10.
- **Slice C, moseygui draws:** §7.1 (the first surfaces), §7.2 (the
  theme), §8 (drawing), §11, §12 and §13.
- **Slice D, origins:** §14, with the namespace fact (§14.5).

galley's approval surface is not in these slices. It is stage two
(`docs/plans/galley-surfaces.md`): first the UI work must show that it
works, then galley becomes a client of it (Dan, 2026-12-11).

## 2. Terms

| term | meaning |
|---|---|
| **UI channel** | the UI's own SSP instance on the connection, in `UI` frames (§3) |
| **UI state** | the object that the UI channel syncs from the server to the client: the set of surfaces of one session (§4) |
| **UI event stream** | the object that the UI channel syncs from the client to the server: the user's actions (§6) |
| **surface** | one A2UI surface: an id, a flat list of components, a data model, an owner and a hop chain [A2UI] |
| **owner** | the socket connection that created a surface (§5.5) |
| **catalog** | the fixed list of component types and their properties that mosey knows (§7) |
| **group** | the value of `mosey_group`: a name that a far side gives to a surface (§11) |
| **place** | a `Surfaces` component in the local layout. It shows the surfaces of one group (§11) |
| **local layout** | the layout document on the client's machine. The user owns it (G18 layer 2) |
| **frame** | the native part around a surface or a terminal. It shows the facts of §13 |
| **hop** | one entry of a hop chain: a name, a role, and whether mosey measured it (§8) |
| **claim** | a hop that a relay adds. mosey did not measure it (§8) |
| **origin** | a set of processes that mosey trusts as one: the session or one container (§14) |
| **local surface** | a surface from the session's own listener, in a session on the client's own machine [G20 (1)] |
| **white bar** | the status line of the terminal client: the top row in reverse video (`client.statusLine`). R3's reconnect notice uses it. moseygui draws its own, with R3's notice and a refused file's error (§11) |

---

# Slice A: the UI channel

## 3. The UI channel (G20 items 2, 3, 10 and 12)

### 3.1 Separate channels

The UI is its own SSP instance, on its own channel of the connection
[G20 (2)]. It has its own pair of objects:

| direction | object | section |
|---|---|---|
| server to client | the UI state, `*a2ui.Surfaces` | §4 |
| client to server | the UI event stream, `*a2ui.Events` | §6 |

- **Each SSP instance has its own timing.** The UI's `ssp.Endpoint` has
  its own versions, RTT estimate, frame interval, retransmit timer,
  acks and heartbeats (`ssp.md` §6, §7). So the multi-fragment rule of
  SSP (`mayMint`, `ssp.md` §6.3) holds only the UI's own channel. A key
  echo on the terminal channel never waits behind a UI version.
- **Do not put the UI on the terminal's SSP channel.** Then a key echo
  waits behind a large UI version, by the rule of `ssp.md` §6.3. Spike
  S14 measured this [S14 §2, §6].
- **The terminal channel does not change.** The server sends
  `screen.Grid`, and the client sends `userinput.Stream`.
- The UI packages import nothing from the terminal side [G20 (2)]. The
  terminal is one content type in the UI: the local layout's `Terminal`
  component shows the connection's terminal channel (§7).

### 3.2 The frame kind `UI`

- The UI channel's datagrams go in frames of kind `UI` = `0x0C`
  (`transport.md` §4.2). The body is one SSP datagram, exactly as for
  TERMINAL.
- `transport.Conn` gives the UI frames to the UI's endpoint through a
  `Datagrams` of their own (`Conn.SendUI`, `Conn.RecvUI`), with the
  rules of `Send` and `Recv`. `Config.MaxPayload` is
  `Conn.MaxPayload()`, as for the terminal: 1202 bytes, or 1170 bytes
  with `jumped` (`transport.md` §4.5).
- The transport passes a UI frame to the UI's endpoint only if the
  connection negotiated `ui` (§3.4). Otherwise it drops the frame and
  counts it, as for CHANNEL (`transport.md` §4.4).
- The UI shares the connection's keys, packet counter, path and
  roaming. A rekey, a roam or a path change acts on both channels at
  once. The UI adds no keys and no socket.
- A new connection to the session (resume, D8; takeover, D26) gets a
  new UI endpoint too. Both directions start again from version 0
  (`ssp.md` §1.3). So the first UI instruction holds every surface.

### 3.3 Chaff: one grid for the connection

The connection has one chaff grid (`ssp.md` §9.1). Its SSP channels,
the terminal and the UI, share it. CHANNEL streams and DATAGRAM frames
stay outside it.

- The grid is in `internal/ssp`, because it is SSP timing: SSP decides
  when a datagram goes and how big it is (`ssp.md` §9.1). The transport
  does not change.
- Each endpoint tells the grid that it has something to send, and that
  the user gave input.
- While the connection chaffs, **each tick sends exactly one datagram,
  in this order: the terminal's, then the UI's, then a chaff frame.** A
  burst of fragments still goes whole on one tick (`ssp.md` §9.1.1).
- **Why exactly one.** If a tick could carry a key and a UI datagram
  together, then a tick with two datagrams would show that the
  terminal had a key.
- The client's mode starts on input on either channel: a key, a resize
  or an action. The server's mode starts on CHAFF frames.
- The 64-byte floor applies to every datagram on the grid, from either
  channel (`ssp.md` §9.1.1, §9.2).
- **Why one grid for the connection, not one for each channel.** The
  observer sees the connection, not the channel: the frame kind is
  encrypted. So the mechanism belongs to the connection. It scales to
  more channels with one rate and one rule. It is also the one place
  that sees the sends of every channel.
- A grid belongs to an SSP channel, not to a UI element. All the
  surfaces are in one UI state, so they share the UI's place on the
  grid.

### 3.4 The channel type `ui` (G20 item 10)

- The UI channel is the channel type `ui` = `0x05` in the hello
  (`transport.md` §3.6, D15).
- **A client offers `ui` only if it has a renderer** [G20 (10)].
  moseygui does. The plain `mosey` never does (§9).
- **UI forwarding is an opt-in for each connection** [D: Dan,
  2026-12-16, step 26]. moseygui offers `ui` only when the host's
  `MoseyForwardUI` is `allow` (`ssh.md` §3.11). The default is
  `refuse`: the hello then has no `ui`, and the host shows no window.
  `allow` is the grant, as `ForwardAgent yes` is, and it is no weaker
  than ssh with X11 forwarding. `-o MoseyForwardUI=allow` gives it for
  one connection, as `-o ForwardX11=yes` does [D: Dan, 2026-12-19]. A
  host's grant covers its origins (§14) [D: Dan, 2026-12-16, step 26
  (6)]: which container gets a socket stays the host tool's decision
  (chase, frisket).
- **mosey asks nothing** [D: Dan, 2026-12-19]. There is no `ask`, as
  `ForwardX11` has only yes and no. For a new machine, use `refuse`
  until you trust it, then `allow`. The grant is mosey's own capability
  gate. It is not a local trust decision of PLAN D16, and mosey does
  not ask galley for it. mosey never depends on galley:
  - The layers are the mosey protocol, then the terminal and GUI
    clients, then the programs that show surfaces. galley is one such
    program, and it becomes a mosey UI client (G19 as amended
    2026-12-09, `docs/plans/galley-surfaces.md`). The dependency goes
    only from galley to mosey.
  - PLAN D17: "Depend on standards, not the family tools". galley's
    wire format is not a standard, so a copy of it in mosey is a hidden
    dependency.
  - Local trust decisions, for example a hardware-key signature, still
    go through agent forwarding to quoin and the local galley. That
    path does not change.
- **Exceptions.** The sessions list's connection (`!attach=sessions`,
  §3.7, §7.1) is mosey's own, so it offers `ui` with no grant. So
  moseygui draws its surface only if it has the sessions list's shape,
  with no `mosey_keys` (§7.1). It drops any other surface. On a
  compromised host proto is the attacker's, and `refuse` means that the
  host shows no window of its own [D: Claude, 2026-12-16, Dan's standing
  call]. A
  hand-up's pushed session offers no `ui` (`jump.md` §14). A local
  session (`mosey localhost`, `bootstrap.md` §2.2) reads no ssh config
  and runs this user's programs on this machine, so it is `allow` [D:
  Claude, 2026-12-16].
- The server answers with the intersection, as for every channel type.
  A server hello that names `ui` to a client that did not offer it
  fails Dial (`transport.md` §3.6).
- The channel type is an addition inside protocol 1 (`versioning.md`
  §5). No protocol number changes.
- The hello stays within `MaxHello` = 34 bytes. A client's hello with
  six channel types and the feature `jumped` is 15 bytes [derived: the
  protocol byte 1, attach 3, channels 2 + 6, features 2 + 1].

### 3.5 Never half a surface, and one surface in one burst (G20 item 3)

- The UI's SSP syncs a whole state. Each version is the whole set of
  surfaces. The client applies an instruction whole or not at all
  (§4.4). So it never holds half a surface [G20 (3)].
- One surface fits in one SSP burst (§4.3). So a change to one surface
  reaches the client in one frame interval when the path loses nothing.

### 3.6 Bounds

- The client's UI endpoint has `Config.MaxRemoteBytes` = `MaxUIDiff`
  (§15). SSP's reassembly bounds follow from it (`ssp.md` §5).
- The server's UI endpoint takes UI event diffs within the bounds of
  `ssp.md` §10.1: `MaxKeyEvent` for one event, `MaxPendingInput` for
  the events that wait (§6).

### 3.7 A connection with no terminal

A connection with no terminal is valid [G20 (2)]. It negotiates `ui`
and not `terminal`. Each surface's frame then takes the server from the
client's own path, which ends at that server, and the rest from its hop
chain (§8). Stage one makes such a connection: a host's sessions list
comes on it (§7.1).

- **The connection** [D: Dan, 2026-12-13]. The client's line has
  `!attach=sessions` (`bootstrap.md` §6.2), an addition inside protocol
  1. The server starts a sessions session (`server.md` §2.16): proto
  with no pty, no shell and no emu. Both hellos have `ui` alone: no
  terminal, and no forwarding type, so the connection gives no
  forwarding power (`transport.md` §3.6). An older server refuses the
  unknown critical value, as it does today.
- **The owner** [D: Dan, 2026-12-13]. proto owns the sessions list. It
  builds the surface itself, as a Go value with no JSON, from the
  records that the spawner sends in `Sessions` messages (`server.md`
  §2.16, §3.3). The spawner sends a fresh message each time the list
  changes, so the list is live. Data goes one way only: the spawner
  parses nothing new from proto.
- **The UI channel alone.** The UI's SSP endpoint is the only one on
  the connection's chaff grid (§3.3). There is no first screen, so the
  client shows each UI state as it comes: the frame needs no ROOT or
  HOST, because it takes the server from the client's own path (§3.8,
  §13).
- **Its life** is a jump session's (`server.md` §2.12): it ends on the
  client's END, after `JumpIdle` with nothing authentic, or when no
  client confirmed the credential. It is never listed or resumed.
- A jump connection (`jump.md` §5) also has no terminal. It has no SSP
  and no `ui`. The two kinds are apart: a sessions session never
  forwards, and a jump session never sends a list. A click on a
  session does not use the open connection: it opens a new window,
  with its own login (§7.1) [D: Dan, 2026-12-16, option C].

### 3.8 The client

- `client.Session` makes the UI's endpoint when the connection
  negotiated `ui`. Prediction, the renderer and the white bar stay on
  the terminal's endpoint.
- The UI state goes to a `client.SurfacePainter`, if the frontend has
  one (§9). The terminal client has none, so it never offers `ui`.
- `Session.Surfaces` is that painter. The client offers `ui` only when
  it is set. It replaces slice A's test-only field `Session.OfferUI`.
  The tests of the UI channel give a painter that keeps the newest
  state and makes no presses (§3.9, §16).
- A session that a hand-up pushes (`jump.md` §14.3) has no painter of
  surfaces, so it offers no `ui`. A frontend that gives each layer its
  own painter is later work (plan step 23).
- **No surface before the screen.** On a connection with a terminal,
  the client draws no surface until the terminal's grid holds ROOT and
  HOST (`screen.md` §5.8). A surface's frame needs those facts (§13).
  The two channels have no common order, so a UI instruction can come
  first. The client applies it, and holds the surfaces until the first
  screen comes.
- The client knows that the facts came when it has drawn a screen with
  HOST. HOST is never cleared, and the client refuses a first screen
  without ROOT and HOST (`screen.md` §4.10, §5.8). ROOT is a flag, so
  only HOST can show it. Then the painter gets the newest UI state, and
  after that each new one.
- Each link has its own UI state and its own first screen. After a
  reconnect (`bootstrap.md` §9.2.2), the painter gets the new link's
  state at its first screen. That state replaces the old one.
- **Presses.** The client takes a press from `Actions()` only while the
  events that wait are under `MaxPendingInput` (§6). Until then the
  press waits in the painter's channel, as keys wait in the terminal.

### 3.9 The latency gate (G20 item 12)

Spike S14 measured key-echo latency while a surface changes
(`docs/spikes/s14-key-echo/FINDINGS.md`). With separate channels,
progress and list surfaces cost key echo nothing on the decision
profiles, with no rate limit and at 1 Mbit/s [S14 §6, §7]. A whole
16 KiB surface in one burst costs at 1 Mbit/s or less, and a list
costs at 256 kbit/s [S14 §7].

**The gate profiles.** Two netsim profiles show those costs. Each is
`train` with a constant trace (delivery opportunities evenly spaced,
netsim's trace model in `internal/testkit/netsim/trace.go`) and a
drop-tail queue of 32 KiB [D: as S14 §4.2]:

| profile | rate each way | what it shows |
|---|---|---|
| `train-1mbit` | 1 Mbit/s | the cost of a large surface |
| `train-256k` | 256 kbit/s | the cost of a list |

- The rate and the queue count the UDP payload only, as netsim's trace
  model does. S14 also counted the IPv4 and UDP headers, 28 bytes for
  each datagram [S14 §4.2]. So more gets through than in S14, and the
  queue holds more. The gap is 28 bytes for each datagram, so small
  datagrams gain more than full ones. A full datagram gains about 2%
  [derived: 28 bytes on 1,232].
- The trace has whole milliseconds. Each opportunity is at most 1 ms
  before its exact time, and the mean rate is exact. 1 Mbit/s is one
  opportunity each 12 ms. 256 kbit/s is 8 opportunities in 375 ms
  [derived: 1,500 bytes for each opportunity].
- They have the outages and roams of `train` for the same seed.

They go in `netsim.GateProfiles()`, a list of their own for the gate,
not in `netsim.Profiles()`. Reason: many tests run on every profile of
`netsim.Profiles()`, and the [M] tables of `ssp.md` §9.1.5 would change.

**The test:** `TestTheUIChannelKeepsKeyEchoLatency` in `internal/e2e`.
It is in `testing/synctest` on `netsim` (D18). It uses the real client
and server in process, as `echoTimes` in `latency_test.go` does. For
each profile, with the same seed, it types S14's keys and measures the
virtual time from each key to its echo on the client's screen. Four
runs:

1. **terminal:** the client does not offer `ui`.
2. **terminal + UI channel:** `ui` and no surfaces.
3. **terminal + UI** (from slice B): a test owner on the session socket
   makes S14's surface changes: progress, list and large [S14 §4.4].
4. **a hostile owner** (from slice B): a test owner changes most of a
   surface of `MaxSurface` bytes in each message, one message each
   10 ms.

**The test owner** (step 22 (i)) is in `gateowner_test.go` in
`internal/e2e`. It writes A2UI JSON lines on a connection that proto
serves as one of the session's own (`user`). Any line that proto
answers fails the test, so each message counts.

- Run 3 makes three surfaces on one connection, and changes each at
  S14's pace, all at the same time: progress (a string at `/p`) each
  200 ms; a list of 40 rows, all of them new, each 2 s; and a whole
  large surface each 10 s [S14 §4.4]. S14 ran each workload alone, to
  show its cost. The gate only looks for a change, so one run holds
  all three [D: Dan, 2026-12-12].
- The large and the hostile surface have a create record body of
  exactly `MaxSurface` bytes, with the hop that proto gives. Their data
  is four strings of random printable ASCII; a change sends new strings
  of the same lengths, at `/d`. The 40 rows take 4,080 bytes, near
  S14's 4,096 [M: `TestTheGateOwnersSurfacesHaveS14sSizes`].
- **Run 4 sends each 10 ms, as S14's hostile owner did** [S14 §4.4;
  D: Dan, 2026-12-12]. 10 ms is faster than SSP's 20 ms frame floor, so
  each frame that the server sends finds a new change. A faster owner
  adds nothing: in virtual time proto takes a line in no time, so an
  owner that never waits stops the `synctest` clock.

**The measure:** p50, p95 and p99 of key to echo, for each run and
profile. For runs 3 and 4 also the in-flight keys: the keys whose echo
the server made while a multi-fragment UI instruction was not acked
[S14 §4.6]. The test's program asks proto at each print that echoes
keys: `server.Session.UIStats` gives the UI endpoint's `ssp.Stats`, and
its `Fragmented` says that the newest instruction has more than one
fragment and is unacked (the hold of `ssp.md` §6.3).
For each run the gate also prints p50 and p95 of the outage keys, which
it leaves out of the measure. This is an observation only, with no
verdict: it shows a slower recovery after an outage [D: Dan,
2026-12-12].

**The gate observes. It is not a target** (Dan, 2026-12-12). It
exists to catch an unexpected change in key echo. A change that a
commit expects, and says it expects, is fine. Do not chase a number.

**The noise** (Dan, 2026-12-12). One pair of runs is too noisy to
give the noise: the difference between two seed sets is itself a
random sample, and in step 21 (d) a single pair called a change "a big
jump" in 3 runs of 8, with every difference under 1 ms. So:

1. **Measure it once, over many repeats.** Run run 1 on 20 pairs of
   seed sets. For each profile and percentile, the largest difference
   between the two sets of a pair is the noise. Record it here as [M].
   The test compares against this record; it does not measure the
   noise again on each run. Measure it again when the test's keys,
   seeds or typist change.
2. **A floor of 1 ms.** The tolerance is never less than 1 ms, the
   time grain of netsim's traces [D: Dan, 2026-12-12]. Some
   percentiles do not move between seed sets, and a noise of 0 ms
   would fail on any change.
3. **Outage keys stay out,** with S14's rule [S14 §4.6, reviews F3
   and F4; D: Dan, 2026-12-12]:
   - An outage key is a key typed from 2 s before an outage of at
     least 1 s until the end of that outage.
   - An outage is a scripted outage of a link, or a gap of at least
     1 s with no delivery opportunity in a link's Mahimahi trace. A
     trace repeats, so its gaps repeat in each cycle.
   - The test reads the time of typing only. So runs 1 and 2 on one
     seed leave out the same keys.

   Outage keys dominate p95 and p99 on `train`, the gate profiles and
   `lte-driving`, and would hide a real change. The test reports them
   in a column of their own. A key typed just before an outage waits
   for all of it. Without the 2 s, the p99 noise was 7.4 s on `train`
   and 15.6 s on `train-1mbit` [M: step 21 (d), 2026-12-12].

**Two classes of case:**

| class | cases | the gate compares |
|---|---|---|
| no change expected | runs 2 and 3 on the profiles of `netsim.Profiles()` without a capacity limit (all but `lte-driving`) | each run against run 1 |
| known cost, recorded | the gate profiles; `lte-driving`; run 4 everywhere | each run against its [M] record here, made by the first production run |

S14 saw these costs: a hostile owner added up to 72 ms at p95 on
`lte-driving`, whose trace has its own capacity [S14 §6].

**Three outcomes.** The tolerance is the noise, at least 1 ms:

1. **Within the tolerance:** pass.
2. **Close, more than the tolerance and up to 4 times it:** pass.
   The test logs the numbers. Do not work on it.
3. **A big jump, more than 4 times the tolerance:** the test fails.
   This is a human decision: stop and tell Dan, with the numbers. It
   is a point for discussion, not a bug to fix at once.

The boundary is 4 times the tolerance [D: Dan, 2026-12-12]. The gate
spots what is out of the ordinary, not what is there before a change
starts. The worst of 100 normal runs reached 1.92 times the tolerance
[M: the review of step 21 (d)]. The constant is `gateBigJumpFactor` in
`internal/e2e/gate_test.go`.

**An expected change.** A commit that means to change key echo (for
example, a pacer) says so in its message. It updates the [M] records
here in the same commit, with the reason.

**Do not** change SSP's timing to pass the gate. Do not widen the
tolerance to pass it.

**No pacer on the UI channel.** A pacer waits for real data from a real
UI that Dan uses on a train. In S14, a fixed pace failed on links slower
than its rate, and a delay-based pacer was complex and weak on LTE and
after a roam [S14 §7].

**Results, runs 1 and 2** [M: step 21 (d), 2026-12-12]. Command:
`MOSEY_MEASURE_GATE=1 go test -count=1 -run TestMeasureTheGateNoise
./internal/e2e`. It took 12 s on 24 CPUs.

- Scale: a seed set is 4 seeds of 400 keys each. Set *i* is seeds
  4*i*+1 to 4*i*+4. The noise uses sets 0 to 39 as 20 pairs. The test
  runs runs 1 and 2 on set 0, at the same scale as the noise.
- Times are in ms, p50 / p95 / p99, with the outage keys left out.
- "Run 2" is the record that the second class compares against.
  `gateRecords` in `internal/e2e/gate_test.go` holds the same values.

| profile | noise | run 1, set 0 | run 2, set 0 | outage keys, set 0 (of 1,600) | outage keys, run 1, 40 sets (of 64,000) |
|---|---|---|---|---|---|
| `lan` | 1.4 / 2.1 / 5.6 | 29.7 / 39.7 / 40.7 | 30.0 / 40.1 / 44.0 | 0 | 0 |
| `hotel-wifi` | 57.0 / 96.1 / 98.1 | 215.2 / 714.4 / 922.7 | 213.2 / 735.8 / 930.2 | 0 | 1,238 |
| `train` | 173.1 / 288.7 / 294.3 | 834.9 / 1,925.4 / 2,502.4 | 838.2 / 2,003.3 / 2,505.9 | 138 | 5,686 |
| `hsr` | 19.2 / 49.6 / 128.0 | 641.7 / 937.3 / 1,110.4 | 635.9 / 924.9 / 1,047.9 | 26 | 3,611 |
| `lte-driving` | 1.9 / 4.8 / 38.2 | 94.4 / 116.5 / 143.0 | 93.5 / 116.6 / 143.0 | 32 | 2,007 |
| `train-1mbit` | 158.3 / 287.9 / 380.8 | 926.0 / 1,963.0 / 2,376.2 | 886.9 / 1,862.8 / 2,429.1 | 138 | 5,686 |
| `train-256k` | 192.0 / 206.5 / 312.8 | 950.6 / 2,117.2 / 2,601.4 | 985.7 / 2,099.0 / 2,783.2 | 138 | 5,689 |

- A run is not exactly the same each time on the same seeds: the
  goroutines' order in the bubble changes. Over 8 invocations, run 1
  on set 0 on `lan` was 28.2 to 30.5 ms at p50 and 40.5 to 43.3 ms at
  p99. So the noise record is itself a sample, and the "close" band
  takes the rest.
- The trace gaps of `lte-driving` are outages (point 3). With them,
  its p99 noise is 38.2 ms.
- 12 runs of the test passed. 3 cases of 84 were close: `lan` twice
  (p50 by 1.7 ms, either way) and `train` once (run 2 faster at p99 by
  353 ms). The worst difference was 1.21 times the tolerance. None
  was a big jump.

**Results, runs 3 and 4** [M: step 22 (i), 2026-12-12]. The same
command, once. The noise and the run 2 records above stay as they were:
the keys, the seeds and the typist did not change. Only the run 3 and
run 4 values of that run became records. Times are in ms, p50 / p95 /
p99, on set 0, with the outage keys left out. "Run 1" is the same
invocation's, for the cost. In-flight keys are of all 1,600 keys.

| profile | run 1, set 0 | run 3, set 0 | run 4, set 0 | in-flight keys, runs 3 and 4 |
|---|---|---|---|---|
| `lan` | 29.9 / 39.7 / 41.0 | 28.3 / 39.5 / 40.7 | 19.1 / 28.2 / 34.1 | 34, 1,600 |
| `hotel-wifi` | 234.7 / 726.0 / 999.6 | 231.8 / 735.0 / 922.3 | 376.1 / 858.8 / 1,071.9 | 212, 1,065 |
| `train` | 826.0 / 1,900.3 / 2,367.4 | 836.2 / 2,017.9 / 2,578.0 | 1,139.7 / 2,274.5 / 2,758.2 | 508, 882 |
| `hsr` | 630.7 / 930.1 / 1,081.3 | 650.1 / 930.9 / 1,096.4 | 676.6 / 967.8 / 1,121.2 | 415, 1,208 |
| `lte-driving` | 94.5 / 116.7 / 141.9 | 94.6 / 116.6 / 146.9 | 94.8 / 119.2 / 169.0 | 85, 1,498 |
| `train-1mbit` | 865.2 / 1,964.6 / 2,580.6 | 956.1 / 2,038.5 / 2,511.0 | 1,138.4 / 2,133.9 / 2,540.8 | 556, 979 |
| `train-256k` | 955.5 / 2,186.1 / 2,601.7 | 1,137.2 / 2,440.3 / 3,042.5 | 1,827.8 / 3,006.4 / 3,421.1 | 646, 1,396 |

- **Run 3** costs nothing on the profiles of the first class: in 12
  runs of the test it stayed within 1.51 times the tolerance of run 1.
  On `train-256k` it costs about 180 / 250 / 440 ms, the cost of a
  list at 256 kbit/s that S14 saw [S14 §7.2]. On `train-1mbit` and
  `lte-driving` its cost is within the noise.
- **Run 4** costs on every profile but `lan`: from +0.3 / +2.5 / +27 ms
  on `lte-driving` to +870 / +820 / +820 ms on `train-256k`. On `lan`
  key echo is faster with a hostile owner, by about 11 / 11 / 7 ms.
  The cause is not studied; it is a point for Dan.
- Almost every key of run 4 on `lan` is in flight: a new change always
  waits there. On the slower profiles fewer are, because outages and
  queues hold the keys too.
- The gate now takes about 18 s on 24 CPUs, against under 1 s for runs
  1 and 2. Most of it is run 4: proto checks 100 lines of 16 KiB each
  virtual second.
- 12 runs of the test passed. 19 cases of 252 were close. The worst was
  1.61 times the tolerance (`train`, run 2 faster at p99 by 472 ms).
  None was a big jump.

---

# Slice B: the UI state and the socket

## 4. The UI state (G20 items 3 and 7)

### 4.1 The model

The UI state is the set of surfaces of one session. S13 built the
same model (`synced.Panels`, S13 §6). It is written again here.

A surface has:

| part | what | who writes it |
|---|---|---|
| id | the A2UI `surfaceId`: 1..`MaxID` bytes of valid UTF-8 with no control character (no C0, no DEL, no C1), the id grammar of every A2UI id (below) [D: Dan, 2026-12-30, B36]. It is unique only in its owner's connection, and only proto holds it (§5.5) | the owner |
| catalog | the default catalog id: mosey's, the basic catalog's, or none (§7). Only proto and the local layout hold it. The wire does not carry it | the owner |
| group | `mosey_group`, or none (§11) | the owner |
| label | `mosey_label`, or none (§8) | the owner |
| keys | `mosey_keys`, or none (§12) | the owner |
| frame | `mosey_frame` = `"off"`, or none (§13) | the owner |
| send data model | A2UI's `sendDataModel` flag (§5.4) | the owner |
| components | a map of component id to component, with one `root` [A2UI] | the owner |
| data model | one JSON object [A2UI], in a canonical form: object members sorted and unique (S13 `a2ui/value.go`) | the owner |
| hops | the hop chain (§8) | proto, never the owner |
| writes | the write counts: for each path, the number of the owner's last counted write there (below) | proto, never the owner |
| seq | the order of creation in the session: a counter that only goes up. It is the surface's key in the UI state, the TLV and the action event | proto |

**The id grammar** [D: Dan, 2026-12-30, B36]. A2UI gives each id the type string,
with no pattern [A2UI `common_types.json` `ComponentId`,
`agent_to_renderer.json` `surfaceId`]. So every A2UI id in mosey is 1
to `MaxID` bytes of valid UTF-8 with no control character: no C0, no
DEL and no C1. These ids are a surface id, a component id, a child, a
template's `componentId` and an event's `name`. The bound and the
controls are mosey's: an id is a key, never text to draw. Every place
that puts an id into text for a person escapes it (`a2ui.LogID`):

- An id of ASCII letters, digits and `_ - . : / # @ +` shows as it is.
  Any other id shows in Go's quoted form, with each byte outside
  printable ASCII escaped. So an id cannot add a line or a field to a
  log, and a bidi or a zero-width character cannot turn the text.
- These places use it: moseygui's UI and key logs (`source=`,
  `action=`, `layout press id=`), which also go to the driver's event
  stream; the errors of the JSON check and of the wire, which reach
  the error line and the white bar; the driver's errors; and the
  action event's log form.
- JSON (the owner's lines, the driver tree) escapes an id as JSON
  does. No id reaches a D-Bus path, an AT-SPI path, a file name or
  Markdown: AT-SPI paths and the frame use numbers.

The owner and the `surfaceId` are not in the UI state. Only proto
knows them (§5.5). So the ids of two owners never collide, and an origin
cannot take an id that the session's own tools use.

**The write counts** [D: Dan, 2026-12-23]. A2UI's `updateDataModel`
replaces the value at its path, also where the user typed [A2UI]. The
client gets states, not messages (§4.4). A write of the value that is
there already changes no data, so the state alone does not show it. The
write counts show each write that can replace the user's text, so that
the renderer can follow A2UI (§7):

- A **field path** is the path that the `value` of an input binds, as
  the renderer resolves it from the root (§7). The inputs are `TextField`,
  `CheckBox`, `Slider`, `ChoicePicker`, `DateTimeInput`, `ColorPicker` and `FileChooser` (§3.3 of `docs/plans/base-catalog-and-themes.md`). In a template, a relative
  path is under the row, and the field path holds the field of each row
  of the list, also of a row that comes later. A literal `value`, and
  one that binds `/`, give no field path.
- proto counts an `updateDataModel` only when its path is a field path,
  or a parent of one, for some row [D: Claude, 2026-12-23: a write that
  reaches no field cannot replace the user's text]. So a status area
  that the owner writes often takes no count.
- proto counts one write when an `updateComponents` takes a field path
  away: the field goes, or its `value` binds another path. The write is
  at the longest common parent of the paths that went. For a template
  field, that is the path up to its list [D: Claude, 2026-12-23]. A
  write at a path with no field is not counted, so the user's text
  must drop when its field goes. If the field comes back, it shows the
  owner's value.
- A field path whose fields were all `obscured` also goes when a field
  of another variant shows it now. Else the text that the user typed as
  a secret would show in clear, and its events would not be marked
  (§5.6). So the text drops, and the renderer zeroes it [D: Claude,
  2026-12-26].
- A field path that had a `longText` field also goes when it has none
  now. The user's text there can be longer than `MaxString`, and only a
  `longText` field takes that (§7) [D: Claude, 2026-12-27].
- proto numbers the counted writes of each surface from 1. The path of
  each counted write keeps its number. So the number at a path goes up
  with each counted write there.
- The counts are per surface [D: Claude, 2026-12-23: a path names a
  place in one surface's data model]. A new surface has none.
- A write at a path replaces the counts at that path and below it [D:
  Claude, 2026-12-23]. The new number is larger, so it covers them.
- A delete (a null at the path) is a write like any other. Its count
  stays after the path is gone [D: Claude, 2026-12-23: an edit at the
  path must still drop].
- A surface has at most `MaxWrites` counts (§15). Past it, the oldest
  count other than the count at `/` goes, and the count at `/` takes its
  number if that is larger [D: Claude, 2026-12-23]. The renderer can then
  drop an edit that no write replaced, but it never keeps one that a
  write replaced.
- A path longer than `MaxPath` counts at its deepest parent that fits.
  No message has one: a message's path is within `MaxPath`.
- The counts are the last field of the create record. `MaxSurface`
  does not bound them, and `MaxWrites` does [D: Claude, 2026-12-23]. The
  counts are proto's, so the room of an owner does not change with its
  writes. A surface of `MaxSurface` with its counts still goes in one
  burst (§4.3).
- The local layout file has no owner, so its surface has no counts.

### 4.2 The TLV (G20 item 7)

The wire form is S13's TLV, under the element rule of `versioning.md`
§8 [G20 (7)]. The UI diff is a list of records:

```
uidiff  = count uvarint (0..MaxUIRecords) record*
record  = kind u8, len uvarint, body
```

Bit 7 of the kind marks a record that a receiver may ignore.
`MaxUIRecords` = 19 × `MaxSurfaces` = 1,216 [derived: each surface in
`to` gives one create, or one update, at most 16 data records and one
writes record (§4.4); each surface in `from` that went gives one
delete; so at most 18 × 64 + 64 records].

| kind | record | body | Critical |
|---|---|---|---|
| `0x01` | create | surface fields, then a tail (below) | yes |
| `0x02` | update | seq, components (records), then a tail | yes |
| `0x03` | data | seq, path, value, then a tail | yes |
| `0x04` | delete | seq, then a tail | yes |
| `0x05` | writes | seq, writes (below), then a tail. It replaces all the write counts of the surface | yes |
| `0x06`–`0x7F` | unknown: an error | | yes |
| `0x80`–`0xFF` | unknown: skipped | | no |

Each is critical: it changes what the surface shows or what its actions
do. A record for a surface that the receiver holds as unreadable
(below) is skipped.

There is no record that removes a component. When components went,
the encoder sends create for that surface (§4.4).

**create** (a whole surface, also when the seq exists: then it
replaces that surface):

| field | form | Critical |
|---|---|---|
| seq | uvarint | yes |
| catalog | uvarint: 1 is mosey's catalog v1 | yes |
| hops | records (§8) | yes |
| flags | u8: bit 0 send data model, bit 1 frame off. An open set; the other bits read as 0 | no: a bit that is dropped shows a frame, or sends the owner less |
| group | str, 0 bytes for none | no: a surface with no group goes to the default place |
| label | str, 0 bytes for none | no: it describes |
| keys | records: key str, action (as a Button's `action`) | no: without them, the surface's buttons still work |
| data model | value (an object) | yes |
| components | records (below) | yes |
| writes | records: path str, number uvarint, then a tail (§4.1) | yes: without them, an owner's write of the same value does not reach the field (§7) |
| tail | | |

`str` is a uvarint length, then that many bytes of valid UTF-8. Each
bound of §15 is checked before the bytes are read.

**A component** is a record of the components list. It carries a
critical length [G20 (7)]:

```
component = varint(c) critical optional
critical  = id str, type uvarint, cprop*      ; c bytes
optional  = oprop*                            ; to the end of the record
prop      = index uvarint, len uvarint, value ; len bounded by the bytes left
```

A component has no tail. Its optional props fill the rest of its
record, and it is open because a reader skips a prop whose index it
does not know.

- **Why a critical length.** A later release can add a critical
  property to a component that exists, for example a `confirm` on a
  `Button` that changes what a press does. An older renderer that
  dropped it would act on a press in a way the owner did not ask for.
- Each property carries its own length. So a renderer skips an optional
  property that it does not know [G20 (7)]. The catalog (§7) says
  which properties are critical. The indexes are strictly increasing
  in each section.
- An unknown property index in the critical section refuses the
  component. An unknown type refuses the component.
- A refused component refuses its surface's record (`versioning.md`
  §8.2 rule 6: a record of a list). The client then holds the surface
  as **unreadable**: its seq, the hops before the first hop that it
  could not read (§8), and its group, with no components. It draws its frame and the text "This surface needs a
  newer moseygui" [choice]. A later create of that seq replaces it. A
  delete removes it. Other records for it are skipped.
- An update whose component is refused makes its surface unreadable
  in the same way. The seq, the hops and the group are those that the
  client holds.
- A catalog other than 1 also makes the surface unreadable: it is an
  open set in a critical field (`versioning.md` §8.2 rule 5). The
  client checks only the framing and the bounds of its components. It
  refuses no component type, not even the codes 6 and 7. A type code
  has a meaning only in its own catalog, and an unreadable surface
  draws nothing (Dan, 2026-12-12).
- Under catalog 1, the client still frames and reads the other
  components of a refused record. So a malformed component, or a
  `Terminal` or a `Surfaces` (§4.4), refuses the diff also in an
  unreadable surface.
- A value has no tail. The value tags are closed (below).

**The value of a prop** follows the kind of its property (§7). It fills
the prop's `len` exactly:

| kind | value |
|---|---|
| a string, a number, a boolean (`text`, `weight`) | u8 form, then: 0 a literal, a value of the property's type; 1 a binding, a path str of at most `MaxPath` bytes, an RFC 6901 pointer, absolute or relative to a template's row; 2 a call (below) |
| an enum (`justify`, `variant`, `frame`) | uvarint: the place of the value in the catalog's list, from 0 |
| a child (`child`) | str: a component id |
| children (`children`) | u8 form, then: 0 ids, a count of at most `MaxComponents`, then each id as a str; 1 a template, its component id as a str, then its path as a str |
| an action (`action`, and each of `keys`) | the event form: the name as a str, then the context: a count of at most `MaxItems`, then for each entry its key as a str and a value in the form of a string's prop above, then, only in a key's record, for an event with a `userMessage` the byte 1 and the userMessage in the form of a string's prop above. A key's record has a tail, so an older client skips it. In a component, the action ends after its context, and the userMessage is a record of its own (the row of the userMessage below) [D: Dan, 2026-12-30, B36]. The functionCall form: a name of 0 bytes, which no event has, then a call (below) |
| a group (`group`) | str: a group, or 0 bytes for the default place |
| a literal number or boolean (`KLitNumber`, `KLitBool`) | a value of the property's type, with no form byte: it takes no binding |
| a string list (`KStringList`) | as a string's prop above. The literal is an array of strings, at most `MaxItems` |
| options (`KOptions`) | a count of at most `MaxOptions`, then a record for each option: its label in the form of a string's prop above, its value as a str, then a tail |
| tabs (`KTabs`) | a count of 1 to `MaxTabs`, then a record for each tab: its title in the form of a string's prop above, its child's component id as a str, then a tail |
| checks (`KChecks`, A2UI's `@checks`) | a count of at most `MaxChecks`, then a record for each check: its condition in the form of a string's prop above, a binding or a call only, its message as a str (0 bytes for none), then a tail |
| a picture (`KImage`, an `Image`'s `url`) | u8 type, its place from 0 in (`image/png`, `image/jpeg`), then the bytes, at most `MaxImageBytes`. They hold the rules of §7: a type that the receiver does not know refuses the component; bytes whose header is not of their type, or over a bound, are malformed |
| the userMessage of a component's action (the index `UserMessageIndex` = 65 on every component, after every prop; no prop has it) | the userMessage in the form of a string's prop above, which fills the record. The component must have an action in its event form; else it is malformed. It is an optional record and not a part of the critical `action`, so an older client skips it and keeps the action: the press then goes without the userMessage [D: Dan, 2026-12-30, B36] |
| accessibility (`KAccess`, A2UI's `@accessibility`, the index `AccessIndex` = 64 on every component) | the members that it has, in index order, each an index uvarint, then its value with a uvarint length in front: 1 `label` and 2 `description` in the form of a string's prop above, 3 `live` its place in (`off`, `polite`, `assertive`) as a uvarint, 4 `hidden` in the form of a boolean's prop. A member index or a `live` place that the receiver does not know is skipped: it only describes [D: Dan, 2026-12-30, B36] |
| an icon (`KIcon`, an `Icon`'s `name`) | u8 form, then: 0 a name, its place in `a2ui.IconNames` from 0 as a uvarint; 1 a binding to a name, a path str as for a string's prop; 2 an `svgPath`, in the form of a string's prop above. A literal `svgPath` holds the rules of §7 |

- `Button`, `TextField`, `CheckBox`, `Slider`, `ChoicePicker` and
  `DateTimeInput` take checks (`KChecks`). `Slider` takes literal numbers (`KLitNumber`).
  `ChoicePicker` takes a literal boolean (`KLitBool`), a string list
  (`KStringList`) and options (`KOptions`). `DateTimeInput` takes two
  literal booleans (`KLitBool`). `Tabs` takes tabs (`KTabs`).
- A literal string that the catalog marks a date (`DateTimeInput`'s
  `min` and `max`) is a date, a time or a date-time that §7 accepts. On
  the wire, another string is malformed.
- A literal string that the catalog marks a directory (`FileChooser`'s
  `directory`) is a directory's path, and each value of options that
  the catalog marks paths (`FileChooser`'s `entries`), and each string
  of such a literal list (its `value`), is a path (§7). On the wire,
  another string is malformed.
- A literal string that the catalog marks a colour (`ColorPicker`'s
  `value`) is `#` and six hex digits, in either case [CSS Color 4
  §5.2]. On the wire, another string is malformed.
- A literal number that the catalog marks whole (`Slider`'s `steps`) is
  a whole number of at least 1 [A2UI: `"type": "integer", "minimum":
  1`]. On the wire, another number is malformed.
  The child of each tab is a child of its component in the strict tree
  (§5.3 step 3).
- **A call** is the function's code as a uvarint, a count of at most
  `MaxCallArgs`, then each argument: its parameter's index as a
  uvarint, then its value in the form of a string's prop above, or for
  a list (`and`, `or`) a count of at most `MaxCallArgs` and the values.
  The arguments are strictly increasing by index. The function table
  is beside the catalog (§7).
- **The forms.** The forms of children and of a context entry are
  closed: a form that is not in this table is malformed. The form of a
  property's dynamic value is open. A form, a function code or a
  parameter index that the receiver does not know refuses the
  component, so the surface is unreadable (below), and a later release
  fails soft [D: B8 and §3.4 in `docs/plans/base-catalog-and-themes.md`].
  A call that breaks the rules of a call (§7) is malformed. A context
  entry takes a call in the same form, held to the rules as any value
  (B24). A function or a parameter that the receiver does not know
  refuses the component, as in a prop.
- The form of an icon is open too. A form, or a name's place past the
  list, that the receiver does not know refuses the component: `name` is
  critical. A literal `svgPath` that is not path data within its bounds
  is malformed.
- An enum is optional in catalog v1. A place that the receiver does not
  know reads as the default, so the receiver drops the prop
  (`versioning.md` §8.2 rule 5).
- A context entry holds the rules of the JSON checks (§7): a literal is
  not null, an object literal has no member whose name is `@` or starts
  with one `@`, and the literal as a member of an object is within
  `MaxDepth`. So the wire takes no action that a socket line could not
  give.
- **keys** is an optional field. A key that is not in the key grammar
  of §12 drops its binding alone [D: a later release may add a key
  name; `versioning.md` §8.2 rule 5]. So does a key whose action, or a
  call in its context, names a function or a parameter that the
  receiver does not know. Each key record has a tail.
- **One form for each model.** The component ids of a create or an
  update are strictly increasing. So are the keys of `keys` and of a
  context. An update has at least one component. The path of a data
  record is in the form that the encoder writes: the whole data model is
  `/`, never the empty string. A data record at `/` holds an object, or
  a null for the empty object. The writes of a create or a writes
  record are at most `MaxWrites`. Each path has the form of a data
  record's path, and the paths are strictly increasing as bytes. Each
  number is at least 1. Anything else is malformed.

**Values** keep S13's tags: 0 null, 1 false, 2 true, 3 zigzag int,
4 f64 little-endian, 5 str, 6 array (count, then values), 7 object
(count, then key str and value each, keys sorted and unique). An
integer within ±2^53 is an int, never a float. NaN and infinity are
refused. Every varint is minimal. A string has no C0 control other than
TAB and LF [choice: they draw nothing, and the rule bounds the JSON
form, §15]. The value tags are closed: an unknown tag is malformed.
At most `MaxDepth` arrays and objects nest one inside another in a
value. A scalar adds no level. This is S13's count. The JSON checks of
§5.3 count the same way. The bounds of a value
(`MaxString`, `MaxLongText`, `MaxItems`, `MaxDepth`) are constants of `ui/tlv`,
because it reads the values from the wire and imports nothing.

**Long values.** A string is at most `MaxString` bytes, but the value
of a `longText` field (§7) is at most `MaxLongText` bytes [D: Dan,
2026-12-27]. A value does not say where it is bound. So the reader
takes a string of up to `MaxLongText` bytes in a data model (in a create
record and in a data record), and nowhere else. A key stays within
`MaxString`. Then the surface holds each string that is longer than
`MaxString` to the path of a `longText` field (§7). A string that breaks
this rule is malformed: it refuses the diff.

**Two kinds of refusal** (`versioning.md` §8.2 rules 5 and 6). `ui/tlv`
gives each error one of two marks. *Malformed* is input that no release
can send: a broken bound, a varint that is not minimal, a closed value
out of its range. It refuses the whole diff. *Unknown* is a critical
field or a value of a critical field that a later release can send: a
longer critical length or an unknown hop role. It refuses only the
record of the surface, which the client then holds as unreadable.
A null may be anywhere in a value; `updateDataModel` reads a null at
its path as a delete [A2UI].

**Canonical.** The encoder writes every field of this document and no
tail. What a decoder accepted re-encodes, without tails, unknown
optional properties, unknown flag bits, unknown enum places, unnamed
keys, hop signatures, ignorable records and unreadable records, to
bytes that parse back to the same model (`versioning.md` §7 item 4). Only for an input with no
unknown part must the re-encoding be the same bytes. So an older client
does not refuse a newer server's diff.

The component ids go as strings. Short numbers for them (G18) are
left for later. They save about a third of a small
update [S13 §9 question 1]. Add them only when a measurement shows a
need.

### 4.3 The size of one surface (G20 item 3)

`MaxSurface` = 16,384 bytes: the most that one surface's create record
body may be, without its write counts (§4.1) and without the bytes of
its pictures [G20 (3)]. Proto refuses a
message that would make a surface's create record longer (§5.3). The
write counts add at most 1,621 bytes (§15). The pictures of its
`Image`s add at most `MaxSurfaceImageBytes` = 65,536 bytes (§7, §15).
The whole create record,
with its kind and length, is then at most 18,009 bytes without
pictures, and 83,545 bytes with them [derived].

- **Pictures.** `Size()` leaves out the bytes of each picture, and only
  them: the type and the lengths in front still count. `ImageSize()`
  is the bytes of the pictures, and `MaxSurfaceImageBytes` bounds it
  [D: Dan, 2026-12-26, B2 and §3.5 of
  `docs/plans/base-catalog-and-themes.md`]. So a surface with pictures
  can take more than one burst. The UI channel is not the terminal's
  channel (G20 (i)), and the diff still applies whole, so the client
  never shows half a surface. Only the aim of one burst is relaxed, and
  only for a surface with pictures.

- **Why this value.** One surface fits in one SSP burst. One burst
  holds `Burst` × `Chunk` − `InstructionHeaderMax` = 18,235 bytes with
  `jumped` [derived: `ssp.md` §11, 16 × 1,141 − 21]. A UI diff that
  creates one surface at the limit is at most 18,010 bytes: the count,
  then the create record with its write counts [derived]. DEFLATE never makes an instruction body
  longer than its diff (`ssp.md` §4.1). So a change to one surface goes
  in one frame interval (§3.5).
- **The measure.** `TestASurfaceAtTheLimitGoesInOneBurst` in
  `internal/ui/a2ui` (an external test package, which may import `ssp`
  and `netsim`), on every netsim profile in `synctest`. A server UI
  endpoint holds a surface of exactly `MaxSurface` bytes of data that
  DEFLATE compresses as little as a value allows: random float64s, then
  a string of random printable ASCII. Since 2026-12-23 it also holds
  `MaxWrites` write counts in their longest form: paths of random text
  and the largest numbers. No value is data that DEFLATE
  cannot compress at all: each float has a tag byte, and a string is
  text. The test checks that the instruction has at most `Burst` fragments with
  the `jumped` chunk, and that the client holds the surface one frame
  interval plus one path delay after the change, on `LAN`. It also
  finds the largest surface that still fits, by halving, and logs it.
  Record that value here as [M].

Result [M: step 22 (d), 2026-12-12, `go test -run
TestASurfaceAtTheLimitGoesInOneBurst -v ./internal/ui/a2ui`]:

- A surface of `MaxSurface` went in 14 fragments on every profile of
  `netsim.Profiles()`. DEFLATE saved about 5% of the random floats.
- With the longest write counts it went in 16 fragments, one burst, on
  every profile [M: 2026-12-23, the same test].
- On `LAN` the client held it 8.25 ms after the change: the server's
  collection of 8 ms and the path delay of 0.25 ms (`ssp.md` §11).
  That is within one frame interval (20 ms) and one path delay.
- The largest surface that still goes in one burst, with this data, has
  a create record body of 19,159 bytes.
- With data that does not compress at all, the largest is 18,230 bytes
  [derived: one burst of 18,235 bytes (above), less 5 bytes of count,
  kind and length]. The header is `InstructionHeaderMax`, since the
  versions grow in a session. So `MaxSurface` leaves at least 1,846
  bytes free [derived]. The longest write counts, 1,621 bytes, take
  them (§15).

A surface with pictures [M: 2026-12-28, `go test -run
TestASurfaceWithPicturesArrivesWhole -v ./internal/ui/a2ui`, with the
moving start of each SSP transmission, `ssp.md` §5]: four
pictures of 16,384 bytes of random data each, which DEFLATE cannot make
smaller, and a `Column`:

| profile | fragments | the client held it after the change |
|---|---|---|
| `lan` | 58 | 68 ms |
| `hotel-wifi` | 58 | 603 ms |
| `train` | 58 | 1.43 s |
| `hsr` | 58 | 410 ms |
| `lte-driving` | 58 | 101 ms |
| `train-1mbit` | 58 | 2.03 s |
| `train-256k` | 58 | 6.12 s |

On `train-256k`, by the count of pictures: one, 15 fragments, 0.57 s;
two, 29 fragments, 1.49 s; three, 44 fragments, 5.10 s; four, 6.12 s.
Over 10 seeds, four pictures took 6.06 s to 7.75 s, median 6.11 s
[M, `docs/spikes/s14-picture-cliff/FINDINGS.md` §12].
`docs/plans/base-catalog-and-themes.md` §3.5 expected about 2 s for
64 KiB at 256 kbit/s.

Why it is slower than the link's rate. SSP sends 16 fragments each frame
interval, 2.3 to 29 times the rate of `train-256k` [derived, FINDINGS
§4.1]. The profile's drop-tail queue of 32 KiB (§3.9) keeps the head of
each burst and drops the tail. The receiver keeps the partial
instruction, and each retransmission sends all of it again. The boundary
is 29 fragments, not 3 pictures: up to 29 fragments fit the queue in one
transmission, so two pictures go in one [M, FINDINGS §5]. Before
2026-12-28, each retransmission started at fragment 0, so it put the
same fragments at the head of each burst, and the queue dropped the same
missing ones again. Three and four pictures then took 6.6 s to 3 min
35 s and 31 s to 4 min 44 s over 10 seeds, and never arrived on a
lossless link (FINDINGS §4). Now each transmission starts at a new
fragment (`ssp.md` §5). SSP still has no pacer until there is real train
data (S14). The same queue carries the terminal's datagrams, so the
terminal's key echo is about 1 s later while the pictures cross
(FINDINGS §3, §12).

A program pages large data, as a native list view does [G20 (3)]. It
sends the rows that show, and it changes them when the user scrolls.
The catalog's documentation says so (§10).

### 4.4 The diff and the apply

- **Diff** from `from` to `to`: in the order of seq, for each surface
  that changed. A new surface gives create. A surface that went gives
  delete. A surface whose components went gives create. Another changed
  surface gives update for changed or new components, data at the
  deepest changed path (null deletes), and writes when the write counts
  changed. It gives at most 16 data records
  for one surface. When it needs more, it sends one data record with
  the whole data model at path `/` in their place [S13
  `a2ui/surface.go`]. If the records of one surface together would be
  longer than its create record, it sends create in their place. So a
  surface change is never longer than its create record, and a diff
  has at most `MaxUIRecords` records [derived].
  - A change that a data record cannot say goes as the whole value at
    the path above it. A null deletes, so a value that became null is
    set with its parent. No pointer reaches a member whose key is the
    empty string, so its change too is set with its parent. A data
    record's path is at most `MaxPath` bytes, and a key may be longer
    (`MaxString`). So a change whose path would be longer is set with
    the deepest parent whose path fits. `/` always fits. A change to
    the hops, the flags, the group, the label or the keys gives create.
  - Nothing changed gives the empty diff, with no count.
  - Only the server diffs. `Surfaces.With` puts a surface into the
    server's UI state only if the client would take it: its create
    record reads back as the same surface, with no part skipped; it is
    at most `MaxSurface` bytes; and the state holds at most
    `MaxSurfaces` surfaces. So the server
    never sends a diff that ends the session.
- **Apply on the client** is hostile input. It checks every record in
  full on copies, then commits all of them, or none (S13 §6):
  - each record against the bounds of §15 and the catalog of §7;
  - an update, a data record, a writes record or a delete for a seq
    that the state does not hold refuses the diff;
  - the component tree of each surface that results is a strict tree
    (§5.3 step 3), and its data model is an object within the bounds,
    with a string over `MaxString` only at a `longText` field's path
    (§7);
  - the component codes 6 (`Terminal`) and 7 (`Surfaces`) are refused
    in every catalog 1 surface from the wire. They are only for the
    local layout (§7). A diff that holds one is refused, and the session
    ends (`screen.md` §5.9). In a surface of another catalog, the codes
    6 and 7 refuse nothing (§4.2). So no document from the far side can shape,
    hide or hold a frame, or show the terminal [G20 (1)];
  - a create with a hop chain that does not start with a measured hop
    is refused (§8);
  - the result: Apply encodes the create record of each changed
    surface on its copy. It refuses the diff if a body is longer than
    `MaxSurface`, or if the UI state would hold more than
    `MaxSurfaces` surfaces. So update and data records cannot grow a
    surface, or the client's memory, past the bounds over many
    versions.
- **Copy on write.** A surface is not changed in place. A change makes
  a new surface value. Clone copies the map of pointers.

## 5. The session socket (G20 item 5)

`jump.md` §11 built the minimal form for hand-up. This section grows
it. From slice B, where the two differ, this section wins.

### 5.1 Connections

- The socket is the same: `R/mosey/SID-HEX/ui.sock`, named in
  `MOSEY_UI`, made by the spawner, two-way, `SOCK_STREAM`
  (`server.md` §2.13).
- A connection now stays open for many lines, in both directions.
  proto reads lines in a loop. One writer goroutine for each connection
  writes the lines out, so lines never mix. Hand-up's answers go
  through the same writer.
- proto serves at most `MaxUIConns` = 32 connections at once [choice:
  more than a person answers at once; in stage two each galley
  question is a connection of its own (G19,
  `docs/plans/galley-surfaces.md`)]. It closes more with no answer.
  The value is a bound open to discussion, not a hard limit (§15).
  `MaxHandups` = 4 stays, and §12.2 step 3 of `jump.md` is now the only
  hand-up limit.
- A connection's origin comes from its listener (§14). On the
  session's own listener it is `user` or `root` (`jump.md` §11.1).
- **Shares.** An origin is less trusted than the session. So it must
  not use up the session's limits. Each origin's listener has at most
  `MaxOriginConns` = 4 connections and `MaxOriginSurfaces` = 16
  surfaces. All origins together have at most half of `MaxUIConns` and
  of `MaxSurfaces` [choice]. So the session's own listener always has
  16 connections and 32 surfaces, for the session's own tools and
  hand-up.
  Surface ids cannot collide across owners (§4.1).

### 5.2 The lines in

Each line is one JSON object, then LF [RFC 8259]. A line is at most
`MaxUILine` = 262,144 bytes (§15). The value follows from the size of a
surface (`MaxSurface`, §4.3) and the bounds of its pictures (§7). If
they change, `MaxUILine` changes with them. It is a bound open to discussion, not a
hard limit (§15). The envelope is the one of
`jump.md` §11.2: `version` is `"1.0"`, and exactly one other member,
whose name is the type.

| type | from | what proto does |
|---|---|---|
| `createSurface` | the owner | §5.3. The connection becomes the surface's owner |
| `updateComponents` | the owner | §5.3 |
| `updateDataModel` | the owner | §5.3 |
| `deleteSurface` | the owner | the surface goes |
| `mosey_handup` | the session's own listener only | `jump.md` §12. The line keeps its own bound, `MaxHandupLine` = 8192 bytes. On an origin's listener it is refused with `error`, code `"not-allowed"` |
| `mosey_origin` | the session's own listener only | §14 (slice D) |
| `callAgentFunction`, `callRendererFunction` | | refused with `error`, "unsupported message", until a real panel needs them [G20 (5)] |
| any other | | refused with `error`, "unsupported message" |

- **A hand-up from an origin.** The REQUEST origin element of
  `jump.md` §13 knows only `user` and `root`, and a container must not
  pass as the user [G21 (6)]. So proto refuses `mosey_handup` on an
  origin's listener. Then a process in a container cannot make the
  client open SSH onward with the user's keys. A later kind for the
  REQUEST is a protocol change for Dan.
- A message names a surface by its `surfaceId` in its own connection.
  So a connection cannot name a surface of another connection: proto
  refuses the id as unknown. A `createSurface` with an id that exists in
  the connection is refused, as A2UI says [A2UI].
- `createSurface.metadata.extensions` may hold `mosey_group`,
  `mosey_label`, `mosey_keys` and `mosey_frame` (§8, §11–§13). Any other
  member of `extensions` that starts with `mosey_` is refused: mosey
  owns that prefix. Other extension members are ignored: A2UI permits
  them [A2UI]. Each extension key is a UAX #31 identifier, as A2UI
  asks, read by general category: a letter, a letter number or `_`
  first, then letters, letter numbers, marks (Mn, Mc), decimal digits
  and connector punctuation (Pc) [D: Dan, 2026-12-30, B36]. `mosey_label` is a string of 1 to
  `MaxString` bytes. `mosey_frame` takes only `"off"`. `mosey_mode` is
  for the local layout only (§11), so the socket refuses it as any
  other unknown `mosey_` member.
- `createSurface` can name a default catalog in `catalogId`: mosey's
  catalog or A2UI's basic catalog (§7.0). A2UI lets a surface leave
  `catalogId` out. Then each component and each call names its own
  catalog.
- A2UI v1.0 has no message that removes a component. An owner that
  wants to remove a component deletes and creates its surface, as
  A2UI says [A2UI].

### 5.3 The checks

proto checks each line in full before it changes anything:

1. The framing: UTF-8, valid JSON, no duplicate member at any depth,
   the envelope.
2. The message: each member known, each value of its grammar.
3. The catalog (§7): each component type known, each property known
   and of its kind, each binding path a valid RFC 6901 pointer, each
   child id present, exactly one `root`, no cycle, the depth at most
   `MaxDepth`. The components form a strict tree: in the `children`
   lists and `child` properties, each id appears at most once, and each
   component has at most one parent. A `List` template is the only
   reuse: it draws its component once for each row [D: Dan, 2026-12-12;
   A2UI calls an id "this specific component instance" and the surface
   "the component tree", but does not check it]. So `MaxComponents`
   also bounds the nodes drawn outside templates. A template inside a
   template multiplies rows: the renderer bounds that in slice C.
   The depth counts the levels of the component tree, `root` included.
   `root` is the top of the tree: no component names it as a child.
   A string of the data model over `MaxString` bytes is only at the
   path of a `longText` field (§7). Step 2 takes a string of up to
   `MaxLongText` bytes only in `createSurface.dataModel` and in
   `updateDataModel.value`. It takes a string of up to `MaxDataURL`
   bytes only as the `url` of a component in `components`: only an
   `Image` has one, and step 3 holds it to the rules of a picture (§7).
   A surface with no components is valid, because A2UI lets an owner
   send them later [A2UI]. It draws nothing until then. A surface with
   any component has a `root`. The tree checks apply to the surface
   that results from the message, so each message leaves a whole tree.
4. The limits of §15 on the connection and the session.
5. The result: proto applies the message to a copy of the surface and
   encodes its create record. If the record, without its pictures, is
   longer than `MaxSurface`, the message is refused. The pictures are
   held to `MaxImages` and `MaxSurfaceImageBytes` (§15).

Then proto commits the change and calls `Set` on the server's UI
endpoint.

**Errors.** proto answers a refused message with one `error` line:

```
{"version":"1.0","error":{"code":C,"surfaceId":S,"message":M}}
```

`code` is one of these [choice]:

| code | when |
|---|---|
| `"invalid"` | the message breaks a grammar or the catalog, or names a surface that its connection does not have |
| `"unsupported"` | a message type that proto does not take (§5.2) |
| `"too-large"` | a line over its bound, or a surface over `MaxSurface` |
| `"limit"` | a limit of §15 on the connection, the origin or the session |
| `"not-allowed"` | a message that this listener may not send (§5.2, §14.1) |
| `"INVALID_FUNCTION_CALL"` | a call names a catalog id that mosey does not have (§7.0) [A2UI `a2ui_protocol.md`] |

`surfaceId` is the id that the message named, or `""` when it named
none [A2UI `renderer_to_agent.json`: a generic error has a `code` and a
`message`, and exactly one of `surfaceId` and `functionCallId`; no
surface id is empty, so `""` names none]. None of the codes is one of
A2UI's validation codes, so each line is a generic error. The code
`INVALID_FUNCTION_CALL` is A2UI's own name. The other codes are mosey's. `message` is
for a person; nothing reads it as a code. A refused message changes
nothing. The connection stays open [choice: a long-lived owner must not
lose its other surfaces for one bad message].

A framing error closes the connection, after an `error` line where the
socket still takes one: a line over `MaxUILine`, a line that is not
UTF-8 or not JSON, or a partial line at EOF. Reason: the next line
boundary is then not sure. The owner's surfaces go (§5.5). A line over
`MaxUILine` is a framing error also when its surface would fit in
`MaxSurface`. So an owner writes compact JSON, with no white space
between tokens and no escape that JSON does not need. The catalog's
documentation says so (§10).

### 5.4 The lines out

proto sends four kinds of line to an owner [G20 (5)]:

- **`a2uiRendererCapabilities`**: the first line on each connection.
  proto writes it before it reads a line [D: Dan, 2026-12-27, B29 in
  `docs/plans/base-catalog-and-themes.md`].
  ```
  {"a2uiRendererCapabilities":{"1.0":{"supportedCatalogIds":[…]}}}
  ```
  `supportedCatalogIds` lists mosey's catalog id first, then the basic
  id (§7.0). The list comes from the catalog table
  (`a2ui.SupportedCatalogIDs`), so it never names a catalog that mosey
  does not take. The value of the line's one member is the object of
  A2UI's `renderer_capabilities.json`, with its version key, under a
  name of its own [D: Dan, 2026-12-28; A2UI
  `renderer_capabilities.json`]. So the line has no `version` member,
  unlike the other lines. A2UI sends this object in the metadata of an
  A2A message. The socket has
  no such envelope, so it is a line of its own. An A2UI library on the
  socket chooses a catalog from it. An owner that draws nothing can skip
  it: hand-up skips it (`jump.md` §11). It is an addition in the
  current protocol number. No number changes.
- **`action`**: a user's action on one of its surfaces (§6).
  ```
  {"version":"1.0","action":{"name":N,"surfaceId":S,"sourceComponentId":C,"timestamp":T,"context":{…}}}
  ```
  `timestamp` is the time at which proto read the event, in RFC 3339
  form with milliseconds [RFC 3339]. `context` is the context that the
  client resolved at the press. An event with a `userMessage` has the
  member `userMessage` after `sourceComponentId`: the text that the
  client resolved at the press [A2UI `renderer_to_agent.json`] [D: Dan, 2026-12-30, B36].
- **`error`**: §5.3.
- **`sendDataModel`**: when the surface was created with
  `sendDataModel` true, each `action` line also carries the surface's
  data model in `action.metadata.extensions.mosey_dataModel`. It is the
  data model as the renderer holds it: proto's copy, with the edits of
  the event written in order (§6) [A2UI: the renderer sends its own data
  model]. proto skips an edit that its data model cannot take, such as a
  path through a string. If the result breaks the value rules of §4.2,
  or holds a string over `MaxString` where no `longText` field binds
  (§7), the line carries proto's copy as it is [D: Claude, 2026-12-20]. proto's
  own copy does not change: the edits are the renderer's. A2UI v1.0 puts
  the data model in the metadata of the A2A message that carries the
  action [A2UI `agent_to_renderer.json`, `sendDataModel`]. The socket
  has no such envelope, and `action.metadata` permits only `extensions`
  [A2UI `renderer_to_agent.json`].

The exact member names are A2UI v1.0's `renderer_to_agent.json`.
Step 22 (a) copied A2UI's schemas into `internal/ui/a2ui/testdata/a2ui` (test
only), from commit `aaf3b14` of A2UI, the commit that S13 read.
A `README` there gives the source URL, the commit, and the copyright
line: "Copyright Google LLC", Apache-2.0. A2UI has no `NOTICE` file at
that commit. Step 22 (a) also added a line for the schemas to
`DEPENDENCIES.md`. mosey is Apache-2.0 too (PLAN D2), so it needs no
second licence text. A test checks each A2UI message line that proto writes,
`action` and `error`, against them. A second test checks the
capabilities line: the value of its one member,
`a2uiRendererCapabilities`, against `renderer_capabilities.json`. That line is in
`testdata/schema/caps.jsonl`, with a negative control. The lines are in
`testdata/schema/out.jsonl`, with a negative control.
`check.py` records the verdicts of `renderer_to_agent.json` on them,
with the format check of `timestamp` (step 22 (g)).
The `mosey_handup` and
`mosey_origin` answer lines are mosey's own, not A2UI messages, and
their own tests check them.

Each connection has an out queue of at most `MaxOutQueue` bytes (§15).
All lines out go through it: the capabilities line, the actions, the
`error` lines and hand-up's answers. An owner that does not read fills it. proto then closes the connection,
and its surfaces go [choice: proto must not hold unbounded memory,
`server.md` §6.3]. The value of `MaxOutQueue` is a bound open to
discussion, not a hard limit (§15). An action line is at most about
6 × (`MaxSurface` + `MaxKeyEvent`) + 2 × `MaxKeyEvent` = 229,376 bytes
with its data model [derived: §15, `MaxUILine`; the second term is the
strings that the context references, each edit at most once, at most
2 bytes of JSON for each byte (§6)], so one line always fits an empty
queue.
When proto stops reading a connection, the writer first writes the
lines that wait, then closes it. A write that fails also closes it.
The connection counts against `MaxUIConns` until its writer stops. So a
peer that does not read holds only its own slot and its queue.

### 5.5 Ownership and lifetime

- A surface belongs to the connection that created it [G20 (5)]. proto
  keeps the owner beside each surface. The owner is not in the UI
  state.
- Its actions go only to that connection [G20 (5)].
- When the connection closes (EOF, a framing error, a full queue, the
  session's end), proto deletes each surface it owns, in one `Set`
  [G20 (5)].
- An action for a surface that has gone, or whose owner has gone, is
  dropped. proto logs it at debug level.
- The surfaces stay while no client is attached, and while a client
  without `ui` is attached [G20 (10)]. A `ui` client that attaches gets
  them all in its first diff.

### 5.6 The value of an obscured `TextField`

A `TextField` with the variant `obscured` (§7) takes a secret, such as a
password, for the owner of its surface. Local and remote programs may
use it [D: Dan, 2026-12-19]. It follows A2UI [D: Dan, 2026-12-20]: A2UI's
obscured `TextField` puts the value in the data model, and mosey does
the same. The renderer writes the value to its copy of the data model.
A press sends it in the action's context, and with `sendDataModel` in
the data model, as any other value. mosey adds only the protections
below: zeroing, logging and the behaviour of the field. They are memory
hygiene, not access control.

The value goes only to the owner of the surface (§5.5), as every action
does. A remote surface never answers a local trust decision (PLAN D16,
Dan, 2026-12-16). A secret is at the level of a password typed into the
remote terminal, and the frame shows which machine asks [D: Dan,
2026-12-16, step 26 (7); 2026-12-19].

**The mark.** The renderer marks each action event of a surface that
has an obscured `TextField`, because its context or its edits can hold
the value (§6) [D: Claude, 2026-12-20: one mark for the event, not one
for each value, because each holder zeroes the whole body]. The rules
for a marked event:

1. **The renderer** keeps the text of each field as bytes. Its copy of
   the data model shares those bytes, so it holds no other copy. At a
   press, it copies the event into one array of its own, which it makes
   at its full size first. It zeroes the text when the surface goes: by
   `deleteSurface`, by the end of the owner, or by the close of the
   window. It also zeroes the text when an owner write replaces it (§7),
   and when the field is no longer obscured (§4.1).
2. **The client** zeroes the array of the press when the event is in
   the stream. It zeroes the body of a marked event as soon as the
   server acknowledges it. All SSP states share that body, so no old SSP
   state holds the value after the ack. The UI channel's SSP endpoint
   zeroes its own copies: the diff and the compressed body when it makes
   the instruction, and the instruction after the ack. Its compressor is
   not pooled, so no window keeps the value (`ssp.md` §4.1) [D: Claude,
   2026-12-26]. The body of an event and each diff are made at their
   full size first, so that no growth leaves a copy. At the end of a
   link, the client zeroes all its marked events.
3. **proto** reads the strings of an event from its body, with no copy.
   It zeroes the body of a marked event after it reads it. It writes the
   action line into room for the longest line, which it makes first, so
   that no growth leaves a copy. The out queue zeroes each line after it
   writes it, and each line that it drops.
4. **Logs.** No log shows the context or the edits of a marked event,
   or the length of the value. They show `[secret]`.
5. **The field.** It shows one dot for each character. Copy and cut do
   nothing, and paste works. The caret and the selection move as in
   any field (§7). An eye at the end of the field shows the text, and
   hides it again. The renderer draws the eye. It is not a component
   of the surface, and no action goes to the owner for it. So the owner
   cannot press it, hide it or draw a false one.

The text is a `[]byte`, not a Go `string`, from the key press to the
write on the owner's socket. Where a value of the data model holds it,
the value's string shares those bytes (`a2ui.SharedString`), so a wipe
of the bytes zeroes it too. What these rules do not cover is in
`threat-model.md` §4.17.

## 6. The UI event stream and the action event (G20 item 5)

An action goes from the client on the UI channel, then to the owner's
socket as a JSON line [G20 (5)].

**The stream.** The UI channel's object from the client to the server
is the UI event stream, `a2ui.Events`. It has the shape of
`userinput.Stream` (`ssp.md` §10.1): the same diff, the same kind,
length and body for each event, bit 7 of the kind for an event that a
receiver may ignore, and the same consumption rule. It has its own
registry of kinds:

| kind | event | body | Critical | Why |
|---|---|---|---|---|
| `0x01` | action | seq uvarint, name str, source component id str, the context (an object, §4.2, whose members can reference an edit, below), the mark (a byte, §5.6), the edits, the userMessage, then a tail | yes | it instructs: the owner acts on it |
| `0x00` | | reserved: an error | yes | |
| `0x02`–`0x7F` | | unknown: an error | yes | |
| `0x80`–`0xFF` | | unknown: an event that does nothing | no | |

- The stream exists only on a connection that negotiated `ui`. So the
  server always knows the action event, and it needs no ignorable bit.
- It works on a connection with no terminal: the sessions list of
  stage one takes its clicks on it (§3.7, §7.1).
- **Keys and actions are not in one order.** Keys go on the terminal
  channel and actions on the UI channel. Neither waits for the other.
  An action can name a view that changed after the user saw it. The
  stale-action rule covers that: an action binds the subject's id, not
  a position (§10) [G20 (11)].
- The body is at most `MaxKeyEvent` = 16 KiB, as every event of
  `ssp.md` §10.1. The renderer does not send an action whose event
  would break a bound of this section: its length, or its depth after
  the context object adds one level. It logs it [D: Dan, 2026-12-12].
  Only the press knows the resolved values, so no check of the surface
  can know these in advance. The checker allows a context literal of
  at most `MaxDepth` − 1 levels, so that a literal alone always fits. The events that wait are bounded by
  `MaxPendingInput`, as for `userinput.Stream`.
- **A `longText` value** (§7) of up to `MaxLongText` bytes goes in the
  context or in an edit. A press that carries it in the context and in
  the edits (with `sendDataModel`) sends it once: the context references
  the edit (below). So a value of `MaxLongText` fits in one press. With
  ids of 4 bytes and a path of 6 bytes, the body is 8,231 bytes
  (`TestALongTextValueOfFullLengthFitsInTheContextAndTheEditsOfAPress`)
  [derived: 8,192 bytes of value and its header, the reference of 8
  bytes, the ids, the mark and the edit's path, under `MaxKeyEvent`].
  The same press with the value twice is 16,418 bytes, over
  `MaxKeyEvent`, and the renderer does not send that form.
- The context is resolved at the press, from the client's copy of the
  data model [A2UI]. A call in the context gives its value there, with
  the bounds of every call (§7, `internal/gui/checks`). A call that
  fails stops the press: the renderer sends nothing and logs it, as
  for an event over a bound [A2UI: a failed step stops an action]
  (B24).
- **A reference to an edit** [D: Dan, 2026-12-27, B28 in
  `docs/plans/base-catalog-and-themes.md`]. The value of a member of the
  context's top level can be a reference in place of a value: the byte
  8, then the path of an edit of the same event as a str of 1 to
  `MaxPath` bytes. Byte 8 is not a value tag (§4.2). It is valid only at
  this place. A reader that does not know it reads an unknown value tag,
  so it refuses the diff as malformed. The protocol numbers do not
  change: it is an addition to the current one.
  - The renderer sends a reference only for a member that a binding
    gave. The binding resolves to exactly the path of the edit. The
    member is a string, byte for byte equal to the edit's value. Only
    one edit has that path, and no other member references that edit.
    In all other cases the member goes as a value. So the reference is
    only a shorter form of the same event.
  - proto refuses the event, and so the diff, when a reference names a
    path that no edit of the event has, or that more than one edit has,
    or an edit whose value is not a string, or an edit that another
    member references. So each edit is referenced at most once. The
    error names no path and no length (§5.6).
  - proto puts the edit's value in place of each reference when it
    reads the event. The owner's action line is then the same as for
    the event with the value in full (§5.4). The value shares the
    edit's bytes in the body, so a wipe of a marked event zeroes both
    (§5.6).
  - Why a string only: a reference adds its edit's string once more to
    the owner's line, at most 2 bytes of JSON for each byte. A value of
    small elements takes up to 6. The rule keeps the longest line in
    `MaxOutQueue` (§5.4) [D: Dan, 2026-12-28, B31].
- **The mark** is a byte after the context: 0, or 1 for an event of a
  surface with an obscured `TextField` (§5.6). Any other byte refuses
  the diff. An event that ends after the context has no mark and no
  edits. So an event with neither has the same body as before the mark.
- **The edits** follow the mark: a count, then a path str and a value
  for each edit. An edit is a write of the user to the renderer's copy
  of the data model: A2UI's two-way binding (§7). The renderer sends
  them only for a surface with `sendDataModel`, so that proto can write
  the data model as the renderer holds it (§5.4). A path is an absolute
  RFC 6901 pointer to a member, within `MaxPath`. The empty path, `/`,
  a path that is not a pointer, or a value outside the rules of §4.2
  refuses the diff.
- **The userMessage** follows the edits: a byte, 0 for none or 1, then
  for 1 a str of text (§4.2) of at most `MaxString` bytes. An event with
  a userMessage has the mark and the count of its edits, also when the
  count is 0. An event without one ends before the byte, so its body is
  the same as before B36. Any other byte, or a str over the bound,
  refuses the diff [D: Dan, 2026-12-30, B36].
- **The body is hostile input** to proto. `a2ui.Events`' Apply checks it
  in full before the stream changes: the varints minimal, the name and
  the component id of their grammars and within `MaxID`, the context
  value and each edit's value by §4.2's value rules (the closed tags,
  the C0 rule, sorted unique keys) and within `MaxItems` and
  `MaxDepth`, the mark, each edit's path, the userMessage, and each reference of the
  context (above). A string of the context
  or of an edit's value is at most `MaxLongText` bytes, and a key at
  most `MaxString`. A refused event refuses the diff.
- **proto holds a long string to the surface.** The stream does not know
  the surface, so proto checks a string over `MaxString` when it finds
  the surface. In an edit, the string must be at the path of a
  `longText` field of the surface (§7). In the context, the surface must
  have a `longText` field. proto cannot tell which binding gave a value
  of the context: a key's action names `root`, and the event does not
  name a template's row. The renderer resolves the context from its copy
  of the data model, which holds a long string only at a `longText`
  field. proto drops an action that breaks this rule and logs it at
  debug level, as for a surface that went (§5.5). The surface can change
  after the press, so the rule does not end the attachment. The log
  names no path and no length (§5.6).
- proto finds the surface by seq. It writes the owner's `surfaceId`
  into the action line (§5.4).
- proto reads the events in stream order. It sends each action to the
  owner's queue, and counts it as consumed at once. So an action waits
  only behind the actions before it.
- An event of an ignorable kind does nothing. If the stream has
  forgotten events that proto did not read, the client ignored the
  flow control. proto skips nothing silently, so the attachment ends,
  as for `userinput.Stream` (`ssp.md` §10.1).

## 7. The catalog, version 1

Catalog v1 is the full A2UI v1.0 basic catalog, with mosey's own
components [D: Dan, 2026-12-26, B1 in
`docs/plans/base-catalog-and-themes.md`]. `Video` and `AudioPlayer`
wait. The components come in the stages of that plan. The table shows
the components that are in the catalog now. The stage-one surfaces are a **hosts list** and a
**sessions list** (§7.1). galley's approval surface is stage two
(`docs/plans/galley-surfaces.md`). It uses the same components.

| code | component | properties (critical in bold) | used by |
|---|---|---|---|
| 1 | `Column` | **children**, justify, weight, align (`stretch`, `start`, `center`, `end`) | all |
| 2 | `Row` | **children**, justify, weight, align (`stretch`, `start`, `center`, `end`) | all |
| 3 | `Text` | **text**, variant (`body`, `caption`, `title`, `chip`), weight | the hosts list, the sessions list |
| 4 | `Button` | **child**, **action**, variant (`default`, `primary`, `borderless`), weight, `@checks` | a host, a session |
| 5 | `List` | **children** (ids or a template), weight, direction (`vertical`, `horizontal`), align (`stretch`, `start`, `center`, `end`) | the hosts list, the sessions list |
| 6 | `Terminal` | weight | the local layout only |
| 7 | `Surfaces` | **group** (`""` is the default place), frame (`bar`, `line`), weight | the local layout only |
| 8 | `TextField` | **label**, **value**, variant (`shortText`, `obscured`, `longText`, `number`), weight, `@checks`, placeholder | the passphrase question (§7.5); remote programs (§5.6) |
| 9 | `Image` | **url** (a `data:` URL only), description, fit (`fill`, `contain`, `cover`, `none`, `scaleDown`), variant (`mediumFeature`, `icon`, `avatar`, `smallFeature`, `largeFeature`, `header`), weight | remote programs |
| 10 | `Icon` | **name** (a name, `{"svgPath": ...}` or a binding), weight | remote programs |
| 11 | `Card` | **child**, weight | remote programs |
| 12 | `Tabs` | **tabs** (each a title and a child's id, 1 to `MaxTabs`), weight | remote programs |
| 13 | `Modal` | **trigger** (a child's id), **content** (a child's id), weight | remote programs |
| 14 | `Divider` | axis (`horizontal`, `vertical`), weight | remote programs |
| 15 | `CheckBox` | **label**, **value**, `@checks`, weight | remote programs |
| 16 | `ChoicePicker` | **options** (each a label and a string value, at most `MaxOptions`), **value** (a list of strings), label, variant (`mutuallyExclusive`, `multipleSelection`), displayStyle (`checkbox`, `chips`), filterable (a literal boolean), `@checks`, weight | remote programs |
| 17 | `Slider` | **value**, **max** (a literal number), label, min (a literal number, 0 when absent), steps (a literal whole number of at least 1), `@checks`, weight | remote programs |
| 18 | `DateTimeInput` | **value** (an ISO 8601 date, time or date-time), label, enableDate and enableTime (literal booleans), min, max, `@checks`, weight | remote programs; galley's `--calendar` and `--add-calendar` |
| 19 | `ColorPicker` | **value** (`#rrggbb`), label, weight | remote programs; galley's `--color-selection` |
| 20 | `ProgressBar` | value (0 to 1), variant (`determinate`, `indeterminate`), weight | remote programs; galley's `--progress` |
| 21 | `FileChooser` | **directory** (a directory's path), **entries** (each a label and a path, at most `MaxOptions`), **action**, value (a list of paths), mode (`open`, `save`, `directory`), multiple (a literal boolean), weight | remote programs; galley's `--file-selection` |

- A critical property is also required: a component without it is
  refused. It carries what the component is for.
- The TLV index of a property is its place in its row of the table,
  from 1. The critical properties come first, so the indexes go up in
  each section (§4.2).
- **An `Image`** draws one picture [A2UI basic catalog, `Image`; D: Dan,
  2026-12-26, B2 in `docs/plans/base-catalog-and-themes.md`]. Its `url`
  is a literal `data:` URL of a PNG or a JPEG picture [RFC 2397]:
  exactly `data:image/png;base64,` or `data:image/jpeg;base64,`, then
  the bytes in base64 with its standard alphabet and padding, and no
  white space [RFC 4648 §4]. moseygui fetches nothing: a fetch would let
  a remote program make the local machine connect to any host. An owner
  that wants a picture from the web fetches it and sends the bytes.
  - The checks refuse a binding, a call, and every other URL, with an
    error for the owner. A binding cannot hold a picture: a string of
    the data model is at most `MaxString`. A2UI's guide draws nothing
    for a URL that it does not allow; mosey refuses it, so that the
    owner learns of it.
  - A picture is at most `MaxImageBytes`, and its header must be the
    header of its type: only that type's decoder reads it. The checks
    read its width and height from the header (Go's
    `image.DecodeConfig`), and hold them to `MaxImagePixels`. They
    decode no pixel. A surface holds at most `MaxImages` pictures, of
    at most `MaxSurfaceImageBytes` together (§15). One picture in two
    `Image`s counts twice.
  - On the wire the picture goes as its type's place in a list (0 PNG,
    1 JPEG) and its bytes (§4.2). A type that the receiver does not
    know refuses the component: `url` is critical.
  - The pixels are decoded only where they are drawn, in moseygui
    (`internal/gui/images`), with the header read first again. A
    picture whose pixels do not decode draws nothing, and its box
    stays. moseygui keeps at most 16 decoded pictures of 16 Mpx in all
    for each window, the most recently drawn (§15).
  - `fit` is CSS's `object-fit` [A2UI]. `fill` stretches the picture to
    its box, `contain` fits it inside, `cover` covers the box, `none`
    draws one pixel for each dp, and `scaleDown` is the smaller of
    `none` and `contain`. All but `fill` keep the aspect and centre the
    picture. A `header` with no `fit` covers its box, as A2UI's guide
    draws a header. Nothing draws outside the box.
  - `description` is the text that a screen reader says. An `Image`
    takes no input. It is not a stop (§12).
- **An `Icon`** draws one icon in the colour of the text round it [A2UI
  basic catalog, `Icon`; D: Dan, 2026-12-26, B11 in
  `docs/plans/base-catalog-and-themes.md`]. Its `name` is one of A2UI
  v1.0's 59 names, `{"svgPath": p}` with SVG path data in a 24 by 24
  box, or a binding to a name. `svgPath` is a string, a binding or a
  call. A name goes on the wire by its place in A2UI's list
  (`a2ui.IconNames`). A2UI's `name` takes no call.
  - The checks refuse a name that is not in the list. A literal
    `svgPath` must be SVG path data [SVG 1.1 §8.3] within
    `MaxSVGPath` (§15), with every number and point within
    `svgpath.MaxCoord`. `internal/ui/svgpath` reads it, on the server
    and on the client. It refuses the whole path at its first error,
    and the empty path; SVG draws a path up to its first error.
  - A bound name that is not in the list, or a bound `svgPath` that is
    not such path data, draws nothing: the `Icon` keeps its square.
  - moseygui draws a name from the icon set of the theme's `icon.set`
    (§7.2): in v1, Material Symbols (`internal/gui/icons`, B11). It
    fills a path by the non-zero rule, as SVG does, and only inside the
    icon's square. An `Icon` takes no input. It is not a stop (§12).
- A `Card` draws its one child on a fill with round corners, or inside
  an edge (`card.shape`, §7.2). A `Divider` draws a line across its
  place: a `horizontal` one is as wide as its place, a `vertical` one as
  high. It takes no input. Neither is a stop (§12).
- **A `Tabs`** is a set of tabs, each a title and a child [A2UI basic
  catalog, `Tabs`; B7 in `docs/plans/base-catalog-and-themes.md`: a
  normal content component]. A2UI makes `tabs` required, so it is
  critical here. A title is a string, a binding or a call (A2UI's
  `DynamicString`). The child of each tab is a child of the `Tabs` in
  the strict tree (§5.3).
  - moseygui draws a strip of the titles, then the child of the active
    tab only [A2UI's guide: "render _only_ the `child` component that
    corresponds to that index"]. Which tab is active is the renderer's
    own state, by the node's key: it goes to no one, and the first tab
    is active at the start [A2UI's guide: "Maintain a local
    `selectedIndex` state (defaulting to 0)"]. A tab whose content does
    not show gives no stop (§12).
  - A click on a title makes its tab active, and keeps the focus where
    it was, as on a `Button`. The strip is a stop; its keys are in §12.
  - The strip wraps at its width, so that each title shows.
- **A `Modal`** is a dialog: a trigger and a content [A2UI basic
  catalog, `Modal`]. A2UI makes `trigger` and `content` required, so
  both are critical here. Each is a child of the `Modal` in the strict
  tree (§5.3).
  - Only the trigger draws where the `Modal` is [A2UI's guide: "the
    user only sees the `trigger` child component"]. Whether the `Modal`
    is open is the renderer's own state, by the node's key: it goes to
    no one, and the `Modal` is closed at the start [A2UI's renderers:
    an `isOpen` state, false at the start].
  - A click anywhere on the trigger opens it. A press of a stop in the
    trigger opens it too, after the stop's own press: a `Button` in the
    trigger still sends its action [A2UI's guide: "The modal logic
    intercepts interactions (taps/clicks) on the `trigger`"; its Lit,
    Flutter and SwiftUI renderers let the trigger's own `Button` take
    the tap too]. A trigger with no stop makes the `Modal` itself a
    stop (§12). An open `Modal` gives its surface the focus, because
    the click or the key is the user's act.
  - The dialog draws inside its own surface's panel, below the frame,
    over a scrim that covers the panel below the frame and nothing
    else. So the frame stays readable, and no surface can cover or fake
    another surface's frame (B6 in
    `docs/plans/base-catalog-and-themes.md`, §13). A child surface with
    a frame of its own can come later (B6, open).
  - The dialog has a close button at its top right, then the content
    [A2UI's guide: "You must provide a mechanism to close the modal";
    each of A2UI's renderers has a close button]. Escape, the close
    button and a click on the scrim close it [A2UI's Lit renderer]. A
    click on the dialog off its controls does nothing. While it is
    open, the content's stops are the surface's only stops (§12), and
    no press reaches what is under the scrim, also not the driver's.
  - A content too high for the panel is cut to the dialog, as a
    surface too high for its place is (§11).
  - A `Modal` in an open `Modal`'s content opens over it. The key log
    says each change: `surface modal id= source= open=`.
- **A `CheckBox`** is a box that the user checks or clears, with its
  label [A2UI basic catalog, `CheckBox`]. A2UI makes `label` and `value`
  required, so they are critical here. `value` is a boolean, a binding or
  a call that gives a boolean (A2UI's `DynamicBoolean`).
  - It is an input, as a `TextField` is. When the user changes it, the
    renderer writes `true` or `false` to its own copy of the data model,
    at the path that `value` binds (A2UI's two-way binding). A press
    carries the state as it carries a field's text. A literal `value`, a
    call, or a binding of `/` shows its state, and the user cannot
    change it. Only the boolean `true` shows as checked.
  - The owner's write at its path wins over the user's change, by the
    write counts (§4.1), as for a `TextField`.
  - A click, Space and Enter toggle it (§12). A click is a press for the
    focus: the focus stays where it was, as after a press on a `Button`.
  - It draws as a box with a check mark, or as a switch, by the theme's
    `control.checkbox.shape` (§7.2). A surface cannot choose the shape.
  - `@checks` is evaluated as for every input (§7, "A check").
- **A `Slider`** is a control for a number in a range [A2UI basic
  catalog, `Slider`]. A2UI makes `value` and `max` required, so they are
  critical here. `value` is a number, a binding or a call that gives a
  number (A2UI's `DynamicNumber`). `min`, `max` and `steps` are literals,
  as A2UI's schema says.
  - It is an input, as a `TextField` is. The renderer writes the number
    to its own copy of the data model, at the path that `value` binds.
    The write counts cover the path (§4.1). A literal `value`, a call or
    a binding of `/` shows, and the user cannot change it.
  - The range is `min` to `max`. A `max` below `min` gives the range of
    `min` alone [D: Claude, 2026-12-28: A2UI does not say what it
    does]. The renderer shows a value outside the range at the nearest
    end, and a value that is not a number at `min`. It writes only a
    value in the range: with `steps`, only `min` plus a whole number of
    steps, where a step is (`max` − `min`) / `steps` [A2UI: "the slider
    will snap to discrete values"].
  - A drag or a click on the track moves the thumb. The value goes to
    the copy at the release, and only when the `Slider` is in the place
    where it was at the press [§4.2 of
    `docs/plans/base-catalog-and-themes.md`; D: Claude, 2026-12-28: §11
    has no such rule, so it applies to the `Slider`'s drag only]. A
    press keeps the focus where it was, as on a `Button`.
  - ArrowLeft and ArrowRight move it one step, and with Shift ten steps.
    Home and End move it to `min` and `max` (§12). With no `steps`, a
    step is a hundredth of the range [D: Claude, 2026-12-28]. A held
    key moves it at each repeat.
  - The value shows at the end of the label's line, with at most six
    significant digits [A2UI's guide: "Optionally display the current
    numeric value next to the slider track"].
- **A `ChoicePicker`** is a group of options, of which the user chooses
  one or more [A2UI basic catalog, `ChoicePicker`]. A2UI makes `options`
  and `value` required, so they are critical here. `value` is a list of
  strings, a binding or a call that gives one (A2UI's
  `DynamicStringList`). An option is chosen when `value` holds its
  value. A `value` that is not a list of strings chooses none.
  - It is an input, as a `TextField` is. The renderer writes the list of
    chosen values to its own copy of the data model, at the path that
    `value` binds. The write counts cover the path (§4.1). A literal
    `value`, a call or a binding of `/` shows, and the user cannot
    change it.
  - `mutuallyExclusive` (the default): a choice writes the option's
    value alone. A choice of the chosen option keeps it, as a radio
    button does. `multipleSelection`: a choice adds the value at the end
    of the list, or takes it out. A write holds only values of the
    options, each once, and keeps their order [D: Claude, 2026-12-28:
    A2UI does not say what happens to other values].
  - `displayStyle` selects the look, as A2UI says: `checkbox` (the
    default) draws a check box beside each label, or a radio button when
    the choice is `mutuallyExclusive`; `chips` draws chips in rows that
    wrap. The theme styles each look (`choice.list.shape`,
    `choice.chips.shape`, §7.2), and never selects one [D: Dan,
    2026-12-28].
  - `filterable` adds a filter field above the options. It shows only
    the options whose label holds its text, with case ignored [A2UI's
    guide]. The filter is the renderer's own state: it goes to no one,
    and it holds at most 256 bytes [choice].
  - A click on an option chooses it, and keeps the focus where it was,
    as on a `Button`. A click on the filter field puts the selection in
    the filter. The keys are in §12.
  - When the options are higher than the room that the picker's place
    gives, they show in that room and scroll: with the wheel, and to
    the option that the keys act on when that option changes. An option
    out of view takes no click [D: Claude, 2026-12-28: a picker holds
    up to `MaxOptions` options].
    In a `List`, a picker has no limit on its height, so its options
    do not scroll: the `List` scrolls to the focused option (§12).
- **A `DateTimeInput`** is a field for a date, a time or both [A2UI
  basic catalog, `DateTimeInput`]. A2UI makes `value` required, so it is
  critical here. `value` is a string, a binding or a call that gives one
  (A2UI's `DynamicString`), in ISO 8601. An empty string is no value
  yet [A2UI: "If not yet set, initialize with an empty string"].
  - `enableDate` and `enableTime` select the parts. With neither, the
    field takes a date, as A2UI's web and Flutter renderers do [D:
    Claude, 2026-12-29: A2UI's schema says that both default to false,
    and a field of no parts is of no use].
  - The values that it reads are RFC 3339's date-time, with the seconds
    and the zone optional, its `full-date` alone, and its `partial-time`
    alone with the seconds and the zone optional [RFC 3339 §5.6]. `T`
    and `Z` can be lower case [RFC 3339 §5.6 NOTE]. A second of 60 is a
    leap second. A value holds at most 64 bytes [datetime]. A value that
    is no date shows as it is, with the error edge, and the field writes
    only when the user changes it [D: Claude, 2026-12-29].
  - It writes `YYYY-MM-DD` for a date, `HH:MM` for a time, and
    `YYYY-MM-DDTHH:MM` for both [D: Claude, 2026-12-29: the forms of
    plan §4.1 and of HTML's date, time and local date-time inputs; A2UI
    says only ISO 8601]. When the value had seconds, a fraction or a
    zone, and the field has the same parts, it keeps them as they were.
    It never converts a zone: the zone is the owner's.
  - It is an input, as a `TextField` is. The renderer writes the value
    to its own copy of the data model, at the path that `value` binds.
    The write counts cover the path (§4.1). A literal `value`, a call or
    a binding of `/` shows, and the user cannot change it.
  - It writes only a whole value in the range, or `""` when the user
    clears every part. A value in part, a day that its month does not
    have, or a value out of the range shows with the error edge, and
    writes nothing [D: Claude, 2026-12-29, as a `number` field].
  - `min` and `max` are A2UI's bounds. A literal one is a date, a time
    or a date-time (§4.2); a bound that does not parse, or a `min` after
    the `max`, does not bound the field [D: Claude, 2026-12-29, as
    A2UI's Flutter renderer]. A bound compares with the value on the
    parts that both have, as the wall clock, to the second; the zone and
    the fraction do not count.
  - The field shows its parts with `-` and `:` between them, and the
    letters (`YYYY`, `MM`, `DD`, `HH`, `MM`) of a part that is empty.
    With a date, a grid of its month is below the field, in the surface
    and not in a popover [plan §4.1]: a row with the month and the year
    and an arrow at each side, the names of the days from Monday, and
    the days in rows of a week. A day out of the range is dim and takes
    no click. A click on a day makes it the date, and a click on an
    arrow shows the month before or after, with the date moved by a
    month. The grid shows the month of the date, else of today. The
    month and day names are English [D: Claude, 2026-12-29: no locale
    yet].
  - Today is in the local time zone of the machine that draws the
    window (`userenv.Host.Zone`, read only by main). It fills an empty
    part when an arrow key changes it, and has a ring in the grid.
  - `@checks` is evaluated as for every input (§7, "A check").
  - The keys are in §12.
- **A `ColorPicker`** is a control for a colour. It is mosey's own, not
  in A2UI's basic catalog [D: Dan, B3 in
  `docs/plans/base-catalog-and-themes.md`], so the basic id refuses it
  (§7.0). `value` is critical.
  - `value` is a string, a binding or a call that gives one (A2UI's
    `DynamicString`): `#` and six hex digits, in either case [CSS Color 4
    §5.2]. A literal of another form is refused (§4.2) [D: Claude,
    2026-12-29: the component is ours, so its schema is strict]. A
    bound value of another form shows as it is in the hex field, with
    the error edge on the field and the swatch, and the sliders show
    0. An empty value shows the field's label, with no error edge, as an
    empty field does.
  - It writes `#rrggbb` in lower case [plan §3.1]. It is an input, as a
    `TextField` is: the renderer writes to its own copy of the data
    model at the path that `value` binds, and the write counts cover
    the path (§4.1). A literal `value`, a call or a binding of `/`
    shows, and the user cannot change it.
  - `view.Build` makes its parts [plan §4.1]: a `Slider` each for the
    colour's OKLCH lightness (0 to 1), chroma (0 to 0.4, 100% of an
    `oklch()` chroma in CSS Color 4 §9.4) and hue (0 to 360), named
    `Lightness`, `Chroma` and `Hue`, and a one-line `TextField` named
    `Hex`. Each part is a stop and draws, takes keys and shows in the
    driver as its kind does. Each part's change writes the picker's
    colour. The names are English [D: Claude, 2026-12-29: no locale
    yet].
  - A slider's move changes its channel only. A colour outside sRGB
    keeps its lightness and hue and loses chroma until it fits: the
    chroma search of CSS Color 4 §14.2, with no JND step
    (`internal/gui/oklch`). The written hex is the colour that the
    sliders then show.
  - The hex field writes only a text that is `#rrggbb`, in lower case,
    and as typed otherwise: it never goes through OKLCH. A text that is
    no colour yet shows with the error edge and writes nothing [plan
    §4.1: "an invalid value gets an error edge and no write"]. When a
    slider or the owner changes the colour, the field shows the new
    value.
  - The hex field keeps the text that the user types in a draft
    (`fieldedit.Drafts`), and so does a `FileChooser`'s name field. A
    draft is a `secret.Entry`, as a `TextField`'s text is, so it has the
    same caret and selection, keys, clicks and drags (B34: "One edit
    model serves both kinds of field"). Each move and each edit acts on
    the draft. The draft is zeroed when the value at its path changes,
    when the field is not drawn, and when its window goes.
  - The sliders show the colour's OKLCH. The renderer keeps the OKLCH
    value that a slider made last and shows it while the colour is still
    the one that it draws as [D: Claude, 2026-12-29]: many OKLCH values
    give one 8-bit colour, so without it a key step that keeps the colour
    would not move its slider, and the hue of a grey would be lost. A
    typed hex or the owner's write drops it.
  - The keys are in §12.
- **A `FileChooser`** lets the user choose files of the owner's host.
  It is mosey's own, not in A2UI's basic catalog [D: Dan, B3 in
  `docs/plans/base-catalog-and-themes.md`], so the basic id refuses it
  (§7.0). `directory`, `entries` and `action` are critical.
  - **It shows the owner's files only** [D: Dan, B4: "A remote program
    must never see local files" (D16)]. The owner sends the entries of
    one directory, and the next ones when the user goes into another.
    moseygui never reads, lists or opens a local file for it: a path
    is the owner's text, which the renderer only compares, splits at
    its last `/` and joins to a name. A test holds the code of the
    component to imports with no file API
    (`TestTheFileChooserCodeImportsNoFileAPI`).
  - **A path** is 1 to `MaxString` bytes (`PATH_MAX` of Linux) of
    valid UTF-8 with no control character: no C0, DEL or C1. A path
    that ends with `/` is a directory's, and every other path is a
    file's [D: Claude, 2026-12-29: the trailing slash of a POSIX path
    names a directory; it is the simplest mark that an owner can make,
    with no new member in an entry]. `directory` is a string, a binding
    or a call that gives one (A2UI's `DynamicString`); a literal one is
    a directory's path. `entries` are options, as a `ChoicePicker`'s:
    each a label (a `DynamicString`) and a literal path. A literal that
    breaks a rule is refused (§4.2). A bound value that breaks a rule
    shows as it is, and the renderer writes nothing from it. To let the
    user go up, the owner gives the parent directory as an entry, such
    as `{"label": "..", "value": "/home/"}`: moseygui makes no path of
    its own.
  - `view.Build` makes its parts [plan §4.1]: a `Text` of the
    directory, a `List` with a row `Button` for each entry, a one-line
    `TextField` named `Name` in mode `save`, and a `Button` that sends
    `action`, named `Open`, `Save` or `Select` by the mode. The labels
    show as they are, with no Markdown (B12). A directory's row has the
    icon `folder`. A file's row has an empty icon square, and the icon
    `check` while it is chosen: the 59 icons of A2UI have no plain file
    [D: Claude, 2026-12-29]. Each part is a stop, draws, takes keys and
    shows in the driver as its kind does. The names are English [D:
    Claude, 2026-12-29: no locale yet].
  - **A press on a directory's row** sends the event `navigate` from
    the `FileChooser`: the `name` is `navigate`, the
    `sourceComponentId` is the chooser's id, and the context is
    `{"path": p}` with the row's path [plan §4.1: "a directory row
    sends `navigate` with its path"]. It is an action event as a
    `Button`'s press is (§6): no new message, and with
    `sendDataModel` it carries the edits. The path is a literal, so a
    press on an old view still names the directory that the user saw
    (§10). The owner answers with an `updateComponents` of the new
    `directory` and `entries`.
  - **`value`** is a list of paths, a binding or a call that gives one
    (A2UI's `DynamicStringList`). It is an input, as a `ChoicePicker`
    is: the renderer writes the list to its own copy of the data model
    at the path that `value` binds, and the write counts cover the path
    (§4.1). A literal `value`, a call or a binding of `/` shows, and the
    user cannot change it. A row is chosen when `value` holds its path.
    The renderer writes at most `MaxOptions` paths, each once.
  - **`mode`** is one of `open` (the default), `save` and `directory`,
    as zenity's file selection and its `--save` and `--directory`
    [plan §5]:
    - `open`: a press on a file's row writes that path alone. With
      `multiple`, it adds the path at the end of the list, or takes it
      out. A choice stays when the user goes into another directory.
    - `save`: the name field shows the name of the first path of
      `value`, what follows its last `/`. When the user types a name,
      the renderer writes `directory` and the name joined, or the empty
      list for no name. A name is 1 to `MaxFileName` bytes with no `/`
      and no control character, and is not `.` or `..` [POSIX
      "Filename"]. A name that breaks a rule, or a path that would be
      longer than `MaxString`, shows with the error edge and writes
      nothing. A press on a file's row writes its path, so the field
      shows its name. A press on a directory's row writes that
      directory and the name joined, so the name goes with the user.
    - `directory`: only the directories' rows show. A press on one
      writes its path, then sends `navigate`: `value` holds the
      directory that the user went into last. The owner sets `value`
      to the first directory.
  - `multiple` is a literal boolean. It counts in mode `open` only.
  - `action` is sent by the last part's `Button`, as a `Button`'s
    action (§6), from the chooser. Its context binds the path of
    `value` to carry the choice. A press on a file's row sends nothing.
  - A long directory scrolls in its `List`: the chooser is at most
    `control.file.height` high, and the `List` takes what the other
    parts leave, but at least its least length (§7, `List`). A key that moves the selection scrolls to its row
    (§12, B33).
  - The keys are those of its parts' kinds (§12).
- **A `ProgressBar`** shows how far a task is. It is mosey's own, not in
  A2UI's basic catalog [D: Dan, B3 in
  `docs/plans/base-catalog-and-themes.md`], so the basic id refuses it
  (§7.0). It has no critical property: a bar with neither property
  shows an empty track.
  - `value` is a number, a binding or a call that gives a number
    (A2UI's `DynamicNumber`), from 0 to 1. The renderer shows a value
    below 0 as 0 and above 1 as 1, and a value that is not a number, or
    none, as 0, as a `Slider` shows a value outside its range [D:
    Claude, 2026-12-29: a bound value cannot be checked, so the checks
    take a literal one outside the range too].
  - It is not an input. The user cannot change it. The owner moves it
    with `updateDataModel` at the path that `value` binds [plan §5:
    galley's progress].
  - `determinate` (the default) fills the track from its start to
    `value`. `indeterminate` is for a task whose length is not known: a
    fill slides along the track, and `value` does not show [plan §5:
    galley's `--pulsate`].
  - The slide asks for a frame only while the bar shows: not in a tab
    that is not active, in a closed `Modal`'s content, in a `List` row
    out of view or in a minimised window. Each frame asks for the next
    one when the fill has moved one pixel, never at once (§7.3).
  - Under the driver the fill does not slide. It stays in the middle of
    the track, so each screenshot shows the same frame [plan §4.1].
  - It takes no key and no press, and is not a stop (§12).
- **The text of a `Text` is Markdown**, a fixed subset: bold, italic
  and inline code, and nothing else [D: Dan, 2026-12-27, B12 in
  `docs/plans/base-catalog-and-themes.md`; A2UI's `Text` has "no HTML,
  images, or links"]. `internal/gui/markdown` reads it on the client.
  The rules, in the order in which a character is tried from the left:
  1. A backslash before an ASCII punctuation character gives that
     character as text. Any other backslash is text.
  2. A run of n backticks opens inline code. The next run of exactly n
     backticks closes it. No mark counts inside. One space goes at each
     end when the code starts and ends with a space and is not only
     spaces. A run with no closer is text.
  3. Link and image syntax, `[label](destination)` with no bracket in
     the label, is text exactly as written. So is `<...>` with no
     space, tab, line end or `<` inside: an autolink or an HTML tag. No
     mark and no backslash counts inside them. So no URL hides behind a
     label (B12). A link is a `Button` with `openUrl`.
  4. `*` and `_` make emphasis by CommonMark's rules for delimiter runs
     [CommonMark 0.31.2 §6.2]: one pair is italic, two pairs are bold.
     `_` makes no emphasis inside a word. A mark with no partner is
     text.
  There are no headings, lists or HTML: `#`, `-` and `<b>` are text. A
  heading is the variant `title` (B30). A text over `markdown.MaxInput`
  (8192 B, the longest string of a surface [derived: `MaxLongText`]),
  or with more than `markdown.MaxRuns` = 256 runs [choice: each run is a label
  in each frame], shows as one plain run, exactly as written. The
  renderer draws one label for each run on each line (§7.2). The driver
  and a screen reader get the plain text: the text without its marks.
- mosey's own surfaces show facts with escapes, so that each fact shows
  exactly: the hosts list's names, the sessions list's names, the copy
  question and the passphrase prompt (§7.1, §7.4, §7.5). A host row and
  a session row bind the label's `Text` to `label`, the name escaped,
  and the action to `name`, the name as it is.
- `justify` is one of `start`, `center`, `end`, `spaceBetween`,
  `spaceAround`, `spaceEvenly` and `stretch` [S13, A2UI]. It follows
  CSS's `justify-content`, as A2UI's guide says [A2UI
  `basic_catalog_implementation_guide.md`]: `stretch` is `start` in a
  flex box, because a child grows by its `weight`. `weight` is a number
  or a binding.
- `align` places the children of a `Row`, a `Column` or a `List`
  across. It follows CSS's `align-items`, as A2UI's guide says. The
  default is `stretch`, as in A2UI v1.0 [D: Dan, 2026-12-28, B32 in
  `docs/plans/base-catalog-and-themes.md`]. It is first in the list, so
  an absent or unknown value reads as `stretch` (plan §3.1,
  `versioning.md` §8.2 rule 5).
  - `stretch` makes each child as wide across as its container: the
    container's least size across, or its widest child, if that is
    more. A `List` measures its widest shown row for this.
    A `Text` keeps its own size, at the start.
  - `start`, `center` and `end` keep each child's own size, at the
    start, the centre or the end across.
  mosey's own surfaces set `align`, so that their look does not change
  (B32): each `Column` and `List` sets `start`, and each `Row` sets
  `center`. The GUI harness checks these values on each of them and
  saves a screenshot of each (`scripts/gui-smoke.sh`).
- A `List` goes from the top and scrolls up and down, or with
  `direction` `horizontal` goes from the left and scrolls left and
  right. A row of a horizontal `List` is at most as wide as the list.
- **A `List` that has rows is never shorter than its first rows**, the
  theme's `control.list.min-rows` of them (1), or all of them when it
  has fewer. It is measured along its direction [D: Claude,
  2026-12-29: a `FileChooser` that shared its place with two other
  surfaces drew its `List` 0 px high, so no row showed and none could
  be pressed. One row is enough to use a `List`; more would cut the
  parts after it, such as the chooser's confirm `Button`, out of a
  small place]. A `Row` or a `Column` keeps this least length for each
  child that holds such a `List`, also inside a `Card` or a
  `FileChooser`, before it gives the other children their room. A
  child with a `weight` gets its share by weight, but at least its
  least length, and the others share the rest by weight [CSS Flexible
  Box Layout 1 §9.7: a child below its minimum is frozen at it]. So
  the children after a `List` get less room. What does not fit is cut
  where the surface ends, as for a surface taller than its share
  (§11). `view.Room` and `view.Shares` hold the arithmetic.
- `children` is a list of ids, or a template `{componentId, path}` over
  a list in the data model [A2UI]. A template binds each row's value,
  never its position (§10).
- An `action` has one of A2UI's two forms [A2UI `common_types.json`,
  `Action`]. The event form is a `name` in the id grammar of
  §4.1, and an optional `context`. A context value is a binding
  `{"@path": p}`, a call that gives a value (B24), or a literal. A
  call's calls count in `MaxCalls`, and so do those of `mosey_keys`. A
  literal is not null, and a literal
  object has no member whose name is `@` or starts with one `@`, as
  A2UI's `DynamicValue` says. The event's `userMessage` is a
  `DynamicString`: a literal, a binding or a call that gives a string,
  with the bounds of other calls. The client resolves it at the press
  from its copy of the data model, as a context value, and a call that
  fails stops the press. It goes to the owner as text in the action line
  (§5.4, §6). A resolved text over `MaxString` bytes sends nothing, and
  the client logs it. In a surface with an obscured `TextField`, no log
  shows it (§5.6) [D: Dan, 2026-12-30, B36].
- The `functionCall` form is one call, `{"functionCall": {"@call": …}}`,
  which the client runs at the press [A2UI `a2ui_protocol.md`, "Local
  actions"]. It can call any function of the set, as A2UI's schema
  permits; only `openUrl` does something. The press sends no event to
  the owner: A2UI sends an `action` message only for an event. `openUrl`
  goes only here, never in a value, a check or a context [A2UI
  `requiresUserActivation`]. A `Button`, a `FileChooser` and a key of
  `mosey_keys` take either form. The local layout's keys and Buttons
  take only local actions (§12), so a call there is refused.
- **`openUrl`** opens its `url` as a Ctrl+click on a terminal link opens
  it, by the same policy (`internal/gui/links`, terminal.md §6): http
  and https only, with no question first. A URL that the policy refuses
  opens nothing. moseygui runs the opener with the URL as one argument,
  never through a shell. The url resolves at the press, from the
  renderer's copy of the data model: a literal, a binding or a call
  that gives a string. A url that is not a string opens nothing. In a
  surface with an obscured `TextField`, the log does not show the URL
  (§5.6).
- A component has only `id`, `component`, `@catalogId`, `@metadata`
  and its properties (§7.0) [D: Dan, 2026-12-30, B36]:
  - **`@accessibility`** is a property of every component, A2UI's
    `AccessibilityAttributes`: `label` and `description`
    (`DynamicString`), `live` (`off`, `polite` or `assertive`) and
    `hidden` (`DynamicBoolean`). Any other member, or another `live`,
    is refused. moseygui resolves each member as the component's
    other properties. A label or a description that is not empty
    replaces the one that moseygui derives for the driver tree and
    AT-SPI. `hidden` true leaves the component and its children out of
    AT-SPI (`accessibility.md` §1, `driver.md` §5).
  - **`@metadata`** is A2UI's: an object with at most `extensions`, an
    object whose keys are identifiers, as createSurface's (§5.2). The
    JSON check holds it to the value rules, then drops it. It is not on
    the wire, and nothing draws it.
- An optional property with an enum value reads an unknown value as
  its default (`versioning.md` §8.2 rule 5).
- `Terminal` and `Surfaces` are only for the local layout. proto
  refuses them from the socket, and the client refuses them in every
  catalog 1 surface from the wire (§4.4). `Terminal` shows the terminal channel
  of the session's connection [G20 (2)] (§3.1).
- `TextField` is A2UI's basic catalog's `TextField`, in catalog v1 and
  the current protocol number [D: Dan, 2026-12-20]. A2UI makes `label`
  and `value` required, so they are critical here. `label` is the text
  in the empty field when the field has no `placeholder`. `value` binds the path where the renderer writes
  what the user types: A2UI's two-way binding. The renderer writes only
  to its own copy of the data model. A press resolves its context from
  that copy, so a `Button`'s context, or a key's in `mosey_keys`, carries
  the text when it binds the path [A2UI]. A literal `value`, or one that
  binds `/`, shows its text, and the user cannot edit it.
- The variants are `shortText`, one line, `obscured`, one line for a
  secret (§5.6), `longText`, text of several lines, and `number`, one
  line for a number [A2UI].
- **`placeholder`** is A2UI's: a `DynamicString`, the text in the empty
  field, in `control.field.placeholder` (§7.2). A field without one
  shows its label there, in the same colour, as before. A field with
  one shows its label above it, as a `Text` of the variant `body` in
  its own inset, because the placeholder takes the label's place
  [D: Dan, 2026-12-30, B36].
  `@checks` takes the place of v0.8's `validationRegexp`, which A2UI
  v1.0 does not have [A2UI v1.0 evolution guide].
- **A `number` field** takes only the characters of a number: the
  digits, `-`, `+`, `.`, `e` and `E`. A typed text or a paste with
  another character is refused whole. Its value is a string, as A2UI's
  `DynamicString` says, so the renderer writes the text, not a JSON
  number [A2UI basic catalog, `TextField.value`]. It writes the text
  only while the text is a number or is empty [§4.1 of
  `docs/plans/base-catalog-and-themes.md`]. A number is HTML's valid
  floating-point number, such as `-12.5`, `.5` or `1e3`, whose value is
  finite [HTML §2.3.4.3; A2UI's web renderer draws the field as
  `<input type=number>`]. While the text is no number, such as `1.` or
  `-`, the field shows it with an edge of `color.error` (§7.2), and the
  path keeps what the field wrote last. Before its first number, the
  path keeps the owner's value. A value from the owner that is no
  number shows with the same edge. A number from the owner shows in its
  JSON form, and the user edits that text.
- **The value of a `longText` field** is at most `MaxLongText` bytes.
  Every other string of a surface is at most `MaxString` bytes [D: Dan,
  2026-12-27]. A string of the data model can be longer than
  `MaxString` only at the path that the `value` of a `longText` field
  binds. In a template the field binds that path in each row. The field
  must be in the tree from `root`. The rule applies to each surface that
  a message or a diff makes. So an owner sends the field before a long
  value at its path, and removes the long value before the field. A
  path that had a `longText` field and now has none counts as a field
  that went (§4.1): the user's text there drops.
- The user types up to `MaxLongText` bytes into a `longText` field, and
  LF and TAB are text in it. A field of one line takes `MaxFieldText`
  bytes and no control character. A paste into a `longText` field has
  each CR LF made LF, as a textarea takes it [HTML §4.10.11]; a lone CR
  is refused with the paste.
- **A `longText` field** is a box of several lines [A2UI's guide:
  "Render as a multi-line text area"; §4.1 of
  `docs/plans/base-catalog-and-themes.md`]. Its text wraps at the box's
  width, and a tab draws to the next tab stop
  (`control.field.tab-size`, §7.2). The box is at least
  `control.field.long.lines` lines high and grows with its text, up to
  the room that its place gives. A text higher than that shows in the
  room and scrolls: with the wheel, and to the caret after each edit or
  move, and when the selection comes to the field. So the caret stays
  in view [D: Claude, 2026-12-29]. Enter adds a line; Ctrl+Enter, and
  every other key that the field does not take, goes on to
  `mosey_keys`; Tab moves to the next stop (§12). It has no input
  method's composition in v1 (plan §4.1).
- **The caret.** Every `TextField` has a caret and a selection, of one
  line and `longText` alike (B34 of
  `docs/plans/base-catalog-and-themes.md`) [D: Dan, 2026-12-29]. One
  edit model serves both. A typed text or a paste goes in at the caret,
  in the place of the selection. The keys:
  - ArrowLeft and ArrowRight move one character. Ctrl+ArrowLeft and
    Ctrl+ArrowRight move to the start of the word before and the end
    of the word after. A word is a run of letters, digits, marks and
    `_`.
  - Home and End move to the start and the end of the line as it
    draws. In a field of one line, that is the start and the end of
    the text. Ctrl+Home and Ctrl+End move to the start and the end of
    the text.
  - In a `longText` field, ArrowUp and ArrowDown move to the line above
    and below as it draws, and keep the x where the first of them
    started. From the first line, ArrowUp moves to the start; from the
    last, ArrowDown moves to the end. In a field of one line they are
    not the field's keys.
  - Shift with any of these moves selects. A move with no Shift drops
    the selection; ArrowLeft and ArrowRight then go to its start or its
    end.
  - Backspace and Delete remove the selection, or the character before
    or after the caret. With Ctrl they remove to the start or the end
    of the word.
  - Ctrl+A selects all. Ctrl+C copies the selection, and Ctrl+X cuts
    it. The local action `copy` (§12) does the same while a field has
    the keys. Ctrl+V pastes, as the local action `paste` does. In an
    obscured field, copy and cut do nothing (§5.6).

  A click puts the caret at the character nearest the point; with
  Shift it moves the caret there and keeps the other end of the
  selection. A drag selects from the press to the point. A double click
  selects a word, a run of spaces, or one other character. A triple
  click selects all. A field in a `List` is no stop yet (§12), so a
  click there only selects it, as before. Before the user's first move
  or edit, the caret is at the end of the text. A field of one line
  shows its text on one line that scrolls sideways to keep the caret in
  view.
- **A character** is a code point with the code points that stick to
  it: a combining mark (Unicode categories Mn, Me and Mc), a ZWJ
  (U+200D), and the code point after a ZWJ stick to the code point
  before them. Nothing sticks to an LF or a TAB. The caret never stops
  inside a character, and Backspace and Delete remove a whole character
  [D: Claude, 2026-12-29: a simple rule from Go's `unicode` tables, not
  Unicode's full grapheme rules, which need a new dependency].
- **The text of a field** is the renderer's own buffer (`secret.Entry`),
  not Gio's editor, so that the driver's keys, the key log and the wipe
  take one path. It is one array of the field's bound, which never
  grows. An edit in the middle moves the bytes after it inside that
  array, and zeroes the bytes that it frees. A move of the caret in a
  field that the user did not edit writes nothing: the path keeps the
  owner's value, and an action's edits do not have it.
- **The owner's update of an edited path.** A2UI says that
  `updateDataModel` replaces the value at its path, also one that the
  user edited, and the field shows the new value [A2UI]. mosey follows
  it with the write counts (§4.1) [D: Dan, 2026-12-23]. At the first
  edit of a path, the renderer keeps the number of the surface's last
  write. When a later state has a larger number at that path or at a
  parent of it, the renderer zeroes and drops the user's text there, and
  the field shows the owner's value. This also holds for a write of the
  same value and for a delete. So every owner write at a field's path
  wins. To clear a field after a wrong password, the owner writes `""`
  again. The user's text also drops when its field goes (§4.1).
- **Enter** in a `TextField` of one line does nothing by itself [D: Dan,
  2026-12-20]. A surface that wants Enter to submit binds Enter in
  `mosey_keys` (§12). In a `longText` field, Enter adds a line, so a
  surface binds Ctrl+Enter there to submit (plan §4.1).
- **Functions.** A dynamic value can call a function by name, A2UI's
  `{"@call": name, "args": {...}}`. The function set is fixed and is
  beside the catalog. Code never crosses the wire [D: Dan, 2026-12-26,
  B8 in `docs/plans/base-catalog-and-themes.md`]. The set is A2UI's
  basic set: `required`, `regex`, `length`, `numeric`, `email`, `and`,
  `or`, `not`, `formatString`, `formatNumber`, `formatCurrency`,
  `formatDate`, `pluralize` and `openUrl` (B9). Their codes are 1 to 14
  in that order, and their parameters' indexes go up from 1 in the order
  of `catalog.json`'s `functions` map. A2UI's system function `@index`
  has the code 15. It is not in `catalog.json`, and it takes no
  `catalogId` [A2UI `IndexSystemFunction`]. The client evaluates the
  functions (`internal/gui/checks`). The server only checks them.
  The client evaluates in the user's locale. moseygui's main reads it
  from LC_ALL, then each category's variable, then LANG, as POSIX does,
  and gives it down as a BCP 47 tag for each category
  (`userenv.Locale`). Each format function reads the category that
  POSIX names for it: `formatNumber` reads LC_NUMERIC, `formatCurrency`
  reads LC_MONETARY, and `pluralize` reads LC_MESSAGES, because its
  forms are text in the language of the messages. A locale that is
  empty, C, POSIX, or has no data in `golang.org/x/text` is en-US, as in
  A2UI's renderers. `formatDate` writes English names in v1 and reads no
  locale (B10).
- The format functions follow A2UI's renderers and their conformance
  cases. There are four differences. `formatCurrency` refuses a code
  that is not 3 ASCII letters (ISO 4217). A2UI writes such a code as
  text. `formatCurrency` puts the symbol before the amount in every
  locale, as en-US does: `x/text` has no CLDR currency patterns.
  Grouping always groups, also when the call gives no `grouping`:
  `x/text` has no CLDR minimum grouping digits. The digits are those of
  `x/text`'s CLDR data, which can be older than a browser's.
- The checks of a call are the same for a socket line and for the wire
  (`checkCall`). They refuse a name or a code that is not in the table;
  an argument that is not a parameter, or is not of its type; a missing
  required argument, and `length` or `numeric` with no `min` and no
  `max`; a call whose return type does not fit its place, for example
  `openUrl`, which gives nothing, in a `Text`; calls nested more than
  `MaxCallDepth` deep, or more than `MaxCallArgs` arguments; more than
  `MaxChecks` checks on one component, or more than `MaxCalls` calls in
  one surface; and a `regex` pattern that A2UI's regex dialect or its
  safety check refuses (`internal/ui/a2regex`). A literal argument is a
  string, a number or a boolean. A call's `catalogId` names one of the
  two catalogs (§7.0).
- A regex pattern is in A2UI's dialect, at most `MaxPattern` (256) code
  points [A2UI "regex"]. `a2regex` writes it in Go's RE2 syntax, which
  runs in linear time. mosey refuses two things that A2UI permits: a
  lookahead, because RE2 has none, and a pattern that compiles to more
  than `a2regex.MaxSize` instructions.
- A validation result fits where a boolean goes, and a boolean fits
  where a validation result goes, as A2UI coerces one to the other.
  Any value fits where a string goes, because A2UI converts a value to
  a string [A2UI "Type conversion"]. Only `@index` fits where a number
  goes.
- A check (`@checks`) is a condition, a binding or a call that gives a
  boolean, and an optional message [A2UI `CheckRule`]. `Button`,
  `TextField`, `CheckBox`, `Slider`, `ChoicePicker` and `DateTimeInput`
  take checks. The client evaluates them each time that the data
  changes (`internal/gui/checks`), with A2UI's coercion rules [A2UI
  "DynamicBoolean and CheckRule Coercion"]:
  - A check fails when its condition gives `false`, or a validation
    result whose `valid` is `false`. It also fails when its condition
    fails to evaluate.
  - The message of a failed check is the result's own message, else
    the check's message, else "Validation failed". Its severity is the
    result's, else `error`.
  - An input with a failed check of severity `error` is invalid. Its
    messages show under it, with the error edge (`color.error`,
    `control.field.error-edge`). A screen reader gets the state
    invalid-entry and the messages as the description. The driver tree
    gives them as `checks`.
  - A `Button` with a failed check of severity `error` is disabled. It
    takes no press and shows no message [A2UI web_core's `Button`].
  - A `Modal` opens only when its trigger is valid [A2UI's Flutter
    renderer].
- **No `Tree` component.** The two lists use `List`. If they look ugly,
  Dan reviews a `Tree` (Dan, 2026-12-11).
- The catalog id is `"https://github.com/danielbodart/mosey/catalog/v1"`
  in JSON, and 1 in the TLV. `docs/spec/catalog.json`, made from the
  Go table by a test, is its A2UI JSON Schema form [S13 §3.2].

### 7.0 The two catalogs

moseygui takes two catalogs [D: Dan, 2026-12-27, B25 and B26 in
`docs/plans/base-catalog-and-themes.md`]:

- mosey's catalog, `"https://github.com/danielbodart/mosey/catalog/v1"`.
- A2UI's basic catalog,
  `"https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"`
  [A2UI `catalogs/basic/v1/catalog.json`].

mosey's catalog restates the basic components and functions. It adds
mosey's own components: now `Terminal`, `Surfaces`, `ColorPicker`, `ProgressBar` and `FileChooser`. One surface can
mix the two catalogs, as A2UI permits [A2UI `a2ui_protocol.md`].

1. A surface names either id as its default in `catalogId`, or no
   default.
2. A component can name a catalog in `@catalogId`. A call can name one
   in `catalogId`. Each takes either id.
3. An item takes its own id first, then the default of its surface. An
   item with neither is refused. There is no fallback. The items of an
   `updateComponents` take the default of the surface that it changes.
4. A component of mosey's own is refused under the basic id.
5. Any other id is refused. A call with another id is refused with the
   code `INVALID_FUNCTION_CALL` (§5.3).
6. `Video` and `AudioPlayer` are refused under either id, with the
   message "is not supported yet" (B26).

The JSON check resolves each id. The wire carries the component and
function codes only. The codes are unique across the two catalogs, and
one implementation serves both. So the TLV does not change, and no
protocol number changes. Only proto and the local layout keep the
default of each surface, for the `updateComponents` that follow.

A2UI lets a renderer list its catalogs in `supportedCatalogIds`
[A2UI `renderer_capabilities.json`]. proto sends the list, mosey's id
first, in the capabilities line, the first line on each connection
(§5.4, B29). `catalog.json` names both ids in its `instructions`.

### 7.1 The stage-one surfaces: hosts and sessions

This is Dan's design of 2026-12-11. The two surfaces prove the UI work
with mosey's own data. Stage one makes no change to galley.

**The hosts list** is a local surface [G20 (1)]. It comes from this
machine, not from a far side.

- Its hosts are the literal names of the `Host` lines in `ssh_config`,
  and the hosts in the list `$XDG_STATE_HOME/mosey/hosts`
  (`userenv.Dirs.State`). A line with only patterns, such as `Host *`,
  gives no host. A name in both comes once.
- mosey adds to that list each host that it connected to. A later "add
  a machine" writes to it too.
- `localhost` comes first.
- A click on a host opens that host's sessions list. This is also true
  for `localhost`, so the code is the same for each host.
- **The hosts file** (`internal/hostlist`) is plain text: one host on
  each line, each line ended by `\n` (the last one may have none). An
  empty line is skipped. Each other line is a host that
  `sshconfig.ValidHost` takes: what a destination can be alone, with no
  user, no port and no `ssh://`, at most 255 bytes of UTF-8. So it has
  no space, no `@` and none of the shell's special characters, and does
  not start with `-`. A click connects to the name, so the name must be
  safe as a destination. The name shows as a label, so it must be UTF-8,
  as every UI string is (§4.2). A name that comes again counts once. One bad line, more
  than `MaxHostsFile` bytes or more than `MaxHostsNames` names refuse the
  whole file, as for the layout and the theme files. A refused file
  gives no names, and the log says why [D: Claude, 2026-12-13, Dan's
  standing call: the simplest form that a person can read and edit, with
  the checks of the other files]. `FuzzParse` checks the parser.
- **The add.** After the bootstrap of a session (the credential line is
  read), the client adds the destination's host to the file, if it is
  not there yet. `mosey localhost` adds nothing. A session whose
  command line has `-F`, `-J` or any `-o` adds nothing. These options
  can change where the name leads (a jump host, `ProxyCommand`,
  `HostName`, another config file). A click resolves the bare name from
  here with the default config
  [D: Claude, 2026-12-13, Dan's standing call: the list must not hold a
  name that leads to another machine; any `-o` is refused because a
  list of safe keys is harder to keep right]. `-l`, `-p` and `-i` do
  not stop the add: the list drops user and port. The name is the host as
  typed, without user and port (`sshconfig.DestinationHost`), because
  the `Host` lines match that name. The new name goes last. The oldest
  names, at the top, go until the file is within its bounds. The add
  writes a new file and renames it into place (mode 0600, directory
  0700). It leaves a refused file as it is. Two clients that add at
  the same moment can lose one add, and the next connect adds it again
  [D: Claude, 2026-12-13, Dan's standing call: a lock costs more than a
  host that shows one connect later]. A failed add is only logged.
- **The `Host` names** (`sshconfig.HostNames`) come from `~/.ssh/config`
  and the system file, with the files that they include, in order. A
  pattern with `*`, `?` or `!`, and a name that `ValidHost` refuses,
  give no host. Only `Host` lines count: a `Match` line names no host.
  The other lines are not checked here: `Resolve` checks them for the
  host that the user clicks. If one source fails, the list shows the
  other, and the log says why.
- **The order** is `localhost`, then the `Host` names, then the names
  of the file, each once.
- **One row for each host** [D: Dan, 2026-12-16: "collapse host
  entries so all aliases for the same host are on one line"]. moseygui
  resolves each name as a press starts it: `sshconfig.Resolve` with
  the config of a start (`app.SSHEnv`) and no options, not `ssh -G`.
  Names with the same destination share one row. The destination is
  the user, the host name and the port, as for the copy consent's
  remembered host (`bootstrap.md` §4.7.5), and also the `ProxyJump` and
  `ProxyCommand` [D: Claude, 2026-12-16, Dan's standing call: through
  another path, the same private address can be another machine, and a
  press uses only the first name]. So a name with another user, port
  or path is another row. `localhost` is this machine with no ssh, so
  no config applies to it: it is never resolved, and stays a row of its
  own. A name whose resolution fails is a row of its own too, and the
  log says why for the first 8 (a start to it fails the same way). The row's
  first name is its first in the order above. Only the first
  `tlv.MaxItems` names are resolved, and each config file is read once
  for all of them (`hosts.Rows`, `hosts.Resolver`).
- **The surface** (`internal/gui/hosts`) is a `List` (align `start`)
  over `/hosts`. Each row is a `Button` (variant `borderless`) whose
  label is a `Row` (align `center`) of two `Text`s: the row's first name, then its other names, each
  escaped (§7, B12), after
  " · " and with ", " between them, in the variant `caption`, which is
  dimmer. For example: "blade · blade.lan, b". Its action is `open`,
  with the context `{"host": name}`, where name is the first name,
  bound to the row's value (§10). It has the group `machines` and the
  label `hosts`. Its template is made with the socket's checks
  (`Remote` scope), and the whole surface, with its rows, then passes
  the client's checks (`Surfaces.With`). A press on it passes the
  check of §6 too.
  The rows past `MaxItems`, or past what fits in `MaxSurface`, do not
  show, and the log says how many hosts show.
- **What makes it local.** Its seq is the largest `uint64`, which proto
  never gives (§4.1), and moseygui does not show a remote surface with
  that seq [D: Claude, 2026-12-13, Dan's standing call: the far end of
  the seqs keeps the local surface apart with no new field]. Its one
  hop is this machine, measured: its host name, or the frame's unnamed
  mark when the name is unknown. Its frame comes from this machine's
  path, not the session's. moseygui knows the list by its own pointer,
  not by its seq, because a seq comes from the wire. So it has the local colour in a
  remote session too. A press on it goes to no socket. moseygui logs it
  (`hosts press host=`), and opens that host's sessions list.
- **When it shows.** The hosts list shows only on request [D: Dan,
  2026-12-16: "it should be an explicit command like --list at the
  command line"]. `moseygui` and `moseygui HOST` show no hosts list.
  `moseygui -list` shows the hosts list alone, with no session and no
  terminal window (`app.HostsFrontend`). In `mosey`, `-list` still
  prints the table of sessions (`bootstrap.md` §9.4). The hosts list is
  of this computer, so `moseygui -list` with a HOST or with ssh options
  is a usage error [D: Claude, 2026-12-16, Dan's standing call: an
  option that does nothing is a mistake to show, not to ignore]. When
  the user closes the hosts window, the process ends, and each sessions
  list that it opened ends with END. moseygui reads the two sources
  once, when `-list` starts. A host that mosey adds later shows in the
  next list [D: Claude, 2026-12-13, Dan's standing call: the list
  changes only when mosey connects to a new host].
- **Where it shows.** `moseygui -list` has no session window, so the
  hosts list and each sessions list get a native window of their own,
  as in `separate`, whatever the layout file says [D: Claude,
  2026-12-16, Dan's standing call: the one place that exists with no
  session window]. The hosts window has the app_id `mosey.machines`,
  and the window manager places it (§11). The layout's keys still
  apply.

**The sessions list** belongs to the host's server.

- That host's server owns the surface. It sends it on a connection with
  no terminal (§3.7, G20 (2)). So a real remote owner uses the wire,
  the frame and the hop chain.
- **proto owns it** [D: Dan, 2026-12-13]: the proto of the host's
  sessions session (`server.md` §2.16). It builds the surface as a Go
  value, from the spawner's records, and writes its one hop, this host,
  measured (§8). It has the seq 1, the group `sessions` and the label
  `sessions`.
- **The records** [D: Dan, 2026-12-13] are the minimal set: each
  session's name, state (`new`, `attached` or `detached`) and start
  time, oldest first, at most `MaxSessionRecords` (`server.md` §3.3).
  The spawner reads them as `mosey -list` does (`bootstrap.md` §9.4),
  every `SessionsPoll`, and sends them again when they change.
- **The surface** has a fixed row "New session" [D: Dan, 2026-12-16,
  option C]. It shows also when the host has no sessions. The surface
  is a `Column` (align `start`) of two parts. The first is the fixed row: a `Button`
  (variant `borderless`) with the action `new` and no context. The
  second is a `List` over `/sessions`, with the weight 1 and align
  `start` [D: Claude,
  2026-12-16, Dan's standing call: the simplest shape that keeps the
  row in view while the list scrolls]. Each row is a `Button`
  (variant `borderless`) whose label is a `Row` (`spaceBetween`, align
  `center`) of the
  session's name, escaped (§7), as a `Text` and its state as a `Text` of variant
  `chip`, a small label on a fill of its own [D: Dan, 2026-12-16,
  step 25: the mockup's chip, kept in catalog v1; an older moseygui reads `chip` as `body`,
  `versioning.md` §8.2 rule 5]. Its action is `attach`, with the context
  `{"session": name}`, bound to the row's value (§10). The rows past
  `tlv.MaxItems`, or past what fits in `MaxSurface`, do not show, and
  proto logs how many show. proto holds the whole surface to the
  client's checks before it sends it.
- **The shape is a rule for moseygui** [D: Claude, 2026-12-16, Dan's
  standing call: `refuse` means that the host shows no window of its
  own]. The connection gets `ui` with no grant, also from a host whose
  `MoseyForwardUI` is `refuse` (§3.4). On a compromised host proto is
  the attacker's. So moseygui draws a sessions connection's surface only
  if it has exactly the shape above (`sessionsui.Check`):
  - the group `sessions`, the label `sessions`, no `sendDataModel` and
    no frame-off;
  - the components of the shape, the same in each property, `align`
    too (B32): the `Column`, the New session `Button` (action `new`, no context) with
    its `Text` "New session", the `List` of weight 1 over `/sessions`,
    and the row `Button` (action `attach`, context
    `{"session": name}`) with its `Row` of the name `Text` and the
    `chip` state `Text`;
  - the data model `{"sessions": [...]}` alone. Each row is an object
    of a `name`, a `label` and a `state` alone. The name passes
    `bootstrap.ValidSessionName`. The label is the name escaped
    (`sessionsui.Row`). The state is `new`, `attached` or `detached`.

  moseygui ignores the surface's `mosey_keys`: a host cannot bind a key
  on the list. It drops any other surface, and logs the first drop of
  each list (`sessions list of HOST dropped: ...`). The window then
  shows nothing from it. proto and moseygui share one definition of the
  shape (`internal/ui/sessionsui`), and proto holds its list to the same
  check before it sends it.
- **A press** on a row reaches proto on the UI event stream (§6). proto
  only logs it. The connection and the list stay.
- The surface shows its frame. The frame-off rule of §13 stays strict,
  so a remote sessions list cannot switch its frame off. A thin `line`
  frame is good.
- **The client** (`client.DialSessions`) bootstraps the host over SSH
  as for a session, with the probe, and the line `!attach=sessions`. It
  does not forward the agent: a sessions session has no shell to use it.
  A host with no mosey gets D7's copy as `mosey DEST` does
  (`bootstrap.md` §4.7.1): the same probe, consent and upload
  [D: Dan, 2026-12-14]. moseygui asks the question as `moseygui DEST`
  does: on the terminal, or with no terminal as a surface (§7.4). It dials with a
  hello of `ui` alone, and runs the UI's SSP endpoint with the painter.
  A press goes out on the UI event stream, under the bound of §6.
  When the connection fails, the list goes, and the log says why. A
  click on the host opens it again. There is no R3 reconnect for it
  [D: Claude, 2026-12-13, Dan's standing call: the simplest form; a
  list that a click opens again loses nothing].
- **In moseygui.** A click on a host of the hosts list opens that
  host's sessions connection, once for each host: a second click while
  one is open or opening does nothing. The list gets a window of its own,
  with the app_id `mosey.sessions` (§11). moseygui keys it by a local
  seq of its own, below the hosts list's (`hosts.Seq` − 1 − n for the
  n-th list opened, from 0), because each connection's seqs start at 1
  and the base session's seqs come from the wire [D: Claude, 2026-12-13,
  Dan's standing call: the far end of the seqs keeps the lists apart, as
  for the hosts list]. A seq is never given twice, so one moseygui opens
  at most 64 lists in its life, and logs a click past that [D: Claude,
  2026-12-13, Dan's standing call: far more hosts than one person clicks
  in one window]. Its frame takes the path of its own connection:
  this machine, then the host as the user clicked it (§3.7, §13). A
  press on it goes to that connection.
- **Closing a list.** When the user closes a list's window (`separate`,
  §11), moseygui ends its connection with END, so the sessions session
  ends at once. A new click on the host then opens a new list, with a
  new seq. When the hosts window closes, moseygui ends every list's
  connection the same way, and waits for each, before it exits [D:
  Claude, 2026-12-14, Dan's standing call: a list that cannot come back
  and a session that waits `JumpIdle` are both worse].
- **A press opens a new window** [D: Dan, 2026-12-16, option C]. A
  press on a session opens a new window that attaches to it. A press
  on "New session" opens a new window with a new session. Each new
  window makes its own SSH login and its own agent approval, as any
  start does.
- **How moseygui opens it** [D: Claude, 2026-12-16, Dan's standing
  call: the existing flags of `mosey`, and one action name for each
  row]. moseygui acts on the press itself, by its action name, and on
  no other name. It starts a new moseygui process, as a new window
  does (§12, `newWindow`), and does not wait for it:
  - `attach`: `moseygui -s NAME HOST`. The new window attaches to the
    session NAME, or takes it over (D26).
  - `new`: `moseygui -new HOST`. The new window starts a new session
    with a generated name. `-new HOST` is used, not a plain HOST: a
    plain HOST resumes a detached session (`bootstrap.md` §2).

  HOST is the host of the list, as the user clicked it in the hosts
  list. The sessions connection does not
  change: it has no forwarding and no agent. There is no change to a
  wire format, a protocol number or the trust model.
- **The words on the command line.** NAME comes from the wire, so
  moseygui holds it to the session name grammar
  (`bootstrap.ValidSessionName`, `bootstrap.md` §6.2) before it uses
  it. HOST must pass `sshconfig.ValidHost`. Neither can then start
  with `-`, so mosey cannot read either as an option, and no `--` goes
  before HOST [D: Claude, 2026-12-16, Dan's standing call: the checks
  already keep every word from being an option]. moseygui refuses a
  press that fails a check, opens no window, and logs why (`opening a
  window from the sessions list of HOST: ...`) (`internal/gui/newwindow`).

**Placement** uses the groups of G20 (8): the hosts list has the group
`machines`, and each sessions list has the group `sessions` (§11).

- On a phone, the two surfaces stack.
- On a desktop, they are separate windows, or one sidebar window. Learn
  which with use (Dan uses PaperWM).
- **The look** follows herdr's `agents` sidebar: a 268 dp sidebar
  (S9 FINDINGS §1), with the machines at the top and the sessions
  grouped under them. Keep it simple.

**Not in stage one:** "add a machine". It needs text input and the
host-key flow (`docs/plans/gui-and-platforms.md` §3.7, the startup
screen).

**Later:** a "slick" form, in which the sessions list is data in the
mosey protocol and the whole UI is local. Its wire form is open. Dan: a
local look needs a data connection behind the scenes, with the whole UI
local; a remote surface exercises the remote UI.

### 7.2 The theme

Styling is local only. A surface never sends a colour or a size. It
names only a `variant` (§7). The renderer maps each component and
variant to tokens of the theme. For example, a `Button` with the
variant `primary` uses the button's primary tokens. The map:

| component, variant | tokens |
|---|---|
| the text of the surfaces, the frames and the title bar | the font `font.ui.family` |
| `Text` `body` | `typography.body.size`, `typography.body.weight` |
| `Text` `caption` | `typography.caption.size`, `typography.caption.weight` |
| `Text` `title` | `typography.title.size`, `typography.title.weight` |
| `Text` `chip` | the caption's size and weight, text `color.on-surface-variant`, on a fill `color.surface-container-high` with the corner `radius.chip`; the space round its text `chip.padding.x` and `.y` |
| `Text`, colour | `color.on-surface`; in a `Button`, that button's text colour |
| `Text` `caption`, colour | `color.on-surface-variant`, which is dimmer; in a `default` or `primary` `Button`, that button's text colour |
| `Text` and `Button`, space round them | `spacing.pad` |
| `Text` bold run | the heavier of the variant's weight and `typography.strong.weight` |
| `Text` italic run | the italic style of the variant's font |
| `Text` code run | `font.terminal.family`, in the colour of the `Text`, on a fill `code.fill` with the corner `radius.code`; the space at its sides `code.padding.x` and above and below `code.padding.y` |
| `Button` `default` | fill `color.secondary-container`, edge `color.outline`, text `color.on-secondary-container`, corner `radius.button` |
| `Button` `primary` | fill `color.primary`, text `color.on-primary`, corner `radius.button` |
| `Button` `default` and `primary` | the space round the label `control.padding.button.x` and `.y`; under the pointer, the fill goes `state.button.hover` toward white |
| `Button` `borderless` | a row: no fill, text `color.on-surface`, least height `size.row`, corner `radius.row`, the space round the label `control.padding.row.x` and `.y`; selected, `color.focus` at `state.selected.alpha`; under the pointer, at `state.hover.alpha` |
| `Button` with a failed check | the whole button at `state.disabled.alpha` |
| an input with a failed check | each message under it as a `Text` `caption`, `spacing.gap` below the input: an error in `color.error`, a warning or an info in the caption's colour. An error gives the input the error edge: a `TextField` and a `DateTimeInput` the edge of a `number` field, any other input an edge of `control.field.error-edge` in `color.error` round it, with the corner `radius.button` |
| `TextField` | edge `color.outline`, corner `radius.button`, the space round the text `control.padding.field.x` and `.y`; a `number` field whose text is no number has an edge of `control.field.error-edge` in `color.error`, inside the focus ring; a `longText` field is at least `control.field.long.lines` lines of the body text high, with tab stops every `control.field.tab-size` characters; the text in the empty field, its placeholder or else its label, in `control.field.placeholder` (the caption's colour), and with a placeholder the label above the field in the body text [D: Dan, 2026-12-30, B36]; while the field is selected, a caret in the body text's colour, `control.field.caret` times the line's height wide (at least a pixel), and its selected text on a fill of `control.field.selection`; the eye is a square of `typography.line-height` times the text size, with the icon `visibility` while the text is hidden and `visibilityOff` while it shows, in the caption's colour |
| `Image` | a box of the variant: a square of `image.icon.size`, `image.avatar.size` (a circle), `image.small.size` or `image.medium.size` (`mediumFeature`); `largeFeature` the width of its place at the picture's aspect, at most `image.large.height` tall; `header` the width of its place and `image.header.height`. In a place with no bound on its width, as a horizontal `List`, the last two take the picture's width at their height. In a larger place the box stays, at the top left. `spacing.pad` round it |
| `Icon` | a square of `icon.size`; a name from the set `icon.set`; the colour of a `Text` `body` there, so in a `Button` that button's text colour; `spacing.pad` round it |
| `Card` | `card.shape` `filled`: a fill of `color.surface-container-high`; `outlined`: an edge of `border.edge` in `color.outline-variant` and no fill; the corner `radius.card`; the space round its child `card.padding.x` and `.y`. A fill goes over what is under the card, so a card in a card stays distinct. No shadow in v1 |
| `Divider` | a line of `divider.thickness` in `color.outline-variant`, as long as its place; `spacing.pad` round it |
| `CheckBox` | `control.checkbox.shape` `box`: a square of `control.checkbox.size` with the corner `radius.checkbox`; checked, a fill of `color.primary` with the icon `check` of `icon.set` in `color.on-primary`; clear, an edge of `control.checkbox.edge` in `color.on-surface-variant` and no fill. `switch`: a track of `control.switch.width` by `control.switch.height` with round ends and a round thumb `control.switch.inset` inside it; checked, `color.primary` with the thumb `color.on-primary` at the end; clear, `color.secondary-container` in an edge of `border.edge` in `color.outline`, with the thumb `color.on-surface-variant` at the start. The label is a `Text` `body`, `control.checkbox.gap` after the control. Selected, a ring of `border.focus` in `color.focus` round the control. `spacing.pad` round it |
| `ChoicePicker` | the width of its place; the label a `Text` `body`; `choice.gap` between its parts and between its options. The filter field as a `TextField`, with the icon `search`. `choice.list.shape` `marks`: each option a mark and its label as a `CheckBox`'s; for `multipleSelection` the `CheckBox`'s box, whatever `control.checkbox.shape` is; for `mutuallyExclusive` a circle of `control.checkbox.size` with an edge of `control.checkbox.edge`, in `color.primary` with a dot of `choice.radio.dot` in `color.primary` when chosen, in `color.on-surface-variant` when not. `choice.chips.shape` `outlined`: each option a chip of `choice.chip.height` with `choice.chip.padding` at its sides and the corner `radius.choice-chip`; chosen, a fill of `color.secondary-container` with the icon `check` and the text in `color.on-secondary-container`; not chosen, an edge of `border.edge` in `color.outline` and the text in `color.on-surface-variant`. Selected, a ring of `border.focus` in `color.focus` round the option that the keys act on, or round the filter field while the keys type into it. `spacing.pad` round it |
| `Modal` | its trigger where it is. Open (`modal.shape` `dialog`): a scrim of `color.scrim` over the surface's panel below its frame; on it, in the centre, a dialog of `modal.min-width` to `modal.max-width`, at least `modal.margin` from the panel's edge, with a fill of `modal.fill` over the panel, the corner `radius.modal` and an edge of `border.edge` in `color.outline-variant`; `modal.padding` inside the edge, a close button of `modal.close.size` at the top right with the icon `close` of `icon.size` in `color.on-surface-variant`, a circle of `theme.HoverTint` under the pointer, and the content below it. Selected, a ring of `border.focus` in `color.focus` round the close button, or round the trigger when the `Modal` is its own stop |
| `Tabs` | the width of its place; a strip of the titles from the left, in rows of `tabs.height` that wrap at the width, each title a `Text` `body` with `tabs.padding` at its sides; `tabs.gap` below it, the active tab's child. `tabs.shape` `underline`: a line of `border.edge` in `color.outline-variant` along the strip's bottom, the active title in `color.primary` over a line of `tabs.indicator` in `color.primary`; `pill`: the active title in `color.on-secondary-container` on a fill of `color.secondary-container` with the corner `radius.tabs`; `segmented`: an edge of `border.edge` in `color.outline` round each row, with the corner `radius.tabs` and a line between two titles, the active one as a pill's. Other titles in `color.on-surface-variant`. Selected, a ring of `border.focus` in `color.focus` inside the active title. `spacing.pad` round the strip |
| `DateTimeInput` | the width of its place; the label a `Text` `body`, then `control.date.gap`, then the field as a `TextField`: each part a `Text` `body`, the letters of an empty part in the caption's colour; selected, a fill of `state.selected.alpha` of `color.focus` behind the part under the cursor; a value that it does not write has the error edge of a `number` field. With a date, `control.date.gap` below the field, then the grid: 7 cells of `control.date.cell` across, or less in a narrow place; a row of the month and year as a `Text` `body` with the icons `arrowBack` and `arrowForward` at its ends, half a cell high; a row of the day names as a `Text` `caption`; the days as a `Text` `body` in `color.on-surface`; the chosen day on a circle of `color.primary` in `color.on-primary`; today in a ring of `border.edge` in `color.primary`; a day out of the range in `color.on-surface` at `control.date.disabled`. `spacing.pad` round it |
| `Slider` | the width of its place; the label a `Text` `body`, with the value as a `Text` `caption` at the end of its line, at least `control.slider.gap` after the label; under it a track of `control.slider.track` with round ends, `color.primary` up to the thumb and `color.secondary-container` after it; a round thumb of `control.slider.thumb` in `color.primary`, whose centre stays half its width inside the ends. Selected, a ring of `border.focus` in `color.focus` round the thumb. `spacing.pad` round it |
| `ColorPicker` | the width of its place; the label a `Text` `body`, then `control.colour.gap`, then a swatch of the colour, the width of its place and `control.colour.swatch` high, with the corner `radius.swatch` and an edge of `border.edge` in `color.outline`; a value that is no colour draws no fill, with the error edge of a `number` field. `spacing.pad` round these; below them its parts, each as a `Slider` or a `TextField` draws, a slider's value as CSS Color 4 writes `oklch()` (`72.3%`, `0.123`, `145.2°`) |
| `ProgressBar` | the width of its place; a track of `control.progress.track` with the corner `radius.progress` in `color.secondary-container`; on it, cut to the track, the fill in `color.primary`. `indeterminate`: a fill of `control.progress.share` of the track that slides across it once in each `control.progress.cycle`, coming in at the start and going out at the end. `spacing.pad` round it |
| `FileChooser` | the width of its place, at most `control.file.height` high; its parts in a column, each drawn as its kind: the directory a `Text` `body`, the `List` of `borderless` rows, which takes the height that the others leave, and at least `control.list.min-rows` rows, each row an `Icon` and a `Text` `body`, the name field a `TextField`, and the confirm `Button` `primary` |
| a surface's panel | `color.surface-container` over `color.surface` |
| a surface without the focus | an edge of `border.edge` in `color.outline-variant` |
| the surface with the focus | a ring of `border.focus` in `color.focus`, and a glow of `effect.glow.steps` rings of `color.focus` in the gap, the first at `effect.glow.alpha` |
| the space between the surfaces of one place | `spacing.gap` |
| a surface in a combined window | the corner `radius.window` |
| the terminal | the font `font.terminal.family`; `terminal.foreground`, `terminal.background`, `terminal.cursor`, `terminal.selection`, `terminal.match`, `terminal.ansi.0` to `terminal.ansi.15` |
| the title bar's text | the top line `bar.text` at `bar.title-weight`, the second line `bar.text-dim` at `bar.subtitle-weight`, both `bar.text-size`; `bar.padding` above and below them |
| a bell | the bar goes `bar.bell-flash` toward `bar.text` for `bar.bell-time` |
| the terminal's margins and lines | `terminal.side-pad` left and right of the cells; an underline, a strike and a line cursor `terminal.line-ratio` of the cell's height; a curly underline `terminal.curl-height` of the cell's height above and below its middle |
| the search bar | "wrapped" shows for `history.wrap-show` |
| the right-click menu | on `terminal.selection`: an edge of `menu.edge-width` in `menu.edge`, a shadow `menu.shadow-offset` edges down in `menu.shadow`, a row under the pointer `menu.hover`, a shortcut the text at `menu.shortcut-alpha`; a margin of `menu.padding` and rows of `menu.row-height` cell heights, and a gap of `menu.gap` cells before a shortcut |
| the window buttons | a square of `bar.button.box`, `bar.button.gap` apart, `bar.button.inset` from the window's edge; in it a `bar.button.shape` of `bar.button.circle`, white at `bar.button.fill`, at `bar.button.hover` under the pointer and at `bar.button.press` while pressed; the icon's line `bar.button.stroke` in `bar.text` |
| a trust colour (§13) | root `trust.root`, container `trust.container` and remote `trust.remote` are accents: the colour is the accent at the OKLCH lightness `trust.lightness` and at `trust.chroma` of its chroma; local is `trust.local` as it is |
| a surface's frame (§13) | on its trust colour: text `frame.text`, a dimmed piece `frame.text-dim`, both `frame.text-size`, with `frame.padding.x` and `.y` round it; the status dot `frame.dot.size`, `frame.dot.gap` before the text, the trust colour `frame.dot.mix` of the way to `frame.text`; without the focus, the trust colour `frame.dim` of the way to `frame.panel`; the title bar without the focus too |
| the program status mark | a circle of `status.size`, `status.gap` before the text, lines of `status.stroke`; done `status.ok`; an error or a block `status.error` with a "×" or a "!" in `status.glyph`; a spinner of `status.spinner-steps` spokes that turns once in each `status.spinner-turn` and fades by `status.spinner-fade`; a progress ring on a track of white at `status.track` |

- **The tint** of a row is `color.focus` at 12% [D: Claude, 2026-12-16:
  the mockup's tint]. It follows `color.focus`, so a file that changes
  the focus colour changes the tint too.
- **A padding** is a `number`: a multiple of `spacing.pad`. So a file
  that changes `spacing.pad` changes each padding too.
- **The ranges of the numbers:** an alpha or a strength is 0 to 1;
  `effect.glow.steps` is a whole number from 1 to 32;
  `control.list.min-rows` is a whole number from 1 to 16; a padding is
  0 to 16; `typography.line-height` and `menu.row-height` are 1 to 4;
  `menu.padding` is 0 to 4; `menu.gap` is a whole number from 0 to 16;
  `menu.shadow-offset` is 0 to 16; `terminal.line-ratio` and
  `terminal.curl-height` are 0 to 0.5; `status.spinner-steps` is a
  whole number from 2 to 60 [choice].
- **The ranges of the durations:** `bar.bell-time` is less than the
  least gap between two flashes, 500 ms, so that a flash ends before
  the next one starts [derived: `bell.MinGap`];
  `status.spinner-turn` is 100 ms to 10 s [choice].
- **The focus colour** is never red, blue or purple, because these are
  trust colours of the frame (§13). The built-in one is mint. So
  `color.primary` names `color.focus`, not a purple [D: Dan,
  2026-12-16].
- **The panel** is a little translucent: `color.surface-container` has
  an alpha below 1. moseygui draws it over `color.surface`, because its
  windows are opaque.
- **A native window has square corners.** The window manager rounds
  them, if it does so for other windows [D: Dan, 2026-12-16: "Lets
  just leave it to the window manager"]. moseygui does not make its
  windows transparent. Only the surfaces in a combined window have
  rounded corners from moseygui. GNOME's mutter draws no frame for a
  Wayland window (GTK apps round their own), so on GNOME moseygui
  windows are square. Dan kept this choice after he knew it.
- An unknown variant reads as the first one in its row of §7
  (`versioning.md` §8.2 rule 5).
- **The fonts.** `font.ui.family` and `font.terminal.family` are both
  JetBrains Mono, the font inside moseygui, so nothing looks different
  (B14). moseygui does not read the UI font of the OS yet: for
  `system-ui` it asks Gio for its generic `sans-serif`.
- **The frame, the title bar and the status mark** are in the theme
  (B15). The only `bar.button.shape` is `circle`, the shape that
  moseygui draws. A native look adds its shapes with their drawing.
  `card.shape` is `filled` or `outlined`. `control.checkbox.shape` is
  `box` or `switch`, and the built-in theme draws a `box`.
  `modal.shape` is `dialog` only: a native look adds its own, such as
  the bottom sheet that A2UI's guide gives for a phone, with its
  drawing, and the scrim stays inside the surface's panel (B6). The
  closed-enum type also names the icon set: `icon.set` is the name of
  a set in the registry of `internal/gui/icons`, and v1 has only
  `material-symbols`. A native look adds its set to both. The
  white bar has no tokens of its own: it is the terminal's colours,
  reversed.
- **The trust colours** are the `trust.*` group of the same file (B16).
  There is no second file. The parser does not check that the trust
  colours stay different. The boundary is elsewhere: the catalog, the
  theme and the functions are defined on the client. A remote owner
  sends only data, never a colour. A surface still names only a
  variant. So a user's own file can change the trust colours, and no
  surface can [D: Dan, 2026-12-26, B16: a second file in the same
  directory with the same owner is theatre].
- `internal/gui/theme` holds the built-in theme, the parser and the
  map. A `theme.Theme` holds each token of the map, resolved. It never
  changes in place: a changed file gives a new one.

- **The file** is `theme.json` in the user's config directory
  (`$XDG_CONFIG_HOME/mosey`, else `~/.config/mosey`).
- **The format** is the JSON format of the W3C Design Tokens Community
  Group. The colour tokens have the names of Material Design 3, for
  example `color.primary`, `color.on-primary` and `color.surface`.
- It holds the colours, the sizes, the spacing, the radii and the
  fonts, on one scale, as the Tailwind-like scale of herdr and GPUI
  does (S9 FINDINGS §3.1).
- **The subset:** values, references to other tokens, and groups. There
  are no expressions and no selectors. A file with another part is
  refused. So is a reference to a token that does not exist, or a
  cycle of references.
  - A group or a token has only `$type` and `$description`, and a token
    its `$value`. `$ref`, `$extends`, `$extensions`, `$deprecated` and
    every other `$` member are another part, and are refused.
  - The types are `color`, `dimension`, `fontWeight`, `number`,
    `duration`, `fontFamily` and `shape`. Another type is refused [D:
    Claude, 2026-12-13, Dan's standing call: moseygui draws only with
    these].
  - A colour is sRGB only: the object `{colorSpace: "srgb",
    components, alpha, hex}` of the format, or the string `"#rrggbb"`
    or `"#rrggbbaa"` of its earlier drafts. A dimension is `{value,
    unit}` with the unit `px` or `rem` (16 px), or the string `"14px"`
    or `"0.875rem"`. A px is a Gio dp, or an sp for a font size [D:
    Claude, 2026-12-13, Dan's standing call: tools still write the
    strings, and a person types them].
    moseygui draws text at most `MaxTextPx` pixels high, after the
    display scale: a larger font size draws at that size [D: Claude,
    2026-12-13, Dan's standing call: Gio's shaper panics at 1024 px,
    and the scale is not known when the file is read].
  - A `number` is a JSON number. Each token of the map that is a
    `number` has its own range. A value outside it is refused.
  - A `duration` is `{value, unit}` with the unit `ms` or `s`, or the
    string `"150ms"` or `"0.15s"`. It is from 0 to `MaxThemeDuration`.
  - A `fontFamily` is one name as a string. A list of names is refused,
    because moseygui has its own fallback. The name `system-ui` is the
    UI font of the OS. A name is printable ASCII, with no space at
    either end, and at most `MaxThemeFamily` long. It has no `,`, no
    quote and no backslash, because Gio reads those as a list of names.
  - A `shape` is moseygui's own type. It is not in the format: it is a
    subset extension, as the `"#rrggbb"` strings are [D: Dan,
    2026-12-26, B15: every drawing value is a token, and a native look
    changes the shape of a control]. Its value is one name of `a`–`z`,
    `0`–`9` and `-`. Each token of the map that is a `shape` has its
    own closed set of names. A name outside the set is refused.
  - A reference is the whole `$value`, `"{group.token}"`. A token that
    names another token takes its type. If the token has a type too,
    the two types must be the same.
  - A token cannot also be a group: a file's `spacing.pad.x` over the
    built-in `spacing.pad` is refused. A name of the map with another
    type is refused. A token of the file that is not in the map is
    allowed, for its references.
  - A duplicate name in one object is refused. So is a name that is
    empty, starts with `$`, or has `{`, `}`, `.` or a byte outside
    printable ASCII [D: Claude, 2026-12-13, Dan's standing call: the
    white bar shows the path of a refused token].
  - The bounds of §15 (`MaxThemeFile` and the others) are held before
    the parts that pass them are kept.
- **The built-in theme** is a Go value of the same structure: a set of
  tokens by path, some of them references [D: Claude, 2026-12-13,
  Dan's standing call: a set by path is what a file gives once its
  groups are walked]. The terminal keeps Dracula (G6): Dracula's
  palette (`dracula.*`) and the terminal palette. The surfaces have
  direction B, "Shell", the mockup that Dan chose [D: Dan, 2026-12-16]:
  the palette `shell.*` (ink `#0d0f14`, text `#e4e6eb`, dim text
  `#9aa0ab`, mint `#5fe3b8`), a panel `#14161d` at 94%, edges of white
  at 14% and 7%, the gap 12 px, the row 44 px, the corners 14 px for a
  window, 10 px for a row, 9 px for a button and 6 px for a chip, the
  ring 2 px and the edge 1 px. The scale is `spacing.1` to `spacing.4`
  (4 px steps). The tokens of the map name the palette and the scale,
  so a file that changes `shell.mint` changes `color.focus` and
  `color.primary` too. The file overrides it token by token (G6).
  The palettes (`palette.go`) are raw values by their sources' names:
  `dracula.*`, `shell.*` and `adwaita.*`, libadwaita's accents, its
  dark header bar grey and its green 3. The look (`shell.go`) names
  them. A later native look is another look over the same palettes or
  its own (B14).
- **Why a file in a format of its own.** Gio has no style format:
  `material.Theme` is a Go struct. The Go team's frozen
  `golang.org/x/exp/shiny/widget/theme` is also only a Go struct.
- **A watch.** moseygui watches the file, as it watches the layout file
  (§11), and applies a change at once. A refused file keeps the theme
  that moseygui shows. moseygui shows the error in the white bar and
  logs it.
  - One watch holds both files. It does not say which file changed, so
    moseygui reads both again. A theme equal to the one that shows
    draws nothing new.
  - The terminal draws with the new colours at once. The colours that
    the client reported to the server (G7) are those of the theme at
    start, since the client asks for them once (`bootstrap.md`
    §6.2.1). So until the next start, a program's OSC 10, 11 or 4
    query gets the colours of the start [D: Claude, 2026-12-13, Dan's
    standing call: a new report on each change would change the attach,
    and a change of the terminal's colours is rare].
- **The parser** has a fuzz target. The file is the user's own, but the
  parser must refuse bad input with no change of state (AGENTS.md).

### 7.3 The renderer

moseygui draws catalog v1 in two parts. `internal/gui/view` turns one
surface into a tree of nodes: each binding resolved against the data
model, each template grown into its rows, each `Button`'s action
resolved into the event that a press sends (§6). The renderer in
`cmd/moseygui` only walks the tree with Gio. It is spike S13's renderer,
written again. The rules of the tree:

- **A bound on the tree.** A template in a template grows one subtree
  for each row of each list. So a surface within `MaxSurface` can ask
  for millions of nodes. `view.Build` stops at `MaxNodes`, and moseygui
  logs it. The rows past the bound do not show.
- **The work of a frame.** A surface never changes in place, so
  moseygui builds its tree once, when the surface first shows, not in
  each frame. A node with no room is not drawn, and no node is larger
  than its constraints. So the work of a frame follows what shows, not
  how many nodes the surfaces hold [D: Claude, 2026-12-13, Dan's
  standing call: a surface near `MaxNodes` takes milliseconds to build,
  and the terminal draws many frames a second].
- **Frames for a slide.** An indeterminate `ProgressBar` is the one
  node that moves by itself. The renderer asks Gio for its next frame
  only at the end of a frame, from where that frame placed the bars:
  a bar that a `List` did not show, or that is outside its surface's
  panel or the window, places nothing that counts. A bar that a frame
  only measures asks for nothing. The next frame is when a fill has
  moved one pixel. A minimised window asks for none, and Gio draws a
  hidden window no frame. Under the driver no bar slides. The key log
  says how many sliding bars show, when that changes: `surface
  progress window= sliding=`.
- **Missing parts.** A reference that names no component draws nothing
  [A2UI]. A binding that finds no value reads as empty text, and as
  null in an action's context.
- **Text of a value.** A string shows as it is. A number or a boolean
  shows in its JSON form. A null, a list or an object shows as empty
  text [D: Claude, 2026-12-13, Dan's standing call: a list or an object
  has no one text, and the owner binds the member it means].
- **An enum property that is absent** reads as its first value in the
  catalog: `start`, `stretch`, `body`, `default` or `bar` (`versioning.md` §8.2
  rule 5).
- **A weight** that is not a number above 0 gives no weight: the node
  takes its own size. A weight above `MaxWeight` reads as `MaxWeight`.
- **`Terminal` and `Surfaces`** draw only in the local layout, also if
  a slip lets one into another surface (§7).
- **The look** comes from the theme (§7.2), in the terminal's font
  (G6). The built-in theme is direction B: a `primary` button is mint,
  a `default` one has a faint fill and an edge, and a `borderless` one
  is a row with no fill.
- **Rows and space.** A `borderless` `Button` is a row: it takes the
  width, at least `size.row` high, with its label centred in it. A
  `Row` that is not in a `Row` fills the width that it has, as A2UI's
  basic catalog says of a `Row`, so its `justify` has space to share. A
  `Row` in a `Row` takes its own size, so that it leaves room for the
  next ones [D: Claude, 2026-12-20]. mosey's own `Row`s set `align`
  `center`, so a caption sits on the line of the text next to it, and
  their `Column`s set `start` (B32). In a combined
  window, the surfaces of one place have `spacing.gap` round each of
  them and the corner `radius.window` [D: Claude, 2026-12-16, step 25,
  from the mockup of direction B].
- **A press** whose event breaks a bound of §6 is not sent, and is
  logged where the press is logged. Any other press
  goes to the client on a channel that holds the presses
  that wait. The window never waits on the client: a press past the
  bound is dropped and logged [D: Claude, 2026-12-13, Dan's standing
  call: the event loop must not stop for the network].
- **A `TextField`** is a box the width of its place, with its text, or
  its label in the caption colour while the text is empty. An obscured
  one has the eye of §5.6 at its end: an open eye while the text is
  hidden, and the eye struck through while the text shows [D: Claude,
  2026-12-20: the icon of the desktops' own password fields]. Each
  window keeps its own copy of the data model, because each window is a
  renderer with its own event loop.
- **The layout's own `Button`s** get the local actions of §12 in step
  23 (e). Until then a press on one does nothing and is logged.

### 7.4 The copy question

This is Dan's option A of 2026-12-16 [D: Dan, 2026-12-16, option A].
D7 asks before it copies mosey to a host for the first time
(`bootstrap.md` §4.7.5). `mosey` asks on the terminal. moseygui that a
desktop starts has no terminal: an answer from an empty stdin is no,
so a first start on a new host failed.

- **When.** moseygui asks on its terminal when its stdin is one: on
  stderr, with the answer from stdin, as `mosey` does. Else it shows
  the question as a surface. main reads the fact once
  (`terminal.IsTerminal`). It is the same for `moseygui HOST`,
  `moseygui -new HOST` and the copy of a sessions list (§7.1). The
  client takes the question from the frontend (`app.Asker`).
- **The surface** (`internal/gui/consent`) is local, as the hosts
  list is (§7.1). moseygui makes it, and knows it by its own pointer,
  so no remote owner can make it or change it. Its one hop is this
  machine, so its frame has the local colour. Its template passes the
  socket's checks, and the whole surface the client's.
- **The facts** are those of the terminal's question, which the client
  makes from its own values, never the far side's: the host, the build
  or the download, its size, and where it goes. The surface shows the
  question's text without "mosey: " and " [Y/n] ", which are for a
  terminal.
- **The form** is a `Column`: the text, then a `Row` (`end`) with the
  `Button`s No (action `no`) and Yes (action `yes`, variant `primary`)
  [D: Claude, 2026-12-16, Dan's standing call: the order of GNOME's own
  dialogs].
- **The default is yes** [D: Dan, 2026-12-16, step 26 (9)], as on the
  terminal (`bootstrap.md` §4.7.5). Yes is the default button. The
  surface's `mosey_keys` bind `Enter` to `yes` and `Escape` to `no`. A
  key's action goes where a press goes, so moseygui answers it here, as
  for a press.
- **The answer.** Yes, or Enter, gives the line `yes`, and the client
  takes it as the terminal's yes: it records the host in `upload-hosts`
  with the same code. No, or Escape, gives `no`: the client does not
  copy, and that start fails as for a no on the terminal. A close of the
  question's window is no, as an end of input is. When the window's
  lists end (the close of the hosts window or the session's window), the
  question gets no. Nothing else answers: there is no time limit. The
  first answer counts.
- **Placement.** Its group is `consent` and its label `copy`, so in `separate` its window
  has the app_id `mosey.consent`, for window manager rules, and in
  `combined` it goes where the layout places `consent`, or to the
  default place (§11). With `-list` it has a window of its own.
- **Focus** is that of any surface (§12).
- **One at a time.** Lists that open at once ask one after the other
  (one lock for the terminal and the surface). Each question has a seq
  of its own, below the sessions lists' (§7.1). One moseygui asks at most 64 times in its life, and
  then the start fails with an error that says so [D: Claude,
  2026-12-16, Dan's standing call: far more first copies than one
  window makes; a seq is never given twice].
- **No change** to a wire format, a protocol number or the trust model:
  the answer goes through the client's existing consent code.

### 7.5 The passphrase question

mosey asks for the passphrase of an encrypted key file (`ssh.md`
§4.3.1) [D: Dan, 2026-12-19]. moseygui that a desktop starts has no
terminal, so it asks on a local surface, as for the copy question
(§7.4).

- **When.** moseygui asks on its terminal when its stdin is one, as
  `mosey` does (`ssh.md` §4.3.2). With `SSH_ASKPASS_REQUIRE` `prefer`
  or `force`, it runs the askpass program (`ssh.md` §4.3.4). Else it
  shows this surface.
- **The surface** (`internal/gui/passphrase`) is local, as the copy
  question is. Its one hop is this machine. Its group is `consent` and
  its label `passphrase`.
- **The form** is a `Column`: the prompt as text, an obscured
  `TextField` whose value binds `/passphrase`, then a `Row` (`end`) with
  the `Button`s Cancel (action `cancel`) and OK (action `ok`, variant
  `primary`). OK's context binds `/passphrase`. The eye in the field
  shows the value (§5.6).
- **The keys.** The surface's `mosey_keys` bind `Enter` to `ok`, with
  the same context, and `Escape` to `cancel`. The question starts in
  its field (§12). So Enter in the field, or a click on OK, gives the
  value. Escape, or Cancel, declines. A close of the window declines.
  When the window's lists end, the question declines.
- **The value** comes in OK's action event, from the renderer's copy of
  the data model, and moseygui acts on it in the process. It gives a
  copy of the value to the waiting login through a channel, and zeroes
  the event (§5.6). The value is never in a log. When the login no
  longer waits, because it has an answer or its context ended, a later
  OK zeroes its copy at once [D: Claude, 2026-12-26].
- **Each try is a new surface**, with a seq of its own, below the copy
  questions' seqs. One moseygui shows at most 192 of them in its life
  [D: Claude, 2026-12-19: 64 keys with 3 tries each; a seq is never
  given twice].
- **The `ask` question** of `AddKeysToAgent` (`ssh.md` §4.3.3) is the
  copy question's surface with other text and the label `agent`: No is
  the primary button, Enter answers No, and Escape answers No
  [D: Claude, 2026-12-19: the label]. moseygui knows it by the `[y/N]`
  at the end of the question.
- **One at a time.** The copy question, the `ask` question and the
  passphrase question share one lock.

## 8. Provenance: the hop chain (G20 item 4)

Each surface carries a hop chain [G20 (4)]. Only mosey writes a hop.

A hop is a record of the create record's `hops` list:

| field | form | Critical | meaning |
|---|---|---|---|
| role | u8: 1 host, 2 root, 3 container. An open set. 0 is never assigned: a hop with role 0 is malformed, so a zeroed hop never reads as a hop [D: Dan, 2026-12-12; as the hello's element type `0x00`, `transport.md` §3.6] | yes | what the hop is, and its trust colour (§13) |
| claim | u8: 0 measured, 1 claim | yes | whether mosey measured it |
| name | str, 1..`MaxHopName` bytes | yes | the host or container name |
| signature | bytes, 0 for none | no | reserved for signed hops |
| tail | | | |

- A role that the client does not know refuses the hop, and so the
  surface's record (rule 6). The surface shows as unreadable (§4.2). Its
  frame shows the hops before the unknown one, then the mark "unknown
  hop", and it takes the root colour [choice: a new role, such as a VM,
  must not show with a colour that is too safe; the most alarming
  colour is the safe one] (§13). The client frames the hop records
  after the unknown one, so it can read the rest of the diff, but it
  reads no more of them (`versioning.md` §8.2 rule 3). The client
  marks the surface with `a2ui.Surface.UnknownHop`. A surface that is
  unreadable for another reason, such as a later catalog, has all its
  hops, and its colour comes from them [D: Claude, 2026-12-13, Dan's
  standing call: the frame must tell an unknown hop from another
  unknown part, and the flag is not on the wire].
- **Hop names on the client.** A hop name from the wire is hostile. The
  client cleans each one with `titlebar.HopName` before it draws it. So
  no name can draw a separator (›), a tick or a space, and no name can
  look like more hops. A name that cleans to nothing shows as U+FFFD
  (`frame.Unnamed`), so the hop still shows [D: Claude, 2026-12-13,
  Dan's standing call: `HopName` drops U+FFFD, so no real name can look
  like it, and an empty name would hide a hop].
- **The signature** is the optional field that G20 (4) keeps. Version 1
  writes length 0 and reads nothing from it. Signed hops (the
  hop-provenance exploration) can turn a claim into a measured hop later.
- **Who writes which hop.** proto writes the hops when a surface is
  created, from the owner's connection:
  - on the session's own listener: one hop, role `host` (origin
    `user`) or `root` (origin `root`), with the server's host name
    (`server.md` §2.11), measured. The name is the plain host name,
    decoded from HOST's `%XX` form (`screen.HostFact`), never the
    `%XX` form [D: Dan, 2026-12-12]. A host name may hold any bytes
    (`server.md` §2.11), but a hop name is UTF-8 (§2): proto writes
    each run of bytes that is not valid UTF-8 as one U+FFFD, so surfaces still
    work on such a host and its name shows as odd [D: 2026-12-12,
    Dan's standing call to Claude]. The client cleans it with
    `titlebar.HopName` as it cleans every hop name;
  - on an origin's listener (slice D): the same host hop with role
    `host`, then a hop with the origin's role and name, measured
    (§14).
- **The client's hops.** The client knows its own path: this machine,
  a jump host (G21), the server. It draws them in front of the
  surface's hops, as the title bar does (`frame.TerminalFacts`). It writes nothing into
  the surface. The surface's first hop is the server's own hop, and the
  client's path already ends at that server. So the client does not
  draw the first hop's name. It takes only its role: a `root` first hop
  marks the client's last hop as root. The rest of the surface's hops
  follow. So the server shows once, as the client measured it. The
  first hop's name is in the debug log. On a connection with no
  terminal (§3.7) the client's path ends at the server too.
- **Claims.** A hop that a relay adds is a claim. It shows dimmed,
  after the measured hops. It never changes the colour [G20 (4)]. A
  claim after a measured hop is valid; a measured hop after a claim is
  refused. Version 1 has no relay, so no sender writes a claim yet:
  G21 measures B's hop itself, and the terminal client draws no
  surfaces, so a nested session relays none. The format holds claims
  so that the first relay needs no change of format.
- **The label.** A program's own name shows only as a label after the
  chain [G20 (4)]. It is `mosey_label`, cleaned by `titlebar.HopName`,
  so it cannot fake a hop, a separator or a tick.
- At most `MaxHops` hops (§15).

## 9. Clients (G20 item 10)

- A client offers the channel type `ui` only if it has a renderer
  [G20 (10)], and only to a host whose `MoseyForwardUI` is `allow`
  (§3.4). moseygui has one. The plain `mosey` never offers `ui`.
- The frontend says so: `app.Frontend` gets an optional
  `client.SurfacePainter` with `Surfaces(*a2ui.Surfaces)` and an
  `Actions() <-chan a2ui.ActionEvent`. The client offers `ui` only when
  the frontend has one and the host's `MoseyForwardUI` is `allow`.
  (`a2ui.Action` is a `Button`'s action as the
  owner wrote it; an `ActionEvent` is one press, resolved, §6.)
- A frontend that has one is an `app.SurfaceFrontend`: a `Frontend`
  with the method `SurfacePainter()`. The terminal mosey was started
  in is not one.
- **A server that names `ui` to a client that did not offer it.** The
  client refuses that msg2, and Dial fails, as for every channel type
  (`transport.md` §3.6). A UI frame on a connection without `ui` is
  dropped and counted (§3.2).
- The terminal client draws no surfaces and shows no notice
  [G20 (10)]. Without `ui` it has no UI channel, so it gets no UI
  frame.
- The server keeps surfaces while no `ui` client is attached
  [G20 (10)] (§5.5).

## 10. Stale actions (G20 item 11)

mosey adds no mechanism [G20 (11)]. The catalog's documentation, in
the `description` of `Button.action` and `List.children` in
`catalog.json`, tells agents:

- Bind the subject's id into an action's context, for example
  `{"plan": {"@path": "id"}}`. Then a press on an old view still names
  the subject that the user saw.
- In a list, bind a row's value, never its position.
- Page large data: send the rows that show (§4.3).
- Write compact JSON: a line over `MaxUILine` closes the connection
  even when its surface would fit (§5.3).

`mosey_version` is an option for later [G20 (11)].

---

# Slice C: moseygui draws

## 11. Placement (G20 item 8)

- A surface may send `mosey_group` in
  `createSurface.metadata.extensions`, for example `sessions`,
  `machines` or `approvals` [G20 (8)]. Its grammar is 1..`MaxGroup`
  bytes of `a`–`z`, `0`–`9` and `-` [choice]. The values are an open
  set. There is no placement hint: the far side gives meaning, and the
  client gives presentation [G20 (8)].
- **The local layout** is an A2UI surface on the client's machine. It
  is the file `layout.jsonl` in the user's config directory
  (`$XDG_CONFIG_HOME/mosey`, else `~/.config/mosey`), as A2UI JSON lines
  [G18]. People do not write it by hand; agents do. The file lets us
  change the layout fast, with no new build (Dan, 2026-12-11).
  moseygui reads it at start, with the same checks as the socket
  (§5.3), the local-only components included. If it is absent,
  moseygui uses its built-in layout for the mode. The built-in layout
  is a Go value of the same structure: the binary holds no layout file.
  `internal/gui/layout` reads the file (`layout.Load`, `layout.Parse`),
  from `userenv.Dirs.Config`: `$XDG_CONFIG_HOME`, else `$HOME/.config`.
  - **The lines.** The file holds one surface. The first line is its
    `createSurface`. Each later line is an `updateComponents` or an
    `updateDataModel` of the same `surfaceId`. A `deleteSurface`, a
    second `createSurface`, another id or an empty file is refused [D:
    Claude, 2026-12-13, Dan's standing call: one file is one surface,
    and a delete in it would leave no layout]. Each line is at most
    `MaxUILine`, and the surface stays within `MaxSurface` after each
    line, as on the socket. Only a regular file is read: a FIFO would
    block the read.
  - **The rules of a layout.** The socket's checks do not see these,
    because the socket refuses `Terminal` and `Surfaces`. Only what
    `root` reaches counts, because only that is drawn [D: Claude,
    2026-12-13, Dan's standing call: each rule is the simplest one that
    leaves no surface without one known place]:
    - A `Terminal` or a `Surfaces` has only `Row`s and `Column`s above
      it. In a `List` template it would draw once for each row, and in
      a `Button` it would be a label.
    - Exactly one `Terminal`: it shows the one terminal channel of the
      connection. On a connection with no terminal (§3.7), it draws
      empty [D: Claude, 2026-12-13, Dan's standing call: a session's
      window shows its `Terminal`, and without one the keys of §12 go
      to a terminal that the user cannot see].
    - At most one `Surfaces` for each group, so a surface has one place.
    - `combined` has a `Surfaces` of group `""`, the default place.
    - Each action, in `mosey_keys` or in a `Button`, is a local action
      (§12). This rule holds every component, not only what `root`
      reaches.
  - **`mosey_mode`** is `"separate"` or `"combined"`. Only the local
    layout may send it. From the socket it is an unknown `mosey_`
    member, and it is refused (§5.2).
- **The watch.** moseygui watches the layout file and the theme file
  (§7.2), with inotify on Linux, kqueue on macOS and
  `ReadDirectoryChangesW` on Windows, through `golang.org/x/sys` (no
  new dependency). It applies a change at once.
  A refused file keeps the layout that moseygui shows (at start, the
  built-in one). moseygui shows the error in the white bar and logs
  it. The watch sits behind a portable function. On another platform
  it returns `errors.ErrUnsupported` (AGENTS.md), and moseygui reads
  the files only at start.
  - `internal/gui/filewatch` holds the watch. It watches the file's
    directory and that directory's parent, not only the file [D: Claude,
    2026-12-13, Dan's standing call: an agent renames a whole file into
    place, a home-manager link is replaced, and
    `$XDG_CONFIG_HOME/mosey` may not exist at start]. One of the two
    must exist at start. It only says "look again": moseygui then reads
    the file with `layout.Load`, which does every check.
  - On Linux, a change is a watched name that is closed after a write,
    renamed in or out, or removed, and a new link. A new regular file
    counts when its writer closes it, not when it is made empty [D:
    Claude, 2026-12-13, Dan's standing call: an empty file is refused,
    so the bar would show an error for a moment]. kqueue tells no
    names, so on macOS each event in the two directories or on the file
    is a change. A read too many changes nothing.
  - On Windows, a change is a record about a watched name: made,
    removed, renamed or written. Windows has no "closed after a write",
    so a write counts at once, as on macOS. Names are compared without
    case, as NTFS does. The watch opens each directory with
    `FILE_SHARE_DELETE`, so the user can still remove or rename it.
  - On Windows, a rename cannot replace a directory or a link to one.
    A tool removes the link and makes it again. Each change closes the
    directory's handle, and the watch opens the path again. A new
    entry can be busy for a moment (a sharing violation, from
    `os.Symlink` [M: Windows 11 build 26300, 2026-12-24]). Then the
    watch opens it again after 100 ms, and looks again.
  - On Linux, a watched directory that moves, or whose name in the
    parent changes (a link to it replaced), loses its watch. The watch
    is then added again at the path. inotify's watch follows a moved
    directory, so a directory made at the old path would stay
    unwatched.
  - On Linux, only the two directories are watched. So an edit to the
    target of a linked file is not seen; a replaced link or file is.
    kqueue opens the file's path, so macOS sees that edit too [D:
    Claude, 2026-12-13, Dan's standing call: tools replace a link,
    and a watch of each link's target is more code for a rare case].
  - moseygui starts the watch when its window opens, and then reads the
    file once more. So a change after the first read is not lost. A
    removed file gives the built-in layout, as at start.
  - **The white bar in moseygui** is the top row of the terminal, in
    reverse video, as in the terminal client. moseygui draws it itself,
    over the row that shows. It holds R3's notice and the error of a
    refused file, in that order, joined by ` | ` [D: Claude,
    2026-12-13, Dan's standing call: neither notice covers the other].
    So the client gives a painter that draws the bar (`client.Noticer`)
    each change of R3's notice, and does not draw it over the screen.
    The bar's text is the first line of each part, in printable ASCII,
    at most `whitebar.MaxText` = 512 bytes [choice: wider than any
    row; the log has the whole error] (`internal/gui/whitebar`).
- **The modes** are `separate` and `combined` [G11, G20 (8)]. The local
  layout says which, in `mosey_mode` in its `createSurface.metadata
  .extensions`. The default is `separate` on the desktop.
  - `separate`: each surface has its own native window. The local layout
    is a template for one window. A session's window shows its
    `Terminal`. Each surface of a group with no place gets a window of
    its own. The built-in layout is only the `Terminal`, as `root`, with
    the keys of §12
    [D: Claude, 2026-12-13, Dan's standing call: the simplest window
    template; the surfaces get windows of their own]. moseygui opens
    these windows in its own process, as more `gioapp.Window`s,
    because the surface state comes on the session's connection. Each
    window has its own event loop, focus and text shaper. A surface's
    window opens at 360 × 240 dp, and the window manager places it [D:
    Claude, 2026-12-13, Dan's standing call: room for a short list and
    its buttons]. The windows open and close when the UI state comes,
    not in a frame of the session's window, because a hidden window
    can get no frames. For the same reason, a surface's window checks
    for its close on each event of its own loop, not only on a frame.
    - **Window identifiers** [D: Dan, 2026-12-13]. Each surface's window
      has its own Wayland app_id: `mosey.` and its group, for example
      `mosey.machines` for the hosts list. The user writes window
      manager rules on it (sway's `for_window`, PaperWM's winprops). A
      remote owner cannot reach the terminal's app_id. A remote surface
      of group `machines` shares the hosts list's app_id, so a rule for
      `mosey.machines` applies to it too; its frame still shows its
      owner (§13).
      The terminal's window keeps its app_id, `moseygui`, which has no
      dot. The group comes from a remote owner, so `layout.AppID` keeps
      only the bytes `a`–`z`, `0`–`9`, `.`, `_` and `-`, at most
      `MaxGroup` of them, and drops the others. A group that gives no
      byte, such as `""`, gives `mosey.surface` [D: Claude, 2026-12-13,
      Dan's standing call: the simplest rule that keeps the app_id
      readable and safe in a rule's pattern]. The title is the frame's
      line (§13), so it stays readable. Gio sets one app_id for each
      process, so Dan's Gio fork adds the window option `app.AppID`
      (G14). It does nothing where the platform has no app_id.
  - **Placement in `separate` is the window manager's.** A Wayland
    application cannot ask the compositor for a layout or a position.
    So moseygui places no window: the app_ids above guide the user's
    rules.
  - `combined`: all surfaces are in one window. The built-in layout is a
    `Row` of the `Terminal` (weight 3) and a `Column` with one
    `Surfaces` of group `""` (weight 1), with the keys of §12.
- **Places.** The local layout places a group with a `Surfaces`
  component (`group`) [G20 (8)]. A group with no place goes to the
  default place: the `Surfaces` of group `""` in `combined`, or a window
  of its own in `separate`. Surfaces in one place stack in the order
  that they were created (seq) [G20 (8)]. Each of the n surfaces in a
  place gets one n-th of the height that the gaps leave (§7.3), with
  its frame at the top, and is cut to it [D: Claude, 2026-12-13, Dan's
  standing call: the simplest share in which no surface can push
  another one, or its frame, out of sight (§13)]. Its panel fills its
  share, as a window does [D: Claude, 2026-12-16, step 25].
- **A closed window.** In `separate`, the user can close a surface's
  window. The surface is then hidden until its owner deletes it or
  creates it again [choice]. A new create gives a new seq (§4.1, §5.2),
  so moseygui keeps the hidden seqs. The hosts list has no owner. Its
  closed window ends `moseygui -list` (§7.1). A
  sessions list's closed window ends its connection instead (§7.1). moseygui sends nothing: A2UI has
  no close. The user closes it as any window, with the window manager's
  key or menu: moseygui draws no close button in the frame [D: Claude,
  2026-12-13, Dan's standing call: the frame holds only facts (§13)].
- **Showing a remote surface needs no prompt** [G20 (9)] beyond the
  host's grant (§3.4). A new surface never takes the keyboard focus
  (§12).
- **No click delay.** A press on a surface counts at once, also just
  after it appears or moves [D: Dan, 2026-12-16, step 26 (5)]. No hover
  or pointer position reaches an owner, so one owner gains nothing when
  it moves its own button. In `separate`, mosey is then at the level of
  `ssh -X`. `internal/gui/layout`'s `Focus` holds the focus rule of §12,
  one for each window.
- Tests run both modes on Linux [G20 (8)] (§16).

## 12. Keys and focus (G20 item 9)

- **`mosey_keys`** in a surface's `createSurface.metadata.extensions`
  maps keys to actions while the focus is in that surface [G20 (9)].
  It is a JSON object. Each member's name is a key, and its value is an
  action in the form of a `Button`'s `action`. At most `MaxKeys`
  members.
- **The key grammar:** `*(mod "+") name`, where `mod` is one of `Ctrl`,
  `Shift`, `Alt` and `Super`, in that order, each at most once, joined
  by `+`. The modifiers are not names. A `name` is one of these:
  - a named key: `Enter`, `Tab`, `Escape`, `Backspace`, `Delete`,
    `ArrowUp`, `ArrowDown`, `ArrowLeft`, `ArrowRight`, `PageUp`,
    `PageDown`, `Home`, `End` and `F1`–`F12`;
  - `Space` for the space bar;
  - a single character: a letter in upper case only (`A`, never `a`),
    a digit, or printable ASCII punctuation as it is.
  So each key has one name, for example `Ctrl+Shift+N` [D: Dan,
  2026-12-12: it reads as people expect, as GNOME shows shortcuts
  (Ctrl+Shift+N); named keys from W3C; Space from W3C's code
  property, since key's " " is invisible; the wire does not depend on
  one toolkit]. The check is a lookup in a fixed table. moseygui maps
  each name to Gio's `key.Name` in one table (`cmd/moseygui/keymap.go`),
  and `layout.KeyName` gives a press its name.
- **A character holds its Shift.** A single character that is not a
  letter already holds the Shift state: on a US keyboard Shift+= gives
  `+`, and Gio names the key `+`. So for such a name the press drops
  Shift, and Ctrl+Shift+= is `Ctrl++`. A letter and a named key keep
  Shift. A binding of Shift with such a character never matches [D:
  Claude, 2026-12-13, Dan's standing call: it keeps today's zoom keys,
  which take Ctrl+plus with Shift down, and each press has one name].
  `layout.Parse` refuses such a binding in the local layout. moseygui
  logs a surface's such binding once for each surface and layout
  (`surface key binding id= key= never acts`) [D: Claude, 2026-12-13,
  Dan's standing call: a binding that never acts shows, at load or in
  the log, not without a word]. Caps Lock and Num Lock are states, not held keys, so they change no
  binding. macOS's Command counts as `Super`.
- **In the local layout,** the actions come from a fixed set of local
  actions, and they are checked first [G20 (9)]. The set:
  `newWindow`, `zoomIn`, `zoomOut`, `zoomReset`, `copy`, `paste`,
  `find`, `pageUp`, `pageDown`, `focusNext` and `focusPrevious`. The
  built-in layouts bind today's keys: Ctrl+Shift+N, Ctrl+= and Ctrl++,
  Ctrl+-, Ctrl+0, Ctrl+Shift+C, Ctrl+Shift+V, Ctrl+Shift+F,
  Shift+PageUp, Shift+PageDown. `combined` also binds Ctrl+Tab and
  Ctrl+Shift+Tab to `focusNext` and `focusPrevious` [choice: kitty's
  keys for the next and the previous tab]. Keys that act inside a
  widget, such as the search field's Escape and Enter, are the
  widget's, not the layout's.
  - **The check of the file.** Each action in the local layout, in
    `mosey_keys` or in a `Button`, is a local action. `layout.Parse`
    refuses a file that names another [D: Claude, 2026-12-13, Dan's
    standing call: a mistake shows at load, in the white bar, not at the
    first press]. A press on a `Button` of the layout does its local
    action.
  - **Where they act.** The layout's keys act in every window, also
    in a surface's own window (`separate`) [D: Dan, 2026-12-16, step 26
    (5)]. There, `newWindow` opens a new window, and `focusNext` and
    `focusPrevious` keep the keys in the surface, the window's one stop.
    The other local actions act on a terminal, so they do nothing in a
    surface's own window, and moseygui logs them [D: Claude]. A surface
    cannot bind a key that the layout uses, in any window.
  - **A held key.** `newWindow`, `copy` and `paste` act once for each
    press. The zoom, the paging and the focus repeat, as before.
  - **While the search is open,** it has the keys, except for
    `newWindow`, the zoom and the focus: `copy`, `paste`, `find`,
    `pageUp` and `pageDown` do nothing, and the key goes on to the
    search, as before. On the alternate screen, which has no history,
    `pageUp` and `pageDown` do nothing, and the key goes on to the
    program, as before.
  - **`focusNext` and `focusPrevious`** go round these stops: the
    terminal, then each surface in the order that the last frame drew
    them [D: Claude, 2026-12-13, Dan's standing call: the drawing order
    is the order that the user reads, and the terminal is a stop so
    that the keys can come back to it].
- **In any other surface,** the actions are A2UI actions to the owner
  [G20 (9)] (§6). A key's action goes as a `Button`'s press goes: once
  for each press, its context resolved at the press in the scope of the
  root, and its source component is `root` [D: Claude, 2026-12-13, Dan's
  standing call: A2UI's action names a component, a key acts on the
  whole surface, and the id grammar and A2UI's schema then hold with no
  new field].
- **A surface cannot bind a key that the layout uses** [G20 (9)].
  moseygui drops such a binding when it draws the surface, and logs it
  once for each surface and layout (`surface key binding id= key=
  dropped`). The check is at draw time, because the layout can change.
  An update of the surface's data does not log it again: only a change
  of the layout or of the dropped bindings does.
- **No surface gets keys without the focus** [G20 (9)]. In a session's
  window, the focus goes into a surface only by a user's act: a pointer
  press in it, or `focusNext` and `focusPrevious`. A new surface never
  takes the focus by itself [D: Dan, 2026-12-16, step 26 (5)]. After a
  press on a `Button`, the focus goes back to where it was before the
  press. A press on a `TextField` is not a press on a `Button`: it gives
  its surface the focus, selects the field, so that the keys type into
  it, and puts its caret (§7). A key
  that a surface cannot take is dropped and logged. The log does not
  name the key, because it can be a password.
- **A surface's own window** (`separate`) takes the keys when the
  window manager gives the window the focus, as any app's window does.
  When the window loses the focus, the surface loses it too. The window
  manager's act is the user's act, and the grant (§3.4) is the user's
  explicit choice, so there is no other guard [D: Dan, 2026-12-16, step
  26 (5)].
- **A session's window keeps its focus** when it loses the keyboard
  focus and gets it back: the keys go where they went before [D: Dan,
  2026-12-16, step 26 (5)]. A press in the terminal gives it the focus
  back. When the surface with the focus goes, the focus goes back to
  the terminal.
- Keys that no binding takes go to the focused component. A
  `TextField` that the selection is on takes text, Space, a paste
  (§5.6) and the keys of its caret, its edits and its clipboard (§7),
  before `mosey_keys`. A `number` field takes only the characters of a
  number (§7). A `DateTimeInput` takes digits, the separators, Backspace
  and a paste of a whole value (§7). Enter is not the field's: a one-line field does not
  take it, so it goes on to the surface's `mosey_keys`, and a binding
  there acts while the focus is in the field [D: Claude, 2026-12-20,
  from "keys that act inside a widget are the widget's"]. A `longText`
  field takes Enter as a line end, before `mosey_keys`; Ctrl+Enter goes
  on to them (plan §4.1). A surface
  drops the other keys. In a
  `Terminal`, they go to the session, as today. While a surface in a
  session's window has the focus, the terminal gets no keys. The
  layout's keys, such as the zoom, still act: they are checked first.
  `layout.Route` holds this order.
- **The focus ring** shows which surface has the focus: a ring of
  `border.focus` in `color.focus` on its edge, with a soft glow in the
  gap round it in a combined window. The other surfaces have a hairline
  edge (§7.2). In `separate`, the ring is on the edge of the surface's
  window. The terminal has no ring: its title bar draws at full
  strength while it has the focus (§13) [D: Claude, 2026-12-16, step
  25: the ring follows the focus of this section, so it never says that
  a surface has keys that it does not have].
- **The keyboard selection** [D: Dan, 2026-12-16, step 26 (8): Dan
  uses no mouse most of the time]. The selection is moseygui's own
  state: the Button or the `TextField` of the focused surface that the
  keys act on. The catalog and the wire do not change. `internal/gui/view` holds the
  rules (`Parts`, `Select`):
  - **The parts** of a surface are each `List` with its Buttons,
    `CheckBox`es, `Slider`s and `ChoicePicker`s, each Button,
    `CheckBox`, `Slider` and `ChoicePicker` outside a `List`, and each
    `TextField` and `DateTimeInput`, in the order that they draw [D:
    Claude]. A `DateTimeInput` is a field, as a `TextField`. In a
    `List`, a field is a row (B35, below). A `ColorPicker` is no stop:
    its parts are, a `Slider` each and then the `TextField`, with the
    keys of their kinds (plan §4.2). In a `List`, its sliders and its
    hex field are rows. A `FileChooser` is no stop either: its `List`
    of rows is one, then its name field and its `Button`. Up and Down
    move between the rows, and Enter or Space presses the selected
    row. The strip of
    a `Tabs` is a part, before the parts of its active tab; a tab that
    is not active gives none. A Button in a
    Button's label is not a part. A `CheckBox`, a `Slider` or a
    `ChoicePicker` in a `List` is a row of it, so that a list of them
    moves with the arrows [D: Claude, 2026-12-28]. So is the strip of a
    `Tabs`, and the rows of its active tab follow it. A closed `Modal`
    gives the parts of its trigger, and a `Modal` whose trigger has
    none is a part itself [D: Claude, 2026-12-29: A2UI lets any
    component be the trigger, and the keys must reach it]. While a
    `Modal` is open (`view.OpenModal`), its close button and the parts
    of its content are the only parts: Tab and Shift+Tab go round
    inside it [A2UI's renderers keep the focus inside the dialog;
    WAI-ARIA APG, Dialog (Modal) pattern].
  - **The keys.** ArrowUp and ArrowDown move the selection in a `List`.
    In a horizontal `List`, ArrowLeft and ArrowRight move it.
    Home and End go to its ends. PageUp and PageDown move it by the
    rows that show. Enter or Space presses the selected Button, and
    toggles the selected `CheckBox`. ArrowLeft, ArrowRight, Shift with
    them, Home and End move the selected `Slider`, also in a `List`.
    In the selected `ChoicePicker`, the arrows of both axes, Home and
    End move through the options that its filter shows, and Space or
    Enter chooses one, as a `CheckBox` toggles [D: Claude, 2026-12-28].
    At the first or the last option, an arrow in a `List` goes on to
    the `List`'s rows. A filterable picker is an editable combobox
    [WAI-ARIA APG, Combobox pattern]: the selection comes to it in its
    filter (`view.FilterItem`). There the typed text, Space too, and
    Backspace edit the filter, and Enter goes on to `mosey_keys`, as in
    a `TextField`. ArrowDown goes from the filter to the first option
    that shows, and ArrowUp at the first option goes back. Text or
    Backspace typed on an option puts the selection back in the filter
    and edits it [APG: "returns the focus to the combobox ... and types
    the character"]. On the selected strip of a `Tabs`, ArrowLeft and
    ArrowRight make the previous or the next tab active, round at the
    ends, and Home and End the first or the last: the focus and the
    active tab move together [WAI-ARIA APG, Tabs pattern, with
    automatic activation; D: Claude, 2026-12-28]. Enter or Space on a
    stop in a `Modal`'s trigger presses the stop, then opens the
    `Modal`; on a `Modal` that is its own stop, it opens it. When a
    `Modal` opens, the selection goes to its close button, the
    dialog's first stop [A2UI's Lit renderer: the browser's
    `showModal()` focuses the first control]. Escape closes the open
    `Modal` from any of its stops, as Enter or Space on its close button
    does; the selection goes back to the stop of the trigger that
    opened it (`view.Closed`) [WAI-ARIA APG, Dialog (Modal) pattern].
    With no `Modal` open, Escape goes on to `mosey_keys`. In the
    selected `DateTimeInput`, a cursor is on one part: ArrowLeft and
    ArrowRight move it to the part before or after, Home and End to the
    first or the last, and ArrowUp and ArrowDown make the part under it
    one more or one less, round at its ends, at each repeat [plan §4.1;
    D: Claude, 2026-12-29: as HTML's date inputs in a browser]. The
    year stays in 0 to 9999, and a day stays in its month. An empty part
    takes today's value first. A digit types into the part under the
    cursor: the first digit starts the part again, and the cursor goes
    on to the next part when the part is whole, or when no digit can
    follow (`3` in a month). A digit that is too large ends a part in
    part, when its digits are a valid value, and types into the next
    one; else it is refused. A separator (`-`, `:`, `T`, `/`, `.` or a
    space) ends a part that has digits and goes on to the next.
    Backspace clears the part under the cursor, or when it is empty,
    goes back one part and clears it. Enter goes on to `mosey_keys`.
    A click on a part selects the field with the cursor there. In a
    `TextField`, Space is a character, and Enter goes on to
    `mosey_keys`; in a `longText` field Enter adds a line, and
    Ctrl+Enter goes on. Tab and Shift+Tab go to the first row of the next or
    the previous part, and round again [D: Claude]. A click on a
    `TextField` selects it. A key that moves in a `List`
    and meets its end does nothing. Outside a `List`, the keys that
    move in a `List` go on to `mosey_keys`.
  - **A field in a `List`** is a row, as in the WAI-ARIA grid pattern
    (B35 of `docs/plans/base-catalog-and-themes.md`). The `List` stays
    one stop. A field is a `TextField`, a `ColorPicker`'s hex field or
    a `DateTimeInput`.
    - On the field's row, the `List`'s keys act: ArrowUp and ArrowDown
      move between the rows. The field takes no key and no text.
    - Enter or Tab on the row goes into the field [WAI-ARIA APG, Grid
      pattern, "Editing and Navigating Inside a Cell": Enter "places
      focus in an input field"]. A click on the field goes into it.
      A typed character does not: the APG makes it optional, and B35
      names only Enter and Tab [D: Claude, 2026-12-29].
    - In the field, every key is the field's, as in a field outside a
      `List`: a `longText` field's arrows move its caret, and a
      `DateTimeInput`'s ArrowUp and ArrowDown change its part. Enter
      follows the field's own rule.
    - Escape comes back out to the row [APG: "Escape: restores grid
      navigation"]. In an open `Modal`, this Escape does not also close
      the `Modal`; the next Escape does.
    - Tab goes to the next field in the same child of the `List`, and
      Shift+Tab to the one before [APG: Tab "moves focus to the next
      widget in the grid"; the move "may wrap inside a single cell"].
      After the last or before the first field, it comes back out to
      the row. The next Tab then leaves the `List`, so Tab never goes
      round one row for ever [D: Claude, 2026-12-29]. Enter goes into
      the field again.
    - Tab on a row with no field leaves the `List`, as before.
      Shift+Tab on any row leaves it.
  - **The start.** A surface that gets the focus selects its first
    `TextField` or `DateTimeInput`, else the first row of its first
    `List`: the
    passphrase question opens ready to type in (§7.5) [D: Claude]. A
    surface with neither starts with no selection, so Enter goes on to its `mosey_keys`: on the copy
    question Enter answers Yes (§7.4) [D: Claude]. When the selected
    Button goes, the start rule applies again.
  - **The order of keys:** the layout's keys first, then the
    selection's, then the surface's `mosey_keys` (`layout.Route`,
    `ToWidget`).
  - **The key tables.** `view.Select` keeps one key table for each
    kind of stop: `Button`, `TextField`, `CheckBox`, `Slider`,
    `ChoicePicker`, `DateTimeInput`, `Tabs`, `Modal` and the rows of a
    `List`. A
    `ChoicePicker`'s filter, a `Tabs`'s active tab and whether a `Modal`
    is open are the renderer's state that `view.Parts` reads. A
    `ProgressBar` has no table and is no stop: it takes no key (plan
    §4.1). A key
    goes to the table of the selected node first, then to the `List`'s.
    The real keys and the driver's keys take the same path. `view.Parts`
    takes the renderer's own state of a surface (`view.UIState`), so a
    node that does not show gives no stop: the content of a tab that
    is not active, the content of a closed `Modal`, or an option that
    the filter hides.
  - **The marks.** While the surface has the focus, a selected row
    takes the tint of `color.focus`, and a row under the pointer or
    pressed takes a lighter tint of its own (`theme.HoverTint`). A
    selected Button that is not a row gets the focus ring's line on its
    edge, because a tint does not show on a fill [D: Claude]. A key
    that moves the selection out of view scrolls its `List` to it.
    In a short row, the `List` scrolls to the row. In a tall row, it
    scrolls to the focus inside the row: the focused option of a
    `ChoicePicker`, the active title of a `Tabs`, or a stop inside the
    row, such as a `CheckBox` in a `Column`. The `List` scrolls the
    least amount that brings the focus into view, with room for the
    focus ring, as the web's `scrollIntoView` with block `nearest`. A
    focus that is longer than the view shows its start. A `Button`, a
    `CheckBox` or a `Slider` that is the row itself is a short row
    (B33 of `docs/plans/base-catalog-and-themes.md`) [GTK and the web
    scroll to the focused widget, not to its container; Dan,
    2026-12-29]. While a field in a row has the keys, the caret's line
    of a `longText` field and the part under the cursor of a
    `DateTimeInput` are its focus. A field that is selected on its row
    only takes the row's tint (`theme.Tint`). A field that has the keys
    takes the focus ring and its caret, as outside a `List` (B35).
  - The key log says each change: `surface select id= source= row=
    item=`. For a field in a `List`'s row, ` edit=row`, ` edit=field`
    or ` edit=left` follows: on its row, in the field, or on its row
    after Tab came out of the field (B35). `item` is the option of a `ChoicePicker`, -1 in its filter,
    the part under the cursor of a `DateTimeInput`, and 0 for every
    other stop. A `DateTimeInput`'s change logs `surface date id=
    source= shown= written=`, a `ColorPicker`'s write `surface
    colour id= source= value=`, and a `FileChooser`'s write `surface
    file id= source= paths=`, the count of the paths and not the paths.
- **Elevated actions go through galley** [G20 (9)]. mosey adds no
  approval of its own. An owner that needs approval for what an action
  does asks galley itself. galley's own surfaces are stage two
  (`docs/plans/galley-surfaces.md`).

## 13. The frame (G20 item 1)

**The frame is facts. Everything else is documents** [G20 (1)].

- **The facts.** For each surface and each terminal, the frame holds:
  the hop chain (§8), the root, container and remote marks, the trust
  colour, and whether it has the keyboard focus [G20 (1)].
  `internal/gui/frame` computes them as one value, `frame.Facts`, from
  the client's own path and the surface's hops. No document can give
  these facts, hide a frame or change the trust colours [G20 (1)]. The
  trust colours are tokens of the user's own theme file, on the client
  (§7.2, B16). No surface and no remote owner can send one.
- **The colour** follows today's order (`titlebar.Kind`): root, then
  container, then remote, then local. For a surface it comes from its
  measured hops only: role `root` gives root; role `container` gives
  container; a session on another host gives remote. An
  unreadable hop chain gives root (§8). A claim never changes it
  [G20 (4)]. A measured hop after a claim, which `hop.Read` refuses,
  counts as a claim in `frame.Facts` too, so no input can lower the
  colour.
- **The text.** The hops are joined by " › ", as in the title bar. The
  mark "unknown hop" follows them when the chain stopped at an unknown
  role. The label follows after " · " [D: Claude, 2026-12-13, Dan's
  standing call: the title bar puts " · " between the host and the
  directory]. A cleaned name has no space, so no name can be the mark,
  and no name or label can draw either separator. `Facts.Line` gives
  this text on one line, for the `line` shape.
- **The text in words.** `Facts.Spoken` is for the key log and the
  screen reader. It gives in words each fact that the colour and the
  dimming show: the kind first ("root: "), " (root)" or " (container)"
  after a hop of that role, " (claim)" after a claim, then the mark, the
  label, and "This surface needs a newer moseygui" for an unreadable
  surface (§4.2). Each word starts with a space, so no cleaned name can
  make one [D: Claude, 2026-12-13, Dan's standing call: the screen
  reader must get the same trust facts as the eye, and words are the
  simplest way].
- **The terminal's frame** is the title bar. Its facts are a
  `frame.Facts` too, from `frame.TerminalFacts`, in the same order as a
  surface's [D: Dan, 2026-12-28]:
  1. the hops that the client measured: the jump host, then the server
     (the server's measured host, else the host as typed, else this
     machine);
  2. the facts that the server measures: a measured root makes the
     server's hop root;
  3. the claims: a nested client's remote mark, then the host of the
     OSC 7 URI, then the container name. **Parked** [D: Dan, 2026-12-28]:
     the bar draws its second line in one dim colour, so a claim does
     not draw dimmer than a measured hop there. The driver's tree and the spoken
     text mark each claim. A claim that names
     the hop before it does not show again. A nested client's root mark
     makes the last claim root.

  The remote mark ranks above the OSC 7 host. With a remote mark, an
  OSC 7 host that is not the mark's host does not show, and neither
  does its directory. No host and `localhost` name the shell's own
  machine. Losing a hop is acceptable; a wrong host is never
  [D: Dan, 2026-12-28]. There is no second host rule in
  `titlebar`: the bar draws `Facts.Chain` and `Facts.Dir`. The top line
  is the program status app, then the grid's title.
- **The terminal's colour** follows `screen.md` §8.8: root, then a
  container mark, then remote, then local. The marks are information,
  as in other tools, and keep their colours (Dan, 2026-12-11). A
  program writes the container, far-remote and far-root marks
  (`screen.md` §4.6), so they are claims. A claim can add a colour, and
  the root claim can add red, but no claim can hide the measured red
  [D: Dan, 2026-12-28]. On Linux, slice D adds a measured container
  fact for the terminal (§14.5).
- **Focus and the terminal.** While a surface in the window has the
  focus, the title bar draws dimmed, as "Focus" below says
  [D: Claude, 2026-12-13, Dan's standing call: "Focus" names the
  terminal, and only one frame may say that it has the keys]. When the
  compositor draws the decorations, moseygui cannot dim them.
- **The status dot** leads the frame's first line: a dot in the trust
  colour, lighter [D: Claude, 2026-12-16, step 25, from the mockup of
  direction B]. So the kind shows also where the frame draws dimmed.
  The frame's colours and sizes are the theme's `frame.*` and
  `trust.*` tokens (§7.2).
- **Shape and place.** A layout can place and shape a frame [G20 (1)].
  `Surfaces.frame` gives the shape of the frames in that place: `bar`,
  two lines as the title bar today, or `line`, one line. In `separate`,
  the window's title bar is the surface's frame.
- **Focus.** The frame of the surface or terminal with the focus draws
  at full strength. The others draw dimmed [choice].
- **Frame off.** A local surface can switch its frame off, as an
  opt-in [G20 (1)], with `mosey_frame` = `"off"`. "Local" means the
  session's own listener on this machine [G20 (1)]. moseygui honours it
  only when all of these are true: the session runs on the client's own
  machine (`mosey localhost`, `bootstrap.md` §2.2, with no jump host:
  `-J A localhost` is not this machine), and the surface's
  only hop is a measured `host` or `root` hop, so it came from the
  session's own listener. Elsewhere moseygui ignores the value and logs
  it.

---

# Slice D: origins

## 14. Origins (G20 item 6)

An origin is a set of processes that mosey trusts as one: the session,
or one container [G20 (6)]. A container is any boundary that a tool such as chase or frisket makes [D: Dan, 2026-12-12: they look the same to the user]. Each origin has its own
listener [G20 (6)].

### 14.1 The request

The tool that makes the boundary (chase, frisket) asks the server for a
listener, on the session's own listener, with the origin's name and
kind [G20 (6)]:

```
{"version":"1.0","mosey_origin":{"name":"work","kind":"container"}}
```

- `name`: 1..`MaxHopName` bytes; the first byte a letter or a digit,
  then letters, digits, `_`, `.` and `-` [the grammar of a Docker or
  Podman container name, as `titlebar.HopName` cites].
- `kind`: `container`. A closed set, kept so that a later kind (a VM, for one) has a place: a new kind is a new
  value that an older server refuses, so the tool learns at once.
- proto takes it only from a connection on the session's own listener,
  with origin `user` or `root`. On an origin's listener it is refused
  with `error`, code `"not-allowed"`. So a process inside an origin
  cannot ask for a listener [G20 (6)].
- proto checks the request in full before it changes anything, as it
  checks every line (§5.3). A refused request makes no origin.
- The answer:
  ```
  {"version":"1.0","mosey_origin":{"path":P}}
  ```
  `P` is the path of the origin's socket. The same name and kind give
  the same listener again, so a tool that restarts gets the same path
  and its bind stays good. The same name with another kind is refused
  with code `"invalid"`.
- At most `MaxOrigins` origins in a session (§15). One more is refused
  with code `"limit"`.

### 14.2 The listener

- proto cannot make a socket (`server.md` §2.6, §6.3). It sends
  `Origin{id, kind}` to the spawner, as it sends `Forward` (`server.md`
  §2.15, §3.3). The spawner answers with `OriginReady{id, status}`.
- The spawner makes the directory `R/mosey/SID-HEX/origin-N`, where N is
  the id in decimal, 1..`MaxOrigins`, mode 0700, with `server.md` §2.6's
  checks. In it, it binds `ui.sock`, mode 0600, as it binds the
  session's own `ui.sock`. The directory holds only that socket. So a
  tool can bind-mount the directory read-only into a container at the
  same path, as frisket's signing agent does (frisket README, the
  `/run/frisket-sign/<policy>` directories; chase `flake.nix` checks
  the same form).
- The path fits `sun_path` on darwin: `/tmp/mosey-UID/` (at most 22
  bytes) + 32 + `/origin-16/ui.sock.tmp` (22) is at most 76 bytes, below
  104 with the NUL (`server.md` §10) [derived].
- **The uid is not used** on an origin's listener [G20 (6)]. The
  spawner accepts each connection with no uid check. Which socket a
  connection arrived on is which origin it came from (frisket PLAN rule
  8: authorise by listener, never by peer uid). The socket's mode and
  the directory's mode still say who can connect.
- The spawner sends each connection to proto in `UIConn` with the
  origin's kind and id (`server.md` §3.3). proto keeps the id's name
  from its own request. The spawner never parses a line.
- An origin's listener lives until the session ends. The spawner
  removes it at teardown, with the session's own `ui.sock`.
  [choice: a tool such as chase may exit while its container runs.]

### 14.3 The hop

The listener gives the first hop [G20 (6)]. A surface from an origin's
listener has the hops `host` (the server's host, measured) then the
origin's role and name, measured (§8). Its frame is the container
colour (§13).

On the session's own listener, uid 0 gives the kind `root`, and any
other uid that is not the user's is refused [G20 (6)]. This is
`jump.md` §11.1's rule, unchanged.

### 14.4 What is outside mosey

The container work is in chase and nix-config [G20 (6)]. mosey only
offers the request. chase, when it starts a container in a session with
`MOSEY_UI`, would ask for an origin with the container's name, mount
only that directory, read-only at the same path, and set `MOSEY_UI` in
the container to the origin's socket. That is chase's spec, not this
one.

### 14.5 The namespace fact of a terminal (Linux)

A terminal's container colour can come from a measurement too (Dan,
2026-12-11). The OSC 666 marks stay information (§13).

- proto compares the namespaces of the pty's foreground process with
  its own: `/proc/<pid>/ns/mnt`, `/proc/<pid>/ns/pid` and
  `/proc/<pid>/ns/user`.
- A different namespace sets the container colour, also when no
  program wrote a mark. A mark then adds its name as a label.
- macOS has no namespaces. There the mark stays information only. The
  check sits in a `_linux.go` file behind a portable function, and the
  `_other.go` returns `errors.ErrUnsupported` (AGENTS.md).
- If proto's Landlock sandbox blocks the read of `/proc/<pid>/ns`, the
  step stops and tells Dan.
- How the fact goes to the client is open. Its step writes it in
  `screen.md` first.

---

## 15. Constants

**Every [choice] value is a bound open to discussion, not a locked
decision** (Dan, 2026-12-11). An agent that hits one stops and tells
Dan. It does not work around the bound. A [derived] value follows the
values that it cites.

| name | value | where | provenance |
|---|---|---|---|
| channel type `ui` | `0x05` | handshake | [G20 (2), (10)], D15, `transport.md` §3.6 |
| frame kind `UI` | `0x0C` | transport | [G20 (2)], `transport.md` §4.2 |
| UI event `action` | `0x01` | ui | [G20 (5)] §6 |
| one SSP burst | 18,747 B; 18,235 B with `jumped` | ssp | [derived] `ssp.md` §11: `Burst` × `Chunk` − `InstructionHeaderMax` |
| `MaxSurface` | 16,384 B: one create record body without its write counts | ui, proto | [G20 (3)]: one surface in one burst, §4.3; [M]: it goes in 14 fragments of 16 (16 of 16 with the longest write counts, §4.1), and the largest that fits is 19,159 B (18,230 B [derived] for data that does not compress), §4.3 |
| `MaxSurfaces` | 64 in a session | proto, client | [choice: S13 `a2ui/catalog.go`] |
| `MaxConnSurfaces` | 16 for one connection | proto | [choice] |
| `MaxOriginConns` | 4 for one origin; all origins together at most 16 | proto | [choice] §5.1 |
| `MaxOriginSurfaces` | 16 for one origin; all origins together at most 32 | proto | [choice] §5.1 |
| `MaxUIRecords` | 1,216 in one UI diff | ui, client | [derived] §4.2: 19 × `MaxSurfaces` |
| `MaxWrites` | 6 write counts in a surface | proto, ui, client | [derived: the most whose longest form fits in the 1,846 B that `MaxSurface` leaves free in one burst (§4.3). The longest form of 6 is 1,621 B: a count of 1 B, then 6 records of 2 B of record length, 2 B of path length, 256 B of path and 10 B of number. 7 take 1,891 B] §4.1 |
| `MaxUIDiff` | 5,349,376 B (1,155,072 B before the pictures) | client | [derived: at most 64 surfaces in `to`, each at most one create record of 83,545 B (kind 1, len 3, body `MaxSurface`, 1,621 B of write counts and `MaxSurfaceImageBytes` of pictures), since a surface change is never longer (§4.4): 5,346,880 B; at most 64 deletes of at most 12 B (kind 1, len 1, seq at most 10): 768 B; the count, 2 B. The sum is 5,347,650 B, rounded up to 5 MiB + 104 KiB. `TestADiffWithEverySurfaceAtItsPictureMaximumApplies` makes a diff of 5,243,970 B] |
| `MaxID` | 64 B: a surface or component id | ui | [choice: S13] |
| `MaxString` | 4096 B | ui | [choice: S13] |
| `MaxLongText` | 8192 B: the value of a `longText` field, in a data model, an action's context and an edit | ui | [D: Dan, 2026-12-27, B13 in `docs/plans/base-catalog-and-themes.md`] §4.2, §6, §7 |
| `MaxPath` | 256 B | ui | [choice: S13] |
| `MaxItems` | 1024 in an array or object | ui | [choice: S13] |
| `MaxDepth` | 16 | ui | [choice: S13] |
| `MaxComponents` | 512 in a surface | ui | [choice: S13] |
| `MaxGroup` | 32 B | ui | [choice] |
| `MaxOptions` | 256 options in one property | ui | [choice: under `MaxItems`] |
| `MaxTabs` | 32 tabs in one property | ui | [choice] |
| `MaxFileName` | 255 B: the name that the user types in a `FileChooser` of mode `save` | ui | [`NAME_MAX` of Linux and macOS] §7 |
| `MaxKeys` | 16 in `mosey_keys` | ui | [choice] |
| `MaxCallDepth` | 4 levels of calls inside calls | ui | [choice] §7 |
| `MaxCallArgs` | 8 arguments in one call, and 8 items in a list argument | ui | [choice: `pluralize` has 7 parameters] §7 |
| `MaxChecks` | 8 checks on one component | ui | [choice] §7 |
| `MaxCalls` | 128 calls in one surface, nested calls included | ui | [choice] §7 |
| `MaxPattern` | 256 B: one `regex` pattern | ui | [choice] §7 |
| `markdown.MaxInput` | 8192 B: the longest `Text` whose marks the client reads | client | [derived: `MaxLongText`, the longest string of a surface] §7 |
| `markdown.MaxRuns` | 256 runs in one `Text` | client | [choice: each run is a label in each frame] §7 |
| `MaxSVGPath` | 2048 B and 512 segments: one `svgPath` (`svgpath.MaxBytes`, `svgpath.MaxSegments`); an arc counts as the curves that it becomes, at most 4 | ui, client | [choice: B11 and §7 of `docs/plans/base-catalog-and-themes.md`; the longest built-in icon is 474 B] §7 |
| `svgpath.MaxCoord` | 65,536: the largest absolute value of a number and of a point of an `svgPath` | ui, client | [choice: far beyond the 24 by 24 box of an `svgPath` and the 960 by 960 box of the built-in icons, and well inside a float32] §7 |
| `MaxHops` | 8 | ui | [choice: G21 allows one jump host; 8 leaves room for claims] |
| `MaxHopName` | 255 B | ui | [derived: the largest host name that `server.md` §2.11 allows] §8 |
| `MaxUIConns` | 32 | proto | [choice] §5.1. A bound open to discussion, not a hard limit; origins have at most half |
| `MaxUILine` | 262,144 B (131,072 B before the pictures) | uisock | [derived: compact JSON with no needless escape takes at most about 6 bytes for one TLV byte (`false,` in an array), so a `MaxSurface` surface is at most about 98,304 B of JSON; its pictures, `MaxSurfaceImageBytes` as base64, add 87,384 B, and 23 B for the prefix of each of `MaxImages` URLs; with the envelope, 185,780 B and more, rounded up to a power of two. JSON with white space or needless escapes can be longer, and is then a framing error (§5.3)]. It follows `MaxSurface` and the bounds of the pictures: if they change, it changes too. A bound open to discussion, not a hard limit |
| `MaxImageBytes` | 49,152 B: one picture, decoded from its base64 | ui | [choice: B2 and §7 of `docs/plans/base-catalog-and-themes.md`] §7 |
| `MaxSurfaceImageBytes` | 65,536 B: the pictures of one surface together (`ImageSize`), which `Size` leaves out | ui | [choice: as `MaxImageBytes`] §4.3, §7 |
| `MaxImages` | 4 pictures in one surface | ui | [choice: as `MaxImageBytes`] §7 |
| `MaxImagePixels` | 1,048,576: the width times the height of one picture, from its header | ui, client | [choice: as `MaxImageBytes`; 4 MiB as RGBA] §7 |
| `MaxDataURL` | 65,559 B: the longest `url` of a component in a line | ui | [derived: the prefix `data:image/jpeg;base64,`, 23 B, and the base64 of `MaxImageBytes`, 65,536 B] §5.3, §7 |
| the decoded pictures of a window | at most 16 pictures and 16 Mpx in all (`images.MaxCached`, `images.MaxCachedPixels`): 64 MiB as RGBA | moseygui | [choice: §4.1 of `docs/plans/base-catalog-and-themes.md`] §7 |
| `MaxHandupLine` | 8192 B | handup | [derived] `jump.md` §11.2 |
| `MaxOutQueue` | 262,144 B for one connection | proto | [choice: it holds the largest action line with `sendDataModel`, about 6 × (`MaxSurface` + `MaxKeyEvent`) + 2 × `MaxKeyEvent` = 229,376 B (§5.4)]. A bound open to discussion, not a hard limit |
| action event | at most `MaxKeyEvent` = 16,384 B | ui | [D: Dan, 2026-12-26, B13 in `docs/plans/base-catalog-and-themes.md`] `ssp.md` §10.1, §6 |
| the events that wait | at most `MaxPendingInput` = 4 × `MaxKeyEvent` = 65,536 B | ui, client | [derived] `ssp.md` §10.1, §6 |
| `MaxOrigins` | 16 in a session | proto, spawner | [choice] |
| the gate profiles `train-1mbit`, `train-256k` | 1 Mbit/s and 256 kbit/s each way, a constant trace, a drop-tail queue of 32 KiB | netsim | [D: as S14 §4.2] §3.9 |
| the gate's tolerance | [M]: the largest difference between the two seed sets of run 1 over 20 pairs, at least 1 ms [D]; outage keys (trace gaps too) left out [D]; a result up to 4 times it passes, more fails [D] | e2e | §3.9 |
| `MaxNodes` | 4096 nodes in the tree of one surface | gui/view | [choice: a list of a few hundred rows of a few components each] §7.3 |
| `MaxThemeFile` | 65,536 B: one theme file (`theme.MaxFile`) | gui/theme | [choice: the built-in theme is 11,415 B of JSON (2026-12-26); a test holds it under half of the bound] §7.2 |
| `MaxThemeTokens` | 1024 tokens in one theme file | gui/theme | [choice: the built-in theme has 139 tokens (2026-12-26); a test holds it under half of the bound] §7.2 |
| `MaxThemeDepth` | 16 nested groups, so a token's path and a reference have at most 17 names | gui/theme | [choice: the deepest built-in tokens are in 3 groups] §7.2 |
| `MaxThemeName` | 64 B: a token or group name | gui/theme | [choice] §7.2 |
| `MaxDimension` | 1024 px | gui/theme | [choice: larger than any font size or pad that fits a window] §7.2 |
| `MaxThemeDuration` | 10 s: the longest `duration` (`theme.MaxDuration`) | gui/theme | [choice: a theme's durations are flashes, fades and messages that a person waits for] §7.2 |
| `MaxThemeFamily` | 64 B: a `fontFamily` name (`theme.MaxFamily`) | gui/theme | [choice: the longest name of a common font family is under 40 B] §7.2 |
| the ranges of the theme's numbers | an alpha or a strength 0 to 1; `effect.glow.steps` 1 to 32, whole; `control.list.min-rows` 1 to 16, whole; a padding 0 to 16; `typography.line-height` and `menu.row-height` 1 to 4; `menu.padding` 0 to 4; `menu.gap` 0 to 16, whole; `menu.shadow-offset` 0 to 16; `terminal.line-ratio` and `terminal.curl-height` 0 to 0.5; `status.spinner-steps` 2 to 60, whole; `bar.bell-time` 0 to 499 ms; `status.spinner-turn` 100 ms to 10 s | gui/theme | [choice: each holds a value that draws sensibly; a value outside it draws nothing useful] §7.2 |
| `MaxTextPx` | 1000 px: the largest text that moseygui draws | gui/theme | [M: Gio's shaper keeps a glyph's size in 16 bits of 26.6 fixed point and panics at 1024 px] §7.2 |
| `MaxWeight` | 1000 | gui/view | [choice: a weight is a share, so a larger one only crowds out the others] §7.3 |
| the presses that wait | 64 | moseygui | [choice: far more than a user clicks while the server acknowledges] §7.3 |
| `MaxHostsFile` | 65,536 B: one hosts file (`hostlist.MaxFile`) | hostlist | [choice: 1024 names of 63 bytes] §7.1 |
| `MaxHostsNames` | 1024 names in the hosts file (`hostlist.MaxNames`) | hostlist | [choice: `MaxItems`, the most rows of one list] §7.1 |
| `MaxFieldText` | 1024 B: the text of one `TextField` of one line, one passphrase, one askpass line (`client.MaxSecret`). A `longText` field takes `MaxLongText` (§7) | a2ui, client, gui/secret | [choice: far longer than a passphrase that a person types; a press carries it in its context and in its edits, and two of it with the rest of an action event stay under `MaxKeyEvent`] §7, `ssh.md` §4.3.4 |

proto's memory for the UI is bounded by these [derived]:

- 32 connections with a line buffer of `MaxUILine` and a queue of
  `MaxOutQueue` each: 16 MiB.
- The surfaces. SSP keeps at most 17 versions (`ssp.md` §11), and proto
  keeps its own store. With copy on write they usually share their
  surfaces. In the worst case each of the 18 holds other surfaces, each
  at most `MaxUIDiff` in TLV form. Without the write counts and the
  pictures that is 18 MiB.
- The pictures add at most 64 × `MaxSurfaceImageBytes` to each
  version: 72 MiB over the 18. Their Go form is their bytes, so F is
  1.0 for them (the table below).
- The write counts add at most 64 × 1,621 B to each version: 1.8 MiB
  over the 18 [derived]. Their Go form is at most about 17 times larger
  [derived: a path of 256 empty tokens is 256 string headers of
  16 B, with the path's 256 B]: about 30 MiB.
- The decoded Go model is larger than its TLV form, by a factor F.
  F is at most 80.1 [M: step 22 (d), 2026-12-12,
  `MOSEY_MEASURE_UI=1 go test -run TestMeasureTheModelFactor -v
  ./internal/ui/a2ui`, the heap after the client's Apply of 200 copies
  of each surface; the rows of components measured again on 2026-12-27,
  after the property kinds and the calls of `docs/plans/base-catalog-and-themes.md` §3.2 and §3.4;
  all rows measured again on 2026-12-27 after `MaxLongText`, with no
  change, and the row of two `longText` values added; all rows measured
  again on 2026-12-28 after the pictures, with no change, and the row
  of pictures added; all rows measured again on 2026-12-28 after
  `CheckBox`, with no change, and the row of `CheckBox`es added; all
  rows measured again on 2026-12-28 after `ChoicePicker`, with no
  change, and its row added; all rows measured again on 2026-12-28
  after `Tabs`, with no change, and its row added; all rows measured
  again on 2026-12-29 after `Modal`, with no change: a `Modal` holds two
  children's ids, as a `Card` holds one, so it adds no row]:

  | surface (a create record body of at most `MaxSurface`) | F |
  |---|---|
  | five long strings | 1.1 |
  | 512 `Text` components | 19.8 |
  | 512 `CheckBox`es, each bound to a path of its own (14,011 B) [M: 2026-12-28] | 22.6 |
  | a `ChoicePicker` of `MaxOptions` options, all chosen in a list in the data model (4,067 B) [M: 2026-12-28] | 14.5 |
| a `Tabs` of `MaxTabs` tabs, each with a `Text` child (896 B) [M: 2026-12-28] | 19.2 |
  | two `longText` fields, one value of `MaxLongText` and one of the rest | 1.2 |
  | `MaxImages` pictures of `MaxSurfaceImageBytes`, and five strings (a body of 81,920 B with the pictures) [M: 2026-12-28] | 1.0 |
  | objects of one null member, in arrays | 35.5 |
  | small ints in arrays | 40.1 |
  | nulls in arrays | 80.1 |
| the hosts list of `testdata/schema/accept.jsonl`, 2 rows (282 B) | 16.1: 4.4 KiB |
| the same, 40 rows (1,080 B), the size of S14's list | 13.0: 13.7 KiB |

  The worst case is a value of one byte on the wire, a null, that is a
  `tlv.Value` of 80 bytes in memory.

The total is at most 16 MiB + 18 MiB × F + 30 MiB + 72 MiB: about
1.5 GiB with F = 80.1 [derived; 1.4 GiB before the pictures]. moseygui
also keeps the decoded pictures of each window: at most 64 MiB. The client holds the same surfaces, and the same bound holds
for it. This keeps `server.md` §6.3's rule that proto holds no
unbounded structure that an attacker controls. The bound is large, and
it is accepted [D: Dan, 2026-12-12]: it is the worst case of a hostile
sender, whose every version holds other surfaces made only of tiny
values. A normal surface is small: the hosts list with 40 rows holds
13.7 KiB in memory (the table above), and versions share their
unchanged surfaces.

## 16. Tests (all slices)

Each test name says what is true.

**Slice A**

- `handshake`, `transport`: the channel type `ui` is offered and
  answered as the intersection; a msg2 that names `ui` to a client that
  did not offer it fails Dial;
  `TestAUIFrameWithoutTheUIChannelIsDropped`,
  `TestAUIFrameReachesOnlyTheUIEndpoint`. The hello's fuzz target
  covers the new channel type.
- `ssp`, on `netsim` in `synctest`:
  `TestTwoEndpointsOnOneGridSendOneDatagramPerTick`,
  `TestTheTerminalGoesBeforeTheUIOnATick`,
  `TestABurstOfFragmentsGoesWholeOnOneTick`,
  `TestInputOnTheUIChannelStartsTheClientsChaff`,
  `TestEveryDatagramOnTheGridIsAtLeastTheChaffSize`.
- `e2e`: `TestARealSessionChaffsOnTheTickGridWhileTheUserTypes` also
  runs with the UI channel, and the wire shows one grid with one
  datagram on each tick.
- `netsim`: `TestTheGateProfilesDeliverAtTheirRate`,
  `TestEachGateProfilesQueueDropsBeyond32KiB` and
  `TestTheGateProfilesAreNotInProfiles`.
- `e2e`: `TestTheUIChannelKeepsKeyEchoLatency` (§3.9), runs 1 and 2.

**Slice B**

- `ui/tlv` and `ui/a2ui`: `FuzzDecode`: an accepted input re-encodes,
  without its unknown parts, to bytes that parse back to the same
  model, and to the same bytes when it has no unknown part; a tail or
  an unknown optional property changes nothing; an unknown critical
  property or type refuses the surface record and nothing else; a
  component of code 6 or 7 refuses the diff; no accepted diff leaves a
  surface over `MaxSurface` or more than `MaxSurfaces` surfaces; a
  refused diff changes no state (`versioning.md` §7).
- `ui/a2ui`: `TestADiffWithEverySurfaceAtItsRecordMaximumApplies`: 64
  surfaces that each change in every way give a diff within
  `MaxUIRecords` and `MaxUIDiff`, and the client applies it.
  `TestATerminalOrSurfacesFromTheWireIsRefused`.
- `ui/a2ui`: `FuzzSurfacesApply`: a refused diff changes no state; an
  accepted diff leaves a state within the bounds, and the sender's own
  diff from the old state gives it again.
  `TestARandomStateRoundTripsThroughItsDiff`: diff then apply gives the
  state that the diff was made towards, from every earlier version.
  `FuzzDecode` also holds each readable surface from the wire to the
  JSON checks: as a `createSurface` line it reads as the same surface.
- `ui/a2ui`: `FuzzCheckJSONLine`: a refused line changes no state; an
  accepted line converts to JSON and back, and to TLV and back, to the
  same model. The
  checker agrees with A2UI's schemas on the test documents (a negative
  control included, as S13 did):
  `TestTheCheckerAgreesWithA2UIsSchemas`. The schemas' verdicts are
  recorded once, by `internal/ui/a2ui/testdata/schema/check.py`, because
  a JSON Schema validator in Go is not in the standard library.
- `ui/a2ui`: `FuzzCheckCall`: a call that the wire takes has a JSON form
  that the JSON checks read back to the same call and take, and the
  reverse; `checkCall` agrees with a reference written apart from it.
- `uisock`: `FuzzLineReader` keeps the reader's bound and framing.
- `ui/a2ui`: `TestASurfaceAtTheLimitGoesInOneBurst` (§4.3).
- `server`: `TestASurfaceGoesWhenItsOwnerCloses`,
  `TestAnActionGoesOnlyToItsOwner`,
  `TestAnotherConnectionCannotChangeASurface`,
  `TestAFullOutQueueClosesTheConnection`,
  `TestCallAgentFunctionIsRefusedWithAnError`,
  `TestSurfacesStayWhileNoUIClientIsAttached`.
- `ui/a2ui`: `TestEveryActionAndErrorLineIsValidA2UI` (against the
  copied schemas, with an error line that names no surface). It is in
  `ui/a2ui` because `a2ui.AppendActionLine` and `uisock.MarshalError`
  write the lines that proto sends, and the schemas are there.
- `server`: `FuzzUIStoreLines`: lines from an owner on the session's
  own listener and one on an origin's. A refused line changes no state.
  After each line the store keeps the bounds of §15, each surface has
  one owner, and the shares of §5.1 hold. When the owners close, no
  surface stays.
- `client`: `TestTheTerminalClientNeverOffersUI`,
  `TestASurfaceWaitsForTheFirstScreen`,
  `TestAPressWaitsWhileTheUIEventsAreFull` (§3.8).
- `e2e`: `TestASurfacePainterIsGivenTheUIStateAfterTheFirstScreen`
  (§3.8).
- `ui/a2ui`: the UI event stream: the action event round-trips; its
  body bound and `MaxPendingInput` hold. `FuzzEventsApply`: a refused
  event changes no state, and an accepted event re-encodes to the same
  bytes.
- `e2e`: `TestAnActionWorksOnAConnectionWithNoTerminal` (§6);
  `TestTheUIChannelKeepsKeyEchoLatency`, runs 3 and 4.

**Slice C**

- `gui/layout`: placement (a group with no place goes to the default
  place; surfaces stack by seq), key routing (local actions first; a
  surface cannot bind a layout key; no keys without the focus; the
  layout's keys act in a surface's own window), clicks (a press on a
  new surface counts at once; after a `Button` press the focus goes
  back; a surface's own window takes the focus with the window; `focusNext` goes round the terminal and the surfaces in drawing
  order; a layout that names an action outside the local set is
  refused), and a fuzz target for `mosey_keys` and the layout file:
  `FuzzParse` (a refused file gives no layout; an accepted one is
  within `MaxSurface`, its JSON reads back as itself, its places agree
  with a reference walk from `root`, and each surface has exactly one
  place or window). A changed layout file applies at once; a refused
  one keeps the layout that shows and puts the error in the white bar
  (§11).
- `gui/theme`: a fuzz target for the theme file: a refused file changes
  no state, and a reference cycle is refused. A changed theme file
  applies at once; a refused one keeps the theme that shows (§7.2).
- The hosts list (§7.1): the hosts are the literal `Host` names of
  `ssh_config` and the names in `$XDG_STATE_HOME/mosey/hosts`, each
  once; `Host *` gives no host; `localhost` is first. The hosts file's
  parser has a fuzz target: an accepted file gives back its names
  through `Format` and `Parse`, a refused file gives no names, and an
  add keeps the file within its bounds. An add leaves a refused file as
  it is. The surface passes the client's checks, its frame is this
  machine in the local colour, and each press asks for its row's first
  name. The names of one destination share a row; another user, port,
  `ProxyJump` or `ProxyCommand`, `localhost` and a name that does not
  resolve each give a row of their own; the config is read once
  (`hosts` tests with fake configs, and the GUI harness).
  Plain `moseygui` shows no hosts list. `moseygui -list` shows it in
  one window of its own, with the app_id `mosey.machines`, and no
  session window; a HOST with `-list` is a usage error; the close of
  the hosts window ends the process and its sessions lists (the GUI
  harness, `app`'s `TestListShowsTheHostsListOnlyInAFrontendWithOneAndWithNoHost`).
- The copy question (§7.4): `gui/consent`'s tests: the text keeps the
  facts of both forms of the terminal's question, the surface is local
  and passes the client's checks, No comes before Yes, only Yes gives
  `yes`, and the first answer counts; `app`'s
  `TestAFrontendThatAsksGetsTheCopyQuestion`. The GUI harness: a host
  of a throwaway sshd with no mosey on its PATH; a press on No copies
  nothing and the list does not open; a press on Yes copies mosey,
  records the host, and the list shows.
- `gui/layout`: a surface's window has the app_id `mosey.` and its
  clean group, and a group with no safe byte gives `mosey.surface`
  (§11). `FuzzAppID` checks it for any group.
- The sessions list (§7.1, §3.7): `ipc`'s `FuzzSessions` holds the
  `Sessions` parser to a second reader of its layout; `handshake`'s
  sessions hello tests and `FuzzReadMsg1Hello` with a sessions server;
  `server`'s `TestASessionsClientGetsTheListAndEachChange`,
  `TestAPressOnTheSessionsListKeepsTheConnection`,
  `TestASessionsSessionRefusesTheTerminalAndForwarding` and
  `TestASessionsClientsEndEndsTheSession` on netsim in synctest, and
  `TestASessionsSessionListsTheUsersSessionsInProtosSandbox` with the
  real binary and proto's sandbox; `client`'s sessions tests on netsim;
  `e2e`'s `TestASessionsListComesThroughSSHWithTheHostsSessions`
  through a throwaway sshd, with a row for a session that runs there.
  It gives `app.Sessions` the sshd's config as `-F`, so it reads no
  `/etc/ssh` [D: Claude, 2026-12-14, Dan's standing call: a runner's
  system config held a directive that mosey's SSH refuses].
  `server`'s sessions tests also check the New session row, with no
  sessions too. `newwindow`'s `TestAPressOnTheSessionsListOpensAWindowOnThatHost`,
  `TestAHostileNameOrHostOpensNoWindow` and `FuzzForSessionsPress`
  check the command line of a press. `sessionsui`'s
  `TestASurfaceThatIsNotTheShapeIsDropped` and `FuzzCheck` hold the
  shape rule (§7.1): a surface that `Check` takes draws as the sessions
  list, by a reference that reads the renderer's tree, with no
  `mosey_keys`. The harness presses New session
  and sees a new window and one more session in the list. It then
  presses the window's own row and sees a new window take the session
  over, with the same shell.
- `gui/frame`: a claim never changes the colour; a root hop always
  makes the frame red; an unreadable hop chain shows the hops before
  the unknown one, the mark "unknown hop" and the root colour; the
  server shows once; frame-off holds only for a surface from the
  session's own listener in a `mosey localhost` session. A fuzz
  target: the facts show only printable bounded text, as the title
  bar's fuzz targets do, and no hop name makes a separator or a
  tick.
- The harness (`scripts/gui-smoke.sh`), in both modes: a test owner
  creates a surface with a `Text`, a `List` and two `Button`s; the key
  log shows
  `surface shown id= group= place= mode=`, `frame id= hops= claims=
  kind= colour= off=` and `surface focus id=`; a click on a button gives the
  owner an `action` line; the surface goes when the owner closes. In
  `separate`, `swaymsg get_tree` finds the surface's window. In
  `combined`, it finds one window. The key log gives each `Button`'s
  place as `surface button id= source= rect=`, so the harness can click
  it. The focus line is `surface focus id= window=`: the seq with the
  focus (0 for none), in the window `main` or the seq of a surface's
  own window. In both modes a press off the buttons gives the surface
  the focus, a key is then dropped and logged, and a press in the
  terminal gives the keys back. In `combined`, a key that the surface
  binds in `mosey_keys` then gives the owner an `action` line with the
  source `root`, the surface's binding of `Ctrl+Tab`, which the layout
  uses, is dropped and logged, and Ctrl+Tab moves the focus into the
  surface and back to the terminal. The line `bar focus=` says whether the
  terminal's frame draws at full strength. In `separate`, the surface's
  window takes the focus with the window, a key that the surface does
  not bind is dropped and logged, Ctrl+Tab acts there as the layout's
  `focusNext`, and a window that the user closes hides its surface. The
  window of a surface that its owner deletes closes, also on another
  workspace.
- The harness, the sessions list: a click on `localhost` in the hosts
  list logs `hosts press host=localhost` and `sessions open
  host=localhost id=`. The list shows as a surface of the group
  `sessions` with the local frame and a row for the window's own
  session: moseygui runs with `-s`, and the key log's `sessions list
  host=localhost names=` line holds that name. A press on the row logs
  `sessions press host= source= action=attach session=`, with a name
  that the list shows, and the list stays. When the session ends,
  moseygui ends the list's connection before it exits. In `separate`, the harness
  closes the list's window with sway: the key log says that the list
  ends and its connection closed. The second list opens by keyboard
  only (§12): the hosts window takes the keys with the window's focus,
  End and Home move the selection, and Enter opens the list (`hosts
  key host=localhost`), with the next seq. In that list, Tab selects
  New session, Space presses it, and Shift+Tab goes round to the first
  row. The copy question of `moseygui -new` is answered by keys too:
  Enter for Yes, and Tab and Space for No.
- The harness, the host's grant (§3.4): through a throwaway `sshd`,
  with `-F` and `IgnoreUnknown Mosey*`. With `MoseyForwardUI refuse`,
  the client's log says that no `ui` is offered, and a test owner's
  surface never shows. With `MoseyForwardUI allow`, moseygui asks
  nothing, and the owner's surface shows in a window of its own.
- `gui/view`: the keyboard selection (§12): the parts in drawing order,
  the start on the first `List`'s first row, no start with no `List`,
  each key of `Select` with the ends of a `List`, Tab and Shift+Tab
  round the parts, and the keys that are not taken.
- `gui/view`: `FuzzBuild`: on every surface that the checks of §5.3
  and §4.4 accept, `Build` stays within `MaxNodes`, gives each node its
  own key, keeps weights in their bounds, shows no `Terminal` or
  `Surfaces` in a remote surface, gives each action the surface's seq
  and an object as its context, and never changes the surface. It also
  holds the keyboard selection (§12): `Parts` gives only Buttons of the
  tree, and from any selection `Select` never panics, and never presses
  or selects a Button that is not in the parts.
- The test owner is `internal/testkit/uiowner`, a small Go program that
  the harness builds. It takes the socket as its argument, which the
  shell gives as `"$MOSEY_UI"`, so it reads no environment. It writes
  the lines of its stdin to the socket and prints the lines it reads.
  When its stdin ends it closes the connection. It is for tests only.
  The stage-one surfaces are the hosts list and the sessions list
  (§7.1).

**Slice D**

- `server`: `TestAnOriginListenerGivesItsHop`,
  `TestAProcessInAnOriginCannotAskForAListener`,
  `TestTheSameOriginNameGivesTheSameListener`,
  `TestAnOriginListenerDoesNotCheckTheUID`,
  `TestTheSpawnerRefusesAnOriginRequestOverTheLimit`,
  `TestAProcessInAnOriginCannotPassAsTheUserInAHandup`,
  `TestAnOriginCannotUseTheSessionsOwnLimits`.
- `ipc`: the fuzz target covers `Origin` and `OriginReady`.
- `server` (Linux): the namespace fact (§14.5): a foreground process in
  another mount, pid or user namespace sets the container colour with
  no mark, and a process in proto's own namespaces sets none.
- `ui/a2ui`: the line fuzz target covers `mosey_origin`: a refused
  request makes no origin and changes no state, as handup's
  `FuzzParseRequest` does for hand-up.
