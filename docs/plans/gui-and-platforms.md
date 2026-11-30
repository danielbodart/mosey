# mosey GUI and platforms: plan

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Written on 2026-11-30, from spike S8 and a design session with Dan. §2
lists what Dan decided. Do not reopen it without asking Dan. §8 lists what
is still open.

---

## 1. Goal

mosey gets its own terminal window, built with [Gio](https://gioui.org).
The same app runs on Linux, Windows, macOS and Android, and later on iOS.
On Linux it replaces GNOME Terminal and the kgx patches in nix-config. On
Android it replaces Termux, and it keeps the SSH key in the phone's secure
chip.

Spike S8 (`spikes/s8-gio`) showed that this works on Linux. A real mosey
session drew in a Gio window, with JetBrains Mono and the Dracula colours,
under 2.4 ms from key to frame with software rendering.

## 2. Decisions

| # | Decision | Why |
|---|---|---|
| G1 | **Binary shape.** Linux: `mosey` stays static (client and server). `moseygui`, one word, is a separate binary that holds the window. Both can be installed side by side. Windows and macOS: one binary. Android and iOS: one app, with the client in the app's process. | On Linux, the static `mosey` is the fallback if the GUI build has a problem. On the other platforms, no binary is static anyway. |
| G2 | **D1 amended: cgo is allowed in `cmd/moseygui` only.** It is built with `zig cc` (zig 0.16). A CI check makes sure that no other package uses cgo. Gio goes into `DEPENDENCIES.md`. | Gio needs C on Linux (Wayland, xkbcommon, EGL) and on macOS (AppKit, Metal). `mosey` stays pure Go and static. |
| G3 | **Linux target.** glibc 2.39 or newer. Wayland only. OpenGL and Vulkan. wayland-client, wayland-cursor, xkbcommon and libffi are static archives inside the binary. The binary needs only `libc.so.6` and `libEGL.so.1` from the system. It must run in a VM with software rendering. | Every newest LTS desktop is Wayland with glibc 2.39 or newer. Gio skips Mesa's software Vulkan (lavapipe), so VMs need the OpenGL path (llvmpipe). |
| G4 | **moseygui runs no server roles itself.** For a local session, it runs the static `mosey` next to it as the server. For an upload (D7), it sends the static `mosey` of the same version, never itself. | Go's `syscall.AllThreadsSyscall` returns ENOTSUP when cgo is on. The sandbox needs it, and it fails closed. |
| G5 | **No duplicated code.** The command is the package `internal/app`, which `cmd/mosey` and `cmd/moseygui` both call. The GUI gives its own `app.Frontend`, which returns a `terminal.Terminal` and a `client.Painter`. | Done in commits ed7b4e7 and a9fef20. |
| G6 | **JetBrains Mono and Dracula, built in.** No font or colour choice in v1. A release includes the font's `OFL.txt`. | Dan's standard. Choice comes later (§4). |
| G7 | **The client's colours go to the server.** When it attaches, the client sends its foreground, background and 16 colours. emu uses them to answer OSC 10 and 11 (and OSC 4). This is an addition in the current protocol number. | vim and other programs ask the terminal for its colours to choose a light or dark scheme. |
| G8 | **Closing a window detaches the session.** With `-close-if-idle`, it ends an idle session, as `mosey` does today. When the shell exits, the window closes. | The same as GNOME Terminal with `mosey -new -close-if-idle` today. |
| G9 | **The command line is the same as `mosey`.** `moseygui [HOST] [COMMAND]`, with `-s`, `-new`, `-list` and the other flags. On Linux, the desktop entry runs `moseygui` directly, so v1 needs no detection. On Windows and macOS, the one binary opens a window only on a specific launch signal: on Windows, it owns its console (`GetConsoleProcessList` returns 1); on macOS, LaunchServices started it from the app bundle. "stdin is not a tty" alone is never the signal. | One tool to learn. A script, cron, a pipe, `mosey HOST CMD < file` and `ssh HOST mosey --serve` all run with no terminal, and none of them must open a window. |
| G13 | **Two stages on each platform (Dan, 2026-11-30).** First the terminal client works in the platform's own terminal: GNOME Terminal, Terminal.app or iTerm2, Windows Terminal, Termux. Then moseygui adds the extended features (§3). The terminal client stays fully supported after moseygui arrives. iOS has no stage 1, because an iOS app cannot run another program's binary. State on 2026-11-30: stage 1 is done on Linux, macOS and Android (Termux). | A bug in stage 1 is in the client or the network code. A bug that appears only in stage 2 is in the GUI. The terminal client is the fallback on every platform, as the static `mosey` is on Linux (G1). |
| G12 | **Gio is the GUI toolkit (locked by Dan, 2026-11-30).** | A terminal needs only a window, keys with IME, the clipboard and fast text. Gio is pure Go on Windows, native on Wayland, and gives the IME edit model that Android swipe needs (§4). Fyne, Ebitengine, GTK4 with VTE, a web view, and Rust were each worse on one of these. The risk is one main maintainer: mosey uses only a thin part of Gio, behind the `Frontend` and `Painter` seam, so the layer can be replaced or forked. |
| G10 | **Side by side first.** moseygui gets its own shortcut. Super+T, the search provider and the kgx patches stay until Dan chooses to switch. Then the kgx patches go. | moseygui must prove itself in daily use first. |
| G11 | **Tabs come in v2.** | Parked by Dan. A session picker comes with them. |

## 3. moseygui v1

All the features in `docs/desktop.md` must work in moseygui, as they do in
GNOME Terminal today. That includes a new window in the same directory or
on the same host.

### 3.1 Title bar

- **Two lines,** as in GNOME Console. The top line is the title that the
  program sets. The second line is the directory, from OSC 7. In a
  container, the second line is `name · ~/path`, with the container name
  from the OSC 666 mark.
- **The bar colour** follows the kgx patches and the
  terminal indicator design: one colour for what has the keyboard now, by
  this priority: root, then container, then remote, then local.
  - Root is red, container is blue, remote is purple, and local is
    Adwaita's dark grey.
  - Console makes each colour from an Adwaita accent colour. In dark mode,
    it sets the OKLCH lightness to 0.32 and the chroma to 32% of the
    accent's chroma. moseygui uses the same rule.
- **The facts** come from the screen state that the server sends today:
  `Title`, `Cwd`, `Container`, `Root` and `FarRemote`. The client knows
  "remote" itself. No protocol change is necessary.

### 3.2 Scrollback

- moseygui keeps its own history. It adds each line from the screen
  state's `History` once, by number, as the terminal client prints it
  into the local terminal today (`screen.md` §2.5 and §8.7).
- The mouse wheel and Shift+Page Up and Page Down scroll. New output
  goes back to the bottom.
- **Search:** Ctrl+Shift+F finds text in the history and on the screen.

### 3.3 Selection and paste

- Drag selects text. A double-click selects a word. A triple-click
  selects a line.
- Ctrl+Shift+C copies. Ctrl+Shift+V pastes. A paste uses bracketed paste
  when the program asks for it.
- **Primary selection.** A selection also goes to the Wayland primary
  selection. A middle-click pastes it. The clipboard does not change.
- **Right-click menu:** Copy, Paste, and Open link when the pointer is on
  a link.

### 3.4 Mouse

- Mouse reporting is off by default. In a plain shell, the mouse selects
  text.
- It is on only while the program asks for it. The screen state's
  `Modes.Mouse` and `Modes.MouseEncoding` say which events and which
  format. When the program exits, it goes off again.
- Shift+click and Shift+drag always select text, also while a program
  gets the mouse.

### 3.5 Keys

- moseygui sends xterm key sequences by default.
- **Kitty keyboard protocol:** while the program asks for it
  (`Modes.KittyKeyboard`), moseygui sends kitty key codes. Then Claude
  Code and other programs get Shift+Enter and Ctrl+Enter.
- IME and compose keys work, through Wayland text-input-v3.

### 3.6 Other v1 features

- **Links:** Ctrl+click opens a URL. OSC 8 hyperlinks also work.
- **Font zoom:** Ctrl+plus, Ctrl+minus and Ctrl+0. The font stays
  JetBrains Mono.
- **File drop:** drag a file onto the window to paste its path.
- **Desktop entry:** a `.desktop` file and an icon. The search provider
  can open moseygui after the switch (G10).

### 3.7 Deferred

| Feature | When |
|---|---|
| Tabs and a session picker | v2 |
| Bell flash in the header | later |
| A notification when a long command ends | later |
| Font and colour choice, and a configuration file | later |
| Images (sixel, kitty graphics) | later |
| On Linux, `mosey` hands over to `moseygui` when the desktop starts it. It needs a strict rule: never in server mode, never with a command or a listing flag, and only in a graphical session (`WAYLAND_DISPLAY` set) with no tty on stdin, stdout or stderr. | after v1 (Dan: "maybe this isn't for V one") |
| `mosey` downloads `moseygui` when it is missing | after O16 (release signature check) |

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
  `Host` (several patterns), `HostName` (with `%h`), `User`,
  `IdentityFile`, `IdentitiesOnly`, `ForwardAgent`, `ConnectTimeout`,
  `StrictHostKeyChecking`, `UserKnownHostsFile`, the system known hosts,
  and `ProxyCommand` (with `%h` and `%p`).
- **Parser.** Check `github.com/kevinburke/ssh_config` (MIT, used by
  go-git). Write our own if it does not fit. The config is the user's
  own file, so it is not attacker input. It gets a fuzz target anyway.
  `known_hosts` and the host key are attacker input.
- **ProxyCommand on Android.** The wake-on-LAN host uses it, and Android
  has no shell for it. That host needs another way.
- **Behaviour.** The same as `ssh -A` today: agent forwarding, pinned
  host keys, and no prompt to accept a new key.

## 6. Windows

### 6.1 The client: no spike

The client comes in two stages (Dan, 2026-11-30):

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
- **SSH.** Use Go SSH (S10), not `ssh.exe`. The Windows OpenSSH client is
  an optional feature, and its agent service is off by default.
- **The GUI.** Gio is pure Go on Windows, so the GUI has none of the
  console problems. On Windows, moseygui may be the easier client.
- **Console or window (G9).** The binary is a console program. If it
  owns its console (`GetConsoleProcessList` returns 1), Explorer started
  it, so it closes the console and opens the window. A script or a pipe
  from a shell shares the shell's console, so it never opens a window.
  Check if a Windows 11 manifest setting can stop the console flash.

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

1. Write `docs/spikes/s8-gio/FINDINGS.md`, and commit the spike.
2. moseygui v1 on Linux, in slices on trunk, each one green:
   1. `cmd/moseygui`, its CI build (zig, the static archives, the glibc
      and NEEDED checks), and its release asset and Nix package.
   2. The title bar and its colours.
   3. Scrollback and search.
   4. Selection, clipboard, primary selection and the right-click menu.
   5. Mouse reporting.
   6. Kitty keys.
   7. Links, font zoom and file drop.
   8. The colours to the server (G7).
   9. The desktop entry, which runs `moseygui` (G9).
3. moseygui on macOS: one binary, built on dan-mac or a macOS runner.
4. S10, SSH in Go.
5. S9, Android.
6. The Windows client: first the terminal client in a Windows Terminal
   profile, then moseygui (§6.1).
7. S12, the Windows server.
8. galley as a Gio app, and iOS when there is a device.

## 8. Open

| # | Question | Current position |
|---|---|---|
| GO1 | Does Gio support the Wayland primary selection? | Not checked. If not, moseygui adds the protocol itself. |
| GO2 | Can a cgo binary on macOS run the sandboxed server roles? macOS uses Seatbelt, not `AllThreadsSyscall`. | Check before G1's one binary on macOS. |
| GO3 | The input freeze of 2026-11-30: a moseygui session stopped taking input from every client, also from `mosey -s`. | Parked by Dan. If it comes back, restart nothing, dump proto first, and log the GUI's resizes and keys. |
| GO4 | Missing CJK glyphs on NixOS: the font fallback showed boxes. | Not found. Check in slice 2.1. |
| GO5 | A pure-Go Linux GUI: Wayland over its own socket protocol, a Go keymap parser in place of xkbcommon, and EGL or Vulkan through `dlopen`. | Research only. Several pure-Go Wayland clients exist. No complete pure-Go xkbcommon was found. |
