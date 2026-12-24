# Spike S15: ConPTY as mosey's pty on Windows

S15 tests if the Windows pseudo console (ConPTY) can back a mosey
session that runs PowerShell, cmd or the bash of Git for Windows. The
findings are in `docs/spikes/s15-conpty/FINDINGS.md`. The raw captures
are in `docs/spikes/s15-conpty/data/`.

The module uses `golang.org/x/sys` and `tuios.dev/vt` only, with
`CGO_ENABLED=0`. Production code must not import it (AGENTS.md).

## Parts

| Path | What it is |
|---|---|
| `conpty/` | A thin wrapper of CreatePseudoConsole, ResizePseudoConsole, ClosePseudoConsole and CreateProcess with `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`. Windows only. |
| `cmd/probe/` | The Windows program. `run` drives a command on a ConPTY from a script and records each byte. `flags`, `lifetime` and `holder` test the API. `emit`, `env` and `ctrlc` are target programs that run inside the ConPTY. |
| `cmd/analyze/` | The Linux program. It replays a capture into `tuios.dev/vt` and prints the screen, the titles and the style of chosen cells. |
| `scripts/` | The `run` scripts that made the captures. |

## Script verbs of `probe run`

- `wait "TEXT" [ms]`: wait until the output, with escapes removed, has TEXT.
- `send "GO-QUOTED"`: write bytes to the ConPTY input.
- `sleep MS`, `resize COLS ROWS`, `mark NAME`, `close`, `exit [MS]`.

## Run it

1. Build the Windows program:

   ```sh
   cd spikes/s15-conpty
   GOOS=windows GOARCH=amd64 go build -o probe.exe ./cmd/probe
   ```

2. Copy `probe.exe` and `scripts/*` to one folder on the Windows machine.
3. Run a script in that folder, for example:

   ```bat
   probe.exe run -cmd cmd.exe -script cmd.txt -out cmd
   ```

4. Copy `cmd.bin` and `cmd.log` back, and replay them:

   ```sh
   go run ./cmd/analyze -all path/to/cmd
   ```

The scripts give absolute paths under
`C:\Users\dan\AppData\Local\mosey-test\s15\`. Change them for another
machine.
