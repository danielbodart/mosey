# The UI framework (G20)

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **ui** slice. Packages:

- `internal/layers`: the container of typed sub-states that SSP syncs
  from the server to the client (§3).
- `internal/ui/a2ui`: the UI model. It holds the values, the
  components, the catalog as a Go table, the checks of A2UI JSON lines,
  the surfaces, the diff and the apply (§4, §5, §7).
- `internal/ui/tlv`: the binary form of the model on the wire (§4.2).
- `internal/ui/hop`: the hop chain of a surface (§8).
- `internal/uisock`: the line reader, the envelope and the error line of
  the session socket. `internal/handup` and `internal/ui/a2ui` both use
  it (§5).
- `internal/gui/layout`: placement, focus and key routing in moseygui,
  in pure Go (§11, §12).
- `internal/gui/frame`: the facts of a frame, in pure Go (§13).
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

Provenance tags:

- **[G20 (n)]**, **[G*n*]**, **[D*n*]**: a locked decision, with the
  item.
- **[A2UI]**: the A2UI v1.0 specification and schemas, read at commit
  aaf3b14 (S13 FINDINGS).
- **[S13 §x]**: a measurement or a fact in the S13 FINDINGS.
- **[RFC n]**: an RFC.
- **[M]**: our own measurement. A value marked "[M], to measure" is a
  target until its step records the result here.
- **[derived]**: calculated here from other cited values.
- **[choice]**: our choice, not tuned.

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
| (12) Order | the latency gate | §3.9 | A |

The work has four slices. Each slice lands as small commits that pass
`mise run check`. Do them in this order. G21 is done, so item (12)'s
condition "hand-up first" holds.

- **Slice A, the container:** §3. No UI yet. The server sends a
  container with one sub-state, `terminal`. The latency gate (§3.9)
  must pass before the container is on by default.
- **Slice B, the `ui` sub-state and the socket:** §4 to §8 (§8 for the
  format only), §9 and §10.
- **Slice C, moseygui draws:** §8 (drawing), §11, §12 and §13.
- **Slice D, origins:** §14.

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
  unknown critical id, a known id that was not negotiated. Then it
  applies each sub-diff to a scratch copy of its sub-state, with that
  sub-state's own `Apply`. If one fails, the container is unchanged.
  Then it commits all of them. This keeps `ssp.md` §1's rule: Apply
  leaves the receiver unchanged on error.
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
  = 16 versions that SSP keeps cost little more than one.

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
cannot keep two rules of G20 (3): the UI uses the space that the
terminal leaves, and the container never sends half a surface. So SSP
gets one optional hook (`ssp.md` §6.3):

```go
// Fitter is an optional interface of a local object.
type Fitter[S any] interface {
	// Fit returns the state to number next: a state between latest and
	// pending (the receiver), whose diff from acked is at most room
	// bytes where it can be.
	Fit(acked, latest S, room int) S
}
```

- At mint time, if `pending` is a `Fitter`, the endpoint numbers
  `pending.Fit(sent[acked], sent[latest], room)` in place of `pending`.
  If the result is not `Equal` to `pending`, the endpoint arms
  `changeAt` again at once. So the rest goes in a later version.
- `room` = `Burst` × `Chunk` − `InstructionHeaderMax` = 18,747 bytes,
  or 18,235 bytes with `jumped` [derived: `ssp.md` §11]. DEFLATE never
  makes an instruction body longer than its diff (`ssp.md` §4.1). So a
  diff of at most `room` bytes goes in one burst.

The container's `Fit`:

1. The `terminal` sub-state is always `pending`'s. The terminal never
   waits for the UI [G20 (2)].
2. The `ui` sub-state starts as `latest`'s. A surface change that a
   version already carries stays in each later version. So a version
   never takes a surface back to an older state.
3. Then it adds whole surface changes from `pending`, in the order the
   surfaces were created, while the diff from `acked` stays within
   `room`. A surface change is all that changed in one surface from
   `latest` to `pending`. It goes whole or not at all. So the container
   never sends half a surface [G20 (3)].
4. If no surface change fits and the oldest waiting change has waited
   `UIStarve` = 250 ms, it goes anyway [choice: the longest frame
   interval, `ssp.md` §6.2]. Without this, a terminal that changes
   much all the time could keep a surface out for ever. That version
   then takes more than one burst. SSP paces it as any large diff.
5. The `room` counts raw bytes. A terminal diff that compresses well
   thus leaves less room than it could. This is safe, and it keeps the
   fit free of compression work.

A surface's change is never longer than the surface's whole create
record (§4.4). The create record is at most `MaxSurface` (§4.3), and
`MaxSurface` < `room`. So each surface change fits in an empty version,
and the fit always makes progress [derived].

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
does not apply. Each surface's frame then takes its host from its own
hop chain (§8). Version 1 makes no such connection. A jump connection
(`jump.md` §5) has no SSP at all. The format permits it, so a later
UI-only connection needs no change of format.

### 3.8 The client

- `client.Session` makes its endpoint with `layers.State` as the remote
  object, bare when the server did not answer `layers`.
- Prediction and the renderer take the `terminal` sub-state:
  `layers.State.Terminal() *screen.Grid`. The client's `predictor`,
  `painter` and `statusLine` work on that grid as today.
- The `ui` sub-state goes to a `client.SurfacePainter`, if the
  frontend has one (§9). The terminal client has none.

### 3.9 The latency gate (G20 item 12)

The container lands as the default only after a netsim run shows no
change in key-echo latency [G20 (12)].

- **The test:** `TestTheContainerKeepsKeyEchoLatency` in
  `internal/e2e`. It is in `testing/synctest` on `netsim` (D18). It
  uses the real client and server in process, as `echoTimes` in
  `latency_test.go` does.
- **The runs.** For each profile of `netsim.Profiles()`, with the same
  seed, it types the same 200 keys at 150 ms intervals [choice: a fast
  typist] and measures the virtual time from each key to its echo on
  the client's screen. Three runs:
  1. **bare:** the client does not offer `layers`.
  2. **layers:** `layers` and no surfaces.
  3. **layers + ui** (from slice B): a test owner on the session socket
     changes a 40-byte progress value every 200 ms [S13 §6: the
     netsim run], and creates a surface of `MaxSurface` bytes again
     every 5 s [choice].
- **The measure:** p50 and p95 of key to echo, for each run and
  profile.
- **Pass:** for each profile, p50 and p95 of runs 2 and 3 are within
  `EchoSlack` of run 1. `EchoSlack` is the larger of 5 ms and 5 % of
  run 1's value [choice: a different traffic draws different losses
  from the same seed, so "no change" needs a small band]. The test logs
  the table, and the table is recorded here as [M] when slice A lands
  (run 2) and when slice B lands (run 3).
- **If it fails,** stop and tell Dan. Do not change SSP's timing to pass
  it. The likely cause is `ssp.md` §6.3's rule that a multi-fragment
  instruction holds new versions until it is acked: a large surface
  change then delays the next echo by a round trip.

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
| id | the A2UI `surfaceId`: 1..`MaxID` bytes of ASCII letters, digits and `_`, not first a digit [S13: a subset of UAX #31] | the owner |
| catalog | the catalog id; version 1 knows only mosey's (§7) | the owner |
| group | `mosey_group`, or none (§11) | the owner |
| label | `mosey_label`, or none (§8) | the owner |
| keys | `mosey_keys`, or none (§12) | the owner |
| frame | `mosey_frame` = `"off"`, or none (§13) | the owner |
| send data model | A2UI's `sendDataModel` flag (§5.4) | the owner |
| components | a map of component id to component, with one `root` [A2UI] | the owner |
| data model | one JSON object [A2UI], in a canonical form: object members sorted and unique (S13 `a2ui/value.go`) | the owner |
| hops | the hop chain (§8) | proto, never the owner |
| seq | the order of creation in the session: a counter that only goes up | proto |

The owner itself is not in the sub-state. Only proto knows it (§5.5).

### 4.2 The TLV (G20 item 7)

The wire form is S13's TLV, under the element rule of `versioning.md`
§8 [G20 (7)]. The `ui` sub-diff is a list of records:

```
uidiff  = count uvarint (0..2 × MaxSurfaces) record*
record  = kind u8, len uvarint, body
```

Bit 7 of the kind marks a record that a receiver may ignore.

| kind | record | body | Critical |
|---|---|---|---|
| `0x01` | create | surface fields, then a tail (below) | yes |
| `0x02` | update | surface id, components (records), then a tail | yes |
| `0x03` | data | surface id, path, value, then a tail | yes |
| `0x04` | delete | surface id, then a tail | yes |
| `0x05` | remove | surface id, component ids (a count, then each), then a tail | yes |
| `0x06`–`0x7F` | unknown: an error | | yes |
| `0x80`–`0xFF` | unknown: skipped | | no |

Each is critical: it changes what the surface shows or what its actions
do. A record for a surface that the receiver holds as unreadable
(below) is skipped.

**create** (a whole surface, also when the id exists: then it
replaces that surface):

| field | form | Critical |
|---|---|---|
| surface id | str | yes |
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
component = varint(c) critical optional tail
critical  = id str, type uvarint, cprop*      ; c bytes
optional  = oprop*
prop      = index uvarint, len uvarint, value ; len bounded by the bytes left
```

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
  as **unreadable**: its id, its seq, its hops and its group, with no
  components. It draws its frame and the text "This surface needs a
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
tail. A decoder checks that what it accepted re-encodes, without tails,
to the same bytes (`versioning.md` §7 item 4).

The surface ids and component ids go as strings. Short numbers for
them (G18) are left for later. They save about a third of a small
update [S13 §9 question 1]. Add them only when a measurement shows a
need.

### 4.3 The size of one surface (G20 item 3)

`MaxSurface` = 16,384 bytes: the most that one surface's create record
body may be [G20 (3)]. Proto refuses a message that would make a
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
  delete. A changed surface gives update for changed or new
  components, remove for components that went, and data at the
  deepest changed path (null deletes). After 16 data records for one
  surface, it sends the whole data model at path `/` [S13
  `a2ui/surface.go`]. If those records together would be longer than
  the surface's create record, it sends create in their place. So a
  surface change is never longer than its create record [derived].
- **Apply** checks every record against the bounds and the catalog on
  copies, then commits all of them, or none (S13 §6). A create from a
  connection with a hop chain that does not start with a measured hop
  is refused (§8).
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
- proto serves at most `MaxUIConns` = 32 connections at once [choice: a
  galley question is a connection of its own (G19); 32 is more than a
  person answers at once]. It closes more with no answer.
  `MaxHandups` = 4 stays, and §12.2 step 3 of `jump.md` is now the
  hand-up limit.
- A connection's origin comes from its listener (§14). On the
  session's own listener it is `user` or `root` (`jump.md` §11.1).

### 5.2 The lines in

Each line is one JSON object, then LF [RFC 8259]. A line is at most
`MaxUILine` = 131,072 bytes (§15). The envelope is the one of
`jump.md` §11.2: `version` is `"1.0"`, and exactly one other member,
whose name is the type.

| type | from | what proto does |
|---|---|---|
| `createSurface` | the owner | §5.3. The connection becomes the surface's owner |
| `updateComponents` | the owner | §5.3 |
| `updateDataModel` | the owner | §5.3 |
| `deleteSurface` | the owner | the surface goes |
| `mosey_handup` | any | `jump.md` §12. The line keeps its own bound, `MaxHandupLine` = 8192 bytes |
| `mosey_origin` | the session's own listener only | §14 (slice D) |
| `callAgentFunction`, `callRendererFunction` | | refused with `error`, "unsupported message", until a real panel needs them [G20 (5)] |
| any other | | refused with `error`, "unsupported message" |

- A message about a surface that another connection owns is refused.
  A `createSurface` with an id that exists in the session is refused,
  as A2UI says [A2UI].
- `createSurface.metadata.extensions` may hold `mosey_group`,
  `mosey_label`, `mosey_keys` and `mosey_frame` (§8, §11–§13). Any other
  member of `extensions` that starts with `mosey_` is refused: mosey
  owns that prefix. Other extension members are ignored: A2UI permits
  them [A2UI].
- `removeComponents` is a record of the TLV only (§4.2). An owner that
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

`code` is one of `"invalid"`, `"unsupported"`, `"too-large"`,
`"limit"` and `"not-owner"` [choice]. `surfaceId` is present when the
message named one. `message` is for a person; nothing reads it as a
code. A refused message changes nothing. The connection stays open
[choice: a long-lived owner must not lose its other surfaces for one
bad message].

A framing error closes the connection, after an `error` line where the
socket still takes one: a line over `MaxUILine`, a line that is not
UTF-8 or not JSON, or a partial line at EOF. Reason: the next line
boundary is then not sure. The owner's surfaces go (§5.5).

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
  data model, as proto holds it, where A2UI v1.0 puts it [A2UI].

The exact member names are A2UI v1.0's `renderer_to_agent.json`. Step
B1 copies A2UI's schemas into `internal/ui/a2ui/testdata` (Apache-2.0,
test only), and a test checks each line that proto writes against them.

Each connection has an out queue of at most `MaxOutQueue` bytes (§15).
An owner that does not read fills it. proto then closes the connection,
and its surfaces go [choice: proto must not hold unbounded memory,
`server.md` §6.3].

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

G20 (5) and `ui-discussion.md` §8.2 give the rule. The catalog of
version 1 has no `SecretField` (§7). When the first surface that needs
it comes (the galley inbox, G19), these rules hold:

- The renderer never writes a `SecretField`'s value into the data model,
  the TLV, the client's state or an action's `sendDataModel`.
- The value goes only in the action of its own submit, under the
  context key `secret`, to the owner.
- proto takes a `SecretField` only from a connection on the session's
  own listener, with origin `user`. moseygui draws it only in a local
  surface. Elsewhere it draws an empty box with the text "A secret
  field shows only in a local session" [choice]. So a remote surface
  cannot pretend to be a password prompt.

## 6. The action event (G20 item 5)

An action goes from the client in its input stream, then to the owner's
socket as a JSON line [G20 (5)].

| kind | event | body | Critical | Why |
|---|---|---|---|---|
| `0x03` | action | surface id str, name str, source component id str, context value (an object, §4.2), then a tail | yes | it instructs: the owner acts on it |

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
- proto reads the events in stream order (`ssp.md` §10.1). It writes
  key events to the pty. It sends each action to the owner's queue, and
  counts it as consumed at once. So an action waits only behind the
  keys typed before it.
- An action event on a connection without `ui` is a protocol error:
  the client broke the feature rule.

## 7. The catalog, version 1

The catalog grows only when a real surface needs a component (G20,
reason). Version 1 has what the first real surface and the local
layouts need. The first real surface is an **approval**: a program in
the session asks the user a yes-or-no question, with a title, a text,
a list of details, and the buttons Approve and Deny. Its group is
`approvals`.

| code | component | properties (critical in bold) | used by |
|---|---|---|---|
| 1 | `Column` | **children**, justify, weight | all |
| 2 | `Row` | **children**, justify, weight | all |
| 3 | `Text` | **text**, variant (`body`, `caption`, `title`), weight | approval |
| 4 | `Button` | **child**, **action**, variant (`default`, `primary`, `borderless`), weight | approval |
| 5 | `List` | **children** (ids or a template), weight | approval details |
| 6 | `Terminal` | **substate** (default `terminal`), weight | the local layout only |
| 7 | `Surfaces` | **group** (`""` is the default place), frame (`bar`, `line`), weight | the local layout only |

- `children` is a list of ids, or a template `{componentId, path}` over
  a list in the data model [A2UI]. A template binds each row's value,
  never its position (§10).
- An optional property with an enum value reads an unknown value as
  its default (`versioning.md` §8.2 rule 5).
- `Terminal` and `Surfaces` are refused from the socket. They are
  only for the local layout. `Terminal` refers to a terminal sub-state
  by its id [G20 (2)]. In version 1 a connection has one, `terminal`.
- There are no catalog functions in version 1. A `{"@call"}` binding
  is refused. `formatString` comes when a surface needs it.
- The catalog id is `"https://github.com/danielbodart/mosey/catalog/v1"`
  in JSON, and 1 in the TLV. `docs/spec/catalog.json`, made from the
  Go table by a test, is its A2UI JSON Schema form [S13 §3.2].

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
  surface's record (rule 6). The surface shows as unreadable (§4.2).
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
  the surface.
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
  [G18]. moseygui reads it once at start, with the same checks as the
  socket (§5.3), the local-only components included. If it is absent or
  refused, moseygui uses its built-in layout for the mode, and logs why.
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
  into a surface only by a user's act: a pointer press in it, or
  `focusNext` and `focusPrevious`. In `separate`, a window that the
  compositor activates when it opens does not give its surface the
  focus until such an act. Keys that come to it before that are dropped,
  and logged [choice: a remote program must not catch keys that the user
  typed for the terminal].
- Keys that no binding takes go to the focused component. Version 1's
  catalog has no input component, so a surface drops them. In a
  `Terminal`, they go to the session, as today.
- **Elevated actions go through galley** [G20 (9)]. mosey adds no
  approval of its own. An owner that needs approval for what an action
  does asks galley itself.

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
  `sandbox` gives container; a session on another host gives remote. A
  claim never changes it [G20 (4)].
- **The terminal's frame** is today's title bar, with no change in this
  slice. Open for Dan: a program writes the OSC 666 container and remote
  marks (`screen.md` §4.6), so mosey does not measure them. Do they keep
  their colour once origins give a measured container? Until Dan
  decides, they keep it.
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
  machine (`mosey localhost`, `bootstrap.md` §2.2), the surface's only
  hop is a measured `host` hop, and so the origin is `user`. A root
  surface always has its frame [choice: the red frame is the fact that
  matters most]. Elsewhere moseygui ignores the value and logs it.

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
- The answer:
  ```
  {"version":"1.0","mosey_origin":{"path":P}}
  ```
  `P` is the path of the origin's socket. The same name and kind give
  the same listener again, so a tool that restarts gets the same path
  and its bind stays good. The same name with another kind is refused.
- At most `MaxOrigins` origins in a session (§15).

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

---

## 15. Constants

| name | value | where | provenance |
|---|---|---|---|
| sub-state `terminal` | `0x01` | layers | [G20 (2)] |
| sub-state `ui` | `0x02` | layers | [G20 (2)] |
| feature `layers` | `0x02` | handshake | [G20 (2)], `versioning.md` §4 |
| feature `ui` | `0x03` | handshake | [G20 (2), (10)] |
| `MaxSubStates` | 8 | layers | [choice] §3.2 |
| `room` | 18,747 B; 18,235 B with `jumped` | ssp | [derived] §3.5 |
| `UIStarve` | 250 ms | layers | [choice] §3.5 |
| `MaxSurface` | 16,384 B: one create record body | ui, proto | [G20 (3)]; [M], to measure, §4.3 |
| `MaxSurfaces` | 64 in a session | proto, client | [choice: S13 `a2ui/catalog.go`] |
| `MaxConnSurfaces` | 16 for one connection | proto | [choice] |
| `MaxUIDiff` | 1,056,768 B | client | [derived: 64 creates of `MaxSurface` + 1 + 3 B, and 64 deletes of at most 72 B, and the count: 1,053,450 B, rounded up to 1 MiB + 8 KiB] |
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
| `MaxUIConns` | 32 | proto | [choice] §5.1 |
| `MaxUILine` | 131,072 B | uisock | [derived: JSON is at most 5 bytes for one TLV byte (`true,` in an array), so a `MaxSurface` surface is at most 81,920 B of JSON, plus the envelope; then rounded up to a power of two] |
| `MaxHandupLine` | 8192 B | handup | [derived] `jump.md` §11.2 |
| `MaxOutQueue` | 262,144 B for one connection | proto | [derived: 2 × `MaxUILine`] |
| action event | at most `MaxKeyEvent` = 4096 B | userinput | `ssp.md` §10.1 |
| `MaxOrigins` | 16 in a session | proto, spawner | [choice] |
| `EchoSlack` | max(5 ms, 5 %) | e2e | [choice] §3.9 |

proto's memory for the UI is bounded by these: 32 connections with a
line buffer of `MaxUILine` and a queue of `MaxOutQueue` each (12 MiB),
and 64 surfaces of `MaxSurface` bytes in their encoded form (1 MiB)
[derived]. This keeps `server.md` §6.3's rule that proto holds no
unbounded structure that an attacker controls.

## 16. Tests (all slices)

Each test name says what is true.

**Slice A**

- `layers`: `TestAContainerDiffHasTheTerminalFirst`,
  `TestARefusedSubDiffChangesNoSubState`,
  `TestAnUnknownIgnorableSubStateChangesNothing`,
  `TestAnUnknownCriticalSubStateIsRefused`,
  `TestAUIRecordWithoutTheFeatureIsAProtocolError`,
  `TestBareModeIsTodaysScreenDiff` (byte for byte),
  `TestTheFitNeverSendsHalfASurface`,
  `TestTheFitNeverTakesASurfaceBack`,
  `TestTheFitSendsAStarvedSurfaceAfterUIStarve`.
- Fuzz: `FuzzApply` in `layers`, with `versioning.md` §7 items 1 to 3
  and "a refused diff changes no state".
- `ssp`: `TestAFitterLeavesTheRestPending` and
  `TestAFitterReArmsTheChange`, on `netsim` in `synctest`.
- `handshake`, `transport`: the features `layers` and `ui` are offered
  and answered as the intersection; `ui` is never answered without
  `layers`.
- `e2e`: `TestTheContainerKeepsKeyEchoLatency` (§3.9), runs 1 and 2.

**Slice B**

- `ui/tlv`: `FuzzDecode`: an accepted input re-encodes to the same
  bytes; a tail or an unknown optional property changes nothing; an
  unknown critical property or type refuses the surface record and
  nothing else; a refused diff changes no state (`versioning.md` §7).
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
  `TestEveryActionLineIsValidA2UI`.
- `client`: `TestTheTerminalClientNeverOffersUI`,
  `TestUISubStateWithoutTheFeatureStopsWithTheWhiteBar`.
- `userinput`: the action event round-trips; its body bound holds.
- `e2e`: `TestTheContainerKeepsKeyEchoLatency`, run 3.

**Slice C**

- `gui/layout`: placement (a group with no place goes to the default
  place; surfaces stack by seq), key routing (local actions first; a
  surface cannot bind a layout key; no keys without the focus), and a
  fuzz target for `mosey_keys` and the layout file.
- `gui/frame`: a claim never changes the colour; a root hop always
  makes the frame red; frame-off holds only for a local `user`
  surface. A fuzz target: the facts show only printable bounded text,
  as the title bar's fuzz targets do.
- The harness (`scripts/gui-smoke.sh`), in both modes: a test owner
  creates an approval surface; the key log shows
  `surface shown id= group= place= mode=`, `frame hops= claims= kind=
  colour=` and `surface focus id=`; a click on Approve gives the
  owner an `action` line; the surface goes when the owner closes. In
  `separate`, `swaymsg get_tree` finds the surface's window. In
  `combined`, it finds one window.
- The test owner is `internal/testkit/uiowner`, a small Go program that
  the harness builds. It writes JSON lines to `MOSEY_UI` and prints the
  lines it reads.

**Slice D**

- `server`: `TestAnOriginListenerGivesItsHop`,
  `TestAProcessInAnOriginCannotAskForAListener`,
  `TestTheSameOriginNameGivesTheSameListener`,
  `TestAnOriginListenerDoesNotCheckTheUID`,
  `TestTheSpawnerRefusesAnOriginRequestOverTheLimit`.
- `ipc`: the fuzz target covers `Origin` and `OriginReady`.
