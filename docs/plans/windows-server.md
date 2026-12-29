# The Windows server: build plan

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Written on 2026-12-29. The decisions are in `PLAN.md`: D7, D8, D9,
D10, D14, D22 and D25, as amended 2026-12-26. The evidence is in
`docs/spikes/s15-conpty`, `s16-win-sandbox` and `s17-win-layout`.

## 1. Goal

`mosey localhost` and `moseygui` on a Windows machine start and resume
local sessions. A session runs Git bash, PowerShell or cmd under the
inbox ConPTY. It survives a closed window, sleep and a locked screen.

Not in scope:

- Remote clients to a Windows host (D10). No firewall rule, no install
  over SSH (D7), no agent forwarding into a Windows session (D25).
- `-close-if-idle` (D8).
- Detection of password prompts (s15 §9.4). `EchoOff` is false.

## 2. The shape

The layout is layout C, the same as on Unix (D22):

| Role | Unix | Windows |
|---|---|---|
| spawner | binds UDP, opens the pty, forks the shell, pushes fds with SCM_RIGHTS | binds UDP with `WSASocket`, holds the ConPTY, starts the shell, builds the sandbox at `CreateProcess`, pushes handles by inheritance and `DuplicateHandle` |
| proto | keys, UDP, the parsers | the same code; asks the spawner to resize |
| emu | the VT parser | the same code |

Most of `internal/server` is portable logic. The work is in the files
that already sit behind a platform seam. Today these packages use Unix
system calls:

| Package | Lines | Files with Unix calls |
|---|---|---|
| `pty` | 1,058 | `pty_unix.go`, `pty_linux.go`, `pty_darwin.go`, `idle.go`, `program_darwin.go` |
| `ipc` | 2,715 | `ipc.go`, `ipc_linux.go`, `ipc_darwin.go`, `stream.go` |
| `spawn` | 293 | `spawn_darwin.go` |
| `sandbox` | 1,901 | `sandbox_linux.go`, `landlock_linux.go`, `sandbox_darwin.go` |
| `server` | 11,185 | 15 files, for example `spawner_unix.go`, `protorole.go`, `attach.go` |
| `install` | 344 | `install_unix.go` (not needed: D7) |
| `emu` | 1,155 | none |

## 3. Slices

Each slice is one or more commits on trunk. Each commit passes
`mise run check`. The Windows binary keeps its refusal of `--serve`
until slice 8, so no release has half a server.

0. **Spec first.** Give `docs/spec/server.md` a Windows form of §2.2
   (the UDP socket), §2.4 (teardown), §2.5 (the shell's environment),
   §2.6 (the run directory), §2.7 (no agent socket) and §3.1 (ipc
   framing). Add a section on the Windows sandbox, as §10 does for
   macOS.
1. **`pty` on ConPTY.** `CreatePseudoConsole`, `ResizePseudoConsole`,
   `ClosePseudoConsole`, and the start of a process on it with
   `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`. `EchoOff` and `Echoes` return
   false. The root mark comes from the elevation of the shell's token
   (D9). Tests run a real ConPTY on the CI runner.
2. **`ipc` on named pipes.** Message-mode named pipes for the role
   links, with a DACL of the user alone. A Windows form of "fds in
   flight": the sender duplicates a handle into the receiver with
   `DuplicateHandle`, and the receiver confirms. The attach socket is
   AF_UNIX with the darwin framing. The peer check reads the client's
   token user.
3. **`sandbox` on Windows.** The AppContainer profiles `mosey.proto` and
   `mosey.emu`. A builder for the `CreateProcess` attributes: security
   capabilities, LPAC, the handle list, the child-process policy, the
   mitigations, and the job. The role's own check at start, which
   refuses to run without the sandbox (fail closed).
4. **`spawn` on Windows.** `DETACHED_PROCESS`,
   `CREATE_NEW_PROCESS_GROUP` and `CREATE_BREAKAWAY_FROM_JOB`, with a
   retry without breakaway. `CREATE_NO_WINDOW` when the parent is
   moseygui.
5. **The UDP socket.** `WSASocket` with the overlapped flag, bound to
   127.0.0.1, so that the handle can go to proto.
6. **The spawner.** `spawner_windows.go`: the run directory
   `%LOCALAPPDATA%\mosey\run\SID-HEX\` with a DACL check, the shell
   order of D14, code page 65001, the user's own `SSH_AUTH_SOCK`, the
   resize message from proto, and `-kill`, which closes the ConPTY.
7. **proto and emu on Windows.** The roles get their handles, check
   their sandbox, and run the same loops as on Unix.
8. **Turn it on.** `internal/app` allows `--serve` and local sessions on
   Windows. moseygui starts the server with `CREATE_NO_WINDOW`. The
   guard test `internal/app/windows_imports_test.go` changes in the same
   commit: it then keeps `golang.org/x/sys/unix` and `install` out, not
   the server. `AGENTS.md` changes with it.
9. **CI and docs.** The `windows` CI job runs the server tests.
   `docs/install.md` and `architecture.md` describe the Windows server.

## 4. Tests

- Unit tests run on the `windows-latest` runner. It runs as the
  built-in Administrator, so its tokens are elevated. A test that needs
  a normal token says so and skips there.
- The end-to-end test starts a real local session through ConPTY and
  types into cmd. It does not need Git bash or PowerShell 7 on the
  runner.
- Live tests on `dan-desktop-win` after slices 1, 6 and 8:
  - each of Git bash, `pwsh`, Windows PowerShell and cmd,
  - vim and less in Git bash,
  - a resume after the window closes,
  - a session from moseygui with no console window.

  Before the tests, update Git for Windows and install PowerShell 7
  with scoop (s15 §8).

## 5. Risks

1. **The handle push.** No spike moved a live ConPTY pipe and a UDP
   socket through the full spawner-to-proto path. S16 and S17 tested
   each part alone.
2. **The CI runner.** Sandbox and DACL tests behave differently under
   the built-in Administrator. The driver pipe test showed this in CI.
3. **Go and the mitigations.** A Go upgrade can need a change to the
   mitigation set. CET shadow stacks and strict CFG already break Go.

## 6. Size

About 60 to 90 commits. This is an estimate.
