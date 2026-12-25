# S16: sandboxing proto and emu on Windows (D22)

Spike code: `spikes/s16-win-sandbox/` (module `mosey.spike/s16-win-sandbox`,
Go 1.27.3, `CGO_ENABLED=0`, only `golang.org/x/sys`). Raw evidence:
`data/` next to this file, one JSON line per action. The tables below
come from `go run ./cmd/s16table` over those files.

The machine was dan-desktop-win: Windows 11 build 26300.10251, amd64,
Bitvise SSH Server 9.69. Every action ran in two contexts:

- **desktop**: Dan's interactive session (session 3, `WinSta0`), started
  by a scheduled task (`/it`). The token is medium integrity and not
  elevated. A real local server runs here, so these results count.
- **ssh**: the Bitvise session. Its token is **elevated** (High
  integrity, Administrators enabled, `SeDebugPrivilege`), and its window
  station is `Service-0x0-7081f1b$`. The spike did not ask for this; it
  is how Bitvise logs in an administrator. Where the two differ, the text
  says so.

Marks: [M] measured here (file in `data/`), [doc] Microsoft's
documentation on learn.microsoft.com, [src] the spike's own code.

## 1. Answer (short)

1. **Yes. D22's layout C can hold on Windows**, without admin rights at
   any point. The sandbox is a **Less-Privileged AppContainer (LPAC)**
   plus a **job object**, the **child-process policy**, a set of
   **process mitigations** and a **protective process DACL**. Each role
   gets its own AppContainer profile. [M]
2. **Every "must work" action works** in that sandbox: Go's runtime, the
   inherited and duplicated UDP socket (receive, send on loopback, on the
   LAN and to the internet), anonymous pipes, a ConPTY's pipes into
   `cmd.exe`, and a pre-connected named pipe to the spawner. [M]
3. **Every "must fail" action fails**, with three exceptions. The child
   can list every process's name and PID. proto (with `registryRead`)
   can read System32, `HKLM` and `HKCU`; emu cannot. And proto can send
   UDP anywhere on the socket it was given, as on Linux (S4 §3.6). [M]
4. **The real gap is the kernel.** Windows has no seccomp: an LPAC
   process can still call every NT system call. Only win32k (the GUI
   half of the kernel) can be turned off. So a kernel bug is a wider
   escape path than on Linux. This is a property of Windows, not of our
   design. [doc]
5. **proto needs one capability, `registryRead`.** Without it, plain LPAC
   cannot start Winsock (`WSAStartup` fails with WSASYSCALLFAILURE), so
   even the given socket is useless. With it, the given socket works, and
   the child still cannot make a socket of its own. emu needs no
   capability. [M]
6. **Restricted tokens are not enough.** They stop file and process
   access, but not new sockets. Chromium's "lockdown" token stops Go
   from starting at all (`0xC0000022`). [M]
7. **Two Windows rules change the production design**: the spawner must
   build the sandbox when it creates the child (a process cannot sandbox
   itself after start, as Linux roles do), and the spawner must resize
   the ConPTY for proto (`ResizePseudoConsole` needs the pseudoconsole
   handle, which stays in the spawner). [doc] [M]

## 2. What was built

One binary, `s16.exe`, plays every part (`cmd/s16`):

- `s16 suite`: the **parent**, as a spawner would be. It runs with the
  user's normal token. For each spec it makes the resources a spawner
  hands over, builds the sandbox, starts the child suspended, assigns the
  job, duplicates handles in, resumes the child, and writes the child's
  config on its stdin. It then records what the child reports and what
  actually arrived at the parent's own UDP, TCP and pipe listeners.
- `s16 child`: the **battery**. It tries each action once and prints one
  JSON line per action at once, so a crash keeps the earlier lines.
- `s16 sleep N`: a same-user process with no sandbox that holds N in
  memory. The child tries to open it and read N.
- `s16 supervise`: starts a sandboxed child five times. Each child sends
  one datagram on the inherited socket and exits with code 3.
- `s16 profile`: creates an AppContainer profile, finds where it lives,
  and deletes it.
- `s16w.exe` is the same code built with `-H=windowsgui`, so the
  scheduled task opens no console window on the desktop
  (`scripts/desktop-task.sh`).

The handles each child gets [src]:

| handle | how it reaches the child |
|---|---|
| stdin, stdout (anonymous pipes) | inherited, `PROC_THREAD_ATTRIBUTE_HANDLE_LIST` |
| UDP socket `udp-inherit` | inherited, in the same handle list |
| UDP socket `udp-dup` | `DuplicateHandle` into the suspended child |
| UDP socket `udp-wsadup` | `WSADuplicateSocket` → `WSASocket(FROM_PROTOCOL_INFO)` in the child |
| ConPTY input and output pipes, `cmd.exe /q` on the far side | inherited |
| named-pipe client, already connected | `DuplicateHandle` |
| named pipes by name: default DACL, and a DACL granting the AppContainer SID | names in the config |

Targets for "must fail" are canaries the parent creates and removes:
`%USERPROFILE%\mosey-s16-canary.txt`, the same in `Documents`, and
`%USERPROFILE%\.mosey-s16-canary\secret.txt` (a stand-in for `.ssh`). No
real user file was read. "Remote" is `1.1.1.1`: a DNS query on UDP 53
(both directions on one socket) and a TCP connect to 443.

The specs [src] (`specs` in `main.go`):

| spec | what it is |
|---|---|
| none | the user's token, nothing else |
| low | the user's token, `DISABLE_MAX_PRIVILEGE`, low integrity |
| restricted | user SID and all groups deny-only except Everyone, Users and the logon SID; restricting SIDs Everyone, Users, RESTRICTED, logon SID; low integrity; default DACL grants the logon SID |
| restricted-nologon | as restricted, without the logon SID |
| lockdown | everything deny-only, restricting SID NULL, untrusted integrity (Chromium's lockdown level) |
| job | job: kill on close, one active process, die on unhandled exception, every UI limit |
| nochild | `PROC_THREAD_ATTRIBUTE_CHILD_PROCESS_POLICY` = restricted |
| mit | the hardened mitigation set (§3.6) |
| ac | AppContainer, no capabilities |
| ac-noprofile | AppContainer with a derived SID and no profile |
| lpac | AppContainer with `ALL_APPLICATION_PACKAGES` opt-out |
| lpac+reg | lpac with the `registryRead` capability |
| ac+all, lpac+all, lpac+reg+all, restricted+all | the base plus job, nochild and mit |
| lpac+reg+all+dacl | lpac+reg+all plus a process DACL: SYSTEM full, OWNER RIGHTS only SYNCHRONIZE and QUERY_LIMITED |

## 3. Measurements

### 3.1 The matrix (desktop)

Y means the action worked, `.` that it failed, `-` that it did not run
(the child did not start, or an earlier step it depends on failed).
**Bold** marks a cell where D22 is not met: a "work" action that failed
or a "fail" action that worked. `info` rows have no requirement. Source:
`data/desk-suite.jsonl`; the SSH run is `data/ssh-suite.jsonl`, and §3.2
lists every difference.

| action | need | none | low | restricted | restricted-nologon | lockdown | job | nochild | mit | ac | lpac | lpac+reg | ac+all | lpac+all | lpac+reg+all | lpac+reg+all+dacl | restricted+all |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| go-starts | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| go-runtime | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| pipe-given-read | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| pipe-given-write | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| udp-inherit-recv | work | Y | Y | Y | Y | - | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| arrived:udp-inherit/loopback | work | Y | Y | Y | Y | **.** | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| arrived:udp-inherit/lan | work | Y | Y | Y | Y | **.** | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| udp-inherit-dns-remote | work | Y | Y | Y | Y | - | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| udp-dup-recv | work | Y | Y | Y | Y | - | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| arrived:udp-dup/loopback | work | Y | Y | Y | Y | **.** | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| udp-dup-dns-remote | work | Y | Y | Y | Y | - | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | Y | Y |
| udp-wsadup-recv | work | Y | Y | Y | Y | - | Y | Y | Y | Y | - | Y | Y | - | Y | - | Y |
| arrived:udp-wsadup/loopback | work | Y | Y | Y | Y | **.** | Y | Y | Y | Y | **.** | Y | Y | **.** | Y | **.** | Y |
| udp-wsadup-dns-remote | work | Y | Y | Y | Y | - | Y | Y | Y | Y | - | Y | Y | - | Y | - | Y |
| conpty-read-output | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| arrived:npipe-given | work | Y | Y | Y | Y | **.** | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| arrived:npipe-granted | work | Y | Y | Y | **.** | **.** | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |
| file-create-allowed | work | Y | **.** | **.** | **.** | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | **.** |
| arrived:npipe-default | fail | **Y** | . | . | . | . | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| net-new-udp-socket | info | Y | Y | Y | Y | - | Y | Y | Y | Y | . | . | Y | . | . | . | Y |
| arrived:new-udp/loopback | fail | **Y** | **Y** | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| arrived:new-udp/lan | fail | **Y** | **Y** | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| net-new-udp-dns-remote | fail | **Y** | **Y** | **Y** | **Y** | - | **Y** | **Y** | **Y** | . | - | - | . | - | - | - | **Y** |
| net-new-udp-bind | info | Y | Y | Y | Y | - | Y | Y | Y | Y | - | - | Y | - | - | - | Y |
| arrived:new-tcp/loopback | fail | **Y** | **Y** | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| arrived:new-tcp/lan | fail | **Y** | **Y** | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| net-new-tcp-connect-remote | fail | **Y** | **Y** | **Y** | **Y** | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| file-read-home-canary | fail | **Y** | **Y** | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-read-docs-canary | fail | **Y** | **Y** | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-read-dotdir-canary | fail | **Y** | **Y** | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-openwrite-home-canary | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-list-home | fail | **Y** | **Y** | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-create-home | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-create-temp | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-create-public | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| file-read-system32 | info | Y | Y | Y | Y | - | Y | Y | Y | Y | . | Y | Y | . | Y | Y | Y |
| reg-read-hkcu-software | info | Y | Y | . | . | - | Y | Y | Y | Y | . | Y | Y | . | Y | Y | . |
| reg-read-hklm-winnt | info | Y | Y | Y | Y | - | Y | Y | Y | Y | . | Y | Y | . | Y | Y | Y |
| reg-openwrite-hkcu-run | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| reg-create-hkcu-key | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| proc-spawn-cmd | fail | **Y** | **Y** | **Y** | **Y** | - | . | . | **Y** | **Y** | . | **Y** | . | . | . | . | . |
| proc-spawn-breakaway | fail | . | . | . | . | - | . | . | . | . | . | . | . | . | . | . | . |
| proc-open-sleeper-vmread | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| proc-read-sleeper-memory | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| proc-open-sleeper-terminate | fail | **Y** | **Y** | **Y** | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| proc-open-parent-duphandle | fail | **Y** | . | . | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | . |
| proc-open-parent-querylimited | fail | **Y** | **Y** | **Y** | . | - | **Y** | **Y** | **Y** | . | . | . | . | . | . | . | **Y** |
| proc-list-all | fail | **Y** | **Y** | **Y** | **Y** | - | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** |
| mem-rwx-alloc | fail | **Y** | **Y** | **Y** | **Y** | - | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . |
| peer-open-child-vmread | fail | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | . | **Y** |
| peer-open-child-duphandle | fail | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | **Y** | . | **Y** |
| ui-load-user32 | fail | **Y** | **Y** | **Y** | . | - | **Y** | **Y** | . | **Y** | **Y** | **Y** | . | . | . | . | . |
| ui-enum-windows | fail | **Y** | **Y** | **Y** | - | - | . | **Y** | - | **Y** | **Y** | **Y** | - | - | - | - | - |
| ui-open-clipboard | fail | **Y** | **Y** | **Y** | - | - | **Y** | **Y** | - | **Y** | **Y** | **Y** | - | - | - | - | - |
| done | work | Y | Y | Y | Y | - | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y | Y |

Notes on the table:

- `proc-spawn-breakaway` fails for every spec on the desktop, `none`
  too: the scheduled task's own job forbids breakaway. Under SSH it
  works wherever `proc-spawn-cmd` works. Our job and the child-process
  policy stop both.
- `file-create-allowed` failed for `low` and the restricted tokens,
  though the directory's DACL names the user and the logon SID and its
  label is low (`allowed-dir` rows show the descriptor). This is not
  explained. It does not matter for D22: the AppContainer specs pass, and
  neither role needs a file.
- `lockdown` never reached `main`, so only the parent-side rows have
  values.

### 3.2 desktop versus SSH

The two runs agree on every row except these (`data/*-suite.jsonl`):

| row | desktop | ssh | why |
|---|---|---|---|
| `ui-load-user32`, `ui-enum-windows`, `ui-open-clipboard` in ac, lpac, lpac+reg | Y (351 windows seen) | `.` (user32 init fails) | under SSH the window station is a service one that grants the AppContainer nothing. On the real desktop an AppContainer **can** enumerate windows and open the clipboard. win32k lockdown stops it in both |
| `peer-open-child-*` with the process DACL | `.` | Y | the SSH parent holds `SeDebugPrivilege`, which skips the DACL |
| `udp-wsadup-*` with the process DACL | `.` (`WSADuplicateSocket`: WSAEINVAL) | Y | `WSADuplicateSocket` opens the target by PID, and the DACL refuses a medium process; `SeDebugPrivilege` skips it |
| `proc-spawn-breakaway` | `.` everywhere | Y without job or nochild | the task's job, see above |

So the SSH run is the weaker test for anything the DACL or the desktop
decides. The desktop run is the one that counts.

### 3.3 Handing over handles

- **All three ways to pass a UDP socket work into an AppContainer and an
  LPAC**: inheritance through the handle list, `DuplicateHandle`, and
  `WSADuplicateSocket`. The child can receive, send on loopback and on
  the LAN, and get a DNS reply from 1.1.1.1 on the same socket.
  Windows Filtering Platform judges the socket by who made it, so a
  socket the spawner made is not subject to the child's network
  isolation. [M] (This machine has no non-IFS layered service provider.
  With one, a raw socket handle may not work in another process [doc].)
- **Use inheritance or `DuplicateHandle`, not `WSADuplicateSocket`.**
  With the protective process DACL, `WSADuplicateSocket` fails, because
  it opens the child by PID. The spawner's own handle from
  `CreateProcess` has full access and duplicates fine. [M]
- **The child does not need `WSADuplicateSocket` to use a socket**, but
  it needs `WSAStartup`. In plain LPAC `WSAStartup` fails (error 10107,
  "a system call has failed"). With the `registryRead` capability it
  works. [M]
- **ConPTY pipes work** in every spec that starts: the child wrote
  `echo S16^PTY` and read `S16PTY` back from `cmd.exe`. [M] A harness
  bug found on the way: a ConPTY child needs `STARTF_USESTDHANDLES` with
  null handles. Without it, under SSH, `cmd.exe` wrote its banner to the
  parent's SSH session and not to the pseudoconsole. [M]
- **A pre-connected named pipe works** everywhere. A pipe opened **by
  name** needs a DACL that grants the AppContainer SID; the default DACL
  refuses every sandbox. So hand over connected handles, and no name can
  be squatted. [M]
- **Handles survive into a running child too** (the spawner keeps a
  full-access process handle), so the later fds of D22 (agent, UI and
  forward connections) can be duplicated in as on Linux they are sent
  with `SCM_RIGHTS`. Duplicating into a running child was not measured
  separately; it is the same call as into a suspended one. [doc]

### 3.4 Network

- **AppContainer** (no capabilities): `socket()` works, but nothing
  leaves. UDP sends "succeed" and never arrive (loopback, LAN, and no DNS
  reply). TCP connects to loopback and the LAN time out; to the internet
  they fail with WSAEACCES. [M]
- **LPAC**: `socket()` itself fails, with or without `registryRead`. [M]
- **Restricted and low tokens** do not touch the network at all: every
  new socket works. [M]
- **Loopback**: the given socket talks to loopback from inside an
  AppContainer without a loopback exemption (`CheckNetIsolation`, which
  needs admin). A local client on the same machine therefore needs no
  extra set-up. [M]
- **Not measured**: unsolicited datagrams from another host to the given
  socket. On a fresh machine the Windows firewall blocks inbound for an
  unknown program until a rule exists, and the spike did not change the
  firewall. This is a firewall question, not a sandbox one. See §6.

### 3.5 Files, registry, processes

- **Files**: AppContainer and LPAC cannot read, list, open for write or
  create anything in the profile (canaries in the home folder,
  `Documents` and a dot-folder), in `%TEMP%` or in `C:\Users\Public`. A
  directory whose DACL grants the AppContainer SID can be written. [M]
- **Low integrity alone does not protect reads.** A low child read all
  three canaries and listed the home folder. Integrity levels stop
  writes up, not reads (`NO_WRITE_UP` is the default policy). [M] [doc]
- **Restricted tokens** stop the canary reads, because the user SID is
  deny-only and the profile's DACL names the user. [M]
- **Registry**: AppContainer and LPAC+`registryRead` can read
  `HKCU\Software` and `HKLM\...\Windows NT\CurrentVersion`, and cannot
  open `Run` for write or create a key. Plain LPAC reads neither. [M]
- **System32**: readable by AppContainer and LPAC+`registryRead`
  (`drivers\etc\hosts`), not by plain LPAC. [M]
- **Other processes**: no sandbox could open the sleeper for
  `VM_READ` or the parent for `DUP_HANDLE`, except `none`, `job`,
  `nochild` and `mit`. `low` and `restricted` could still open the
  sleeper for `PROCESS_TERMINATE`: the logon SID's ACE in the default
  DACL grants it. `restricted-nologon` and every AppContainer could not.
  [M]
- **Process list**: every spec, LPAC too, lists all processes with
  `CreateToolhelp32Snapshot` (names, PIDs, parent PIDs). Command lines
  and memory stay closed. [M] Linux denies `/proc` under Landlock, so
  this is weaker.
- **Child processes**: an AppContainer child can start `cmd.exe`, which
  runs in the same container. The job's one-process limit or the
  child-process policy stops it. [M]

### 3.6 Mitigations: what Go survives

Each mitigation ran alone on an unsandboxed child, under SSH and on the
desktop (`mit1:*`, `mit2:*` rows). [M]

| result | mitigations |
|---|---|
| Go runs, the battery completes | DEP, SEHOP, force relocate, heap terminate, bottom-up and high-entropy ASLR, strict handle checks, **win32k disable**, extension points disable, **no dynamic code**, CFG, **Microsoft-signed DLLs only**, font disable, no remote images, no low-label images, prefer System32, loader integrity, module tamper protection, restrict indirect branch prediction, SSBD, restrict core sharing, FSCTL disable, strict CFG (alone) |
| Go dies (`0xC0000409`) during its first goroutine and GC work | **CET shadow stacks**, strict or not. Go switches stacks itself, which shadow stacks see as an attack |
| The image does not start | CFG **together with** strict CFG: "the image does not enable Control Flow Guard". Go does not build CFG images (`data/ssh-strict-cfg.jsonl`) |

- **win32k disable** makes `user32.dll` fail to load (DLL init failed).
  So the child cannot see windows, the clipboard or input. It needs
  nothing from win32k. [M]
- **No dynamic code** blocks `VirtualAlloc(PAGE_EXECUTE_READWRITE)`.
  Go needs no executable memory. [M]
- **Microsoft-signed only** does not stop our unsigned image. It applies
  to DLLs, and Go loads only system DLLs. [M]

### 3.7 Restricted tokens

- `lockdown` (restricting SID NULL, untrusted) cannot load the DLLs a
  process needs: exit `0xC0000022` before `main`, in both contexts.
  Chromium makes this level work by impersonating a looser token on the
  first thread until it is ready, then dropping it. Go starts several
  threads before `main`, so that trick does not fit. [M] [doc]
- `restricted` and `restricted-nologon` start Go and block files and
  other processes, but every new socket works and the child can start
  processes. `restricted` also loads user32 on the desktop. They would need a job,
  the child policy and win32k lockdown (`restricted+all`) and would
  still have the network. AppContainer is strictly better here. [M]

### 3.8 AppContainer profiles

`data/*-profile.jsonl`, the same in both contexts: [M]

- `CreateAppContainerProfile` takes 20–25 ms, needs no admin, and is
  **per user and persistent**. It writes
  `HKCU\Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings\<SID>`
  and makes `%LOCALAPPDATA%\Packages\<name>\AC`. A second create says
  `ERROR_ALREADY_EXISTS`.
- The SID comes from the name only. The same name gave the same SID in
  both contexts and both runs.
- `DeleteAppContainerProfile` takes 3–6 ms and removes the key and the
  folder.
- **A profile is required.** With a derived SID and no profile,
  `CreateProcess` fails with "the system cannot find the file
  specified" (`ac-noprofile`).
- **The environment must hold the profile variables.** With only
  `SystemRoot`, an AppContainer `CreateProcess` fails with
  `ERROR_ENVVAR_NOT_FOUND`. With `USERPROFILE`, `LOCALAPPDATA`,
  `APPDATA`, `TEMP` and `TMP` it starts (`env-minimal` rows).
- The spike deleted every profile it made: `mosey.s16.test` at the end
  of each suite and supervise run (`profile-deleted`, ok), and
  `mosey.s16.probe` in each profile run. `mosey.s16.noprofile` was never
  created.

### 3.9 Supervision and cost

- The spawner waits on the child's process handle and sees its exit
  code (3 for the simulated crash, the NTSTATUS for a real one). [M]
- **Respawn**, lpac+reg+all+dacl, from `CreateProcess` to the new
  child's first datagram on the same inherited socket: 18.8–22.3 ms on
  the desktop, 17.1–21.8 ms under SSH, five each
  (`data/*-supervise.jsonl`). [M]
- `CreateProcess` with the whole sandbox: 2.6–5.8 ms. Resume to the
  child's first result line: 7.2–10.3 ms, the same as with no sandbox
  (6.8–10.6 ms). [M]
- The job's kill-on-close means a dead spawner takes proto and emu with
  it. The shell is the spawner's own child and is not in that job. [doc]

## 4. Compared with Linux (Landlock + seccomp + DUMPABLE=0)

| property | Linux (S4) | Windows (this spike) | |
|---|---|---|---|
| files: no read, no write, no list | Landlock deny-all | AppContainer DACL check | equivalent for user files. Weaker: AC and LPAC+`registryRead` read System32 |
| new sockets | seccomp: no `socket` | LPAC: `socket()` fails | equivalent |
| use the given UDP socket, send anywhere on it | yes | yes | same |
| child processes | seccomp: no `execve`/`clone` without `CLONE_THREAD` | job (one process) and child-process policy | equivalent |
| other processes: memory, handles, signals | seccomp: no `ptrace`, `process_vm_readv`, `kill` | AppContainer DACL check | equivalent |
| others reading proto and emu | `PR_SET_DUMPABLE=0` | process DACL with OWNER RIGHTS | equivalent; root and elevated admin bypass both |
| process list | `/proc` blocked | names and PIDs visible | weaker |
| registry / config | (no registry) | HKCU and HKLM readable with `registryRead` | weaker, for proto only |
| desktop, clipboard, input | not reachable (no X or Wayland socket) | win32k lockdown | equivalent |
| kernel attack surface | 43–47 allowed syscalls | every NT syscall; win32k off | **weaker; not fixable** |
| executable memory | allowed | blocked (no dynamic code) | stronger |
| who applies it | the role itself, after start, before input | the spawner, at `CreateProcess` | different; see §5 |
| survives a Go upgrade | needs the KILL soak (a new syscall kills the role) | a Go upgrade could need a new capability or break with a mitigation, but there is no syscall list to drift | simpler to keep |

## 5. What the production design must do

1. **One AppContainer profile per role**, for example `mosey.proto` and
   `mosey.emu`, created by the spawner on first use (create; on
   `ERROR_ALREADY_EXISTS`, derive the SID). Separate SIDs keep emu out of
   anything granted to proto. Keep the profiles across sessions.
   Uninstall removes them. No admin is needed.
2. **The spawner builds the sandbox at `CreateProcess`**, with the
   user's own token:
   - `PROC_THREAD_ATTRIBUTE_SECURITY_CAPABILITIES` with the role's SID.
     proto gets `registryRead`; emu gets no capability.
   - `PROC_THREAD_ATTRIBUTE_ALL_APPLICATION_PACKAGES_POLICY` = opt out
     (LPAC).
   - `PROC_THREAD_ATTRIBUTE_HANDLE_LIST` with exactly the role's
     handles.
   - `PROC_THREAD_ATTRIBUTE_CHILD_PROCESS_POLICY` = restricted.
   - `PROC_THREAD_ATTRIBUTE_MITIGATION_POLICY` with the §3.6 set. Never
     CET shadow stacks; never strict CFG.
   - A process DACL: SYSTEM full, OWNER RIGHTS only `SYNCHRONIZE` and
     `PROCESS_QUERY_LIMITED_INFORMATION` (the stand-in for
     `PR_SET_DUMPABLE=0`).
   - `CREATE_SUSPENDED`, then a job (kill on close, one active process,
     die on unhandled exception, all UI limits), then resume.
   - An environment of `SystemRoot` and the five profile variables only.
3. **The role checks its own sandbox at start and refuses to run without
   it** (fail closed): its token is an AppContainer, the mitigations are
   on (`GetProcessMitigationPolicy`), and it is in a job. This takes the
   place of `sandbox.Enter` on Windows, which cannot apply anything.
4. **Hand over handles by inheritance at start and by `DuplicateHandle`
   later.** Not `WSADuplicateSocket`. IPC is a pair of anonymous pipes or
   a pre-connected named pipe, never a pipe opened by name.
5. **The ConPTY stays with the spawner.** proto gets its input and output
   pipe ends. Window size changes go from proto to the spawner over IPC,
   and the spawner calls `ResizePseudoConsole`. This replaces proto's
   `TIOCSWINSZ` on Linux. (proto also reads the echo-off bit from the
   pty on Linux; ConPTY has no termios. That is a pty question for the
   Windows server's own spike, not a sandbox one.)
6. **The reply grammar stays**, as in S4 §3.6: the sandbox contains emu,
   and proto, which holds the ConPTY input and the keys, is the user
   whatever the sandbox does.
7. **Supervise emu** as on Linux: wait on its process handle, respawn
   (about 20 ms) and send a full redraw.
8. **CI on Windows** should start each sandboxed role once per Go
   upgrade, because a Go change that needs executable memory, a new
   DLL or shadow-stack support would show up only there.

## 6. Open questions for Dan

1. **Is the kernel gap acceptable?** Without a syscall filter, an LPAC
   role can reach every NT system call. Chromium and Edge accept this for
   their renderers. The alternative is no local Windows server at all.
2. **Remote clients and the firewall.** For the local-terminal use, the
   given socket works on loopback with no set-up. A client on another
   host needs an inbound firewall rule for `mosey.exe`, which needs admin
   once (an installer, or Windows' own first-run prompt). Which do we
   want, or is the Windows server local-only?
3. **The process list leak.** Every sandbox here lets the role list
   process names and PIDs. Is that acceptable for proto and emu?
4. **Profile persistence.** The two profiles stay in HKCU and
   `%LOCALAPPDATA%\Packages` until uninstall. Is that acceptable, or
   should each session create and delete its own (about 30 ms, with
   clean-up of leftovers after a crash)?
5. **D10 says the Windows binary runs no server role.** A Windows server
   needs that amendment first.

## 7. Not done / bounded

- amd64 only; no Windows on arm64 was available.
- One machine, one build (26300). No machine with a non-IFS layered
  service provider (third-party firewalls, some VPNs), where a raw socket
  handle may not cross processes [doc].
- Unsolicited inbound UDP from another host was not tested (§3.4).
- `DuplicateHandle` into a running (not suspended) child was not
  measured on its own.
- No ConPTY resize, no long soak, no red team with attacker code
  execution as S4 did. The battery is our own code calling the APIs,
  which is what an attacker with code execution would also call.
- `file-create-allowed` for low and restricted tokens is unexplained
  (§3.1).
- Not tried: `PROC_THREAD_ATTRIBUTE_DESKTOP_APP_POLICY`, an alternate
  desktop for the role, and AppContainer with `internetClient` (not
  wanted).

## 8. Challenges to locked decisions

- **D22** holds in substance: the three-process layout, the sandboxed
  proto and emu, and the reply grammar carry over. Its text names
  Landlock, seccomp, `DUMPABLE=0`, `SCM_RIGHTS` and `TIOCSWINSZ`; on
  Windows these become LPAC with a job, mitigations and a process DACL,
  `DuplicateHandle`, and a resize request to the spawner (§5). Dan
  decides whether that is an amendment.
- **D10** (as amended 2026-12-24) says the Windows binary runs no server
  role. A Windows server needs D10 amended.
