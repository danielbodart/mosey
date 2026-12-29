# S15: ConPTY as mosey's pty on Windows

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Each fact has a mark. **[doc]** is a Microsoft document: the pages of
CreatePseudoConsole, ResizePseudoConsole, ClosePseudoConsole and
"Creating a Pseudoconsole session". **[M]** is our own measurement in
this spike. The raw captures are in `data/` next to this file. Each
measurement names its capture.

Spike code: `spikes/s15-conpty/` (module `mosey.spike/s15-conpty`, Go
1.27.4, `CGO_ENABLED=0`, `golang.org/x/sys` v0.50.0 and `tuios.dev/vt`
v0.3.2 only).

The machine was dan-desktop-win, on 2026-12-24:

- Windows 11 build 26300.10251, AMD64, with the inbox console host.
- Bitvise SSH Server 9.69. The probe ran in its session, which is
  elevated (the titles say "Administrator:").
- Windows PowerShell 5.1.26100.10248. **PowerShell 7 (`pwsh.exe`) is
  not installed**, so every PowerShell result is for 5.1.
- Git for Windows 2.43.0 from scoop, in
  `C:\Users\dan\scoop\apps\git\current`: MSYS 3.4.9, bash 5.2.21,
  OpenSSH 9.5p1, vim and less.

## 1. Question

Dan wants mosey as the local terminal on Windows: persistent, resumable
sessions that run PowerShell, cmd and Git bash, with no WSL. That needs
a Windows mosey server. On Unix the spawner opens a pty and starts a
login shell (D14), proto reads and writes the pty master (D22), and emu
runs `tuios.dev/vt` on the output (D9, D23). The questions:

1. Can a pure Go program drive the three shells on a ConPTY?
2. Fidelity: what does program output look like after ConPTY? Is there
   a passthrough mode?
3. Input: keys, Ctrl+C, Ctrl+Break, bracketed paste, resize under a
   full-screen program.
4. Lifetime: who must hold the ConPTY? Can the pipes go to another
   process? What does ConPTY ask the host at start?
5. Exit codes, environment, code page and working directory.
6. Git bash: does it need `MSYS=enable_pcon` or winpty? Do `ssh`, `vim`
   and `less` work?

## 2. Answer first

**Verdict: yes. ConPTY can back a mosey session for PowerShell, cmd and
Git bash.** Everything the spike tried worked through a pure Go program
and `tuios.dev/vt` [M]. Five things change the production design:

1. **The process that creates the ConPTY must live as long as the
   session.** When it exits, the shell dies within 250 ms, even if
   another process holds both pipes (§4.4) [M]. The spawner is that
   process. This fits D22: the spawner already lives for the whole
   session.
2. **The pipes can go to proto, the HPCON cannot.** DuplicateHandle of
   both pipe ends into another process works, and the I/O continues
   [M]. A resize must be done by the process that holds the HPCON, so
   proto asks the spawner to resize (§4.4).
3. **ConPTY is a second emulator in front of emu.** It re-renders the
   screen and re-emits VT. Colours, attributes, OSC 8, OSC 52, OSC 7,
   OSC 133, modes and wide characters survive it. Some things do not:
   the underline colour, synchronized output (?2026), the OSC 10 and
   11 queries, intermediate titles and the exact bytes of the program
   (§4.2) [M]. **There is no passthrough mode on this build**: the
   flag 0x8 is accepted and does nothing (§4.2.1) [M].
4. **Ctrl+C works as on Unix.** The byte 0x03 becomes CTRL_C_EVENT for
   console programs in processed mode, and SIGINT for MSYS programs
   [M]. **Ctrl+Break has no plain VT form.** It works only as a
   win32-input-mode key sequence (§4.3) [M].
5. **Start Git bash as `usr\bin\bash.exe`, not `bin\bash.exe`.**
   `bin\bash.exe` is a launcher. It dies on Ctrl+Break while the real
   bash runs on (§4.6) [M]. `MSYS=enable_pcon` and winpty are not
   necessary: under ConPTY, MSYS uses the console directly (`tty` says
   `/dev/cons0`) [M].

## 3. What was built

| Path | What it is |
|---|---|
| `spikes/s15-conpty/conpty/` | About 170 lines over `x/sys/windows`: two `CreatePipe`, `CreatePseudoConsole`, a `ProcThreadAttributeList` with `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`, and `CreateProcess` with `EXTENDED_STARTUPINFO_PRESENT`. |
| `spikes/s15-conpty/cmd/probe/` | The Windows program. `run` drives a command from a script and records each byte with an event log. `flags`, `lifetime` and `holder` test the API. `emit`, `env` and `ctrlc` are target programs. |
| `spikes/s15-conpty/cmd/analyze/` | Replays a capture into `tuios.dev/vt` and prints the screens, the titles and the style of chosen cells. |
| `spikes/s15-conpty/scripts/` | The scripts of each capture. |

Two details of the API matter:

- The `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE` value is the HPCON itself,
  not a pointer to it [doc].
- The child gets `STARTF_USESTDHANDLES` with null handles. Without this,
  a console child can inherit the host's own standard handles (here,
  Bitvise's pipes) and not use the pseudo console. With it, every
  child wrote to the ConPTY [M].

## 4. Evidence

### 4.1 Drive the shells (question 1)

**Answer: all three shells run, take input and exit with their own
code.** [M]

| Shell | Command line | Capture | Result |
|---|---|---|---|
| cmd | `cmd.exe` | `cmd.*` | Commands, `ping -t` and Ctrl+C, `mode con` after a resize, `exit 42` gives 42. |
| PowerShell 5.1 | `powershell.exe -NoLogo` | `ps.*` | PSReadLine colours, history on Up, Ctrl+C of `ping -t` and of `Start-Sleep`, `$Host.UI.RawUI.WindowSize.Width` is 100 after a resize to 100x30, `exit 42` gives 42. |
| Git bash (launcher) | `...\bin\bash.exe --login -i` | `bash-bin.*` | All steps pass, `MSYSTEM=MINGW64`. |
| Git bash (real) | `...\usr\bin\bash.exe --login -i` | `bash-usr.*` | All steps pass, `MSYSTEM=MSYS`. |
| Git bash, MINGW64 | `usr\bin\bash.exe` with `MSYSTEM=MINGW64` | `mingw.*` | `/mingw64/bin/git` is on the PATH, as with the launcher. |

pwsh was not tested: it is not installed (see §6).

### 4.2 Fidelity (question 2)

**Answer: most of what mosey needs survives ConPTY. ConPTY does not
forward the program's bytes. It parses them into its own buffer and
writes VT that draws the same screen.** [M]

The `emit` target wrote one section for each feature. ConPTY's output
is `emit-f0.bin`. `cmd/analyze` replayed it into `tuios.dev/vt`:

| Feature | What the host gets | Screen in tuios.dev/vt |
|---|---|---|
| 16, 256 and truecolor (fg and bg) | Re-encoded, same values (`38;5;196`, `38;2;10;20;30`, `48;2;200;100;50`) | Right colours |
| Bold, dim, italic, underline, curly (`4:3`), double (`21`), blink, inverse, hidden, strike, overline | Kept | Right attributes (tuios has no overline) |
| Underline colour (`58;2;…`) | **Dropped** | Underline, no colour |
| Cursor position, DECSC/DECRC, DECSCUSR (`5 q`), `?25l` | Re-rendered as absolute moves; `5 q` kept | Right |
| OSC 0 then OSC 2 | **Only the last title**, as OSC 0 | `title-two` |
| OSC 8 | Kept. The `id` is rewritten to `u-x1%<number>` | Link on the right cells |
| OSC 52, OSC 7, OSC 133 (A/B/C/D), OSC 9;9, OSC 9;4 | Forwarded unchanged, at their place in the stream | — |
| Synchronized output `?2026h … ?2026l` | **Empty pair** first, then the content | No frame grouping |
| `?2004h`, `?1000h`, `?1002h`, `?1006h`, `?1004h`, `?1h`, kitty `>1u`, `>4;2m` | Forwarded unchanged | Modes set |
| CJK, emoji, skin tone, combining mark, flag | Kept, as UTF-8 | Width 2 for CJK and emoji |
| A 307-character line at 80 columns | One run with no CR LF: the host wraps it | Soft-wrapped, so it can reflow |
| Alternate screen `?1049h` … `?1049l` | Forwarded. After `?1049l` ConPTY **repaints the whole main screen** | Right |

ConPTY adds sequences of its own [M]:

- At start: `ESC[?9001h ESC[?1004h ESC[?25l ESC[2J ESC[m ESC[H`. It asks
  the host for win32-input-mode (9001) and focus reports (1004).
- At end: `ESC[?9001l ESC[?1004l`.
- On each resize: `ESC[8;<rows>;<cols>t` (a window-resize request), then
  a repaint of the visible screen from `ESC[H` with `ESC[K` on each
  line (`cmd.bin` at offset 2178). tuios.dev/vt ignores the `8;r;c t`
  and the `?9001h` [M].
- The title of the program's window (here the executable path) as OSC
  0, often. cmd sets the title for each command, so a loop of `echo`
  makes 77 bytes for each 12-byte line (`flood.log`).

**Queries** (`emit-f0.rep`, `emit-ans.rep`) [M]:

| Query | Result |
|---|---|
| DA1, DA2, DSR 6n, DECRQM ?2026, XTWINOPS 18t, DECRQSS | ConPTY answers itself. DA1 is `ESC[?61;6;7;21;22;23;24;28;32;42c`. DECRQM ?2026 says "not recognized". |
| XTVERSION `>0q`, kitty `?u`, XTWINOPS 14t | Forwarded to the host. When the host answers, the program gets the answer. |
| OSC 10 and OSC 11 (colour queries) | **Swallowed**: not answered and not forwarded. |

**Fast output loses nothing** [M]. 20 000 lines from cmd and 200 000
lines from `seq` in bash reached the host, every line number once
(`flood.log`, `floodbash.log`). Output that nobody reads blocks the
shell, so flow control works: a shell that writes 20 000 lines stayed
blocked for 10 s with no reader, and finished 1.7 s after a reader
started (`life-noread.rep`).

#### 4.2.1 Flags and passthrough

**Answer: no passthrough on build 26300.** [M] (`flags.txt`)

- CreatePseudoConsole accepts every flag value tried, also unknown bits
  (0x10 to 0x100, 0x80000000).
- Only `PSEUDOCONSOLE_INHERIT_CURSOR` (0x1) [doc] changes the output.
  ConPTY then writes `ESC[6n` first and **the child does not run on
  until the host answers it**. With no answer, `cmd /c echo` did not
  exit in 4 s. After the answer it exited at once.
- 0x2, 0x4 and 0x8 (the values of RESIZE_QUIRK, WIN32_INPUT_MODE and
  PASSTHROUGH_MODE in the open-source console host) give the same bytes
  as 0. The full `emit` capture with 0x8 (`emit-f8.bin`) is the same,
  byte for byte, as with 0.
- Without INHERIT_CURSOR, ConPTY sends no query at start and needs no
  answer.

The Windows Terminal package on the machine has no `conpty.dll`, only
`OpenConsole.exe` [M]. The spike did not try an `OpenConsole.exe` of
our own (see §6).

### 4.3 Input (question 3)

**Answer: plain VT input works for all three shells. Ctrl+C works.
Ctrl+Break works only as win32-input-mode.** [M]

To a program in VT input mode (`emit2.rep`), ConPTY passes the bytes
on unchanged: keys, `ESC[A`, `ESC[1;5C`, bracketed paste markers, SGR
mouse, focus `ESC[I`/`ESC[O`, `0x03`, a kitty `CSI 97;1u` and UTF-8
(`é漢😀`). A win32-input-mode sequence for `a`
(`ESC[65;30;97;1;0;1_`) arrives as `a`.

| Input | Target | Result |
|---|---|---|
| `0x03` | `ctrlc` target, default modes | CTRL_C_EVENT; the next line is read (`ctrlc-cmd.rep`) |
| `0x03` | `ping -t` in cmd, PowerShell, bash | Stops; exit `0xC000013A` (cmd, PowerShell), 130 (bash) |
| `0x03` | `sleep 30` in bash, `Start-Sleep 30` in PowerShell | Stops; bash `$?` is 130 |
| `ESC[3;70;0;1;8;1_` (VK_CANCEL, Ctrl down) | `ctrlc` target | CTRL_BREAK_EVENT (`ctrlc-direct.rep`) |
| The same | a program with no handler | Killed, `0xC000013A` (`emit-f0.log`) |
| The same | `sleep 30` in bash | Stops, `$?` 130; bash lives on (`break-usr.*`) |
| ClosePseudoConsole | `ctrlc` target | CTRL_CLOSE_EVENT, then killed (`ctrlc-direct.*`). ClosePseudoConsole returned at once. |
| Bracketed paste | bash `read` after `printf '\e[?2004h'` | `read` gets the markers and the text (`bash-usr.bin`) |
| Bracketed paste | A console program in line mode | Gets the text **without** the markers (`paste-line.rep`) |
| Up arrow | PSReadLine, bash readline | History works |
| ESC alone | vim | Leaves insert mode |
| Resize 80x25 to 100x30 | vim in Git bash | `:set columns? lines?` says 100 and 30; the screen redraws |
| Resize | less, `mode con`, PowerShell | New size seen |

There is no plain VT sequence for Ctrl+Break. ConPTY asks for
win32-input-mode at start (`?9001h`), so a host that sends key events
in that form gets the full Windows key model: key up, scan codes and
Ctrl+Break.

### 4.4 Lifetime and handles (question 4)

**Answer: the creator of the ConPTY must live as long as the session.
The pipes can move to another process. The HPCON cannot.** [M]

| Test (`lifetime <mode>`) | Result | Capture |
|---|---|---|
| The holder makes the ConPTY and a shell, then exits with no ClosePseudoConsole | The shell is gone within 250 ms | `life-exit.rep` |
| The holder calls ClosePseudoConsole | The shell is gone at once | `life-exitclose.rep` |
| The holder moves both pipe ends to the I/O process (DuplicateHandle with CLOSE_SOURCE) and keeps the HPCON | I/O works in the I/O process. The holder's resize to 101 columns is seen by `mode con`. | `life-handoff.rep` |
| … then the holder exits | Output read ends with EOF and the shell is dead, though the I/O process holds both pipes | `life-handoff.rep` |
| The holder keeps copies of the pipes; the I/O process exits with no close | The shell lives. The holder writes and reads again on its own copies. | `life-iodeath.rep.holder` |
| The holder closes the only output read end | The shell lives at least 4 s, and input writes still work | `life-outclosed.rep` |

An HPCON is a pointer into the memory of the process that made it
[doc: it is an opaque handle that only ResizePseudoConsole and
ClosePseudoConsole take]. So only that process can resize or close the
pseudo console.

At start, ConPTY sends no query unless INHERIT_CURSOR is set (§4.2.1).
With INHERIT_CURSOR it sends `ESC[6n` and waits for the answer.

### 4.5 Exit codes, environment, code page and cwd (question 5)

**Answer: exit codes are exact. ConPTY sets no environment. The code
page is the OEM one (850), not UTF-8.** [M]

- `exit 42` gives 42 from all three shells. A process that a console
  control event kills gives `0xC000013A` (STATUS_CONTROL_C_EXIT).
- ConPTY adds no variable. cmd and PowerShell have no `TERM` and no
  `COLORTERM` (`env-cmd.rep`, `env-ps.rep`). Git bash sets
  `TERM=xterm-256color` itself. Nothing sets `COLORTERM`.
- `GetConsoleCP` and `GetConsoleOutputCP` are 850 and the ANSI code
  page is 1252. A program that writes UTF-8 bytes with `WriteFile`
  (`type utf8.txt` in cmd) shows mojibake until `chcp 65001`. After it,
  the same bytes show right (`cp.bin`). Programs that use the wide
  console API (cmd's `echo`, Go, PowerShell, MSYS) show Unicode right
  at 850.
- The console size is the ConPTY size (`GetConsoleScreenBufferInfo`
  says 80x25, no scrollback). `GetConsoleWindow` returns a window
  handle (a hidden one).
- The working directory is the `lpCurrentDirectory` of CreateProcess.
- **MSYS bash loses non-BMP characters on input.** `echo é漢😀` typed
  into bash echoes `é漢` and U+FFFD (`mingw.bin`). The same input
  reaches a Go program and cmd right, so this is MSYS 3.4.9, not
  ConPTY. Output of emoji from bash is right.

### 4.6 Git bash (question 6)

**Answer: Git bash works natively under ConPTY. Use
`usr\bin\bash.exe`, not the `bin\bash.exe` launcher.** [M]

- `tty` says `/dev/cons0`. `[ -t 0 ]` is true. `stty` shows rows,
  columns and `intr = ^C`. MSYS uses the console as its terminal, so
  MSYS's own pseudo console (`enable_pcon`, for mintty) is not in the
  path. `MSYS=disable_pcon` gave the same screens (`bash-nopcon.*`).
  winpty is not necessary.
- `bin\bash.exe` is a launcher that starts `usr\bin\bash.exe` with
  `MSYSTEM=MINGW64` and a MINGW64 PATH. On Ctrl+Break the launcher dies
  with `0xC000013A` while the real bash runs on (`break-bin.log`). The
  host then sees "shell exited" while the session still runs. Start
  `usr\bin\bash.exe --login -i` with `MSYSTEM=MINGW64` to get the same
  environment (`mingw.*`).
- vim: alternate screen, insert, ESC, resize and `:wq` work.
- less: pages, space and `q` work.
- ssh (OpenSSH 9.5p1 from Git): it opens the terminal and shows its
  password prompt. Ctrl+C at the prompt ends it. No login was tried.

## 5. What is lost against a Unix pty

1. **The program's own bytes.** ConPTY is an emulator. emu sees
   ConPTY's rendering, not the program's output. The two give the same
   screen for what was tested, but sequences that ConPTY does not know
   are lost or changed.
2. **Underline colour**, **synchronized output** (the frames of a
   program are not grouped) and **OSC 10/11 colour queries** (programs
   cannot learn the background colour).
3. **Intermediate titles.** Only the last title of a frame arrives.
4. **The exact OSC 8 id.** Links still work.
5. **No foreground process group or termios.** There is no
   `TIOCGPGRP` and no echo bit to read. The D9 root mark (from the
   pty's foreground process) and the echo-off check (`pty.EchoOff`)
   need another source on Windows.
6. **Lifetime.** On Unix the master is an fd that any process can hold.
   On Windows the creator must stay alive.
7. **A UTF-8 default.** The console code page is 850.

## 6. What the production design must do

1. **Spawner holds the HPCON for the life of the session.** It makes
   the ConPTY and the shell, keeps the HPCON and a copy of both pipes,
   and gives proto duplicates of the pipes (DuplicateHandle into proto
   in place of SCM_RIGHTS). A proto crash then does not kill the
   session (§4.4).
2. **Resize goes through the spawner.** proto sends the size to the
   spawner on the IPC channel; the spawner calls ResizePseudoConsole.
   This is one new IPC message.
3. **Do not set INHERIT_CURSOR.** Without it ConPTY needs no answer at
   start. If it is ever set, proto must answer `ESC[6n` at once.
4. **Pass the queries ConPTY forwards to emu, and its answers back**
   (XTVERSION, kitty `?u`, 14t). They arrive at the program (§4.2).
5. **Drop ConPTY's own extras before the client.** `ESC[8;r;c t`,
   `?9001h/l` and the start-up clear are ConPTY's, not the program's.
   The D9 allow-list already keeps them from the client. tuios.dev/vt
   ignores the first two [M].
6. **Send keys as win32-input-mode when ConPTY asks for it**, so
   Ctrl+Break, key up and Alt combinations reach console programs.
   Plain VT is enough for everything else.
7. **Close with ClosePseudoConsole and keep reading** until EOF. It
   sends CTRL_CLOSE_EVENT to the shell, which then dies.
8. **Start Git bash as `usr\bin\bash.exe --login -i` with
   `MSYSTEM=MINGW64`.** Find it from the Git install (`git --exec-path`
   or the registry), not from a fixed path: here it is under scoop.
9. **Set `COLORTERM=truecolor` and maybe `TERM=xterm-256color`** in the
   shell's environment. ConPTY keeps truecolor (§4.2).
10. **Decide on the code page** (see §7, question 3).
11. **Give a CTRL_C path that needs no VT.** `0x03` is enough today
    (§4.3).

The D14 rule "sessions are login shells" maps to: the user's chosen
shell, started with its login or profile flags (`--login -i` for bash,
no flags for cmd and PowerShell).

## 7. Open questions for Dan

1. **Install PowerShell 7?** The spike tested Windows PowerShell 5.1
   only. 5.1 has no `` `e `` escape, so many prompts and modules that
   use VT need 7. A run with `pwsh.exe` needs it on the machine.
2. **Use Windows' ConPTY or ship our own?** Microsoft publishes a newer
   ConPTY (`conpty.dll` with `OpenConsole.exe`, MIT, from the Windows
   Terminal project). The spike used the inbox one only. Shipping our
   own adds two files and a dependency, but can give fixes before
   Windows does. The inbox one of build 26300 worked for every test.
3. **Code page.** Should the spawner make UTF-8 the default for the
   session (for example `chcp 65001` in cmd's AutoRun or an argument,
   or `[Console]::OutputEncoding` in a PowerShell profile)? This
   changes what old programs print.
4. **Git for Windows 2.43.0 is from 2023.** Its MSYS loses emoji on
   input. A newer Git for Windows can fix this. Do you want it updated?
5. **The root mark and echo-off check on Windows** (§5, item 5). The
   Windows form of "the far keyboard runs as root" is "the shell is
   elevated". The spawner knows this from the token at start. Is that
   enough?
6. **The sandbox of proto and emu on Windows** (D22). This spike did not
   test it. AppContainer or a restricted token is a separate spike.

## 8. Answers (2026-12-26, Dan)

1. **PowerShell 7:** install it with scoop for the tests.
2. **ConPTY:** the inbox ConPTY only. mosey does not ship `conpty.dll`
   or `OpenConsole.exe`, so the binary stays one file. The losses in §5
   are known limits. If Windows gets a working passthrough mode, turn it
   on and run this harness again.
3. **Code page:** the spawner makes UTF-8 (65001) the default.
4. **Git for Windows:** update it with scoop for the tests.
5. **Root mark:** an elevated token is the root mark. The spawner reads
   it at start. An elevation inside the session opens a new window
   outside the session, so mosey does not see it.
6. **Sandbox:** answered by S16.

## 9. Password prompts and the echo-off bit (research, 2026-12-27)

On Linux, proto reads `!ECHO && ICANON` from the pty (`pty.EchoOff`).
It stops predictive echo (D12) while the user types a secret. ConPTY has
no termios. This section says what Windows gives in its place. Sources:
a deep-research run (25 claims checked with three votes each, 20
confirmed), and a read of the sources in `microsoft/terminal`,
`microsoft/sudo`, `gerardog/gsudo` and `PowerShell/openssh-portable`.

### 9.1 How Windows programs read a password

The program turns echo off in the console, not in a terminal layer.

| Method | Programs | Input mode during the read |
|---|---|---|
| Clear `ENABLE_ECHO_INPUT` and `ENABLE_LINE_INPUT`, then `ReadConsoleW` | Rust `rpassword` 7.5 (`src/windows.rs`) | line off, echo off |
| Raw keys with `ReadConsoleInput`, nothing echoed or `*` | `_getwch` (Windows OpenSSH `readpassphrase`, `contrib/win32/win32compat/misc.c:1203`), .NET `Console.ReadKey(intercept)`, PowerShell `Read-Host -AsSecureString` (`ConsoleHostUserInterface.cs`, `ReadLineSafe`, one `*` for each key) | raw: line off, echo off |

- Raw mode is also the mode of vim and other full-screen programs.
  Windows has no state that marks a password prompt alone, as
  `!ECHO && ICANON` does on Unix.
- PSReadLine sets the invalid mode `0x1e4` (echo on, line off).
  OpenConsole stores it, then returns `E_INVALIDARG`
  (`src/host/getset.cpp:388-401`). So a check must read both bits.

### 9.2 What a host can see

- **Nothing through ConPTY.** The documented API has one flag,
  `PSEUDOCONSOLE_INHERIT_CURSOR`. OpenConsole writes VT for a change of
  the mouse mode (SGR 1006) and of wrap (DECAWM) only, not for echo
  (`src/host/getset.cpp`). The undocumented flags do not report the mode
  either. This is "nothing documented", not "impossible".
- **The mode by sampling.** The console keeps one input mode for each
  input buffer (`src/host/inputBuffer.hpp:23`), shared by all its
  processes. A helper can call `AttachConsole(pid)`, open `CONIN$` with
  `GENERIC_READ` and call `GetConsoleMode`. Microsoft sudo uses the same
  `AttachConsole` call (`sudo/src/elevate_handler.rs:117`).
- **The limits of sampling:**
  - A process attaches to one console only: one helper for each session.
  - There is no event, so the helper polls. A short prompt can fall
    between two samples.
  - The helper joins the console's process list. That changes Ctrl
    events and idle detection.
  - Not tested against a live ConPTY session.
- **No other terminal solves it on Windows.** WezTerm's
  `detect_password_input` reads termios on Unix only.

### 9.3 What sudo and gsudo do

Microsoft sudo detects no password prompt and takes no password: it
elevates through UAC. It protects by isolation, in one of three modes
(`sudo/src/helpers.rs:33-37`):

1. `ForceNewWindow` (the default in Settings): a new console, as `runas`.
2. `DisableInput`: the caller's console, with stdin closed.
3. `Normal` (inline): the caller's console, in full.

Microsoft states that in inline mode, a normal process in the same
console can send input to the elevated process and read its output.
gsudo's docs say the same: processes of one user are not a security
boundary on Windows.

### 9.4 Decision for mosey (2026-12-29, Dan)

- **First version:** the Windows `EchoOff` returns false. In adaptive
  mode (the default), predictions show only from a round trip of 38 ms
  (`predict.ShowFrom`). A local session's round trip is below 1 ms, so
  the gap has no effect there. It is a known limit with
  `-predict always`.
- **With a remote Windows server:** spike a helper that polls the mode.
  Count "echo off, and not on the alternate screen" as a possible
  secret. That catches `rpassword`, `Read-Host -AsSecureString` and
  `_getwch`, and it leaves vim out. The spike must also measure the mode
  at a plain Git bash prompt: a false positive there turns predictions
  off all the time.
