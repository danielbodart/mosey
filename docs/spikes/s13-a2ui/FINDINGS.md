# S13: A2UI on Gio, with CBOR and TLV on the wire

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Each fact has a mark. **[doc]** is a primary document: the A2UI v1.0
specification and schemas, the MCP Apps specification (SEP-1865), or the
MCP-UI repository. **[src]** is the source code of those projects, read
as data. **[M]** is our own measurement in this spike. The A2UI
repository was read at commit aaf3b14 (2026-12-04), ext-apps at 87bcdc8
(2026-11-25) and MCP-UI at 2b10490 (2026-07-08). We copied no code from
them.

## 1. Question

`gui-and-platforms.md` G18 and §7 step 15 ask:

1. Can A2UI describe a whole layout, with a `Terminal` component and a
   tab strip, or only panels?
2. On the wire, how do CBOR with integer keys (RFC 8949) and mosey's own
   TLV compare? Bytes for each update, binary size, and a fuzz run of
   each decoder.
3. Can panel state go over SSP as synced state, not as RPC calls?
4. Dan, 2026-12-06: can moseygui host the MCP UIs (MCP Apps, MCP-UI)
   without a web view? Can mosey map them to its catalog?

## 2. Answer first

1. **Yes. A2UI can describe the whole layout**, not only panels. The
   desktop layout, the phone layout and a desktop layout with tabs are
   valid A2UI v1.0 documents. They pass A2UI's own JSON schemas with
   mosey's catalog [M]. Two small mosey extensions are necessary, and one
   thing stays outside A2UI (§3.3).
2. **Use the TLV.** It is 1 to 11% smaller than CBOR on every message
   [M]. It adds 36 KiB to the mosey binary. CBOR adds 432 KiB [M]. CBOR
   does not save code: integer keys need a hand-written mapping of the
   same size as the whole TLV (§5.3).
3. **Yes.** The panel state is an `ssp.State`. Its diff is itself a batch
   of A2UI messages. On every netsim profile, the client only ever holds
   a state that the server had, and it ends on the newest state [M].
4. **No web view: refuse MCP Apps.** MCP Apps is HTML and JavaScript in a
   sandboxed iframe, by specification [doc]. MCP-UI is now an SDK for MCP
   Apps. Its old "remote DOM" type sends JavaScript, not data [doc][src].
   Neither has a pure-data component form. If mosey does not declare the
   MCP Apps extension, a server falls back to text [doc]. A2UI can itself
   go over MCP [doc], so mosey accepts MCP UIs in A2UI form only.

**Recommendation: go**, with A2UI v1.0 as the document and message
model, mosey's own catalog, and the TLV on the wire (§8).

## 3. A2UI as layout

### 3.1 What A2UI is [doc]

- An agent sends JSON messages: `createSurface`, `updateComponents`,
  `updateDataModel` and `deleteSurface`. v1.0 adds
  `callRendererFunction` and `agentFunctionResponse`.
- A surface is a flat list of components (an adjacency list). Each
  component has an `id` and a `component` type from a catalog. One
  component has the id `root`.
- Properties are literals, or bindings to a JSON data model:
  `{"@path": "/x"}` (RFC 6901), or `{"@call": "fn", "args": {...}}` for
  a catalog function.
- `children` is a list of ids, or a template over a data-model list:
  `{"componentId": ..., "path": ...}`. Inside a template, a path without
  a leading `/` is relative to the item.
- `updateDataModel` sets the value at a path. A `null` value deletes it.
- A button's `action` sends an `action` message to the agent, with a
  `context` that the renderer resolves at the press. Or it calls a local
  function.
- A catalog is a JSON Schema document. The renderer chooses which
  catalogs it supports.
- The transport must deliver every message, in order ("The transport
  contract"). JSON Lines is the example.

### 3.2 What the spike built

All paths are under `spikes/s13-a2ui/`.

| Path | What it is |
|---|---|
| `a2ui/` | The model: values, components, messages, the catalog as a Go table, and the surface state with its diff. |
| `ajson/` | A2UI's JSON form. `docs/catalog.json` is made from the Go table. |
| `tlv/`, `cborwire/` | The two binary forms. |
| `synced/` | The panel state as an SSP object. |
| `gioui/` | The Gio renderer (`render.go`), and a fake terminal (`scene.go`). |
| `docs/*.jsonl` | `desktop`, `desktop-tabs`, `phone` (layouts) and `tasks` (a far-side panel). |
| `cmd/s13bytes`, `scripts/size.sh` | The byte and binary-size numbers. |
| `cmd/s13shot` | The PNGs in this folder. |
| `scripts/validate-schema.py` | Checks the documents against A2UI's own schemas. |

The catalog has `Column`, `Row`, `Text` and `Button` (as in A2UI's basic
catalog), and mosey's `Terminal`, `TabStrip`, `SessionList`,
`StatusMark`, `Progress` and `Panel`. `Progress` is not in the brief. The
task panel needs it. The one function is `formatString`, with `${path}`
only and no nested calls.

`Terminal` and `Panel` are slots. moseygui fills `Terminal` with its own
terminal widget. A document cannot reach into a slot. `StatusMark` shows
a program's status (OSC 7501). It is not a trust mark: the root,
container and host marks of D9 stay in the native frame (G18 layer 1).

### 3.3 What works and what breaks

**Works:**

- All four documents decode, pass the catalog, and draw [M]. They are
  also valid against A2UI v1.0's `agent_to_renderer.json` with our
  `catalog.json`, and `catalog.json` is valid against
  `catalog_definition.json` [M]. A negative control (a `WebView`
  component) fails, as it must.
- Tabs and the session list come from the same components, as G11
  wants. `desktop-tabs.jsonl` is `desktop.jsonl` with a `TabStrip` bound
  to `/sessions`.
- A tab press writes the tab's key to `/active` in the layout's own data
  model. The `Terminal` slot is bound to `/active`, so it follows. This is
  A2UI's two-way binding, which is local to the renderer [doc]. A test
  presses a tab with Gio's input router and sees the session change [M].
- A press on the panel's Approve button gives the `action` message, with
  the context resolved from the data model (`plan: "p7"`) [M].
- The flat adjacency list is easy for an agent to change. "Add tabs" is
  four new components and a change to `root`.

**Breaks, with the fix the spike uses:**

1. **A2UI has no surface inside a surface** [doc]. The host places
   surfaces. Fix: the `Panel` slot. A far-side surface asks for a slot by
   name in `createSurface.metadata.extensions.mosey_slot`. A2UI permits
   extension keys there [doc, common_types.json `Extensions`]. The layout
   decides where the slot is, or if it exists. A panel with no slot does
   not show.
2. **A2UI cannot remove one component** [doc]. `updateComponents` only
   adds or replaces. A synced state must say when a component goes.
   Fix: a mosey message, `removeComponents` (§6). In a stream, A2UI's own
   answer is to delete and create the surface again.
3. **The basic catalog's `Tabs` has fixed children** [doc]. Its `tabs`
   is an array, not a template, so it cannot follow a session list. Fix:
   mosey's own `TabStrip`, whose `children` is a `ChildList`.
4. **A2UI has no keys, focus or shortcuts.** Ctrl+Tab to the next tab,
   and which component has the keyboard, are not in the model. This stays
   outside A2UI, in moseygui: the `Terminal` slot has the keyboard, and a
   small key table maps keys to local actions. This is the one part of a
   layout that A2UI cannot hold.
5. **A2UI has no windows.** G11's desktop default is one session in each
   native window. The layout document is then a template for one window,
   and moseygui opens one surface for each window. The window manager does
   the rest.
6. **A surface id is unique "for the renderer's lifetime"** in v1.0
   [doc]. A layout that the user edits must keep its id, so a reload is
   a diff, not a new `createSurface`. The synced-state model does this
   (§6).
7. **No responsive rules.** A2UI has no media queries. moseygui picks
   the document for the platform: `desktop` or `phone`.

None of these puts code in the document. Items 1 and 2 add one metadata
key and one message. Item 4 is native, as G18 wants.

## 4. MCP UIs

### 4.1 MCP Apps (SEP-1865)

- **Status:** "Stable (2026-01-26)" [doc].
- **Form:** a `ui://` resource. Its `mimeType` "MUST be
  `text/html;profile=mcp-app` (other types reserved for future
  extensions)" [doc]. The spec defers all other types, external URLs
  included [doc, "Support Raw HTML Content Type"].
- **Rendering:** "If the Host is a web page, it MUST wrap the View in an
  iframe", with the sandbox flags `allow-scripts` and `allow-same-origin`
  [doc, draft]. The CSP comes from the resource's `_meta.ui.csp` [doc].
  A host that is not a web page still needs an HTML and JavaScript
  engine: the View is a web page.
- **Events and updates:** JSON-RPC over `postMessage`. The host sends
  notifications such as `ui/notifications/tool-input` and
  `ui/notifications/tool-result`. The View sends requests such as
  `ui/initialize`, `ui/message` and `tools/call` [doc]. These are RPC
  calls, not state.
- **Link to a tool:** `_meta.ui.resourceUri` on the tool [doc].
- **Negotiation:** the client declares the extension
  `io.modelcontextprotocol/ui` with its `mimeTypes`. "If host does not
  support MCP Apps, tool behaves as standard tool (text-only fallback)"
  [doc].
- A tool result has `content` (text) and optional `structuredContent`
  (JSON data for the UI) [doc].

### 4.2 MCP-UI

- The repository now says that its packages "implement the MCP Apps
  standard". The server SDK takes its MIME type from `ext-apps`:
  `text/html;profile=mcp-app` [src].
- The older "remote DOM" type
  (`application/vnd.mcp-ui.remote-dom+javascript`) sends a **script**.
  The script runs in a sandboxed iframe and builds a DOM tree. A library
  mirrors that tree to the host, which draws it with its own components
  [doc: README example; a third-party article, not primary]. So the
  payload is code, not data. A host cannot get the tree without a
  JavaScript engine.
- The current client and docs sources have no remote-DOM code. The
  changelog shows that it existed [src]. We did not find a removal note.
  **Not verified:** when, and if, it was removed formally.
- UI actions in MCP-UI are `tool`, `intent`, `prompt`, `notify` and
  `link`, sent with `postMessage` [doc].

### 4.3 What mosey can do

- **Host without a web view: no.** Both need HTML and JavaScript. G18
  says "No code runs". A web view or a JS engine (goja, +9.2 MiB,
  `ui-discussion.md` §4.3) is the cost that G18 rejected.
- **A data form from a catalog: none.** We found no pure-data component
  form in either project [doc][src].
- **Map a subset to mosey's catalog: not in general.** The HTML is the
  design. The data (`structuredContent`) has no layout. A per-tool A2UI
  template could bind to `structuredContent`, but someone must write the
  template. A2UI's own MCP catalog shows the reverse path: an A2UI
  surface calls MCP tools (`callMcpTool`) and maps results into the data
  model with `transformData` (JMESPath) [doc, `catalogs/mcp`]. Its
  `McpApp` component embeds an MCP App in a double-iframe sandbox [doc].
  That component is exactly what mosey cannot draw.
- **Refuse, simply.** moseygui does not declare
  `io.modelcontextprotocol/ui`. A server then gives the text fallback
  [doc]. mosey needs no code to refuse.
- **Accept A2UI over MCP.** "A2UI can be carried over MCP tool calls,
  tool outputs, or resource subscriptions" [doc]. A local bridge can turn
  an A2UI resource (`application/a2ui+json`) into mosey's TLV, check it
  against the catalog, and show it in a slot. **Not built in S13.**

### 4.4 A2UI and the MCP UIs on the G18 criteria

| Criterion (G18) | A2UI v1.0 | MCP Apps | MCP-UI remote DOM |
|---|---|---|---|
| Data, no code runs | Yes. Bounded functions only [doc] | No. HTML and JS [doc] | No. JS [doc] |
| Fixed catalog that the client sets | Yes. The renderer lists its catalogs [doc] | No | Partly. The host maps tag names to its components, but a script makes the tree |
| Native drawing (Gio, no web view) | Yes [M] | No | No |
| Trusted frame stays native | Yes. Slots are opaque | The iframe is a hole in the frame | The same |
| Binary wire | Not in the spec. Our TLV maps it one to one [M] | No. JSON-RPC | No |
| Updates as state | `updateDataModel` at a path [doc]. Fits SSP [M] | RPC notifications | DOM mutations |
| Agent can change the UI | Yes. A flat list is easy to edit | Only with a new resource | Only with a new script |

## 5. Encoding numbers [M]

### 5.1 Bytes

Each message alone: a JSON line, a CBOR item, or a TLV record. "+DEFLATE"
is as SSP sends a diff: DEFLATE level 6 when it is shorter (D24). JSON is
A2UI's own form, with `"version":"1.0"`.

| Message | JSON | CBOR | TLV | JSON+DEFLATE | CBOR+DEFLATE | TLV+DEFLATE |
|---|---:|---:|---:|---:|---:|---:|
| tasks panel, initial | 1372 | 600 | 589 | 571 | 369 | 353 |
| desktop layout | 341 | 83 | 77 | 204 | 83 | 77 |
| desktop-tabs layout | 778 | 304 | 302 | 360 | 202 | 191 |
| phone layout | 846 | 330 | 326 | 385 | 213 | 201 |
| progress update (`/progress` = 0.6) | 94 | 37 | 33 | 94 | 37 | 33 |
| task status update (`/tasks/2/status`) | 103 | 39 | 36 | 103 | 39 | 36 |
| component change (one `Text`) | 147 | 54 | 50 | 114 | 54 | 50 |
| Approve action | 125 | 44 | 41 | 125 | 44 | 41 |

- The surface id `agent_tasks` is 12 of the 33 bytes of a progress
  update. A per-session number for each surface would make it about 22
  bytes. S13 did not do this.
- Both binary forms replace the catalog's names with numbers. They are
  2.3 to 4.4 times smaller than JSON raw, and 1.6 to 3.0 times smaller
  after DEFLATE.

### 5.2 Binary size

Static, `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`, Go 1.27.4,
`scripts/size.sh`. "Alone" is the difference from a program that has the
model and no codec. "In mosey" is the same with `internal/app` linked in,
which already holds `reflect` and `encoding/json`.

| Codec | Alone, linux/amd64 | In mosey, linux/amd64 | In mosey, android/arm64 |
|---|---:|---:|---:|
| JSON (`encoding/json`) | +1036 KiB | +64 KiB | +0 KiB |
| CBOR (`fxamacker/cbor/v2` v2.10.0) | +892 KiB | +432 KiB | +448 KiB |
| TLV | +40 KiB | +36 KiB | +0 KiB |

On arm64 the file size moves in steps of 64 KiB (segment alignment), so
small codecs show +0 there. The amd64 numbers are the useful ones.

### 5.3 Code size

| Part | Lines | Without comments and blank lines |
|---|---:|---:|
| TLV encoder and decoder | 525 | 460 |
| CBOR mapping (on top of the library) | 514 | 464 |
| JSON mapping (A2UI's form) | 458 | 423 |
| Model, catalog, checks, state and diff | 1074 | 905 |

CBOR with integer keys needs a hand-written mapping, because the keys are
the catalog's numbers. That mapping is as long as the whole TLV. The
library also accepts some forms that are not canonical, so its fuzz
invariant is weaker (§5.4).

### 5.4 Fuzzing

Each target ran for 4 minutes with `-parallel 2`, `GOMAXPROCS=2` and
`nice -n 15`, one after the other.

| Target | Invariant | Execs | Result |
|---|---|---:|---|
| `tlv.FuzzDecode` | Accepted input re-encodes to the same bytes. Decode(encode) gives the same messages. A batch that the state refuses changes nothing. | 28,549,213 | pass |
| `cborwire.FuzzDecode` | Decode(encode) gives the same messages, and the encoding is stable. A refused batch changes nothing. | 15,046,894 | pass |
| `a2ui.FuzzDecodeJSON` | Decode(encode) gives the same message. | 14,030,319 | pass |

A first 20-second JSON run found one bug: an empty `children` list
encoded as `null`. The fix and its corpus file are in the spike.

## 6. Synced state, not RPC

`synced.Panels` is an `ssp.State` (a compile-time check). It holds every
surface of one program.

- **Diff.** `Diff(from)` is the A2UI messages that turn `from` into the
  newest state, in the TLV: `deleteSurface`, `createSurface` with the
  components and data inline, `updateComponents` for changed components,
  `removeComponents` (mosey's) for removed ones, and `updateDataModel` at
  the deepest changed path. More than 16 data changes on one surface
  become one replacement of the whole model. The diff is deterministic.
- **Apply.** `Apply` decodes and checks the whole batch, makes the change
  on copies, and keeps them only if every message applies. A hostile
  diff changes nothing (fuzzed, §5.4).
- **Loss.** SSP sends the diff from the newest version that the peer
  acknowledged. A lost diff is never sent again: the next diff starts from
  the older base and covers it. A unit test loses a progress update and
  then applies `v2 − v0` (2 messages, 69 bytes) [M].
- **On a network** [M]. `synced` runs a real `ssp.Endpoint` pair in
  `testing/synctest` on every netsim profile. The server changes
  `/progress` every 200 ms for 10 minutes (3000 states), and a task's
  status every minute. The client checks every version it gets.

| Profile | Versions the client saw | Server datagram bytes | Client ends on newest | States the server never had |
|---|---:|---:|---|---:|
| lan | 3000 | 189,720 | yes | 0 |
| hotel-wifi | 2967 | 252,926 | yes | 0 |
| train | 2674 | 230,437 | yes | 0 |
| hsr | 2870 | 254,577 | yes | 0 |
| lte-driving | 2917 | 208,684 | yes | 0 |

A one-step diff is 33.1 bytes on average. The datagram bytes include
SSP's headers, acknowledgements and padding (`ssp.md` §9.2). "Versions
the client saw" counts change signals. One signal can stand for several
versions, and the count changes a little from run to run.

- **Events stay events.** An Approve press is not state. It must arrive
  once. It rides the client's input stream, as keys do (`userinput`),
  with the surface, the source and the resolved context. S13 encodes the
  action (41 bytes) but does not add it to `userinput`. The agent must
  check the context against its own state, because the user saw an older
  one.
- **Compared with A2UI's own contract.** A2UI wants every message, in
  order. SSP gives "the newest state, from a known base". The messages
  are the same. Only the newest batch has to arrive.

## 7. Renderer size [M]

`gioui/render.go` is **331 lines (283 without comments and blank
lines)**. It draws every component of the catalog. It resolves paths,
templates and `formatString`, does the selection and the button actions,
and places panels in slots. It needs no cgo. Only the headless shot
does.

For comparison, S9 needed about 1,500 lines of Go and 600 lines of JS
bridge to draw two herdr mods, and estimated 17,000 lines for all of
them (`docs/spikes/s9-herdr-mods/FINDINGS.md`).

Shots from the documents, with a fake terminal (Gio headless, 1.5 px for
each dp):

- [`desktop.png`](desktop.png): `desktop.jsonl` and the `tasks` panel in
  the `side` slot.
- [`desktop-tabs.png`](desktop-tabs.png): the same window with a
  `TabStrip`.
- [`phone.png`](phone.png): `phone.jsonl`, with the session list, the
  terminal, and the panel in the slot at the bottom.

`cmd/s13shot` makes the shots. It runs directly on the host with S8's
Nix libraries, as S9 did. The headless sway harness was not necessary.

## 8. Recommendation

1. **Use A2UI v1.0 as the model** for layouts and panels. Use its
   message names, its adjacency list, its data binding and its catalog
   format. Keep mosey's own catalog. Do not use the basic catalog's
   `Tabs`, `Modal`, `Image` or `Video`.
2. **Put the TLV on the wire**, not CBOR and not JSON. Keep A2UI's JSON
   for files that people and agents edit (the layout document), and for a
   bridge from A2UI over MCP.
3. **Send panels as synced state over SSP**, with the diff as a batch of
   A2UI messages. Send button actions in the client's input stream.
4. **Add two extensions only:** `mosey_slot` in the surface metadata,
   and `removeComponents`. Keep keys, focus and windows in moseygui.
5. **Refuse MCP Apps** by not declaring the extension. Accept MCP UIs
   only in A2UI form.
6. The renderer is about 300 lines. Use this number to set the UI-layer
   budget (`ui-discussion.md` §6 point 6).

**Note, 2026-12-09.** A review with Dan replaced parts of §8. Item 6:
the UI layer has no fixed budget (G18). Item 4: `mosey_slot` and the
`Panel` slot go. A surface sends `mosey_group`, and the local layout
places it (G20). Item 3: panels sync as a sub-state in a container on the
session's SSP channel (G20). Item 2: the TLV takes the element rule of
`versioning.md`. §9 questions 1, 3, 4 and 5 have answers in G18 and G20.
The rest of this record stays as it was written.

## 9. Open questions

1. A per-session number for each surface id and component id would make
   small updates about a third shorter. Is it worth a table on each side?
2. Where does an action go in `userinput`: a new event kind, or a
   channel stream? A kind is simpler. It must be ignorable (bit 7) for an
   older server.
3. The key table (§3.3 item 4): is it part of the layout document, as a
   mosey extension, or a separate file?
4. The far side proposes a layout change (G18). Is a proposal a batch of
   A2UI messages against the user's layout, shown in galley as a diff?
5. Does a plain terminal draw panels? The model allows a text renderer:
   A2UI lists Go terminal renderers [doc]. G18 says only if it costs
   little. S13 did not measure it.
6. **Not verified:** the remote-DOM removal in MCP-UI (§4.2), and the
   release date of A2UI v1.0. The page says "Last Updated Jun 8, 2026".
