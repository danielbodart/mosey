# mosey: plan

**mosey**: to wander along at an easy pace. A remote terminal that roams
between networks, stays usable on bad links and picks up where it left off.
It's a successor to [Mosh](https://mosh.org), written from scratch in Go.

This plan was written on dan-blade on 2026-11-13, from a long research
conversation. It should be carried out on dan-desktop as a series of
workflows. **§2 lists what is decided. Don't reopen any of it without asking
Dan.** §3 lists what is still open. The spikes (§5) ran on 2026-11-13, and
their results were settled with Dan on 2026-11-14.

---

## 1. Why build it

Mosh got the idea right (UDP state sync, predicted local echo, roaming), but:

- **Releases**: 1.4.0 (Oct 2022) is still the latest tag. Fixes such as the
  CSI cell cap (#1403) and wide-character prediction (#1410) sit in open
  PRs, and agent forwarding (#696, #1297) has been open since 2015.
- **No resume**: a session belongs to one client process. Lose the laptop
  and the session is orphaned. In 2012 Mosh's author described the fix (SSH
  back in, prove identity over a unix socket, rekey) and never built it.
- **Crypto from 2012**: one static AES-128-OCB key per session, no rekeying
  and no forward secrecy.
- **No scrollback**, so everyone runs tmux inside it.

mosey's reasons to exist, in order:

1. **Every commit is a release.** Trunk-based development, and each green
   commit on trunk ships. This breaks Mosh's cycle of years between releases.
2. **Security.** Modern handshake, forward secrecy, rekeying, sandboxed
   processes, fuzzed parsers, and the bar set at the open internet.
3. **Resume.** Reattach automatically after a dead spot, a reboot, or from
   another device.
4. **The terminal is isolated.** The server runs the terminal emulator and
   the client receives structured cell diffs, so **the client never parses
   remote escape sequences.** That's stronger than Mosh, and much stronger
   than tmux with passthrough (see the terminal CVE survey, dgl.cx/term).
   The UI follows the same rule (G20 in `docs/plans/gui-and-platforms.md`):
   a remote program sends data from a fixed catalog, never code. This makes
   remote UIs possible.
5. **Faster where it counts.** Mosh's proven SSP timing and prediction, plus
   the fixes upstream never merged.

## 2. Decisions (locked; last amended 2026-11-27 by Dan)

| # | Decision | Why |
|---|---|---|
| D1 | **Go**, statically linked binaries. *Amended 2026-11-30 (Dan): cgo is allowed in `cmd/moseygui` only, the GUI, built with `zig cc`. `mosey` stays static. See `docs/plans/gui-and-platforms.md` G1–G4.* *Amended 2026-12-24 (Dan): on Windows, `mosey.exe` and `moseygui.exe` stay separate. moseygui is a GUI-subsystem program, so it never shows a console. It needs no cgo there, so it is static too.* | The GC rules out use-after-free on a network daemon. It also shares code and style with quoin, galley and gokit. |
| D2 | **License: Apache-2.0** (Dan: Apache or MIT; Apache matches gokit and zigkit) | Permissive. |
| D3 | **Clean-room implementation.** Mosh is GPLv3. | See §4 for the rules. |
| D4 | **Security bar: the public internet, used by other people.** Dan deploys it only inside WireGuard, but WireGuard is **never** the security boundary or an excuse for a shortcut. | It's a daemon reachable from the network. |
| D5 | **UDP only.** Datagrams must fit inside WireGuard. *Amended 2026-11-14:* data payloads are at most **1232 bytes** (the IPv6 minimum MTU of 1280, less the IPv6 and UDP headers). Every handshake and rekey message is at most **1200 bytes** (QUIC's floor), so DPLPMTUD can be added later with a 1200-byte base and no wire change. | A 1280-byte payload is silently dropped on minimum-MTU IPv6 paths and inside WireGuard tunnels with an MTU of 1280 (S1). |
| D6 | **Started over SSH, as Mosh is.** *Amended 2026-12-03 (Dan): "Lets drop the real ssh".* The client SSHes in with mosey's own SSH (`internal/sshclient`) and the user's own ssh_config (the supported subset, `docs/spec/ssh.md` §3), starts the server on demand, and receives the session's secret over that SSH channel. **SSH vouches for the server.** There is no system `ssh` path and no setting to choose one. | Familiar to Mosh users, and it works with the user's existing ssh config, keys, agent and known_hosts. Dan used mosey's own SSH day to day, and it works; one SSH runs the same on every platform, Android and Windows included. |
| D7 | **Copy the server over automatically, only where the host has none.** *Amended 2026-11-15 (Dan). Amended 2026-11-15 (Dan): sigstore-go removed as too large. Amended 2026-11-15 (Dan): use whatever mosey the host has; "keep it super simple". Amended 2026-11-16 (Dan): install to `~/.local/bin/mosey`.* The client uses whatever mosey the host has, of any version: `mosey` on the remote `PATH` first, otherwise the single file `~/.local/bin/mosey`, asked by its path (a non-login `ssh host cmd` may not have it on `PATH`). Only if there is neither does it copy over its own static build there (hash-checked, asks the first time, remembered per host, installed atomically, never replaces a file someone else owns). It never installs other versions as the user moves around: upgrading the host's mosey is done by Nix or by replacing the binary (Dan), and new sessions use it. If `~/.local/bin/mosey` speaks another protocol it is replaced, under the same consent, whether `PATH` found it or not; a `-remote` mosey, or one elsewhere on `PATH`, of another protocol fails with one line naming both numbers. Hopping on works without touching any rc file wherever the login profile puts `~/.local/bin` on `PATH` (Debian, Ubuntu, Fedora); NixOS needs mosey from Nix. A session served from `~/.local/bin/mosey`, on a host with no `mosey` on `PATH`, also gets `~/.local/bin` first on its shell's `PATH`. Prior art: VS Code Remote-SSH, kitty's `kitten ssh`. **mosey is one binary**: `mosey host` is the client and `mosey --serve` the server (with its roles re-executed from the same file as `--serve=proto` and `--serve=emu`; a flag, so every plain word, such as a host called `server`, belongs to the client), so the copy sent over is the very file the client runs, and a host can hop on with it. Versions on the two ends need not match (D8 V1, stable protocol).<br>• **Cross-platform copy** (say a Mac client, Linux server): the client fetches its own version's release asset for the remote platform from GitHub and, before uploading it, checks its SHA-256 against the release's `SHA256SUMS`. A mismatch is refused.<br>• **Release binaries carry GitHub build attestations** for checking by hand: CI attests every release binary with `actions/attest-build-provenance` (pinned by commit SHA), signed through GitHub OIDC and Sigstore with no long-lived key, and GitHub stores the attestations, so anyone can run `gh attestation verify FILE --repo danielbodart/mosey`. **Client-side signature verification is deferred** (O16): sigstore-go, which did it, doubled the binary (9.9 to 21 MB) and brought about 65 modules, and was removed.<br>A NixOS VM test in CI covers the install path. *Amended 2026-12-26 (Dan): the Windows server serves local sessions only (D10). The client never copies a server to a Windows host. The user installs `mosey.exe` by hand (`docs/install.md`).* | Nothing to install on the server first. Under D10 this is the path used every day, not an edge case (reaffirmed 2026-11-14). The attestations tie a released binary to the workflow that built it, with no long-lived signing key to guard or rotate (Dan, 2026-11-15); checking them in the client waits for a verifier small enough to carry (O16). |
| D8 | **Resume is automatic** (PLAN §1 goal 3). *Amended 2026-11-15 (Dan).*<br>• **Automatic (R1):** plain `mosey HOST` resumes this user's most recently detached session on HOST if one is detached, and otherwise starts a new one. It never steals an attached session, so a second terminal to the same host gets its own. There is no resume flag.<br>• **Named sessions (R2):** every session has a name; an unnamed one gets a generated adjective-noun name. `mosey -s NAME HOST` attaches to NAME, taking it over if it is attached elsewhere (D26), and creates it if it doesn't exist. `mosey -new HOST` always starts a fresh, generated-name session. `mosey -list HOST` shows each session's name, attached or detached, since when, and its command if it has one. `mosey -kill NAME HOST` ends one (SIGHUP to its shell). The old `-r` / `-r=SID` flags go; `-s` replaces them.<br>• **A command (amended 2026-11-16, Dan):** `mosey HOST COMMAND [ARGS...]` runs the command, as `ssh HOST COMMAND` does, by the user's shell with `-c`, in place of the interactive shell, and the session and the client end when it exits ("when I exit claude I expect it to exit from mosey"). *Amended 2026-11-16 (Dan, option C):* "I kind of feel like that should just connect back to the same one and resume it and not create another instance if there's one there." So a plain `mosey HOST COMMAND` follows R1 keyed by the command: it resumes the most recently detached session started with exactly that command (the words as the client joins them), and otherwise starts a new one running it; it never takes an attached one, so a second window gets a second instance. Symmetrically, a plain `mosey HOST` resumes only a detached session started without a command, so it never drops the user into a detached program. `-dir` is not part of the key: like `-type`, it says how a session starts and is ignored when one is resumed. `-s NAME HOST COMMAND` keeps its meaning: it starts NAME running the command, or takes NAME as it is, saying the command was not run unless NAME was started with that very command. `-list` shows each session's command. The exit status is not passed through (it would change the END frame).<br>• **Session state lives only on the remote host.** The client keeps no session list or ids on disk.<br>• **Reconnect (R3):** while the client runs, a dead spot is ridden out by roaming (D21). If no authenticated packet has arrived for a while (interval O13), the client also retries resume of the **same** session, by name, over a fresh SSH login, in the background with backoff, never asking the user anything, until it succeeds or the session is gone. If the shell has exited, the client exits with a clear message. After a client reboot or crash, R1 gives the session back on the next plain `mosey HOST`.<br>• **Lifetime (R4):** Ctrl-D or any exit of the shell ends the session. There is **no detach key**: closing the client terminal detaches. *Amended 2026-11-20:* an explicit local `-close-if-idle` ends an idle shell (at its prompt, with no other processes in its session and not taken over) when the client receives `SIGHUP`/`SIGTERM` (or terminal EOF); if anything is running, it detaches as usual. Network drops and remote clients never trigger this. A detached session has an idle timeout, **7 days** by default [D], after which its shell gets SIGHUP (configurability: O14).<br>• **Stable protocol (V1):** *Amended 2026-11-15 (Dan): no live upgrade. Amended 2026-11-15 (Dan): one protocol number per layer, no software versions. Amended 2026-11-17 (Dan): an open protocol.* "If we've got a stable protocol, why do we even need the software versions… when I use SSH I don't really worry about the version stuff." No line, greeting or hello carries a software version, and nothing compares one; `mosey -version` is for people. Each layer has **one** protocol number, versioned and documented as the stability promise: the bootstrap lines, the handshake hello and the attach greeting. Each is checked for equality, with no range and no negotiation, and a mismatch fails with one clear line naming both numbers ("dan-desktop's mosey speaks protocol 2; this mosey speaks 1"). *2026-11-17:* "I feel like we haven't got the design of it quite right if we're just constantly bumping it and not being able to make additions — it's the difference between a closed protocol and an open protocol … we're not going to bump the version. We're going to imagine that this is what we designed from the start … we need to be explicit about which fields are critical or mandatory and which aren't so we don't get some kind of security bug." So every wire format is open (`docs/spec/versioning.md`): every element can be skipped by a peer that does not know it, unless it is marked **critical**, in which case the message is refused; every element is listed as mandatory or optional and critical or not, and anything that authenticates, restricts, selects or instructs is critical; where a sender must not send what a peer might not handle, the peer advertises the **feature** by name first, and features replace any minor version ("it's just about the features"). Each protocol number names only its layer's envelope, and all were reset to **1** (Dan approved resetting the 2s); it changes only if an envelope does, with Dan's approval. A client and server of different mosey versions is normal and must work. A launcher attaches a session run by an older binary of the same attach protocol, which goes on serving it with its own code; an upgrade takes effect on new sessions. There is no live upgrade, and no compatibility work until mosey has users (Dan, 2026-11-15).<br>• **When resuming, rekey** through an authenticated local channel. **Never save transport or crypto state to disk** (saving it risks nonce reuse; Winstein, mosh-devel, July 2012); every resume is a fresh SSH login and a fresh handshake. *Amended 2026-12-26 (Dan): on Windows, sessions die at logoff and at shutdown, because Windows ends every process of the logon session. They survive a closed window, sleep and a locked screen. `-kill` closes the session's ConPTY, which gives its processes `CTRL_CLOSE_EVENT`. The first Windows version has no `-close-if-idle` (s17 §4).* | "Reattach automatically after a dead spot, a reboot, or from another device" (§1). A version lock, or a resume refused across versions, would cost the user a session for upgrading; carrying a running session to new code, or negotiating between protocol ranges, is complexity mosey does not need while it has no users (Dan, 2026-11-15). |
| D9 | **Server-side emulation, structured diffs to the client.** The client has no VT parser. Anything deliberately passed through (title, OSC 52, OSC 8) goes through a strict allow-list. *Amended 2026-11-16 (Dan), reversing "the client marks nothing of its own":* the client marks the local terminal itself, as termprops of mosey's own, that the session is remote (DESTINATION is not `localhost`) and that the far keyboard runs as root (measured by the server from the pty's foreground process, never from output); the far side's container mark is carried as before. The terminal shows one state, root > container > remote > local, and nothing printed can hide root (`screen.md` §4.8, §8.8). *Amended 2026-12-28 (Dan): a nested mosey client's root mark is carried as a claim, so it can only add red; the measured root mark still wins when it is present. "Never from output" holds for the measured mark only.* *Amended 2026-12-26 (Dan): on Windows, the far keyboard runs as root when the shell's token is elevated. The spawner reads it at start. The echo-off bit is always false in the first Windows version (s15 §9.4).* | Terminal isolation (§1.4). |
| D10 | **Trunk-based, every green commit is a release** (static binaries for linux/darwin × amd64/arm64, and android/arm64). *Amended 2026-11-22 (Dan): android/arm64 added, for a client on a phone (Termux); android/amd64 needs cgo (D1), so it is not built.* *Amended 2026-12-24 (Dan): windows/amd64 and windows/arm64 releases, a client only. The assets are `mosey-<V>-windows-<arch>.exe`, each with a build attestation. The Windows binary runs no server role and no local session.* *Amended 2026-12-24 (Dan): moseygui for windows/amd64 and windows/arm64 too, as `moseygui-<V>-windows-<arch>.exe`, each with a build attestation (G1 as amended 2026-12-24).* *Amended 2026-12-26 (Dan): a Windows server for local sessions, reached from `mosey.exe` and `moseygui.exe` on the same machine. This reverses "runs no server role and no local session" for Windows. Remote clients to a Windows host come later.* | §1.1 |
| D11 | **Mosh's SSP timing**, from the paper and public documentation (see §4): frame interval = SRTT/2 clamped to 20–250 ms, the server waits 8 ms to collect output, acks are delayed 100 ms, a 3 s heartbeat, RFC 6298 RTO with a 50 ms floor, and the client sends every keystroke while the server sends only the latest state. *Amended 2026-11-14 (S5):* the RTO adds the peer's maximum ack delay (RFC 9002 §6.2.1), so the effective floor is about 150 ms. The RTO doubles, capped at 1 s. During an outage, probes go out every `clamp(silence/8, frame interval, 1 s)`. While the user types, SSP sends **chaff** on a fixed tick (as OpenSSH 9.5's ObscureKeystrokeTiming does), with the tick to be measured in netsim. There are no echo-ack-only frames while the pty has echo off. *Amended 2026-11-27 (Dan):* "let's just get rid of the local latency". On a local connection (the peer's address is loopback), the server does not wait to collect output, the frame floor is 4 ms, acks go at once and the client does not chaff (`ssp.md` §6.2.1). A connection over a network keeps the timing above exactly. | Proven in the 2012 paper's evaluation. The amendments were measured over 280 simulated hours (S5). Locally, the echo fell from a median of 30 ms to the 30 µs of the loopback path (`ssp.md` §6.2.1). |
| D12 | **Mosh's prediction design** (epochs, server echo-ack, underlining unconfirmed predictions), reimplemented from the paper and then improved: wide characters, limits on hostile input. *Amended 2026-11-14 (S6):*<br>• **Confirmation:** confirm on the glyph only; only an informative keystroke confirms, and backspace never does.<br>• **Inserting text:** the shifted text run stops at a change of rendition, which handles autosuggestions.<br>• **Ack horizon** for frames that arrive after an unpredictable key.<br>• **Recovery by rebase:** keys not yet acknowledged are re-applied on each frame, falling back to the gate when the log has holes, after a paste, or with echo off.<br>• **Echo-off bit:** server frames carry a bit (`!ECHO && ICANON`); while it is set the client neither predicts nor logs keys.<br>• **Drawn-cursor heuristic:** off by default. | Paper: 70% instant, 0.9% wrong. S6, on modern shells: 79.8% instant and 0.1% wrong at 5 ms; 62.4% instant at 450 ms, against 41.2% without rebase. 0 of 555 password keys shown. |
| D13 | **No multipath** (no simultaneous wifi + cellular). | A feature too far. |
| D14 | **Sessions are login shells, as with SSH.** Anything you run inside (`claude`, chase's containers) just works. There's no "session command" hook. *Amended 2026-12-26 (Dan): Windows has no login shell. A session starts the first shell found of: Git bash (`usr\bin\bash.exe --login -i`, MSYSTEM=MINGW64), `pwsh.exe`, Windows PowerShell, `cmd.exe`. The others start by command (D8). The spawner makes UTF-8 (code page 65001) the default for the console (s15).* | |
| D15 | **Typed channels from the start**, modelled on RFC 4254: the handshake negotiates which channel types each side supports. v1 has the terminal and ssh-agent forwarding. Port forwarding comes later and **must not be ruled out by the design**. A UDP datagram channel is the most useful form; for TCP you can still use `ssh -L`. | |
| D16 | **Two paths for questions (Dan, 2026-12-16).** A local trust decision is made on the machine that holds the key or the policy, and only its own galley answers it. Examples: key use, sudo on a host with quoin, presence, a layout change. A remote host asks for one through the forwarded agent, as over `ssh -A`. A remote program's own question, such as an askpass, a credential prompt or a zenity dialog, may show as a mosey surface. Its answer, a secret too, goes only to the host that asked. A remote surface never answers a local trust decision. | The agent path sends no reusable secret: a TPM signature over one nonce approves one act, and the password or presence check never leaves the local machine. A secret that goes to the host that asked is what that host could read from its terminal, which is the SSH floor; the frame shows which host asked, which a terminal cannot. |
| D17 | **Depend on standards, not the family tools**: ssh-agent for keys (quoin plugs in), OpenSSH `known_hosts` / `authorized_keys`, zenity-compatible prompts (galley plugs in). There's no hard dependency on quoin, galley, flong or chase. | Anyone can use it, and the family's security still arrives through those interfaces. |
| D18 | **Deterministic network tests**: a simulated `net.PacketConn` running under `testing/synctest` (virtual time), with seeded Gilbert-Elliott burst loss, delay, jitter, reordering, MTU limits, outages, and **replayed Mahimahi cellular traces**. Profiles such as `train`, `lte-driving` and `hotel-wifi` are test fixtures. Kernel netem checks are local-only, and nothing in CI asserts real elapsed time. | No manual testing on trains. |
| D19 | Minimal dependencies: the Go standard library plus `golang.org/x/*`. **Never write our own crypto or terminal emulator.** Every third-party dependency has to earn its place, and the reason goes in `DEPENDENCIES.md`. | |
| D20 | **Handshake = B3** (S1): `Mosey_B3_KEMx2psk0_XWing_ChaChaPoly_HKDFSHA256`.<br>• **Bootstrap:** each side makes a single-use X-Wing key during the SSH bootstrap; the client's goes over SSH stdin, the server's over stdout along with a PSK and a credential id.<br>• **Credentials:** a credential is consumed only when the client confirms. Each lives 30 s, at most 2 may be unused per session, and evictions are logged.<br>• **Packets:** ChaCha20-Poly1305 with an RFC 6479 replay window. Receive state changes only after a packet authenticates.<br>• **Rekey:** every 120 s or N packets, using the hybrid key exchange. REKEY_INIT is split across 2 datagrams, each sealed under the current keys. There is no rekey triggered by idleness.<br>• **Libraries:** the KEM is `crypto/hpke` X-Wing. Its audit gap is recorded in `DEPENDENCIES.md` and is part of the external review.<br>• **Erasing secrets:** linux release builds use `GOEXPERIMENT=runtimesecret`, with handshake and rekey inside `secret.Do`. Elsewhere the claim is the weaker "erased after GC reuse". | SSH only has to be authentic, not confidential: a leaked stdout line doesn't give a shell (ProVerif, plus an attack test). Post-quantum, forward secret, no long-term keys on disk. |
| D21 | **Roaming uses path validation** (RFC 9000 §8). An address that isn't validated gets at most 3x the bytes received from it, and an encrypted PATH_CHALLENGE that is re-sent on a timer. The client sends at once when its local address changes (netlink on Linux). | The paper's "newest authentic source" rule lets an on-path sniff-and-inject attacker redirect the screen stream (29x amplification, session cut off; S5). |
| D22 | **Process layout C** (S4):<br>• **spawner:** tiny and unsandboxed. Binds UDP, opens ptys, forks shells, hands pty fds over with SCM_RIGHTS.<br>• **proto:** keys, UDP, every protocol parser.<br>• **emu:** the VT parser.<br>proto and emu both run under Landlock deny-all (through `x/sys`), seccomp TSYNC (KILL on amd64 and arm64; arm64 was ERRNO until its CI soak passed, run 43626969195) and `DUMPABLE=0`. proto enforces a strict grammar on emu's replies. CI runs a KILL soak of at least 120 s for every Go upgrade and every architecture. Linux-only mechanisms sit behind a platform layer, and macOS is parked but expected (nothing may rule it out). *Amended 2026-11-27 (Dan): on macOS, proto and emu run under Seatbelt `sandbox_init` (deprecated) with our own SBPL profile strings (flags 0), plus `ptrace(PT_DENY_ATTACH)` in place of `DUMPABLE=0`. The profiles and their measured gaps are in `docs/spec/server.md` §10. Deprecated or private Apple APIs are acceptable when they are clearly better; when one breaks, we upgrade then. When Go declares SDK ≥ 27 in its Mach-O, darwin builds use `-ldflags=-macsdk=26.2`. Fallback: the private `sandbox_compile_string` and `sandbox_apply`. App Sandbox (entitlements) was tested and rejected. Order: the server runs on macOS first without the sandbox, and says so once in its log; the sandbox is the next slice. Until then the client's auto-install stays Linux-only, so only a Mac with mosey installed by hand or by Nix runs the server.* *Amended 2026-12-26 (Dan): on Windows (S15, S16, S17), the spawner holds the session's inbox ConPTY for the session's life; mosey ships no `conpty.dll`. Handles go to a role by inheritance at start and by `DuplicateHandle` later. The role links are named pipes in message mode with a DACL of the user alone. proto and emu run in an LPAC AppContainer (proto with `registryRead`, emu with no capability), in a job, with the S16 mitigations and a process DACL, all set by the spawner at `CreateProcess`. Each role checks its sandbox at start and refuses to run without it. Accepted gaps: no system-call filter, the roles can list other processes, and proto can read System32, HKLM and HKCU. Never CET shadow stacks or strict CFG (they break Go). Attach and discovery use `%LOCALAPPDATA%\mosey\run\SID-HEX\`, with an AF_UNIX `attach.sock` framed as on darwin. UDP binds 127.0.0.1 only, through `WSASocket` with the overlapped flag.* | The emulator is the sandbox that really contains an attacker. Splitting adds no measurable latency. |
| D23 | **Terminal emulator: `tuios.dev/vt`** (pure Go, pinned) behind a mosey-owned `Emulator` interface. libghostty, read directly, is the CI oracle. Bounds:<br>• window size clamped to 1000x500 (configurable);<br>• scrollback budgeted in cells, `min(10000, 1e6/cols)` lines;<br>• emu cgroup `MemoryMax` of 512 MiB; when it is hit, tell the client and rebuild. *Amended 2026-11-27 (Dan): on macOS the spawner starts emu with its own `posix_spawn` and the private `posix_spawnattr_setjetsam_ext` with a fatal limit of 512 MiB. A SIGKILL of emu that the spawner did not send, with `ru_maxrss` at or above the limit, means the limit was hit. There is no watchdog. `RLIMIT_DATA` and `RLIMIT_AS` are not used on macOS.*<br>A panic also means rebuild. The reply queue is bounded. The D9 allow-list is enforced at both ends, and the client's diff decoder is fuzzed. | It is the only candidate with no fuzz finding, it has the richest API, and it scored 36/36 on vttest (S2). Fork it if upstream stalls. |
| D24 | **Compression is always on** (stdlib flate per frame, with a bounded decoder). Padding and dictionary use are settled in the spec (`ssp.md` §9.2). | Mosh 1.4.0 compresses every update with no padding (measured black-box, S5). |
| D25 | **Agent forwarding replays the bind captured from the system ssh** (S3, option a′). *Amended 2026-12-02 (Dan): "okay go A on the SSH option". The bind is the bootstrap SSH connection's: captured from the system ssh, or made by mosey's own SSH from a host-key signature it verified (S10, `ssh.md` §6.3 option (a)). A read-only tap reads the server's signature over the exchange hash from the first key exchange, before NEWKEYS, where it is not encrypted. It counts only if the host key that known_hosts accepted verifies it over the session identifier. Then the bind is pinned and replayed as a captured one is.* *Amended 2026-12-03 (Dan), with D6: "Lets drop the real ssh". There is no system ssh, so nothing is captured: the bind is always the one mosey's own SSH made, as above. The decision is unchanged; the bullets below say how it is done now.*<br>• **Bootstrap:** the client opens a fresh connection with mosey's own SSH for each login, never a shared one.<br>• **Bind:** the server's signature over the exchange hash, read from the first key exchange, must verify with the host key that known_hosts accepted. Then the bind is pinned to that key.<br>• **Replay:** the bind is replayed at the start of every agent channel.<br>• **No trustworthy bind:** the agent is off.<br>Whether to forward follows the user's ssh config (`ForwardAgent yes` or `no`, `ssh.md` §3.1), and `-A`/`-a` override it. *Amended 2026-12-26 (Dan): a local Windows session has no mosey agent socket. Its shell gets the user's own `SSH_AUTH_SOCK`, or none. Forwarding into Windows sessions waits for a remote Windows server: Windows OpenSSH and Git's ssh need two endpoints (s17 §2.3).* | quoin-signer works unchanged. Destination-constrained agents work exactly as they do with `ssh -A`. |
| D26 | **Attach is exclusive** (v1). *Amended 2026-11-15 (Dan).* A new attach revokes every other transport and wipes its keys; the kicked client exits with "session taken over from <addr> at <time>". Only an explicit `mosey -s NAME HOST` takes over an attached session; a plain `mosey HOST` never steals one (D8 R1) and starts its own instead. The design keeps transports separate (SSP state per transport, size policy in one place, an attach-mode field reserved) so a shared mode can come later. | Simple, and it cuts off a stolen client. |
| D27 | **Terminal pass-through:**<br>• **OSC 52:** clipboard write always allowed (size-capped); read never.<br>• **OSC 8:** http, https and mailto only, at most 2048 B.<br>• **Titles:** bidi controls are stripped. | |
| D28 | *Amended 2026-11-15 (Dan).* **Agent forwarding is orthogonal to quoin: mosey forwards the agent as ssh -A does and has no quoin-specific code; anything quoin needs it does on its side.** Each agent channel is an opaque byte stream after the replayed bind (D25), and agent extension messages pass through untouched. The quoin-attest forwarder, the attester refusal and the exported handshake hash are removed. | Dan: mosey knowing about quoin "feels wrong… this should be orthogonal… a change we need to make on the quoin side independently". Any agent works the same over mosey and over stock `ssh -A`. |

## 3. Open

Everything from the first version of this section (O1–O9) was settled on
2026-11-14 after the spikes; see D5, D11, D12 and D20–D28. Still open:

| # | Question | Current position |
|---|---|---|
| O6 | NAT and firewall traversal (ICE/STUN over the SSH bootstrap) | After v1. B3 doesn't rule it out. |
| O9 | DPLPMTUD (RFC 8899) and ECN | After v1. Base 1200, as QUIC uses (D5). |
| O10 | Chaff tick and cost (D11) | **Closed** by Dan's decision, amended 2026-11-15 (Dan), in `docs/spec/ssp.md` §9.1: the tick stays **20 ms** at both ends, the server chaffing too (without it its echoes named every key); while chaffing, **every client datagram is padded to at least 64 B** (chaff and keystrokes alike), as the server's already are. Dan chose it from the measured train profile: keys exposed by size fall from 50% to 7% for 35% more client bytes while typing, nothing when idle. On the LAN and the spike-free profiles hiding was the same at every tick from 10 to 50 ms (2.0–5.0% of keys exposed, against 100% without chaff), and 20 ms adds about 20–30 ms to the median echo. Whether netsim's per-packet delay spikes or a time-based spike model is right stays a measurement to make (a black-box check on a real lossy path), not a reason to hold the decision. |
| O11 | Cell-diff wire format (D9) | **Closed.** S2's prototype was bigger than raw output at its cadence; the redesigned format (`screen.md` §5) passed its gate, `TestDiffNotBiggerThanRaw` in `internal/emu/gate_test.go`, with SSP timing and compression on (results table in `screen.md` §5.12). |
| O12 | Compression padding and dictionary (D24) | **Closed** by Dan's decision, in `docs/spec/ssp.md` §9.2, amended 2026-11-15 (Dan) for the client's chaffing floor: no dictionary, ever; every SSP datagram (data, acks, heartbeats) is padded so its sealed plaintext is at least 64 bytes from the server, and from the client 64 while it chaffs (O10) and 40 otherwise, when idle or not typing (S5's 16 bytes of input plus a keystroke's framing, so every keystroke is one size), rounded up with Padmé (PURBs, PoPETs 2019) above that and capped at the D5 limit. If the code cannot keep the 40 B floor apart from chaffing, 64 becomes the client's floor everywhere and the spec says so. S5 measured the server rule to keep 88% of flate's saving and give every keystroke echo one size (`docs/spikes/s5-netsim-ssp/padding.md`). The residual leak is threat-model R1. |
| O13 | Reconnect interval (D8 R3) | **Closed** by the sessions slice, in `docs/spec/bootstrap.md` §9.2.2: the client starts retrying after **15 s** without an authenticated packet [D: five of D11's 3 s heartbeats], then backs off 2 s, doubling to at most 60 s [D]; each try is a batch login, so it never asks the user anything (mosey's own SSH never asks in any case, `ssh.md` §4.3). The server counts a client silent for the same 15 s as detached, so R1 takes its session after a crash or reboot. |
| O14 | Idle timeout of a detached session (D8 R4) | **Default 7 days** [D] (Dan, 2026-11-15), then SIGHUP to the shell. The sessions slice kept it a constant (`bootstrap.md` §9.3): an option would need a ClientLine field or a server config file, neither cheap. |
| O15 | A background reconnect (D8 R3) that finds its session attached elsewhere | **Closed** by Dan, 2026-12-27: a retry never takes a session that another client holds. It takes its session only if the session is detached or still held by the retrying client's own credential. Otherwise it exits with D26's "session taken over" message. Only an explicit `mosey -s NAME HOST` takes over, so an explicit act wins over an automatic one (`bootstrap.md` §9.2.2). A retry names its session by id (and the credential it last held it with), not by name, so it can never attach a newer session that reused the name after the old one ended. Dan confirmed the same day that the id meets R3's "by name". |
| O16 | Client-side release signature check (D7) | **Parked** by Dan, 2026-11-15: to revisit with a small verifier; no large dependency. sigstore-go did it and was removed as too large (it took the binary from 9.9 to 21 MB and brought about 65 modules). Meanwhile the client checks a downloaded binary against `SHA256SUMS` only, and CI's GitHub build attestations are there for `gh attestation verify` by hand. |

## 4. Clean-room rules (D3)

- **Sources you may use**: the Mosh paper (Winstein & Balakrishnan, USENIX
  ATC 2012), mosh.org documentation and man pages, mailing-list design
  discussion, RFCs, other papers, and numbers or behaviour observed from
  black-box tests of the `mosh` binary.
- **Never read, copy, paraphrase or translate Mosh's source code**: not
  `terminaloverlay.cc`, `transportsender-impl.h`, the network code, or
  anything else. Numeric constants that the paper documents are facts and
  are fine to use. Where the paper doesn't give a value, measure Mosh as a
  black box or derive it ourselves, and note which in the spec.
- **Spec first**: `docs/spec/` describes SSP timing, prediction and framing
  in our own words, citing the paper section or RFC for each. The code is
  written from the spec.
- Each agent working on this repo is told these rules. Review checks for
  any sign of Mosh-derived code structure.

## 5. Spikes (done 2026-11-13)

All seven ran in parallel, each was adversarially reviewed and revised, and
each left `docs/spikes/<id>/FINDINGS.md` plus record code under
`spikes/<id>/`. They were S1 handshake, S2 terminal emulator, S3 agent
forwarding and session-bind, S4 privilege separation, S5 network simulator
and SSP, S6 prediction, and S7 remote-approval provenance (new, at Dan's
request). The decisions are in §2. Gaps they left:

- nothing ran on a real WAN, NAT or cellular path;
- fuzzing ran for minutes, not hours;
- no end-to-end quoin-sudo run (that needs root or a VM);
- the pieces have never run together.

## 6. Build

1. Implement in thin vertical slices on trunk, each starting with its own
   `docs/spec/` section (clean room, §4), then fuzzed, and tested against
   the S5 simulator. The first slice joins the spikes into a working whole:
   SSH bootstrap (B3 plus bind capture), the handshake, SSP over netsim and
   real UDP, layout C, tuios with cell diffs, and the client's renderer. Then
   resume, the agent channel, prediction, auto-upload, and chaff.
   (Done: slice 1, resume with exclusive attach, D8 and D26, auto-upload,
   D7, chaff, D11 and O10, agent forwarding, D15 and D25, and predictive
   echo, D12, and from Dan's amendments of 2026-11-15 the 64 B client
   chaff floor, O10 and O12, the removal of mosey's quoin-specific
   code, D28, GitHub build attestations on every release binary, D7
   (client-side checking of them parked, O16), and automatic and named resume with background reconnect,
   `-list`, `-kill` and the detached idle timeout, D8 R1–R4, O13 and
   O14, and the stable protocol, D8 V1, then simplified (Dan,
   2026-11-15) to one protocol number per layer and D7 using whatever
   mosey the host has, with one installed file (`~/.local/bin/mosey`
   since 2026-11-16, so hopping needs no rc file), and `-dir` and `-type` to
   start a new session in a directory with text typed into it once the
   shell has printed its prompt (Dan, 2026-11-16), so a
   session can stand in for a tmux one (Dan, 2026-11-15), and lines
   that scroll off the remote screen printed into the local terminal's
   own scrollback, so mosey needs no tmux for history (Dan, 2026-11-15;
   `screen.md` §2.5 and §8.7), with a fresh client reprinting one
   screenful of it on resume (Dan, 2026-11-16), and a flood held back
   while a client listens, so no line is cut, with a queue small enough
   that Ctrl-C stays prompt (Dan, 2026-11-16), and `mosey`
   alone, or `mosey localhost`, for a session on this machine with no
   ssh at all, as tmux does (Dan, 2026-11-16 and 2026-11-18;
   `bootstrap.md` §2.2), and `mosey HOST COMMAND`, as ssh takes one (Dan,
   2026-11-16; D8, `bootstrap.md` §9.2.3), and the tab's remote and root
   marks as a protocol rather than local process detection (Dan,
   2026-11-16; D9, `screen.md` §8.8). Dan
   closed O15 on 2026-12-27.)
2. `docs/threat-model.md` grows with the slices.
3. Release pipeline (D10) from the first commit. Then use it daily, on
   trains. (Done: CI releases every green trunk commit to GitHub Releases,
   with a NixOS VM test of the install path; the race detector runs in CI.
   The flake's package is the release binary, not a source build, named by
   `nix/release.json` on a tag-only child commit, bootstrap.md §4.6: Dan,
   2026-11-15.)
4. Anything quoin needs for remote approvals over mosey is a quoin change,
   made on quoin's side in its own session; mosey has no quoin-specific code
   and waits on nothing from quoin (D28).
5. Before 1.0: a formal model of the whole handshake and rekey that checks
   out, fuzzing running continuously, and an external security review
   (including `crypto/hpke`).

## 7. Sources (from the research passes)

- Winstein & Balakrishnan, *Mosh: An Interactive Remote Shell for Mobile
  Clients*, USENIX ATC 2012: https://mosh.org/mosh-paper.pdf
- Winstein, resume design, mosh-devel, July 2012:
  https://mailman.mit.edu/pipermail/mosh-devel/2012-July/000239.html
- WezTerm multiplexing (SSH bootstrap, then TLS, then automatic
  reconnect): https://wezterm.org/multiplexing.html
- tmux `resize.c` (window-size strategies with several clients):
  https://sources.debian.org/src/tmux/3.5a-3/resize.c
- Go crypto audit (Trail of Bits, 2025): https://go.dev/blog/tob-crypto-audit
- flynn/noise nonce advisory:
  https://github.com/flynn/noise/security/advisories/GHSA-g9mp-8g3h-3c5c
- PQNoise (CCS 2022): https://www.cryptojedi.org/papers/pqnoise-20220519.pdf
- Identity misbinding with raw-public-key TLS 1.3:
  https://mailarchive.ietf.org/arch/msg/tls/NaXngZTt_yTXhWGUNj85TBBdjQI/
- RFC 9221 (QUIC datagrams), RFC 4254 (SSH channels), RFC 6298 (RTO),
  RFC 6479 (anti-replay), RFC 8445 (ICE), RFC 8489 (STUN), RFC 8899
  (DPLPMTUD), RFC 9407 (Tetrys)
- Terminal emulator vulnerability survey (Leadbeater):
  https://dgl.cx/term
- tuios.dev/vt: https://pkg.go.dev/tuios.dev/vt
- go-landlock:
  https://github.com/landlock-lsm/go-landlock/blob/main/README.md
- Sprout (NSDI 2013; doesn't suit apps that don't saturate the link):
  https://www.cs.princeton.edu/courses/archive/spring21/cos563/papers/sprout.pdf
- POLYCORN (NSDI 2023, high-speed-rail LTE):
  https://www-users.cse.umn.edu/~fengqian/paper/polycorn_nsdi23.pdf
- engarde (duplicating WireGuard traffic over several links):
  https://github.com/porech/engarde
- Network simulator references: marcopolo/simnet (synctest),
  kasader/flakenet, pion/transport/vnet; Mahimahi (record and replay of
  cellular links)
- Mosh PRs: #1403 (CSI cap), #1410 (wide-character prediction), #696/#1297
  (agent forwarding), #1442 (IPv6-only)
