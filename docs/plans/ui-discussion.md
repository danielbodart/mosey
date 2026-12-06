# UI discussion: research and open points

<!-- Simplified Technical English (ASD-STE100). -->

> **The decisions are not in this file.** They are in
> `docs/plans/gui-and-platforms.md`: G11 (no built-in tabs), G18 (UI
> extension: chrome outside, terminal inside, all of it data) and G19
> (galley becomes the inbox). This file keeps the research, the
> measurements and the points that are still open.

First written 2026-12-06. Updated the same day after a second session
with research agents.

## 1. Why this discussion

Dan: "I think we've got a bigger discussion that we need to talk about,
which is UIs in general." herdr and tuios have strong UIs. The question
is what mosey's UI is: in moseygui, in a terminal, for plugins, and for
galley and Android.

Dan's constraints, 2026-12-06:

- Do not build a window manager inside the window. Dan uses PaperWM, a
  scrolling window manager, and wants the OS to do the layout.
- Linux and Android are the main platforms. macOS is the build machine.
  Windows comes later, as a client only.
- Write less code. Use the native OS where possible.
- An agent can change the UI on request. Dan: "that is like AI native
  and that feature … super excites me."
- The thin client and prediction stay (train use).
- tuios and herdr are very large. Dan sees that size as a warning sign.

**The herdr work is a plan only.** Dan, 2026-12-06: "all of this work
around the herdr stuff is all just coming up with a plan, it's not
guaranteed that we're actually gonna do this."

## 2. What exists now (on trunk)

- **moseygui** is one Gio window in each process. Ctrl+Shift+N starts a
  new process. It has its own title bar
  (`gui-and-platforms.md` §3.1):
  - Top line: the app and the terminal's title ("claude · title").
  - Second line: the hop chain and the folder.
  - The bar colour shows what has the keyboard: root, then container,
    then remote, then local (`screen.md` §8.8).
- **Program status (OSC 7501)** goes through mosey end to end
  (`screen.md` §4.11). moseygui shows a mark in the title bar.
- **Trust rules that any design must keep:**
  - The marks that matter for safety are native and measured, never
    printed by the far side (D9, commit e3c90ec).
  - Far-side text shows only through allow-lists and caps.

## 3. What Dan said

| Topic | What Dan said |
|---|---|
| Desktop notifications | No. Removed (f46ae8e). "Do not add them again." |
| Status prefix on the OS window title | No. Removed (b798c40). |
| A tray indicator (StatusNotifierItem) | Parked. |
| Check prior art first | Look at herdr's UI before you copy a feature. |
| herdr 2 JS mods | Dropped (G18). |
| Tabs | Not built in. They are layout components (G11). |
| Panels in a plain terminal | Not a goal. Do it only if it costs little (G18). |
| JSON on the wire | No. Use a binary encoding (G18). |
| Far-side layout changes | The far side proposes. The user approves in galley (G18, G19). |
| galley | Becomes the inbox and a Go module (G19). |
| quoin | Use a seam only if it is sensible. Prefer standard Go interfaces. Do not force it (§7). |

## 4. Research results

Each result shows its source: **[doc]** a primary document, **[src]**
source code, **[M]** our own measurement, **[repo]** a local repo.

### 4.1 Windows on each platform

- **Gio** [doc]: "More than one Window is not supported on iOS,
  Android, WebAssembly." On the desktop, Gio supports many windows in
  one process.
- **Gio on Android** [src]: one `GioActivity` holds one `GioView`. In
  `app/os_android.go`, one handoff point joins Go's window and the view.
  A second Activity needs a patch to the Gio fork.
- **Android 15+** [doc]: in desktop windowing, each new task opens in a
  new window. `PROPERTY_SUPPORTS_MULTI_INSTANCE_SYSTEM_UI` gives a "New
  Window" option. Samsung DeX uses the same flags (Samsung, 2017).
- **A connection that stays open on Android** [doc]: use the
  `specialUse` foreground service type. It has no time limit. Do not use
  `dataSync`, which stops after 6 hours in 24 hours on Android 15.
- **Separate apps on Android**: possible, with a bound service and a
  signature permission (OpenKeychain is the model). It costs two APKs.
  Not checked against a primary source.
- **iOS**: one app. Apps cannot keep sockets open in the background.
  Not checked against a primary source.
- **GNOME tray** [doc]: GNOME 50 has no native tray. The AppIndicator
  extension supports GNOME up to 51 (release 66, October 2026). Gio has
  no tray API.
- **Terminals that scripts drive well**: foot (`footclient` opens a
  window in a shared server), kitty (`kitten @ launch`) and WezTerm
  (`wezterm cli spawn`). Each uses a socket or a CLI command. Not
  checked against a primary source.

### 4.2 Markup prior art

| Candidate | Data, not code | Crosses a network | Open spec | Note |
|---|---|---|---|---|
| A2UI (Google) | yes | yes | Apache 2.0, v1.0 (June 2026) [doc] | The client sets its own catalog. Events go back to the agent. Updates change a value at a JSON Pointer path. Go terminal renderers exist. No Gio renderer. |
| Adaptive Cards (Microsoft) | yes | yes | open schema | A card only. No live lists, panels or menus. No Go renderer. |
| TML (tuios) | yes | yes | one vendor | State, bindings, bounded expressions, JSON Patch. Draws in a terminal and in a GUI. |
| MCP Apps | no: HTML in an iframe | yes | yes | Needs a web view. |
| SNI and DBusMenu | yes | D-Bus | freedesktop | Tray icon and menu only. |
| XUL, GtkBuilder, Blueprint, QML, Slint, eww, AGS | code, or one toolkit | no | – | Not a fit. |
| RemoteViews, Glance, RemoteCompose, Flutter rfw | data | yes | one vendor | One platform only. |

No standard for terminal or agent UI exists. A2UI is the nearest: it
has community terminal renderers. Only the A2UI facts marked [doc] were
checked against a primary source.

### 4.3 Script engines [M]

Go 1.27.4, static linux/amd64, stripped. The size is the difference
from a binary that uses only `fmt`. fib(30) is the median of 3 runs.

| Engine | Version | Added size | fib(30) |
|---|---|---|---|
| gopher-lua (Lua 5.1) | v1.1.2 | +1.2 MiB | 130 ms |
| Starlark | pseudo-version 2026-12-04 | +1.2 MiB | 331 ms |
| Expr (expressions only) | v1.18.1 | +2.8 MiB | – |
| wazero (runtime only) | v1.12.0 | +3.1 MiB | – |
| goja (JS) | pseudo-version 2026-12-03 | +9.2 MiB | 221 ms |
| cel-go (expressions only) | v0.33.4 | +9.8 MiB | – |

- cel-go moved to the module path `cel.dev/cel-go`.
- goja and Starlark tag no releases.
- gopher-lua had no release between 2023-12 and 2026-04.

### 4.4 Code size [M]

Lines of source code, without vendored code.

| Project | Without tests | With tests |
|---|---|---|
| mosey (without spikes) | 52k (about 36k without comments and blank lines) | 108k |
| herdr 1 | 279k | 334k |
| herdr-core (`hc`) | 41k | 57k |
| herdr-app, own code | about 190k | – |
| herdr-app, vendored GPUI | 416k | – |
| tuios | 786k | 1,277k |

### 4.5 Hosts for a start screen

- `known_hosts` [doc]: upstream OpenSSH and NixOS do not hash it.
  Debian and Ubuntu set `HashKnownHosts yes`, so their files have no
  names to list.
- herdr [repo]: `hc machine add` stores machines in `machines.json`.
  Its dialog lists the `Host` entries of `~/.ssh/config`.
- tuios [repo]: a `[hosts]` table in its config.

## 5. The model (G18)

1. **Trusted frame.** Native. No document changes it.
2. **Layout document.** A local file that the user owns. It holds the
   terminals, tabs, session lists and panels. An agent changes it on
   request.
3. **Panels.** The far side sends them. They show only in a slot of the
   layout, and use only catalog components.

The components are the same on each platform. The default layout is
not:

| Platform | Default layout |
|---|---|
| Linux desktop | One session in each native window. The window manager does the layout. |
| Android, iOS | A session list and one terminal, in one app (G1). |
| macOS, Windows | One session in each native window. |

**An agent API for windows.** herdr has `herdr-app do pane.split` and
tuios has `tuios new-window`. mosey needs a command such as
`mosey open <host>` that opens a native window. Not decided.

**Encoding.** A panel is state, as the screen is. After a lost packet
only the newest state matters. So panel state can go over SSP as a
synced object, and not as RPC calls. Cap'n Proto's strength is chains of
RPC calls, so it helps little here. CBOR with integer keys and mosey's
own TLV are the candidates for spike S13. The earlier comparison for
RPC is in the draft `protocol-robustness.md` §5.3 (not on trunk).

## 6. Open points

1. **Spike S13** (`gui-and-platforms.md` §7 step 15). Can A2UI describe
   a whole layout, with a `Terminal` component and a tab strip, or only
   panels? If only panels, use A2UI's ideas for the layout and A2UI for
   panels.
2. **The command that opens a window** (`mosey open`): its name, and
   whether it starts a process or asks a running one.
3. **Separate windows on Android desktop mode and DeX.** This needs a
   patch to the Gio fork. Do it only when Dan needs it.
4. **The start screen** (§3.7 of the GUI plan). The host list comes from
   `ssh_config` `Host` entries, `known_hosts` names that are not hashed,
   and the hosts that mosey used before. Do not probe hosts when the
   list opens. Install mosey on the first connection.
5. **A tray indicator.** Still parked. It needs our own SNI code over
   D-Bus.
6. **A size budget for the UI layer.** A number of lines that moseygui's
   UI layer must stay under. Not set.
7. **Where the agent that changes the layout runs.** If it runs on the
   far side, its changes are proposals (G18). The format of a proposal
   in galley is not designed.

## 7. quoin

Dan, 2026-11-15: mosey must not know about quoin. The agent channel
stays an opaque `ssh-agent` stream. Dan, 2026-12-06: use a seam only if
it is sensible, and prefer standard Go interfaces.

A sceptical review [repo], 2026-12-06, found:

- **The seam already exists in mosey.** `sshclient.Transport.DialAgent`
  is a function, not a path. Its comment names an in-process agent for
  Android. An in-process agent plugs in with `net.Pipe` and
  x/crypto's `agent.ServeAgent`, which also passes the session-bind on.
  mosey needs no change now.
- **One gap, for later:** the forward path in `internal/client/bootstrap.go`
  always dials a Unix socket path. Make it take a dial function when the
  Android app needs forwarding.
- **Do not add** a typed `agent.ExtendedAgent` option next to the dial
  function. That gives two ways to do one thing.
- **quoin shares almost nothing with Android.** `quoin/internal/tpmkey` is
  already a clean `crypto.Signer`, but it is TPM only. StrongBox needs
  JNI and `BiometricPrompt`. The shared part is the standard interface
  (`crypto.Signer`, `agent.ExtendedAgent`) and nothing more.
- **Do not build** a cross-platform key backend library. Do not extract
  quoin's `agentsrv`: it is daemon policy (peer checks, courier, galley).
- **Possible later, in a session that Dan drives:** quoin exports its
  request classifier (bound, unbound, forwarded, SSHSIG; about 160
  lines) as a small public package. The Android agent can then show the
  person what a signature is for, before StrongBox's own
  authentication. A copy of 160 lines is also acceptable.
- **Presence on Android:** a key that needs user authentication for each
  use proves that a person was there. The app's own prompt shows what is
  signed. `BiometricPrompt` with a `CryptoObject` does both in one
  prompt.

## 8. Where to read more

- `docs/plans/gui-and-platforms.md`: G1, G11, G12, G18, G19.
- `docs/spikes/s9-herdr-mods/FINDINGS.md`: herdr's mods on Gio.
- `docs/spec/screen.md` §4.11 and §8.8: program status and the
  indicator priority.
- A2UI: <https://a2ui.org/specification/v1.0-a2ui/>
- Gio windows: <https://pkg.go.dev/gioui.org/app>
- Android desktop windowing:
  <https://developer.android.com/develop/ui/compose/layouts/adaptive/support-desktop-windowing>
- Android foreground service types:
  <https://developer.android.com/develop/background-work/services/fgs/service-types>
- `~/Projects/herdrdev/herdr-app/defaults/`: herdr's UI.
- `~/Projects/tuios/tml/README.md`, `~/Projects/tuios/docs/PLUGINS.md`.
