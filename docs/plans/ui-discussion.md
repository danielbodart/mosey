# UI discussion: research and open points

<!-- Simplified Technical English (ASD-STE100). -->

> **The decisions are not in this file.** They are in
> `docs/plans/gui-and-platforms.md`: G11 (the layout is a document), G18 (UI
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
| Desktop notifications | Yes, as other terminals do: OSC 9, OSC 777 and the A2UI `Notification` component (B17 to B20 in `base-catalog-and-themes.md`, 2026-12-26). |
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

1. **Spike S13: done** (602a209). A2UI describes whole layouts. Dan
   accepted the recommendation (G18). An action goes on the UI channel
   (`ui.md` §6). Open from it: where the key table lives, and named
   composites.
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
6. **The size of the UI layer.** No fixed number. Review it, and each
   increase must justify its lines (Dan, 2026-12-06).
7. **Where the agent that changes the layout runs.** If it runs on the
   far side, its changes are proposals (G18). The format of a proposal
   in galley is not designed.
8. **Galley's components** (§8.2): at least eight to write, and the
   rule for the value of an obscured `TextField` (`ui.md` §5.6).
9. **A desktop of Dan's own** (§8.3): parked.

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

## 8. Look, galley and a desktop (Dan, 2026-12-06)

### 8.1 Look and feel

An extension uses only the components of mosey's catalog. It cannot
draw its own pixels, so every panel looks like mosey. herdr gives a mod
full control because a mod is code. G18 refuses code on purpose. This
limit has three benefits:

- A far-side panel cannot imitate the trusted frame or a galley prompt.
- An agent writes a good form from a known catalog.
- Design work goes into each component once, and every extension gets
  it. The S13 shots are basic because the spike renderer had no design
  work.

Extensions can get three controls. All three stay data:

1. **Theme tokens** in the layout: colours, font, spacing and density.
2. **Variants** of a component, for example a primary, quiet or danger
   `Button`.
3. **A `Canvas` component**, with vector drawing operations as data.
   Add it only when a real panel needs it.

### 8.2 Components for galley

Galley moves onto this catalog (G19). This is a requirement. Galley's
job is a form that an agent asks the user to fill in, and A2UI was made
for that job. The GTK widgets that galley uses now [repo, 2026-12-06]:

| Galley uses (GTK) | Source in the catalog |
|---|---|
| Label, Box, Grid, ScrolledWindow, Image, ProgressBar | mosey's catalog and A2UI's basic catalog |
| Entry, CheckButton, DropDown | basic catalog: `TextField`, `CheckBox`, `ChoicePicker` |
| Calendar | basic catalog: `DateTimeInput` |
| TextView | `TextField` with a multi-line variant (Gio `widget.Editor`) |
| ColumnView, ListBox | new `Table`; `List` from the basic catalog, with templates |
| ColorChooserWidget | new `ColorPicker` |
| FileDialog | not a component: a local function that opens the native file chooser |
| PasswordEntry | basic catalog: `TextField` with the variant `obscured` (see the rule below) |
| HeaderBar, NavigationPage, StatusPage, Stack | frame and layout, not catalog |

S13's catalog has none of the input components. At least eight are still
to be written. Six follow A2UI's basic catalog: `TextField`, `CheckBox`,
`ChoicePicker`, `DateTimeInput`, `List` and `Image`. Two are mosey's
own: `Table` and `ColorPicker`. Catalog v1 now has `TextField` with
`shortText` and `obscured` (`ui.md` §7). A grid and a scroll area
are also necessary, as components or as layout options. Gio already has
text editing, lists and scrolling. The estimate is 30 to 100 lines for each component. This
is not measured.

**Rule: a secret goes only to the host that asked for it** (PLAN D16,
Dan, 2026-12-16). The value of an obscured `TextField` goes only to the
owner of the surface that asked. It is in the renderer's data model, as
A2UI says, and mosey zeroes it after use (`ui.md` §5.6) [D: Dan,
2026-12-20]. A far-side panel (layer 3) can use the field: the far side
is then the asker, and it could read the same secret from its terminal. The
measured frame shows which host asks, so a remote panel cannot pass as
a local or galley prompt. A remote surface never answers a local trust
decision: those go through the forwarded agent and the local galley.

Design the galley components as general components, not as galley's
own form.

### 8.3 A desktop of Dan's own: parked

Dan asked if these building blocks can later make his own desktop: a top
bar, a launcher and quick settings, on Linux and macOS, to replace GNOME.
**Parked. Do not build it now.**

G20 in `gui-and-platforms.md` (2026-12-09) is the base for this idea.
The idea stays parked.

The catalog and the renderer fit a bar, a launcher and quick settings.
They are the small part of the work. The large parts are:

- **The compositor.** Do not write one. On Linux, keep a compositor and
  write each part as a client. niri is a Wayland compositor with the
  PaperWM model of scrolling columns. Each bar or launcher is a
  layer-shell window. Gio does not support the layer-shell protocol now,
  so this needs a patch to the Gio fork. On macOS, Apple owns the Dock,
  the menu bar and the window server. A launcher and a status panel are
  possible. A full top bar is not, because each app's menus stay in
  Apple's menu bar.
- **The OS backends** for quick settings. Each one is separate work for
  each OS:

| Setting | Linux | macOS |
|---|---|---|
| Brightness | logind or sysfs | private DisplayServices API |
| Sound | PipeWire | CoreAudio |
| Network | NetworkManager over D-Bus | CoreWLAN |
| Power, battery | UPower | IOKit |

The research in this section is from memory, not verified. Check it
before any work starts.

Two cheap choices now keep the option open:

1. Keep the catalog and the Gio renderer in a package that does not
   import mosey. `Terminal` and `SessionList` stay mosey slots.
2. Make the galley components general (§8.2).

A later first test: a launcher on Linux as a Gio layer-shell client
under niri. It shows the cost of the layer-shell gap before any larger
commitment.

## 9. Where to read more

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
