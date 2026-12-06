# S8: mosey in its own window, with Gio

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

**Question.** Can mosey draw its session in its own window, with
[Gio](https://gioui.org), on Linux? Can that binary run on any current
Wayland desktop, and in a VM with no GPU?

**Answer: yes.** `spikes/s8-gio/cmd/moseygui` runs `internal/app`, the code
of the `mosey` command, with a Gio window as its `app.Frontend`. A real
session draws with JetBrains Mono and the Dracula colours. The binary needs
only `libc.so.6` and `libEGL.so.1` from the system. With software
rendering, a key reaches the screen in a median of 2.3 ms.

Gio does not give four features that moseygui v1 needs (§6). They need a
fork of Gio, or a change upstream. The decisions that came from this spike
are G1–G12 in [the GUI plan](../../plans/gui-and-platforms.md).

## 1. What the spike is

| Path | What it does |
|---|---|
| `cmd/hello` | The smallest Gio window. It shows that `zig cc` compiles and links Gio's C parts. |
| `cmd/moseygui` | `internal/app` with a Gio frontend: one type is the `terminal.Terminal` (keys, size) and the `client.Painter` (screens). |
| `scripts/build.sh` | The release build: cgo with `zig cc`, the static archives, the glibc and NEEDED checks. |
| `scripts/headless.sh` | A headless sway with its own Wayland socket and its own `HOME`, with `wtype` (keys) and `grim` (screenshots). |
| `scripts/smoke.sh` | Starts a session in the harness, types, and takes a screenshot. |
| `static-libs.nix` | The C libraries as static archives, from mosey's own nixpkgs pin. |

The spike imports `internal/app` from its own module. That is allowed: only
production code must never import from `spikes/`.

## 2. The build

- `zig cc -target x86_64-linux-gnu.2.39` compiles the cgo parts. `-O2` is
  necessary: with no `-O` flag, zig builds with UBSan, and the link fails.
- wayland-client, xkbcommon and libffi are static archives inside the
  binary. A `pkg-config --static` wrapper gives libffi to the link.
- zig's `-target` does not limit the glibc symbols that the archives call,
  because zig did not compile them. Thus `build.sh` checks the newest
  `GLIBC_` symbol after the link. It also checks the NEEDED list.
- Measured on the spike binary (`RENDER=both`, 2026-11-30):

| Binary | Size | NEEDED | Newest glibc symbol |
|---|---|---|---|
| `moseygui` | 18.6 MB | `libEGL.so.1`, `libc.so.6` | 2.38 |
| `mosey` (static) | 10.3 MB | none | none |

- JetBrains Mono (four static styles) is inside the binary, with
  `go:embed`. `build.sh` copies the files from nixpkgs. They are build
  output, not source.

## 3. Rendering on a VM

Gio on Wayland tries EGL first, then Vulkan
(`gioui.org@v0.10.3/app/os_wayland.go:2089–2108`). Its Vulkan path skips a
CPU device when it draws to a window (`internal/vk/vulkan.go:920–923`,
Mesa issue 5473). Mesa's software Vulkan (lavapipe) is a CPU device.

- **The skip is no longer necessary.** Gio main still has it (commit
  140e82ce989e, 2026-11-30). A test on 2026-11-30 removed it, with Mesa
  26.1.8:
  - A `RENDER=vulkan` build on Gio main, with the skip, in the headless
    harness on lavapipe: `vulkan: no suitable device found`, no frame.
  - The same build with the skip removed: correct frames, the same as
    the EGL build. Key to frame: median 5.2 ms, p90 7.4 ms, max 17.6 ms
    (28 keys). The binary needs only `libc.so.6`.
  - Mesa issue 5473 (opened by Gio's author, 2021-10-09) is still open.
    Its last activity is 2022-05-06, on Mesa 21.2.6: vkcube on lavapipe
    showed a black window, and Gio on Wayland failed in
    `create_prime_buffer`. No fix is linked to the issue. Thus it is
    stale, and the release that fixed the fault is not known.
  - The test ran in a headless sway with the pixman renderer. A test on a
    real desktop with a GPU compositor, with lavapipe forced through
    `VK_ICD_FILENAMES`, is still to do. That is the setup of the issue.
- With the skip, a VM with no GPU needs the OpenGL path (EGL through
  glvnd, with Mesa's llvmpipe). This is why G3 keeps OpenGL, and why the
  binary needs the system's `libEGL.so.1`. With the skip removed, lavapipe
  is a second path.
- **OpenGL stays (Dan, 2026-11-30).** In the same harness, the OpenGL path
  drew faster: median 2.3 ms against 5.2 ms on lavapipe (§4).
- `headless.sh` sets `VK_ICD_FILENAMES` to lavapipe, and its comment says
  that the harness renders with lavapipe. That is wrong. The harness log
  shows that EGL fails on dri2 first. Which software path then draws is
  not confirmed. `scripts/gui-harness.sh` (2026-11-30) has the correct
  comment. It takes glvnd and Mesa from Nix, not from the host.

## 4. Speed and memory

Measured with `S8_STATS=1` in the headless harness (sway with pixman, no
GPU), 27 keys, 2026-11-30:

| Key to screen | Screen to frame | Key to frame: median | p90 | max |
|---|---|---|---|---|
| 63–137 µs | 1.7–31.8 ms | 2.3 ms | 3.7 ms | 31.9 ms |

- "Key to screen" is the time from the key to the first new screen from
  the local session. "Screen to frame" is Gio's draw.
- The one 31.9 ms frame is not explained. The others are under 8.2 ms.
- Memory after start: Go heap 10–15 MB after a GC. Process anonymous
  memory 72 MB. File-backed memory 119 MB (the C libraries and the GL
  driver).
- At start, Gio parses the fonts and scans the system fonts for fallback.
  The garbage from this stays in the process for minutes. The spike calls
  `debug.FreeOSMemory()` once after the first frame. Keep this.

## 5. Keys and input

- A printable key with no Ctrl or Alt comes as a `key.EditEvent`. A key
  with Ctrl, Alt or Super comes only as a `key.Event`
  (`app/internal/xkb/xkb_unix.go:194`). Thus moseygui makes the bytes for
  those keys itself.
- Dead keys and compose work. xkbcommon's compose table comes from the
  locale (`xkb_unix.go:83–88`).
- IME uses `zwp_text_input_v3`. A widget that is not `widget.Editor` must
  run `key.SoftKeyboardCmd{Show: true}` to open the text input. It must
  also keep its own text and answer with `key.SnippetCmd` and
  `key.SelectionCmd`. The spike does neither, so the IME does not work in
  it yet.
- The spike's `keyBytes` covers the main xterm keys only. It has no F1–F12,
  no Insert, and no modifier codes on the arrows and other keys (for
  example `ESC[1;5D` for Ctrl+Left). Write the key encoder again as a
  tested package. Do not copy the spike's.
- When the session does not read, the spike drops a key and logs it. That
  is a fault. The client stops reading on purpose: input flow control
  (`docs/spec/ssp.md` §10.1) pauses it while 64 KiB of input waits on the
  server. Under a terminal, the keys then wait in the pty. moseygui must
  do the same: queue the keys, and never drop one (Dan, 2026-11-30).

### 5.1 The harness loses keys

In the smoke run, `printf` arrived as `rintf`, and `exit` arrived as `xit`.
The key log (`S8_KEYLOG=1`) shows the cause for `exit`:

- Each `wtype` call makes a new virtual keyboard.
- Sway then takes the keyboard focus from the window and gives it back.
- A key that arrives in that gap does not reach Gio.

This is a fault in the harness, not proof of a fault in moseygui. The
loss of the `p` in `printf` has a different cause: Gio sent its
`EditEvent`. That cause is not found. Before an agent uses the harness to
check typed input, send all keys of one step through one `wtype` call, and
find the lost `p`.

**Found and fixed on 2026-11-30 (GO6).** The harness is now
`scripts/gui-harness.sh`, and `scripts/gui-smoke.sh` is its smoke test.
`WAYLAND_DEBUG=1` and a Gio build with debug logs showed two causes:

1. **The seat has no keyboard between `wtype` calls.** Headless sway has
   no keyboard of its own. Each `wtype` call adds a virtual keyboard to
   the seat and removes it at its end. A client makes its `wl_keyboard`
   only when the seat says that it has a keyboard. Sway sends the first
   keys of a call before that, so they go nowhere. In one test, moseygui
   got `wl_keyboard` 57 ms after the call started, and the whole call
   was lost. This is also why the focus moved between calls.
   *Fix (harness):* one virtual keyboard (`wtype -s 3600000`) lives for
   the whole run, so the seat's keyboard never changes.
2. **Gio drops the keys that come with the window's first focus.** In
   the first frame, Gio's router drops the focus of the input handler
   (the handler is not "visible" in that frame; the reason is not
   found). moseygui takes the focus again in its next frame. But the
   next frame often comes only when sway maps and focuses the window,
   and that `wl_keyboard.enter` can come in one batch with the first
   keys. Gio then has no focused handler for those keys, and drops the
   `key.Event` and the `EditEvent`. The smoke test lost the `e` of
   `echo` in this way in 2 of 10 runs, and `ec` in a third.
   *Fix (harness):* the key log (`MOSEYGUI_KEYLOG=1`) writes
   `keys ready=true` after a frame with the focus on the window and on
   the handler. The smoke test waits for it before it types.

With both fixes, 20 of 20 smoke runs passed. The test also waits, on
`MOSEYGUI_SCREEN`, for the prompt before it types and for the output
after Enter. It never waits for a fixed time.

The `p` of `printf` was the first key of the first call, as cause 2's
lost keys are. The S8 log said that Gio sent the `EditEvent` for it;
cause 2 does not send one. The spike was not run again, so that log is
not checked.

Cause 2 can also touch a user: a key that comes in the same moment as
the window's first focus is lost. This is open (§9).

The first CI run found one more fault, not in the keys. bash starts a
background job with SIGINT ignored. moseygui, the server roles and the
session's shell all kept that, so Ctrl+C did not stop `cat` under dash.
The smoke test now starts moseygui with `env --default-signal=INT`. On
macOS, `internal/spawn` gives the shell every signal at its default; on
Linux nothing does. This is open (§9).

## 6. What Gio does not give

Checked in the source of gioui.org v0.10.3:

| Feature (plan §3) | In Gio | Work |
|---|---|---|
| Wayland primary selection (GO1) | No. No `primary_selection` in `app/os_wayland.go`. The clipboard command has no target field. | Fork: bind the protocol, as the clipboard code does. Approximately 200–300 lines. |
| File drop | No. `gio_onDataDeviceDrop`, `Motion` and `Leave` are empty (`os_wayland.go:756–774`). | Fork: accept `text/uri-list`, read it on drop. |
| Own title bar | Partly. `app.Decorated(false)`, move and resize work. Gio never calls `zxdg_toplevel_decoration_v1_set_mode`. A compositor can draw its own bar too. | Fork: one call. |
| Wheel steps | Partly. Gio counts the steps but gives only a float distance. | moseygui: turn the distance into steps. |
| Double and triple click | Yes, through `gesture.Click`, with a fixed 200 ms window. | moseygui: maybe its own counter. |
| Middle and right click | Yes. | None. |

The first three need a fork of Gio. With moseygui in its own Go module,
the fork is one `replace` line that does not touch `mosey`.

Gio main (commit 140e82ce989e, 2026-11-30) changes this table:

- It calls `zxdg_toplevel_decoration_v1_set_mode` when the `Decorated`
  option changes. If it also does so for a window that starts with
  `Decorated(false)` is not confirmed.
- It has a file drop event (`input.DropEvent`, `text/uri-list`) on macOS
  and Windows. The Wayland drop handlers are still empty.
- It has no primary selection. Its clipboard change is a `Sensitive` flag.
- It adds `app.StartForeground`, an Android foreground service. That is
  relevant to S9's background networking.

## 7. macOS: can one cgo binary run the server roles? (GO2)

Read-only research, not run on a Mac:

- The darwin sandbox, the spawner and the pty code call libSystem through
  `cgo_import_dynamic`. This works with cgo on or off. Only Linux uses
  `AllThreadsSyscall`.
- Seatbelt's `sandbox_init` applies to the whole process, not to one
  thread.
- zig 0.16.0's `libSystem.tbd` exports all six symbols that mosey imports,
  including the private `posix_spawnattr_setjetsam_ext`.
- The risk: Gio links AppKit, QuartzCore and Metal, and runs
  `gio_init` at package start in every role. The framework pages count
  against emu's jetsam memory limit. Later framework work can hit the
  sandbox's deny rules.

**Verdict: confirmed on 2026-11-30** (commit ae080d9). The macOS CI job
and dan-mac run the sandbox, server and spawn tests with cgo on. The test
binary links the three frameworks and starts as Gio does
(`internal/testkit/guiload`). proto and emu pass every sandbox refusal check, and
the jetsam kill works. The frameworks add about 2.4 MiB to each role
(`ru_maxrss`).

One trap: `mise.toml` sets `CGO_ENABLED=0` inside `mise exec`. A cgo step
must use `mise exec -- env CGO_ENABLED=1`, and check that the cgo package
was built. Otherwise it tests with cgo off and reports no error.

## 8. What to port, and what not

Port by writing again, in production code:

- The frontend shape: one type that is the `terminal.Terminal` and the
  `client.Painter`. The session code needs no change.
- The cell drawing: rows as runs of one style; a wide or non-ASCII cell as
  a run of its own at its column, so that a fallback font cannot move the
  cells after it; cell edges rounded so that neighbours meet.
- The font embed, and `FreeOSMemory` after the first frame.
- `build.sh`'s glibc and NEEDED checks, as a CI step.

Do not port:

- `keyBytes` (§5): write it again with tests.
- The debug switches `S8_DUMP` and `S8_HEAPPROFILE`. Keep only a key log,
  for the input freeze (GO3) if it comes back.

## 9. Open

- Why Gio's router drops the input handler's focus in the first frame,
  so that keys that come with the window's first focus are lost (§5.1,
  cause 2). Fix it in the Gio fork (G14). **Found and fixed on
  2026-12-01** (GO7, fork commit adc3c566): while Gio made the EGL
  context, a new frame event reset the first frame's ops.
- On Linux, a local session's shell keeps a SIGINT that was ignored when
  mosey started (§5.1). Set every signal to its default for the shell,
  as `internal/spawn` does on macOS.
- The cause of the 31.9 ms frame (§4).
- Which software path draws in the headless harness (§3).
- Missing CJK glyphs on NixOS (GO4): the font fallback showed boxes.
