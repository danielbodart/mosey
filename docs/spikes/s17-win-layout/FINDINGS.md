# S17: the process layout and IPC of a Windows mosey server

Spike code: `spikes/s17-win-layout/` (module `mosey.spike/s17-win-layout`,
Go 1.27, `CGO_ENABLED=0`, only `golang.org/x/sys`). One binary, `s17.exe`,
with subcommands. The same source built with `-H=windowsgui` is
`s17gui.exe`, the GUI-subsystem parent. Scripts for the machine are in
`spikes/s17-win-layout/scripts/`. Raw evidence is in `data/` next to this
file: `s17.log` (every line the spike wrote, with window titles of other
programs removed) and three cropped screenshots.

Machine: dan-desktop-win, Windows 11 build 26300, Bitvise SSH Server 9.69,
Windows Terminal 1.25 (the default terminal), Git for Windows from scoop
(`C:\Users\dan\scoop\apps\git\current`), Windows OpenSSH 9.5 in
`System32\OpenSSH`. Date: 2026-12-24.

Marks: **[M]** measured here, with the log line or screenshot named;
**[doc]** Microsoft or vendor documentation, not measured; **[src]** read
in the Go standard library source (Go 1.27). Nothing here comes from Mosh.

S15 (ConPTY) and S16 (sandboxing proto and emu) run beside this spike.
This spike does not measure ConPTY or the sandbox. Where the layout
depends on them, it says so.

## 1. The answer

**Layout C carries over to Windows.** The same four roles work: launcher,
spawner, proto, emu. Each mechanism has a measured Windows replacement.
Nothing measured rules the layout out.

| Linux mechanism | Windows replacement | measured |
|---|---|---|
| `setsid` and exec of the spawner | `CreateProcess` with `DETACHED_PROCESS \| CREATE_NEW_PROCESS_GROUP \| CREATE_BREAKAWAY_FROM_JOB` | [M] §2.1 |
| only the chosen fds go to the spawner | `PROC_THREAD_ATTRIBUTE_HANDLE_LIST` (Go's `os/exec` does it) | [M] §2.5 |
| `SOCK_SEQPACKET` socketpair | named pipe, `PIPE_TYPE_MESSAGE`, one instance, user-only DACL | [M] §2.2 |
| `MSG_TRUNC` on a short read | `ERROR_MORE_DATA` | [M] §2.2 |
| `SCM_RIGHTS` | the spawner pushes handles into proto with `DuplicateHandle`; a socket with `WSADuplicateSocket` | [M] §2.2 |
| `SO_PEERCRED` | `GetNamedPipeClientProcessId` or `ImpersonateNamedPipeClient`, then the token's user SID | [M] §2.2 |
| `R/mosey/SID-HEX/attach.sock` | `%LOCALAPPDATA%\mosey\run\SID-HEX\attach.sock`, AF_UNIX stream, framed as on darwin | [M] §2.3 |
| agent socket for the shell | a named pipe for Windows OpenSSH; a Cygwin socket file for Git's ssh. One `SSH_AUTH_SOCK` cannot serve both | [M] §2.4 |
| UDP on the wildcard | `127.0.0.1` for a local session: no firewall prompt | [M] §2.6 |

The five findings that matter most:

1. **The spawner needs `DETACHED_PROCESS` and `CREATE_BREAKAWAY_FROM_JOB`.**
   A child that shares the console dies when its Windows Terminal window
   closes: each gets `CTRL_CLOSE_EVENT` and is killed about 5 s later
   [M]. A child in the Bitvise job dies when the SSH command ends [M].
   With both flags the child survives the window, the parent, the SSH
   command and the SSH connection [M]. Breakaway is refused only in a job
   without `BREAKAWAY_OK`; then retry without it [M].
2. **A GUI parent must start `mosey --serve` with `CREATE_NO_WINDOW`.**
   Without it, the console child of moseygui gets a new, visible Windows
   Terminal window [M, screenshot]. That is the flash. With
   `CREATE_NO_WINDOW` there is no window, and the stdin and stdout pipes
   still work [M].
3. **Named pipes in message mode are a good seqpacket.** Boundaries hold,
   a short read gives `ERROR_MORE_DATA`, and 1 MiB messages pass whole
   through a 64 KiB buffer [M]. **Always set an explicit DACL.** The
   default DACL lets Everyone and Anonymous read [M].
4. **Handles move one way: the spawner pushes them.** `DuplicateHandle`
   into proto works for files and sockets [M]. A pushed socket works with
   Go's `net` package only if the spawner never gave it to Go's netpoller:
   make it with `WSASocket(..., WSA_FLAG_OVERLAPPED)`, bind it, then
   `WSADuplicateSocket`. proto then wraps it with `net.FilePacketConn`
   [M]. A socket from `net.ListenPacket` gives `The parameter is
   incorrect` [M].
5. **The agent for a shell is two endpoints, not one.** Windows OpenSSH
   accepts a named pipe in `SSH_AUTH_SOCK` [M]. Git for Windows' ssh
   accepts only a Cygwin socket file [M]. Windows OpenSSH, given the
   socket file, writes its request into the file and breaks it [M]. So a
   session must choose `SSH_AUTH_SOCK` by the ssh the user runs.

## 2. Evidence

### 2.1 Detached sessions (question 1)

`s17 launch -flags F` starts `s17 child`, which writes a heartbeat file
each second and logs any console event Go gives it as a signal. `s17
alive` reads the heartbeats later. The children ran for 15 min and were
killed by pid at the end.

**Where the parents are** [M, `info` lines]:

| parent | session | job | job limits |
|---|---|---|---|
| a Bitvise SSH command | 0 | yes | `BREAKAWAY_OK` |
| a scheduled task (`/it`) | 3 (console) | yes | none: breakaway is refused |
| a tab of Windows Terminal | 3 | **no** | - |
| a GUI program started by Explorer | 3 | yes | `BREAKAWAY_OK` |

Windows Terminal does not put a tab's processes in a job [M]. Explorer
does put a program it starts in a job, which allows breakaway [M].
The Bitvise SSH command runs with an elevated token (`IsElevated` true)
in session 0 [M].

**Closing the Windows Terminal window** (one tab; `WM_CLOSE` to the
window, as the close button does) [M, 23:35:11 to 23:35:21]:

| flags of the child | after the window closed |
|---|---|
| none | `SIGTERM` (CTRL_CLOSE_EVENT), killed about 5 s later |
| `CREATE_NEW_PROCESS_GROUP` | the same |
| `CREATE_BREAKAWAY_FROM_JOB` | the same |
| `DETACHED_PROCESS` | lives |
| `CREATE_NO_WINDOW` | lives |
| `DETACHED_PROCESS \| CREATE_NEW_PROCESS_GROUP` | lives |
| `DETACHED_PROCESS \| CREATE_BREAKAWAY_FROM_JOB` | lives |
| `CREATE_NO_WINDOW \| CREATE_BREAKAWAY_FROM_JOB` | lives |

The three console children were killed one after the other, 5 s apart
(23:35:11.9, :16.9, :21.9). A handler for the event does not save the
child: Go's handler took the event, and Windows killed the process anyway.

**The Bitvise SSH command ending** [M, 23:32 to 23:33]:

| flags of the child | the ssh command | the child |
|---|---|---|
| none, `CREATE_NEW_PROCESS_GROUP`, `CREATE_BREAKAWAY_FROM_JOB` | does not return until the child exits | dies when the client gives up (none, new group); lives (breakaway) |
| `DETACHED_PROCESS`, `CREATE_NO_WINDOW`, `DETACHED_PROCESS \| CREATE_NEW_PROCESS_GROUP` | returns at once | **dies** when the command ends |
| `DETACHED_PROCESS \| CREATE_BREAKAWAY_FROM_JOB` (with or without a new group), `CREATE_NO_WINDOW \| CREATE_BREAKAWAY_FROM_JOB`, `CREATE_NEW_CONSOLE \| CREATE_BREAKAWAY_FROM_JOB` | returns at once | lives |

A child on the session's console holds the command open, as a copy of
ssh's pipes does on Linux (server.md §1.1). Bitvise ends its job's
processes when the command ends, so breakaway is needed. A child started
by a separate SSH connection, with `DETACHED_PROCESS |
CREATE_BREAKAWAY_FROM_JOB`, lived after that connection closed [M,
`conn-detached+breakaway`]; `DETACHED_PROCESS` alone died.

**A job of the parent's own** [M, `ssh-job*` lines]:

| parent's job | child flags | result |
|---|---|---|
| `KILL_ON_JOB_CLOSE` | `DETACHED_PROCESS` | child killed when the parent exits |
| `KILL_ON_JOB_CLOSE` | `+ CREATE_BREAKAWAY_FROM_JOB` | `CreateProcess`: Access is denied |
| `KILL_ON_JOB_CLOSE \| BREAKAWAY_OK` | `DETACHED_PROCESS` | child killed when the parent exits |
| `KILL_ON_JOB_CLOSE \| BREAKAWAY_OK` | `+ CREATE_BREAKAWAY_FROM_JOB` | child lives |

So the launcher tries breakaway first, and on Access denied starts the
spawner without it. Then the session lives only as long as that job.
Programs that run terminals in a kill-on-close job without
`BREAKAWAY_OK` would end the session; none on this machine does.

**A GUI parent** (`s17gui.exe`, started by Explorer, exits at once after
its children start) [M, 23:36:39]: every child lived after the parent
exited, with any flags. The child with no flags got a new console, which
Windows Terminal showed as a new window titled with the program's path
[M, `data/gui-parent-console-child-window.png`].

**Logoff and shutdown:** not measured, because a logoff would end the
user's desktop. Windows ends every process of the logon session at logoff
[doc: "Logging off", Win32 docs]. Go gives the console events
`CTRL_LOGOFF_EVENT` and `CTRL_SHUTDOWN_EVENT` as `SIGTERM` [src:
os/signal docs]. A detached process has no console and gets no event.
**Expect every local session to die at logoff and at shutdown.** There is
no equivalent of systemd's linger.

### 2.2 Role IPC (question 2)

`s17 pipeserver` makes a pipe and starts `s17 pipeclient` as a separate
process [M, 23:26:40 and 23:47:46].

The pipe: `CreateNamedPipe` with `PIPE_ACCESS_DUPLEX |
FILE_FLAG_FIRST_PIPE_INSTANCE`, `PIPE_TYPE_MESSAGE | PIPE_READMODE_MESSAGE
| PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS`, buffers of 64 KiB, and SDDL
`D:P(A;;GA;;;<user SID>)`.

| check | result |
|---|---|
| writes of 1, 2 and 3 bytes, read with a 65537-byte buffer | three reads of 1, 2 and 3 bytes |
| a 100-byte message read with a 10-byte buffer | 10 bytes and `ERROR_MORE_DATA`; the next read gives the other 90 |
| a 65536-byte and a 1 MiB message | each read whole in one read |
| a zero-length write | a read of 0 bytes, no error. So a zero-length read is not EOF |
| a second pipe of the same name with `FILE_FLAG_FIRST_PIPE_INSTANCE` | Access is denied |
| a second instance of the same name without the flag | made |
| a token with the user SID deny-only, user-only DACL | Access is denied, for read and for read+write |
| the same token, default DACL, non-elevated | read+write denied; **read allowed** |
| the same token, default DACL, elevated (Bitvise) | read and read+write **allowed** |
| the default security descriptor, non-elevated | `O:<user>D:(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;<user>)(A;;FR;;;WD)(A;;FR;;;AN)` |
| the default security descriptor, elevated | `O:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;BA)(A;;FR;;;WD)(A;;FR;;;AN)` |
| `GetNamedPipeClientProcessId` | the client's pid; its token's user SID is ours |
| `ImpersonateNamedPipeClient`, client opened with `SECURITY_SQOS_PRESENT \| SECURITY_IDENTIFICATION` | works before and after the first read; thread token user is ours, level Identification |
| client: `GetNamedPipeServerProcessId` | the server's pid; its token's user SID is ours |
| client: the pipe's owner SID | `S-1-5-32-544` (Administrators) when the server is elevated. So check the server's token, not the owner |
| a file handle, `DuplicateHandle` into the client, our copy closed | the client reads the file through it |
| a UDP socket, `WSADuplicateSocket` + the client's `WSASocket` | the client receives a datagram; our copy is closed first |
| a UDP socket, `DuplicateHandle` | the client receives a datagram |
| `net.FilePacketConn` on a socket that Go's `net` made first | `The parameter is incorrect` |
| `net.FilePacketConn` on a raw `WSASocket(OVERLAPPED)` socket passed by `WSADuplicateSocket` | works; `ReadFrom` gets the datagram |

`s17 filesock` shows why in one process [M, 23:47:23]: a fresh overlapped
socket wraps; a socket made without `WSA_FLAG_OVERLAPPED` does not; a
duplicate of a socket that Go's netpoller holds does not. Go's
`net/file_windows.go` duplicates the socket again and binds the copy to
its completion port [src]. A socket already bound to a completion port
cannot be bound again, which is the most likely reason for the error.

**`DuplicateHandle` needs `PROCESS_DUP_HANDLE` on the target.** That
right on a process is as good as full control of it [doc:
"Process Security and Access Rights"]. So the spawner opens proto and
pushes handles into it, and nothing ever gets that right on the spawner.
That keeps the Linux rule: fds travel on the spawner's messages only
(server.md §3.1). The receiver learns the handle's value from the next
message.

**AF_UNIX for comparison** (`s17 afunix`) [M, 23:26:40]:

| check | result |
|---|---|
| `socket(AF_UNIX, SOCK_STREAM)` | works |
| `SOCK_DGRAM` | error 10047 (WSAEAFNOSUPPORT) |
| `SOCK_SEQPACKET` | error 10044 (WSAESOCKTNOSUPPORT) |
| `SIO_AF_UNIX_GETPEERPID` (`0x58000100`) on an accepted socket | the dialer's pid; its token's user SID is ours |
| the socket file | a reparse point; mode `Srw-rw-rw-`; its DACL is the directory's, inherited (SYSTEM, Administrators, the user) |

AF_UNIX on Windows has no `SCM_RIGHTS` [doc: "AF_UNIX comes to Windows",
2017]. So handles still move by `DuplicateHandle`.

**Verdict for role IPC: named pipes, message mode.** They keep message
boundaries as seqpacket does, so the Linux message code carries over
without darwin's length frames. They have a DACL per pipe, a peer check,
and a squat guard. For B and the role links the pipe name need not be
known to anyone: the creating process opens the other end itself and
passes it down by handle list (§2.5), with one instance only. AF_UNIX is
the better fit for the attach socket (§2.3), because it lives in a
directory.

### 2.3 Attach and agent sockets (question 3)

**Where R is.** Two choices were measured:

- **A directory: `%LOCALAPPDATA%\mosey\run\SID-HEX\`.** The profile's
  DACL is inherited: SYSTEM, Administrators and the user [M, the socket
  file's descriptor]. An AF_UNIX `attach.sock` in it gives the peer pid
  [M]. The attach protocol is messages, so it needs darwin's 4-byte
  frames (server.md §3.1). The listing is the directory listing, as on
  Linux.
- **The pipe namespace: `\\.\pipe\mosey-<user SID>-<SID-HEX>`.** The
  namespace is one for the whole machine. A listing showed 242 pipes,
  system ones (`lsass`, `ntsvcs`, `srvsvc`) and another user program's
  pipe with a user SID in its name [M, `listpipes`]. So every user sees
  every session id. Another user can make the name first; the spawner
  then gets Access denied from `FILE_FLAG_FIRST_PIPE_INSTANCE` [M], and
  a client must check the server's token user before it sends a
  credential [M, `GetNamedPipeServerProcessId`].

**Recommendation: the directory.** It keeps session ids private, needs
no squat guard, and uses the same code shape as Linux and darwin.

**The agent for a shell.** `s17 fakeagent` answers
`SSH_AGENTC_REQUEST_IDENTITIES` with no keys. `ssh-add -l` of each ssh
was pointed at each listener [M, 23:41 to 23:44]:

| `SSH_AUTH_SOCK` | Windows OpenSSH 9.5 `ssh-add` | Git for Windows `ssh-add` |
|---|---|---|
| `\\.\pipe\NAME` (or `//./pipe/NAME`) | **works** | "Device or resource busy"; opened the pipe as a file and sent nothing |
| an AF_UNIX path (Windows or `/c/...` form) | "Unknown error" | "Permission denied" |
| a Cygwin socket file (`!<socket >PORT s GUID`, SYSTEM attribute, a loopback TCP port and a 16-byte secret) | "invalid format"; it **wrote its request into the file** | **works**, both path forms |

Git's own `ssh-agent -a` makes the same socket file, byte for byte in
form: `!<socket >52462 s BA45FF57-E9CD8CF4-57763252-44169A30`, a NUL,
attributes `A S` [M, black box]. In `strace`, Git's ssh-add sends the
secret, reads it back, sends `(pid, uid, gid)` and reads the server's
[M, `cygtrace.txt`]. After Windows OpenSSH's `ssh-add` touched the socket
file, its first bytes were `00 00 00 01 0B`, the agent request, and Git's
ssh-add then failed with "Bad file descriptor" [M, `cygwin-then.cmd`].

So, for D25 forwarding into a Windows session, the spawner would serve
two endpoints for one agent channel: a named pipe for Windows OpenSSH,
PowerShell and cmd, and a Cygwin socket file for Git's bash and Git
itself. `SSH_AUTH_SOCK` would be the pipe in PowerShell and cmd, and the
socket file in Git's bash. Git run from PowerShell uses its own ssh by
default, which would then fail on the pipe. Not implemented, as asked.

For a **local** session there is a simpler rule. Windows OpenSSH with no
`SSH_AUTH_SOCK` uses `\\.\pipe\openssh-ssh-agent`, the system agent
service [doc: Win32-OpenSSH wiki]. That pipe was absent here: the service
does not run on this machine [M, `listpipes`]. A local session's shell is
on the same machine as the user's agent, so it can keep the user's own
`SSH_AUTH_SOCK`, or none, unchanged.

### 2.4 Session discovery and resume (question 4)

With the directory of §2.3, a new client lists
`%LOCALAPPDATA%\mosey\run\`, checks each entry, connects to each
`attach.sock` and reads the greeting, as on Linux (server.md §2.6).

How each side proves it is the same user:

- **The directory.** Its DACL admits only SYSTEM, Administrators and the
  user [M]. The spawner checks, before it makes `SID-HEX`, that the
  directory's owner is the user and that its DACL allows only the
  user, SYSTEM and Administrators. This takes the place of
  the Linux `lstat` check of mode 0700.
- **The spawner checks the client:** `SIO_AF_UNIX_GETPEERPID`, then
  `OpenProcess` and `OpenProcessToken`, then the token's user SID equals
  its own [M].
- **The client checks the spawner:** the same ioctl works on the
  connecting side too [doc: afunix.h; not measured on the client side].
  With pipes it is `GetNamedPipeServerProcessId` [M].
- A pid can be reused after its process exits. The check happens while
  the connection is open, and the peer holds the connection, so its pid
  cannot be reused during the check. With pipes,
  `ImpersonateNamedPipeClient` at Identification level reads the SID
  from the connection itself, with no pid at all [M].
- Administrators can open the directory and the processes. On Windows
  they are as powerful as root is on Linux, so this changes nothing.

### 2.5 The local launch path (question 5)

`s17 localclient` starts `s17 launcher` with pipes on stdin and stdout,
as the client starts `mosey --serve`. The launcher reads the line, makes
B (a message pipe, user-only, one instance), opens B's other end
inheritable, starts `s17 spawner` with only that handle, relays the
spawner's line and exits [M, 23:27:04 and 23:45:30].

| how the launcher starts the spawner | stdout EOF at the client |
|---|---|
| `CreateProcess` with `STARTUPINFOEX` and `PROC_THREAD_ATTRIBUTE_HANDLE_LIST = [B]` | 26 ms |
| Go `os/exec` with `SysProcAttr{CreationFlags, AdditionalInheritedHandles: [B]}` | 48 ms |
| `CreateProcess` with `bInheritHandles` and no list (the naive way) | **10.06 s**: when the spawner exited |

The naive way gives the spawner the client's pipes, and EOF waits for
the spawner. Go's `os/exec` already uses the handle list for the
standard handles and `AdditionalInheritedHandles` [src:
`syscall/exec_windows.go`]. So production code can use `os/exec`.
`ExtraFiles` does not exist on Windows [src]; the spawner learns B's
handle value from its arguments.

The spawner broke away from the Bitvise job, had no console, and lived
on after the launcher and the client exited, from Bitvise, from a
Windows Terminal tab (and after that tab's window closed), and from the
GUI parent [M]. With `os/exec`, a nil stdin and stdout become `NUL`
(file type 2, character) [M]; with the raw handle list they are absent
(0).

From the GUI parent, `os/exec` with no flags gave the launcher a console
window (`consolewindow=0x30aae`) and took 178 ms; with
`CREATE_NO_WINDOW` there was no window and it took 73 ms [M].

### 2.6 UDP on loopback and the firewall (question 6)

Two copies of `s17.exe` under new names, which the firewall had never
seen, each bound a UDP port in the desktop session (non-elevated, via the
scheduled task) [M, 23:37:15 and 23:37:21]:

| program | bind | firewall prompt |
|---|---|---|
| `s17-fw-lo.exe` | `127.0.0.1:60017` | **none** [`data/fw-loopback-no-prompt.png`] |
| `s17-fw-any.exe` | `0.0.0.0:60018` (Go bound `[::]`) | **"Do you want to allow public and private networks to access this app?"** [`data/fw-wildcard-prompt.png`] |

A loopback datagram reached both. The prompt came within 5 s of the
bind and stayed after the program exited.

**The prompt is still open on dan-desktop-win.** `WM_CLOSE` to its window
(class `Shell_SystemDialogProxy`, owned by `PickerHost.exe`) removed the
proxy window but not the dialog. `WM_SYSCOMMAND SC_CLOSE` and Escape found
no window after that. UI Automation from the desktop session could not see
the dialog. Nobody pressed Allow. **Dan: press Cancel on it.** Cancel can
add a block rule for `s17-fw-any.exe` [doc]; that program is only this
spike.

**Recommendation:** a local session binds `127.0.0.1` only. It never
prompts, and nothing off the machine can reach it. A Windows server for
remote clients would need the wildcard, and so a prompt that only an
administrator can accept, or a rule made by an installer.

## 3. The layout sketch

```
 moseygui.exe (GUI) or mosey.exe (console)            the client
   │ os/exec, CREATE_NO_WINDOW (from the GUI); stdin/stdout pipes
   ▼
 mosey.exe --serve                                     launcher, seconds
   │ reads ClientLine; makes B (message pipe, 1 instance, user-only DACL)
   │ os/exec: DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
   │          | CREATE_BREAKAWAY_FROM_JOB (retry without on Access denied)
   │          AdditionalInheritedHandles = [B's other end]; stdio = NUL
   ▼
 mosey.exe --serve=spawner                             spawner, the session
   │ unsandboxed; no console; out of every job it could leave
   │ UDP: WSASocket(OVERLAPPED), bind 127.0.0.1 (local) — never into net
   │ ConPTY + shell (S15): PowerShell, cmd or Git bash
   │ attach.sock (AF_UNIX, framed) in %LOCALAPPDATA%\mosey\run\SID-HEX\
   │ agent endpoints only for a forwarded agent (§2.3)
   │
   ├──► mosey.exe --serve=proto     S16's sandbox
   │      gets, pushed by the spawner (DuplicateHandle / WSADuplicateSocket):
   │      the UDP socket, the ConPTY pipe ends, its end of the emu pipe,
   │      AgentConn and UIConn handles
   │      links: spawner<->proto and proto<->emu are message pipes,
   │      each made by the spawner, other end given by handle list
   │
   └──► mosey.exe --serve=emu       S16's sandbox
          holds only its message pipe to proto
```

Who holds what:

| role | holds | gets handles from | gives handles to |
|---|---|---|---|
| launcher | the client's pipes, B's server end | nobody | the spawner, by handle list at start |
| spawner | B, the ConPTY, the shell's process, the attach listener, the UDP socket until proto has it | nobody | proto, by `DuplicateHandle` and `WSADuplicateSocket`; emu and proto at start, by handle list |
| proto | keys, the UDP socket, the ConPTY pipes, the links | the spawner only | nobody |
| emu | one pipe to proto | its start only | nobody |

How it maps to D22 (layout C):

- The roles, their order and what each holds are the same.
- "hands pty fds over with SCM_RIGHTS" becomes "pushes handles with
  `DuplicateHandle`". The rule that only the spawner sends handles
  stays, and it is stronger: proto and emu never hold
  `PROCESS_DUP_HANDLE` on another process.
- Landlock, seccomp and `DUMPABLE=0` have no Windows counterpart here.
  S16 measures the candidates (AppContainer, restricted tokens, job
  limits, process mitigation policies).
- One likely change needs S15's answer: on Linux proto resizes the pty
  on the master fd. A ConPTY resizes through its `HPCON`, in the process
  that made it. If proto cannot hold the `HPCON`, resize becomes a
  message from proto to the spawner.

## 4. Where the decisions would need an amendment

Listed, not decided:

1. **D10 (as amended 2026-12-24) and AGENTS.md:** the Windows mosey is a
   client only, and must not link `internal/server`, `ipc`, `pty`,
   `sandbox`, `spawn`, `install` or `emu`. A Windows server reverses
   that.
2. **D22:** SCM_RIGHTS, Landlock, seccomp, `DUMPABLE=0` and the KILL soak
   are Linux words. Windows needs its own list: handle pushing (this
   spike), the sandbox (S16), and a soak equivalent.
3. **D14:** "login shells, as with SSH". Windows has no login shell.
   Which shell starts (PowerShell, cmd, Git bash), and how the user
   picks it, needs a rule.
4. **D8 R4 and `-kill`:** "SIGHUP to its shell". Windows has no SIGHUP.
   The nearest is closing the ConPTY, which gives the console's
   processes `CTRL_CLOSE_EVENT` and kills them about 5 s later [M,
   §2.1]. The "idle shell" test of `-close-if-idle` (no other processes
   in its session) needs a Windows form (S15: the console's process
   list).
5. **D8, lifetime:** sessions die at logoff and shutdown (§2.1).
   Linux local sessions survive a logout with linger. The text should
   say what Windows gives.
6. **D25 and server.md §2.7:** one agent socket in `SSH_AUTH_SOCK`. On
   Windows it is two endpoints chosen by the shell (§2.3), or no
   forwarding into Windows sessions. Peer check: the pipe client's
   token user, not `SO_PEERCRED`'s uid-or-root.
7. **server.md §2.2 (the UDP socket) and D11/D21:** a local Windows
   session binds `127.0.0.1` only. Roaming does not apply to it.
8. **server.md §2.6 (R):** `%LOCALAPPDATA%\mosey\run`, with a DACL check
   in place of the mode check.
9. **D7:** install to `~/.local/bin/mosey` and the remote auto-copy are
   for unix hosts. A Windows server reached over SSH (Bitvise, Windows
   OpenSSH) would need its own rule; it would also run elevated in
   session 0 under Bitvise [M, §2.1].
10. **ipc framing (server.md §3.1):** "SOCK_SEQPACKET on Linux, framed
    stream on darwin" gains "message pipe on Windows" for the role
    links, and "framed AF_UNIX stream" for attach.

## 5. Decisions for Dan, with a recommendation each

1. **Allow a Windows server, for local sessions first?**
   Recommendation: yes, local only. Remote clients to a Windows server
   come later. That avoids the firewall prompt, the elevated session-0
   token and D7's install path.
2. **Role IPC: named message pipes, or AF_UNIX with frames?**
   Recommendation: named message pipes for the role links. They are
   seqpacket in all but name, and each has its own DACL.
3. **Attach and discovery: a directory in `%LOCALAPPDATA%`, or the pipe
   namespace?** Recommendation: the directory, with AF_UNIX
   `attach.sock` framed as on darwin. Session ids stay private, and no
   squat guard is needed.
4. **The UDP bind for a local session.** Recommendation: `127.0.0.1`
   only. No prompt [M].
5. **The agent in a local Windows session.** Recommendation: pass the
   user's own environment through (`SSH_AUTH_SOCK` or none); no mosey
   agent socket. Defer forwarding into Windows sessions until a remote
   Windows server is wanted; it needs two endpoints (§2.3).
6. **D14 on Windows: which shell?** Recommendation: PowerShell by
   default (`pwsh.exe` if on `PATH`, else Windows PowerShell). cmd and
   Git bash through D8's command form (`mosey localhost cmd`,
   `mosey localhost bash`), so a resume finds each by its command.
7. **`-kill` and idle on Windows.** Recommendation: `-kill` closes the
   ConPTY (the shell gets `CTRL_CLOSE_EVENT`). Decide `-close-if-idle`
   with S15's answer about the console's process list.
8. **Sessions die at logoff and shutdown.** Recommendation: accept it
   and say so in D8. Nothing user-level outlives a logoff.

## 6. Not measured

- Logoff and shutdown (§2.1): not done, it would end Dan's desktop.
- An AppContainer SID in the pipe DACL: left to S16.
- `SIO_AF_UNIX_GETPEERPID` on the client's side of a connection.
- A spawner in a job that kills on close and refuses breakaway: none
  was found on this machine, so it is the table in §2.1 only.
- ConPTY itself, and the shells inside it: S15.

## 7. How to run it again

```sh
cd spikes/s17-win-layout
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o bin/s17.exe ./cmd/s17
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags=-H=windowsgui -o bin/s17gui.exe ./cmd/s17
```

Copy both binaries and `scripts/*` to one directory on the Windows
machine. Then run, from SSH: `s17 pipeserver`, `s17 afunix`, `s17
filesock`, `s17 listpipes`, `s17 localclient -mode handlelist|goexec|inheritall`,
`s17 launch -tag T -flags detached+breakaway`, `s17 alive`,
`agent-test.cmd`, `cygwin-then.cmd`. For the desktop tests, make a
scheduled task with `/it` that runs `task.cmd`, write the script's
name (`t-wt.cmd`, `t-close.cmd`, `t-gui.cmd`, `t-fw.cmd`, `t-shot.cmd`)
into `task-what.txt`, and run the task. `s17 kill` ends every child the
log names, after it checks that the pid still runs a spike binary.
