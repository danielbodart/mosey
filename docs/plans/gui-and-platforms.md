# mosey GUI and platforms: plan

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Written on 2026-11-30, from spike S8 and design sessions with Dan. §2
lists what Dan decided. Do not reopen it without asking Dan. §8 lists what
is still open. The S8 findings are in
[docs/spikes/s8-gio/FINDINGS.md](../spikes/s8-gio/FINDINGS.md).

---

## 1. Goal

mosey gets its own terminal window, built with [Gio](https://gioui.org).
The same app runs on Linux, Windows, macOS and Android, and later on iOS.
On Linux it replaces GNOME Terminal and the kgx patches in nix-config. On
Android it replaces Termux, and it keeps the SSH key in the phone's secure
chip.

Spike S8 (`spikes/s8-gio`) showed that this works on Linux. A real mosey
session drew in a Gio window, with JetBrains Mono and the Dracula colours.
With software rendering, a key reached the frame in a median of 2.3 ms.

## 2. Decisions

| # | Decision | Why |
|---|---|---|
| G1 | **Binary shape.** Linux: `mosey` stays static (client and server). `moseygui`, one word, is a separate binary that holds the window. Both can be installed side by side. Windows and macOS: one binary. On macOS this depends on GO2. Android and iOS: one app, with the client in the app's process. **Amended 2026-12-24 (Dan): on Windows `mosey.exe` and `moseygui.exe` stay separate; moseygui is a GUI-subsystem program, so it never shows a console.** The one binary of G9 flashes a console at each start from Explorer, and Dan does not want that. | On Linux, the static `mosey` is the fallback if the GUI build has a problem. On the other platforms, no binary is static anyway. |
| G2 | **D1 amended: cgo is allowed in `cmd/moseygui` only.** `cmd/moseygui` is a Go module of its own, with a `replace` to the root module. It is built with `zig cc` (zig 0.16). The root module stays `CGO_ENABLED=0`, and CI makes sure of it. The one exception is `internal/testkit/guiload`, which only darwin tests import (GO2). Gio goes into `DEPENDENCIES.md`. | Gio needs C on Linux (Wayland, xkbcommon, EGL) and on macOS (AppKit, Metal). With its own module, Gio is not in the root `go.sum`, and the root checks (`go vet` for linux, darwin and android with cgo off) do not change. Go's `internal` rule uses the import path, so the module can still import `internal/app`. |
| G3 | **Linux target.** glibc 2.39 or newer. Wayland only. OpenGL and Vulkan. wayland-client, wayland-cursor, xkbcommon and libffi are static archives inside the binary. The binary needs only `libc.so.6` and `libEGL.so.1` from the system. It must run in a VM with software rendering. | Every newest LTS desktop is Wayland with glibc 2.39 or newer. Gio skips Mesa's software Vulkan (lavapipe) when it draws to a window, so VMs need the OpenGL path (llvmpipe). The fork removes the skip (G14), which gives VMs lavapipe as a second path (S8 §3). OpenGL stays: with software rendering it was faster, a median of 2.3 ms against 5.2 ms on lavapipe (Dan, 2026-11-30). |
| G4 | **moseygui runs no server roles itself on Linux.** For a local session, it runs the static `mosey` next to it as the server. For an upload (D7), it sends the static `mosey` of the same version, never itself. | Go's `syscall.AllThreadsSyscall` returns ENOTSUP when cgo is on. The Linux sandbox needs it, and it fails closed. macOS does not use it (GO2). |
| G5 | **No duplicated code.** The command is the package `internal/app`, which `cmd/mosey` and `cmd/moseygui` both call. The GUI gives its own `app.Frontend`, which returns a `terminal.Terminal` and a `client.Painter`. | Done in commits ed7b4e7 and a9fef20. |
| G6 | **JetBrains Mono and Dracula, built in.** No font or colour choice in v1. A release includes the font's `OFL.txt`. | Dan's standard. Choice comes later (§3.7). |
| G7 | **The client's colours go to the server.** A session has one client at a time: a new attach takes over, and the old client is disconnected. Each attach sends the client's foreground, background and 16 colours, and the emu takes them. emu uses them to answer OSC 10, 11 and 4. The terminal client gets the colours from its own terminal with OSC 10, 11 and 4. This is an addition in the current protocol number. | vim and other programs ask the terminal for its colours to choose a light or dark scheme. `ipc.Init` and `emu.Options` already carry the colours, but nothing fills them, and the emu cannot change them after it starts. |
| G8 | **Closing a window detaches the session.** With `-close-if-idle`, it ends an idle session, as `mosey` does today. When the shell exits, the window closes. | The same as GNOME Terminal with `mosey -new -close-if-idle` today. |
| G9 | **The command line is the same as `mosey`.** `moseygui [HOST] [COMMAND]`, with `-s`, `-new`, `-list` and the other flags. On Linux, the desktop entry runs `moseygui` directly, so v1 needs no detection. On Windows and macOS, the one binary opens a window only on a specific launch signal: on Windows, it owns its console (`GetConsoleProcessList` returns 1); on macOS, LaunchServices started it from the app bundle. "stdin is not a tty" alone is never the signal. Windows has two binaries since G1's amendment of 2026-12-24, so the Windows signal is not used. | One tool to learn. A script, cron, a pipe, `mosey HOST CMD < file` and `ssh HOST mosey --serve` all run with no terminal, and none of them must open a window. |
| G10 | **Side by side first.** moseygui gets its own shortcut. Super+T, the search provider and the kgx patches stay until Dan chooses to switch. Then the kgx patches go. | moseygui must prove itself in daily use first. |
| G11 | **The layout is a document (Dan, 2026-12-06; modes 2026-12-09, G20; tabs 2026-12-26).** Tabs, a session list and a sidebar are components in a layout document (G18), not code in moseygui. `Tabs` is a normal content component of the catalog (B7 in `base-catalog-and-themes.md`). On the desktop the default layout is one session in each native window: the OS window manager (for Dan, PaperWM) does the layout. On a phone the default layout is a session list and one terminal. Every platform has two modes. `separate` gives each surface its own native window, and it is the desktop default. `combined` puts all surfaces in one window, and it is the phone default. A laptop without a window manager can use `combined`. | On the desktop the OS window manager does the layout by default. One user's choice of window manager must not stop a client of the library (B7). A layout that is a document lets an agent change the UI on request ("AI-native"), and a user who wants tabs gets them from the same components. |
| G12 | **Gio is the GUI toolkit (locked by Dan, 2026-11-30).** | A terminal needs only a window, keys with IME, the clipboard and fast text. Gio is pure Go on Windows, native on Wayland, and gives the IME edit model that Android swipe needs (§4). Fyne, Ebitengine, GTK4 with VTE, a web view, and Rust were each worse on one of these. The risk is one main maintainer: mosey uses only a thin part of Gio, behind the `Frontend` and `Painter` seam, so the layer can be replaced or forked. |
| G13 | **Two stages on each platform (Dan, 2026-11-30).** First the terminal client works in the platform's own terminal: GNOME Terminal, Terminal.app or iTerm2, Windows Terminal, Termux. Then moseygui adds the extended features (§3). The terminal client stays fully supported after moseygui arrives. iOS has no stage 1, because an iOS app cannot run another program's binary. State on 2026-11-30: stage 1 is done on Linux, macOS and Android (Termux). | A bug in stage 1 is in the client or the network code. A bug that appears only in stage 2 is in the GUI. The terminal client is the fallback on every platform, as the static `mosey` is on Linux (G1). |
| G14 | **A fork of Gio (Dan, 2026-11-30).** The fork is on Dan's GitHub account and starts from Gio main, not v0.10.3. `cmd/moseygui/go.mod` pins it by commit with `replace`. Each patch also goes upstream to Gio. The patches: (1) remove the lavapipe skip; (2) the Wayland primary selection; (3) Wayland file drop, into main's `input.DropEvent`; (4) only if main does not do it: ask for client-side decorations at window creation. **State on 2026-12-01:** all four are on the fork's `mosey` branch: (1) 2c135f46, (2) f31f02c9, (3) 36968a74, (4) 4f7c9b11. Main asks for a decoration mode only when the option changes, not at creation, so (4) was needed. A fifth patch, adc3c566, fixes GO7. None is upstream yet. **Second batch, decided by Dan on 2026-12-01** (step 7c): (6) Caps Lock and Num Lock in `key.Modifiers`, from the keyboard library's locked state; (7) the key's unshifted character and a keypad flag in the key event, so the window drops its US table (Dan uses a UK layout; the fork test uses one); (8) read the xdg_toplevel states in the configure event, so that maximised, full screen, tiled and the return from a minimise reach Gio's mode; (9) a title-bar press starts the move only after the pointer moves or the double-click time passes, so a double-click maximises and restores. **Done on 2026-12-01:** (6) 122e78a6, (7) 750a6ac6, (8) 538daaa4, (9) cc487b60, each with a fork test. (6) also makes a key filter ignore the lock states, and Gio's own shortcuts too, or Tab stops moving the focus while Caps Lock is on. (7) also names the keys outside ASCII, such as `£`: before, they gave no key event. (8) adds `Config.Tiled`, and Gio's resize edges go while tiled. moseygui uses all four (b75bb45). **(10), 2026-12-01:** the mouse pointer was tiny on GNOME on NixOS. Gio loaded the cursor theme in `XCURSOR_THEME`, which GNOME does not set, so libwayland-cursor looked for a theme called "default". NixOS has none, so it drew its small built-in cursors. The fix, dc2c3f1a with a fork test: when the compositor offers the cursor-shape protocol, Gio sends the cursor's name and the compositor draws it in its own theme and size. GNOME Shell 50.6 offers it (version 2), and so does the harness's sway 1.12. Without the protocol, Gio uses "default" only if it exists, else Adwaita, and size 24, not 32, when `XCURSOR_SIZE` is not set. **(11), 2026-12-01:** Gio sent the requests of its event handlers, such as the ack of a configure, only at the next dispatch, after the program had the events and drew a frame. 2ef8c15d with a fork test flushes them before the program gets the events. Without it, the harness's tiling step failed in some runs (§3.1). moseygui pins 2ef8c15d (01199fa). It uses (2) since 2026-12-01, but does not use (3) or (4) yet. **(12), 2026-12-02:** the scroll source, the wheel's notch count and the scroll stop, for scrolling as in GNOME Console (§3.2). `pointer.Event` gets `ScrollSource` (wheel, finger, continuous, wheel tilt, or kinetic for Gio's own fling) and `ScrollSteps` (the notches). A new kind, `pointer.ScrollStop`, comes from `wl_pointer.axis_stop`, when the fingers leave the touchpad. A handler that does not ask for the kind does not get it, so other programs see no change. Gio's fling stays, as a Scroll of its own with the kinetic source. 6e2d8452, with tests in `app` and `io/input`; moseygui pins it. The seat stays at version 5: version 8 would give `axis_value120`, the parts of a notch of a high-resolution wheel, but needs the listeners of versions 6 to 8. **(13), 2026-12-13** (Dan, step 23 (h)): a window's own app_id. Gio set one app_id for the process (`app.ID`). The window option `app.AppID` sets it for one window: `xdg_toplevel_set_app_id` on Wayland, nothing elsewhere. Each surface window of `separate` gets `mosey.` and its group (`ui.md` §11), so window manager rules can place it. b278f4c1, with a fork test; moseygui pins it. **(14), 2026-12-27** (Dan, GO10 option a): a request for attention. `Window.Perform(system.ActionRequestAttention)` asks the desktop to draw the user's attention to the window, without the focus. On Wayland it uses `xdg_activation_v1`: a token for the window's surface with no input serial, then `activate` with that token. Other platforms ignore it. 0aaf5d2f, with a fork test against a fake compositor; moseygui pins it (§3.1). | Gio lacks these on Wayland (S8 §6). Main already has the decoration request, file drop on macOS and Windows, and the Android foreground service that S9 needs. G12 allowed for a fork. With G2's own module, the fork does not touch `mosey`. |
| G15 | **Links: http and https only in v1 (Dan, 2026-11-30).** Ctrl+click opens a link. The URL shows when the pointer is on it. Other schemes do nothing. | The OSC 8 spec requires only http and https. Ghostty had an advisory (GHSA-cw69-wm67-5pv8) for links that opened local files and custom schemes. More schemes can come later, as other terminals allow them. |
| G17 | **Kitty keys are always on in the server; each client adapts (Dan, 2026-12-01).** The server's emulator answers the kitty query and sends the program's flags to every client in `Modes.KittyKeyboard`. Thus every program sees a terminal that supports kitty keys. (1) moseygui encodes kitty codes itself. (2) The terminal client in a local terminal with kitty support sends the program's flags to that terminal and forwards its codes. (3) The terminal client in a local terminal without it (GNOME Console, VTE) decodes the legacy bytes into key events and encodes them again with `internal/gui/keys`. The decoder has a fuzz target. (1) is done (2026-12-01). (2) and (3) are done (2026-12-02, 07ea339, 212ac47): the start query asks `CSI ? u` before DA1; with support, the renderer pushes a level of flags and pops it at the end; without it, `internal/termkeys` translates. | A program decides at its start if it can use kitty keys, and keeps that decision. A capability in the client line (`screen.md` §11 item 8) cannot follow clients that attach later, and it needs a protocol field. Translation cannot add what the legacy bytes lose (Shift+Enter is `\r`, Esc+x is Alt+x, no key releases). It does give the program the codes that it asked for. The client does it, not the server: the client sees how the bytes arrive, so it can tell Esc then x from Alt+x, and it knows its local terminal. |
| G16 | **The window queues keys and never drops one.** | Input flow control (`ssp.md` §10.1) stops the client's reads while 64 KiB of input waits on the server. Under a terminal, the keys wait in the pty, and other terminals queue them too. The S8 spike dropped them, which is a fault. |
| G18 | **UI extension: chrome outside, terminal inside, all of it data (Dan, 2026-12-06).** Three layers, each with its own trust: (1) **the trusted frame**, native, that no document can change: the hop chain, the root and container marks and the host colour (D9, §3.1); (2) **the layout document**, a local file that the user owns and that an agent changes on the user's request; (3) **panels from programs**, sent by the far side, shown only in a slot that the layout gives, made only from a fixed catalog of components. No code runs: bounded expressions only. The far side can only *propose* a layout change; the user approves it locally, in galley (G19). Panels are drawn by moseygui; a plain terminal draws them only if that costs little. The wire encoding is binary, not JSON (train links). **herdr 2's JS mods are dropped**, so no JS engine (goja) goes in. If a script language is ever needed, it is Lua (gopher-lua: +1.2 MiB and the fastest of goja, gopher-lua and Starlark, measured 2026-12-06). **After spike S13 (Dan, 2026-12-06):** the model is A2UI v1.0 with mosey's own catalog. It describes whole layouts, not only panels; keys, focus and shortcuts stay native. Two extensions only: `mosey_group` (G20 item 8) and `removeComponents`. On the wire the encoding is mosey's own TLV (33 B for a progress update, +36 KiB of binary; CBOR gave +432 KiB and no less code). The files that people and agents edit stay A2UI JSON. Panels go over SSP as synced state, on the connection's UI channel (G20 item 2); a button action goes on that channel's client-to-server stream. MCP Apps are refused: they need a web view, and mosey does not declare their extension, so a server sends its text fallback. Instance ids may get short numbers on the wire, from a table for each session: the first use sends the name. This keeps any new name possible, including named composites, a possible mosey extension (a named template made only of catalog components, kept in the layout file). The size of the UI layer has no fixed budget: review it, and each increase must justify its lines (Dan). The terminal is one content type inside the UI (Dan, 2026-12-09, G20). It is not the host of panels. The chrome is documents too, except the trusted frame, whose facts the renderer fills from the connection. A surface sends `mosey_group`, and the local layout places each group with a `Surfaces` component. The TLV takes the element rule of `versioning.md`. A2UI JSON is locked for everything outside mosey. | herdr's mods run code with no sandbox on the client, and S9 estimated about 17,000 lines to host them all. Data from a fixed catalog keeps D9's trusted marks native and works when the owner of a panel is on another host. herdr (about 230k lines) and tuios (about 786k lines without tests) show how large a UI layer grows; Dan sees that size as a warning sign. Research and measurements: `ui-discussion.md`. |
| G19 | **galley becomes the inbox (Dan, 2026-12-06).** Its window is rewritten in Gio (§7 step 14), as components from G18's catalog. On Linux it stays a separate process, because its peer check needs that. On Android and iOS the inbox is a part of the one app (G1): its components and its list of questions, not its socket protocol or peer check. **Amended 2026-12-09 (Dan, G20):** galley becomes the inbox role of moseygui. It has no window of its own. Each question is a surface on its own socket connection, so an answer can reach only its own question. galley's services API and its rules are ported unchanged: focus, selection, withdrawal, the answers (once, for a time, always) and presence through `quoin-presence`. quoin needs no change. Keep the GTK window until the inbox reaches parity. The value of an obscured `TextField` goes only to the host that asked for it, and a remote surface never answers a local trust decision (PLAN D16, Dan, 2026-12-16). | One place for every approval and question, on every platform. galley's Go client and wire protocol are already portable; only its gjs and GTK window is not. |
| G20 | **The UI framework (Dan, 2026-12-09, a review of S13; 2026-12-11, a review of `ui.md`; 2026-12-11 and 2026-12-12, after spike S14).** (1) **The frame is facts. Everything else is documents.** The frame holds what mosey measured: the hop chain, the root, container and remote marks, the trust colours and the keyboard focus. No document can give these facts, hide a frame or change the trust colours. A layout can place and shape a frame. A local surface can switch its frame off, as an opt-in. "Local" means the session's own listener on this machine. (2) **Channels.** SSP syncs any `ssp.State`. The UI is its own SSP instance on its own channel of the connection: the channel type `ui` (`0x05`) in the hello (D15), and the frame kind `UI` (`0x0C`), whose body is one SSP datagram, as TERMINAL's is. Each SSP instance has its own RTT estimate, frame interval, retransmit timer, acks and heartbeats. So SSP's multi-fragment rule (`mayMint`, `ssp.md` §6.3) holds only its own channel. Do not put the UI on the terminal's SSP channel: S14 measured that a key echo then waits behind a large UI version, by that rule. The UI shares the connection's keys, packet counter, path and roaming. It is an addition inside the current protocol number. The terminal channel does not change: `screen.Grid` from the server, `userinput.Stream` from the client. The UI channel carries the UI state (all the surfaces of the session) from the server, and a stream of UI events, of the same shape as `userinput.Stream`, from the client. The terminal is one content type in the UI: the layout's `Terminal` component shows the connection's terminal channel. A connection with no terminal is valid: a sessions list negotiates `ui` and not `terminal`. D15 channels also carry the other delivery modes: the agent stream and port forwarding. The UI packages import nothing from the terminal side. **Chaff:** one chaff grid for the connection, in `ssp`, shared by its SSP channels (terminal and UI) only. CHANNEL streams and DATAGRAM frames stay outside it. The transport stays as it is. The endpoints tell the grid "I have something to send" and "the user gave input". While chaffing, each tick sends exactly one datagram, in this order: terminal, then UI, then chaff. A burst of fragments still goes whole on one tick. If a tick could carry a key and a UI datagram together, two datagrams on a tick would show that the terminal had a key. The client's mode starts on input on either channel; the server's on CHAFF frames. The 64-byte floor applies to every datagram on the grid. The grid belongs to the connection for three reasons: the observer sees the connection, not the channel (the frame kind is encrypted); it scales to more channels with one rate and one rule; and it is the one place that sees the sends of every channel. A grid belongs to an SSP channel, not to a UI element: all surfaces are in one UI state. (3) **Size.** One encoded surface has a fixed maximum, 16 KiB, so that it fits in one SSP burst. [Note, 2026-12-28: this holds for a surface without pictures. Since B2 (2026-12-26), the bytes of pictures are outside the 16 KiB. A surface with pictures is up to about 82 KiB, 58 fragments with the jumped chunk, so it takes more than one burst, and on `train-256k` more than one transmission (`ui.md` §4.3; `docs/spikes/s14-picture-cliff/FINDINGS.md` §10).] Measure the largest surface that fits on netsim and record it as [M]. The UI's SSP syncs a whole state, so the client never holds half a surface. A program pages large data, as a native list view does. (4) **Provenance.** Each surface carries a hop chain. Only mosey writes a hop. A program's own name shows only as a label after the chain, as `titlebar.HopName` does. A hop that a relay adds is a claim: it shows dimmed, after the measured hops, and it never changes the colour. Signed hops (the hop-provenance exploration) can make claims measured later. The chain format keeps an optional field for a signature. (5) **The socket.** A two-way Unix socket, named in `MOSEY_UI`, carries A2UI JSON lines. The server checks each message against the catalog and the limits, then stores it as TLV. A surface belongs to the connection that created it. Its actions go only to that connection, and it goes when the connection closes. An action goes from the client on the UI channel's own stream, then to the owner's socket as a JSON line. It works on a connection with no terminal. Keys and actions are not in one order; item 11 covers that. v1 supports `action`, `error` and `sendDataModel`. The value of an obscured `TextField` is in the renderer's data model, as A2UI says, and is zeroed after use (`ui.md` §5.6). `callAgentFunction` and `callRendererFunction` are refused with an `error` until a real panel needs them. (6) **Origins.** An origin is a set of processes that mosey trusts as one: the session or one container. A container is any boundary that a tool such as chase or frisket makes; they look the same to the user (Dan, 2026-12-12). Each origin has its own listener. The tool that makes the boundary (chase, frisket) asks the server for a listener, on the session's own listener, with the origin's name and kind. It mounts only that socket (frisket PLAN rule 8). The listener gives the first hop. On the session's own listener, uid 0 gives the kind root, and any other uid that is not the user's is refused. On an origin's listener the uid is not used. A process inside an origin cannot ask for a listener. The container work is in chase and nix-config. mosey only offers the request. (7) **The wire.** The TLV from S13, under the element rule of `versioning.md`: a critical length, the critical fields, then an optional tail. An older renderer skips an unknown optional property. (8) **Placement.** A surface may send `mosey_group` in `createSurface.metadata.extensions`, for example `sessions`, `machines` or `approvals`. The values are an open set. There is no placement hint: the far side gives meaning, and the client gives presentation. The local layout places a group with mosey's `Surfaces` component (`group`). A group with no place goes to the default place. The modes are `separate` and `combined` (G11). Tests run both on Linux. Surfaces in one place stack in the order that they were created. (9) **Keys.** `mosey_keys` in a surface's metadata maps keys to actions while the focus is in that surface. In the local layout, the actions come from a fixed set of local actions, and they are checked first. In any other surface, they are A2UI actions to the owner. A surface cannot bind a key that the layout uses. No surface gets keys without the focus. Showing a remote surface needs no prompt. Elevated actions go through galley. (10) **Clients.** A client offers `ui` only if it has a renderer. moseygui does. The plain `mosey` never does. A server hello that names `ui` to a client that did not offer it fails Dial, as for every channel type. A UI frame on a connection without `ui` is dropped and counted. The terminal client draws no surfaces and shows no notice. The server keeps surfaces while no `ui` client is attached. (11) **Stale actions.** mosey adds no mechanism. The catalog's documentation tells agents to bind the subject's id into an action's context. A list binds a row's value, never its position. `mosey_version` is an option for later. (12) **Order and the gate.** Hand-up (G21) comes first, and spike S14 (done, `docs/spikes/s14-key-echo/FINDINGS.md`) measured the cost before any build. A client offers `ui` only after the latency gate passes. The gate adds two netsim profiles built on `train`, each with a constant trace and a drop-tail queue of 32 KiB, as S14 had: `train-1mbit` (1 Mbit/s, the cost of a large surface) and `train-256k` (256 kbit/s, the cost of a list). They go in a separate list for the gate, not in `netsim.Profiles()`, because many tests run on every profile and the [M] tables of `ssp.md` §9.1.5 would change. On the existing profiles the gate checks no change in key echo between the terminal alone and the terminal with the UI channel. On the slow profiles the first production run records the cost in `ui.md` §3.9 as [M], and after that the gate fails only if the cost gets worse. The gate observes; it is not a target. Its tolerance is the noise of the terminal alone: the largest difference between two seed sets over 20 pairs, recorded once as [M], at least 1 ms, with outage keys left out as in S14 (gaps in a Mahimahi trace count as outages). Up to 4 times the tolerance, it passes, and nobody works on it (Dan, 2026-12-12). More than 4 times it is a big jump, a human decision: stop and tell Dan. A commit that expects a change says so and updates the [M] records. Do not change SSP timing or the tolerance to pass it. No pacer on the UI channel for now: it waits for real sample data from a real UI that Dan uses on a train. In S14, a fixed pace failed on links slower than its rate, and a delay-based pacer was complex and weak on LTE and after a roam. Each channel stays on the connection's one UDP port: inside WireGuard, mosey's usual path, all channels are one flow. (13) **Bounds.** Every [choice] value in `ui.md` is a bound open to discussion. An agent that hits one stops and tells Dan, and does not work around it. (14) **Stage one.** galley's approval surface is stage two (`galley-surfaces.md`). Stage one ships with no change to galley. Its surfaces are a hosts list (local: the literal `Host` names of `ssh_config` and `$XDG_STATE_HOME/mosey/hosts`, `localhost` first) and a sessions list for each host, which that host's server sends on a connection with no terminal. A click on a session opens a new window that attaches to it, with its own SSH login and agent approval, and the list has a "New session" row (Dan, 2026-12-16, option C; `ui.md` §7.1). The catalog v1 has no `Tree` unless the lists look ugly (`ui.md` §7, §7.1). (15) **The layout file.** moseygui watches `layout.jsonl` and applies a change at once. The built-in layout is a Go value. (16) **The theme.** A theme file, `theme.json`, in the W3C Design Tokens format with Material Design 3 colour names. Styling is local only, and a surface names only a `variant` (`ui.md` §7.2). (17) **A2UI's schemas** go into testdata with a `README` (source, commit, "Copyright Google LLC", Apache-2.0). (18) **Marks.** The OSC 666 container and far-remote marks are information and keep their colours; root stays the only security fact. On Linux, slice D adds a measured fact: a foreground process in another namespace sets the container colour (`ui.md` §14.5). | Dan's reframe: the terminal is one content type in the UI, and the protocol can serve a malleable desktop over remote links. PLAN §1 reason 4 applied to the whole UI: the client gets structured data from a fixed catalog, never code. Each part reuses what exists: SSP syncs any state, the versioning rule, galley's rules and frisket's listeners. Separate channels: in S14, progress and list surfaces cost key echo nothing with no rate limit and at 1 Mbit/s, and the UI waits only as long as the path takes. A cost shows only for a whole 16 KiB surface in one burst at 1 Mbit/s or less, for a list at 256 kbit/s, and for a hostile owner; the gate profiles keep those costs in view. The catalog is the full A2UI v1.0 basic catalog, with mosey's own components, so an owner can make any surface without a change to the catalog (B1 in `base-catalog-and-themes.md`). `Video` and `AudioPlayer` wait. |
| G21 | **Hand-up through ProxyJump (Dan, 2026-12-09).** (1) `mosey B`, typed in a session on A with an attached client, is the same as `mosey -J A B`. The client connects to B with A as the jump host. The window keeps a stack: B goes on top, and A comes back when B ends. The command on A waits and exits with B's status. Ctrl+Shift+N in a window on B opens the new window through the same chain. This changes the rule of 2026-12-02 (§3.6). The terminal client can do hand-up too. (2) mosey supports `-J` and the `ProxyJump` directive, faithful to OpenSSH. The client applies its own config for B, and A resolves the name with DNS only. A sends no hints. `ssh.md` drops its refusal of `ProxyJump` at build time. (3) A jump host is a mosey connection to A with no terminal (G20 item 2), bootstrapped over SSH as usual (D7). It carries two new D15 channel types: a stream to B's SSH port, with the semantics of `direct-tcpip`, and datagrams for SSP. A new small forwarding role on A may connect only to the destination of each request. It holds no keys. Hand-up uses the existing connection to A. (4) The client does the SSH to B with its own `known_hosts` and its local agent. SSP and its keys exist only between the client and B. A cannot read the session. An agent on B comes from B's own agent channel (D25), not through A. (5) **Consent** is a galley question. The local mosey client is an approver, as quoin-signer is, and asks through galley's services API. The question shows the measured chain and the destination. galley's answers apply, "always" included. The client is admitted in galley's settings in nix-config. No new approval rules. (6) The request goes on the session's socket (G20 item 5), so hand-up builds the socket first. Any origin can send it. The consent shows its chain. (7) **Fallback:** nesting, as today, when no client is attached, the consent is refused, or the client does not know B's host key. The command prints one line that says why. **Amended 2026-12-10 (Dan, `jump.md` §16):** (a) one jump host only; a hand-up from a session that is already behind a jump host nests, through one check. (b) Item 5 is replaced: mosey asks no question of its own. Hand-up happens only when the client's session to A forwards the agent, so A gets no power that `ssh -A` does not give it already. For the login to B, the client sends its agent a bind for A (forwarding), then one for B, as `ssh -A` does. The agent, such as quoin-signer, decides with its own rules. No galley dependency, no admission in nix-config, no grants in mosey. (c) Item 7 is changed: the fallback prints nothing, because hand-up is an optimisation. The reason goes to the debug log. | One SSP from the client to B, with prediction on the real session and no second emulator. The client measures B's hop itself, so the relay claims of G20 item 4 remain only for nesting. Fewer hosts hold the agent. It is the SSH model, so it gives the least surprise. Rejected on 2026-12-09: A dials B with A's own config. That needs an SSH client on A, and A then holds B's session key. Rejected: UDP from the client directly to B, as Mosh does. That fails in the usual case for a jump host, a B on a private network. |

## 3. moseygui v1

All the features in `docs/desktop.md` must work in moseygui, as they do in
GNOME Terminal today. That includes a new window in the same directory or
on the same host.

### 3.1 Title bar

- **Two lines,** as in GNOME Console. The top line is the title that the
  program sets. The second line is the directory, from OSC 7. In a
  container, the second line is `name · ~/path`, with the container name
  from the OSC 666 mark.
  **Changed by Dan on 2026-12-02:** the second line is always
  `host · ~/path`, so the user can always see where a window is. The
  host is the OSC 7 host when it names one other than `localhost`, so a
  chase container shows `chase-trusted`. Otherwise it is the container
  name, a nested client's host, the client's own remote host, or this
  machine's name. The far side writes the OSC 7 host, so it is a label
  only: the colour is the mark to trust.
  **Changed by Dan on 2026-12-28:** the order is now a surface frame's
  (`ui.md` §13, `frame.TerminalFacts`): the measured hops, then the
  claims. A nested client's remote mark ranks above the OSC 7 host.
  **Then, the same day:** the second line starts with the server's host,
  which the server measures and sends as HOST (`screen.md` §4.10). A
  client refuses a session without it. When the shell names another
  host, as above, it follows after `›`: `frisket › chase-trusted · ~/src`.
  So output can add a host, but never take the place of the server's.
  **Then, on 2026-12-04 (Dan):** a name from output cannot fake a hop,
  a separator or a tick. The shell's host keeps only letters, decimal
  digits, combining marks and `.` `-` `_` `:` (`titlebar.HopName`). All
  other runes go, so `trusted › prod` shows as `trustedprod`. A name
  with nothing left falls through to the next source. The server's host
  and the title keep their own rules.
  **Then, on 2026-12-06 (Dan):** the top line starts with the program
  status mark and app: `● App · Title` (Program status, below).
- **moseygui draws the bar itself** (client-side decorations). The Gio
  fork asks the compositor for this mode (G14).
- **The bar colour** follows the kgx patches and the
  terminal indicator design: one colour for what has the keyboard now, by
  this priority: root, then container, then remote, then local.
  - Root is red, container is blue, remote is purple, and local is
    Adwaita's dark grey.
  - Console makes each colour from an Adwaita accent colour. In dark mode,
    it sets the OKLCH lightness to 0.32 and the chroma to 32% of the
    accent's chroma. moseygui uses the same rule.
- **The facts** come from the screen state that the server sends:
  `Title`, `Cwd`, `Container`, `Root`, `FarRemote`, `FarRoot`, `Home`
  and `Host`. The client knows "remote" itself. `frame.TerminalFacts`
  orders them as a surface's frame (`ui.md` §13) [D: Dan, 2026-12-28].
- The window draws the bar since 2026-12-01, and the harness checks it:
  the two lines, the colour, the window buttons (minimise, maximise,
  close) and a drag to move. In a local session, the directory line
  writes the user's home as `~`. When the compositor draws the
  decorations itself, the window draws no bar. sway does that for a
  tiled window, so the harness makes the window float.
- Since 2026-12-01 the fork's Gio reads the `xdg_toplevel` states (G14
  (8)). The mode is what the compositor says, also when it refuses a
  request. xdg-shell has no minimised state: a minimised window counts
  as minimised until the user reaches it again. A double-click on the
  bar maximises or restores the window (G14 (9)). While the window is
  tiled, Gio gives no resize edges. moseygui draws no rounded corners
  or shadow, so it has nothing more to hide. The harness checks a drag
  after a minimise, the double-click, sway's refusal of a maximise, and
  the full screen and tiling that sway sets. sway does not maximise a
  floating window, so the restore button is not checked there.
- **The flaky tiling step (fixed 2026-12-01, 01199fa).** "The bar after
  the tiling" failed in some runs: the window kept server-side
  decorations after sway floated it again. The cause is in wlroots 0.20
  (sway 1.12). It sends a decoration mode only when the mode differs
  from the mode of the last configure that the window acked. WAYLAND_DEBUG
  on both ends showed this order: sway sent the tiling (server side,
  configure 387), then the floating (configure 389) with no mode, and
  only then got the ack of 387. The late ack came from Gio: it sent its
  acks only at the next dispatch, after the key log showed tiled=true.
  The Gio fork now sends them first (G14 (11)). A user who floats a
  window by hand is much slower than an ack, so only scripts hit this.
  A loop of the step failed 2 times in about 210 cycles before the fix,
  and 0 in 240 after. With both fixes, the full smoke test passed 15
  runs in a row, 10 of them beside 20 busy loops. A second flaky step, the cursor's
  pixels, read the cursor's rectangle too early; c624c2e reads it again
  on each try.
- Since 2026-12-01 (0995602, a324d2f) the directory line writes the far home as `~` (Dan,
  option A). The server measures `HOME` of the far keyboard's program
  and sends it as optional state, HOME (`0xE9`, `screen.md` §4.9,
  `server.md` §2.10). The bar uses it whatever host OSC 7 names, so a
  container or a remote host shows `~/path`. Its own home is only the
  fallback for a server that does not send HOME, and only in a local
  session. A subtitle too wide for the bar loses the start of the path,
  not its end: `frisket › trusted · …/mosey/cmd`. The harness checks
  `~` for an OSC 7 host that is not this machine, and a long path that
  keeps the name and its last part. Not tested: a flong container
  (tested by hand only with `unshare -U -r` and `bwrap`), and macOS,
  where the server sends no home yet.
- **Window buttons as in GNOME (Dan, 2026-12-01).** Done in 04a9ef0.
  No Wayland protocol gives their size, so they use libadwaita's
  header bar metrics: a circle of 24 dp in a square of 34 dp that takes
  the clicks, 3 dp between the squares, and 7 dp from the window's
  edge, centred on the bar's height. The window reads GNOME's
  `button-layout` from the XDG settings portal, and follows its
  changes. Without a portal it uses GNOME's default, `appmenu:close`:
  only a close button, on the right. On Windows the layout is
  `:minimize,maximize,close`, as on every Windows window, which has no
  setting for it (`desktop.WindowsButtons`). The driver's `buttons` command sets
  the layout for the harness (docs/spec/driver.md). The harness checks the default, and clicks each of
  the three buttons where the key log puts them.
- **Program status (OSC 7501), 2026-12-05.** Dan: "do moseygui". The
  aim is herdr's: "never hunt for the stuck one". The user can see from
  each window if its program works, waits for the user, or is done.
  The records come in the grid's `Status` (`screen.md` §4.11).
  - **One record.** The bar shows the record that `mosey -list` shows:
    `emu.Summary`, which is progstatus's rule. The most urgent state
    wins (blocked, error, done, working, idle).
  - **One line, as herdr (Dan, 2026-12-06).** The top line of the bar
    is `● App · Title`: the mark, the record's app and the title that
    the program sets. The mark sits just before the text, and the three
    are centred as one group. Dan: "join this back up like they do in
    herdr". This replaces the first layout, which put the mark and the
    app at the left end of the bar. A part that is not there goes with
    its ` · `. A title that is the app, but for case, shows once. A line
    too wide loses the end of the title, with "…". The app stays whole.
  - **The app stays** while the program has any record, in every
    state: working, blocked, done, error, idle, and a done or error
    that is seen. Dan: "I wasn't expecting the bit that says Claude
    Code to disappear". herdr also keeps the name while the program
    runs. Only the mark follows the rules below. When the program
    clears its last record, the line is the title alone.
  - **The mark** is drawn by mosey from the state, and never from
    text. idle shows nothing. working is a spinner. A
    working record with a progress shows a ring that fills from the
    top. blocked is a red circle with a white "!". error is a red
    circle with a white "×". done is a green dot.
  - **Seen.** done and error are events. Each done or error mark
    shows until the window has the focus. Then it counts as seen and
    goes, and the next record's mark shows (herdr: "finished while you were
    looking elsewhere"). A record that comes while the window has the
    focus is seen at once. The program's report must change for the
    mark to come again.
  - **The spinner** turns once each second in 12 steps [D]. The window
    asks Gio for a frame only at the next step, only while the spinner
    shows, and never while the window is minimised. Gio draws only on
    the compositor's frame callback, so a hidden window draws nothing.
  - **Trust stays apart.** 7501 is far-side input that any program can
    forge. The mark never changes the bar's colour or the hop chain. A
    red mark is a small circle. Root makes the whole bar red.
  - **Text.** The bar keeps only the app grammar (`[A-Za-z0-9_.+-]`)
    and cuts the app to 16 runes, as `-list` does. The bar checks the
    app again (`statusmark.IsApp`), so the app has no ` · ` and no
    look-alike of it. The title keeps the bar's title rule. The
    record's `title` and `msg` do not go into the bar or the window
    title. The title that the program sets may have a ` · `, so with no
    app it can look like `App · Title`. That is acceptable: the title
    was already far-side text on this line, and the app is far-side
    text too. Neither carries trust. The trust is in the colour and the
    hop chain, which do not change. The title cannot take the app's
    place: the app always leads. No glyph cleaning of the title is
    done; Dan has not seen Claude Code put a glyph in its title since
    the status works.
  - **The window title carries no status** (Dan, 2026-12-06). A tray
    indicator (a StatusNotifierItem, as galley has) is under
    discussion instead (`ui-discussion.md`). It is not built.
  - **The urgency hint** [D: Dan, 2026-12-27]. A mark that changes to
    blocked while the window does not have the focus asks the desktop
    for attention (GO10). On Wayland it is the fork's
    `system.ActionRequestAttention` (G14 (14)). The window asks for its
    own activation with an `xdg_activation_v1` token that has no input
    serial. So the compositor does not give it the focus, but marks it
    as one that wants attention: sway marks it urgent, and GNOME shows
    its own "is ready" message. On Windows the taskbar button flashes
    (`FlashWindowEx`), because Gio gives the HWND (§6.1). Gio does
    nothing with the action on macOS. The status can change on the
    session's goroutine, but Gio takes a window's actions only on the
    goroutine of its events. So the event loop makes the request. The
    harness checks that sway marks the window urgent, and that the
    mark goes when the window gets the focus.
  - **Code.** The rules are in `internal/gui/statusmark`, pure Go with
    tests and a fuzz target: the mark, seen, the app cut and the app
    that stays. The joined line and its cut are in
    `internal/gui/titlebar` (`Bar`, `FitTitle`), with a fuzz target of
    their own. The harness checks working, progress, blocked, done,
    the app after a seen done, idle with the app, and the title alone
    after a clear.

### 3.2 Scrollback

- moseygui keeps its own history. It adds each line from the screen
  state's `History` once, by number, as the terminal client prints it
  into the local terminal today (`screen.md` §2.5 and §8.7).
- The mouse wheel, the touchpad and Shift+Page Up and Page Down scroll.
  They scroll as in GNOME Console (see below).
- **Search:** Ctrl+Shift+F finds text in the history and on the screen.
- The window does the history, the scrolling and the search since
  2026-12-01, and the harness checks them. A bar on the bottom row shows
  the search text, and the match shows in orange. Enter goes to the
  next match up, Shift+Enter to the next match down, and Esc closes the
  bar. The search ignores case unless the text has a capital letter.
  A key or a paste for the program puts the view back at the bottom, as
  in GNOME Terminal. A selection can cover history rows.
- **Scrolling as in GNOME Console (Dan, 2026-12-02).** Dan found
  moseygui slow to scroll next to Console. Console is VTE in a GTK 4
  scrolled window that scrolls in pixels. Dan's decisions: the view can
  stop between rows; moseygui uses GTK's constants, cited as [M] of GTK
  4.25 (`internal/gui/scrollback/glide.go`); one wheel notch is one
  notch on GNOME too.
  Done on 2026-12-02:
  - The view can stop between rows. The rows then show lower, and the
    row above shows in the gap. Selection, links and the pointer find
    the row under the pointer with this offset.
  - A wheel notch moves the view (page height)^(2/3) pixels at once,
    with the page height in points (GTK's
    `get_wheel_detent_scroll_step`). On the harness's 1280x800 window
    that is 86 pixels (42 rows of 19 pixels), about 4.5 rows.
  - The touchpad moves the view 2.5 times the finger distance, scaled
    to the display (GTK's `MAGIC_SCROLL_FACTOR`).
  - When the fingers leave the touchpad, the view glides. The speed is
    the finger distance of the last 150 ms over its time. The glide
    slows by e^(−4t) and goes v/4 further. It ends below 0.1 pixels a
    second, or when less than half a pixel is left, on the nearest
    whole pixel to that limit. The half pixel is ours [D]: without it,
    a glide at 5000 pixels a second draws about 0.7 s of frames that
    change at most one pixel (Dan, 2026-12-02). A new flick in
    the same direction adds part of the old glide's speed: none below
    0.33 times it, all of it at 1 times, and at most 6 times it.
  - A glide stops at the top of the history and at the screen. It also
    stops on a new scroll, a key, a button press, a move of the pointer
    (as in GTK), a search step, Shift+Page Up or Down, and the
    alternate screen. Dan confirmed the stop on a move, 2026-12-02.
  - New output no longer moves a view that is up in the history: it
    stays on the same rows, as in Console (VTE's scroll-on-output is
    off). A view at the bottom stays at the bottom. Dan, 2026-12-02:
    "when I scroll up I want it to sit there until I scroll down". A
    program that redraws all the time (Claude Code's clock) must not
    pull the view back.
  - On the alternate screen and for a program with mouse reports there
    is no glide and no part row. One notch is one step: three keys, or
    one wheel button. A touchpad gives one step for each row of finger
    distance (three rows for the keys).
  - Gio's own fling no longer scrolls the window: the window ignores
    its kinetic events. The window uses the Gio fork's scroll source,
    notch count and scroll stop (G14 (12)).
  - Before this change, one notch on GNOME was 2 rows and not 3, and a
    program with mouse reports got one button for each 1.5 notches.
    mutter sends an axis value of 10 a notch to a client of `wl_seat`
    version 5, and sway sends 15. moseygui now counts the notches.
  - The harness checks a notch with sway's value 15 and with GNOME's
    10, in the history and for a program with mouse reports. vpointer's
    `swipe DY MS` sends finger events with their own times, then the
    stop. The harness checks the glide's speed (5000 pixels a second),
    where it ends (1750 pixels up), and that it took more than one
    frame.
  - Cost of a glide frame, with software rendering (llvmpipe) in the
    harness: 3.6 ms on average at 1280x800 (170 frames in 2.7 s, before the half-pixel end), of
    which moseygui's own layout is 0.5 ms. At
    3840x2160 it is 75 ms (13 frames a second); moseygui's own layout is
    3.2 ms of that, and Gio's drawing on llvmpipe the rest. Each frame
    draws everything, so normal output costs the same. A GPU draws much
    faster.
- **Decided by Dan on 2026-12-01** (step 7d): the search wraps round at
  each end, shows "wrapped" for a short time, and shows the position,
  for example "3 of 17".
  Done on 2026-12-01: Enter at the oldest match goes to the newest, and
  Shift+Enter at the newest goes to the oldest. The bar shows
  "(wrapped)" for 2 seconds, or until the next key. The position counts
  from the newest match, so Enter counts up. A count reads each row
  once: about 0.6 ms for 1000 rows, and 6 ms at the history's cap of
  10000 rows (BenchmarkCount). The harness checks the wrap and the count
  in both directions.
- **Alternate screen (Dan, 2026-12-01, step 7d):** while the program is
  on the alternate screen and does not ask for mouse reports, one wheel
  notch sends three Up or Down keys in the program's cursor-key mode, as
  GNOME Console, kitty and xterm's mode 1007 do. If the program turns
  1007 off, the wheel does nothing.
  Done on 2026-12-01 (`mouse.AltScroll` and `mouse.AltScrollBytes`):
  the keys are CSI A and B, or SS3 A and B while DECCKM is set. The
  harness checks it with `less`: one notch moves the file by three
  lines.
  Mode 1007 done on 2026-12-27 (Dan, 2026-12-27): `Modes.AltScrollOff`
  carries it, in an optional byte of MODES (`screen.md` §5.6). 1007 is
  set until a program resets it, as in GNOME Console and kitty. The
  harness resets it with `printf '\e[?1007l'`, then checks that a notch
  in `less` sends no key. The terminal client mirrors 1007 to the
  local terminal (`screen.md` §8.5).
- **A fresh terminal client prints the whole window** (up to
  `HistoryLines`, 1000), not one screenful (Dan, 2026-12-01, 3103319).
  moseygui takes the whole window too.

### 3.3 Selection and paste

- Drag selects text. A double-click selects a word. A triple-click
  selects a line.
- **A copy keeps a soft-wrapped line whole** [D: Dan, 2026-12-29], as
  VTE, Konsole, Windows Terminal and iTerm2 do. The emulator's fact
  (`screen.Wrap`, `screen.md` §2.1) tells which rows end in a soft wrap.
  - A copy puts no line feed at a soft wrap. A hard end gives a line
    feed.
  - A soft-wrapped row keeps its trailing spaces: the program wrote
    them. A hard end loses its trailing blanks.
  - A padded row loses its last cell, the padding that a wide character
    left [D: Claude, as VTE and the screen reader's text].
  - A double-click word and a triple-click line continue across a soft
    wrap, from the history into the screen too.
  - A line does not continue into a marker row (lines not held)
    [D: Claude].
- Ctrl+Shift+C copies. Ctrl+Shift+V pastes. A paste uses bracketed paste
  when the program asks for it.
- **A paste never ends bracketed paste early.** moseygui removes
  `ESC[201~` from the pasted text. Otherwise the rest of the text runs as
  typed keys.
- **Primary selection.** A selection also goes to the Wayland primary
  selection. A middle-click pastes it. The clipboard does not change. This
  needs the Gio fork (G14).
- The window does the selection, Ctrl+Shift+C and the primary selection
  since 2026-12-01, and the harness checks them. A middle-click paste
  goes through the paste filter. Ctrl+Shift+V pastes since 2026-12-01,
  also in bracketed paste, and the harness checks it. A held
  Ctrl+Shift+V pastes once.
- The harness reads and sets the clipboard and the primary selection
  with `wl-copy` and `wl-paste` (wl-clipboard, a test tool only) since
  2026-12-01 (step 7d). It checks that Ctrl+Shift+C puts exactly the
  selected text in the clipboard, that a selection fills the primary
  selection and does not change the clipboard, and that Ctrl+Shift+V
  pastes text that another program copied.
- **Right-click menu:** Copy, Paste, and Open link when the pointer is on
  a link. Since 2026-12-02 (Dan) each item shows its shortcut at the
  right, and the menu has a margin, taller rows and rounded corners. The window draws it since 2026-12-01 (internal/gui/menu), and
  the harness checks it. Escape closes it. While the program has the
  mouse, a right-click goes to the program, and Shift+right-click opens
  the menu (§3.4).

### 3.4 Mouse

- Mouse reporting is off by default. In a plain shell, the mouse selects
  text.
- It is on only while the program asks for it. The screen state's
  `Modes.Mouse` and `Modes.MouseEncoding` say which events and which
  format. When the program exits, it goes off again.
- Shift+click and Shift+drag always select text, also while a program
  gets the mouse.
- The window sends mouse reports since 2026-12-01, and the harness
  checks them: the seat gets a virtual pointer (`scripts/vpointer`). A
  mouse event that stays in the window goes to a hook. The selection
  (§3.3) and the scrollback (§3.2) use them since 2026-12-01.
- The compositor draws the mouse pointer in the desktop's theme and size
  (G14 (10)), since 2026-12-01.

### 3.5 Keys

- moseygui sends xterm key sequences by default. This includes F1–F12,
  Insert, and the modifier codes (for example `ESC[1;5D` for Ctrl+Left).
  The S8 spike had none of these.
- **Kitty keyboard protocol:** while the program asks for it
  (`Modes.KittyKeyboard`), moseygui sends kitty key codes. Then Claude
  Code and other programs get Shift+Enter and Ctrl+Enter.
  The window sends kitty codes since 2026-12-01. The server passes a
  program's flags since then too (G17), and the harness checks the whole
  path: the shell pushes the flags, and the window sends the codes.
  Since 2026-12-01 the fork's Gio gives Caps Lock and Num Lock, the
  key's unshifted character in the user's layout, and a keypad flag
  (G14 (6), (7)). The window sends them, and drops its US table where
  Gio gives the character. A keypad key sends kitty's keypad code. The
  harness checks Ctrl+a with Caps Lock and the keypad 1. Its virtual
  keyboard makes its own keymap, so only the fork's test checks a UK
  layout.
- IME and compose keys work, through Wayland text-input-v3. Gio sends IME
  text only to a widget that opens the text input and answers Gio's
  snippet and selection requests (S8 §5).
- The window queues keys and never drops one (G16).

### 3.6 Other v1 features

- **Links:** Ctrl+click opens an http or https URL (G15). OSC 8
  hyperlinks also work. The URL shows when the pointer is on the link. The
  window does this since 2026-12-01, and the harness checks it. It runs
  xdg-open (open on macOS) with the URL as its one argument, with no
  shell. On Windows it calls `ShellExecuteW` with the URL as the file
  and no parameters (`links.Open`). There a URL with `"` is refused:
  the shell puts the URL in the browser's command line, often in
  quotes (`links.ShellOpenable`). While the program has the mouse, Ctrl+Shift+click opens a link.
- **New window (Dan, 2026-12-02):** Ctrl+Shift+N opens a new moseygui
  where the shell is, as GNOME Console with mosey's patch does. For a
  shell on this machine, the new window starts in its directory. For a
  shell on another host, the new window gets the OSC 7 URI in
  `MOSEY_FROM` and runs as the leader of its own session, so mosey
  connects to that host (`bootstrap.md` §9.2.4). With no OSC 7 host, it
  uses the same host as the bar (`internal/gui/newwindow`). When the
  OSC 7 host is the server's own name, the new window uses the name the
  user typed instead, because the server's name may not resolve here.
  A held key
  opens one window. The harness checks a new window on this machine.
  **Changed by G21 (2026-12-09):** in a window whose top session is
  through a jump host (a hand-up, or `-J`), the new window opens through
  the same chain. It runs `-J USER@HOST:PORT -new [-dir DIR] --
  [OPTIONS] B`, with A's host as typed and A's resolved user and port,
  B's own ssh options, no `MOSEY_FROM`, and makes its own jump connection to A
  (`docs/spec/jump.md` §14.4). Other windows keep the rule above. The
  harness checks a new window on B through A, with A on a port that is
  not 22.
- **Hand-up (G21):** `mosey B` typed in a session on A opens B in the
  same window, on top of A, through the client's connection to A. When
  B ends, A comes back. The window keeps a stack of sessions: each
  keeps its own grid, scrollback, search and title, and only the top
  gets keys and the frame. The bar shows the measured chain `A › B`.
  The question goes to galley first. Spec: `docs/spec/jump.md`.
- **Font zoom:** Ctrl+plus, Ctrl+minus and Ctrl+0. The font stays
  JetBrains Mono. Done on 2026-12-01: Ctrl+= also zooms in, and the
  keypad keys work. The steps go from half size to three times
  (`theme.Zoom`). The window keeps its size, so the columns and rows
  change and the session gets the new size. The title bar does not
  zoom. The harness checks the new size with `stty size`.
- **Cursor blink (Dan, 2026-12-01):** while the window has the keyboard
  focus, the cursor blinks as in GNOME Console. Done in 04a9ef0
  (`internal/gui/blink`). The window reads GNOME's `cursor-blink`,
  `cursor-blink-time` and `cursor-blink-timeout` from the settings
  portal (defaults: true, 1200 ms, 10 s). On Windows it reads
  `CursorBlinkRate` and `CaretTimeout` from `HKCU\Control Panel\Desktop`,
  and follows their changes with `RegNotifyChangeKeyValue`. The rate is
  half of a cycle, and -1 is no blink (`desktop.FromWindows`). A key, a paste, new output or
  the focus starts the cycle again with the cursor on. After the
  timeout the cursor stays on, and the window draws no more frames for
  it. A steady DECSCUSR shape does not blink. The harness checks the
  blink, a steady underline, a steady bar, a steady block, and the
  blink again after DECSCUSR 1.
- **Cursor shapes (Dan, 2026-12-01):** done in eb02ef9 and 44e9819.
  The server's emulator now reports the DECSCUSR number the program
  sent (eb02ef9). tuios alone reads 0 as 1, and 2 as its own start
  state, so a steady block blinked. The window draws an underline
  (3, 4) on the cell's bottom and a bar (5, 6) at its left edge, opaque,
  as thick as GNOME Console's: 0.04 of the cell's height, at least one
  logical pixel (`internal/gui/cursor`). We measured Console 50 in the
  harness: 1 px at scale 1 (a 9x20 cell), 2 px at scale 2. A block
  stays translucent. Without the focus, every shape looks as with it.
  The harness checks the rectangles in the key log and their pixels,
  and saves `moseygui-cursor-{underline,bar,block}.png`.
- **File drop:** drag a file onto the window to paste its path. The path
  is quoted for the shell. This needs the Gio fork (G14). The window
  takes a drop since 2026-12-01: a `file://` URI gives its path, and
  another URI stays as it is. Since 2026-12-01 (step 7d) the harness
  checks it with a drag source of its own (`scripts/dragsrc`, pure Go,
  as `vpointer`). It drops two paths, one with a space and a single
  quote. The window pastes them quoted, nothing runs, and the shell
  then reads the paths back as they are.
- **What a program asks of the terminal (Dan, 2026-12-13).** The
  server's emulator offers programs the full feature set, and each
  client draws what it can. moseygui is a full client, so it handles
  all that the emulator offers:
  - Double and curly underlines, the underline colour (SGR 58) and
    strikethrough (`internal/gui/decor`, `theme.Cell`). Blink (SGR 5)
    is not drawn yet.
  - Focus reports: with mode 1004 set, the window sends CSI I and
    CSI O when it gains and loses the focus (`keys.Focus`).
  - OSC 52 clipboard writes go to the system clipboard, by the
    terminal client's rules (`internal/gui/clipwrite`, D27). Reads
    stay refused.
  - A bell flashes the title bar for 150 ms, at most once in 500 ms
    (`internal/gui/bell`). There is no sound and no desktop
    notification. A window with the compositor's decorations, or in a
    full screen, has no bar and shows no flash.
  The harness checks the focus reports, the clipboard write and the
  bell's key log line, and saves `moseygui-styles.png`.
- **Desktop entry:** a `.desktop` file and an icon. The search provider
  can open moseygui after the switch (G10). Done on 2026-12-01:
  `cmd/moseygui/moseygui.desktop` ("Mosey Terminal" since 2026-12-02) runs
  `moseygui -new -close-if-idle` with mosey's icon. The build sets the
  Wayland app ID to `moseygui`, so GNOME matches the window to the file.
  The Nix package installs both, and `programs.mosey.gui.enable` puts the
  package on a NixOS machine.
- **The driver, 2026-12-23** [D: Dan, 2026-12-20]. Dan: "instead of
  thinking about this as a test feature … think about this as a driver
  feature … I could actually imagine using it with an agent to drive
  this interface". `MOSEYGUI_DRIVER=1` opens a Unix socket of the user's
  uid. A program reads the view tree, the terminal's rows, the event
  log and a screenshot, and types, presses keys, presses components,
  clicks and scrolls. `moseygui -driver` is its shell client. It is in
  the release binary and off by default. When it is on, any process of
  the user's uid has the user's authority in moseygui
  (`threat-model.md` §4.18). The spec is `docs/spec/driver.md`. The
  harness reads each window through it in place of the earlier test
  variables, and keeps `wtype`, `wl-copy` and `HARNESS_POINTER` for
  Wayland's own focus, clipboard and pointer.

### 3.7 Deferred

| Feature | When |
|---|---|
| ssh_config tags on mosey's own SSH: `Tag`, a `-P` option and `Match tagged` (OpenSSH 9.4). A tag picks a set of options by name, so a config needs fewer Host blocks (Dan, 2026-12-02: "sounds useful … but not right now"). Until then `Match tagged` is refused where its block may apply (`ssh.md` §10 question 7). | later |
| A startup screen: add a machine (which records its host key, the deliberate way to trust a new host), and list the sessions on this machine and on the machines already added (Dan, 2026-12-02). mosey's own SSH stays strict on unknown hosts until then (`ssh.md` §10 question 4). **Partly done by G20 (2026-12-11):** the hosts list and the sessions lists of `ui.md` §7.1 list the machines and their sessions. "Add a machine" is still later: it needs text input and the host-key flow. | later |
| One SSH login for each host (Dan, 2026-12-16). The sessions list keeps its SSH login open, as OpenSSH `ControlMaster` does. An attach from the list runs a second launcher exec on that login. The agent is forwarded on the shared login, as `ssh -A` does. A roam needs a new login. Until then each window from the list makes its own login (`ui.md` §7.1, option C). | later |
| The "slick" sessions list: the list becomes data in the mosey protocol, and the whole UI is local. Its wire form is open. Stage one sends the list as a remote surface instead (`ui.md` §7.1). Dan, 2026-12-11: a local look needs a data connection behind the scenes; a remote surface exercises the remote UI. | later |
| Telemetry for real profiles (Dan, 2026-12-12). An opt-in setting makes mosey push InfluxDB line protocol over HTTP, with the standard library only, to a VictoriaMetrics on the same laptop. VictoriaMetrics keeps a few days, so there is no data to manage. Do not write a local log file instead. It is a debug log, so it may hold full timing and mosey's inside facts: SSP's RTT, retransmits, `mayMint` holds and key-echo times. If VictoriaMetrics is down, a small bounded buffer drops the oldest lines; telemetry never slows the session. Inside WireGuard, RTT, loss, outages and capacity are right; roams and Wi-Fi or cell events show only as their effects. Capacity needs a probe: the UI channel's fragment bursts can serve as packet pairs, with the tunnel's overhead added. A tool in the repo turns a trip into a netsim trace or profile. It gives the UI pacer (G20 (12)) its data. Open: how moseygui turns it on (`internal/userenv`), and whether the server reports too. | after the UI channel |
| A window placement contract (Dan, 2026-12-13). In separate mode the layout file describes where each window goes, and a backend asks the window manager to place it. No Wayland protocol lets an application ask for a layout, so each backend uses one compositor's own IPC: sway and i3 (`mark`, `move container to mark`, `split`, `resize`), niri (`ConsumeOrExpelWindow*`, `SetWindowWidth`) and Hyprland (`movewindow`, groups). Each finds its own new window by id from the compositor's window events. The contract is small: open a window with a tag, place it next to another window (right, below or as a tab), set its size as a fraction, focus it, and report what the backend can do. Each operation is best effort. Combined mode is the in-window backend. With no backend (PaperWM, GNOME), mosey opens plain windows, and the user places them with rules that match each window's `app_id` (`mosey.<group>`, step 23 (h)). river's `river-window-management-v1` allows one window manager client only, so for river mosey would have to be the window manager: a separate project. **Scope (Dan, 2026-12-13):** the work is the extension point, not the backends. Build the contract, and prove it with the two backends that need no compositor: in-window (combined mode) and plain windows. Build no IPC backend and add no dependency for one until Dan asks. The IPC list above shows only that the contract can carry them. | later |
| galley's questions as approval surfaces: stage two of G20 (`galley-surfaces.md`), with one agent that has access to both mosey and galley. | after stage one of G20 |
| A glide stops when the fingers rest on the touchpad, as in GTK's hold gesture (Dan, 2026-12-02). It needs the pointer-gestures protocol's hold events in the Gio fork. Until then a glide stops on a new scroll, a key, a press or a move of the pointer (§3.2). | later |
| A `linux/arm` (32-bit ARM) server, for example on an OpenWrt router. Dan's gateway is the test device: OpenWrt 25.12.6, kernel 6.12, ARMv7 (GOARM=7), 494 MB, seccomp but no Landlock (measured 2026-12-02). `mosey` already builds for `linux/arm`. The work: an amendment to D10, a seccomp policy for arm (`gensysnum.go`, the audit architecture, the 32-bit syscall names such as `mmap2` and `fcntl64`), lengths from the wire bounded for a 32-bit `int`, and a test on the device, because CI has no 32-bit ARM runner. Without Landlock the server continues with seccomp alone (`server.md` §6.1). Dan, 2026-12-03: small use for him (a hop when the desktop and the server do not respond), but other people may value it. | when a user asks |
| AT-SPI accessibility: moseygui gives screen readers its windows over D-Bus, with godbus, from the driver's tree (`driver.md` §5) [D: Dan, 2026-12-27, option a]. **Done (2026-12-27):** the windows, surfaces, frames, title bar and components, with actions, focus and events (`accessibility.md`). **Done (2026-12-28):** the terminal's text, as VTE gives it, with its text and caret events (`accessibility.md` §4.1). Still to do: text selections and attributes, a field's caret, and macOS and Windows. | the rest later |
| Font and colour choice, and a configuration file | later |
| Link schemes other than http and https | later, as other terminals allow them (G15) |
| Images (sixel, kitty graphics) | later |
| Colour changes from programs reach the clients (Dan, 2026-12-13, the sweep of emulator limits). The emulator stores a program's OSC 10, 11 and 12 (foreground, background and cursor colour) and OSC 4 for palette slots 16 to 255, but the grid has no field for them, so no client draws them. Add the fields to the grid and to the wire as optional fields (`versioning.md`), and let each client draw them or map them down. | later |
| OSC 133 prompt marks reach the clients (Dan, 2026-12-13, the same sweep). The emulator uses the marks only to clear status records, then drops them, so prompt jumps in kitty, Ghostty or WezTerm cannot work in a session. Carry the marks in the grid; the terminal client sends them to a local terminal that takes them, and moseygui can jump between prompts. | later |
| Pixel mouse positions, mode 1016 (Dan, 2026-12-13, the same sweep). The emulator reports the mode as not recognised, because `screen.MouseEncoding` has no pixel form. moseygui has the pixel positions; the terminal client maps them down to cells when its local terminal lacks 1016. | later |
| On Linux, `mosey` hands over to `moseygui` when the desktop starts it. It needs a strict rule: never in server mode, never with a command or a listing flag, and only in a graphical session (`WAYLAND_DISPLAY` set) with no tty on stdin, stdout or stderr. | after v1 (Dan: "maybe this isn't for V one") |
| `mosey` downloads `moseygui` when it is missing | after O16 (release signature check) |

### 3.8 Code shape and tests

- **Logic goes into pure-Go packages** under `internal/gui/`, with no Gio
  and no cgo. These packages are the key encoder (xterm and kitty), the
  mouse encoder, selection, scrollback and search, the paste filter, link
  detection, the right-click menu, and the title-bar colours. The root
  module's normal tests and fuzz targets cover them.
- **`cmd/moseygui` is only the Gio window.** It connects the window's
  events to those packages.
- **Attacker input gets fuzz targets.** The remote program controls OSC 8
  URLs, the title, the names in the bar's hop chain, the program
  status records (OSC 7501), and the text that a selection copies.
- **The headless harness** (S8's `headless.sh`: headless sway, `wtype`,
  `grim`) moves into the repository. It checks the real window in CI and
  for agents. First fix its lost keys (S8 §5.1, GO6).

## 4. Android (spike S9)

The phone: OnePlus CPH2645, Android 16 (API 36), arm64. It has StrongBox
(version 300), a hardware keystore, and key attestation. Gboard is the
keyboard. ADB works over wireless debugging.

S9 must answer these questions:

1. **The build.** Gio on Android, with the mosey client in the app's
   process. Build with the NDK, and with zig if possible.
2. **Hardware keys.** An ECDSA P-256 key in StrongBox, called through
   JNI, acts as the SSH key and the agent. The TPM keys on the PCs are
   also P-256 (`quoin/internal/tpmkey`), so the hosts accept the type.
   It replaces the phone's Ed25519 key from Termux.
3. **The hardware keyboard.** Ctrl, Alt, Esc and the arrow keys must
   reach the program as plain keys.
4. **The soft keyboard, with swipe.** Termux turns off Gboard's text
   features to get plain keys, so swipe, suggestions and voice input do
   not work. moseygui gets two input modes:
   - **Text mode,** the default with the soft keyboard. moseygui keeps a
     copy of what it sent since the last Enter. Gboard edits that copy
     with swipe, autocorrect and voice input. moseygui turns each edit
     into backspaces and new text. moseygui resets the copy when the
     program moves the cursor itself, for example on Tab or history.
   - **Key mode,** for vim, htop and other full-screen programs. This
     is plain keys, as in Termux. A button switches the mode. moseygui
     can also switch when a program uses the alternate screen.
   - **Fallback: a compose bar.** A normal text field above the keyboard
     sends a full prompt at once. It always works.
5. **Background networking.** UDP when the app is in the background,
   with Doze, and when the phone changes networks.

## 5. SSH in Go (spike S10)

Android has no system `ssh`, so the client needs its own SSH. The other
platforms get it too ("batteries included").

- **Scope.** Only the `ssh_config` directives in Dan's nix-config:
  `Host` (several patterns, and `!`), `HostName` (with `%h`), `User`,
  `IdentityFile`, `IdentitiesOnly`, `ForwardAgent`, `ConnectTimeout`,
  `StrictHostKeyChecking`, `UserKnownHostsFile`, the system known hosts,
  `Include`, and `ProxyCommand` (with `%h` and `%p`).
- **Parser: our own, about 300 lines.** `kevinburke/ssh_config` has no
  `%h` expansion and no released `Match`, and we need few of its
  features. The config is the user's own file, so it is not attacker
  input. It gets a fuzz target anyway.
- **Host keys: `golang.org/x/crypto/ssh/knownhosts`.** It handles hashed
  hosts, `[host]:port`, `@cert-authority`, `@revoked` and several keys
  for each host. `known_hosts` and the host key are attacker input.
  - Set `HostKeyAlgorithms` from the key types in `known_hosts` before
    the connection. Otherwise a server that offers another key type fails
    as a mismatch.
  - An unknown host is a hard failure, with no prompt.
- **Agent forwarding: `golang.org/x/crypto/ssh/agent`.**
  `RequestAgentForwarding` and `ForwardToRemote` give the same behaviour
  as `ssh -A`.
- **The seam.** All the code that S10 replaces is in
  `internal/bootstrap/ssh.go`: `SSH.Resolve` (`ssh -G`) and
  `SSH.Command` (`exec` of `ssh`). S10 gives a Go resolver that fills the
  same `Config`, and a runner with the shape of `*exec.Cmd`.
  `internal/agent/pin.go` already uses `knownhosts`, so the host-key check
  can share it.
- **ProxyCommand.** On a desktop, run it with `sh -c` and use its stdin
  and stdout as the connection. Android has no shell. The wake-on-LAN
  host uses ProxyCommand, so it needs another way on Android: for example
  a magic packet over UDP, a wait, then a direct connection.
- **Behaviour.** The same as `ssh -A` today: agent forwarding, pinned
  host keys, and no prompt to accept a new key.

**Status on 2026-12-02.** The design is `docs/spec/ssh.md`. These facts
changed from the text above:

- **Scope.** More directives: `Port`, `GlobalKnownHostsFile` (NixOS
  names the system known hosts with it), `Match`, `IdentityAgent` and
  `HostKeyAlias`. `BatchMode` is ignored. A directive or a `Match`
  criterion that the Go path cannot honour stops only the connections
  that its block applies to, or may apply to (Dan, 2026-12-02;
  `ssh.md` §3.7). `ssh.md` §3.8 lists each directive of the nix-config
  and what the Go path does with it.
- **Host keys.** `knownhosts` accepts a `@cert-authority` key that a
  server shows as a plain host key. `agent.KnownHosts`, which `Pin` and
  the Go path share, refuses it. A fuzz test found this.
- **Agent forwarding on the Go path reads the bind from the key
  exchange.** x/crypto does not expose the server's signature over the
  exchange hash. Dan chose `ssh.md` §6.3 option (a) on 2026-12-02. A
  read-only tap reads the signature from the first key exchange, which
  is not encrypted. The signature counts only if the host key that
  known_hosts accepted verifies it over the session identifier. Then the
  Go path forwards the agent as `ssh -A` does (D25 as amended).
- **The seam is built.** `bootstrap.SSH.Transport` is the Go path.
  *Changed 2026-12-03 (Dan): "Lets drop the real ssh" (PLAN D6,
  amended).* The Go path is the only SSH on every platform. The system
  ssh path, `app.Options.OwnSSH`, `MOSEY_SSH`, the `-ssh` flag and the
  NixOS option `programs.mosey.ownSSH` are removed.
- **ProxyCommand** runs on Unix desktops. On Android and Windows it
  returns `ErrUnsupported`. The Android way is not built.
- **`ConnectTimeout`** bounds the key exchange also with a
  `ProxyCommand`, as in OpenSSH 10.6p2 (measured).

## 6. Windows

### 6.1 The client: no spike

The client comes in two stages (G13):

1. **The terminal client first,** as on Linux. A Windows Terminal profile
   runs `mosey.exe -new` or `mosey.exe HOST`, as GNOME Terminal runs
   `mosey -new -close-if-idle` today. This gives tabs, scrollback and the
   title at once, and proves the client on Windows in another terminal.
2. **Then moseygui,** for the same window on every platform: the bar
   colours from the marks, the two-line title and the other §3 features
   that Windows Terminal cannot show.

- **Terminal client.** Use a recent `golang.org/x/term`, which turns on
  VT input (Go issue 68830). Turn on VT output with
  `golang.org/x/sys/windows`. Set the code page to UTF-8.
- **Resize** is the main design point. Windows has no SIGWINCH. Resize
  events come only through `ReadConsoleInput`, mixed with the keys. The
  client must read console records, or poll the size.
  Decided: the client reads console records, with no poll
  [D: Dan, 2026-12-24]. `internal/winconsole` decodes the records. In
  `internal/terminal`, a pump runs while the terminal is raw. It reads
  records only when the stage has room, so flow control holds
  (`ssp.md` §10.1). A size record signals `Resized` only if the size
  changed. Raw does not call `term.MakeRaw`, because it turns window
  input off.
- **Colour probe.** It needs no Windows case. Windows Terminal answers
  every query in order, with DA1 last. A bare ConPTY answers only DA1,
  so the probe ends at once [M: Windows 11 build 26300, Windows
  Terminal 1.25.3521, 2026-12-24].
- **Prompts.** The passphrase prompt reads CONIN$ as key records and
  edits the line itself. A stop event ends its wait when the context
  ends.
- **Signals.** Windows has no SIGHUP. Go gives a closed console window
  as SIGTERM, and Ctrl-Break as `os.Interrupt`. Both end the client and
  detach the session, as SIGHUP does on Unix. The client ends in less
  than 0.25 s and puts back the console modes and code pages [M:
  Windows Terminal 1.25, 2026-12-24].
- **Ctrl+Space.** Windows Terminal sends it, and Ctrl+2, as NUL. The
  console makes a key record with no character from it: the key that
  `VkKeyScanW(0)` gives, with Ctrl. On a UK layout that is VK_OEM_3
  with Ctrl+Shift, not VK_SPACE. So the decoder takes NUL from Ctrl+Space
  and from that key [M: SendInput, Windows Terminal 1.25, 2026-12-24].
- **Live checks** [M: Windows 11 build 26300, Windows Terminal 1.25,
  keys and paste sent with SendInput, 2026-12-24]:
  - A paste of 28000 bytes (more than the 16 KiB stage) arrives
    whole and in order. Windows Terminal asks first if a paste is
    larger than 5 KiB.
  - A remote program that turns on mouse reports (`?1000;1006h`) gets
    SGR reports for a click.
  - Windows Terminal shows an OSC 8 link with a dotted underline.
  - The passphrase prompt of an encrypted key shows on the console,
    does not echo, and the session connects.
- **SSH.** Use Go SSH (S10), not `ssh.exe`. The Windows OpenSSH client is
  an optional feature, and its agent service is off by default.
- **CI.** `mise run lint` vets for `GOOS=windows`, so a Unix-only call
  fails in the check. The `windows` job runs the client's tests on a
  `windows-latest` runner (`scripts/test-windows.sh`). The release
  needs it.
- **The GUI.** Gio is pure Go on Windows, so the GUI has none of the
  console problems. On Windows, moseygui may be the easier client.
- **moseygui on Windows (stage 2).** State on 2026-12-24:
  - It builds with `CGO_ENABLED=0` for windows/amd64 and
    windows/arm64 [D: Claude, 2026-12-24]. Gio calls `user32.dll` and
    `d3d11.dll` from Go, so it needs no C. Thus the Windows moseygui
    is static, as D1 wants, and needs no zig. G2's cgo applies only to
    Linux and macOS.
  - It is the Windows client in a window. It links no server role, as
    the Windows mosey does (`TestTheWindowsMoseyguiLinksNoServerRole`).
    `moseygui -list` shows the hosts list. Each other command names a
    HOST, except the hosts list.
  - `mise run lint` vets and builds it (`scripts/vet-windows.sh`). The
    `windows` CI job runs the tests of each package that it links.
  - It is a GUI-subsystem program (`-H windowsgui`), so it never shows
    a console (G1 as amended 2026-12-24). G9's console signal is not
    needed. If stdout or stderr is not a pipe or a file, moseygui
    attaches the parent's console. Thus `-version`, `-h` and an error
    before the window opens reach the shell. It frees the console when
    its first window opens. Else it ends when the user closes that
    console.
  - With no HOST, it shows the hosts list, as `-list` does [D: Dan,
    2026-12-24]. On Linux and macOS a bare moseygui still opens a
    session on this machine.
  - The driver is a named pipe on Windows, for the user's SID only
    (`driver.md` §3). `moseygui -driver` from an SSH session drives a
    moseygui on the desktop [M: Windows 11 build 26300, 2026-12-24].
    The `windows` CI job runs the driver's tests, but starts no
    moseygui: `gui-smoke.sh` needs sway, and the Windows client has
    no local session to drive.
  - Links open through `ShellExecuteW` (§3.6). The layout and theme
    files are watched with `ReadDirectoryChangesW` (`ui.md` §11).
  - Desktop settings: the window buttons are Windows's
    (`:minimize,maximize,close`), and the cursor blink follows
    `CursorBlinkRate` and `CaretTimeout` in the registry (§3.6). The
    settings model has no dark mode and no font on any platform. The
    window is always dark, and the font is built in (G6). Thus
    nothing reads `AppsUseLightTheme`.
  - A program that waits for the user (a blocked mark, §3.1) in a
    window without the focus flashes its taskbar button
    (`FlashWindowEx`) [D: Claude, 2026-12-24]. Gio gives the HWND, so
    this needs no fork patch (GO10).
  - Each release has `moseygui-<V>-windows-amd64.exe` and
    `moseygui-<V>-windows-arm64.exe` (D10 as amended 2026-12-24).
    `scripts/build.sh` builds them, and `release-assets.sh` checks that
    each is a GUI program.
- **Console or window (G9).** Replaced by G1 as amended 2026-12-24:
  `mosey.exe` is the console program, and `moseygui.exe` is a separate
  GUI program, so neither has to choose.

### 6.2 The server: spike S12, last

- ConPTY works without cgo, through `kernel32.dll`. Tailscale has a Go
  package for it. `os/exec` cannot attach a ConPTY (Go issue 62708).
- Open questions:
  - How the server outlives the SSH session. Windows OpenSSH puts the
    session in a job object.
  - The sandbox: AppContainer, a restricted token, or low integrity.
  - The firewall prompt when the server opens a UDP port.
  - How ConPTY differs from a real pty.
- No roaming terminal has a native Windows server. Mosh has no native
  Windows build, and Eternal Terminal works only under WSL.

## 7. Order of work

Each step says who does it:

- **Main:** the main session, with Dan.
- **Agent:** one sub-agent, reviewed by the main session.
- **Workflow:** several agents in a fixed sequence of implement, test,
  fuzz and adversarial review. At most two heavy agents run at a time.

| # | Step | Who | Why that way |
|---|---|---|---|
| 1 | S8 FINDINGS.md, and commit the spike. Done 2026-11-30. | Main | — |
| 2 | **GO2 CI step:** the macOS sandbox and server tests with `CGO_ENABLED=1`, and a test file that links AppKit, QuartzCore and Metal. Done 2026-11-30 (ae080d9). | Agent, parallel to 3 | Small. Independent of the GUI. |
| 3 | **Slice 1, the frame,** in three commits: (a) `cmd/moseygui` as its own module with the Gio fork, built and vetted in CI with the glibc and NEEDED checks (done 2026-11-30, 754f126, with `internal/gui/theme`, `internal/gui/keys` and `app.Options.Server` before it); (b) the release asset with its attestation (done, 21cfab4; first in release v0.388.286); (c) the Nix package (done, 82233f9). | Main | It changes the release pipeline (D10). A fault gives a broken release. |
| 4 | **The headless harness** in the repository, with the lost keys fixed (GO6). Done 2026-11-30 (842ce4e, 4a484e1): `scripts/gui-smoke.sh` runs in CI. | Agent | Every later GUI step uses it as its check. |
| 5 | **G7, the colours to the server:** the attach field, an IPC message that changes the emu's colours, and the terminal client's OSC 10, 11 and 4 queries. Done 2026-11-30 (4292c52, adda106, 6f80001). The window's own colours are staged, not committed: the signing key was not available. | Agent, parallel to 6 | It changes `internal/client`, `ipc` and `server`, not `cmd/moseygui`. No conflict. |
| 6 | **Workflow A, moseygui v1 cores:** the `internal/gui` packages (§3.8) for keys, mouse, selection, scrollback and search, the paste filter, links, and the title bar. Each package: implement, test, fuzz, adversarial review. Then one serial agent connects each to the window and checks it in the harness. | Workflow | The packages are independent pure Go. The connection into `cmd/moseygui` is serial, because all of it changes one file. |
| 7 | **The Gio fork patches:** primary selection, file drop, client-side decorations. | Agent | C and cgo. It does not suit the pure-Go workflow. |
| 7c | **The second batch of Gio fork patches** (G14 (6)–(9)): lock keys, the unshifted key and keypad, the toplevel states, the double-click. Then the window uses them. Done 2026-12-01: fork 122e78a6, 750a6ac6, 538daaa4, cc487b60; mosey 587e45a, b75bb45. | Agent | All in Gio's Wayland key and window code. (8) is a real fault: after a minimise the bar stops working. |
| 7d | **Harness and small window features:** `wl-clipboard` in the harness tools (test only), with checks that Ctrl+Shift+C fills the clipboard, that a selection does not change it, and that Ctrl+Shift+V pastes another program's text; a drag-source test aid (pure Go, as `vpointer`) and a file-drop check; the search wrap and count; the wheel in the alternate screen. Done 2026-12-01: wl-clipboard checks (7b1f008), `scripts/dragsrc` and the drop check (8208b1a), the search wrap and count (f6c7122), the wheel in the alternate screen (64ed6a0). | Agent, parallel to 7c | They all change `scripts/gui-smoke.sh`, so one agent does them in order. No file in common with 7c. |
| 8 | Font zoom, the desktop entry (G9). Then Dan's daily use (G10). Manual checks by Dan in that use: `sudo -s` makes the bar red and `exit` makes it go back (the harness cannot be root). | Main | Small. Dan's eyes are the check. |
| 8a | **Kitty keys in the terminal client (G17 (2) and (3)):** push the program's flags to a local terminal with kitty support, and translate legacy bytes in one without it. Done 2026-12-02 (07ea339, 212ac47). Prediction reads the keys in legacy bytes in both cases (`prediction.md` §5). | Agent | Pure Go, in `internal/client`. The encoder already exists. |
| 9 | **Workflow B, S10 SSH in Go:** the `ssh_config` parser, the host-key check, the client and agent forwarding, an end-to-end test on a throwaway `sshd`. Done on 2026-12-02: the spec (3247b77), the parser (421d808), the client (272c2fd), the seam with `app.Options.OwnSSH` and end-to-end tests (probe, upload, session, `-list`, unknown host) (9202dd5), and agent forwarding with the bind read from the key exchange (db7dd28; `ssh.md` §6.3, option (a), Dan's choice; D25 as amended). Then the rule that a refusal stops only the connections its block may apply to, with `Match`, `IdentityAgent`, `HostKeyAlias` and `BatchMode` (`ssh.md` §3.7, §3.8). | Workflow, during step 8's daily use | Attacker input. No device needed. It blocks Android and Windows. |
| 10 | moseygui on macOS: one binary (G1), on dan-mac. | Main | Needs dan-mac. |
| 11 | S9, Android. | Main | Needs the phone. |
| 12 | The Windows client: first the terminal client, then moseygui (§6.1). Stage 1 done 2026-12-24. Stage 2: moseygui builds, tests and runs on Windows (2026-12-24); the open parts are in §6.1. | Agent, then Main | Stage 1 builds by cross-compile. Stage 2 needs a Windows machine. |
| 13 | S12, the Windows server. | Main | Research spike. |
| 14 | galley as a Gio app, and iOS when there is a device. | Main | — |
| 15 | **Spike S13, A2UI on Gio (G18).** Draw one A2UI panel in moseygui from a mosey catalog that has a `Terminal` component and a tab strip. Find out if A2UI can describe a whole layout, or only panels. Compare CBOR (RFC 8949, integer keys) with mosey's own TLV on the wire: bytes for each update, binary size, and a fuzz run of each decoder. Send panel state as synced state, not as RPC calls. | Agent | **Done 2026-12-06** (602a209, `docs/spikes/s13-a2ui/FINDINGS.md`). Dan accepted its recommendation (G18). |
| 16 | **G21 spec:** `docs/spec/jump.md`, and the changes to `transport.md`, `agent.md`, `server.md`, `bootstrap.md`, `ssh.md`, `versioning.md` and `architecture.md`. Done 2026-12-09 on branch `g21-spec`. | Agent | Spec first (AGENTS.md). Dan decided `jump.md` §16 on 2026-12-10. |
| 17 | **Workflow C, G21 slice 1, ProxyJump** (`jump.md` §3–§9), in this order, each a green commit: (a) `sshconfig`: `ProxyJump`, `%j`, `%C`, the first-wins rules, agreement tests against `ssh -G`, a fuzz target for the value; (b) `-J` as a mosey flag and an ssh option, refused at connect time with `not built yet` until (i); (c) `handshake` and `transport`: the three channel types, the feature `jumped`, a hello with no terminal by mode, `Conn.MaxPayload()`, the DATAGRAM frame and its queue; (d) `channel`: the OPEN destination, the RESET reasons, the client's even ids; (e) `server`: the forward role and `Forward`/`ForwardConn`; (f) proto serves `direct-tcp` and `direct-udp`; (g) the jump session (`!attach=jump`); (h) `internal/jump` on the client and `sshclient.Transport.Jump`; (i) `mosey -J A B` end to end, with the flow's move to a new carrier. Done 2026-12-10: 8b18724 to 3d3ffc5, with the CI fixes in 41e65b3. | Workflow | Attacker input on A (the OPEN destination, `Forward`), so each step has its fuzz target and an adversarial review. Network behaviour on netsim in `synctest`; SSH end to end on `sshdtest`. |
| 18 | **darwin forwarding:** measure on dan-mac whether proto's Seatbelt profile lets it use a forwarded TCP and UDP socket [M]; then a darwin server offers the types (`jump.md` §6.5). Done 2026-12-10: no new rule needed; a darwin server offers `direct-tcp`, `direct-udp` and `handup`. | Main | Needs dan-mac. |
| 19 | **Workflow D, G21 slice 2, hand-up** (`jump.md` §10–§15): (a) the session socket, `MOSEY_UI` and `UIConn`, with the line reader's fuzz target; (b) the `handup` channel's messages and proto's relay, with REJOIN; (c) `mosey B` on A: the request, the wait, the silent fallback; (d) the client's stack in the terminal client, as a unit step: its tests push and pop fake sessions, because no real push exists before (f); (e) the client's checks, the agent check, the bind for A then B, and the push and pop; (f) the stack in moseygui and the bar's chain; (g) Ctrl+Shift+N through the chain. Done 2026-12-10: f335a8a to ac6afef, with the CI fix in ef7a5bb. | Workflow | (f) and (g) change `cmd/moseygui`, so one agent does them in order. |
| 20 | **G20 spec:** `docs/spec/ui.md`, and the changes to `ssp.md`, `versioning.md`, `server.md`, `jump.md`, `screen.md` and `architecture.md`. Done 2026-12-10 on branch `g20-spec`. | Agent | Spec first (AGENTS.md). |
| 20a | **Spike S14, key-echo latency with a GUI surface** (`ui.md` §3.9). Done 2026-12-12: `spikes/s14-key-echo`, findings in `docs/spikes/s14-key-echo/FINDINGS.md`. Dan decided from it (G20 (2), (12)). | Agent, then Main | Measure before the build (G20 (12)). |
| 21 | **Workflow E, G20 slice A, the UI channel** (`ui.md` §3), each a green commit: (a) `handshake` and `transport`: the channel type `ui` (`0x05`), the frame kind `UI` (`0x0C`), `Conn.SendUI` and `Conn.RecvUI`, and the drop and count of a UI frame without `ui`; the hello's fuzz target covers the new type; (b) the shared chaff grid in `ssp` (`ssp.md` §9.1.1, §9.1.4): one grid for each side of a connection, one datagram per tick in the order terminal, UI, chaff, a burst whole on one tick, the 64-byte floor on every datagram on the grid; netsim tests that the wire shows one grid and one datagram per tick; write the grid's Go shape in `ssp.md` §9.1.4 first; (c) netsim: the profiles `train-1mbit` and `train-256k` (a constant trace, a drop-tail queue of 32 KiB) in the gate's own list, not in `netsim.Profiles()`; (d) the UI's SSP endpoint in proto and the client, on the shared grid, with empty objects, and `TestTheUIChannelKeepsKeyEchoLatency` runs 1 and 2; record the [M] table in `ui.md` §3.9. The client offers `ui` only in the commit where the gate passes, and only with a renderer. If the gate fails, stop and tell Dan. Done 2026-12-12 (6ebcbb4..a419bec). | Workflow | G20 (12): the gate comes before a client offers `ui`. SSP, chaff and the transport are hot paths and attacker-facing; each step gets an adversarial review. |
| 22 | **Workflow F, G20 slice B, the UI state and the socket** (`ui.md` §4–§10): (a) `internal/uisock`, moved out of `handup`, with `MaxHandupLine` and its fuzz target; A2UI's schemas in testdata, with a `README` (source URL, commit, "Copyright Google LLC", Apache-2.0), A2UI's `NOTICE` if it has one, and a line in `DEPENDENCIES.md`; (b) `ui/a2ui`: values, model, catalog v1, the JSON checks, `catalog.json`, `FuzzCheckJSONLine`; (c) `ui/tlv` (primitives only) and `ui/hop` under the element rule, `FuzzDecode`; (d) the surfaces' diff and apply with the client's checks of the result, as the UI channel's server object, and the measures of `MaxSurface` and F [M]; (e) the UI event stream with the action event (`ui.md` §6), as the UI channel's client object, with `FuzzEventsApply`; (f) proto: long-lived connections, the store keyed by seq, ownership, the origin shares, `error` lines; (g) proto: actions to the owner, `sendDataModel`, the out queue; (h) the client: `SurfacePainter`, `ui` only with a renderer, no surface before the first screen; (i) runs 3 and 4 of the latency gate, [M]. Done 2026-12-12 (17fc2de..4455de2). | Workflow | Attacker input on the socket and on the wire: each parser has its fuzz target and an adversarial review. |
| 23 | **G20 slice C, moseygui draws** (`ui.md` §11–§13): (a) `internal/gui/frame`; (b) `internal/gui/layout` and the layout file, with `userenv.Dirs.Config`; (c) the renderer of catalog v1 in `cmd/moseygui`, rewritten from S13, and `internal/testkit/uiowner` (a test owner, for tests only); the harness in `combined`; (d) `separate`, with more windows in one process, the focus rule and the click delay; the harness in `separate`; (e) `mosey_keys` and the local actions, today's keys moved into the built-in layouts; (f) the watch of the layout file (inotify on Linux, kqueue on macOS, through `golang.org/x/sys`), with the error in the white bar (`ui.md` §11); (g) the theme (`ui.md` §7.2): the built-in theme as a Go value from `internal/gui/theme`, the `theme.json` parser with its fuzz target, the map from component and variant to tokens, and the same watch; (h) the hosts list, a local surface, with `$XDG_STATE_HOME/mosey/hosts` and its fuzz target (`ui.md` §7.1); (i) the sessions list: a host's server sends it on a connection with no terminal (`ui.md` §3.7, §7.1); first write in `ui.md` which part of the server owns it. Dan decided two points (2026-12-13). The client asks with a new attach value, `!attach=sessions`, inside protocol 1: the connection has `ui` alone and no forwarding power (1a; not a jump session with `ui`). proto builds the list as a Go value from records that the spawner sends in a new ipc message, so data goes one way and the spawner parses nothing new (2b; not the spawner as a socket owner, not a new role) (`ui.md` §3.7, §7.1, `server.md` §2.16); (j) a press on a sessions list: Dan decided option C (2026-12-16). A press on a session opens a new window that attaches to it, and a fixed "New session" row opens a new window with a new session; each window makes its own login (`ui.md` §7.1). Done 2026-12-16 (e7516f4..a420a90). | Workflow, then one agent for (c)–(j) | (c)–(j) change `cmd/moseygui`, so one agent does them in order. (i) and (j) also change the server and the client, so they get an adversarial review. |
| 24 | **G20 slice D, origins** (`ui.md` §14): (a) `ipc.Origin`, `OriginReady`, the longer `UIConn`, and the fuzz target; (b) the spawner's origin listeners, proto's `mosey_origin` with its fuzz coverage, the origin's hop and shares, and the refusal of `mosey_handup` on an origin's listener; (c) on Linux, the namespace fact of a terminal (`ui.md` §14.5): proto compares `/proc/<pid>/ns/mnt`, `pid` and `user` of the pty's foreground process with its own, and a different namespace sets the container colour; if proto's Landlock sandbox blocks the read, stop and tell Dan. Then chase and nix-config use it, in a session that Dan drives. | Agent | Small. It touches the unsandboxed spawner, so it gets an adversarial review. |
| 25 | **The look of moseygui: direction B, "Shell" (Dan, 2026-12-16)**, from the mockups at https://claude.ai/artifact/Pn1KZcJSD8L2mPemj4W4HZ. The look: one even gap between windows (12 px in the mockup), rounded window corners (14 px), a dark panel that is a little translucent, a hairline edge on each window without the focus, and a 2 px ring with a soft glow on the window or surface with the focus. Rows are 44 px high with 10 px corners; the selected row has a light tint of the focus colour. Buttons have 9 px corners. A status dot is in the title bar. Small chips show a state such as `attached`. **The trust colours do not change:** the title bar keeps its colour (local grey, container blue, remote purple, root red), and the focus colour is never red, blue or purple. The mockup uses mint, `#5fe3b8`. `color.primary` moves from Dracula purple to the focus colour, because purple marks a remote session. The steps: (a) the theme: new tokens (the focus colour, the ring width, the window radius, the row height and radius, the gap, the edge colour, the panel alpha) in `internal/gui/theme` and `ui.md` §7.2, the map from component and variant updated, and the built-in theme changed to direction B; (b) the renderer: rounded rows and buttons, the chips, the dot, the selected row's tint, and the spacing; (c) the focus ring: on a surface in a combined window, and on a separate window; (d) the window: rounded corners and the hairline edge need a transparent window. Find out what Gio and the fork (G14) do on Wayland and macOS. If a fork patch is needed, it goes to the fork's `mosey` branch. If the compositor draws the decorations, moseygui draws no corners. If this is not clear, stop and tell Dan; (e) the screenshots of the smoke test show the new look, and Dan looks at them. The gaps between separate windows are the window manager's (`ui.md` §11): moseygui sets the gap only inside a combined window. **State on 2026-12-16:** (a) 16d0498, (b) 948d603 and (c) 0e63cad are done, and (e) has the smoke test's screenshots for Dan. In (b), a session's state in the sessions list is a chip: the `Text` variant `chip`, an optional enum value of catalog v1 (an older moseygui reads it as `body`) [D: Dan, 2026-12-16: it stays in catalog v1]. The selected row is the row under the pointer or pressed, because catalog v1 has no selection [D: Claude]. The status dot is in each surface's frame; the session window's title bar has none yet [D: Claude]. **(d) is the window manager's (Dan, 2026-12-16): "Lets just leave it to the window manager".** moseygui makes no change to the Gio fork for transparent windows. A native window stays square and opaque. A window manager that rounds corners (for example niri or Hyprland) rounds moseygui windows too. On macOS, the system rounds them. Only the surfaces in a combined window have rounded corners from moseygui. Done 2026-12-16 (16d0498..0e63cad). Open for Dan, one at a time: the selected row as the row under the pointer; no focus ring on the terminal. Not done from the mockup: a mint `attached` chip, the dashed edge of the New session row, a dot on each row, and the status dot in the session window's title bar. | Workflow, one agent for (a)–(e) | (a) changes the theme parser: run its fuzz target. Wait for the hosts-list work (`-list`, one row for each host, the consent surface) to land, because it changes the same files. |
| 26 | **UI forwarding is an opt-in for each connection (Dan, 2026-12-16).** Done 2026-12-16: (a) the copy question's default 6117040, (b) `IgnoreUnknown` and `MoseyForwardUI` 98e6690, (c) the grant d9396da, (d) the focus 8a95d51, (e) the keyboard selection 4bd4f52, (f) the rules of the obscured field in `ui.md` §5.6, (g) after a security review: the sessions list's connection gets `ui` with no grant, also from a `refuse` host, so moseygui draws its surface only in the exact shape of `ui.md` §7.1, with no `mosey_keys`, and drops any other surface (`ui.md` §3.4, §7.1, `internal/ui/sessionsui`) [D: Claude, 2026-12-16, Dan's standing call: `refuse` means that the host shows no window of its own], (h) [D: Dan, 2026-12-19]: 178b0ad takes out the galley path of 9e2d1e0, and galley's README loses its bullet about the grant; 646f273 removes `ask` and takes `-o MoseyForwardUI`. Design questions go one at a time; this row records each answer. (1) **The rule** is PLAN D16 as amended (3a2e620): a local trust decision goes through the forwarded agent and the local galley; a remote program's own question can show as a mosey surface, and its answer goes only to the host that asked. The window grant is not such a decision (4). (2) **The name.** The opt-in is the ssh_config keyword `MoseyForwardUI`. All of mosey's own keywords start with `Mosey`, and the documented line for OpenSSH is `IgnoreUnknown Mosey*` at the top of `~/.ssh/config`. mosey supports `IgnoreUnknown` with OpenSSH's rules (it applies to the lines after it, and its patterns match keywords): it ignores an unknown keyword that a pattern covers, but it always reads its own `Mosey*` keywords. Not `ForwardX11`, because the reuse would surprise (Dan). `-o MoseyForwardUI=allow` is taken, with OpenSSH's `-o` rules, as `-o ForwardX11=yes` is [D: Dan, 2026-12-19]. (3) **The values** are the family's words: `MoseyForwardUI allow | refuse`, as in frisket, chase and quoin. The default is `refuse`, the safe one. `allow` in ssh_config is the grant, as `ForwardAgent yes` is, and it is no weaker than ssh with X11 forwarding (Dan, 2026-12-16). There is no `ask`, as `ForwardX11` has only yes and no [D: Dan, 2026-12-19]: use `refuse` for a new machine until you trust it, then `allow`. (4) **mosey asks nothing** [D: Dan, 2026-12-19]: `allow` in ssh_config, or `-o MoseyForwardUI=allow`, is the grant. mosey never depends on galley (`ui.md` §3.4). The layers are the mosey protocol, then the terminal and GUI clients, then the programs that show surfaces. galley is one such program and becomes a mosey UI client (G19 as amended 2026-12-09), so the dependency goes only from galley to mosey. D17 says "Depend on standards, not the family tools": galley's wire format is not a standard, so a copy of it in mosey is a hidden dependency. The grant is mosey's own capability gate, not a local trust decision of D16. Local trust decisions, for example a hardware-key signature, still go through agent forwarding to quoin and the local galley. The phone (Dan): galley's UI can be a mosey UI client that draws its questions as local surfaces, but the authority to answer stays in a separate service that the drawing path cannot fake: on the desktop galley and quoin with their peer checks and the TPM; on Android a Keystore key that needs `BiometricPrompt`, the system's own UI. One APK with `isolatedProcess` services or separate apps is open for the phone plan. (5) **Focus after a grant.** A surface's own window takes the keys when the window manager gives it the focus, as any app's window does: the pointer-only rule and "the window manager's act is not the user's act" go. In a combined window, a new surface still never takes the focus by itself; the focus moves into it only by Ctrl+Tab, Ctrl+Shift+Tab or a click. The layout keys act in a surface's own window too. **`UIClickDelay` goes** (Dan): no hover or pointer position reaches an owner, one owner gains nothing by moving its own button, and in separate windows mosey is then at the `ssh -X` level. The frame stays; the copy question gets keys in (9). A soft guideline, not a rule (Dan holds it weakly): a local trust question, such as the copy question or a local galley question, should have a window of its own, not a place in a stack that a remote owner can change. (6) **Origins.** A host's grant covers its origins (containers, `ui.md` §14). Which container gets a socket stays the host tool's decision (chase, frisket), as `DISPLAY` reaches a container under `ssh -X` only if the host passes it in. The origins' lower shares and their "no hand-up" rule stay. (7) **An obscured field**, local or remote, at the level of a password typed into the remote terminal. Since 2026-12-20 it is A2UI's `TextField` with the variant `obscured`, and its value is in the renderer's data model, as A2UI says [D: Dan, 2026-12-20: "follow the spec unless there's a really good reason not to"]. A press sends it in the action's context, and with `sendDataModel` in the data model, to the owner's own connection. mosey adds only memory hygiene (`ui.md` §5.6): the renderer zeroes the field's bytes when the surface goes; each press of the surface is marked, and the client and proto zero a marked event after use; nothing logs the value or its length; the field shows dots, copy and cut do nothing, paste works, and an eye that the renderer draws shows the value. The frame's existing facts show which machine asks, so the field needs no mark of its own [D: Dan, 2026-12-19]. (8) **Keyboard selection** (Dan uses no mouse most of the time). The selection is moseygui's own state, the keyboard focus among a surface's Buttons, so the catalog and the wire do not change. ↑ and ↓ move it in a list, Home and End go to the ends, PageUp and PageDown move a screen; Enter or Space presses; Tab and Shift+Tab move between the parts of a surface. A list that gets the focus selects its first row. The mint tint marks the selection, and hover has a lighter tint of its own. The order of keys: the layout's, then the focused widget's (arrows, Enter, Space, Home, End), then the surface's `mosey_keys`. No extra guard for a window that the window manager focuses at once: the window manager and the grant are the user's explicit choices (Dan). (9) **The copy question** (`ui.md` §7.4, `bootstrap.md` §4.7.5) defaults to yes, on the terminal (`[Y/n]`, an empty line is yes) and in moseygui (Yes is the default button, Enter answers it, Escape answers No). Its "no keys" rule goes. Dan: "if I mosey to a host I want it to work"; copying the binary is safe, the question is the explicit opt-out, and the default makes the tool work. (10) **The grant's default** [D: Dan, 2026-12-19]: `refuse` when not set. There is no question, so there is no default button. All the design questions are answered. | Workflow | The specs (`ssh.md`, `ui.md` §3.4, §9, §12) change, and the old rules go. |
| 27 | **Passphrases, `SSH_ASKPASS` and an obscured field (Dan, 2026-12-19).** mosey asks for the passphrase of an encrypted key file, as ssh does: only after the server accepts the key, 3 tries, an empty passphrase declines, and a declined key goes on to the next key (`ssh.md` §4.3.1). The unlocked key stays in memory for the life of the process. Only an interactive start asks; a reconnect and `BatchMode yes` never ask (§4.3.2). `AddKeysToAgent` with ssh's grammar (§4.3.3) and `SSH_ASKPASS` with ssh's rules (§4.3.4). An obscured field joins catalog v1 inside the current protocol number, and remote programs may use it (`ui.md` §5.6): since 2026-12-20 it is A2UI's `TextField` with `shortText` and `obscured`, and its value is in the data model, as A2UI says [D: Dan, 2026-12-20]. moseygui asks on a local surface when it has no terminal (`ui.md` §7.5). Password login stays unsupported (`ssh.md` §10, question 8). In this order, each a green commit: (a) the spec; (b) `sshconfig`: `AddKeysToAgent`, `BatchMode`; (c) `sshclient`: the key store, the lazy signer and the next key; (d) `AddKeysToAgent`; (e) the terminal prompt and an end-to-end test; (f) `SSH_ASKPASS`; (g) the field in `a2ui` and `view`, with the rules of `ui.md` §5.6; (h) `internal/gui/secret` and `internal/gui/passphrase`; (i) moseygui and its smoke step; (j) 2026-12-20: A2UI's `TextField` takes the place of mosey's own field, OK and Enter in `mosey_keys` bind the field's path, the eye replaces the Show button, and a `Row` fills its width so `justify` works; (k) 2026-12-23: the write counts, so that every owner write at an edited path wins, also a write of the same value (`ui.md` §4.1, §7) [D: Dan, 2026-12-23]. | Agent | Match OpenSSH, checked black-box (`ssh -G -F`, a throwaway `sshd`, agent and askpass script). |

## 8. Open

| # | Question | Current position |
|---|---|---|
| GO1 | Does Gio support the Wayland primary selection? | **No** (S8 §6). The Gio fork adds it (G14). **Done in the fork on 2026-12-01** (f31f02c9). `clipboard.WriteCmd` and `clipboard.ReadCmd` get a `Primary` field. On other platforms, a primary command does nothing. X11 is not done. A check in the headless harness with `wl-copy` and `wl-paste` passed in both directions. |
| GO2 | Can a cgo binary on macOS run the sandboxed server roles? macOS uses Seatbelt, not `AllThreadsSyscall`. | **Yes, confirmed on 2026-11-30** (commit ae080d9, on dan-mac and in CI). A cgo test binary that links AppKit, QuartzCore and Metal, and starts as Gio does (`internal/testkit/guiload`), runs proto and emu sandboxed. All refusal checks pass, and the jetsam kill works. The frameworks add about 2.4 MiB to each role (`ru_maxrss`), against emu's 512 MiB limit. G1's one binary on macOS can go ahead. |
| GO3 | The input freeze of 2026-11-30: a moseygui session stopped taking input from every client, also from `mosey -s`. | Parked by Dan. If it comes back, restart nothing, dump proto first, and log the GUI's resizes and keys. The port keeps a key log for this. |
| GO4 | Missing CJK glyphs on NixOS: the font fallback showed boxes. | Not found. Check in slice 1. |
| GO5 | A pure-Go Linux GUI: Wayland over its own socket protocol, a Go keymap parser in place of xkbcommon, and EGL or Vulkan through `dlopen`. | Research only. Several pure-Go Wayland clients exist. No complete pure-Go xkbcommon was found. |
| GO6 | The headless harness loses keys (S8 §5.1). Each `wtype` call moves the focus. A second loss (the `p` of `printf`) has a different cause. | **Fixed in the harness on 2026-11-30** (`scripts/gui-harness.sh`, `scripts/gui-smoke.sh`, in CI). Two causes (S8 §5.1): the seat lost its keyboard between `wtype` calls (now one virtual keyboard lives for the whole run), and Gio drops keys that come with the window's first focus (the smoke test waits for `keys ready=true` in the key log). The second cause touched a user too. It is fixed in the Gio fork (GO7). |
| GO7 | Gio drops the keys that come with a window's first keyboard focus (S8 FINDINGS §5.1, cause 2): in the first frame Gio's router drops the handler's focus. A user who types at that moment loses keys. | **Decided on 2026-12-01: patch the Gio fork (G14).** The router keeps a focus request that comes before the first frame, and gives keys with no focused handler to the next handler that gets focus. A fork test shows the drop first. Until then the harness waits for `keys ready`. **Fixed in the fork on 2026-12-01 (adc3c566), in a different place.** The router was not at fault. Gio makes the EGL context in the first frame. While it does, Wayland can deliver a new frame event, and that event reset the ops of the first frame. So the router saw an empty frame and removed the focus, and the GPU drew nothing. The fix keeps the frame until it is done. A fork test (`app/window_test.go`) shows the drop first. The router change is not made: with the fix, no key reaches the router before a handler has the focus. In the harness, with the wait removed, moseygui got every key that sway sent. A user no longer needs the wait. The harness keeps it: keys typed before sway focuses the window go nowhere (3 of 15 runs without the wait). |
| GO8 | On Linux a local session's shell keeps a SIGINT that was ignored when mosey started (for example a background job of bash). Then Ctrl+C does nothing in it. macOS's `internal/spawn` already resets every signal. | **Decided on 2026-12-01: reset on Linux too.** Before the shell starts, `internal/server` sets every signal to its default action and clears the signal mask, as on macOS. A signal's default action is fixed by POSIX, so this is the same everywhere. A test starts the server with SIGINT ignored and checks that Ctrl+C stops a `cat`. The smoke test then drops `env --default-signal=INT`. **Fixed on Linux on 2026-12-01** (commit 464a1b2). The spawner starts the shell through `mosey --serve=shell`. That role sets every signal to its default, clears the mask, and execs the shell. os/exec cannot do it: Go's fork gives the child the mask that the runtime started with. Two tests check it, and the smoke test no longer uses `env`. **Open on macOS:** the shell starts there with os/exec too. `internal/spawn` starts only emu. |
| GO9 | `flake.lock` is also the pin of moseygui's C libraries and zig (`nix/gui-build.nix`). A `flake.lock` update changes moseygui's binary, but `release-due.sh` makes no release for it, and its test asserts that. | **Decided on 2026-12-01: keep it as it is.** This is on purpose: it reduces releases across Dan's tools. The next real release ships a `flake.lock` change to moseygui. |
| GO10 | Can moseygui ask the desktop for attention (the urgency hint) when a program waits for the user (§3.1, program status)? | **Done on Windows and Wayland.** Windows (2026-12-24): Gio's `Win32ViewEvent` gives the HWND, so moseygui calls `FlashWindowEx` with no fork patch (§6.1). Wayland (2026-12-27, [D: Dan, 2026-12-27], option a): the fork patch G14 (14), `system.ActionRequestAttention`, with an `xdg_activation_v1` token that has no serial. sway marks the window urgent, and GNOME shows "is ready". **Open:** macOS (`requestUserAttention`) needs a fork patch too. |
