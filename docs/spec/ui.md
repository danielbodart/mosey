# The UI framework (G20)

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **ui** slice. Packages:

- `internal/layers`: the container of typed sub-states that SSP syncs
  from the server to the client (§3).
- `internal/ui/a2ui`: the UI model. It holds the values, the
  components, the catalog as a Go table, the checks of A2UI JSON lines,
  the surfaces, the diff and the apply (§4, §5, §7). It imports
  `ui/tlv` to write and read the records.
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
- `internal/gui/theme`: the built-in theme and the theme file, in pure
  Go (§7.2).
- The UI parts of `internal/ssp`, `internal/handshake`,
  `internal/transport`, `internal/userinput`, `internal/server`,
  `internal/ipc`, `internal/client`, `internal/app` and `cmd/moseygui`.

This document implements G20 (`docs/plans/gui-and-platforms.md` §2,
Dan, 2026-12-09). It also uses G11, G18, G19, G21, D9, D11, D15 and
D26. PLAN §1 reason 4 applies to the whole UI: a remote program sends
data from a fixed catalog, never code. PLAN §2 and G20 win over this
document.

Other documents give the adjacent parts:

- `ssp.md` §1, §6.3, §12: SSP, the fit at mint time, and the action
  event.
- `versioning.md` §4, §8: the features `layers` and `ui`, and the
  element rule that the TLV follows.
- `server.md` §2.13, §2.15, §3: the session socket, the origin
  listeners and the IPC.
- `jump.md` §11: the minimal form of the session socket, which §5 grows.
- `screen.md` §5.8: the first-screen rule, which applies to the
  terminal sub-state.
- `docs/spikes/s13-a2ui/FINDINGS.md`: the spike that this design comes
  from. Production code does not import the spike. The spike's ideas
  are written again here and in clean code.
- `docs/spikes/s14-*/FINDINGS.md`: spike S14, which measures key-echo
  latency with a GUI surface before slice A (§3.9).
- `docs/plans/galley-surfaces.md`: stage two, in which galley shows its
  questions as surfaces. Stage one (this document) has no galley change.

Provenance tags:

- **[G20 (n)]**, **[G*n*]**, **[D*n*]**: a locked decision, with the
  item.
- **[A2UI]**: the A2UI v1.0 specification and schemas, read at commit
  aaf3b14 (S13 FINDINGS).
- **[S13 §x]**: a measurement or a fact in the S13 FINDINGS.
- **[RFC n]**: an RFC.
- **[M]**: our own measurement. A value marked "[M], to measure" is a
  target until its step records the result here.
- **[S14]**: a value that spike S14 measures and Dan then sets (§3.9).
  Until then it has no number.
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
| (2) Layers | the container, its sub-states, the features | §3, §4 | A, B |
| (3) Size | `MaxSurface`, never half a surface, the fit | §3.5, §4.3 | A, B |
| (4) Provenance | the hop chain, claims, the label | §8 | B (format), C (drawing) |
| (5) The socket | A2UI lines, ownership, actions | §5, §6 | B |
| (6) Origins | origin listeners | §14 | D |
| (7) The wire | the TLV under the element rule | §4.2 | B |
| (8) Placement | `mosey_group`, `Surfaces`, the modes | §11 | C |
| (9) Keys | `mosey_keys`, local actions, focus | §12 | C |
| (10) Clients | who advertises `ui`; the white bar | §3.4, §9 | B |
| (11) Stale actions | catalog documentation only | §10 | B |
| (12) Order | spike S14, then the latency gate | §3.9 | S14, A |

Dan's review of 2026-12-11 adds three parts that are not G20 items: the
stage-one surfaces, a hosts list and a sessions list (§7.1); the theme
(§7.2); and the namespace fact of a terminal (§14.5).

The work starts with a spike, then has four slices. Each slice lands as
small commits that pass `mise run check`. Do them in this order. G21 is
done, so item (12)'s condition "hand-up first" holds.

- **First, spike S14** (§3.9). It measures key-echo latency while a
  surface changes. Dan reads its results and decides before slice A
  starts.
- **Slice A, the container:** §3. No UI yet. The server sends a
  container with one sub-state, `terminal`. The latency gate (§3.9)
  must pass before the container is on by default.
- **Slice B, the `ui` sub-state and the socket:** §4 to §8 (§8 for the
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
| **container** | the object that SSP syncs from the server to the client: a set of typed sub-states (§3) |
| **sub-state** | one part of the container, with an id: `terminal` or `ui` |
| **surface** | one A2UI surface: an id, a flat list of components, a data model, an owner and a hop chain [A2UI] |
| **owner** | the socket connection that created a surface (§5.5) |
| **catalog** | the fixed list of component types and their properties that mosey knows (§7) |
| **group** | the value of `mosey_group`: a name that a far side gives to a surface (§11) |
| **place** | a `Surfaces` component in the local layout. It shows the surfaces of one group (§11) |
| **local layout** | the layout document on the client's machine. The user owns it (G18 layer 2) |
| **frame** | the native part around a surface or a terminal. It shows the facts of §13 |
| **hop** | one entry of a hop chain: a name, a role, and whether mosey measured it (§8) |
| **claim** | a hop that a relay adds. mosey did not measure it (§8) |
| **origin** | a set of processes that mosey trusts as one: the session, one container or one sandbox (§14) |
| **local surface** | a surface from the session's own listener, in a session on the client's own machine [G20 (1)] |
| **white bar** | the status line of the terminal client: the top row in reverse video (`client.statusLine`). R3's reconnect notice uses it |

---

# Slice A: the container

## 3. The container (G20 items 2, 3 and 12)

> **Under rewrite (G20 (i), Dan, 2026-12-11).** The UI goes on its own
> SSP instance, on its own D15 channel, not in a container on the
> terminal's channel. The fit, the hold, `UIHold` and `UIStarve` go.
> This section changes after spike S14's findings. Do not build from it.

### 3.1 Sub-states

SSP syncs any `ssp.State` (`ssp.md` §1). The object from the server to
the client becomes `layers.State`, a container of typed sub-states
[G20 (2)]. The object from the client to the server stays
`userinput.Stream`. An action travels in it as an event (§6).

| id | name | sub-state | Critical | Why |
|---|---|---|---|---|
| `0x01` | `terminal` | `*screen.Grid`, unchanged | yes | it is the screen. A client that drops it draws a wrong screen |
| `0x02` | `ui` | `*a2ui.Surfaces` (§4) | yes | it instructs: it makes surfaces that take the user's actions |
| `0x03`–`0x7F` | | unknown: an error | yes | |
| `0x80`–`0xFF` | | unknown: skipped, changes nothing | no | |

- Bit 7 of the id marks a sub-state that a receiver may ignore, as for
  userinput events (`versioning.md` §3).
- A known id that the connection did not negotiate is an error. The
  `ui` sub-state needs the feature `ui` (§3.4). A client that gets a
  `ui` record without it refuses the diff (§9).
- Each sub-state is a value of its own type. `layers` imports `screen`
  and `ui/a2ui`. Neither of them imports `layers`, `ssp` or the other
  [G20 (2): the UI packages import nothing from the terminal side].

### 3.2 The diff

```
diff    = count uvarint (0..MaxSubStates) record*
record  = len uvarint (1..bytes left) id u8 subdiff
subdiff = the rest of the record: the sub-state's own diff
```

- The records are in increasing order of id. Each id is in the diff at
  most once. So the `terminal` record is always first [G20 (2)].
- A record is in the diff only when its sub-state changed from `from`
  to `to`. The diff is the list of the sub-diffs that changed
  [G20 (2)]. A diff with count 0 is the identity.
- The records follow `versioning.md` §8.2 rule 7: a count, then a length
  and a body for each. The sub-diff fills the rest of the body and
  takes no tail. Reason: each sub-diff is a format of its own, and it
  is open by its own rules. A later field goes in a new sub-state.
- `MaxSubStates` = 8 [choice: four times the two that exist]. The count
  is checked against it before any record is read.

### 3.3 Apply, Equal, Clone

- **Apply** checks the whole diff before it changes anything: the
  count, each length against the bytes left, the order of the ids, an
  unknown critical id, a known id that was not negotiated. Then, in
  this order:
  1. It applies the `ui` sub-diff to a copy on write of the `ui`
     sub-state (§4.4). The copy costs only the map of pointers.
  2. It applies the `terminal` sub-diff in place, with
     `screen.Grid.Apply`. That Apply leaves the grid unchanged on error
     by itself. So the client clones no grid on the key-echo path.
  3. If both succeed, it commits the `ui` copy. If one fails, it drops
     the copy, and the container is unchanged.

  This keeps `ssp.md` §1's rule: Apply leaves the receiver unchanged on
  error. A later sub-state goes to a copy, as `ui` does, before the
  `terminal` sub-diff.
- **The first-screen rule** (`screen.md` §5.8) applies to the
  `terminal` sub-state, as before. The client's version 0 of it is
  `screen.FromServer()`. The first `terminal` sub-diff that changes
  anything must hold ROOT and HOST.
- **No surface before the screen.** On a connection with a terminal,
  a client refuses a `ui` record until its `terminal` sub-state holds
  ROOT and HOST. A surface's frame needs those facts (§13). The server
  sends both in one diff, and the `terminal` record is first, so an
  honest server never meets this rule.
- **Equal** is true when each negotiated sub-state is equal. A
  sub-state that the connection did not negotiate is not compared. So
  a change to surfaces costs a client without `ui` no frame (§9).
- **Clone** clones each sub-state. The `ui` sub-state shares the
  surfaces that did not change (copy on write, §4.4). So the `Window`
  = 16 versions that SSP keeps usually cost little more than one. In
  the worst case each version holds other surfaces (§15).
- **The stamps.** The container keeps times that are not part of its
  value: the time of the last key event, the time of the last UI change
  of more than one fragment (§3.5), and for each waiting surface change
  the time at which it entered `pending`. proto calls `Typed()` on its
  container when it writes a key event to the pty. When proto changes a
  surface, the container stamps the change with `time.Now()`. Equal
  ignores the stamps. Clone copies them.

### 3.4 The features `layers` and `ui`

The container and the `ui` sub-state are named features [G20 (2)]
(`versioning.md` §4):

| code | name | the client offers it | the server sends |
|---|---|---|---|
| `0x02` | `layers` | always, from the build that adds it | the container of §3.2 |
| `0x03` | `ui` | only with `layers`, and only if it has a renderer (§9) | `ui` records in the container |

- A refused diff ends the session (`screen.md` §5.9). So both need a
  feature, by `versioning.md` §4.
- The server answers with the intersection, as for `jumped`. It never
  answers `ui` without `layers`.
- **A peer without `layers` gets today's screen diff** [G20 (2)]. The
  server's container is then in **bare** mode: its diff is the
  `terminal` sub-diff alone, with no count and no record framing. Its
  Apply on the client applies a screen diff. One type does both. So the
  endpoint's types do not change at run time. The mode comes from the
  negotiated features when the endpoint is made.
- `transport.Offer` gets a list of features in place of `Jumped bool`.
  `transport.Conn` gets `Understands(handshake.Feature) bool`. The
  server's hello offers every feature it knows.
- The hello stays within `MaxHello` = 34 bytes: a hello with five
  channels and three features is 16 bytes (`transport.md` §3.6)
  [derived].

### 3.5 What goes in a version: the fit (G20 item 3)

`ssp.md` §6.3 numbers a version from the whole of `pending`. That
cannot keep two rules of G20 (2) and (3): the UI uses the space that
the terminal leaves, and the container never sends half a surface. So
SSP gets one optional hook (`ssp.md` §6.3):

```go
// Room is the space for the diff of one version from acked.
type Room struct {
	Fragment int // a diff of at most this goes in one fragment
	Burst    int // a diff of at most this goes in one burst
}

// Fitter is an optional interface of a local object.
type Fitter[S any] interface {
	// Fit returns the state to number next: a state between latest and
	// pending (the receiver), whose diff from acked fits room where it
	// can. Later changes to pending do not change next. retry is the
	// time at which a change that waits can go, or zero.
	Fit(acked, latest S, room Room) (next S, retry time.Time)
}
```

- At mint time, if `pending` is a `Fitter`, the endpoint numbers
  `next` = `pending.Fit(sent[acked], sent[latest], room)` in place of a
  clone of `pending`.
- If `next` is `Equal` to `sent[latest]`, the endpoint mints nothing.
  `changeAt` stays set. The endpoint tries again at the next ack, the
  next `Set`, or at `retry`. So a fit that adds nothing never sends an
  identical version.
- If `next` is not `Equal` to `pending`, the endpoint arms `changeAt`
  again at once. So the rest goes in a later version.
- `room.Burst` = `Burst` × `Chunk` − `InstructionHeaderMax` = 18,747
  bytes, or 18,235 bytes with `jumped`. `room.Fragment` = `Chunk` −
  `InstructionHeaderMax` = 1,152 bytes, or 1,120 bytes with `jumped`
  [derived: `ssp.md` §11]. DEFLATE never makes an instruction body
  longer than its diff (`ssp.md` §4.1). So a diff within `room.Fragment`
  goes in one fragment, and a diff within `room.Burst` in one burst.

**The terminal goes first in time, not only in bytes.** `ssp.md` §6.3
mints no new version while a multi-fragment instruction is not acked.
A key echo that comes then waits at least one round trip. So the fit
makes a version with more than `room.Fragment` bytes of UI only out of
the **hold**. The hold is the time `UIHold` after a key event, and
after a UI change of more than `room.Fragment` bytes. `UIHold` has no
value yet: it is to measure in S14 [S14] (§3.9). It must be longer than
the gap between a typist's keys. It also limits a hostile owner to one
large version in each `UIHold`. In the hold, the UI gets only the room
that is left in one fragment [G20 (2), (12)].

The container's `Fit`:

1. The `terminal` sub-state is always `pending`'s. The terminal never
   waits for the UI [G20 (2)].
2. The `ui` sub-state starts as `latest`'s. A surface change that a
   version already carries stays in each later version. So a version
   never takes a surface back to an older state.
3. The room is `room.Fragment` in the hold, else `room.Burst`.
4. Then it adds whole surface changes from `pending`, in the order of
   seq, while the diff from `acked` stays within the room. A surface
   change is all that changed in one surface from `latest` to
   `pending`. It goes whole or not at all. So the container never sends
   half a surface [G20 (3)].
5. Out of the hold, if no surface change fits and the oldest waiting
   change has waited `UIStarve`, it goes anyway. `UIStarve` has no
   value yet: it is to measure in S14 [S14] (§3.9). Without this, a
   terminal that prints much all the time could keep a surface out for
   ever.
   That version then takes more than one burst. SSP paces it as any
   large diff. In the hold, a change that does not fit waits for the
   end of the hold. So a person who types for a long time holds a large
   surface back, and the terminal goes first.
6. The room counts raw bytes. A terminal diff that compresses well thus
   leaves less room than it could. This is safe, and it keeps the fit
   free of compression work.
7. Fit reads the time with `time.Now()`, and it records the time of a
   UI change of more than `room.Fragment` bytes in the stamps (§3.3).
   `next` shares no mutable part with `pending` (copy on write, §4.4).
   `retry` is the end of the hold or the time at which the oldest
   waiting change starves, whichever is first.

**Progress.** A surface change is never longer than the surface's whole
create record (§4.4). A create record is at most `MaxSurface` + 4 bytes
(§4.3), less than `room.Burst`. So when `acked` = `latest`, out of the
hold, each surface change fits in a version with no terminal change
[derived]. When `latest` holds changes that are not acked, the diff
from `acked` can fill the room, so that no new change fits. Then
progress comes from the acks: each ack makes the diff from `acked`
smaller. `UIStarve` covers a terminal that never stops, and the end of
the hold covers the typist.

### 3.6 Bounds

- The client's `Config.MaxRemoteBytes` with `layers` is
  `screen.MaxDiff` + `MaxUIDiff` + 32 [derived: the count and two
  record headers are at most 1 + 2 × (5 + 1) = 13 bytes]. In bare mode
  it is `screen.MaxDiff`, as today.
- SSP's reassembly bounds follow from `MaxRemoteBytes`, as today
  (`ssp.md` §5).

### 3.7 A connection with no terminal

A container with no `terminal` sub-state is valid [G20 (2)]. Its
diffs have no `terminal` record, and "no surface before the screen"
does not apply. Each surface's frame then takes the server from the
client's own path, which ends at that server, and the rest from its
hop chain (§8). Stage one makes such a connection: a host's sessions
list comes on it (§7.1). A jump connection (`jump.md` §5) also has no
terminal, but it has no SSP at all. How the two relate is open (§7.1).

### 3.8 The client

- `client.Session` makes its endpoint with `layers.State` as the remote
  object, bare when the server did not answer `layers`.
- Prediction and the renderer take the `terminal` sub-state:
  `layers.State.Terminal() *screen.Grid`. The client's `predictor`,
  `painter` and `statusLine` work on that grid as today.
- The `ui` sub-state goes to a `client.SurfacePainter`, if the
  frontend has one (§9). The terminal client has none.

### 3.9 Spike S14 and the latency gate (G20 item 12)

The container lands as the default only after a netsim run shows no
change in key-echo latency [G20 (12)]. The thresholds of that run come
from a measurement, not from a guess (Dan, 2026-12-11). So spike S14 is
the first step of G20, before slice A.

**Spike S14** measures. It does not pass or fail.

- It is a throwaway spike in `spikes/s14-*`, a module of its own, as
  S1 to S13 are. Its findings go in `docs/spikes/s14-*/FINDINGS.md`.
  Production code does not import it.
- **The case.** On each profile of `netsim.Profiles()`, in
  `testing/synctest`, a person types in the terminal while a GUI
  surface changes. There are three changes: a small progress value, a
  list refresh, and a refresh of a large surface.
- **The designs.** It measures the same case for three designs:
  1. the terminal alone, as today;
  2. one shared SSP channel: the `layers` container of G20 (2), with
     the fit and the hold of §3.5;
  3. the UI on its own SSP instance, on its own D15 channel.
- **The measure.** Key-echo latency: p50, p95 and p99, and the latency
  of the keys that overlap a large UI change.
- **Background.** The known coupling is `ssp.md` §6.3: a multi-fragment
  instruction holds new versions until it is acked. Design 3 removes
  only that coupling. A separate channel still shares the UDP path and
  its bandwidth.
- For design 2 it also gives the values of `UIHold` and `UIStarve`
  (§3.5).

**Dan reads the results and decides.** If the shared channel costs
little, G20 (2) stays, and the measured values become the thresholds of
the gate below. If it costs a lot, Dan reviews G20 (2) before any step
of slice A.

**The gate.** It applies when G20 (2) stays.

- **The test:** `TestTheContainerKeepsKeyEchoLatency` in
  `internal/e2e`. It is in `testing/synctest` on `netsim` (D18). It
  uses the real client and server in process, as `echoTimes` in
  `latency_test.go` does.
- **The runs.** For each profile of `netsim.Profiles()`, with the same
  seed, it types the keys of S14's case and measures the virtual time
  from each key to its echo on the client's screen. Four runs:
  1. **bare:** the client does not offer `layers`.
  2. **layers:** `layers` and no surfaces.
  3. **layers + ui** (from slice B): a test owner on the session socket
     makes the surface changes of S14's case.
  4. **a hostile owner** (from slice B): a test owner changes most of a
     surface of `MaxSurface` bytes in each message, as fast as proto
     takes the messages.
- **The measure:** p50, p95 and p99 of key to echo, for each run and
  profile. For runs 3 and 4 also the **overlapping keys**: the keys
  whose echo the server made while a UI change of more than
  `room.Fragment` bytes was not acked.
- **Pass:** for each profile, the values of runs 2, 3 and 4 are within
  the thresholds that Dan sets from S14's results [S14]. The test logs
  the table with the maximum of each run. The table is recorded here as
  [M] when slice A lands (run 2) and when slice B lands (runs 3 and 4).
- **If it fails,** stop and tell Dan. Do not change SSP's timing to pass
  it, and do not change the thresholds. The likely cause is `ssp.md`
  §6.3's rule that a multi-fragment instruction holds new versions
  until it is acked. The hold of §3.5 is there to keep it away from a
  key echo.

Thresholds [S14]: Dan sets them after S14.

Results [M]: to measure in steps A4 and B9.

---

# Slice B: the `ui` sub-state and the socket

## 4. The `ui` sub-state (G20 items 2, 3 and 7)

### 4.1 The model

The `ui` sub-state is the set of surfaces of one session. S13 built the
same model (`synced.Panels`, S13 §6). It is written again here.

A surface has:

| part | what | who writes it |
|---|---|---|
| id | the A2UI `surfaceId`: 1..`MaxID` bytes of ASCII letters, digits and `_`, not first a digit [S13: a subset of UAX #31]. It is unique only in its owner's connection, and only proto holds it (§5.5) | the owner |
| catalog | the catalog id; version 1 knows only mosey's (§7) | the owner |
| group | `mosey_group`, or none (§11) | the owner |
| label | `mosey_label`, or none (§8) | the owner |
| keys | `mosey_keys`, or none (§12) | the owner |
| frame | `mosey_frame` = `"off"`, or none (§13) | the owner |
| send data model | A2UI's `sendDataModel` flag (§5.4) | the owner |
| components | a map of component id to component, with one `root` [A2UI] | the owner |
| data model | one JSON object [A2UI], in a canonical form: object members sorted and unique (S13 `a2ui/value.go`) | the owner |
| hops | the hop chain (§8) | proto, never the owner |
| seq | the order of creation in the session: a counter that only goes up. It is the surface's key in the sub-state, the TLV and the action event | proto |

The owner and the `surfaceId` are not in the sub-state. Only proto
knows them (§5.5). So the ids of two owners never collide, and an origin
cannot take an id that the session's own tools use.

### 4.2 The TLV (G20 item 7)

The wire form is S13's TLV, under the element rule of `versioning.md`
§8 [G20 (7)]. The `ui` sub-diff is a list of records:

```
uidiff  = count uvarint (0..MaxUIRecords) record*
record  = kind u8, len uvarint, body
```

Bit 7 of the kind marks a record that a receiver may ignore.
`MaxUIRecords` = 18 × `MaxSurfaces` = 1,152 [derived: each surface in
`to` gives one create, or one update and at most 16 data records
(§4.4); each surface in `from` that went gives one delete; so at most
17 × 64 + 64 records].

| kind | record | body | Critical |
|---|---|---|---|
| `0x01` | create | surface fields, then a tail (below) | yes |
| `0x02` | update | seq, components (records), then a tail | yes |
| `0x03` | data | seq, path, value, then a tail | yes |
| `0x04` | delete | seq, then a tail | yes |
| `0x05`–`0x7F` | unknown: an error | | yes |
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
  newer moseygui" [choice]. A later create of that id replaces it. A
  delete removes it. Other records for it are skipped.
- A value has no tail. The value tags are closed (below).

**Values** keep S13's tags: 0 null, 1 false, 2 true, 3 zigzag int,
4 f64 little-endian, 5 str, 6 array (count, then values), 7 object
(count, then key str and value each, keys sorted and unique). An
integer within ±2^53 is an int, never a float. NaN and infinity are
refused. Every varint is minimal. A string has no C0 control other than
TAB and LF [choice: they draw nothing, and the rule bounds the JSON
form, §15]. The value tags are closed: an unknown tag is malformed.

**Canonical.** The encoder writes every field of this document and no
tail. What a decoder accepted re-encodes, without tails, unknown
optional properties and unknown flag bits, to bytes that parse back to
the same model (`versioning.md` §7 item 4). Only for an input with no
unknown part must the re-encoding be the same bytes. So an older client
does not refuse a newer server's diff.

The component ids go as strings. Short numbers for them (G18) are
left for later. They save about a third of a small
update [S13 §9 question 1]. Add them only when a measurement shows a
need.

### 4.3 The size of one surface (G20 item 3)

`MaxSurface` = 16,384 bytes: the most that one surface's create record
body may be [G20 (3)]. The whole create record, with its kind and
length, is then at most 16,388 bytes. Proto refuses a message that would make a
surface's create record longer (§5.3).

- **Why this value.** It fits in one burst with a terminal diff. One
  burst holds `room` = 18,235 bytes with `jumped` (§3.5). A surface at
  the limit leaves 1,851 bytes for the terminal sub-diff, a record
  header and the container's framing [derived]. A key echo is much
  smaller.
- **The measure.** `TestASurfaceAtTheLimitGoesInOneBurstWithAnEcho` in
  `internal/layers`, on every netsim profile in `synctest`. A server
  endpoint holds a surface of exactly `MaxSurface` bytes of data that
  DEFLATE cannot compress, and a key echo comes at the same time. The
  test checks that the instruction has at most `Burst` fragments with
  the `jumped` chunk, and that the client holds the surface one frame
  interval plus one path delay after the change, on `LAN`. It also
  finds the largest surface that still fits, by halving, and logs it.
  Record that value here as [M].

Result [M]: to measure in step B4.

A program pages large data, as a native list view does [G20 (3)]. It
sends the rows that show, and it changes them when the user scrolls.
The catalog's documentation says so (§10).

### 4.4 The diff and the apply

- **Diff** from `from` to `to`: in the order of seq, for each surface
  that changed. A new surface gives create. A surface that went gives
  delete. A surface whose components went gives create. Another changed
  surface gives update for changed or new components, and data at the
  deepest changed path (null deletes). It gives at most 16 data records
  for one surface. When it needs more, it sends one data record with
  the whole data model at path `/` in their place [S13
  `a2ui/surface.go`]. If the records of one surface together would be
  longer than its create record, it sends create in their place. So a
  surface change is never longer than its create record, and a diff
  has at most `MaxUIRecords` records [derived].
- **Apply on the client** is hostile input. It checks every record in
  full on copies, then commits all of them, or none (S13 §6):
  - each record against the bounds of §15 and the catalog of §7;
  - the component codes 6 (`Terminal`) and 7 (`Surfaces`) are refused
    in every surface from the wire. They are only for the local layout
    (§7). A diff that holds one is refused, and the session ends
    (`screen.md` §5.9). So no document from the far side can shape,
    hide or hold a frame, or show the terminal [G20 (1)];
  - a create with a hop chain that does not start with a measured hop
    is refused (§8);
  - the result: Apply encodes the create record of each changed
    surface on its copy. It refuses the diff if a body is longer than
    `MaxSurface`, or if the sub-state would hold more than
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
`MaxUILine` = 131,072 bytes (§15). The value follows from the size of a
surface (`MaxSurface`, §4.3). If S14 or G20 (3) changes that size,
`MaxUILine` changes with it. It is a bound open to discussion, not a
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
  them [A2UI].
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
   `MaxDepth`.
4. The limits of §15 on the connection and the session.
5. The result: proto applies the message to a copy of the surface and
   encodes its create record. If the record is longer than
   `MaxSurface`, the message is refused.

Then proto commits the change and calls `Set` on the container.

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

`surfaceId` is the id that the message named, or `""` when it named
none [A2UI `renderer_to_agent.json`: a generic error has a `code` and a
`message`, and exactly one of `surfaceId` and `functionCallId`; no
surface id is empty, so `""` names none]. None of the codes is one of
A2UI's validation codes, so each line is a generic error. `message` is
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

proto sends three kinds of line to an owner [G20 (5)]:

- **`action`**: a user's action on one of its surfaces (§6).
  ```
  {"version":"1.0","action":{"name":N,"surfaceId":S,"sourceComponentId":C,"timestamp":T,"context":{…}}}
  ```
  `timestamp` is the time at which proto read the event, in RFC 3339
  form with milliseconds [RFC 3339]. `context` is the context that the
  client resolved at the press.
- **`error`**: §5.3.
- **`sendDataModel`**: when the surface was created with
  `sendDataModel` true, each `action` line also carries the surface's
  data model, as proto holds it, in
  `action.metadata.extensions.mosey_dataModel`. A2UI v1.0 puts the data
  model in the metadata of the A2A message that carries the action
  [A2UI `agent_to_renderer.json`, `sendDataModel`]. The socket has no
  such envelope, and `action.metadata` permits only `extensions`
  [A2UI `renderer_to_agent.json`].

The exact member names are A2UI v1.0's `renderer_to_agent.json`. Step
B1 copies A2UI's schemas into `internal/ui/a2ui/testdata` (test only).
A `README` there gives the source URL, the commit, and the copyright
line: "Copyright Google LLC", Apache-2.0. If A2UI has a `NOTICE` file,
B1 copies it there too. B1 also adds a line for the schemas to
`DEPENDENCIES.md`. mosey is Apache-2.0 too (PLAN D2), so it needs no
second licence text. A test checks each A2UI message line that proto writes,
`action` and `error`, against them. The `mosey_handup` and
`mosey_origin` answer lines are mosey's own, not A2UI messages, and
their own tests check them.

Each connection has an out queue of at most `MaxOutQueue` bytes (§15).
An owner that does not read fills it. proto then closes the connection,
and its surfaces go [choice: proto must not hold unbounded memory,
`server.md` §6.3]. The value of `MaxOutQueue` is a bound open to
discussion, not a hard limit (§15).

### 5.5 Ownership and lifetime

- A surface belongs to the connection that created it [G20 (5)]. proto
  keeps the owner beside each surface. The owner is not in the
  sub-state.
- Its actions go only to that connection [G20 (5)].
- When the connection closes (EOF, a framing error, a full queue, the
  session's end), proto deletes each surface it owns, in one `Set`
  [G20 (5)].
- An action for a surface that has gone, or whose owner has gone, is
  dropped. proto logs it at debug level.
- The surfaces stay while no client is attached, and while a client
  without `ui` is attached [G20 (10)]. A `ui` client that attaches gets
  them all in its first diff.

### 5.6 A `SecretField` value is never in the data model

A `SecretField` value is never in the data model [G20 (5)]. The catalog
of version 1 has no `SecretField` (§7). It comes with the galley inbox
(G19), in stage two at the earliest (`docs/plans/galley-surfaces.md`).
The rules for it are written when that surface is specified.

## 6. The action event (G20 item 5)

An action goes from the client in its input stream, then to the owner's
socket as a JSON line [G20 (5)].

| kind | event | body | Critical | Why |
|---|---|---|---|---|
| `0x03` | action | seq uvarint, name str, source component id str, context value (an object, §4.2), then a tail | yes | it instructs: the owner acts on it |

- The client sends it only on a connection that negotiated `ui`. So
  the server always knows it, and it needs no ignorable bit. S13 §9
  question 2 asked for an ignorable kind for an older server. The
  feature makes that unnecessary.
- The body is at most `MaxKeyEvent` = 4096 bytes, as every event
  (`ssp.md` §10.1). The renderer does not send an action whose event
  would be longer. It logs it. It counts toward `MaxPendingInput`, as
  every event.
- The context is resolved at the press, from the client's copy of the
  data model [A2UI].
- **The body is hostile input** to proto. `userinput`'s Apply checks it
  in full before the stream changes: the varints minimal, the name and
  the component id of their grammars and within `MaxID`, the context
  value by §4.2's value rules (the closed tags, the C0 rule, sorted
  unique keys) and within `MaxString`, `MaxItems` and `MaxDepth`. A
  refused event refuses the diff.
- proto finds the surface by seq. It writes the owner's `surfaceId`
  into the action line (§5.4).
- proto reads the events in stream order (`ssp.md` §10.1). It writes
  key events to the pty. It sends each action to the owner's queue, and
  counts it as consumed at once. So an action waits only behind the
  keys typed before it.
- An action event on a connection without `ui` is a protocol error:
  the client broke the feature rule.

## 7. The catalog, version 1

The catalog grows only when a real surface needs a component (G20,
reason). Version 1 has what the stage-one surfaces and the local
layouts need. The stage-one surfaces are a **hosts list** and a
**sessions list** (§7.1). galley's approval surface is stage two
(`docs/plans/galley-surfaces.md`). It uses the same components.

| code | component | properties (critical in bold) | used by |
|---|---|---|---|
| 1 | `Column` | **children**, justify, weight | all |
| 2 | `Row` | **children**, justify, weight | all |
| 3 | `Text` | **text**, variant (`body`, `caption`, `title`), weight | the hosts list, the sessions list |
| 4 | `Button` | **child**, **action**, variant (`default`, `primary`, `borderless`), weight | a host, a session |
| 5 | `List` | **children** (ids or a template), weight | the hosts list, the sessions list |
| 6 | `Terminal` | **substate** (default `terminal`), weight | the local layout only |
| 7 | `Surfaces` | **group** (`""` is the default place), frame (`bar`, `line`), weight | the local layout only |

- `children` is a list of ids, or a template `{componentId, path}` over
  a list in the data model [A2UI]. A template binds each row's value,
  never its position (§10).
- An optional property with an enum value reads an unknown value as
  its default (`versioning.md` §8.2 rule 5).
- `Terminal` and `Surfaces` are only for the local layout. proto
  refuses them from the socket, and the client refuses them in every
  surface from the wire (§4.4). `Terminal` refers to a terminal sub-state
  by its id [G20 (2)]. In version 1 a connection has one, `terminal`.
- There are no catalog functions in version 1. A `{"@call"}` binding
  is refused. `formatString` comes when a surface needs it.
- **No `Tree` component.** The two lists use `List`. If they look ugly,
  Dan reviews a `Tree` (Dan, 2026-12-11).
- The catalog id is `"https://github.com/danielbodart/mosey/catalog/v1"`
  in JSON, and 1 in the TLV. `docs/spec/catalog.json`, made from the
  Go table by a test, is its A2UI JSON Schema form [S13 §3.2].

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
  a machine" writes to it too. Its form is written here at its step.
- `localhost` comes first.
- A click on a host opens that host's sessions list. This is also true
  for `localhost`, so the code is the same for each host.

**The sessions list** belongs to the host's server.

- That host's server owns the surface. It sends it on a connection with
  no terminal (§3.7, G20 (2)). So a real remote owner uses the wire,
  the frame and the hop chain. Which part of the server owns the
  surface is open. Its step writes it here first.
- Each row holds the record that `mosey -list` prints
  (`bootstrap.md` §9.4).
- The surface shows its frame. The frame-off rule of §13 stays strict,
  so a remote sessions list cannot switch its frame off. A thin `line`
  frame is good.
- The connection stays open. A click on a session attaches through
  it. So each host needs one login and one agent approval.
- **Open, to learn in the build:** how an attach uses a connection that
  is already open. It relates to G21's jump connection, which also has
  no terminal (`jump.md` §5).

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
variant `primary` uses the button's primary tokens. The map is written
here at its step.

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
- **The built-in theme** is a Go value of the same structure. It holds
  the Dracula colours and the terminal palette, which today are Go
  constants in `internal/gui/theme/theme.go` (G6). The file overrides
  it.
- **Why a file in a format of its own.** Gio has no style format:
  `material.Theme` is a Go struct. The Go team's frozen
  `golang.org/x/exp/shiny/widget/theme` is also only a Go struct.
- **A watch.** moseygui watches the file, as it watches the layout file
  (§11), and applies a change at once. A refused file keeps the theme
  that moseygui shows. moseygui shows the error in the white bar and
  logs it.
- **The parser** has a fuzz target. The file is the user's own, but the
  parser must refuse bad input with no change of state (AGENTS.md).

## 8. Provenance: the hop chain (G20 item 4)

Each surface carries a hop chain [G20 (4)]. Only mosey writes a hop.

A hop is a record of the create record's `hops` list:

| field | form | Critical | meaning |
|---|---|---|---|
| role | u8: 1 host, 2 root, 3 container, 4 sandbox. An open set | yes | what the hop is, and its trust colour (§13) |
| claim | u8: 0 measured, 1 claim | yes | whether mosey measured it |
| name | str, 1..`MaxHopName` bytes | yes | the host, container or sandbox name |
| signature | bytes, 0 for none | no | reserved for signed hops |
| tail | | | |

- A role that the client does not know refuses the hop, and so the
  surface's record (rule 6). The surface shows as unreadable (§4.2). Its
  frame shows the hops before the unknown one, then the mark "unknown
  hop", and it takes the root colour [choice: a new role, such as a VM,
  must not show with a colour that is too safe; the most alarming
  colour is the safe one] (§13).
- **Hop names on the client.** A hop name from the wire is hostile. The
  client cleans each one with `titlebar.HopName` before it draws it. So
  no name can draw a separator (›), a tick or a space, and no name can
  look like more hops.
- **The signature** is the optional field that G20 (4) keeps. Version 1
  writes length 0 and reads nothing from it. Signed hops (the
  hop-provenance exploration) can turn a claim into a measured hop later.
- **Who writes which hop.** proto writes the hops when a surface is
  created, from the owner's connection:
  - on the session's own listener: one hop, role `host` (origin
    `user`) or `root` (origin `root`), with the server's host name
    (`server.md` §2.11), measured;
  - on an origin's listener (slice D): the same host hop with role
    `host`, then a hop with the origin's role and name, measured
    (§14).
- **The client's hops.** The client knows its own path: this machine,
  a jump host (G21), the server. It draws them in front of the
  surface's hops, as `titlebar.Host` does today. It writes nothing into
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

- A client advertises `ui` only if it has a renderer [G20 (10)].
  moseygui does. The plain `mosey` never does. Both advertise `layers`.
- The frontend says so: `app.Frontend` gets an optional
  `client.SurfacePainter` with `Surfaces(*a2ui.Surfaces)` and an
  `Actions() <-chan a2ui.Action`. The client offers `ui` only when the
  frontend has one.
- **A `ui` record without the feature.** The client refuses the diff
  with an error that wraps `ssp.ErrProtocol`: "protocol error: the
  server sent surfaces that this client did not ask for". As for every
  refused diff, the session's connection ends (`screen.md` §5.9). The
  client draws the error in the white bar, then exits with status 1 and
  the same line on stderr [G20 (10)].
- The terminal client draws no surfaces and shows no notice
  [G20 (10)]. With `layers` and no `ui`, it gets no `ui` record at all.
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
- **The watch.** moseygui watches the layout file and the theme file
  (§7.2), with inotify on Linux and kqueue on macOS, through
  `golang.org/x/sys` (no new dependency). It applies a change at once.
  A refused file keeps the layout that moseygui shows (at start, the
  built-in one). moseygui shows the error in the white bar and logs
  it. The watch sits behind a portable function. On another platform
  it returns `errors.ErrUnsupported` (AGENTS.md), and moseygui reads
  the files only at start.
- **The modes** are `separate` and `combined` [G11, G20 (8)]. The local
  layout says which, in `mosey_mode` in its `createSurface.metadata
  .extensions`. The default is `separate` on the desktop.
  - `separate`: each surface has its own native window. The local layout
    is a template for one window. A session's window shows its
    `Terminal`. Each surface of a group with no place gets a window of
    its own. moseygui opens these windows in its own process, as more
    `gioapp.Window`s, because the surface state comes on the session's
    connection.
  - `combined`: all surfaces are in one window. The built-in layout is a
    `Row` of the `Terminal` (weight 3) and a `Column` with one
    `Surfaces` of group `""` (weight 1).
- **Places.** The local layout places a group with a `Surfaces`
  component (`group`) [G20 (8)]. A group with no place goes to the
  default place: the `Surfaces` of group `""` in `combined`, or a window
  of its own in `separate`. Surfaces in one place stack in the order
  that they were created (seq) [G20 (8)].
- **A closed window.** In `separate`, the user can close a surface's
  window. The surface is then hidden until its owner deletes it or
  creates it again [choice]. moseygui sends nothing: A2UI has no close.
- **Showing a remote surface needs no prompt** [G20 (9)]. A new surface
  never takes the keyboard focus (§12).
- **No click on a moving target.** Surfaces of different owners stack
  in one place. So an owner can delete or create a surface and move
  another owner's button, for example a session in a sessions list,
  under the pointer. moseygui ignores a pointer press on a surface, and gives it
  no focus, for `UIClickDelay` = 500 ms after the surface appears or
  its position or size changes [choice: as browsers do for permission
  prompts]. It logs each press that it ignores.
- Tests run both modes on Linux [G20 (8)] (§16).

## 12. Keys and focus (G20 item 9)

- **`mosey_keys`** in a surface's `createSurface.metadata.extensions`
  maps keys to actions while the focus is in that surface [G20 (9)].
  It is a JSON object. Each member's name is a key, and its value is an
  action in the form of a `Button`'s `action`. At most `MaxKeys`
  members.
- **The key grammar:** `*(mod "+") name`, where `mod` is one of `Ctrl`,
  `Shift`, `Alt` and `Super`, in that order, and `name` is a Gio key
  name (`A`–`Z`, `0`–`9`, `Return`, `Tab`, `F1`–`F12`, the arrows and the
  rest of `key.Name`) [choice: Gio's names, so the check is a lookup].
- **In the local layout,** the actions come from a fixed set of local
  actions, and they are checked first [G20 (9)]. The set:
  `newWindow`, `zoomIn`, `zoomOut`, `zoomReset`, `copy`, `paste`,
  `find`, `pageUp`, `pageDown`, `focusNext` and `focusPrevious`. The
  built-in layouts bind today's keys: Ctrl+Shift+N, Ctrl+= and Ctrl++,
  Ctrl+-, Ctrl+0, Ctrl+Shift+C, Ctrl+Shift+V, Ctrl+Shift+F,
  Shift+PageUp, Shift+PageDown. `combined` also binds Ctrl+Tab and
  Ctrl+Shift+Tab to `focusNext` and `focusPrevious` [choice: kitty's
  keys for the next and the previous tab]. Keys that act inside a
  widget, such as the search field's Escape and Return, are the
  widget's, not the layout's.
- **In any other surface,** the actions are A2UI actions to the owner
  [G20 (9)] (§6).
- **A surface cannot bind a key that the layout uses** [G20 (9)].
  moseygui drops such a binding when it draws the surface, and logs it.
  The check is at draw time, because the layout can change.
- **No surface gets keys without the focus** [G20 (9)]. The focus goes
  into a surface only by a user's act: a pointer press in it (not in
  the `UIClickDelay` of §11), or `focusNext` and `focusPrevious`. After
  a press on a `Button`, the focus goes back to where it was before
  the press, unless the surface has an input component. Version 1's
  catalog has none, so a click never keeps the keys from the
  terminal. In `separate`, a window that the
  compositor activates when it opens does not give its surface the
  focus until such an act. Keys that come to it before that are dropped,
  and logged [choice: a remote program must not catch keys that the user
  typed for the terminal].
- Keys that no binding takes go to the focused component. Version 1's
  catalog has no input component, so a surface drops them. In a
  `Terminal`, they go to the session, as today.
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
  these facts, hide a frame or change the trust colours [G20 (1)].
- **The colour** follows today's order (`titlebar.Kind`): root, then
  container, then remote, then local. For a surface it comes from its
  measured hops only: role `root` gives root; role `container` or
  `sandbox` gives container; a session on another host gives remote. An
  unreadable hop chain gives root (§8). A claim never changes it
  [G20 (4)].
- **The terminal's frame** is today's title bar, with no change in this
  slice. A program writes the OSC 666 container and far-remote marks
  (`screen.md` §4.6), so mosey does not measure them. They are
  information, as in other tools, and they keep their colours as today
  (Dan, 2026-12-11). A forged mark can only add a lower colour. It can
  never hide red: root, measured from the uid of the pty's foreground
  process, stays the only security fact (Dan, 2026-11-16). On Linux,
  slice D adds a measured container fact for the terminal (§14.5).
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
  machine (`mosey localhost`, `bootstrap.md` §2.2), and the surface's
  only hop is a measured `host` or `root` hop, so it came from the
  session's own listener. Elsewhere moseygui ignores the value and logs
  it.

---

# Slice D: origins

## 14. Origins (G20 item 6)

An origin is a set of processes that mosey trusts as one: the session,
one container or one sandbox [G20 (6)]. Each origin has its own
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
- `kind`: `container` or `sandbox`. A closed set: a new kind is a new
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
values that it cites. An [S14] value has no number until Dan sets it
from spike S14 (§3.9).

| name | value | where | provenance |
|---|---|---|---|
| sub-state `terminal` | `0x01` | layers | [G20 (2)] |
| sub-state `ui` | `0x02` | layers | [G20 (2)] |
| feature `layers` | `0x02` | handshake | [G20 (2)], `versioning.md` §4 |
| feature `ui` | `0x03` | handshake | [G20 (2), (10)] |
| `MaxSubStates` | 8 | layers | [choice] §3.2 |
| `room.Burst` | 18,747 B; 18,235 B with `jumped` | ssp | [derived] §3.5 |
| `room.Fragment` | 1,152 B; 1,120 B with `jumped` | ssp | [derived] §3.5 |
| `UIHold` | to measure in S14 | layers | [S14] §3.5, §3.9 |
| `UIStarve` | to measure in S14 | layers | [S14] §3.5, §3.9 |
| `MaxSurface` | 16,384 B: one create record body | ui, proto | [G20 (3)]; [M], to measure, §4.3 |
| `MaxSurfaces` | 64 in a session | proto, client | [choice: S13 `a2ui/catalog.go`] |
| `MaxConnSurfaces` | 16 for one connection | proto | [choice] |
| `MaxOriginConns` | 4 for one origin; all origins together at most 16 | proto | [choice] §5.1 |
| `MaxOriginSurfaces` | 16 for one origin; all origins together at most 32 | proto | [choice] §5.1 |
| `MaxUIRecords` | 1,152 in one `ui` sub-diff | ui, client | [derived] §4.2: 18 × `MaxSurfaces` |
| `MaxUIDiff` | 1,056,768 B | client | [derived: at most 64 surfaces in `to`, each at most one create record of 16,388 B (kind 1, len 3, body `MaxSurface`), since a surface change is never longer (§4.4): 1,048,832 B; at most 64 deletes of at most 12 B (kind 1, len 1, seq at most 10): 768 B; the count, 2 B. The sum is 1,049,602 B, rounded up to 1 MiB + 8 KiB] |
| `MaxID` | 64 B: a surface or component id | ui | [choice: S13] |
| `MaxString` | 4096 B | ui | [choice: S13] |
| `MaxPath` | 256 B | ui | [choice: S13] |
| `MaxItems` | 1024 in an array or object | ui | [choice: S13] |
| `MaxDepth` | 16 | ui | [choice: S13] |
| `MaxComponents` | 512 in a surface | ui | [choice: S13] |
| `MaxGroup` | 32 B | ui | [choice] |
| `MaxKeys` | 16 in `mosey_keys` | ui | [choice] |
| `MaxHops` | 8 | ui | [choice: G21 allows one jump host; 8 leaves room for claims] |
| `MaxHopName` | 64 B | ui | [choice: as `MaxID`] |
| `MaxUIConns` | 32 | proto | [choice] §5.1. A bound open to discussion, not a hard limit; origins have at most half |
| `MaxUILine` | 131,072 B | uisock | [choice: compact JSON with no needless escape takes at most about 6 bytes for one TLV byte (`false,` in an array), so a `MaxSurface` surface is at most about 98,304 B of JSON, plus the envelope; then rounded up to a power of two. JSON with white space or needless escapes can be longer, and is then a framing error (§5.3)]. It follows `MaxSurface`: if S14 or G20 (3) changes the size of a surface, it changes too. A bound open to discussion, not a hard limit |
| `MaxHandupLine` | 8192 B | handup | [derived] `jump.md` §11.2 |
| `MaxOutQueue` | 262,144 B for one connection | proto | [choice: it holds at least two of the largest action lines with `sendDataModel`, about 6 × `MaxSurface` each]. A bound open to discussion, not a hard limit |
| action event | at most `MaxKeyEvent` = 4096 B | userinput | `ssp.md` §10.1 |
| `MaxOrigins` | 16 in a session | proto, spawner | [choice] |
| the gate's thresholds | to set by Dan from S14 | e2e | [S14] §3.9 |
| `UIClickDelay` | 500 ms | moseygui | [choice] §11 |

proto's memory for the UI is bounded by these [derived]:

- 32 connections with a line buffer of `MaxUILine` and a queue of
  `MaxOutQueue` each: 12 MiB.
- The surfaces. SSP keeps at most 17 versions (`ssp.md` §11), and proto
  keeps its own store. With copy on write they usually share their
  surfaces. In the worst case each of the 18 holds other surfaces, each
  at most `MaxUIDiff` in TLV form: 18 MiB.
- The decoded Go model is larger than its TLV form, by a factor F.
  Step B4 measures F on the largest test surfaces and records it here
  as [M].

The total is at most 12 MiB + 18 MiB × F. The client holds the same
surfaces, and the same bound holds for it. This keeps `server.md`
§6.3's rule that proto holds no unbounded structure that an attacker
controls.

## 16. Tests (all slices)

Each test name says what is true.

**Spike S14** has no test in the root module. It measures; it does not
pass or fail (§3.9).

**Slice A**

- `layers`: `TestAContainerDiffHasTheTerminalFirst`,
  `TestARefusedSubDiffChangesNoSubState`,
  `TestAnUnknownIgnorableSubStateChangesNothing`,
  `TestAnUnknownCriticalSubStateIsRefused`,
  `TestAUIRecordWithoutTheFeatureIsAProtocolError`,
  `TestBareModeIsTodaysScreenDiff` (byte for byte),
  `TestTheFitNeverSendsHalfASurface`,
  `TestTheFitNeverTakesASurfaceBack`,
  `TestTheFitSendsAStarvedSurfaceAfterUIStarve`,
  `TestTheFitKeepsUIInOneFragmentInTheHold` (the surface tests come
  with slice B, when there are surfaces).
- Fuzz: `FuzzApply` in `layers`, with `versioning.md` §7 items 1 to 3
  and "a refused diff changes no state". From slice B it also holds:
  no accepted diff leaves a surface over `MaxSurface`, more than
  `MaxSurfaces` surfaces, or a component of code 6 or 7.
- `ssp`: `TestAFitterLeavesTheRestPending`,
  `TestAFitterReArmsTheChange` and
  `TestAFitThatAddsNothingMintsNoVersion` (an unacked large version
  and a pending change that does not fit mint no duplicate version),
  on `netsim` in `synctest`.
- `handshake`, `transport`: the features `layers` and `ui` are offered
  and answered as the intersection; `ui` is never answered without
  `layers`.
- `e2e`: `TestTheContainerKeepsKeyEchoLatency` (§3.9), runs 1 and 2,
  with the thresholds that Dan set from S14.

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
- `ui/a2ui`: `FuzzCheckJSONLine`: a refused line changes no state; an
  accepted line converts to TLV and back to the same model. The
  checker agrees with A2UI's schemas on the test documents (a negative
  control included, as S13 did).
- `uisock`: `FuzzLineReader` keeps the reader's bound and framing.
- `layers`: `TestASurfaceAtTheLimitGoesInOneBurstWithAnEcho` (§4.3).
- `server`: `TestASurfaceGoesWhenItsOwnerCloses`,
  `TestAnActionGoesOnlyToItsOwner`,
  `TestAnotherConnectionCannotChangeASurface`,
  `TestAFullOutQueueClosesTheConnection`,
  `TestCallAgentFunctionIsRefusedWithAnError`,
  `TestSurfacesStayWhileNoUIClientIsAttached`,
  `TestEveryActionAndErrorLineIsValidA2UI` (against the copied
  schemas, with an error line that names no surface).
- `client`: `TestTheTerminalClientNeverOffersUI`,
  `TestUISubStateWithoutTheFeatureStopsWithTheWhiteBar`.
- `userinput`: the action event round-trips; its body bound holds. The
  userinput fuzz target covers action events: a refused event changes
  no state, and an accepted event re-encodes to the same bytes.
- `e2e`: `TestTheContainerKeepsKeyEchoLatency`, runs 3 and 4.

**Slice C**

- `gui/layout`: placement (a group with no place goes to the default
  place; surfaces stack by seq), key routing (local actions first; a
  surface cannot bind a layout key; no keys without the focus), clicks
  (a press in the `UIClickDelay` after a surface appears or moves does
  nothing and gives no focus; after a `Button` press the focus goes
  back), and a fuzz target for `mosey_keys` and the layout file. A
  changed layout file applies at once; a refused one keeps the layout
  that shows and puts the error in the white bar (§11).
- `gui/theme`: a fuzz target for the theme file: a refused file changes
  no state, and a reference cycle is refused. A changed theme file
  applies at once; a refused one keeps the theme that shows (§7.2).
- The hosts list (§7.1): the hosts are the literal `Host` names of
  `ssh_config` and the names in `$XDG_STATE_HOME/mosey/hosts`, each
  once; `Host *` gives no host; `localhost` is first. The hosts file's
  parser has a fuzz target.
- The sessions list (§7.1): a server sends it on a connection with no
  terminal, each row holds the record of `mosey -list`, and its frame
  shows. The tests of the attach through the open connection are
  written when that open item is decided.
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
  `surface shown id= group= place= mode=`, `frame hops= claims= kind=
  colour=` and `surface focus id=`; a click on a button gives the
  owner an `action` line; the surface goes when the owner closes. In
  `separate`, `swaymsg get_tree` finds the surface's window. In
  `combined`, it finds one window.
- The test owner is `internal/testkit/uiowner`, a small Go program that
  the harness builds. It writes JSON lines to `MOSEY_UI` and prints the
  lines it reads. It is for tests only. The stage-one surfaces are the
  hosts list and the sessions list (§7.1).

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
