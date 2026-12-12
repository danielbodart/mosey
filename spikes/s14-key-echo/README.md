# Spike S14: key-echo latency with a GUI surface

Spike S14 measures key-echo latency while a GUI surface changes
(`docs/spec/ui.md` §3.9). It runs on each profile of
`netsim.Profiles()` in `testing/synctest`. It compares three designs:
the terminal alone, one shared SSP channel, and a separate SSP channel
for the UI. It measures and does not pass or fail. Dan reads the
results and sets the thresholds of the latency gate.

The typist of the case comes from Dan's own measured key gaps [M], for
normal typing and for voice dictation (Dan, 2026-12-11). `keygaps`
records these gaps.

## keygaps

`keygaps` runs a command on a new pty. It copies your keys to the
command and the command's output to your terminal, unchanged. For each
read of the keyboard, it writes one line: the time, the byte count, and
the count of each class of key. It never writes the keys. The file has
only digits and tabs after its header, so passwords are safe.

The classes are printable, enter, backspace, escape, paste, paste bytes
and other.

### Record a session

1. Build the tool:

   ```sh
   cd spikes/s14-key-echo
   mise exec -- go build -o /tmp/keygaps ./cmd/keygaps
   ```

2. Start a recording of normal typing:

   ```sh
   /tmp/keygaps -label typing
   ```

3. Work in the shell as usual for 10 to 20 minutes.
4. Type `exit` to stop. keygaps prints the path of the file.
5. Do steps 2 to 4 again with `-label dictation`. Dictate in place of
   typing.

The files go to `recordings/keygaps-LABEL-YYYYMMDD-HHMMSS.tsv`. Git
ignores `recordings/`. To use a different file, give `-o FILE`. To run
a different command, put it after `--`, for example
`/tmp/keygaps -label typing -- vim notes.txt`.

### Read the results

```sh
/tmp/keygaps -summary recordings/*.tsv
```

For each file, and for all files together, the summary gives:

- the number of reads;
- the gap between reads in ms: p50, p90, p95, p99 and max;
- the share of reads with more than one printable rune (bursts), and
  the burst sizes;
- the number of pauses (gaps over 2 s).

Gaps over 30 s are not in the percentiles, because you were away. The
summary gives their number.

### Limits

- The classes are best effort. An escape sequence or a paste marker
  that is split between two reads can count twice.
- If stdin is not a terminal, keygaps records it but does not set raw
  mode. At the end of stdin, it sends Ctrl-D to the command. An
  interactive shell can miss this Ctrl-D while it starts, and then
  keygaps waits. Use a terminal for real recordings.

## The measurement

The packages are:

- `ssp`: a copy of `internal/ssp` with the fit hook of `ui.md` §3.5.
  `ssp/doc.go` lists each difference from production.
- `layers`: a toy of the container, with the fit and the hold.
- `ledbat`: the delay-based pacer of the separate-ledbat design, from
  RFC 6817 and the LEDBAT++ draft. `ledbat/ledbat.go` gives each
  constant and its reason.
- `sim`: the datagram path with the rate limit, the echo server, the
  typists, the workloads, the runs and the tables.

`go test ./...` runs the unit tests and a short smoke run.

### Run the full sweep

1. Put recordings in `recordings/`, if you have them. Without them,
   the sweep uses the log-normal typist only.
2. Run the sweep:

   ```sh
   cd spikes/s14-key-echo
   S14_FULL=1 mise exec -- go test ./sim -run 'TestSweep$' -timeout 0
   ```

3. Read `results/sweep.md`. `results/sweep.csv` has every number.

The sweep takes about 3.5 hours on 24 CPUs. For a smaller trial, set
`S14_SEEDS`, `S14_MINUTES` and `S14_OUT`.

The decision rows are lan, lte-driving and the calm profiles. The
calm profiles have no delay spikes. The stress rows are hotel-wifi,
train and hsr as netsim has them.

### Run round 3

Round 3 compares the terminal, separate, separate-paced and
separate-ledbat. It runs on the decision profiles only, at three rates:
as is, 1 Mbit/s and 256 kbit/s. It also measures how fast the ledbat
pacer comes back after the path changes.

```sh
cd spikes/s14-key-echo
S14_ROUND3=1 mise exec -- go test ./sim -run TestRound3 -timeout 0
```

Read `results/round3.md`. `results/round3.csv` has every number.
