# Architecture

The map of mosey as built: which package does what, who owns it, how data
moves between them, and where the interfaces are. Slice 1 was the walking
skeleton that joined the spikes (`mosey host` gives an interactive login
shell end to end); resume and exclusive attach (D8, D26), agent
forwarding (D15, D25), predictive echo (D12), chaff (D11) and auto-upload
(D7) have landed on it since, each through hooks slice 1 reserved, so
none changed a wire format or an interface below it (§7). The versioning
slice (D8 V1) then made the wire and the attach socket stable across
releases, and the simplification of 2026-11-15 (Dan) left one protocol
number per layer (the bootstrap lines, the hello, the greeting), each
checked for equality, no software version anywhere on the wire, and D7
using whatever mosey the host has. Since 2026-11-17 (Dan) the protocol
is open: every element of every format can be skipped by a peer that
does not know it unless it is marked critical, features are advertised
by name in the hello, and each number, all of them 1, names only its
layer's envelope (`versioning.md`). Since 2026-12-06 (Dan) the inside of
each binary element is open too: its known fields, then a tail of later
fields that a receiver skips, and an unknown value in an optional field
means "unknown", never a refusal (`versioning.md` §8).

The interfaces themselves are Go, with doc comments, under `internal/`.
Changing an exported signature another owner calls means agreeing it with
them first and updating this document in the same commit.

PLAN.md §2 (D1–D28) is locked. Where this document cites a decision, the
decision wins.

## 1. Packages and owners

| Package | Job | Runs in | Owner | Interface file |
|---|---|---|---|---|
| `internal/testkit` | The folder for test support that other packages' tests import. Its test is the guard that no non-test file outside it imports it | tests only | **bootstrap-client** (integrator) | `doc.go` |
| `internal/testkit/netsim` | Simulated `net.PacketConn` network under `testing/synctest`: loss, delay, jitter, reordering, MTU, outages, Mahimahi traces, adversary tap (D18) | tests only | **netsim** | `netsim.go`, `link.go`, `trace.go`, `profile.go` |
| `internal/wire` | The size limits every layer is built to (D5), and the padding rule SSP and channel frames share (O12: `PadFloor`, `Padme`, `PaddedLen`) | everywhere | **crypto-transport** | `wire.go`, `pad.go` |
| `internal/replay` | RFC 6479 anti-replay window, check and commit separate | proto, client | **crypto-transport** | `replay.go` |
| `internal/handshake` | B3 handshake, one-shot X-Wing keys, credential store, hello, hybrid rekey (D20) | proto, client | **crypto-transport** | `doc.go`, `key.go`, `credential.go`, `hello.go`, `handshake.go`, `rekey.go` |
| `internal/transport` | Sealed frames over UDP: handshake driving, AEAD, replay, rekey with split INIT, path validation and anti-amplification (D21), exclusive attach (D26), replies from the address each datagram came to (`transport.md` §7.3) | proto, client; spawner (`ReportDestinations`) | **crypto-transport** | `doc.go`, `frame.go`, `transport.go` (`End` and the END frame added at integration), `pktinfo_unix.go`, `pktinfo_other.go` |
| `internal/ssp` | Generic State Synchronization Protocol: `State[S]`, `Endpoint`, D11 timing, fragmentation, compression (D24), and the chaff grid that the SSP channels of one connection share (`ssp.md` §9.1, `ui.md` §3.3) | proto, client | **ssp** | `doc.go`, `ssp.go`, `endpoint.go`, `grid.go` |
| `internal/channel` | Reliable, flow-controlled byte streams multiplexed over `transport.KindChannel` frames (D15; `agent.md` §5) | proto, client | **agent** | `doc.go`, `frame.go`, `mux.go`, `stream.go` |
| `internal/agent` | The session-bind, its known_hosts pin, the replay, and the relay (D25; `agent.md` §2–§3). `DialPath` reaches the agent on a unix socket, or on Windows on a named pipe | client, proto | **agent** | `doc.go`, `bind.go`, `pin.go`, `relay.go`, `dial.go`, `pipe_windows.go`, `pipe_other.go` |
| `internal/jump` | G21 slice 1 (`jump.md` §4–§7): the client's jump connection, the `net.Conn` over a `direct-tcp` stream, the flow `PacketConn` over `direct-udp` and its move to a new carrier; proto's side of the two types | client, proto | **jump** | `doc.go`, `carrier.go`, `conn.go`, `flow.go`, `serve.go` |
| `internal/handup` | G21 slice 2 (`jump.md` §11–§13): the `mosey_handup` request and its answers on the session socket's lines (`uisock`, `MaxHandupLine`), the command's wait on A, the `handup` channel's messages, and the client's checks | client, proto | **jump** | `doc.go`, `line.go`, `answer.go`, `ask.go`, `message.go`, `request.go` |
| `internal/userinput` | The client's SSP object on the terminal channel: keystrokes and resizes | proto, client | **ssp** | `userinput.go` |
| `internal/ui/a2ui` | G20 (`ui.md` §4–§7): the UI model, the catalog as a Go table, the checks of A2UI JSON lines, the surfaces, their diff and apply, which write and read the TLV records, and the UI event stream. These are the two SSP objects of the UI channel (`ui.md` §3.1). Imports nothing from the terminal side. Step 22 (d) gives the UI state its TLV diff, and step 22 (e) gives the UI event stream its action event | proto, client | **ui** | `doc.go`, `value.go`, `model.go`, `catalog.go`, `json.go`, `wire.go`, `surface.go`, `event.go` |
| `internal/ui/tlv` | G20 (`ui.md` §4.2): the primitives of the binary form (varints, strings, values, the element reader), under the element rule. Imports nothing | proto, client | **ui** | `doc.go`, `tlv.go` |
| `internal/ui/sessionsui` | G20 (`ui.md` §7.1): the sessions list's shape. proto builds its list from `Message`, and moseygui draws a sessions connection's surface only if `Check` takes it, with no `mosey_keys` (`ui.md` §3.4) | proto, moseygui | **ui** | `doc.go`, `sessionsui.go` |
| `internal/ui/hop` | G20 (`ui.md` §8): the hop chain of a surface and its records | proto, client | **ui** | `doc.go`, `hop.go` |
| `internal/uisock` | G20 (`ui.md` §5): the session socket's line reader, envelope and error line, which `handup` and `ui/a2ui` share | proto, client | **ui** | `doc.go`, `line.go` |
| `internal/screen` | The server's SSP object: `Grid`, the diff format (O11), the D9/D27 allow-list, the D23 bounds | proto, emu, client | **screen** | `doc.go`, `grid.go`, `diff.go`, `allow.go` |
| `internal/render` | Draws a `Grid` on the local terminal with escape sequences it writes itself | client | **screen** | `render.go` |
| `internal/predict` | Predictive local echo (D12, `prediction.md`): epochs over the user's own keystrokes, judged against the server's cells, drawn as an overlay on the client's copy of the screen | client | **prediction** | `doc.go`, `engine.go`, `keys.go`, `width.go`, `overlay.go` |
| `internal/emu` | The `Emulator` interface and the tuios.dev/vt implementation (D23) | emu (tests: in process) | **screen** | `emu.go`, `tuios.go` |
| `internal/pty` | Open ptys, set their size, read the echo-off bit, whether the foreground runs as root, and whether the session is idle, start the login shell (D14) | spawner, proto | **server-proc** | `pty.go`, `pty_linux.go`, `pty_other.go`, `idle.go` |
| `internal/sandbox` | Landlock deny-all, seccomp cBPF compiler and per-role policies, `DUMPABLE=0`; on macOS the Seatbelt profiles and `PT_DENY_ATTACH` (D22) | proto, emu | **server-proc** | `doc.go`, `sandbox.go`, `bpf.go`, `profile.go`, `sandbox_linux.go`, `sandbox_darwin.go`, `sandbox_darwin.s`, `sandbox_other.go` |
| `internal/nocore` | `DUMPABLE=0` and `RLIMIT_CORE=0` for every process that holds a secret (threat-model.md §4.10) | client, launcher, spawner, proto, emu | **server-proc** | `doc.go`, `nocore.go` |
| `internal/spawn` | `posix_spawn` with the jetsam memory limit, for emu on macOS (D23, `server.md` §10) | spawner (macOS) | **server-proc** | `doc.go`, `spawn.go`, `spawn_darwin.go`, `spawn_darwin.s` |
| `internal/userenv` | The process environment, read once by main and parsed into small typed values that several packages share: `Environ` (the raw list, for a child's environment and ssh_config's `${VAR}`), `Dirs`, `Login`, `Agent`, `SearchPath`, `Locale` (the formats' locale, by POSIX category). Its test is the guard that only `cmd/*/main.go` reads the environment or the arguments | everywhere | **bootstrap-client** | `doc.go`, `userenv.go` |
| `internal/startup` | How this mosey was started: its arguments, its own file, and starting a program the same way, so an Android linker in front of a static mosey is undone in one place | client, all server roles | **bootstrap-client** | `doc.go`, `startup.go` |
| `internal/hostname` | The one rule for the host name a client claims for itself (`bootstrap.md` §6.2 `host`, `transport.md` §8.3), and how a client is shown with it: `NAME (ADDR)` | client, launcher, spawner, proto | **bootstrap-client** | `doc.go`, `hostname.go` |
| `internal/ipc` | Seqpacket messages and SCM_RIGHTS between the roles | launcher, spawner, proto, emu | **server-proc** | `ipc.go`, `message.go` |
| `internal/server` | The four roles (launcher, spawner, proto, emu); proto's `Session`, runnable in process for tests; the emu reply grammar | all server roles | **server-proc** | `doc.go`, `proto.go`, `launcher.go`, `spawner_unix.go` (with `spawner_linux.go` and `spawner_darwin.go`), `startdir.go`, `protorole.go`, `emurole.go`, `ipcemu.go`, `reply.go` |
| `internal/bootstrap` | The SSH command line, the stdin and stdout lines (D6, D20, D25); D7's probe line, upload command and release rules; the local launcher of `mosey localhost` (`bootstrap.md` §2.2); the seam to mosey's own SSH (`ssh.md` §2.3) | client, spawner | **bootstrap-client** | `doc.go`, `line.go`, `ssh.go`, `transport.go`, `probe.go`, `upload.go` |
| `internal/sshconfig` | S10, `ssh.md` §3: the `ssh_config` subset of plan §5, with first match wins, `Host` patterns, tokens and `Include`. It gives what `ssh -G` gives. The files are in `/etc/ssh` and `~/.ssh`; on Windows they are in `%ProgramData%\ssh` and `%USERPROFILE%\.ssh` | client | **bootstrap-client** | `doc.go`, `lex.go`, `match.go`, `sshconfig.go` |
| `internal/hostlist` | G20 (`ui.md` §7.1): the hosts file `$XDG_STATE_HOME/mosey/hosts` (on Windows `%LOCALAPPDATA%\mosey\hosts`), which the client adds each host to, and the order of the hosts list | client, moseygui | **ui** | `doc.go`, `hostlist.go` |
| `internal/sshclient` | S10, `ssh.md` §2–§7: mosey's own SSH client behind `bootstrap.Transport`: dial, `ProxyCommand`, host keys, auth (with the passphrase prompt of an encrypted key file and `AddKeysToAgent`, `ssh.md` §4.3), and agent forwarding with a session-bind read from its own key exchange and verified (D25, `ssh.md` §6.3). It is the only SSH (D6 as amended 2026-12-03): `app.Main` always sets `bootstrap.SSH.Transport` to it (`ssh.md` §2.3) | client | **bootstrap-client** | `doc.go`, `transport.go`, `cmd.go`, `dial.go`, `proxy_unix.go`, `proxy_other.go`, `jump.go`, `hostkey.go`, `auth.go`, `keys.go`, `kextap.go`, `forward.go` |
| `internal/install` | `mosey --serve=install`: puts an uploaded copy at `~/.local/bin/mosey` safely (D7, `bootstrap.md` §4.7.7) | server host (one-shot) | **bootstrap-client** | `doc.go`, `install.go`, `install_unix.go` |
| `internal/terminal` | The client's own tty: raw mode, size, SIGWINCH, and one query at start for its colours (G7) and kitty keys (G17). On Windows it reads console records: a pump moves the keys to a bounded stage, and a size record signals `Resized` (`gui-and-platforms.md` §6.1) | client | **bootstrap-client** | `terminal.go`, `colors.go`, `tty_unix.go`, `tty_windows.go`, `pump.go`, `stage.go` |
| `internal/winconsole` | The Windows console's input records: the `Record` layout and a `Decoder` from key records to UTF-8 (no build tag, fuzzed), and `Input`, which waits on the console handle and a stop event and reads with `ReadConsoleInputW`. `AttachParent` and `Free` let moseygui, a GUI-subsystem program, write its version and usage to the shell's console | client, moseygui | **bootstrap-client** | `doc.go`, `record.go`, `console_windows.go` |
| `internal/termkeys` | The keys from the local terminal for a program that asks for kitty codes (G17): the translation of legacy bytes, and the legacy view of kitty codes for prediction | client | **bootstrap-client** | `doc.go`, `translate.go`, `legacy.go` |
| `internal/addrwatch` | Reports that a local address or a default route changed, so the client sends at once (D21, `transport.md` §7.4): a netlink route socket on Linux, `errors.ErrUnsupported` elsewhere | client | **bootstrap-client** | `doc.go`, `addrwatch.go`, `message.go`, `addrwatch_linux.go`, `addrwatch_other.go` |
| `internal/client` | `mosey host`, or `mosey localhost` for this machine with no ssh (`bootstrap.md` §2.2): bootstrap (copying mosey over first if need be, D7), then `Session` (SSP + render + input), the UI channel's client side with `SurfacePainter` (`ui.md` §3.8, §9), and `DialSessions`, a host's sessions list on a connection with no terminal (`ui.md` §3.7, §7.1) | client | **bootstrap-client** | `client.go`, `upload.go`, `stack.go`, `ui.go` |
| `internal/app` | The mosey command: `main.go` is the client (`mosey host`) and its command line, `server_unix.go` the server (`mosey --serve`, re-executing itself as `mosey --serve=proto` and `mosey --serve=emu`; a flag, so it never collides with a host called server). A package, so a GUI build runs the same code with its own `Frontend` (spike S8). On Windows the binary is a client only (D10 as amended 2026-12-24): `server_other.go` refuses each role, `refuseLocal` in `main.go` refuses a session on this machine, and `platform_unix.go` and `platform_other.go` keep `internal/server` and `x/sys/unix` out. `windows_imports_test.go` checks the Windows dependency list | | **bootstrap-client** (`main.go`), **server-proc** (`server_unix.go`) | `doc.go`, `main.go`, `serverole.go`, `server_unix.go`, `server_other.go`, `platform_unix.go`, `platform_other.go` |
| `cmd/mosey` | The one static binary: `app.Main` with the build's version | | **bootstrap-client** | `main.go` |
| `internal/testkit/askpasstest` | An askpass program for tests on every OS: the test binary, copied, does what a file beside it says. A shell script cannot be the program on Windows | tests only | **bootstrap-client** | `doc.go`, `askpasstest.go` |
| `internal/testkit/sshdtest` | The far side's whole environment for a test's throwaway sshd: no NixOS system environment, the test's `PATH`, a shell that reads no profile | tests only | **bootstrap-client** | `doc.go`, `sshdtest.go` |
| `internal/testkit/uiowner` | A test owner on the session socket: a program that the GUI harness runs in a session, which writes its stdin to the socket and prints what it reads (`ui.md` §16) | tests only | **ui** | `main.go` |
| `internal/e2e` | End-to-end tests: netsim + synctest in process, and real binaries over loopback through a throwaway sshd | tests only | **bootstrap-client** (integrator) | `doc.go` |

Each owner writes their spec section in `docs/spec/` **before** the code
(PLAN §4, §6): `transport.md` (crypto-transport), `ssp.md` (ssp),
`screen.md` (screen: the diff format and the allow-list), `server.md`
(server-proc: roles, IPC grammar, reply grammar, sandbox policies),
`bootstrap.md` (bootstrap-client: the two lines and the ssh command),
`terminal.md` (gui: moseygui's terminal window).
netsim is test infrastructure and needs no spec beyond its doc comments.
SSP and anything prediction-shaped is written **only** from the spec, which
cites the paper section, an RFC, or our own measurement for every constant.
S5's `docs/spikes/s5-netsim-ssp/ssp-spec.md` is the starting point for
`ssp.md`, amended by D11 and D24.

### Imports

The packages form a DAG. To keep it one, a package imports only those
above it in this list:

```
wire, replay, hostname, userenv
netsim(test-only)               (userenv)
handshake                       (wire)
transport                       (wire, replay, handshake, hostname)
ssp                             (wire)          -- never transport: it takes a Datagrams
channel                         (wire, hostname) -- never transport: it takes a Datagrams too
agent                           (channel, handshake) -- the bind, pin, replay, relay
jump                            (channel, agent, transport, handshake, wire) -- the client's carrier and flows; proto's side of direct-tcp and direct-udp; agent.Relay for the stream
uisock                          ()              -- the session socket's lines (G20)
ui/tlv                          ()              -- the primitives of the binary form
ui/hop                          (ui/tlv)
ui/svgpath                      ()              -- SVG path data: an Icon's svgPath, and the icon sets' data (ui.md §7)
ui/a2regex                      ()              -- A2UI's regex dialect and its safety check, written as Go RE2 syntax
ui/a2ui                         (ui/a2regex, ui/hop, ui/tlv, uisock) -- never screen, userinput or ssp (G20 item 2); satisfies ssp.State structurally
userinput                       ()              -- satisfies ssp.State structurally
screen                          ()              -- satisfies ssp.State structurally
render                          (screen, userenv)
predict                         (screen; golang.org/x/text/width) -- never parses remote output (D9)
emu                             (screen)
startup                         ()
sshconfig                       ()              -- S10: the ssh_config subset
hostlist                        (sshconfig)     -- the hosts file $XDG_STATE_HOME/mosey/hosts and the hosts list's order (ui.md §7.1)
bootstrap                       (startup, hostname, screen, sshconfig, userenv) -- raw bytes; never handshake
handup                          (bootstrap, uisock) -- the hand-up lines and the handup stream (G21)
pty                             (startup)
sandbox                         (userenv)       -- the soak build's action only
nocore, spawn                   ()
ipc                             (hostname, screen) -- screen.ValidHome only
install                         (bootstrap)     -- the size bound and InstallPath only
sshclient                       (sshconfig, bootstrap, agent, nocore, userenv; x/crypto/ssh) -- S10: mosey's own SSH
winconsole                      ()              -- the Windows console's records; the user's own keys, never remote output (D9)
terminal                        (screen, winconsole) -- screen.Colors only (G7)
termkeys                        (gui/keys)      -- the user's own keys; never remote output (D9)
addrwatch                       (x/sys/unix)    -- the kernel's word that an address changed (D21)
server                          (all of the above but client, terminal, render)
client                          (all of the above but server, pty, sandbox, spawn, ipc, emu)
app                             (client, server, install, bootstrap, sshclient, sshconfig, terminal, nocore, predict, render, sandbox, startup, userenv) -- on windows not server, install or sandbox
gui/guienv                      (bootstrap, userenv) -- moseygui's part of the environment
gui/oklch                       ()              -- sRGB, "#rrggbb" and OKLCH, and gamut mapping by chroma (titlebar, ColorPicker)
gui/frame                       (ui/hop, gui/titlebar) -- the facts of a frame (G20 item 1)
gui/layout                      (ui/a2ui, uisock) -- the layout file, placement, focus and key routing (G20 items 8, 9)
gui/checks                      (ui/a2regex, ui/a2ui, ui/tlv) -- the evaluator of A2UI's function calls: values, @checks, an action's context, @index (B9, B24, B27)
gui/view                        (ui/a2ui, gui/oklch) -- one surface as the tree that moseygui draws (ui.md §7.3)
gui/icons                       (ui/svgpath)    -- the built-in icon set and the registry that icon.set names a set from (ui.md §7.2)
gui/images                      (stdlib image/png, image/jpeg) -- the full decode of an Image's picture and the cache of decoded pictures of a window (ui.md §7)
gui/filewatch                   (x/sys/unix, x/sys/windows) -- "look again" at the layout and theme files: inotify, kqueue, ReadDirectoryChangesW (ui.md §11)
gui/whitebar                    (screen)        -- moseygui's white bar: R3's notice and a refused file's error (ui.md §11)
gui/theme                       (screen)        -- the built-in theme, the theme file's parser, the map from component and variant to tokens (ui.md §7.2)
gui/hosts                       (gui/frame, hostlist, sshconfig, ui/a2ui, ui/hop, ui/tlv) -- the hosts list, a local surface (ui.md §7.1)
gui/consent                     (gui/frame, ui/a2ui, ui/hop) -- the copy question of D7 as a local surface, when moseygui has no terminal (ui.md §7.4)
gui/secret                      ()              -- the text of a TextField: bounded, valid UTF-8, a []byte that it zeroes (ui.md §5.6)
gui/fieldedit                   (gui/secret, ui/a2ui) -- a window's copy of a surface's data model with what the user typed; an owner write after an edit drops it (ui.md §4.1, §7)
gui/passphrase                  (gui/frame, ui/a2ui, ui/hop) -- the passphrase question as a local surface with an obscured TextField, when moseygui has no terminal (ui.md §7.5)
gui/driver                      (ipc, ui/a2ui, userenv) -- moseygui's driver: the request grammar, the event log, the socket, the tree's types and the client `moseygui -driver` (driver.md); a Unix socket (`listen_unix.go`), or on Windows a named pipe of the user's SID only (`listen_windows.go`, x/sys/windows)
cmd/mosey                       (app)           -- the only reader of os.Args and os.Environ, with cmd/moseygui
e2e                             (everything; tests only)
```

`screen` and `userinput` do not import `ssp`; the assertion that they
satisfy `ssp.State` lives in `internal/server/proto.go`. Production code
never imports `spikes/` (each spike is its own module, so it can't by
accident) and never imports `netsim`.

## 2. Processes

Layout C of S4 (D22). One `mosey --serve` per session. mosey is a single binary: the client and every server role are the same file (D7).
`mosey --serve` itself is a short-lived **launcher** (`server.md` §1.1):
the process sshd starts cannot detach, so it reads the `ClientLine`,
starts `mosey --serve=spawner` in a new session, relays the credential
line to ssh's stdout and exits, which lets ssh exit.

```
            ssh (system, user's config)
 mosey ─────────────────────────────────► mosey --serve (launcher) → mosey --serve=spawner (unsandboxed)
   │       stdin: ClientLine                   │   binds UDP, opens pty, forks login shell
   │      stdout: CredentialLine               │   re-execs itself as proto and emu
   │                                           │   SCM_RIGHTS: UDP socket + pty master → proto
   │                                           │   accepts on R/mosey/SID-HEX/attach.sock
   │                                           │     (a resume's launcher: Reached, ClientLine → Resume)
   │                                           │   accepts on R/mosey/SID-HEX/agent.sock
   │                                           │     (the shell's SSH_AUTH_SOCK) → AgentConn fd
   │                                           ▼
   │        UDP (B3, then sealed frames:   proto (Landlock + seccomp)
   └──────── SSP, agent channels, chaff) ►  keys, transport, SSP, channel mux,
                                             pty master, echo ack,
                                             every protocol parser, reply grammar
                                               │  seqpacket
                                               ▼
                                             emu (Landlock + seccomp)
                                             tuios.dev/vt, nothing else
```

- **spawner** (`server.RunSpawner`) parses the `ClientLine` again, binds a
  UDP port in 60000–61000 on the wildcard, with the destination of each
  datagram reported (`server.md` §2.2), opens the pty at the client's size, starts
  proto and emu, sends proto `ipc.Start` with the socket and the pty
  master, starts the login shell once proto's `ipc.Credential` line is
  in, and hands that line to the launcher (`ipc.Ready`). It never reads the
  network and never holds a key; it only parses the `ClientLine` (from the
  user, via sshd) and proto's fixed IPC grammar. It supervises: if emu dies
  it is restarted and proto sends a full redraw.
- **proto** (`server.RunProto` → `server.Session`) mints the credential
  (only proto holds keys), runs the transport listener and SSP, reads and
  writes the pty master, sets its size with `TIOCSWINSZ`, reads the
  echo-off bit, and talks to emu.
- **emu** (`server.RunEmu`) answers `Init`, `Output`, `Resize` and
  `Flush` with `Update` (a screen diff from its last update, with a HELD
  bit under synchronised output) and `Replies`.
- **forward** (`mosey --serve=forward`, G21) is started by the spawner
  for each `direct-tcp` or `direct-udp` request. It reads the
  destination on fd 3, not in argv, resolves it, connects one socket,
  gives it and the address to the spawner on fd 3 (which checks the
  socket's kind and passes it to proto in `ipc.ForwardConn`), and
  exits. It is
  not sandboxed: one request, then exit (`server.md` §2.14, `jump.md`
  §6).
- **A jump session** (`!attach=jump`, G21) is a spawner and proto with
  no pty, emu or shell, for a client's `-J` (`server.md` §2.12).
- **A sessions session** (`!attach=sessions`, G20) is a spawner and
  proto with no pty, emu or shell, for moseygui's sessions list of a
  host. The spawner reads the sessions as `--serve=list` does and sends
  proto `ipc.Sessions` records each time they change; proto builds the
  list as a surface (`server.md` §2.16, `ui.md` §7.1) [D: Dan,
  2026-12-13].
- The spawner of a terminal session also accepts on
  `R/mosey/SID-HEX/ui.sock`, the shell's `MOSEY_UI`, and hands each
  connection to proto as an `ipc.UIConn` fd (`server.md` §2.13).

Sandbox setup order in proto and emu (S4 §5.4): wrap the inherited fds,
`PR_SET_DUMPABLE=0`, Landlock deny-all, seccomp with TSYNC, then read
input. seccomp's action is KILL on amd64 and on arm64 (D22; arm64 was
ERRNO until its CI soak passed, run 43626969195). The KILL soak, CI's
`kill-soak` job on both architectures (server.md §9), keeps it safe across
Go upgrades and policy changes, and the policies are tested by the BPF interpreter for
amd64 and arm64.

The proto↔emu boundary carries screen diffs in the same format the client
gets, decoded by the same validating `Grid.Apply`. So one fuzzed decoder
guards both the client against the server and proto against a compromised
emu. `server.ValidReply` is the grammar emu's replies must match before
proto writes them to the pty.

## 3. Data flow

### 3.1 Bootstrap (D6, D20)

1. `mosey host` makes a `handshake.OneShotKey` and runs
   `bootstrap.SSH.Command`: one `exec` over mosey's own SSH
   (`internal/sshclient`, D6 as amended 2026-12-03; `ssh.md`), with no
   pty and no forwarding except the agent when D25 says so, of
   `mosey --serve` (the remote mosey on PATH, or `-remote PATH`).
2. The client writes `bootstrap.ClientLine` (its public key, window size,
   TERM/locale) to the run's stdin.
3. The spawner parses it, sets up as in §2, and proto mints a
   `handshake.Credential` for that key: credential id, session id, PSK,
   server one-shot public key. The spawner prints it as a
   `bootstrap.CredentialLine`, with the address SSH reached (from
   `SSH_CONNECTION`) and the UDP port.
4. The client reads stdout with `bootstrap.ReadCredential`, which skips
   other lines within a bound, and converts the line to a
   `handshake.Credential`.
5. `transport.Dial` sends msg1, retransmitting until msg2. The server's
   `transport.Listener` routes msg1 by credential id to the
   `handshake.Responder`. The first transport packet from the client
   confirms the keys, consumes the credential and validates the client's
   address. `Listener.Accept` returns the connection; under D26 it revokes
   any other connection of the session.

### 3.2 Keystrokes

terminal → `client.Session` encodes keys for the screen's current `Modes`
→ `userinput.Stream.Type` → `ssp.Endpoint.Set` → SSP sends the diff from
the server's acknowledged version (every keystroke since) → transport
seals → UDP → proto's endpoint applies it to its copy of the `Stream` →
`server.Session` writes the events it has not yet applied: keys to the pty,
resizes to `pty.SetSize` (after `screen.ClampSize`) and `Emulator.Resize`.

### 3.3 Output

pty → `server.Session` → `Emulator.Write` (over IPC: `Output`, answered by
`Update` and `Replies`) → `Emulator.Snapshot` into proto's `Grid`, plus the
echo-off bit from `pty.EchoOff` → `ssp.Endpoint.Set` (the server waits 8 ms
to collect output, then sends the diff from the client's acknowledged grid
to now, skipping intermediate screens) → transport → UDP → client endpoint
`Grid.Apply` (validated) → `RemoteChanged` → `render.Renderer.Render`
draws what changed. Replies that pass `ValidReply` go to the pty.
Lines that scroll off the top of the primary screen ride in the same
Grid as `History`, a bounded numbered window (`screen.md` §2.5): emu
takes them from tuios' scrollback, proto renumbers them for the session,
and the renderer prints each once above its screen, into the local
terminal's own scrollback (`screen.md` §8.7), so mosey needs no tmux and
no scroll mode for history. While a client is attached and heard, proto's
pty reader holds the program back on SSP's acknowledgement
(`Endpoint.AckedChanged`), so a flood waits for the client as under ssh
and no line is cut; while nobody listens, the window keeps the newest
lines (`screen.md` §2.5).

### 3.4 Roaming (D21)

The client's address changes; it keeps sending (and calls
`Conn.LocalAddressChanged` when the OS says so, to send at once:
`internal/addrwatch` reports the change, `transport.md` §7.4). The
server sees an authentic packet from a new address, sends it a
`PATH_CHALLENGE`, keeps sending to the old address, and allows the new one
at most 3x the bytes received from it. On the `PATH_RESPONSE` the new
address becomes the peer and `Events` reports `PeerChanged`. SSP never sees
addresses.

### 3.5 Rekey (D20)

Inside the transport, every `RekeyAfter` (120 s) or N packets, never on
idleness: two `REKEY_INIT` frames, `REKEY_RESP`, then keepalive confirm and
ack, all under the current epoch's keys. SSP is unaware.

### 3.6 Resume and attach (D8, D26)

Every `mosey host` bootstraps through ssh as in §3.1; its `ClientLine`
says which session (`auto`, `new`, `name:NAME`, or R3's
`resume:SID:CREDID`, `bootstrap.md` §9.2). The launcher, holding an
`flock` on `R/mosey/lock`, reads the greetings of every `attach.sock`
(`server.md` §2.6) and chooses: a new session (`choose` in `internal/server/choose.go`; the line
goes to a spawner of its own as `new:NAME`), or an existing one, whose
spawner it sends the line as `resume:SID`. The spawner checks it
and sends proto `ipc.Resume`; proto mints a new credential for the new
client's one-shot key and the line goes back up ssh as usual. The new
client's handshake carries `Hello.Attach`; when `Listener.Accept` returns
its connection, the listener revokes the old one (`KindRevoked`, the
`Revoked` event, D26), and `server.Session` makes the new connection the
one the screen goes to and keystrokes come from. SSP starts from scratch
on every connection (`ssp.md` §1.3), so the first diff is the whole screen,
and every per-connection count (`InputConsumed`, the echo ack and applied
count, §3.8) starts at 0. A client that leaves sends `End(EndDetached)`;
proto also reports a client silent for 15 s as detached (`SilentAfter`).
A session may be of any mosey version (D8 V1): the launcher attaches it
if it speaks the launcher's attach protocol, and it goes on running its
own binary. The client and the session's proto check each other's
protocol number in the handshake (one byte in each hello;
`Conn.Protocol`).
A line that creates a session may carry `-dir` and `-type`
(`bootstrap.md` §9.2.3): the launcher checks the directory before
anything starts (`CodeDir` if it is not one), and the spawner starts the
shell there (`startDir`) and types the text into the pty, followed
by Enter (`typeInto`), once proto says the shell has written its first
output (`ipc.FirstOutput`) and the tty has stopped echoing (`pty.Echoes`),
or `TypeWait` has passed. A resume drops both, so the same command goes back to
the session.
The session runs on until its shell exits, `mosey -kill` (`ipc.Hangup`)
or 7 days detached (`IdleTimeout`), the last two a SIGHUP from the
spawner. `mosey -list` reads the greetings and prints `MOSEY-LIST` lines,
which the client parses and lays out. A running client that hears nothing
for 15 s resumes its own session in the background (R3): its `loop`
swaps in the new transport, endpoint and prediction without leaving raw
mode (`client.Session.Reconnect`).

### 3.7 The agent channel (D15, D25)

At the bootstrap the client takes the session-bind that mosey's own SSH
made and verified from its key exchange (`ssh.md` §6.3, `agent.md` §2)
and pins it to `known_hosts`, and offers `ChannelAgent` in
its hello. On the server the shell's `SSH_AUTH_SOCK` is the spawner's
`agent.sock` (`server.md` §2.7, `agent.md` §4.1); each connection a program
makes there is checked (`SO_PEERCRED`) and handed to proto as an
`ipc.AgentConn` fd. proto opens a reliable stream on the attached
connection's `channel.Mux` (`KindChannel` frames, `agent.md` §5) and
relays the fd's bytes into it, opaque. The client, for each channel,
dials its own local agent, replays the bind, then relays
(`agent.md` §3), so the agent judges destination constraints as under
`ssh -A`. Any agent works, and mosey has no code for any particular one (D28); the client never parses
what passes. A resume brings the resuming client's own agent: the socket
path is fixed for the shell's life, and each connection goes to whichever
client is attached then.

### 3.8 Prediction (D12)

Each screen proto publishes carries `EchoAck` (the newest input event the
pty has had for 50 ms), `EchoApplied` (how many it had when the screen was
taken) and `EchoOff` (`prediction.md` §3, §3.1). proto keeps a small write
log per attached client and publishes once more 50 ms after each write,
so a confirmation reaches the client even when nothing else changed; it
sends no such frame while echo is off. The client's `predict.Engine` sees
each key event as the loop sends it and each new screen as it arrives,
and judges its guesses only against screens whose `EchoAck` covers them;
`render` draws `Overlay()`, the server's screen with the surviving
predictions on top. Nothing the server sends is parsed to predict (D9).

### 3.9 Chaff (D11)

While the user types, the client's SSP endpoint sends only on a fixed tick,
one datagram each 20 ms tick, a CHAFF frame (`Conn.SendChaff`) when it has nothing
else, and keeps on for a random 1–2 s after the last key; the server
chaffs on a tick grid of its own for a second after each CHAFF it gets
(`ChaffArrived`). Every SSP datagram is padded (§4, `ssp.md` §9.2): the
server always to at least 64 bytes of sealed plaintext, the client to at
least 40 when idle or not typing; while chaffing both ends pad every
datagram, chaff included, to at least 64 (Padmé above that; `ssp.md`
§9.1.5, O10 and O12 as Dan amended them), so an on-path observer cannot
tell which ticks carried keys. `ssp.md` §9.1 says what it hides and what
it does not. A client whose server address is loopback does not chaff:
there is no wire to observe (`ssp.md` §6.2.1).

### 3.10 Jump hosts and hand-up (G21)

`mosey -J A B`: the client bootstraps a jump connection to A
(`!attach=jump`, no terminal). It runs each SSH exec to B over a
`direct-tcp` stream on it (`sshclient.Transport.Jump`), with its own
config, `known_hosts` and agent for B. After B's credential it opens a
`direct-udp` flow and dials B's transport over a flow `PacketConn`
(DATAGRAM frames, `transport.md` §4.5), offering the feature `jumped`.
On A, proto gets each socket from the forward role through the spawner
and relays opaque bytes and datagrams. SSP and its keys exist only on
the client and on B (`jump.md` §5–§7).

Hand-up: `mosey B` in a session on A writes a `mosey_handup` line on
`MOSEY_UI`. proto opens a `handup` stream to the attached client. The
client checks the chain, the agent forwarding to A and B's host key.
It connects to B as above, but over its terminal connection to A, and
sends its agent a bind for A, then one for B. It puts B on top of its
stack. When B ends it sends EXIT with B's status, which
the command on A exits with (`jump.md` §10–§15).

In moseygui the painter is `client.Layered`: each session of the
stack draws on a layer of its own, and the stack tells the window
which layer is the top. The bar shows the chain `A › B` from
`client.JumpMarker`, for a hand-up and for `-J` alike (`jump.md` §7.6,
§14.3).

## 4. Sizes on the wire (D5)

```
UDP payload                                    ≤ 1232  wire.MaxDatagram
  transport data packet
    clear header: type 1, receiver index 4, counter 8      13
    sealed: kind 1, body ≤ 1202, tag 16                    17 + body
  → transport.MaxPayload = 1232 − 30 = 1202    ← what ssp.Config.MaxPayload is set to
    SSP datagram: SSP's own header (timestamps, fragment) + instruction fragment
handshake msg1, msg2, REKEY_INIT halves, REKEY_RESP   ≤ 1200  wire.MaxHandshake
```

**Open item for crypto-transport (not a decision change):** S1 measured
B3's msg1 at **1208** bytes with a 42-byte hello, 8 over D5's 1200. It has
to shrink: a hello of at most 34 bytes in msg1 does it, and the hello
grammar is ours to define. If it cannot be done, stop and report rather
than exceed 1200. msg2 (1174) and REKEY_RESP (1154) fit; REKEY_INIT
(1250) is split in two as D20 says.

## 5. The interfaces, in brief

The Go files are the reference; this is the shape.

**netsim.** `New(seed)`, `NewHost`, `Connect(from, to, LinkParams)` (one
direction per link), `Host.Listen(addr) *Conn`. `*Conn` is a
`net.PacketConn` with `ReadFromAddrPort`/`WriteToAddrPort`, `Rebind` (a
roam) and `RxStats`; `Network.Rebound` tells a test of a roam, to play
netlink (D21). `Network.Tap` and `Inject` are the adversary.
`Profiles()` are the S5 fixtures (`lan`, `hotel-wifi`, `train`, `hsr`, and
`lte-driving` when its Mahimahi traces can be fetched); call it outside the
bubble. Every profile's MTU is `wire.MaxDatagram`, so a layer that sends
more finds out in every network test. Make the network inside
`synctest.Test` and close it there. Everything runs on the `time` package,
so under `synctest.Test` it is virtual time.

**transport.** `Dial(ctx, pc, addr, cred, key, log) (*Conn, error)` for the
client; `Listen(pc, creds, log)` and `Listener.Accept(ctx)` for the
server, with `Listener.Addr` and `Listener.Stats`. `*Conn` has
`Send(payload)`, `Recv(ctx)`, `Events()` (`PeerChanged`, `Rekeyed`,
`RekeyOverdue`, `Revoked`, `Ended`), `Peer()`,
`Stats()`, `Protocol()` (the version the handshake agreed, D8 V1),
`LocalAddressChanged()`, `Keepalive()` (a jump connection's, `jump.md` §5.3), `End(reason)` (tell the peer the
session is over, then close: `transport.md` §8.4) and `Close()`. Errors
are `ErrBlocked` (a send held back), `ErrRevoked` and `ErrEnded` (both
`net.ErrClosed`). `pc` is any `net.PacketConn`, so a
`*net.UDPConn` and a `*netsim.Conn` are interchangeable. Frame kinds are in
`frame.go`, with chaff (O10), typed channels (D15) and revocation (D26)
reserved.

**ssp.** `State[S]` (`Clone`, `Equal`, `Diff(from)`, `Apply(diff)` that
validates before mutating). `Datagrams` (`Send`, `Recv`), which
`*transport.Conn` satisfies and which SSP's own tests satisfy with a plain
netsim socket. `NewEndpoint[L, R](d, Config, local, remote)`, where
`Config.Local` selects the local timing of `ssp.md` §6.2.1, then `Run`
(which ends with an error wrapping `ErrProtocol` when the peer breaks the
protocol), `Set(local)`, `Remote()`, `Acked()` (the acknowledged local
version, for the client's input flow control, `ssp.md` §10.1),
`RemoteChanged()`, `AckedChanged()` (signalled when the peer acknowledges
a newer local version, which proto's hold waits on, `screen.md` §2.5),
`Stats()` (its `Fragmented` says that the newest instruction has more
than one fragment and is unacknowledged, the hold of `ssp.md` §6.3; the
latency gate counts in-flight keys by it, `ui.md` §3.9).

**channel.** `NewMux(d, Config{Role, Accept, Log})` over a `Datagrams`
(`SendChannel`, `RecvChannel`, `MaxPayload`, which `*transport.Conn`
satisfies), then `Run`, `Open(ctx, Request{Type, Host, Port})` and
`Live`; an `Accept` gets the `Request` and answers `Accepted{Serve,
Reached}`. A `*Stream` is `Read`, `Write`, `CloseWrite`, `Close`,
`SetReadDeadline` and `SetWriteDeadline` (as a `net.Conn`'s), and
`Host`, `Port`, `Reached` for `direct-tcp` and `direct-udp`.
`ParseFrame` and `Marshal` are the frame codec (`agent.md` §5,
`jump.md` §4.2, §4.3).

**jump.** On the client, `Connect` dials A's jump session with a jump
hello and returns a `*Carrier`, which sends a keepalive after
`JumpKeepalive` with nothing sent and ends itself after `SilentAfter`
with nothing heard (`Done`, `Err`, `Close`, `LocalAddressChanged`).
`Carrier.DialTCP` is a direct-tcp stream as a `*Conn` (a `net.Conn` with
deadlines, `RemoteAddr` `[host]:port`, and `Reached`); `NewConn` makes
one of any direct-tcp stream. `Carrier.OpenFlow` opens a `*Flow` to the
address the SSH stream reached: a `net.PacketConn` with
`ReadFromAddrPort` and `WriteToAddrPort` that `transport.Dial` runs B
over, which `Move` puts on a new carrier and whose `Lost` says when it
needs to (`jump.md` §5, §7). `sshclient.Transport.Jump` is a
`JumpDialer`, which `Transport.Through` sets (`bootstrap.Jumper`), and
`Cmd.Reached` the address a run's stream reached. The client's `route`
(`client/jump.go`) holds the carrier of the moment, replaces it when it
ends, and moves B's flows onto the new one (`jump.md` §7.5).
`Server{Datagrams, Dial, Log}` is proto's side of
`direct-tcp` and `direct-udp` for one connection: its `Accept` is a
`channel.Accept` that calls `Dial` (proto's `Forward` to the spawner)
and answers with the address reached; `Run` hands the connection's
DATAGRAM frames to the open flows, at most `MaxFlows`, and `Stats`
counts the drops (`jump.md` §4.3–§4.5). `server.Session` gains
`Forward`, a `jump.Dial`, and runs a `channel.Mux` on every connection
that negotiated a type with streams.

**agent.** `ParseBind`, `NewBind`, `Pin`,
`Forwarder{Dial, Bind, Log}` whose `Accept` is a `channel.Accept`,
`Relay` and `Serve` (proto's, one local connection over one stream).
Transport adds `DialOffering`, `Conn.Channels`, `Conn.Carries`,
`Conn.SendChannel` and `Conn.RecvChannel` (`transport.md` §4.4);
`client.Session` gains `Agent`, `server.Session` gains `AgentConn`, and
`ipc` gains `AgentConn` (0x04).

**The UI channel** (G20, `ui.md` §3). A second `ssp.Endpoint` on the
same connection, over `Conn.SendUI` and `Conn.RecvUI` (`transport.md`
§4.4). proto (`internal/server`) holds the server's end, with
`*a2ui.Surfaces` as its local object. `client.Session` holds the
client's end, with `*a2ui.Events` as its local object, when the
connection negotiated `ui`. On each side, the UI's endpoint and the
terminal's share one chaff grid from `internal/ssp` (`ssp.md` §9.1).
`server.Session.UIStats` gives the `Stats` of the attached client's UI
endpoint, for the latency gate (`ui.md` §3.9).

**userinput.** `*Stream` is an `ssp.State[*Stream]`: `Type`, `Resize`,
`Len`, `Since(n)`, and `EncodedSince(n)`, the pending input the client
throttles on (`ssp.md` §10.1).

**screen.** `*Grid` is an `ssp.State[*Grid]`: cells (`Cell`: cluster,
width, `Style`), `Cursor`, `Title`, `Container` and `Cwd` (OSC 666's
container mark and OSC 7's directory, `screen.md` §4.6, §4.7), `Root`
(the far keyboard runs as root, measured by the spawner and never from
output, `screen.md` §4.8), `FarRemote` (a nested mosey client's remote
mark, `screen.md` §4.6, §8.8), `FarRoot` (a nested mosey client's root
mark, a claim that can only add red, `screen.md` §4.6, §8.8), `Home` (the far keyboard's home, measured
by the spawner, `screen.md` §4.9), `Host` (the server's host name,
measured by proto and mandatory in a client's first screen, `screen.md`
§4.10), `Status` (program status records from OSC 7501, `screen.md`
§4.11), `Modes`, and prediction's `EchoOff`
(D12), `EchoAck` and `EchoApplied` (`prediction.md` §3), `Clipboard` (OSC 52 write, D27) and `Bell`,
plus `InputConsumed` (the client's input flow control, `ssp.md` §10.1),
`Rebuilt` (D23's rebuild notice), `History` (the scrollback window,
`screen.md` §2.5) and `Wraps` (how each row ends, for a screen
reader's text, `screen.md` §2.1). `allow.go` is the allow-list and the
bounds. `render.Renderer` (`Render`, `Invalidate`, `Enter`, `Leave`,
`Resize` for the local size it clips to, `SetRemote` for the client's
own remote mark, the host as typed, `screen.md` §8.8) draws a Grid, with
the
`Capabilities` from `render.FromEnv`, the locale's UTF-8 among them.

**predict.** `New(Config{Mode})`, then `Key(n, bytes)` for each key event
(n is the stream's `Len()` after it), `Skip(n)` for a resize, `Frame(g)`
for each new screen, `SetRTT(srtt)`, and `Overlay()`, the grid the
renderer draws (`prediction.md` §16).

**emu.** `Emulator` (`Write`, `Resize`, `Snapshot(*screen.Grid)`,
`TakeReplies`, `Close`), `Holder` (`Held`) for one that holds its
screen under synchronised output, and `Recolorer` (`SetColors`) for one
whose colour answers can change after it starts (G7); `emu.New(cols, rows, Options)` is tuios. The
server's IPC-backed Emulator implements the same interface, which is what
lets `server.Session` run in process for tests.

**server.** `Session{Listener, Terminal, Emulator, Log, Attached,
Detached}.Run(ctx)`, where `Terminal` is the pty (`Read`, `Write`,
`Resize`, `EchoOff`); it serves one connection at a time, for as long as
the shell runs, taking each new one the listener accepts (resume, D8;
the listener has revoked the old one, D26) and outliving a client that
detaches; it returns nil when the shell exited, or `ErrNoClient` if no
client ever attached. `Minted` tells it a resume credential was minted,
which keeps a never-attached session waiting. `Colors`, if set, gives
the colours of the client whose credential a connection was made with,
and the session gives them to the emulator on each attach (G7,
`server.md` §3.6).
`Launcher`, `RunSpawner`, `RunProto`, `RunEmu` and `RunForward` are the
roles' mains.

**ipc.** `Pair()`, `Conn.Send(Message)`, `Conn.Recv()`; messages, with
fixed layouts and a fuzzed `Parse` (`server.md` §3): launcher↔spawner
`ClientLine`, `Ready`, `Failed`; spawner→proto `Start`, `EmuLink`,
`ShellExit`, `EmuPaused`, `Resume`, `Root`, `Home`, `ForwardConn`, `Sessions`; proto→spawner `Credential`,
`Attached{Peer}`, `Detached`, `FirstOutput`, `Describe`, `KillEmu`, `Exit`, `Forward`; proto→emu `Init`,
`Output`, `Resize`, `Flush`, `Recolor`; `Start`, `Resume`, `Init` and
`Recolor` carry `ipc.Colors`; emu→proto `Update`, `Replies`; and the
stable attach protocol (`server.md` §2.8) `ClientLine`, `Ready`,
`Failed`, `Hangup`, `HangupIfIdle`, `Reached`. The forward role's fd 3 carries
two records that are not messages (`server.md` §2.14):
`Conn.SendForwardRequest`/`RecvForwardRequest` and
`Conn.SendForwardAnswer`/`RecvForwardAnswer`, with a fuzzed
`ParseForwardRequest` and `ParseForwardAnswer`.

**bootstrap.** As `bootstrap.md` §10.1: `ClientLine`, `CredentialLine`,
`ErrorLine`, their `Marshal`/`Parse`, `ReadCredential(r)`, `Sanitize`,
`ParseSSHOptions`, `SSH.Resolve` (which reads the ssh config through `Transport` into a `sshconfig.Resolved`),
`SSH.Command(ctx, sshconfig.Resolved)`, `AgentSocket` and `ChooseAddr`; for D7 the
`ProbeLine`, `NoServerError`, `SSH.UploadCommand`, `Platform`,
`IsRelease`, `AssetName`, `ParseSums`, `InstallPath` and
`ProtocolAnswer`. The spawner
uses `ParseClientLine`, `MarshalCredentialLine` and `MarshalErrorLine`.
The resume slice adds `SessionLine` (the attach socket's greeting) with
`MarshalSessionLine` and `ParseSessionLine`, and
`SSH.Role` for `--serve=list`; the sessions slice adds `Attach`,
`ValidSessionName`, `ListLine` with `MarshalListLine`/`ParseListLine`,
`CodeTaken`, `SSH.RoleArg` for `--serve=kill NAME` and `SSH.Batch`, and
drops `AnySession` and `CodeAmbiguous`; the simplification of
2026-11-15 drops every `SoftwareVersion` field, `CanUpload` and
`ValidSoftwareVersion`, gives `SessionLine` one `AttachProtocol` (with
the constant `AttachProtocol`) in place of a range, and adds
`CodeAttach`; `CodeVersion` means only a line version the server cannot
read. The versioning slice (`versioning.md`) puts every line in one
`key=value` grammar with a `!` on critical fields, adds
`*CriticalError` (a critical field the parser does not know, which the
launcher answers with `CodeUnsupported`), and drops `-` placeholders
for absent fields.

**terminal.** `Terminal` (`Read`, `Write`, `Size`, `Resized`, `Raw`,
`Restore`); `Open(in, out)` leaves the mode alone, since the terminal
stays cooked for ssh's prompts until the handshake is done. `Colorer`
(`Colors() screen.Colors`) is a terminal that can give its own
colours: a GUI's knows them, and `TTY` asks its terminal with OSC 10, 11
and 4 and a DA1 (`bootstrap.md` §6.2.1). `client.Run` asks it before the
bootstrap and puts the colours in the `ClientLine` (G7).
`KittyProber` (`KittyKeys() bool`) and `StatusProber`
(`ProgramStatus() bool`) say what the same query found: kitty keys
(G17) and program status (OSC 7501, `screen.md` §4.11).

**userenv.** Only `cmd/*/main.go` reads `os.Args` and `os.Environ`
(Dan, 2026-12-03). main gives both to `app.Main(args, environ, opts)`,
which parses each concern once, in the package that owns it, and passes
the typed value down as a parameter or a struct field: `userenv.Dirs`
(home, state, runtime and temporary directories, with their fallbacks),
`userenv.Login` (user, shell), `userenv.Agent` (`SSH_AUTH_SOCK`),
`userenv.SearchPath`, `render.ParseCapabilities`, `bootstrap.ClientEnv`,
`server.ParseEnv` (the launcher's and spawner's `server.Env`, with
`SSH_CONNECTION` as `server.Reached`), `sandbox.ParseAction` and, for
moseygui, `guienv.Parse`. `userenv.Environ` stays raw for a child's
environment and for a lookup of a name that only a config knows
(ssh_config's `${VAR}`, a `$VAR` agent); the client's has `MOSEY_FROM`
taken out. No package takes a `getenv` function. A test builds the typed
value it needs. `internal/userenv`'s `TestOnlyMainReadsTheEnvironment`
fails `mise run check` on any other read, but for the test helpers it
lists.

**client.** `Run(ctx, Options{SSH, Version, Terminal, Stderr, Log,
Capabilities, LineEnv, Agent, Dirs, Attach, Name, Upload, Ask,
Releases})` for the binary,
`List(ctx, ListOptions)` for `-list` and `Kill(ctx, KillOptions)` for
`-kill`; `Session{Conn, Server, Credential, Name, Key, Terminal, Log,
Capabilities, Reconnect, AddressChanged}.Run(ctx)` for after the
bootstrap, which the netsim end-to-end test drives; `Reconnect`, if set,
is R3's try (the binary's runs a `Batch` bootstrap with
`resume:SID:CREDID`). `AddressChanged`, if set, is the reports of
`addrwatch.Watch`, which `Run` opens; each one calls
`Conn.LocalAddressChanged` on the current link. It returns nil
when the server ends the session, and otherwise tells the server with
`End` before it returns. Errors are `*Failure`, `*TakenOverError`,
`*DetachedError` (exit 0), `*GoneError` (R3 found no session) and
`*bootstrap.UsageError`; `ExitStatus` maps them.

## 6. Tests

- **Every package has tests**, written alongside the code.
- **Network behaviour runs on netsim inside `testing/synctest`** (D18). No
  test asserts real elapsed time. A test that needs time to pass sleeps in
  the bubble, which is instant.
- **Every parser of attacker-reachable input has a `go test -fuzz` target**,
  run locally for at least a few minutes before it lands, with the
  duration and exec count recorded in the commit message. CI runs each for
  10 s on every push (`scripts/fuzz.sh`, in shards), and for 5 minutes
  every night (`fuzz-nightly.yml`), and runs every test under `-race`
  (`mise run race`). The targets slice 1 needs at least:
  `handshake` (msg1, msg2, hello, rekey parts), `transport` (data packet
  open: a rejected packet changes neither the window nor the peer),
  `replay` (against a map-based reference), `ssp` (datagram and fragment
  parsing, bounded decompression), `userinput` (`Apply`), `screen`
  (`Apply`, and Diff/Apply round trip), `ipc` (`Parse`), `server`
  (`ValidReply`), `bootstrap` (both lines, `ReadCredential`).
- **End to end** (`internal/e2e`): `client.Session` and `server.Session` in
  one process over netsim, with a shell-like program on a fake terminal
  and the in-process emulator, across `netsim.Profiles()`; and the real
  binaries over loopback UDP, bootstrapped through a throwaway unprivileged
  sshd on 127.0.0.1 with throwaway keys and agent, as
  `spikes/s3-agent-bind/harness` does, skipped cleanly if `sshd` is absent.
- **The install path on NixOS VMs** (`tests/install.nix`, CI's
  `vm-install`). `flake.nix` does not build mosey: its package is a
  release's binary, named by the `nix/release.json` a release's tag adds on
  a child commit (`bootstrap.md` §4.6). CI's nix job makes the binaries its
  own build job made the flake's release (`scripts/nix-local-release.sh`),
  so the VM test runs the very file the run releases, through the same
  package a pinned tag gives.

## 7. Hooks reserved for later slices

| Later | Reserved now |
|---|---|
| Resume (D8) | **built** (resume slice; automatic and named resume, R3's reconnect, `-list`, `-kill` and the idle timeout in the sessions slice; the stable protocol, V1, in the versioning slice): the attach socket (`server.md` §2.6, §2.8), `ipc.Resume`, `bootstrap.Attach`, `client.Session.Reconnect`, `Hello`'s protocol number, `bootstrap.md` §9.2–§9.5 |
| Exclusive attach (D26) | **built** (resume slice) on `Hello.Attach`, `transport.KindRevoked`, the `Revoked` event |
| Agent channel (D15, D25) | **built** (agent slice): `agent.md`, `internal/channel`, `internal/agent`, `Conn.SendChannel`/`RecvChannel`, `ipc.AgentConn`, `server.md` §2.7 |
| Prediction (D12) | **built** (prediction slice): `prediction.md`, `internal/predict`, `Grid.EchoApplied`, the server's echo ack (`prediction.md` §3.1), `mosey -predict` |
| Chaff (D11, O10) | **built** (chaff slice; the client's 64 B chaffing floor in the dequoin slice): `ssp.Chaffer`, `transport.Conn.SendChaff` and `ChaffArrived`, `ssp.md` §9.1 |
| Auto-upload (D7) | Landed, simplified 2026-11-15 to one installed file used only where the host has no mosey, and moved 2026-11-16 to `~/.local/bin/mosey` so hopping needs no rc file: `bootstrap.md` §4.7, `internal/install`; the release job attests every binary for `gh attestation verify` by hand (`bootstrap.md` §4.6); a client-side signature check is parked (PLAN O16) |
| Jump hosts and hand-up (G21) | `jump.md`: channel types `0x02`–`0x04`, frame kind `0x0B` DATAGRAM, the feature `jumped` (`0x01`), `!attach=jump`, the forward role, the session socket. The client opens even stream ids, which `agent.md` §5.1 had reserved for this |
| The UI framework (G20) | `ui.md`: the channel type `ui` (`0x05`), the frame kind `UI` (`0x0C`), the UI event stream's action event (`0x01`), the shared chaff grid in `ssp`, the A2UI lines on the session socket, `ipc.Origin` (`0x38`) and `OriginReady` (`0x0B`) |
| NAT traversal (O6) | packet type `0x05` |
| macOS server (D22) | **built**: the darwin spawner, `internal/spawn`, and the Seatbelt sandbox (`server.md` §10) |
