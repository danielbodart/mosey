# Dependencies

mosey depends on the Go standard library and `golang.org/x/*`, and on
anything else only if it earns its place (D19). Every direct dependency is
here with the reason, and so is any gap in what we know about it. Never
write our own crypto primitives or terminal emulator.

Versions are pinned in `go.mod` and `go.sum`; a bump is a commit of its
own that says why.

## Direct

### `tuios.dev/vt` v0.3.2 (MIT)

The server's terminal emulator (D23), behind mosey's own `emu.Emulator`
interface so it can be replaced or forked.

- **Why it, from S2:** the only pure-Go candidate with no fuzz finding (two
  20-minute runs); it matches libghostty, read directly, on 36 of 36 core
  vttest screens; it has the richest API for D9 (cells with clusters,
  modes, title, OSC 52 and OSC 8 hooks, a non-blocking bounded reply
  queue, a full-state snapshot); and no crash, hang or unbounded growth
  from hostile input at 80x24 apart from OSC 8 link storage.
- **What we add around it, because it lacks it:** the window clamp
  (1000x500), a scrollback budget in cells rather than lines, a 512 MiB
  memory cgroup on the emu process (its link storage is unbounded), and the
  D9 allow-list on its titles and links (it passes C1 and DEL in titles).
- **Risk:** young (weeks old at S2) and mostly one author. If upstream
  stalls, fork it (D23). Upstream contributions are listed in
  `docs/spikes/s2-terminal/FINDINGS.md`.
- **Its own dependencies** (indirect in `go.mod`): charmbracelet's
  colorprofile, term, termios and x/windows (ultraviolet's; off Windows it
  is only a table of virtual-key constants); clipperhouse's
  displaywidth and uax29; rivo/uniseg; mattn/go-runewidth;
  lucasb-eyer/go-colorful; muesli/cancelreader; xo/terminfo;
  and golang.org/x/sync (ultraviolet's errgroup).
- **Named directly, at the versions tuios pins:**
  `github.com/charmbracelet/ultraviolet`,
  `github.com/charmbracelet/x/ansi` and `tuios.dev/progstatus`. tuios' API
  hands back their types (`uv.Cell`, `ansi.Mode`, `ansi.BasicColor`,
  `progstatus.Event` for OSC 7501, `docs/spec/screen.md` §4.11), so
  `internal/emu`, which
  translates tuios' cells into `screen.Grid`, has to name them. They add
  no code that tuios does not already bring, and only the emu role uses
  them: the client's path must not (D9), which `internal/client`'s and
  `internal/render`'s import tests check.
- **`go.mitchellh.com/libghostty`** is the oracle (D23): libghostty-vt
  read directly, with no tuios code in the path, compared with tuios on
  the committed recordings by `internal/emu/oracle_test.go`. It is Zig
  called through cgo, so that test is behind the `ghostty` build tag and
  runs locally only (its header says how); CI builds with
  `CGO_ENABLED=0` (D1), and neither binary compiles it in (`go list -deps
  ./cmd/...` does not list it). It is a direct requirement in `go.mod`
  only because that test imports it.

### `golang.org/x/crypto` v0.60.0

ChaCha20-Poly1305, the packet AEAD (D20). The standard library has it only
internally. Audited by Trail of Bits in 2025 with the rest of Go's crypto.

mosey also uses its SSH packages, client side only. The agent slice (D25,
`agent.md` §2) uses two of them to check the session-bind before it
replays it:

- **`golang.org/x/crypto/ssh`**: `ParsePublicKey`, `Unmarshal` and
  `PublicKey.Verify`, in `internal/agent`'s `ParseBind`, to parse the
  host key and signature in the session-bind and verify the signature
  over the session id. mosey's own SSH builds the frame (`NewBind`) from
  the far host's key and its signature from the key exchange, so they
  are attacker-reachable input. `internal/sshclient` bounds and fuzzes
  the key exchange reader (`kextap.go`) first. Writing
  our own SSH key and signature parsing would be our own crypto (D19).
  `internal/client` names its `PublicKey` type and fingerprints a key for
  messages.
- **`golang.org/x/crypto/ssh/knownhosts`**: `New`, `Normalize` and its
  `KeyError` and `RevokedError`, in `internal/agent`'s pin, to check the
  bind's host key against the user's `known_hosts` files, the ones the
  ssh config names, so a bind is replayed only for a host the connection
  trusted. It reads local files the user owns, not the network.
- **`golang.org/x/crypto/ssh` client and `ssh/agent` client**: mosey's
  own SSH (`internal/sshclient`, `docs/spec/ssh.md` §4). It is the only
  SSH since 2026-12-03 (D6, amended).

None of these packages was in the scope of the 2025 audit above, which covered
the standard library's crypto; they are maintained by the Go team in the
same module. The `ssh` server is never called outside tests. The agent
protocol that mosey relays is opaque bytes, never parsed by these
packages.

**New and unaudited in v0.60.0:** the post-quantum composite signature
`ssh-mldsa44-ed25519` (ML-DSA-44 with Ed25519) and its certificate,
`ssh-mldsa44-ed25519-cert` [draft-ietf-sshm-composite-sigs-01]. mosey
uses it for host keys and user keys (`ssh.md` §4.3, §5.2). The code is
new in this release (tagged 2026-12-04), and no audit covers it. The
draft is not yet an RFC, so the wire format can change. It matches
OpenSSH 10.6p2: a test logs in to a real sshd with keys of this type
from OpenSSH's `ssh-keygen`. The ML-DSA itself is the standard library's
`crypto/mldsa`. x/crypto builds it only with Go 1.27 or later and not
in the `fips140v1.0` mode; mosey builds with Go 1.27. Revisit when the
draft becomes an RFC, and include it in the external security review
before 1.0 (PLAN §6.5).

The key exchange is `mlkem768x25519-sha256` only (`ssh.md` §4.2). Its
ML-KEM is the standard library's `crypto/mlkem`.

### `golang.org/x/sys` v0.50.0

Landlock, seccomp, `PR_SET_DUMPABLE`, SCM_RIGHTS and the pty ioctls (D22).
Landlock is used through it directly, about 150 lines, with no go-landlock
dependency (S4).

The Windows client uses `golang.org/x/sys/windows` (D10 as amended
2026-12-24) for these:

- Console modes and code pages: raw mode, VT processing and UTF-8.
- Console input records: the count, the flush, and `ReadConsoleInputW`
  from the system `kernel32.dll`.
- Events and waits: the stop event of the console input.
- `CreateFile`: the console handles, the agent's named pipe, and the
  client log with `FILE_SHARE_DELETE`.

### `golang.org/x/term` v0.48.0

Raw mode and window size for the client's own terminal, on Linux and macOS.
The Windows terminal does not use it: `term.MakeRaw` turns off window
input, which the client needs for size changes. It uses
`golang.org/x/sys/windows`.

### `golang.org/x/text` v0.44.0

In the static `mosey`, only `golang.org/x/text/width`: Unicode's East Asian Width property, which
prediction needs to know how many cells a typed character takes before
the server says (D12, `docs/spec/prediction.md` §10). The client path may
depend on nothing outside the standard library and `golang.org/x/*`
(D9, `internal/client`'s import test), so tuios' own width code is out of
reach there, and writing a Unicode table ourselves would be a table to
keep in step by hand. `internal/emu`'s
`TestPredictionWidthsAgreeWithTheEmulator` checks every code point the
client predicts against the server's emulator: they agree on all 152,580.

moseygui also uses `golang.org/x/text/number`, `currency`,
`feature/plural` and `language` (B10 in
`docs/plans/base-catalog-and-themes.md`), for A2UI's `formatNumber`,
`formatCurrency` and `pluralize` (`internal/gui/checks`). They give
CLDR's digits, decimal and group marks, grouping sizes, currency symbols
and plural rules for each locale. These are tables that we would
otherwise keep in step with CLDR by hand. AGENTS.md prefers
`golang.org/x/*`. `formatDate` does not use `x/text`: v0.44.0 has CLDR
date tables in `x/text/date`, but no exported API for them.
The static `mosey` does not link these packages. Its four release
binaries for linux/amd64, linux/arm64, darwin/arm64 and windows/amd64
are byte for byte the same with and without them.
The growth of moseygui, measured on 2026-12-29 as the release scripts
build it (`-s -w`, `scripts/build-gui.sh` and `scripts/build.sh`):

| moseygui | Before | After | Growth |
|---|---|---|---|
| linux/amd64 | 23,927,032 | 24,239,280 | +305 KiB (1.31%) |
| windows/amd64 | 18,553,344 | 18,834,432 | +274 KiB (1.52%) |
| windows/arm64 | 16,865,280 | 17,131,520 | +260 KiB (1.58%) |

The scripts do not build moseygui for linux/arm64 or darwin here. A
small program that calls the four functions grows by 256 KiB on
linux/arm64 and 296 KiB on darwin/arm64.

The version is the one `golang.org/x/crypto` v0.59.0 already required,
and v0.60.0 requires the same.
Naming it directly brings its own `go.mod` into the graph, which moved
the indirect `golang.org/x/sync` from v0.22.0 to v0.25.0 (ultraviolet's
`errgroup`, emu role only).

## moseygui's module only (`cmd/moseygui/go.mod`)

`cmd/moseygui` is a Go module of its own, so nothing here is in the root
`go.mod`, and the static `mosey` does not link any of it (G2 in
`docs/plans/gui-and-platforms.md`).

### `gioui.org`, from the fork `github.com/danielbodart/gio` (Unlicense or MIT)

The GUI toolkit (G12, locked by Dan on 2026-11-30): the window, keys with
an IME, the clipboard and text drawing, on Wayland, macOS, Windows and
Android.

- **Why it, from S8:** pure Go on Windows, native on Wayland, and the IME
  edit model that Android swipe needs. Fyne, Ebitengine, GTK4 with VTE, a
  web view and Rust were each worse on one of these. A key reached the
  frame in a median of 2.3 ms with software rendering
  (`docs/spikes/s8-gio/FINDINGS.md`).
- **Why a fork (G14):** Gio lacks the Wayland primary selection and file
  drop, and it skipped Mesa's software Vulkan. On Wayland it lost the
  first frame, and with it the keys of the window's first focus (GO7),
  and it did not ask for client-side decorations at window creation.
  The fork is Gio main with mosey's patches on its `mosey` branch. Its module path stays
  `gioui.org`, so each patch applies to Gio as it is. Each patch also
  goes upstream, by email to Gio's sr.ht list.
- **It needs cgo** on Linux (Wayland, xkbcommon, EGL) and macOS (AppKit,
  Metal). On Linux the C libraries are static archives inside the binary
  (`nix/gui-build.nix`), so the binary needs only `libc.so.6` and
  `libEGL.so.1`.
- **Risk:** one main maintainer. mosey uses a thin part of Gio, behind
  the `app.Frontend` and `client.Painter` seam, and the logic is in
  `internal/gui`, so the layer can be replaced.
- **Its own dependencies** (indirect): `gioui.org/shader`,
  `github.com/go-text/typesetting` (text shaping),
  `github.com/godbus/dbus/v5` (desktop settings on Linux),
  `golang.org/x/exp/shiny` and `golang.org/x/image`.

### `github.com/godbus/dbus/v5` (BSD-2-Clause)

The D-Bus client. moseygui reads GNOME's window button layout and cursor
blink settings from the XDG settings portal on the session bus, and
watches them for changes (§3.1 and §3.6 of
`docs/plans/gui-and-platforms.md`, `cmd/moseygui/settings_linux.go`).

It is also the AT-SPI bridge's D-Bus library [D: Dan, 2026-12-27,
option a]: moseygui gives its windows to screen readers on the
accessibility bus (`docs/spec/accessibility.md`,
`cmd/moseygui/internal/atspibus`). The bridge exports objects, so it
uses godbus's server side too: a `Handler` of its own, and an
`ArgumentDecoder` that checks each call's signature before godbus stores
an argument.

- **Size:** the bridge, with its model, added 186 KiB to the linux/amd64
  release binary of moseygui (22,650,264 to 22,841,216 bytes, `scripts/build-gui.sh`,
  2026-12-27). godbus was in the binary before.
- **Not in mosey:** the bridge is in moseygui's module. The root module
  and the static `mosey` do not have godbus (`go list -deps ./cmd/mosey`).
  The model, `internal/gui/atspi`, has no D-Bus in it.
- **gokit's dbusx:** its patterns are followed (signals in order, a
  signal's body checked before it is read, a fake bus for the tests), not
  imported. Its helpers are a few lines, and its module would move
  godbus to a version that Gio does not pin. Its `dbustest` answers calls
  but does not route them between clients, and the bridge's tests need a
  registry and a reader beside the bridge. So the tests have a fake bus
  of their own, in the shape of `dbustest`.

- **Why it:** Gio already needs it on Linux, at the same version, so
  using it directly adds nothing to the binary or to `go.sum`. Only the
  `// indirect` mark goes. A D-Bus client of our own would be a protocol
  to keep in step by hand.
- **Linux only:** the portal is a Linux desktop's. On other platforms
  the window keeps GNOME's defaults.

### JetBrains Mono 2.304 (SIL OFL 1.1)

Not a Go module: the font, inside the binary (G6), from nixpkgs'
`jetbrains-mono`. Its four static styles and `OFL.txt` are in
`cmd/moseygui/fonts/`. A release carries `OFL.txt`.

### Material Symbols (Apache License 2.0)

Not a Go module: the built-in icon set, inside `moseygui` as path data
(B11 in `docs/plans/base-catalog-and-themes.md`).

- **Source:** <https://github.com/google/material-design-icons>, commit
  `10ecc14790612ca8fd164e3f4ffe9c16fc50d5b7` (2026-10-23). The files
  are `symbols/web/<name>/materialsymbolsoutlined/<name>_fill1_24px.svg`
  (and `<name>_24px.svg` for the two outlines).
- **What:** one icon for each of the 59 names of A2UI v1.0's `Icon`,
  11,519 bytes of path data in `internal/gui/icons/material.go`.
- **Licence:** Apache License 2.0, as mosey's own (D2). The
  repository's `LICENSE` is in `internal/gui/icons/LICENSE`. A release
  carries it as `MaterialSymbols-LICENSE.txt`. The repository has no
  `NOTICE` file.
- **Regenerate:** `scripts/material-symbols.sh`. It fetches the files
  over HTTPS into a new, empty directory. `scripts/material-symbols.py`
  reads them with `python3 -I`, and refuses a file that is not in the
  form of Google's files. To move to a new commit, change the commit in
  the script and here.
- **Why it:** no font and no Go module. A native look can choose
  another set with the theme's `icon.set`.

## In the standard library, with a known gap

### `crypto/hpke`: X-Wing (ML-KEM-768 + X25519)

The handshake's and rekey's KEM (D20), used as a plain KEM.

**Audit gap:** `crypto/hpke` was not covered by Trail of Bits' 2025 audit
of Go's cryptography (go.dev/blog/tob-crypto-audit). Its X-Wing combiner is
the Go team's code. The alternative, composing the combiner ourselves from
the audited `crypto/mlkem` and `crypto/ecdh` with `crypto/sha3`, would be
writing our own crypto (D19). So we use `crypto/hpke`, record the gap here,
and include it in the external security review before 1.0 (PLAN §6.5).
Revisit if Go's next audit leaves it out again.

Also: its private keys cannot be erased on demand. On linux release builds
`GOEXPERIMENT=runtimesecret` with `runtime/secret.Do` closes that (S1 §3.2,
0/20 residue against 20/20); elsewhere forward secrecy holds only once the
GC reuses the memory.

## Test-only, not in go.mod

- **OpenSSH `sshd`** for the end-to-end bootstrap test: a throwaway
  unprivileged instance on loopback, skipped when absent.
- **Mahimahi cellular traces** (GPL-3.0 data): fetched at test time by
  `netsim.MahimahiTrace`, from the Mahimahi repository at a pinned commit
  and checked against pinned SHA-256s, into the user's cache directory
  (`mosey-netsim/`), never into the repository; tests that need them skip
  when they cannot be had. `MOSEY_MAHIMAHI_FETCH=0` stops the fetch and
  `MOSEY_MAHIMAHI_DIR` points at a directory that already has them.
  Whether CI may fetch them is Dan's call (S5 §9, Q6); until he says no,
  it does.
- **A2UI v1.0 JSON schemas** (Copyright Google LLC, Apache-2.0): copied
  unchanged into `internal/ui/a2ui/testdata/a2ui/` from
  `github.com/a2ui-project/a2ui`, `specification/v1_0/json`, at commit
  `aaf3b14ece0688a1818bd968cf2991ed85899d8e`. Tests check mosey's A2UI
  lines against them (`ui.md` §5.4). Data only: no binary contains them.
  A2UI has no `NOTICE` file. The `README` there gives the source and a
  SHA-256 for each file.
