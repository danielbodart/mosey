# S9: herdr's mods in Go, on Gio, with mosey as the transport

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

**Goal (Dan).** "Something that's still mainly compatible with herdr —
community and plugins and the UI — ... instead of being written in Rust,
written in Go using our Gio UI kit", with mosey as the transport.
"Dropping prediction / thin client is not an option, it's critical to
train usage."

**Questions.**

1. Can goja (JavaScript in pure Go) run herdr-app's shipped mods
   unchanged?
2. How large is herdr's gpui-kit layout and style layer when we build it
   again on Gio?

**Answers.**

1. **Yes, with one preprocessing step.** goja has no ES modules. esbuild
   (pure Go) turns each mod into CommonJS at load time. Then all 38 mod
   files compile, and the `tabs` and `agents` mods run unchanged. Their
   Unicode regular expressions give the same results as V8. The cost is
   binary size: goja adds 9.6 MB and esbuild 6.7 MB (§2.4).
2. **About 1,500 lines of Go for the two mods**, plus 600 lines of
   JS bridge. The 24 shipped mods call 116 of gpui-kit's 3,314 element
   methods. S9 implements 92 of them. Most of the 3,314 names are
   generated scale variants (`gap_x_neg_1p5`), which one table of about
   60 families covers.

Both mods draw in a Gio window from a real herdr-core (hc), across a
mosey channel stream on a simulated path with 10% loss
([`live-hc.png`](live-hc.png)). Synthetic data gives
[`fake.png`](fake.png).

**Recommendation: go**, with two decisions for Dan first (§7). §10 records
the direction chosen after the spike.

## 1. What the spike is

Every path is under `spikes/s9-herdr-mods/`. The spike reads herdr-app's
`defaults/` folder at run time (default
`~/Projects/herdrdev/herdr-app/defaults`). It copies no herdr code.

| Path | What it does |
|---|---|
| `host/` | goja runtime. Loads `mods/<name>/main.js`, runs esbuild on it, gives it `gpui-kit`, `gpui-base` and `herdr` written in Go. Counts every method and export that a mod uses or that S9 lacks. |
| `ui/` | The element tree, a one-pass flexbox layout and a Gio painter. |
| `world/` | herdr's model (spaces, tabs, panes, agents, terminals), derived from hc `Terminal` records. `fake.go` is a synthetic session. `events.go` applies `events.subscribe` lines. |
| `live/` | `hc connect` on the server side of an `internal/testkit/netsim` path, carried over one `internal/channel` stream. A client for hc's framed JSON-RPC. |
| `shell/` | A fixed window: `agents` in a 268 dp sidebar, `tabs` in a 46 dp bar. |
| `cmd/s9shot` | Draws both mods from synthetic data with Gio's headless renderer. |
| `cmd/s9live` | The same from a real, isolated hc, over a lossy path. |
| `cmd/jsprobe` | Compiles every mod in goja; compares the mods' regexes with node. |
| `cmd/audit` | Counts what every mod uses; renders every mod once in S9. Output: [`audit.md`](audit.md). |
| `scripts/hc-isolated.sh` | Runs the downloaded hc with its own `HC_SESSION`, `HOME` and XDG folders under `/var/tmp`, and an empty environment. |
| `scripts/fake-agent.sh` | A stand-in agent: it writes OSC 7501 status reports. It calls no model. |

The build is S8's: cgo with `zig cc`, the same forked Gio as
`cmd/moseygui`. `host`, `ui`, `world`, `live` and `shell` build without
cgo.

## 2. The JS engine: goja

### 2.1 What works

- **ES modules: no.** All 38 `.js` files under `mods/` fail in goja as
  written ("Unexpected reserved word" at the first `import`).
- **After esbuild to CommonJS: all 38 compile.** esbuild runs with
  `Target: ESNext`, so it changes only the module syntax. It downlevels
  nothing.
- **Modern syntax works**: classes with public, private (`#x`) and static
  fields, optional chaining, `??` and `??=`, optional `catch` binding,
  async functions, spread, `Array.prototype.at`, `flatMap`, `findLast`,
  `toSorted`, `Object.groupBy`, `Promise.allSettled`.
- **Unicode property escapes work.** The mods have 8 regexes with
  `\p{...}` and the `u` flag (`\p{L}`, `\p{Emoji}`,
  `\p{Emoji_Presentation}`, `\p{Extended_Pictographic}`,
  `\p{Regional_Indicator}`, `\p{Grapheme_Extend}` and more). goja
  compiles all 8. On 22 sample agent titles, goja and node 24 agree on
  176 of 176 (pattern, title) pairs. Example: the `agents` mod's `clean`
  removes "✳ " from "✳ Port the flexbox layer", as in herdr.
- `Date`, `localeCompare` and `toLocaleTimeString` work.

### 2.2 What is missing in goja

| Missing | Used by the mods? | Workaround |
|---|---|---|
| ES modules (`import`, `export`) | Yes, all | esbuild to CommonJS at load (S9), or a small line rewriter (§2.4) |
| `localStorage` | Yes, 28 uses | The host gives it, per mod (S9: in memory) |
| `Intl` | No | Not needed now |
| `structuredClone` | No | Not needed now |
| `setTimeout`, `setInterval`, `queueMicrotask` | No: AGENTS.md forbids them; mods use `cx.timer` | The host gives `cx.timer` |
| `TextEncoder`, `AbortController`, `fetch`, `fs/promises` | Not by the two mods | The host must give them for third-party mods |
| `toLocaleDateString(locale, options)` | `win98` only | goja ignores the options. A small Go formatter is enough |

### 2.3 Speed

On this machine, one render of both mods (the JS `render()` calls and the
element tree) takes 1.6 ms. Layout of the 146 nodes takes 27 µs with
cached text sizes. herdr re-renders a mod when its live data changes, not
on every frame. Thus speed is not a risk.

### 2.4 Size: a cost to decide

Measured with `go build -ldflags "-s -w"`, Go 1.27.4, linux/amd64:

| Binary | Size |
|---|---|
| hello world | 1.5 MB |
| goja and one regex | 11.1 MB |
| esbuild `Transform` | 8.2 MB |
| goja + esbuild + regexp2 (`jsprobe`) | 17.4 MB |

goja adds 9.6 MB, and esbuild 6.7 MB. moseygui is 18.6 MB now (S8). The
rule "ask before heavy deps" applies. Options:

- **Drop esbuild.** The mods use only these module forms:
  `import { a, b } from "x"`, `import X from "./x.js"`,
  `export default class`, `export class`, `export const`,
  `export function`, `export async function`. A line rewriter for these
  is about 80 lines. It is less safe than a parser for community mods.
- **Keep goja.** Pure Go, no cgo. 9.6 MB.
- **QuickJS through `zig cc`.** herdr itself runs QuickJS (rquickjs).
  moseygui already uses cgo with zig. QuickJS has ES modules, so
  compatibility is exact and no esbuild is needed. S9 did not measure its
  size.

## 3. The UI layer on Gio

### 3.1 Size

| Part | Lines of Go |
|---|---|
| `ui/node.go`: element tree, style | 175 |
| `ui/layout.go`: flexbox | 385 |
| `ui/paint.go`: Gio painter, text, icons, hit test | 332 |
| `ui/svgpath.go`: SVG arc fix for oksvg | 88 |
| `host/element.go`: the element methods, scale families | 551 |
| **Layout and style layer** | **1,531** |
| `host/host.go`, `host/herdr.go`: goja bridge, modules, `cx`, events | 589 |

The surface is large in name only. `gpui-kit.d.ts` declares 3,314
element methods. Most are generated: one family and one scale step
(`gap_2`, `w_1_2`, `mx_neg_1`, `border_2`, `rounded_md`, `text_sm`).
`host/element.go` derives all of them from about 60 families and one
suffix parser.

### 3.2 What was easy

- GPUI's builder chain maps directly to Go functions on a node.
- `hover(s => s.bg(...))` records style setters on a scratch element.
  The painter applies them to the node under the pointer.
- Gio's text shaper gives sizes and the "…" truncation that `truncate()`
  needs.
- Gio's clip and paint ops give rounded boxes, borders and clipping.
- Events: a hit test, then delivery from the deepest node up, until a
  handler calls `cx.stop_propagation()`. A test clicks a tab, and the
  `tabs` mod's handler runs `tab.select`.

### 3.3 What was hard

- **SVG.** Gio has no SVG. S9 uses oksvg (a pure Go rasteriser). It
  failed on 76 of 180 shipped icons for four reasons: `currentColor`,
  `url(#gradient)` paint, `width="1em"`, and arc flags packed against
  the next number (legal SVG, common in minified icons). S9 fixes all
  four. A test now rasterises all 180. A production build needs a real
  SVG-path-to-Gio converter, so that icons stay vectors and scale with
  zoom.
- **Tinting.** `svg()` is a mask in GPUI: the text colour paints the
  icon's alpha, whatever colours the file names. S9 recolours the raster.
- **Flexbox exactness.** S9's layout is one pass. The automatic minimum
  size is 0, not the min-content size. It has no `flex-wrap` and no
  absolute positioning. That is enough for these two mods. All mods
  need a full CSS flexbox, as GPUI's Taffy has. That is the largest
  single part of the remaining layer (§4.3).
- **Second pass.** `tabs` calls `cx.notify()` from `on_size_change` to
  keep the active tab in view. Thus a frame can need a second render
  after layout. S9 does up to three passes.
- **Fonts and metrics.** S9 uses the Go fonts. herdr uses the system UI
  font and GPUI's line height. The screenshot is close to herdr's look,
  but it is not the same to the pixel. The theme colours are S9's own mix
  of the terminal palette. herdr derives them in `src/settings.rs`.

## 4. Audit of all shipped mods

The full tables are in [`audit.md`](audit.md). `cmd/audit` makes them
from herdr-app's files. herdr-app ships 24 mods (with `win98`).

### 4.1 Summary

- **Element methods.** The mods call 116 distinct element methods. S9
  implements 92. Most calls are to a few methods: `child` 980,
  `text_color` 313, `when` 276, `bg` 209, `flex_none` 197.
  The counts are upper bounds: the count is by name, so `map`, `value`,
  `focus`, `open` and `start` also count calls on arrays and handles.
- **The 24 methods S9 does not have**: focus and keys (`focus`,
  `track_focus`, `on_key_down`, `key_context`, `on_action`), mouse
  (`on_mouse_move`, `on_window_mouse_move`, `on_mouse_down_out`), text
  (`line_height`, `font_family`, `underline`, `cursor_text`), layout
  (`flex_initial`, `flex_shrink`, `flex_wrap`), `loop` (animation),
  `accessibility_label`, `viewport_from_layout` (scrollbars), and a few
  handle methods (`value`, `open`, `input`, `start`, `active`, `footer`).
- **gpui-kit exports used**: `div` (24 mods), `View` (24), `svg` (18),
  `image` (13), `Background` (1), `PathBuilder` (1).
- **gpui-base exports used**: `h_flex` (24), `v_flex` (16), `Input` (6),
  `InputState` (6), `ScrollHandle` (4), `Scrollbar` (3), `Button`,
  `Editor`, `EditorState`, `TextView`, `v_virtual_list` (1 each).
- **herdr exports used** (uses / mods): `run` 192/20, `props` 81/19,
  `shared` 78/9, `spaces` 76/15, `window` 70/14, `layout` 58/7,
  `agents` 47/6, `machines` 47/2, `setShared` 44/8, `exec` 39/8,
  `theme` 36/22, `closeOverlay` 34/13, `panes` 33/16, `keys` 31/5,
  `openOverlay` 24/10, and 17 more with fewer uses.
- **`cx` methods**: `notify` 145, `stop_propagation` 59, `spawn` 34,
  `timer.every` 14, `timer.after` 13, `focus_handle` 12, `sleep` 5,
  `write_to_clipboard` 5, `bind_keys` 1.

### 4.2 Each mod in S9's host

`cmd/audit` opens every mod in S9 with the synthetic data and renders it
once. A missing export is a deep stub: the mod continues, and the audit
counts what it reached for.

| Result | Mods |
|---|---|
| Renders, nothing missing | `agents`, `tabs`, `pane`, `peek`, `sheet-pane`, `terminals-pane`, `toast`, `workspace-chrome`, `workspace-status`, `win98` |
| Renders, some parts missing | `confirm`, `menu` (keys, focus); `spaces`, `terminals-bar` (one layout or mouse method); `sheet-side`, `sheet-tabs` (`checking`, scrollbar); `changes`, `help`, `machine-add`, `picker`, `prompt`, `worktree` (text input) |
| Does not render | `files` (loops on the stub for `watchFolder`), `new-menu` (`knownAgents` result) |

Some mods render a nearly empty tree (`pane`, `win98`): they need props
or overlays that the fixed shell does not give.

### 4.3 What remains, estimated

These are estimates [derived from S9's sizes], not measurements.

| Part | Lines of Go (estimate) |
|---|---|
| The rest of the element surface | 300 |
| Focus and keys (`track_focus`, `on_key_down`, `bind_keys`, actions) | 400 |
| Text input: `Input`, `InputState` on Gio's `widget.Editor` | 600 |
| `Editor` (code view with syntax colours, line numbers, folds) | 3,000 or more |
| `TextView` (Markdown) | 800 |
| Virtual lists and `Scrollbar` | 400 |
| Full CSS flexbox (Taffy's behaviour) and vector SVG | 2,000 |
| Animations (`loop`, `transition`, `frames`, real-time `spin`) | 200 |
| Async host calls through hc (`exec`, `hc`, files, `watchFolder`, `knownAgents`, `fetch`) and an event loop | 800 |
| Overlays: dialog, popup, window, toast, placement | 700 |
| Layout documents (`layouts/*.json`: rows, columns, stacks, dividers, resize, corners, pane frames, floating blocks, options) | 2,000 |
| The app model and its ~70 commands, kept in the core's `herdr-app` document | 4,000 |
| Settings, themes, keys, programs | 800 |
| Terminal panes on mosey (§6) | 1,500 |
| **Total** | **about 17,000** |

For scale: herdr-app's own Rust is 39,000 lines, its JS shell
(`crates/herdr-shell`) 85,000, and its UI kit (`vendor/gpui-kit`)
165,000. The `Editor` and the text input are the largest single risks.

## 5. A real herdr-core over mosey

Dan approved a download of hc. hc is not in nix.

- **The binary.** hc 0.1.23 for linux-x86_64, from the release manifest
  that `install.sh` reads. Its sha256 matches the manifest. It is in
  `spikes/s9-herdr-mods/.hc/`, which `.gitignore` excludes. The
  installer did not run. hc is not on `PATH`.
- **Isolation.** `scripts/hc-isolated.sh` runs hc with `env -i`, its own
  `HC_SESSION`, `HOME`, `XDG_RUNTIME_DIR`, `XDG_STATE_HOME`,
  `XDG_CONFIG_HOME` and `XDG_DATA_HOME` under a new folder in `/var/tmp`.
  hc uses the systemd user manager only when `XDG_RUNTIME_DIR` is the
  real one (`platform/systemd.rs`, `manager()`). Thus this core writes
  no unit and asks for no linger. `s9live` stops the core and deletes the
  folder at the end. No core from S9 was left running.
- **The path.** `s9live` starts fake agents in the core
  (`hc run --bg --label herdr.space=.. --label herdr.tab=..`, sub-agents
  with `--parent`). It opens one `internal/channel` stream over
  `internal/testkit/netsim`. The far end runs `hc connect`. The near end speaks
  hc's framed protocol: `hello`, then `events.subscribe`, with CREDIT.
  `world.Apply` applies each event line.
- **Results** (60 ms one-way delay, seeded loss, 12 s):

| Loss each way | Hello | Subscribed (9 terminals) | Status change to the mods |
|---|---|---|---|
| 10% | 133 ms | 0.78 s | median 63 ms (n=3) |
| 30% | 1.1 s | 3.4 s | 1.5 s (n=2) |

- **A trap.** An event frame is not an event line. One DATA frame can hold
  two lines, or part of one. The first `s9live` lost status changes
  because of this. herdr-app's `EventLines` splits by newline, and now
  S9 does too.
- At 30% loss the channel's retransmission back-off (to 4 s, RFC 6298)
  makes the status lag long. Agent status is small and rare, so this is
  acceptable. A full hc session (attach streams, file reads) on the same
  channel needs a measurement at the losses mosey targets.

## 6. Do thin-client panes fit herdr's pane model?

**Yes. They fit on the client side. They need a new piece on the server
side.**

- **herdr's model.** A pane shows a core terminal. herdr-app attaches to
  it (`terminal.attach`: raw bytes on their own framed channel) and runs
  its own emulator (Ghostty's VT) in the app. `terminals()` is the
  core's metadata. `terminalRows(terminal, from, count)` reads up to 128
  rows of the app's attached view, and is null without one.
- **mosey's model.** The server runs the emulator. SSP sends the screen
  state, with a bounded window of history (`screen.md` §2.5). The client
  predicts keystrokes.
- **The fit.** A herdr pane on mosey is an SSP screen, not a byte stream.
  - `terminals()`, statuses and all other core calls ride a mosey
    channel stream. S9 shows this works.
  - `terminalRows` reads the client's SSP grid and history. They have
    the cells, widths and wraps that it returns. It must read the
    confirmed screen, not the predicted cells.
  - Prediction stays in the terminal view, which is moseygui's renderer.
    Mods never draw terminal cells, so mods do not see prediction.
  - Size control (`SIZE_CONTROL`, "this viewer leads") maps to mosey's
    resize.
- **The new piece.** On the server, mosey's proto must read an hc
  terminal (`terminal.attach` through a local `hc connect`) in place of
  a pty, and write the user's keys to it. It feeds the same emulator and
  SSP as now.
- **A decision for Dan.** A herdr window shows many panes at once. mosey
  now syncs one screen per session. The options are one mosey session
  for each visible pane, or several SSP screens in one session.
- **Not covered.** hc's own remote machines (`hc machine add`, core to
  core over ssh) are a second transport beside mosey. S9 did not look at
  how the two meet.

## 7. Go or no-go

**Go.** goja runs herdr's mods unchanged after a module transform. A
Gio layer for the two main mods is 1,500 lines. A real hc works across a
lossy mosey channel. Thin-client panes fit the pane model.

Two decisions come first:

1. **The JS engine and its size**: goja (+9.6 MB) with esbuild (+6.7 MB)
   or a small import rewriter, or QuickJS through `zig cc` (the engine
   herdr uses).
2. **Panes in the protocol**: one mosey session for each pane, or many
   SSP screens in one session.

## 8. What S9 did not do

- No live, interactive Gio window: S9 draws headless only. Clicks are
  tested through `ui.HitTest` and `Host.Dispatch`.
- No layout documents: the window is fixed, not `layouts/main.json`.
- No text input, focus, keys, overlays, virtual lists or scrollbars.
- No measurement of QuickJS.
- herdr's exact theme derivation and fonts.
- Terminal panes: the pane area is empty.
- No test of SSH agent forwarding. A worker that an agent starts with
  `hc run` gets hc's own environment, not the per-terminal `env` that a
  client gives (`terminal.run`'s `env` is not a CLI argument). Thus a
  worker does not see a forwarded agent unless the runtime gives it one.

## 9. How to run

```sh
cd spikes/s9-herdr-mods
CGO_ENABLED=0 mise exec -- go test ./ui ./shell     # the mods render; icons rasterise
CGO_ENABLED=0 mise exec -- go run ./cmd/jsprobe     # goja on every mod; regexes against node
CGO_ENABLED=0 mise exec -- go run ./cmd/audit > audit.md
scripts/build.sh ./cmd/s9shot /tmp/s9shot && /tmp/s9shot -o fake.png -hover ag-t6
scripts/build.sh ./cmd/s9live /tmp/s9live && /tmp/s9live -loss 0.1 -o live
```

`s9live` needs `.hc/herdr-core`: download it as §5 says.

## 10. After S9: the direction (2026-12-05)

These are Dan's decisions and the open questions after the spike. They
are not yet in PLAN.

- **Thin client and prediction stay.** An hc byte stream over a mosey
  channel alone is not enough.
- **mosey can be the runtime.** hc has 39 API methods, but 39,600 lines
  of Rust. mosey already keeps terminals alive, runs the emulator,
  answers the 7501 probe and copies itself to each host (D7). The option
  under study is a `hc`-compatible CLI for the commands that agents use
  (`run`, `send`, `wait`, `read`), and the mods hosted directly on mosey,
  with no hc binary. Then workers are children of mosey, and agent
  forwarding to them is mosey's own decision.
- **Trusted marks stay native.** The hop chain, the root and container
  marks and the host colour are never drawn by a mod. Mods are trusted
  code with no sandbox, so a mod could fake them.
- **Status first.** OSC 7501 status goes through mosey as an optional
  property op, with no protocol number change. Then the title and the
  status go into `mosey -list`. Then `-read`, `-send` and `-wait`.
