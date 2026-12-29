# Screen: the terminal model, the cell-diff format and the allow-list

Owner: **screen** (`internal/screen`, `internal/render`, `internal/emu`).
Slice 1. Written before the code, as PLAN §4 and §6 ask, and the code is
written from it.

This document covers:

- the screen model (`screen.Grid`) and its invariants;
- the history: lines that scrolled off the top, for the local terminal's
  own scrollback (§2.5, added by the scrollback slice);
- the cell-diff wire format (O11);
- the D9/D27 allow-list and the D23 bounds;
- what the server's emulator must do to fill a Grid;
- what the client's renderer must do to draw one;
- what the client must never do.

PLAN §2 (D1–D28) is locked. Where this document cites a decision, the
decision wins. Where it needs an interface that `internal/` does not have
yet, §11 lists the change. The code is not edited from here.

**Provenance of constants.** Every number carries one of these tags:

| tag | meaning |
|---|---|
| [D*n*] | a locked decision in PLAN §2 |
| [paper §*x*] | Winstein & Balakrishnan, USENIX ATC 2012 |
| [measured S2] / [measured S5] | the spike findings in `docs/spikes/` |
| [measured here] | counted for this spec from files committed in the repo (the method is given) |
| [RFC *n*] / [ECMA-48] / [xterm] | a published standard, or xterm's documented control sequences (ctlseqs) |
| [7501 *section*] | the Program Status Protocol (OSC 7501), revision 0.4 (2026-10-10), <https://www.superlogical.com/rex/docs/build/program-status>; the section is the page's own heading |
| [derived] | our own choice; the reasoning sits next to it |

Nothing here is taken from Mosh's source (PLAN §4). The diff format is new
and mosey's own. Mosh's only part in it is the idea, from the paper, that
the server-to-client object is the screen and that intermediate screens may
be skipped [paper §2, §2.3].

---

## 1. The rule this all serves (D9)

The server runs the terminal emulator. The client receives structured
cells and draws them with escape sequences it writes itself. **The client
never parses a remote escape sequence.** It has no VT parser on any path
that bytes from the network can reach. Only seven kinds of remote-chosen
bytes are ever written to the user's real terminal:

1. cell text: grapheme clusters that passed the allow-list (§4.2);
2. the window title, through the allow-list (§4.1);
3. OSC 8 link URIs, through the allow-list (§4.3);
4. OSC 52 clipboard data, which the client base64-encodes itself, so it
   never reaches the terminal raw (§4.4);
5. the container mark's three values (OSC 666 `vte.container.*`), through
   the allow-list and re-escaped by the client itself (§4.6);
6. the current directory's `file:` URI (OSC 7), through the allow-list
   (§4.7);
7. program status records (OSC 7501), through the allow-list, and
   written again by the client itself, with the texts in base64 that it
   encodes itself (§4.11).

Every other byte the client writes comes from a fixed table in
`internal/render` (§8.2), with numbers formatted by the client.

The client also marks the local terminal **itself**, with termprops of
mosey's own (§8.8): that the session is remote, naming the host as the
user typed it, and that the program at the far keyboard runs as root.
Neither is a remote-chosen byte. The host comes from the user's own
command line, and root from the server's measurement of the pty (§4.8),
which reaches the client as a bit that no output can set. A program
that prints mosey's marks gives only claims (§4.6): a remote mark, and a
root mark that can only add red. So `cat evil.txt` cannot hide that the
session is root (Dan, 2026-11-16; [D: Dan, 2026-12-28]).

Kinds 5 and 6 were added to the list after slice 1 (Dan, 2026-11-16),
and kind 7 after them (Dan, 2026-12-05). D9
says "anything deliberately passed through goes through a strict
allow-list"; these extend the list in that way and loosen nothing: each
value is checked in full at both ends, bounded in bytes, and has no C0,
DEL or C1 code point.

Kinds 1, 2 and 5 reach the terminal as UTF-8 only when the local locale's
codeset is UTF-8. Otherwise every non-ASCII character is written as `?`
(§8.3). A terminal that is not in UTF-8 mode can read the continuation
bytes 0x80–0x9F inside ordinary UTF-8 as C1 controls (`threat-model.md`
§4.7).

The allow-list is enforced at both ends [D23]. The server sanitises: its
emulator snapshot replaces or drops anything outside the list. The client
re-checks: `Grid.Apply` refuses a whole diff that breaks the list. The
same `Apply` also guards proto against a compromised emu (§7.3), so one
fuzzed decoder protects both boundaries.

## 2. The screen model

### 2.1 Fields

`screen.Grid` (`internal/screen/grid.go`) holds:

| field | meaning | on the wire (§5) |
|---|---|---|
| cells | `cols × rows` of `Cell{Text, Width, Style}` | SIZE, row and cell ops |
| `Cursor` | `X`, `Y`, `Visible`, `Shape` | CURSOR / HERE, CURSTYLE |
| `Title` | the window title (OSC 0/2), allow-listed | TITLE |
| `Modes` | input modes the client mirrors (§8.5) | MODES |
| `EchoOff` | `!ECHO && ICANON` on the pty [D12] | ECHO |
| `EchoAck` | newest input event the program has had for 50 ms [paper §3.2]; prediction's judgement (`prediction.md` §3) | ECHO |
| `EchoApplied` | how many input events the pty had taken when the screen was taken; prediction's *R* (`prediction.md` §3) | ECHO |
| `Clipboard` | latest OSC 52 write, `{Seq, Data}` [D27] | CLIP |
| `Container` | `{Name, Runtime, UID}`: the container mark the program set with OSC 666 (§4.6); all empty is no mark | CONTAINER |
| `Cwd` | the program's current directory as a `file:` URI from OSC 7 (§4.7); empty is none | CWD |
| `Root` | the pty's foreground process runs as uid 0, as the spawner measured it (§4.8); never from output | ROOT |
| `FarRemote` | the remote mark a far-side program set with OSC 666 `vte.ext.mosey.remote` (§4.6): the host of a mosey client nested in this session; empty is none | FARREMOTE |
| `FarRoot` | the root mark a far-side program set with OSC 666 `vte.ext.mosey.root` (§4.6): a mosey client nested in this session says its keyboard runs as root; a claim that can only add red, never sets or clears `Root` [D: Dan, 2026-12-28] | FARROOT |
| `Home` | the home directory of the pty's foreground process, from its environment, as the spawner measured it (§4.9); never from output; empty is not known | HOME |
| `Host` | the name of the machine the server runs on, as proto measured it (§4.10); never from output; mandatory in a client's first screen (§5.8) | HOST |
| `Status` | the program status records that programs set with OSC 7501, in the order of their last update, oldest first (§4.11); empty is none | STATUS |
| `Bell` | count of bells | BELL |
| `Rebuilt` (§11 item 1) | `{Seq, Reason}`: the emulator was rebuilt [D23] | REBUILT |
| `InputConsumed` (§11 item 15) | the index in the client's input stream up to which the server has written events to the pty: input flow control [`ssp.md` §10.1] | CONSUMED |
| `History` (§2.5) | `{Next, Lines, Wraps}`: the newest lines to scroll off the top of the primary screen, a bounded window numbered by `Next`, and how each line ends | HIST, HLINE, HROW, WRAP |
| `Wraps` | how each row ends: a hard end (0), soft-wrapped (`WrapSoft`: autowrap carried the text on into the next row), or soft-wrapped and padded (`WrapPadded` too: a wide character did not fit in the last column, so that cell is padding). A screen reader's text reads it (`accessibility.md` §4.1) [D: Dan, 2026-12-28]. moseygui's copy and the terminal client's renderer read it too (§8.3, §8.7) [D: Dan, 2026-12-29] | WRAP |

`Style` is `{Fg, Bg, Underline Color; Attrs; Link string}`. `Color` is
`DefaultColor` (0), `Palette(i)` (`1<<24 | i`) or `RGB(r,g,b)`
(`2<<24 | r<<16 | g<<8 | b`). `Attrs` are the ten bits defined in
`grid.go`, from `Bold` (bit 0) to `Strikethrough` (bit 9).

### 2.2 Invariants

Every Grid that `Apply` returns, and every Grid that an emulator's
`Snapshot` produces, satisfies all of these. `Apply` checks the ones a diff
can break (§5.8). Tests check all of them through `Grid.Valid` (§11
item 4).

- **G1, size.** `1 ≤ cols ≤ MaxCols` and `1 ≤ rows ≤ MaxRows`. The single
  exception is version 0 (§2.3), which is 0 × 0.
- **G2, widths.** Every cell's `Width` is 0, 1 or 2.
  - A cell has `Width` 0 if and only if the cell to its left in the same
    row has `Width` 2.
  - A `Width`-2 cell is never in the last column.
- **G3, continuation cells.** A `Width`-0 cell has `Text == ""` and the
  same `Style` as the `Width`-2 cell before it.
- **G4, text.**
  - A `Width`-1 cell's `Text` is either `""` (a blank) or a valid cluster
    (§4.2).
  - A `Width`-2 cell's `Text` is a valid cluster and is never empty.
  - `Text` is never `" "` (a single space). Blanks are `""`, so two grids
    that draw the same compare equal (§2.4).
- **G5, links.** Every `Style.Link` is `""` or a valid link (§4.3). Across
  the whole grid, there are at most `MaxLinks` distinct non-empty links,
  and their total length is at most `MaxLinkBytes`.
- **G6, style.**
  - Each `Color` is one of the three forms in §2.1, and no other bits are
    set.
  - `Attrs` has no bit above 9.
  - At most one of `Underlined`, `DoubleUnderline` and `CurlyUnderline` is
    set. They are one underline style, not three flags.
- **G7, cursor.**
  - `0 ≤ X < cols` and `0 ≤ Y < rows`. The emulator's "pending wrap"
    column, one past the last, is clamped to `cols − 1`.
  - `Shape` is in 0..6 (DECSCUSR [xterm]).
- **G8, the rest.**
  - `ValidTitle(Title)`.
  - `ValidContainer(Container)`, `ValidContainerValue(FarRemote)`,
    `ValidCwd(Cwd)` and `ValidHome(Home)` (§4.6, §4.7, §4.9).
  - `ValidStatus(Status)` (§4.11).
  - `len(Clipboard.Data) ≤ MaxClipboard`.
  - `Modes` fields are within their enums: `Mouse` 0..3, `MouseEncoding`
    0..1, and `KittyKeyboard` 0..31 (the five progressive-enhancement
    flags).
  - `Rebuilt.Reason` is in 0..3.
  - `EchoAck ≤ EchoApplied` (the ECHO op can't encode anything else,
    §5.6).
  - No row past the last is soft-wrapped. Each wrap is 0, `WrapSoft`,
    or `WrapSoft | WrapPadded`: a row is padded only if it wraps.
- **G9, history.**
  - `len(Lines) ≤ HistoryLines`, the widths of the lines sum to at most
    `HistoryCells`, and `len(Lines) ≤ Next`.
  - Each line is 1 to `MaxCols` cells wide and keeps G2, G3, G4 and G6
    as a row does.
  - No history cell has a link (§2.5).
  - Each line's wrap keeps G8's rule for a row's wrap.

### 2.3 Version 0

SSP starts both ends at version 0, "the empty object both sides know"
(`ssp.NewEndpoint`). For the screen, version 0 is `NewGrid(0, 0)`. It has:

- no cells;
- every field at its zero value: cursor at (0,0) and *not* visible, shape
  0, empty title, zero modes, zero counters, no clipboard.

A 0 × 0 grid is valid only as version 0. No diff may target 0 × 0 (SIZE
refuses 0, §5.6). `NewGrid(cols, rows)` for any other size gives blank
cells and zero values in every other field. The emulator's first snapshot
then sets `Visible` and whatever else it needs, and the first diff carries
the change.

### 2.4 Equality, clones, resizing

- **`Equal`** compares everything listed in §2.1:
  - the size and every cell's `Text`, `Width` and `Style`;
  - `Cursor`, `Title`, `Container`, `Cwd`, `Modes`, `EchoOff`, `EchoAck`
    and `EchoApplied`;
  - `Clipboard.Seq` together with `Clipboard.Data` (byte-equal);
  - `Bell`, `Rebuilt` and `InputConsumed`;
  - `History.Next` and every line of the window, cell by cell, with
    how it ends;
  - how each row ends (`Wraps`).

  Equal grids draw the same and drive input the same. `Diff(g, g)` is
  always empty, and an empty diff is valid and changes nothing.
- **`Clone`** is deep, but rows may be shared copy-on-write. This note is
  not normative, but it matters. SSP clones every version it keeps, and a
  full copy at the clamp is 500,000 cells, about 28 MB at 56 bytes per
  `Cell` (a Go-struct estimate [derived]). Sharing immutable row slices
  makes a clone cost one slice of row pointers. History lines are never
  written once they are in a grid, so a clone shares them too.
- **Fitting a row to width `C`** (used by `Resize`, SIZE, ROWS and SCROLL):
  1. Keep cells `0..min(len, C)−1`.
  2. If cell `C−1` now has `Width` 2, replace it with a blank of the same
     `Style`. Its continuation fell off the edge, and G2 must hold.
  3. Pad to `C` with default blanks (`Cell{Text: "", Width: 1}`).
- **`Resize(cols, rows)`**:
  - keeps rows `0..min(R, rows)−1`, each fitted to `cols`;
  - fills any new rows with default blanks;
  - clamps the cursor into the new bounds.

  It never reflows. The emulator decides what a resize does to the content
  (`grid.go`), and the next diff carries the outcome.

### 2.5 History (the scrollback slice)

PLAN §1 lists Mosh's "no scrollback, so everyone runs tmux inside it".
mosey uses the user's own terminal's scrollback instead, with no scroll
mode of its own (Dan, 2026-11-15): lines that scroll off the top of the
remote screen are printed above the client's screen, so they enter the
local terminal's history, and the mouse wheel, search and selection work
as they do for any local program.

- **What becomes history.** A line enters history when the server's
  emulator puts it in its own scrollback: when it scrolls off the top of
  the primary screen. That is the emulator's rule, as on a real terminal
  [xterm]: tuios applies it to a scroll region whose top is the screen's
  top, and to SU, and to the top rows a shrinking resize pushes out
  [measured here, a probe of tuios v0.3.2]. The alternate screen never
  makes history, nor does a scroll region that starts below the top row,
  nor ED 2 [measured here]. mosey adds no rule of its own (§6.3).
- **It is state, not a stream.** SSP synchronises objects [paper §2],
  so history is a field of the screen: a bounded, numbered append log.
  `History.Next` is the number of lines that have ever entered it, and
  `Lines` are the newest of them, oldest first, the line numbered
  `Next − len(Lines) + i` at index `i`. Each line keeps the width the
  screen had when it scrolled off.
- **The window.** Whoever holds a `History` keeps at most `HistoryLines`
  lines and `HistoryCells` cells (§3): after every append, the oldest
  lines are dropped until both hold. Dropping is the only way a line
  leaves, so both ends, applying the same rule to the same lines, hold
  the same window, and `Equal` can compare it.
- **The acknowledgement is SSP's.** The server diffs from the version the
  client acknowledged [paper §2.3], so a diff carries exactly the lines
  numbered from the acknowledged `Next` on. The client prints each line
  once, by number (§8.7), from its own copy of the state, keeping the
  number of the next line to print itself. The brief asked for the
  client to acknowledge the highest line it has *printed*; SSP's
  acknowledgement says *received*. The client prints what it receives on
  the frame that brings it, so the two differ by at most the lines of
  one frame, and the hold below leaves the window room for that: an
  acknowledgement of printed lines would change nothing the server
  sends. Whatever the client acknowledges, the server keeps the newest
  `HistoryLines` and no more (§3, `threat-model.md` §4.6).
- **While a client listens, the program waits for it** (Dan,
  2026-11-16: "Hold back while attached. While a client is connected,
  the server stops reading the program's output until the client has
  the lines, as ssh does: `cat bigfile` runs at link speed and nothing
  is lost."). proto, which reads the pty, holds the program back on
  SSP's acknowledgement (`server.md` §7). With `W` the window in lines
  at the screen's width, `min(HistoryLines, HistoryCells / cols)`, and
  `U` the lines of the window the client has not acknowledged (the
  published `Next` less the acknowledged one, at most the lines held, so
  a client new to the session lacks the window and no more), proto reads
  the pty only while `U < W/4`, and then at most `W/4` bytes at a time.
  The program, its output unread, fills the kernel's buffer (20–22 KB
  [measured here, `internal/pty`'s
  `TestAnInterruptDiscardsTheOutputNotYetRead`]) and blocks in `write`,
  as it would under ssh; a flood runs at the pace the client
  acknowledges, and every line reaches the local scrollback once, in
  order, with no marker [measured here: `seq 5000` and `seq 20000` over
  every netsim profile, `TestAFloodWhileTheClientListensReachesTheScrollbackWhole`].
  - **Why a quarter** [derived]: one byte scrolls at most one line of
    what `cat`, `seq` or a build log write (a line feed, or a wrap after
    at least one character), so after any read `U < W/4 + W/4 = W/2`;
    the client, which prints each frame as it arrives, may be as far
    again behind in printing what it acknowledged, and no line it lacks
    can fall out of the window. At 80 columns `W/4` is 250 lines, about
    20 KB of dense text and much less compressed (flate's 0.35x [M S5
    §8]): one frame's burst of 16 datagrams (`ssp.md` §5) carries it.
  - **Why small** (Dan, 2026-11-16, the small queue rather than "Ctrl-C
    drops the queue", so there is no special key and nothing is lost):
    what has been read and not acknowledged must cross before anything
    newer, the shell's prompt after Ctrl-C included. An interrupt from
    the keyboard makes the kernel discard the output not yet read but
    for the master's line-discipline buffer, 4095 bytes [measured here,
    the same test], so after Ctrl-C at most `W/2` lines and 4 KiB are
    still to cross: the prompt comes back within the time an ordinary
    command takes to answer, plus two hold cycles (a round trip, the
    100 ms delayed ack and a frame interval each), plus those bytes at
    the link's rate, at most `W/2 × (cols + 2)` and 4 KiB, about 45 KB at
    80 columns before compression, 360 ms at 1 Mbit/s and 1.4 s at
    256 kbit/s [derived]. That is the worst case: a read of `W/4` bytes
    adds only a few wide lines, so with wide lines the queue stays near
    `W/4` lines, half that [measured here: on a 300 ms,
    1 Mbit/s link an answer takes 450 ms and the prompt is back 900 ms
    after Ctrl-C with seq's short lines and 650 ms with lines of 79
    columns of noise, against bounds of 1.6 s and 1.9 s,
    `TestCtrlCDuringAFloodGivesThePromptBackPromptly`]. Keystrokes go to
    the pty whatever the hold (`server.md` §4.3), so the program gets
    its SIGINT at once, even while blocked in `write`.
  - **What it costs**: a flood moves about `W/4` lines per hold cycle,
    which on a quiet link is mostly the client's 100 ms delayed ack
    (D11): 3,000–6,000 lines a second on the LAN profile, 600–1,200 on
    the hotel, train and HSR profiles, 1,600–2,400 on the LTE trace
    [measured here, the same test].
  - **What can still be cut while it listens**: output that scrolls
    more lines than it has bytes (SU with a large count, ED tricks), the
    rows a shrinking resize pushes into history, and a window the client
    falls behind on while it is not listening (below). Each prints one
    marker for exactly the gap.
- **While nobody listens, the program never waits** (Dan, 2026-11-16:
  "While detached or in a dead spot, the program keeps running and the
  oldest lines are cut, so a build never stalls because your laptop is
  shut."). With no client attached, with the attached one silent for
  `SilentAfter` (15 s, when the session counts as detached,
  `bootstrap.md` §9.2), and once the shell has exited and proto drains
  the pty (T5, `server.md` §2.4), proto reads at full speed and the
  emulator keeps the newest `HistoryLines` of what scrolled. A dead spot
  shorter than `SilentAfter` holds the program, since the client may be
  back in a moment. A dead spot in one direction counts too: if only the
  server's datagrams are lost, the client's heartbeats (`ssp.md` §6.2)
  keep it heard, but its acknowledgement stops, so a hold that has gone
  `SilentAfter` without the acknowledgement advancing lifts the same way
  until it moves again [measured here:
  `TestAFloodWhileOnlyTheServersDatagramsAreLostRunsOn`]. When the
  client is heard again, or its acknowledgement moves, the hold resumes
  from what it has acknowledged, and if more than the window scrolled
  meanwhile it gets a window that starts after a gap: it prints one line
  saying how many lines are not shown, and carries on, so what it does
  print is in order and never doubled [measured here:
  `TestAFloodWhileTheClientIsSilentRunsOnAndAMarkerCountsTheGap`,
  `TestAClientLeavingMidFloodReleasesTheProgram`].
- **No links in history.** A history cell's `Style.Link` is always
  empty: G5's link budget is per screen, and a window of 200,000 cells,
  each with a distinct 2 KiB link, would hold 400 MB. The text and its
  style stay; the link is dropped by the emulator (§6.2).
- **A fresh client prints the whole window.** On attach or resume, the
  server sends the whole window, as for any client that starts from
  version 0, and a new client process prints all of it into the local
  scrollback (Dan, 2026-12-01: "go to 1000 lines"). Until then it
  printed one screenful (Dan, 2026-11-16), in case the local terminal
  already held the lines. In daily use a fresh client is mostly a new
  tab or another machine, which holds none of them, so one screenful
  was too little. Only a new client process in a tab that already
  showed the session prints some lines twice. A reconnect (R3) keeps
  its renderer, so it prints only what it has not printed (§8.7).
  After that first frame, new history flows into the scrollback as it
  scrolls.
- **Numbering belongs to proto.** emu numbers its own history from 0 in
  each generation; proto keeps the session's numbering across emu
  rebuilds and client attaches, as it keeps the counters (§7.2). A
  client that resumes, R1 or R3, sees the same numbers.

## 3. Bounds

| constant | value | provenance | enforced where |
|---|---|---|---|
| `MaxCols` × `MaxRows` | 1000 × 500 | [D23]; S2 measured 2.9 GiB in tuios at 5000 × 5000 [measured S2] | server: `ClampSize` before the pty and the emulator; client: SIZE |
| scrollback lines | `min(10000, ScrollbackCells / cols)` | [D23]; worst case about 100 B per history cell without links [measured S2] | emu, on every `Resize` |
| `ScrollbackCells` | 1,000,000 | [D23] | emu (`emu.DefaultScrollbackCells`) |
| emu `MemoryMax` | 512 MiB | [D23], [measured S2] | spawner's cgroup for emu (`server.md`) |
| `MaxCluster` | 64 bytes | tuios' own cluster cap [measured S2] | both ends, §4.2 |
| `MaxTitle` | 256 bytes, cut on a rune boundary | [derived]: far longer than any useful title, and the cap S2's allow-list used | both ends, §4.1 |
| `MaxLink` | 2048 bytes | [D27] | both ends, §4.3 |
| `MaxLinks` | 4096 distinct links per grid | [derived]: a full 1000 × 500 screen of `ls --hyperlink` names stays under it; it bounds client memory, which tuios does not (S2 measured link storage growing without limit) | both ends, G5 |
| `MaxLinkBytes` | 1 MiB of distinct link text per grid | [derived]: matches S2's link-table cap [measured S2]; 4096 × 2048 would be 8 MiB, more than a screen needs | both ends, G5 |
| `MaxContainerValue` | 256 bytes per container name or runtime | [derived]: it is shown in a header bar, as a title is, so the same cap as `MaxTitle`; flong's whole mark is under 256 bytes [flong `tty.zig` `mark`], and VTE's own cap is 1024 characters a value [flong `DESIGN.md` "OSC 666"] | both ends, §4.6 |
| `MaxContainerUID` | 10 decimal digits, at most 4294967295 | [derived]: a uid is a 32-bit number on Linux and macOS | both ends, §4.6 |
| termprop body | 8 KiB of OSC 666 body | [derived]: three values of 256 bytes, each at most doubled by escaping, are 1.5 KiB; the rest is room for termprops not carried. A longer body is ignored whole | emu, §4.6 |
| `MaxCwd` | 2048 bytes | [derived]: `MaxLink` [D27], since it is checked as a link is; a directory whose URI is longer is not carried | both ends, §4.7 |
| `MaxClipboard` | 64 KiB of decoded data | [derived]: [D27] asks for a cap and leaves the value to this spec. 64 KiB covers a long yank, and its 87 KiB of base64 is a few dozen datagrams. A larger write is dropped whole, never truncated: a truncated paste is a different paste | emu drops; client: CLIP |
| `HistoryLines` | 1000 lines | [D]: the most lines that can scroll between two states the client renders while nobody listens (an outage past `SilentAfter`, a detach) before lines are not shown; while a client listens, the program is held to a quarter of it (§2.5). A thousand lines is a screenful of build log many times over, and at 80 columns about 80 KB before compression, so the window a client is sent on attach or resume crosses a slow path in a moment rather than many seconds; D23's 10,000-line emulator scrollback would be ten times that on every resume. A fresh client prints all of that window (§2.5, §8.7) | both ends: the window (§2.5), and a diff carries at most this many lines (§5.6) |
| hold | `W/4` lines unacknowledged stop the pty reader, which then reads at most `W/4` bytes; `W = min(HistoryLines, HistoryCells / cols)`, so 250 at up to 200 columns | [derived] §2.5: under half the window unacknowledged, half left for the client's printing; Dan, 2026-11-16, for a small queue | proto (`server.Session`, `holdLines`) |
| `HistoryCells` | 200,000 cells | [derived]: `HistoryLines` lines at 200 columns, so the window is 1000 lines at any usual width and 200 at the D23 clamp's 1000; it bounds the window's memory (about 11 MB at 56 B a `Cell`) and its share of `MaxDiff` | both ends, as `HistoryLines` |
| `MaxStatusRecords` | 64 program status records | [7501 Limits]: the fewest records a terminal must keep. The protocol allows up to 256, but each record can carry 2 KiB of message, and every client gets the whole set (§5.6) | emu (evicts), both ends (`ValidStatus`) |
| status id | 1 to 128 bytes, 1 to 8 segments of 1 to 32 bytes | [7501 Limits] | both ends, §4.11 |
| `MaxStatusApp` | 32 bytes | [7501 Limits] | both ends, §4.11 |
| `MaxStatusTitle` | 192 bytes, decoded | [7501 Limits] | both ends, §4.11 |
| `MaxStatusMsg` | 2048 bytes, decoded | [7501 Limits] | both ends, §4.11 |
| `MaxStatus` | 64 KiB of STATUS body | [derived]: under `MaxProperty` (65,549, §5.4), so a decoder that does not know STATUS can step over it. 64 records of the largest size would be about 155 KiB, so this budget evicts as the count does | emu (evicts), both ends (`ValidStatus`) |
| `MaxDiff` | 64 MiB | [derived] §5.12 | `Apply` (a longer diff is refused unread), `ssp.Config.MaxRemoteBytes`, the IPC `Update` |
| cells written per diff | `2 × cols × rows` | [derived]: an encoder writes each cell at most once, plus one erase pass; this bounds the decoder's work, not only the diff's length | `Apply`, §5.8 |
| reply queue | 64 KiB, drop and count | [measured S2]: the naive design deadlocked in 0.2 s; a 64 KiB bounded queue completed | emu / proto (`server.md`) |
| `SyncHold` | 200 ms | [derived]: longer than any well-behaved synchronised frame, short enough that a program that never closes mode 2026 freezes its screen only briefly | emu holds its snapshot; proto's timer asks for it again (§6.3) |

A window size from the client is untrusted input, even though the client
is authenticated [measured S2]. The server applies `ClampSize` (to
`[1, MaxCols] × [1, MaxRows]`) before the pty's `TIOCSWINSZ` and before
`Emulator.Resize`. The client's decoder refuses a SIZE outside the same
range.

## 4. The allow-list (D9, D27)

Each rule has two halves:

- a **Sanitize** function, run by the server's emulator snapshot, which
  repairs or drops;
- a **Valid** test, run by the client inside `Apply`, which refuses the
  whole diff.

`ValidX(s)` is defined as `SanitizeX(s) == s`, so the two halves cannot
drift apart. The functions live in `internal/screen/allow.go`.

The **forbidden code points**, used below, are:

| set | code points | why |
|---|---|---|
| C0 | U+0000–U+001F | terminal controls (ECMA-48) |
| DEL | U+007F | |
| C1 | U+0080–U+009F | 8-bit controls: U+009B is CSI, U+009D is OSC. S2's review got `"a\u009d0;evil\u009cb"` into a title [measured S2] |
| bidi embedding, override and isolate | U+202A–U+202E, U+2066–U+2069 | they reorder the text that follows them in a terminal that does bidi (Trojan Source, CVE-2021-42574) |
| bidi marks | U+061C, U+200E, U+200F | stateless. Stripped from titles [D27]; allowed in cells (§4.2) |
| line and paragraph separators | U+2028, U+2029 | [derived]: some renderers break lines on them; nothing legitimate needs them in a terminal |

### 4.1 Title (OSC 0, OSC 2)

`SanitizeTitle(s)`:

1. Drop invalid UTF-8 byte by byte (`utf8.DecodeRuneInString`, rune error
   with size 1).
2. Drop every forbidden code point, including all the bidi marks [D27].
3. If the result is longer than `MaxTitle` bytes, cut it at the last rune
   boundary at or before `MaxTitle`.

An empty title is valid and means "no title". `mosey -list` shows the
title too: proto gives it to the spawner (`server.md` §3.3 `Describe`),
and the greeting carries it (`bootstrap.md` §9.2.1). OSC 1 (the icon
name) is ignored. The title stack (XTWINOPS 22/23) is the emulator's business; only
its current title is in the Grid.

### 4.2 Cell text

The **server decides grapheme clusters and widths** [measured S2: programs,
emulators and local terminals use different width tables]. The client
never segments text or measures widths. A valid cluster is:

- valid UTF-8, 1 to `MaxCluster` bytes;
- no C0, DEL, C1, bidi embedding/override/isolate, U+2028 or U+2029.

The bidi marks U+061C, U+200E and U+200F *are* allowed in cells. They are
stateless, they appear in real text, and each run of cells is placed by an
explicit cursor move (§8.3), so they can't move text across cells.

`SanitizeCluster(s)` returns `s` if it is valid, and U+FFFD (`"�"`)
otherwise. The cell keeps its width, so the layout does not shift.

### 4.3 OSC 8 hyperlinks

`SanitizeLink(uri)` returns `uri` unchanged if all of these hold, and `""`
otherwise:

1. `1 ≤ len(uri) ≤ MaxLink` [D27].
2. Every byte is printable ASCII, 0x21–0x7E. There are no spaces or
   controls, and IRIs must be percent-encoded. This also rules out ESC,
   BEL and ST inside the URI.
3. The bytes before the first `:` match `http`, `https` or `mailto`, ASCII
   case-insensitively (RFC 3986 §3.1: schemes are case-insensitive) [D27],
   and at least one byte follows the `:`.

When a link is dropped, the cell keeps its text and loses the link.
OSC 8's `id=` parameter is not carried. The client writes links without
one (§8.4). `file:`, `javascript:`, `data:`, `ssh:` and every other scheme
are refused [D27].

The server admits links into a snapshot in reading order (row by row, left
to right). A link not seen before is admitted only while G5's budget
(`MaxLinks`, `MaxLinkBytes`) allows it. A cell whose link is refused keeps
its text with `Link == ""`.

### 4.4 OSC 52 clipboard

- **Writes** (`OSC 52 ; <sel> ; <base64> ST`):
  - The emulator decodes the base64. If the decoded data is at most
    `MaxClipboard` bytes, it becomes `Clipboard.Data` and `Clipboard.Seq`
    goes up by one.
  - Larger writes are dropped whole and counted in the log.
  - The selection parameter is ignored. The client always writes the
    clipboard (`c`).
  - An empty write is allowed. It clears the clipboard.
  - The data may be any bytes, because the client base64-encodes them
    again before writing (§8.4).
- **Reads** (`OSC 52 ; <sel> ; ?`) are never passed on [D27]. The
  emulator answers them as tuios does by default: an empty clipboard
  [measured S2]. The client never reads the local clipboard for the
  server.

### 4.5 Never passed through

Everything not listed in §1 is consumed by the server's emulator and never
reaches the client in any form. That includes:

- DCS, APC, PM and SOS strings;
- DECRQM for modes the session cannot carry to the user's terminal (mouse
  1001, 1005, 1015, 1016; the size notification 2048), answered "not
  recognised" so the program uses what works, and in-band resize reports
  (`CSI 48 ; … t`), never sent: SIGWINCH carries the size;
- sixel and kitty graphics (sixel is not advertised and a kitty graphics
  query goes unanswered, as from a terminal without graphics: the emulator
  drops every APC it would answer with, since proto refuses APC replies;
  kitty uploads that name a file are refused);
- OSC 4/10/11/12 colour queries, which the emulator answers with the client's
  colours from `emu.Options`;
- OSC 9, OSC 777 and OSC 133 (a prompt mark still ends some status
  records, §4.11); and OSC 666 apart from the three
  `vte.container.*` properties of §4.6;
- DECCOLM;
- XTWINOPS resize and report requests;
- every query whose answer would come from the user's terminal.

The remote side can never resize, query or reconfigure the user's
terminal, except for the input modes the client chooses to mirror (§8.5)
and the container mark and directory it shows (§4.6, §4.7).

### 4.6 Container mark (OSC 666 `vte.container.*`)

VTE reads *termprops* from `OSC 666 ; <items> ST`, and a VTE-based
terminal can show them: Dan's GNOME Console shows `name · ~/path` in its
header bar and colours it as a container when `vte.container.name` is set.
flong, Dan's container launcher, sets the mark when it enters a container
and clears it when it leaves. Without this section the server's emulator
consumes the mark, and the user's terminal never learns which container
the remote shell is in (Dan, 2026-11-16).

What VTE does with the sequence is taken from flong's `DESIGN.md` ("OSC
666") and its `tty.zig` (`mark`, `unmark`), not from VTE's source:

- the items are separated by `;`;
- in a value, `\\` is a backslash, `\s` a semicolon and `\n` a newline;
  any other escape is refused, and so is a value over 1024 characters;
- `vte.container.` names no property and unsets all of them;
- the BEL-terminated form is refused, so the client always ends it with
  ST.

**The fields.** `Container{Name, Runtime, UID}`, three strings. All three
empty is no mark. The emulator also carries two of mosey's own
termprops: `vte.ext.mosey.remote` as `FarRemote`, one string, and
`vte.ext.mosey.root` as `FarRoot`, one bool. A mosey client nested in
the session writes them (§8.8). Empty and false are no mark. The
server's emulator consumes every other termprop and every other
`vte.container.*` property (§4.5).

`FarRoot` is a claim, as `FarRemote` is: a program can forge it. It
never sets or clears the measured `Root` (§4.8). The client shows root
when either is set, so a claim can only add red [D: Dan, 2026-12-28].

Why the remote mark goes through (Dan, 2026-11-27): a local session in
every terminal window is now the usual case. A `mosey dan-desktop` typed
in it is a nested client, and without its mark the tab stays local. A
forged remote mark can only make a tab purple. The terminal puts root
above it (§8.8), so it cannot hide red.

The container and remote marks are information, as in other tools, and
they keep their colours (Dan, 2026-12-11). On Linux, G20 slice D adds a
measured fact: proto sets the container colour when the pty's foreground
process is in another namespace (`ui.md` §14.5).

**`FarRemote`** must pass `ValidContainerValue`, the same rule as a
container name.

**`ValidContainerValue(s)`** (for `Name` and `Runtime`): empty, or 1 to
`MaxContainerValue` bytes of valid UTF-8 with no forbidden code point and
no bidi mark, the same set as a title (§4.1). It refuses rather than
repairs: a name cut short or with a character dropped names another
container. `SanitizeContainerValue(s)` is `s` if it is valid and `""`
otherwise.

**`ValidContainerUID(s)`**: empty, or 1 to 10 ASCII digits with no
leading zero (except `0` itself) whose value is at most 4294967295.
`SanitizeContainerUID` is defined from it as above.

**`ValidContainer(c)`** is all three valid.

**The emulator** reads the body tuios passes for any OSC number it does
not interpret (`vt.Callbacks.PrivateOSC`), so mosey parses no escape
sequence of its own, only the body's item list. For OSC 666 it:

1. ignores a body over 8 KiB (§3) whole;
2. splits what follows `666;` at every `;`, and takes the items in order,
   on a copy of the current marks:
   - `vte.container.` empties the three container fields;
   - `vte.ext.mosey.` empties `FarRemote` and clears `FarRoot`, as VTE
     unsets all of mosey's termprops for it;
   - `vte.container.name`, `vte.container.runtime`, `vte.container.uid`
     or `vte.ext.mosey.remote` with no `=` empties that field [derived:
     the bare name unsets one property as the prefix unsets all];
   - one of the four followed by `=` and a value sets that field to the
     value unescaped (`\\`, `\s`, `\n`); an empty value empties it;
   - `vte.ext.mosey.root` with no `=`, or with `=0` or `=false` (ASCII
     case-insensitive), clears `FarRoot`; with `=1` or `=true` (ASCII
     case-insensitive) it sets `FarRoot`; any other value (such as
     `yes`) makes the whole sequence change nothing [D: Claude: VTE
     ignores the one item; mosey refuses all, its rule for every carried
     value];
   - anything else is not carried and is skipped;
3. if any of the four's values has another escape, a `\` at its end, or
   fails its `Valid` test once unescaped (a `\n` makes a newline, a C0
   control, so it always fails), the whole sequence changes nothing:
   rejected input changes no state;
4. otherwise the copy becomes the marks. If `FarRemote` changed, the
   emulator also empties `Cwd` (§4.7).

The terminator does not matter to the emulator: tuios hands over the body
of a BEL-terminated sequence too, and it is the client that writes ST.

**The client** writes the marks only from these fields, re-escaping them
itself (§8.4); it never forwards the remote bytes.

### 4.7 Current directory (OSC 7)

`OSC 7 ; file://HOST/PATH ST` is how a shell tells its terminal its
current directory; a VTE terminal shows it (Dan's header bar shows
`~/path` from it) and opens new tabs there. The server's emulator used to
consume it.

**`SanitizeCwd(raw)`** returns the URI to carry, or `""`:

1. if `raw` is longer than `MaxCwd`, `""`;
2. every byte outside 0x21–0x7E is percent-encoded (`%XX`, upper-case
   hex), so a shell that writes spaces or UTF-8 raw still gets its
   directory carried; if that makes it longer than `MaxCwd`, `""`;
3. the scheme must be `file`, compared ASCII case-insensitively (RFC 3986
   §3.1), followed by `://` [derived: OSC 7's form always has the
   authority, even an empty one]; any other scheme gives `""`;
4. the rest is percent-decoded: every `%` must start a two-hex-digit
   escape, and the decoded bytes must be valid UTF-8 with no forbidden
   code point and no bidi mark (§4) — so a control encoded as `%1B`, or
   a C1 as `%C2%9C`, is refused as surely as a raw one, since the
   terminal decodes it to show the path;
5. otherwise the encoded URI.

**`ValidCwd(s)`** is `s == ""` or `SanitizeCwd(s) == s`: printable ASCII
only, so a valid `Cwd` is already in the form the client writes.

**The emulator** takes the directory from tuios' `WorkingDirectory`
callback (tuios passes the URI only when the body has exactly one `;`).
A URI `SanitizeCwd` refuses changes nothing; the last good one stays.
The emulator empties `Cwd` when the remote mark (`FarRemote`, §4.6)
changes value. A nested client came or went, so the directory that the
shell before it wrote names another host [D: Dan, 2026-12-28].

**The client** writes `OSC 7 ; <Cwd> ST` when `Cwd` changes to a
non-empty value (§8.4), and nothing on `Leave` (§8.6). It writes it
again after it writes a changed remote mark (§8.8). An outer mosey
emulator drops its directory then, and must get it back.

### 4.8 Root (measured, never from output)

GNOME Console colours a tab red while it runs something as root, which it
learns from the local process tree. A mosey tab's process tree is the
client's, so `sudo` at the far end never showed (Dan, 2026-11-16: "make
them a protocol rather than this kind of process detection").

**The field.** `Root bool`: the process at the far keyboard runs as root.
It is not terminal state and not the emulator's: the spawner measures it
(`server.md` §2.9) and proto sets it on each screen it publishes, as it
sets `EchoOff` (§7.2). An emulator's grid that sets it is a violation
(§7.3), and no escape sequence touches it, so printed output cannot set
or clear it. A printed root mark is the claim `FarRoot` (§4.6), a
separate field: it can add red, but it never sets or clears `Root`
[D: Dan, 2026-12-28].

**What is measured.** The pty's foreground process group, read with
`TIOCGPGRP` on the master, and the **effective** uid of that group's
leader, the process whose pid is the group id, from the `Uid:` line of
`/proc/<pgid>/status` [Linux proc(5)]. `Root` is that uid being 0.
So `sudo cmd` counts while it runs (sudo is set-uid root and leads the
job), and so does a shell from `sudo -i` or `su` (it is the leader of
each job it runs in the foreground, and of itself at its prompt). A
session that is root from the start, `mosey root@host`, is root
throughout.

What it does not see, by design or for cost [derived]:

- a root process that is not the group's leader (`ls | sudo tee f`
  leads with `ls`): reading every process's group costs a walk of
  `/proc`, where the leader is one small file;
- root inside a container entered from the far shell: the foreground
  process on the pty is the container tool, as the user;
- a leader `/proc` will not show (it has exited, or `hidepid`): `Root` is
  false. An unknown is never shown as root;
- macOS and anything else that is not Linux: `Root` is always false
  (`pty.ForegroundRoot` returns `errors.ErrUnsupported`, D22).

### 4.9 Home (measured, never from output)

OSC 7 gives `file://HOST/PATH`, not that host's home. A client knows
only its own home. So in a remote session, or in a container with a host
name of its own, a directory line showed the full path
(`/home/dan/src/mosey`) where a terminal on that host shows
`~/src/mosey`. Dan, 2026-12-01: find the far home in a sensible way, not
in a way that works only because both machines are the same; and it is
nice to have, so it is optional state (option A).

**The field.** `Home string`: the home directory of the process at the
far keyboard. Empty is not known. It is not terminal state: the spawner
measures it (`server.md` §2.10), and proto sets it on each screen it
publishes, as it sets `Root` (§4.8). An emulator's grid that sets it is
a violation (§7.3). No escape sequence touches it.

**What is measured.** `HOME` in the environment of the pty's foreground
process group's leader, the process §4.8 reads, from
`/proc/<pgid>/environ` [Linux proc(5)]. So the home and the directory
that OSC 7 gives both come from the far side's programs, and the client
can compare them whatever host name OSC 7 carries.

**`ValidHome(s)`**: `""`, or 1 to `MaxCwd` bytes that start with `/`,
of valid UTF-8 with no forbidden code point and no bidi mark (§4)
[derived: the client compares it with the decoded path of a `Cwd`,
which has the same rule and the same bound].

What it does not see [derived]:

- a leader that the user may not read: `/proc/<pid>/environ` needs the
  access of a ptrace read, so a set-uid `sudo` or `su` gives no home,
  and `Home` is empty while it leads;
- a `HOME` that the program changed after it started: `environ` is the
  environment the program was started with;
- a container entered from the far shell on a pty of its own: the
  leader is the container tool, with the user's home outside it;
- macOS and anything else that is not Linux: `Home` is always empty
  (`pty.ForegroundHome` returns `errors.ErrUnsupported`, D22).

**The client** may ignore it. The terminal client writes OSC 7 as it
came (§8.4), and the local terminal applies its own rule. moseygui's
title bar writes `Home` as `~` at the start of the directory
(`docs/plans/gui-and-platforms.md` §3.1). Only when `Home` is empty does
it use its own home, and only in a local session.

### 4.10 Host (measured, never from output)

The user must always see where a session is connected (Dan,
2026-12-02). OSC 7 and OSC 666 carry host names, but a program writes
them, so they can be forged. The server's own name comes over the
session that the client authenticated, so only the server can set it.

**The field.** `Host string`: the name of the machine that the mosey
server runs on. It is not terminal state. proto measures it once, at
its start, and sets it on each screen it publishes, as it sets `Root`
(§4.8). An emulator's grid that sets it is a violation (§7.3). No
escape sequence touches it. A nested mosey has its own server, so each
session's `Host` is the machine of that session.

**What is measured.** `os.Hostname()` in the proto role, before the
sandbox: the kernel's host name [gethostname(2)]. The kernel lets a
host name hold any bytes, so `HostFact` writes each byte outside
printable ASCII, and space and `%`, as `%XX` with upper-case hex
digits. The client reads the same bytes back; nothing is guessed or
dropped. A name that is empty or over 255 bytes stops proto with an
error [derived: Linux allows 64 bytes and macOS 255; no system gives
an empty name].

**`ValidHost(s)`**: 1 to `MaxHost` bytes of printable ASCII with no
space, in which each `%` starts `%XX` with two upper-case hex digits.
`MaxHost` = 765 [derived: 255 bytes, each written as `%XX`]. An empty
host is not valid: HOST is never cleared.

**Mandatory.** ROOT and HOST are in the first diff of each attach
(§5.8). A client never draws a screen without them, so it always knows
where its session is and whether root was measured.

**The client.** moseygui's title bar starts its second line with
`Host`. When the shell names another host, the bar adds it after `›`
(`docs/plans/gui-and-platforms.md` §3.1). The terminal client checks
the rule of §5.8 and shows nothing more.

### 4.11 Program status (OSC 7501)

A program can tell its terminal what it does with the Program Status
Protocol: `OSC 7501 ; state=working:app=cargo:title=… ST`. The terminal
keeps one record per id and can show it, for example on a tab. Some
programs (Claude Code among them) send reports only after the terminal
answers the probe `OSC 7501 ; ? ST`. The server's emulator answers it
(`server.md` §4.2). Before this section the emulator dropped each
report, so the user's terminal never saw one (Dan, 2026-12-05: "allow it
to flow through").

**What the protocol says** [7501 Syntax, Records and ids, States, Keys,
Limits]:

- A report is `key=value` pairs joined by `:`. `state` is `idle`,
  `working`, `done`, `blocked`, `error` or `clear`. `id` names the
  record: no id is the root record, and `a/b` is a child of `a`. `kind`
  (`permission`, `question`, `auth`) is for `blocked` only. `progress`
  (0 to 100) is for `working` and `blocked` only; no progress means
  "not known". `app` is the program's own name. `title` and `msg` are
  base64 of UTF-8 text.
- A report replaces its record whole. `state=clear` removes the record
  and every record below it. A clear with no id removes all records.
- When a new record would pass the record limit, the record updated
  least recently goes.
- A report that breaks a limit, has bad base64, or has a control
  character in its text is discarded whole.

**Who parses.** tuios parses each report with `tuios.dev/progstatus`
(§6.1). That package implements revision 0.2. Revisions 0.3 and 0.4 do
not change what a terminal accepts: 0.3 says no progress means "not
known", which progstatus already does; 0.4 adds lists of states and
kinds to the probe's answer, and removes terminfo. mosey parses no part
of the sequence itself.

**The field.** `Status []StatusRecord`, in the order of the last update,
oldest first. A `StatusRecord` is:

| field | value |
|---|---|
| `ID` | `""` for the root record, or 1 to 8 segments of 1 to 32 bytes of `[A-Za-z0-9_.+-]`, joined by `/`, at most 128 bytes [7501 Keys, Limits] |
| `State` | `StatusIdle` (1), `StatusWorking` (2), `StatusDone` (3), `StatusBlocked` (4) or `StatusError` (5). A clear is not a state: it removes records |
| `Kind` | `StatusNoKind` (0), or for `StatusBlocked` only `StatusPermission` (1), `StatusQuestion` (2) or `StatusAuth` (3) |
| `Progress` | 0 to 100, for `StatusWorking` and `StatusBlocked` only; else `NoProgress` (255) |
| `App` | `""`, or 1 to `MaxStatusApp` bytes of `[A-Za-z0-9_.+-]` |
| `Title` | decoded text, 0 to `MaxStatusTitle` bytes |
| `Msg` | decoded text, 0 to `MaxStatusMsg` bytes |

**`ValidStatusText(s, max)`**: at most `max` bytes of valid UTF-8 with
no forbidden code point and no bidi mark, the same set as a title
(§4.1). The protocol refuses control characters, and says that a
terminal should disarm bidi controls outside the grid [7501 Security].
**`SanitizeStatusText(s, max)`** drops what `ValidStatusText` refuses,
and cuts the rest at the last rune boundary at or before `max`, as
`SanitizeTitle` does.

**`ValidStatusRecord(r)`**: each field as the table says.

**`ValidStatus(rs)`**: at most `MaxStatusRecords` records, each valid, no
two with the same `ID`, and the STATUS body that encodes them (§5.6) at
most `MaxStatus` bytes.

**Values from a newer revision.** STATUS may be ignored (§5.4). A
refused diff ends the session (§5.9). Thus a value that a later revision
of OSC 7501 adds must not make the decoder refuse the diff. This is the
rule of `versioning.md` §8 (Dan, 2026-12-06): in STATUS's record, the
state is critical to the record, and the rest are optional (§5.6). The
decoder reduces each record to what this build knows, before it checks
the record:

1. A state that is not 1 to 5 drops the record. The client cannot show
   a state when it does not know its meaning. A state of 0 is not a
   value that a revision can add, so it is refused.
2. A kind that is not 0 to 3, or a kind on a record that is not blocked,
   reads as no kind. The record stays.
3. A progress over 100 (other than `NoProgress`), or a progress on a
   record that is not working or blocked, reads as no progress.
4. A field from a later release, after the message, is skipped.

The id, the app and the texts stay strict. They are far-side text, so
they are checked whether the record is kept or dropped. A dropped record
still counts when the decoder looks for two records with the same id.
The kept set is valid by `ValidStatus`, so an encoder sends it again
unchanged.

**The emulator** gets each report that passed progstatus through tuios'
`ProgramStatus` callback. It keeps its records in a list, oldest first,
and makes a new list for each change, so a grid it gave out never
changes. For each event:

1. A full reset (RIS) removes all records [7501 Records and ids]. A soft
   reset does not.
2. A clear removes the record with that id and every record whose id
   starts with that id and `/`. A clear with no id removes all.
3. Any other report becomes a record. `Title` and `Msg` go through
   `SanitizeStatusText`, and an `App` that is not valid becomes `""`.
   The old record with that id goes, and the new one goes at the end.
4. While the list has more than `MaxStatusRecords` records, or its
   STATUS body is more than `MaxStatus` bytes, the first record (the
   one updated least recently) goes [7501 Limits]. The new record is
   last, and alone it is always less than `MaxStatus`, so it stays.

**Lifetime** [7501 States]:

- A shell's prompt mark, OSC 133 `A`, removes every `working`,
  `blocked` and `idle` record. The protocol requires this for `working`
  and `blocked`, and allows it for `idle`. tuios gives the mark through
  its `SemanticMark` callback. The mark itself goes no further (§4.5).
- `done` and `error` records stay until a report replaces or clears
  them. The user's terminal decides when to hide them.
- The protocol also ends `working` and `blocked` records when the
  program exits. emu does not see processes, so it cannot do this. A
  program that exits with no clear and no prompt mark after it leaves its
  record until a report changes it. When the shell exits, the session
  ends and the client clears every record it wrote (§8.6). A later
  change can use the spawner's measure of the foreground process (§4.8)
  for this.
- An alternate screen does not change the records: they belong to the
  terminal, not to a screen [7501 Records and ids].
- When emu is rebuilt (§7.3), the new emu has no records. The next diff
  takes them away from the client.

**Not carried.** Nothing goes back to the program: a record cannot be
read, and the only answer is the probe's [7501 Feature detection].
OSC 9;4 progress is not read as a status.

**The client** writes the records to its own terminal only if that
terminal answered the same probe (`bootstrap.md` §6.2.1), and writes each
one again from the fields, with base64 it encodes itself (§8.4). It
never forwards the remote bytes. It keeps `Status` in its screen in
every case. moseygui shows it in its title bar
(`docs/plans/gui-and-platforms.md` §3.1).

**`mosey -list`** shows one summary of the records for each session:
the state of the record that a pane shows, its progress and its app
(`bootstrap.md` §9.2.1, §9.4). Proto takes the summary from the mirror of
emu's screen and gives it to the spawner (`server.md` §3.3 `Describe`).
Thus the list shows it also when no client is attached.

## 5. The diff format (O11)

### 5.1 What went wrong before, and the design that follows

O11 says S2's prototype came out bigger than raw output at its cadence.
S5's encoder did too:

| encoder | stream | pty bytes | diff bytes | diff / pty |
|---|---|---|---|---|
| S2 prototype, a frame per 1 KiB [measured S2] | claude / htop / less / unicode / vim | 6,021 / 34,849 / 8,908 / 1,073 / 14,865 | 7,896 / 48,139 / 9,945 / 1,684 / 19,299 | 1.31 / 1.38 / 1.12 / 1.57 / 1.30 |
| S2 prototype [measured S2] | fish / zsh | 2,646 / 23,259 | 1,438 / 16,652 | 0.54 / 0.72 |
| S5 O8 encoder, SSP schedule, 120 × 40, 50 ms [measured S5, pty bytes measured here*] | less / shell / vim | 71,391 / 4,787 / 48,826 | 208,849 / 16,274 / 62,376 | **2.93 / 3.40 / 1.28** |
| S5 O8 encoder [as above] | flood | 198,973 | 1,337 | 0.007 |

\* The pty bytes are the payload lengths summed over the committed
`spikes/s5-netsim-ssp/testdata/captures/*.bin`. Each file is a sequence of
records: a big-endian u64 in µs, a big-endian u32 length, then the bytes.
S5's own table reports its diff bytes as "raw", meaning its uncompressed
diff, not pty bytes.

The causes, read from the two encoders (both are our own spike code):

1. **A length prefix on every cell** (S2). An ASCII cell cost 2 bytes,
   where the terminal pays 1.
2. **One span per row, from the first change to the last** (S2). This
   restates every unchanged cell in between.
3. **No scroll detection** (S5). In `less`, each line scrolled restated all
   40 rows; the median frame was 4,704 bytes. S2's prototype had only a
   whole-screen scroll-up.
4. **A style record at the start of every run** (S5's was the SGR string
   itself), and style definitions (S2).
5. **A fixed header on every frame**, about 10 bytes in S5. Most of the
   shell session's 323 frames were keystroke echoes, which a terminal
   gets in 1 byte.

Coalescing at SSP's frame rate helps only some of this. S5 already
coalesced, and `less` still came out at 2.93×.

The design answers each cause:

| cause | this format |
|---|---|
| 1 | Printable ASCII is 1 byte per cell, with no prefix. A non-ASCII code point is its own UTF-8 bytes. Width 2 is a mode, switched by one byte per run, not per cell. Only a cluster of several code points pays 1 byte of prefix (§5.5). |
| 2 | Any number of spans per row. The write position moves with 1–3 byte ops (SKIP, COL, NEXT, POS). |
| 3 | SCROLL (2 bytes) and ROWS map target rows to *any* rows of the base. That covers whole-screen scrolls, scroll regions, and inserted or deleted lines. COPY moves cells within or between rows, for inserted and deleted characters. |
| 4 | A pen that persists through the whole diff, changed by deltas of only the fields that change. Links are defined once per diff and referred to by index. |
| 5 | No frame header. The write position starts at the cursor. An echo is `TEXT+HERE`, 2 bytes for one character (§5.11, example 1). |

The result: a diff states each changed cell at most once, at about the
terminal's own cost for its text, with positioning and styling cheaper
than the escape sequences a program would use. §5.12 has the per-change
costs and the acceptance gate.

The diff never refers to anything the receiver doesn't hold. SSP diffs
from a version the receiver has acknowledged [paper §2.3], and every op
reads only that base and the diff's own bytes. There is no cross-diff
dictionary and no style table that outlives a diff, so a lost datagram
can't desynchronise anything.

### 5.2 Primitives

- **varint**: an unsigned LEB128, as `encoding/binary.Uvarint` reads it,
  at most 10 bytes.
  - It must be minimal: a multi-byte varint whose last byte is 0x00 is an
    error.
  - Each field has a bound. The decoded `uint64` is compared with that
    bound *before* it is converted to `int`.
  - **No check adds or multiplies a wire value.** A sum such as
    `x + n ≤ C` wraps around in `uint64`: with `x = 5` and
    `n = 2^64 − 3` it is 2, and the check passes. So every bound in §5.6
    has the wire value alone on one side, and on the other a constant or
    a difference of decoder state whose order is already known (`C − x`,
    where `x ≤ C` always holds). Products become divisions:
    `n ≤ (C − x) / W`. The forms in §5.6 are normative, and a sum of a
    wire value with anything is a bug.
- **byte**: one octet.
- **colour**: one kind byte, then its payload.

  | kind | payload | `screen.Color` |
  |---|---|---|
  | `0x00` | none | `DefaultColor` |
  | `0x01` | index byte | `Palette(index)` |
  | `0x02` | `r g b` bytes | `RGB(r, g, b)` |
  | any other | | error |

- **string**: `varint length` then that many bytes. The length bound is
  given per field.
- **tail**: the body of a property op, and of a STATUS record, is its
  fields, then a tail of fields from a later release, which a decoder
  skips (`versioning.md` §8).

A diff is a sequence of ops, each starting with an opcode byte. There is
no header, no trailer and no padding. An empty diff (zero bytes) is the
identity. The format is versioned by the protocol version the handshake
agreed (`transport.md` §2.3, D8 V1), not inside the diff: a later version
adds ops as property ops, which a decoder that does not know one skips
unless it is critical (§5.4, `versioning.md`), so the two ends may be
different builds and still agree on every op they both know. An unknown
core opcode, or an unknown critical property op, is an error, never
skipped.

### 5.3 Decoder state

`Apply(diff)` works on a scratch copy of the Grid (copy-on-write rows) and
swaps it in only after the whole diff has parsed and validated (§5.8).
State during a diff:

| state | initial value |
|---|---|
| `C, R` (size) | base size, then SIZE's if present |
| rows | base rows (or as set up by SIZE / ROWS / SCROLL) |
| `x, y` (write position) | the cursor's position after SIZE's clamp (§2.4). Always `0 ≤ x ≤ C` and `y < R` (except in version 0, where there are no cells to write). `x = C` is reached by writing the last cell of a row; every op that writes or sets the cursor there checks `x < C` first |
| pen | the default `Style{}` |
| `w` (width for single code points) | 1 |
| last character | none |
| link table | empty; index 0 means "no link" |
| phase | 0 |
| property ops seen | none, and no unknown ones skipped |
| cells written | 0, against a budget of `2 × C × R` (at most 10⁶, so it fits in any `int`). Every write op checks `k ≤ budget − written` for the `k` cells it is about to write, before it writes any (§5.8) |

### 5.4 Opcodes

Two kinds of op (`versioning.md` §2):

- **Core ops** carry the cells, the cursor and the history: fixed
  layouts with no length, because a length byte on every cell op would
  cost the format what §5.1 bought (an echo would go from 2 bytes to 3).
  They are the format's envelope, every one critical: an opcode in a
  core range that this decoder does not know is an error, and only a new
  protocol number can add one (`versioning.md` §5).
- **Property ops** set one field of the screen's state each, and are
  length-prefixed, so a decoder steps over one it does not know:

  ```
  prop = opcode varint(L) body     ; opcode 0xC0..0xFF, body L bytes
  ```

  Bit 5 of the opcode is its critical marking: **`0xC0`–`0xDF` are
  critical**, and an unknown one is an error, as an unknown core op is;
  **`0xE0`–`0xFF` may be ignored**, and an unknown one is skipped.

- **Inside a property op** the body is the op's fields, then a tail
  (`versioning.md` §8, Dan, 2026-12-06):

  ```
  body = fields tail
  ```

  - After the fields that this decoder knows, the rest of the body is
    the tail. The decoder skips it and reads none of it. So a later
    release can add a field to the end of an op.
  - A known op with too few bytes for its fields is an error.
  - No property op has a critical length (`versioning.md` §8.1). An op
    that may be ignored has no critical field. A critical op has a later
    way to say something critical: a spare bit or value of its fields,
    which this decoder refuses, or a new critical op.
  - In an optional field whose values are an open set, a value that the
    decoder does not know reads as "unknown", as §5.6 says for each
    one. In a critical field it is an error.

| opcode | name | fields, in order | body now (was) | Critical op | Why critical or not |
|---|---|---|---|---|---|
| `0xC0` | MODES | `byte m0`, `byte m1`, `byte m2`, `byte m3`, all critical; then `byte m4`, optional, only when it is not 0 | the same; 1 B more while a program has mode 1007 reset | yes | it changes the meaning of what the client sends: how keys are encoded (DECCKM, the keypad, kitty's keyboard), and bracketed paste, without which a pasted newline would run as a typed one. No critical length: a new critical mode is a spare bit of `m0` or a new value of `m1`–`m3`, which a decoder refuses. `m4` is optional: a client that ignores mode 1007 sends the wheel's keys on the alternate screen, which costs the program a few cursor keys, not a changed meaning |
| `0xC1` | ECHO | `byte flags`, `varint ack`, `varint ahead`, all critical | the same | yes | it restricts prediction: `EchoOff` stops the client showing what is typed, at a password prompt above all (D12). No critical length: bits 1–7 of `flags` are spare, and a decoder refuses them |
| `0xC2` | CONSUMED | `varint index`, critical | the same | yes | it is input flow control (`ssp.md` §10.1): a client that ignored it would stall or misjudge what it may send. No critical length: a new kind of flow control is a new critical op |
| `0xE0` | CURSTYLE | `byte style` | the same | no | display: the cursor's shape and whether it shows |
| `0xE1` | TITLE | string title (0..`MaxTitle`) | 1–2 B more | no | display |
| `0xE2` | BELL | `varint count` | the same | no | display: a bell not rung |
| `0xE3` | CLIP | `varint seq`, string content (0..`MaxClipboard`) | 1–3 B more | no | a clipboard write not made is the safe way to miss one (§4.4) |
| `0xE4` | REBUILT | `varint seq`, `byte reason` | the same | no | a notice to the user |
| `0xE5` | CONTAINER | string name (0..`MaxContainerValue`), string runtime (0..`MaxContainerValue`), string uid (0..10) | 1 B more | no | a mark on the tab (§4.6, §8.8) |
| `0xE6` | CWD | string URI (0..`MaxCwd`) | 1–2 B more | no | a mark on the tab (§4.7) |
| `0xE7` | ROOT | `byte root` (0 or 1) | the same | no | a mark on the tab (§4.8): a client that ignores it shows a root shell as an ordinary one, which costs a warning, not an action |
| `0xE8` | FARREMOTE | string host (0..`MaxContainerValue`) | 1–2 B more | no | a mark on the tab (§4.6, §8.8): a client that ignores it shows a nested session as local |
| `0xE9` | HOME | string home (0..`MaxCwd`) | 1–2 B more | no | display (§4.9): a client that ignores it shows the directory without `~` |
| `0xEA` | HOST | string host (1..`MaxHost`) | 1 B more | no | it describes; it is not an instruction (§4.10). It is mandatory in a client's first screen (§5.8), which is another rule |
| `0xEB` | STATUS | `varint n` (0..`MaxStatusRecords`), then `n` records (§5.6); the body is 0..`MaxStatus` bytes | 1–2 B more a record | no | display (§4.11): a client that ignores it shows no program status, and the program still runs. The protocol itself lets a terminal ignore every report [7501 Feature detection] |
| `0xC3`–`0xDF` | | | | yes | unknown: an error |
| `0xEC` | FARROOT | `byte farRoot` (0 or 1) | 1 B; new | no | a mark on the tab (§4.6, §8.8): a client that ignores it shows a nested root shell as remote, not root [D: Dan, 2026-12-28] |
| `0xED` | WRAP | list rows, list lines (§5.6) | 2 B and 1 B a wrapped row or line; new | no | text for a screen reader (`accessibility.md` §4.1): a client that ignores it reads each row as a line of its own [D: Dan, 2026-12-28] |
| `0xEE`–`0xFF` | | | | no | unknown: skipped |

"Body now (was)" is the size of the body, without the opcode and `L`
[derived: a string's length is a varint of one byte below 128 bytes,
two below 16,384, three above]. A field that was the rest of the body
is now a string, so that a tail can follow it.

**Open sets.** These optional fields have values that a later release
may add to. A value that the decoder does not know reads as §5.6 says,
and never makes the diff an error: CURSTYLE's shape and its bits 3–6,
MODES's bits 1–7 of `m4`, REBUILT's reason, and a STATUS record's kind
and progress. A STATUS
record's state is an open set too, but critical to its record: a state
that the decoder does not know drops the record (§4.11). Every other
field is closed: a value outside its range is an error. In MODES and
ECHO, a spare bit or value is an error, because their fields are
critical (`versioning.md` §8.2, rule 5).

**Bounds.** Every property op's `L` is at most `MaxProperty` and at
most the bytes left, checked before its body is read. STATUS's `L` is
also at most `MaxStatus`. A diff may hold at most `MaxUnknownProps`
unknown ops, checked before each is skipped. A skipped op, or a tail,
changes nothing at all. `MaxProperty` = 65,549 [derived: CLIP's
largest body: a 10-byte varint, the 3-byte length of `MaxClipboard`,
and `MaxClipboard`]; `MaxUnknownProps` = 16 [choice:
more than the property ops defined so far; together at most about
1 MiB, inside §5.12's slack]. A known op's fields are each bounded as
they are read.

**Phases.**

- **Phase 0** is the very start of the diff. SIZE is allowed only as the
  first op.
- **Phase 1** comes after SIZE, or at the start if there is no SIZE. ROWS
  and SCROLL are allowed here, and only here.
- **Phase 2** begins at the first core op that is not SIZE, ROWS or
  SCROLL. From then on, SIZE, ROWS or SCROLL is an error.
- **Phase 3** begins at HIST, which may follow any phase. It carries
  the history lines (§5.6, history ops) and nothing else: after HIST the
  only ops allowed are HLINE, HROW, and the line ops TEXT (short and
  long), COL, SKIP, ERASE, REPEAT and PEN, which write the current
  history line instead of the screen. Every other op, property ops known
  or not included, is an error.

Property ops touch no row and no write position, so they neither end
phase 1 nor need it ended: a decoder that skips one it does not know is
in exactly the state a decoder that knows it is, but for the one field it
sets. That is what lets an unknown one be dropped with nothing changed.

When phase 1 ends, the row map (§5.6) is fixed. Every later op reads and
writes the rows as they stand after it.

New ops are added as property ops (`versioning.md` §2); a critical one
only for a client that advertised the feature it belongs to
(`versioning.md` §4), since a refused diff ends the session (§5.9).

### 5.5 The text stream

TEXT, TEXT (long) and TEXT+HERE carry a *stream*: bytes that write cells
at `(x, y)`, moving `x` along. A stream is read byte by byte:

| first byte `b` | meaning | consumes |
|---|---|---|
| `0x20` | a blank cell: `Text ""`, width 1 | 1 |
| `0x21`–`0x7E` | an ASCII cell, `Text = string(b)`, width 1. ASCII is never wide | 1 |
| `0xC2`–`0xF4` | the lead byte of one UTF-8 code point. The whole code point is one cell of width `w` | 2–4 |
| `0x01` | set `w = 1` | 1 |
| `0x02` | set `w = 2` | 1 |
| `0x03` | `n = next byte`, `2 ≤ n ≤ MaxCluster`; the next `n` bytes are one cluster, one cell of width `w` | 2 + n |
| `0x04`–`0x1F` | the next `b − 0x02` bytes (2–29) are one cluster, one cell of width `w` | 1 + (b − 2) |
| `0x00`, `0x7F`–`0xC1`, `0xF5`–`0xFF` | error | |

Rules:

- A code point read after a lead byte must decode with `utf8.DecodeRune`
  to a valid rune, with the full length available inside this op's
  stream.
- Every code point and cluster must be a valid cluster (§4.2). The client
  doesn't check that a multi-code-point cluster is *one* grapheme; the
  server decided that, and §4.2's rules are what keep it harmless.
- A stream may not end in the middle of a code point, a cluster, or the
  `0x03` length byte.
- `w` and the last character persist from op to op through the whole
  diff.
- A cell of width `W` needs `W ≤ C − x` and `W ≤ budget − written`. A
  width-2 cell writes the
  character at `x` with the pen as its style, and a continuation cell
  (`Text ""`, width 0, the same style) at `x + 1`.
- Every cell written gets the current pen as its `Style`. `x` advances by
  `W`, and the cells-written count rises by `W`.
- The last character becomes the cell's `(Text, W)`. A blank (`0x20`) is a
  last character too.

Why control bytes are free to use as markers: a valid cluster never
contains C0 (§4.2), so `0x01`–`0x1F` can't be cell text. They are bytes of
*this* format, never terminal controls. The client never writes them; it
decodes them into structured cells.

### 5.6 Op semantics and checks

Every op is checked before it changes the scratch state. Any check that
fails makes the whole diff an error (§5.9). The checks are written in the
order they run, and in a form that cannot overflow (§5.2): a wire value is
first compared with a constant or a known size, and only then used in a
subtraction from decoder state. `budget − written` below is the cells
the diff may still write (§5.3); an op that writes `k` cells checks
`k ≤ budget − written` before writing any.

**SIZE `cols rows`.**

- Requires `1 ≤ cols ≤ MaxCols` and `1 ≤ rows ≤ MaxRows`.
- The scratch grid becomes `Resize(cols, rows)` of the base (§2.4).
- `C, R` and the write position (the clamped cursor) update to match.

**ROWS `dst src n`.**

- Requires `dst < R`, `src < R₀`, `1 ≤ n`, `n ≤ R − dst` and
  `n ≤ R₀ − src`, where `R₀` is the *base's* row count before SIZE.
- Destinations must go up: each ROWS or SCROLL op's `dst` must be at or
  after the end of the previous one's range, so destinations never
  overlap. Sources may overlap, and a base row may be copied more than
  once.
- Meaning: when phase 1 ends, target row `dst + i` starts as base row
  `src + i`, fitted to `C`.
- **If any ROWS or SCROLL op is present, every target row that none of
  them names starts blank** (default style). If there are none, row `y`
  starts as base row `y`, fitted, as SIZE left it.

  So a scroll needs no op to clear the rows it uncovers, and a row that
  stays put inside a partial scroll (a status line) needs an identity
  `ROWS y y 1`.

**SCROLL `n`.** Exactly `ROWS 0 n (R − n)`, with the same checks. It
needs `1 ≤ n < R`. It is a separate op because a full-screen scroll is
the most common row move: every line of output at the bottom of a shell.

**POS `y x`.** Requires `y < R` and `x < C`. Sets the write position.

**COL `x`.** Requires `x < C`. Sets `x`; `y` is unchanged.

**NEXT.** Requires `y + 1 < R`. Sets `x = 0` and `y = y + 1`.

**SKIP `n`.** Requires `1 ≤ n` and `n ≤ C − x`. Moves `x` forward and
leaves the skipped cells as they are. It writes nothing, so it does not
count against the budget.

**ERASE `n`.**

- Requires `x < C`.
- If `n = 0`, set `m = C − x`. Otherwise require `n ≤ C − x`, and set
  `m = n`.
- Requires `m ≤ budget − written`.
- Writes `m` blanks (`Text ""`, width 1, the pen as style) and advances
  `x` by `m`. The cells-written count rises by `m`.

**ERASED.**

- Requires `x < C`, and that the extent below (`(C − x) + C × (R − y −
  1)` cells, all decoder state, at most 500,000) is at most
  `budget − written`.
- Writes blanks in the pen from `(x, y)` to the end of row `y`, and over
  every whole row below it. This is ECMA-48 ED 0's extent.
- The write position does not move. The cells-written count rises by the
  number of cells erased.

**REPEAT `n`.**

- Requires a last character, `1 ≤ n`, `n ≤ (C − x) / W` (integer
  division) and `n ≤ (budget − written) / W`, where `W` (1 or 2) is the
  last character's width.
- Writes the last character `n` more times, with the *current* pen, as
  the stream would.
- The cells-written count rises by `n × W`.

**COPY `sy sx n`.**

- Requires `sy < R₀`, `sx < C₀` (the base's size before SIZE), `1 ≤ n`,
  `n ≤ C₀ − sx`, `n ≤ C − x` and `n ≤ budget − written`.
- Writes base row `sy`'s cells `sx .. sx+n−1`, exactly as they were in
  the base, styles included, at `x .. x+n−1`. The pen is ignored, and the
  last character doesn't change.
- Advances `x` by `n`. The cells-written count rises by `n`.
- The copy may cut through a wide character. If it does, the end-of-diff
  check of G2 refuses the diff (§5.8).

**PEN `flags` fields.**

- `flags` bits:

  | bit | value | meaning |
  |---|---|---|
  | 0 | `0x01` | fg follows |
  | 1 | `0x02` | bg follows |
  | 2 | `0x04` | underline colour follows |
  | 3 | `0x08` | attrs follow |
  | 4 | `0x10` | link follows |
  | 5 | `0x20` | reset the pen to `Style{}` before applying the fields |

- Bits 6–7 must be 0, and `flags` must not be 0.
- The fields follow in bit order.
- **Colours** are as in §5.2.
- **Attrs** is a varint, at most `0x3FF`, with at most one underline bit
  set (G6).
- **Link** is a varint index, at most the number of LINK ops so far.
  0 means no link.
- Fields the flags don't name keep their current pen values.

**LINK `s`.**

- Requires `1 ≤ len(s) ≤ MaxLink` and `ValidLink(s)`.
- Appends `s` to the diff's link table. Its index is the table's new
  length (1-based).
- The diff may define at most `MaxLinks` links, totalling at most
  `MaxLinkBytes`.
- The link table belongs to this diff alone.

**CURSOR `x y`.** Requires `x < C` and `y < R`. Sets the cursor position.

**HERE.** Requires `x < C`, which also needs `C ≥ 1`. Sets the cursor to
the write position as it stands at this point in the diff.

**TEXT+HERE.** The stream is applied as for TEXT, then the op acts as
HERE.

The property ops below are each read from their body (§5.4): the
fields, then a tail that is skipped. A string below is §5.2's: a varint length, then the bytes.

**CURSTYLE `b`** (optional).

- Bit 7 is `Visible`, and bits 0–2 are `Shape` (DECSCUSR: 0 default,
  1–2 block, 3–4 underline, 5–6 bar; odd blinks) [xterm].
- Open set: a shape of 7, which this decoder does not know, reads as 0,
  the terminal's default. Bits 3–6 are for a later release, and read
  as 0. Neither is an error. The encoder writes them as 0.

**TITLE `s`** (optional). `s` is a string. Requires `ValidTitle(s)`.
Sets `Title`.

**MODES `m0 m1 m2 m3 [m4]`** (`m0`–`m3` critical, `m4` optional).

- `m0` bits are DECCKM (0), DECKPAM (1), bracketed paste 2004 (2), focus
  events 1004 (3) and alternate screen 1049 (4). Bits 5–7 must be 0.
- `m1` = `Mouse` (0–3).
- `m2` = `MouseEncoding` (0–1).
- `m3` = `KittyKeyboard` (0–31).
- A value outside these is an error: the fields are critical.
- `m4` bit 0 is `AltScrollOff`: the program reset mode 1007, xterm's
  alternateScroll [D: Dan, 2026-12-27]. Bits 1–7 are for a later
  release, and read as 0.
- `m4` is absent when the body ends after `m3`. Absent reads as 0:
  mode 1007 set, as from a sender of an older release. The encoder
  writes `m4` only when it is not 0, so a program that never resets
  1007 costs no byte. A present `m4` of 0 reads as absent. This is
  `versioning.md` §8.2 rule 9's rule for trailing fields of 0.
- Replaces `Modes` whole.

**ECHO `flags ack ahead`** (all critical).

- `flags` bit 0 is `EchoOff`. Bits 1–7 must be 0.
- `ack + ahead` must not overflow a `uint64`.
- Sets `EchoOff`, `EchoAck = ack` and `EchoApplied = ack + ahead`. Sending
  the difference keeps the usual case to one byte and makes
  `EchoAck ≤ EchoApplied` hold by construction (`prediction.md` §3). The
  encoder emits ECHO when any of the three differs from `from`.

**BELL `count`** (optional). Sets `Bell = count`. It is absolute, so it
is idempotent under SSP's resends. The client rings when the count goes
up (§8.4).

**CLIP `seq s`** (optional). `s` is a string. Requires
`len(s) ≤ MaxClipboard`, checked before it is read. Sets
`Clipboard = {seq, copy of s}`.

**REBUILT `seq reason`** (optional). `reason` is 0 none, 1 emu memory
limit, 2 emu panic or exit, 3 other. Open set: a reason over 3 reads as
3, other. Sets `Rebuilt` (§11 item 1).

**CONSUMED `index`** (critical). Sets `InputConsumed = index`. Any
`uint64` is accepted: the client clamps a value above its own stream's
length to that length [`ssp.md` §10.1], so the decoder needs no bound
(§11 item 15).

**CONTAINER `name runtime uid`** (optional). Each is a string. Requires
`ValidContainerValue(name)`, `ValidContainerValue(runtime)` and
`ValidContainerUID(uid)` (§4.6). Sets `Container` whole.

**CWD `s`** (optional). `s` is a string. Requires `ValidCwd(s)` (§4.7).
Sets `Cwd`.

**ROOT `b`** (optional). Requires `b` to be 0 or 1; any other byte is an
error, because a boolean is closed. Sets `Root` to `b == 1` (§4.8). It
may be ignored (§5.4): a client that does not know it shows no root
mark, and draws everything else as before. ROOT can get no critical
field or value: it is mandatory in a client's first screen (§5.8), and
a client that dropped it would refuse that screen (`versioning.md`
§8.2, rule 6).

**FARREMOTE `s`** (optional). `s` is a string. Requires
`ValidContainerValue(s)` (§4.6). Sets `FarRemote`. An empty string
clears it. It may be ignored (§5.4): a client that does not know it
shows no far-side remote mark, and draws everything else as before.

**FARROOT `b`** (optional). Requires `b` to be 0 or 1; any other byte
is an error, because a boolean is closed. Sets `FarRoot` to `b == 1`
(§4.6). It never touches `Root`. It may be ignored (§5.4): a client
that does not know it shows a nested root shell as remote, and draws
everything else as before [D: Dan, 2026-12-28].

**WRAP `rows lines`** (optional) [D: Dan, 2026-12-28; the layout
D: Claude]. Says how the rows and the history lines end (§2.1). Both
fields are lists, and both are optional:

```
list = varint n, then n varints v   ; n wrapped rows, first row first
v    = skipped × 2 + padded         ; skipped: the rows since the last
                                    ; wrapped one, or since row 0
```

- `rows` lists the soft-wrapped rows of the screen. It sets `Wraps`
  whole: every row that it does not name ends hard. `n ≤ R`, each `v ≤
  2R`, and each row `< R`, checked in that order before use (§5.2).
- `lines` lists the soft-wrapped history lines that this diff writes
  with HLINE, counted over HLINE's lines only, in order. A line that
  HROW copies ends as its base row did. `n ≤ HistoryLines` and each `v
  ≤ 2 × HistoryLines` when read; at the end of the diff each line must
  be one that HLINE wrote, or the diff is an error. Without HIST, a
  `lines` with `n > 0` is an error.
- An absent field, and a field with `n = 0`, are all hard ends. The
  encoder leaves out a field of `n = 0` at the end of the body
  (`versioning.md` §8.2 rule 9).
- **A wrap moves with its row.** When phase 1 ends with a row move
  (§5.6, ROWS and SCROLL), target row `dst + i` ends as base row `src +
  i` did, and a row that no move names ends hard. A SIZE keeps the
  wraps of the rows that stay. WRAP, wherever it stands before HIST,
  replaces the result. So a scroll costs no WRAP, and a wrapped line
  that scrolls off as HROW costs none either.
- A list costs a byte for each wrapped row, where a bitmap of two bits
  a row would cost 10 bytes on a 40-row screen [derived]. A shell's
  screen has few wrapped rows.

It may be ignored (§5.4): a client that does not know it reads each row
as a line of its own, as before, and draws everything the same.

**HOME `s`** (optional). `s` is a string. Requires `ValidHome(s)`
(§4.9). Sets `Home`. An empty string clears it. It may be ignored
(§5.4): a client that does not know it shows the directory in full, and
draws everything else as before.

**HOST `s`** (optional). `s` is a string. Requires `ValidHost(s)`
(§4.10), so an empty string is an error. Sets `Host`. HOST, as ROOT,
can get no critical field or value.

**STATUS `n records`** (optional). Sets `Status` whole: the records in
the order they come, oldest update first. `n = 0` clears it. Each record
is a varint length `L`, then its fields and a tail in `L` bytes
(`versioning.md` §8.2, rule 7), so a later release can add a field to
a record:

```
record = varint(L) body     ; L bytes
body   = string id          ; 0..128 bytes, "" is the root record
         byte state         ; 1 idle, 2 working, 3 done, 4 blocked, 5 error
         byte kind          ; 0 none, 1 permission, 2 question, 3 auth
         byte progress      ; 0..100, or 255 for none
         string app         ; 0..MaxStatusApp
         string title       ; 0..MaxStatusTitle
         string msg         ; 0..MaxStatusMsg
         tail               ; fields of a later release, skipped
```

- The state is critical to its record: a client cannot show a record
  whose state it does not know. The rest describe. A record has no
  critical length: a later meaning that the client must know is a new
  state, which an older client drops with the record.
- `n` is bounded by `MaxStatusRecords` before it is used, each `L` by
  the bytes left, and each string's length by its own bound before it
  is read (§5.2).
- A state over 5 is a state from a later release, and drops the record
  alone (§4.11). A state of 0 is an error: it is never assigned.
- The kind and the progress are open sets. An unknown value reads as
  "none" (§4.11).
- The bytes of a record after its message are its tail, and are
  skipped. So are the bytes of STATUS's body after the last record.
- Each record kept must pass `ValidStatusRecord`, and no two records may
  have the same id, a dropped one included (§4.11).
- The body is bounded by `MaxStatus` before it is read (§5.4).

The whole set goes, not a change to it, because a property op sets one
field whole (§5.4). The usual set is one or two records of a few dozen
bytes. It may be ignored (§5.4): a client that does not know it shows no
program status, and draws everything else as before.

**History ops (phase 3, §2.5).** They append lines to the history; the
diff states the number of the first one, and the lines follow in order.

- **HIST `seq`.**
  - Allowed once. Ends phase 1 if it is still open (the row map is fixed
    as at any phase-2 core op), and begins phase 3.
  - Requires `seq ≥ base.History.Next` (history only grows) and
    `seq ≤ 2^64 − 1 − HistoryLines`, so no count below can wrap.
  - Resets the pen to `Style{}`, `w` to 1, and the last character to
    none; sets the cells-written count to 0 against a history budget of
    `2 × HistoryCells`. There is no current line until an HLINE.
  - `seq > base.History.Next` means the lines between were never sent:
    the client fell behind by more than the window. The base's lines are
    all older than any the server still holds, so the result keeps none
    of them.
- **HLINE `cols`.**
  - Requires `1 ≤ cols ≤ MaxCols`, that fewer than `HistoryLines` lines
    came before it in this diff, and `cols ≤ HistoryCells − c`, where `c`
    is the widths of this diff's lines so far.
  - Appends a line of `cols` default blanks and makes it the current
    line, with the write position at its column 0. The line ops then
    write it exactly as they write a screen row (§5.5, §5.6), with `C`
    the line's width and the history budget in place of the screen's.
  - PEN may not set a link in phase 3 (flag bit 4 is an error there).
- **HROW `src`.**
  - Requires `src < R₀` and the same line and cell counts as HLINE, with
    `C₀` as the width.
  - Appends a copy of **base** row `src`, as it was before this diff, at
    its own width `C₀`. It is the cheap way to send the usual history
    line, which the receiver already holds as the top row of the screen
    it acknowledged: SCROLL 1 then HROW 0 is a line of output that
    scrolled, in 4 bytes, rather than its text a second time.
  - It leaves no current line: a line op after HROW, before an HLINE, is
    an error.
  - The line ends as base row `src` ended (WRAP).
  - Requires that the base row has no links (G9). A base row with a link
    is sent with HLINE and its text, the link dropped.
- **At the end of the diff** (§5.8), with `n` lines in it: each HLINE
  line passes G2, G3, G4 and G6; then, if `seq > base.History.Next`, the
  history becomes the `n` lines alone, and otherwise the base's lines
  followed by them; `Next = seq + n`; and the oldest lines are dropped
  until G9's bounds hold (§2.5). Since the diff's own lines fit the
  bounds, only base lines are dropped.

A HIST with no lines is valid: `seq > base.History.Next` with nothing
after it says the window the server holds is empty, which a proto whose
emu fell behind its own window can have (§7.2).

### 5.7 Ordering, summed up

The grammar, in EBNF:

```
diff     = [ size ] { rowmove | prop } { op2 | prop } [ history ] ;
size     = 0x41 varint varint ;
rowmove  = 0x42 varint varint varint | 0x43 varint ;
op2      = text | pos | col | next | skip | erase | erased | repeat | copy
         | pen | link | cursor | here | textHere ;
prop     = ( 0xC0 .. 0xFF ) varint body ;   (* body = fields tail,
             §5.4; modes, echo, consumed,
             curstyle, title, bell, clip, rebuilt, container, cwd, root,
             farremote, home, host, status, farroot, and unknown
             ones *)
history  = 0x60 varint { hline { lineop } | hrow } ;
hline    = 0x61 varint ;
hrow     = 0x62 varint ;
lineop   = text | col | skip | erase | repeat | pen ;
```

Along with the once-only rule in §5.4, the destination order of `rowmove`,
the critical marking and bounds of property ops (§5.4), and the bounds
above.

### 5.8 End of diff: final checks, then commit

After the last op, the decoder checks the scratch grid:

- **G2** and **G3** on every row a write op touched. Rows that only came
  through SIZE, ROWS or SCROLL were fitted from valid base rows, and
  fitting keeps G2 and G3.
- **G5** on the whole grid. An implementation should keep a reference
  count per link in the Grid, so this costs O(links changed), not
  O(cells).
- **G7**, the cursor in range.
- **G9** on the history lines this diff wrote, then the window (the
  history ops above).

The cells-written budget is not an end-of-diff check. It is enforced
before each write op runs (§5.5, §5.6). A decoder that counted only at
the end would already have done the work the budget exists to bound.

- **The mandatory facts.** A client's version 0 is `screen.FromServer()`,
  not `NewGrid(0, 0)`. A diff from it that changes anything must hold
  ROOT and HOST, or it is an error that names the missing op
  (versioning.md §3). A diff of unknown ops alone changes nothing, so it
  is no screen, and needs neither. This check is the last one. The server
  measures both, so a client never draws a screen without them. ROOT
  goes even as 0 in a screen with a `Host` (§5.10), so "not root" and
  "not measured" differ. emu's
  screens start from `NewGrid(0, 0)`, where the rule does not apply,
  because emu must not set them (§7.3). Thus ROOT and HOST can get no
  critical field or value (§5.6): a client that dropped one would
  refuse the screen. A client draws no surface of the UI channel (G20)
  before this first screen (`ui.md` §3.8).

If every check passes, the scratch rows and fields replace the Grid's.
Otherwise the Grid is untouched. `Apply` also refuses, without reading
it, any diff longer than `MaxDiff`.

The work is bounded:

- every op consumes at least one byte;
- the cell work is at most the budget, and in phase 3 at most the
  history budget;
- the row work is at most `R` row copies, plus at most `HistoryLines`
  history lines of at most `HistoryCells` cells.

### 5.9 Errors

`Apply` returns an error that wraps `screen.ErrInvalidDiff` (§11 item 2),
with the reason and the byte offset of the op that failed. An example:
`screen: invalid diff: TEXT cell at column 80 past width 80, op at offset
37`. On every error the Grid is exactly as it was (`Equal` to a clone
taken before).

What callers do with the error:

- **Client.** The server is authenticated, so an invalid diff means a
  bug or a compromised server. The client ends the session with "the
  server sent an invalid screen update", rather than waiting forever on
  an instruction it can't apply. That is failing closed; `ssp.md` has the
  final word on how SSP surfaces it (§11 item 9).
- **proto, applying emu's `Update`.** emu is treated as compromised: proto
  kills it, the spawner rebuilds it, and the client is told (REBUILT,
  reason 2) (§7.3).

### 5.10 Encoder (`Diff`)

Normative requirements on `g.Diff(from)`:

- **E1.** `from.Clone().Apply(g.Diff(from))` succeeds and the result is
  `Equal` to `g`, for every valid `from` and `g`, including version 0 as
  `from`.
- **E2.** `g.Diff(from)` is empty if and only if `g.Equal(from)`.
- **E3.** It writes each target cell at most once, and stays within
  `MaxDiff` and the cells-written budget for any valid `g`.
- **E4.** It is deterministic: the same inputs give the same bytes.
- **E5.** Whenever it emits SIZE, it emits CURSOR or HERE too. The decoder
  doesn't need this, but it keeps the cursor deliberate after a resize.
- **E6.** Spans start and end on character boundaries of the target: a
  span never starts on a width-0 cell, and never ends between a width-2
  cell and its continuation. With E1 this means G2 holds in the result
  without the decoder having to repair anything.
- **E7.** E1 for history assumes what SSP guarantees: `g` is a later
  version of `from`, so `g.History` extends `from.History` (its `Next`
  is at least `from`'s, and the lines both windows number are the same).
  The diff carries exactly the lines of `g`'s window numbered from
  `from.History.Next` on, each as HROW when a base row of `from` equals
  it and ends the same way, and as HLINE and its cells otherwise.

The reference algorithm below is recommended, not normative. Tests check
E1–E6, not the exact bytes.

1. **Size.** If it differs, emit SIZE.
2. **Row moves.**
   - Hash each base row (fitted to `C`) and each target row.
   - If target row `y` already equals base row `y`, it needs nothing.
   - Otherwise, find shifts: for each offset `d`, count the non-blank
     target rows `y` with `base[y + d] == target[y]`.
   - If the best `d > 0` covers rows `0 .. R−d−1` and saves bytes, emit
     SCROLL `d`.
   - Otherwise, emit ROWS for each maximal run that matches at a constant
     offset and is worth more than its 3–4 bytes. Add an identity ROWS
     for every unchanged non-blank row that a move would otherwise blank.
   - Use row moves only if they save bytes overall.
3. **Cells.**
   - For each row, compare the row as it now starts (§5.6) with the
     target, and collect the changed cells into spans that obey E6.
   - Merge two spans when restating the gap costs no more than the SKIP
     (or COL) and stream bytes it would save. For a gap of ASCII cells in
     the same style, that is a gap of up to 2 cells.
   - Within a span:
     - position with the cheapest of nothing, SKIP, COL, NEXT or POS;
     - use ERASE 0 for blanks to the end of the row, and ERASE `n` for
       runs of 3 or more blanks;
     - use REPEAT for runs of 4 or more of the same character in the
       same style;
     - use PEN with only the fields that change. Use `0x20` (reset) when
       that is shorter;
     - emit LINK the first time a link is used in this diff;
     - emit `0x01` / `0x02` only when `w` must change.
   - When everything from a point to the end of the screen is blank in
     one style, use ERASED. COPY is optional for slice 1's encoder: the
     decoder supports it from the start, so the encoder can begin using
     it (for inserted and deleted characters in shells and editors)
     without a format change.
4. **Cursor.**
   - If the target cursor is where the last TEXT op leaves the write
     position, use TEXT+HERE.
   - Otherwise, if it is where the write position stands, use HERE.
   - Otherwise use CURSOR.
5. **State.** Emit CURSTYLE, TITLE, MODES, ECHO, BELL, CLIP, REBUILT,
   CONSUMED, CONTAINER, CWD, ROOT, FARREMOTE, HOME, HOST, STATUS and
   FARROOT for each field that differs from `from`. From version 0, a target with a
   `Host` has ROOT even when it is 0 (§5.8). Emit WRAP when the rows'
   wraps differ from those the decoder has after step 2 (moved with
   their rows), or when a line that step 6 sends with HLINE is
   soft-wrapped.
6. **History.** If `g.History` differs from `from.History`, emit HIST
   with `max(from.History.Next, first)`, where `first` is the number of
   `g`'s oldest held line, then each line from there: HROW for a line
   equal to a base row that ends the same way, else HLINE and the line
   written as a row is in step 3, from blank.

Snapshotting and diffing read every cell. tuios has no damage tracking
[measured S2: about 50 ns per cell]. That is about 0.1 ms at 80 × 24, and
about 25 ms at the 1000 × 500 clamp, which is more than SSP's 8 ms
collection window [D11]. This is acceptable for slice 1: it only happens
while output arrives, and a large window sends large frames anyway.
Per-row hashes cached on the Grid (invalidated on write) make step 2 and
the "unchanged row" test cheap. Damage tracking upstream is S2's
contribution item 2.

### 5.11 Examples (exact bytes)

All examples are at 80 × 24 unless a size is given. Bytes are in hex.

1. **Echo of `l`.** The cursor is at (5, 0) and moves to (6, 0).

   `80 6C`: TEXT+HERE with a 1-byte stream, `l`. 2 bytes; the terminal
   got 1.

2. **Backspace.** The cursor goes from (6, 0) to (5, 0), and cell 5
   becomes blank.

   `45 05` (COL 5), `51` (HERE), `48 01` (ERASE 1). 5 bytes; the terminal
   got `08 20 08`, 3 bytes.

3. **A line of output scrolls the screen, then a bold green `$ ` prompt.**
   The base cursor is on row 23 and moves to (2, 23).

   | bytes | op |
   |---|---|
   | `43 01` | SCROLL 1. Row 23 starts blank |
   | `45 00` | COL 0; `y` is already 23 |
   | `4C 09 01 02 01` | PEN: fg `Palette(2)`, attrs `Bold` |
   | `00 24` | TEXT `$` |
   | `50 02 17` | CURSOR (2, 23) |

   14 bytes; the terminal got `0D 0A 1B 5B 31 3B 33 32 6D 24 1B 5B 30 6D
   20`, 15 bytes.

4. **`clear`.** The base cursor is anywhere.

   `44 00 00` (POS 0 0), `51` (HERE), `49` (ERASED). 5 bytes; the terminal
   got `ESC[H ESC[2J`, 7 bytes.

5. **The first frame from version 0**, at 80 × 24: a `$ ` prompt, the
   cursor visible at (2, 0).

   | bytes | op |
   |---|---|
   | `41 50 18` | SIZE 80 24 |
   | `00 24` | TEXT `$` |
   | `50 02 00` | CURSOR (2, 0) |
   | `E0 01 80` | CURSTYLE visible, shape 0 |

   11 bytes. This is emu's diff. The one that proto sends to a client
   also has ROOT, here `E7 01 00`, and HOST (example 15, §5.8).

6. **`漢字` at the write position.**

   `06 02 E6 BC A2 E5 AD 97`: TEXT with a 7-byte stream: set `w = 2`, then
   U+6F22 and U+5B57. That writes 4 cells. The terminal got the same 6
   UTF-8 bytes.

7. **`é` as `e` plus U+0301** (one cluster, width 1).

   `03 05 65 CC 81`: TEXT with a 4-byte stream: a 3-byte cluster (`0x05` =
   0x02 + 3).

8. **A link on `docs`.**

   | bytes | op |
   |---|---|
   | `4D 13` + `https://example.com` | LINK, 19 bytes |
   | `4C 10 01` | PEN link 1 |
   | `03 64 6F 63 73` | TEXT `docs` |
   | `4C 10 00` | PEN link 0 |

9. **flong's mark, then a directory.**

   | bytes | op |
   |---|---|
   | `E5 0F 03` `box` `05` `flong` `04` `1000` | CONTAINER `box`, `flong`, uid 1000: a 15-byte body of three strings |
   | `E6 0E 0D` `file://h/home` | CWD: a 14-byte body, a 13-byte string |

   Clearing the mark is `E5 03 00 00 00`, 5 bytes.

10. **Root, then not.** `E7 01 01` sets `Root`; `E7 01 00` clears it.
    `E7 01 02` is an error: a boolean is closed. `E7 00` is an error:
    the body has no room for the field. `E7 02 01 00` sets `Root`, and
    skips the 1-byte tail after the field.

11. **An op from a later release.** `F0 03 61 62 63` is skipped whole by
    this decoder: `0xF0` may be ignored, and its 3-byte body is read
    past, so the diff applies as if it were not there. `D0 03 61 62 63`
    is an error: `0xD0` is critical and unknown.

12. **A field or a value from a later release, in an op this decoder
    knows.**

    | bytes | result |
    |---|---|
    | `E2 03 07 AA BB` | BELL 7. `AA BB` is the tail, a field of a later release, and is skipped |
    | `C0 06 00 00 00 00 00 09` | MODES, all off. `09` is the tail, and is skipped |
    | `C0 05 00 00 00 00 FF` | MODES with `AltScrollOff`: bits 1–7 of `m4` are for a later release, and read as 0 |
    | `C0 04 20 00 00 00` | an error: bit 5 of `m0` is a mode of a later release, and MODES is critical |
    | `E0 01 87` | CURSTYLE visible, shape 0: shape 7 is not known, and reads as the default |

13. **A nested mosey's host, then none.** `E8 0C 0B` `dan-desktop` sets
    `FarRemote` to `dan-desktop`: a 12-byte body. `E8 01 00` clears it.
    A client from before FARREMOTE skips both, as in example 11.
    `EC 01 01` sets `FarRoot`; `EC 01 00` clears it. `EC 01 02` is an
    error: a boolean is closed. A client from before FARROOT skips all
    three [D: Dan, 2026-12-28].

14. **The far home, then not known.** `E9 0A 09` `/home/dan` sets
    `Home` to `/home/dan`: a 10-byte body. `E9 01 00` clears it.
    `E9 04 03` `a/b` is an error: a home is an absolute path. A client
    from before HOME skips all three, as in example 11.

15. **The server's host.** `EA 0A 09` `dan-blade` sets `Host` to
    `dan-blade`: a 10-byte body. `EA 01 00` is an error: a host is never
    empty. `EA 04 03` `a b` is an error too: a space is written `%20`.

16. **A program at work, then done.**

    | bytes | meaning |
    |---|---|
    | `EB 0E` | STATUS, a 14-byte body |
    | `01` | one record |
    | `0C` | the record, 12 bytes |
    | `00` | id `""`: the root record |
    | `02 00 2A` | working, no kind, 42 % |
    | `05` `cargo` | app `cargo` |
    | `00 00` | no title, no message |

    16 bytes; it was 15 before records had a length. Other forms:

    | bytes | result |
    |---|---|
    | `EB 0E 01 0C 00 03 00 FF 05` `cargo` `00 00` | the same record when it is done: no progress |
    | `EB 01 00` | clears `Status` |
    | `EB 0E 01 0C 00 03 01 FF 05` `cargo` `00 00` | the done record with no kind: only a blocked record has a kind, so the kind reads as none (§4.11, "Values from a newer revision") |
    | `EB 0E 01 0C 00 06 00 2A 05` `cargo` `00 00` | no record: state 6 is not known, so the record is dropped; `Status` becomes empty |
    | `EB 10 01 0E 00 02 00 2A 05` `cargo` `00 00 AA 55` | the working record of the first table: `AA 55` is the record's tail, and is skipped |
    | `EB 0E 01 0C 00 00 00 2A 05` `cargo` `00 00` | an error: state 0 is never assigned |

    A client from before STATUS skips all of them, as in example 11.

17. **Mode 1007 reset, then set again** (Dan, 2026-12-27).
    `C0 05 00 00 00 00 01` sets `AltScrollOff`. `C0 04 00 00 00 00`
    clears it: the body ends after `m3`, so `m4` is absent. A client from
    before `m4` skips `01` as a tail, and keeps 1007 set.

### 5.12 Size: what it costs, the bound, the gate

**Cost per change** [derived from §5.4–§5.6; terminal costs are the usual
sequences per ECMA-48 and xterm]:

| change | this format | what a program typically sends |
|---|---|---|
| printable ASCII | 1 B per cell | 1 B |
| non-ASCII single code point | its UTF-8 (2–4 B) | the same |
| a run of wide characters | + 1 B per switch of `w` | 0 |
| a cluster of several code points | + 1 B (+ 2 B over 29 B) | 0 |
| move within a row | COL 2–3 B, SKIP 2–3 B | CHA/CUF 3–6 B |
| move to the next row | NEXT 1 B | CR LF 2 B |
| move anywhere | POS 3–5 B | CUP 4–10 B |
| style change | PEN 3–7 B for one or two fields | SGR 3–19 B |
| erase to end of line / screen | 2 B / 1 B | EL 3 B / ED 3–4 B |
| full-screen scroll | 2 B, once per frame however many lines | LF per line, or SU 3–5 B |
| scroll region / inserted lines | 4–8 B per run of rows | DECSTBM + IL/DL 6–14 B |
| echo of one key | 2 B | 1 B |
| a cell rewritten with the same content | 0 | the full cost |

Text costs the same, moves and styles cost less, and anything a program
repaints without changing costs nothing. So a diff exceeds the raw bytes
only in two cases. One is where the change itself is smaller than an op:
a single keystroke echo is 2 bytes against 1. The other is where the
program used a shift we don't encode: ICH/DCH within a row, until the
encoder uses COPY. Both are small. Every datagram already carries
transport's 30 bytes (`architecture.md` §4) plus SSP's own header, so
the 1-byte echo floor changes wire bytes by a few percent at most.

**`MaxDiff` = 64 MiB** [derived].

- The worst valid diff writes every cell of a 1000 × 500 screen with its
  own pen and its own 64-byte cluster.
- Per cell, the PEN costs 18 bytes: opcode 1, flags 1, three RGB colours
  at 4 each, attrs 2 and link 2. The TEXT costs 68 bytes: opcode 1, `w`
  switch 1, `0x03 n` 2, cluster 64.
- That is 86 B × 500,000 = 43.0 MB. Add up to 1.02 MiB of LINK ops,
  64 KiB of CLIP, under 1 KiB for the other property ops, and up to
  `MaxUnknownProps` × `MaxProperty` ≈ 1.05 MB of unknown ones skipped:
  about 45.3 MB.
- The history (§2.5) adds a full window written the same way, with no
  links: PEN 16 B and TEXT 68 B a cell, 84 B × `HistoryCells` = 16.8 MB,
  plus HIST and at most `HistoryLines` HLINEs of 3 bytes each: about
  16.8 MB, so 62.1 MB in all.
- 64 MiB (67.1 MB) leaves room above that and is the bound SSP uses for
  `MaxRemoteBytes` [D24]. It was 48 MiB before the history.

A legitimate diff at 80 × 24 is at most about 166 KB plus links. Typical
frames are tens to a few thousand bytes.

**Acceptance gate (O11).** Before the encoder lands, `internal/emu` gets a
test, `TestDiffNotBiggerThanRaw` (package `emu_test`, which may import
both `emu` and `screen`). Its corpus is copied into
`internal/emu/testdata/corpus/`. The copies are data, not code, so
production never imports `spikes/`:

- S5's committed captures `flood`, `less`, `shell` and `vim`, which have
  timing.
- S2's committed recordings `fish`, `less`, `unicode`, `vim` and `zsh`,
  which have checkpoints but no timing.

For each stream, it feeds the pty bytes to `emu.New` and takes frames on
D11's server schedule. Output collects for 8 ms after the first byte; then
a frame is taken, and frames are at least 50 ms apart. That is SRTT/2 for
a 100 ms path [D11], the same schedule S5 used. S2's recordings, which
have no timing, take a frame at every checkpoint and every 1 KiB, as S2
did. Each frame is diffed from the previous one. The test then asserts:

- for each S5 capture: Σ uncompressed diff bytes ≤ 1.01 × Σ pty bytes;
- over S2's five recordings together: Σ diff ≤ 1.01 × Σ pty. Each stream is
  logged. `unicode` is a torture file, not a typical program, so it is
  reported but not gated alone.

It also logs each stream's per-frame flate size, with SSP's 32-byte
threshold [measured S5], and records the table in this section when it
first passes.

**Result, when it first passed** [measured here, `go test -run
TestDiffNotBiggerThanRaw -v ./internal/emu`]. S5 captures at 120 × 40 on
the 8 ms / 50 ms schedule; S2 recordings at 80 × 24, a frame per
checkpoint and per KiB. "flate" is each frame compressed on its own with
`compress/flate` at the default level, frames under 32 bytes left as
they are.

| stream | pty bytes | frames | diff bytes | diff / pty | flate bytes | flate / pty |
|---|---|---|---|---|---|---|
| S5 flood | 198,973 | 20 | 613 | 0.003 | 283 | 0.001 |
| S5 less | 71,391 | 51 | 53,497 | 0.75 | 27,337 | 0.38 |
| S5 shell | 4,787 | 355 | 4,212 | 0.88 | 2,287 | 0.48 |
| S5 vim | 48,826 | 133 | 27,032 | 0.55 | 15,111 | 0.31 |
| S2 fish | 2,646 | 7 | 630 | 0.24 | 476 | 0.18 |
| S2 less | 8,908 | 15 | 3,646 | 0.41 | 2,568 | 0.29 |
| S2 unicode (not gated alone) | 1,073 | 3 | 1,107 | 1.03 | 826 | 0.77 |
| S2 vim | 14,865 | 19 | 8,729 | 0.59 | 5,901 | 0.40 |
| S2 zsh | 23,259 | 29 | 6,874 | 0.30 | 4,406 | 0.19 |
| S2 together | 50,751 | | 20,986 | 0.41 | | |

Against S5's encoder on the same captures (2.93, 3.40 and 1.28 for less,
shell and vim, §5.1), the format is 0.75, 0.88 and 0.55: every S5 stream
is under its raw size before compression. `unicode`, the torture file, is
3% over, which is the cost of a cluster prefix per cell on a file made
of nothing else.

**With history** (the scrollback slice, [measured here], the same test):
every line that scrolls off now travels a second time, as history.
Where the client already held it as a base row it costs an HROW of 2
bytes; where it scrolled off between two frames without ever being sent
it costs its text.

| stream | diff bytes | diff / pty | flate / pty |
|---|---|---|---|
| S5 flood | 15,627 | 0.08 | 0.02 |
| S5 less / vim | 53,497 / 27,032 | 0.75 / 0.55 | 0.38 / 0.31 (alternate screen: no history) |
| S5 shell | 4,774 | 1.00 | 0.54 |
| S2 fish / zsh | 855 / 25,165 | 0.32 / 1.08 | 0.23 / 0.44 |
| S2 unicode (not gated alone) | 1,238 | 1.15 | 0.89 |
| S2 together | 39,633 | 0.78 | |

The gate still passes, with S5's shell at its edge: a shell's output is
what scrolls, and its history is that output sent once more. zsh is over
1 alone because S2's frames, one per KiB, let lines scroll off unseen,
which then go as text.

**With property ops** (the versioning slice, `versioning.md`, [measured
here], the same test): each property op costs one length byte more,
but TITLE, CLIP, CONTAINER and CWD, whose last string's length is now
the body's. In a shell that is MODES, as bracketed paste goes on and off
around every line read, and CURSTYLE.

| stream | diff bytes | diff / pty | flate / pty |
|---|---|---|---|
| S5 flood | 15,632 | 0.08 | 0.02 |
| S5 less / vim | 53,500 / 27,045 | 0.75 / 0.55 | 0.38 / 0.31 |
| S5 shell | 4,787 | **1.00** (4,787 pty bytes) | 0.54 |
| S2 fish / zsh | 858 / 25,173 | 0.32 / 1.08 | 0.23 / 0.44 |
| S2 unicode (not gated alone) | 1,239 | 1.15 | 0.89 |
| S2 together | 39,665 | 0.78 | |

The gate passes, S5's shell by nothing to spare: its diff is exactly its
raw size, 13 bytes more than before. On the wire the echo frames of
typing carry ECHO, one byte more each, inside a datagram the server
pads to at least 64 bytes of sealed plaintext anyway (`ssp.md` §9.2).

**With a tail on each property op** (`versioning.md` §8, Dan,
2026-12-06). An op whose fields were already self-delimiting costs
nothing more. TITLE, CLIP, CONTAINER, CWD, FARREMOTE, HOME and HOST
cost one or two bytes more, for the length of the string that was the
rest of the body, and each STATUS record one or two, for its length.
The gate's streams carry 13, 3, 13 and 5 property ops (shell, less,
vim, flood), and none of them is one of those [measured here, from the
grids of the gate's own frames]. So the gate's numbers do not change:
S5's shell stays at 4,787 diff bytes for 4,787 pty bytes. A first form
of the rule, with a critical length in every op, made it 4,800, over
the gate by 13 bytes, and Dan chose this form instead.

**With WRAP** (§5.6, [measured here], the same test): emu says how each
row ends. A wrap moves with its row and goes into the history with
HROW, so a wrapped line costs one WRAP when it wraps, and nothing as it
scrolls. In S5's shell that is one WRAP of 4 bytes.

| stream | diff bytes | diff / pty | flate / pty |
|---|---|---|---|
| S5 flood | 15,632 | 0.08 | 0.02 |
| S5 less / vim | 53,500 / 27,045 | 0.75 / 0.55 | 0.38 / 0.31 |
| S5 shell | 4,791 | **1.0008** (4,787 pty bytes) | 0.55 |
| S2 fish / zsh | 873 / 25,252 | 0.33 / 1.09 | 0.24 / 0.44 |
| S2 unicode (not gated alone) | 1,252 | 1.17 | 0.90 |
| S2 together | 39,790 | 0.78 | |

S5's shell is now 4 bytes over its raw size. Raw output carries no
row ends, so this is the cost of a new fact, not a less good format.
The gate now allows 1% over raw [D: Dan, 2026-12-29]. The 1% is
about 48 bytes on S5's shell, so a real growth of the format still
fails it. A bitmap of two bits a row cost 43 bytes, and was dropped
for the list.

**If the gate fails, the implementer stops and reports the numbers to the
screen owner. The format is then amended here before the code lands.** The
gate is set on *uncompressed* bytes on purpose: the format must beat raw
output on its own, so the result holds whatever padding SSP adds (O12,
`ssp.md` §9.2).

### 5.13 Compression (D24, O12)

SSP compresses each instruction with stdlib flate before fragmenting it
[D24]. That is `ssp.md`'s, including the decompression bound, which is
`MaxDiff` here. The diff format is independent of it. On the screen side:

- **No preset dictionary built from the screen.** S5 measured the
  acknowledged screen as a dictionary to be the best compressor (0.247)
  and the leakiest. It puts the whole screen in the compressor's window,
  so a secret anywhere on screen influences the length of a frame that
  doesn't contain it [measured S5 §8]. This spec gives SSP no screen
  dictionary interface, and O12 should not add one.
- **No padding inside the diff.** Padding is SSP's (O12, `ssp.md` §9.2),
  applied to the whole sealed datagram, where it is one rule for all
  objects.
- **The length side channel.** Diff lengths reveal how many cells change,
  which can echo the length of what's typed. Echo-off keeps password
  keystrokes out of the screen [D12], and chaff [D11, O10] covers timing.
  `docs/threat-model.md` carries this.

## 6. The server's emulator (`internal/emu`, D23)

### 6.1 Configuration of `emu.New`

The shipped emulator is `tuios.dev/vt`, pure Go, pinned [D23]. `New`
creates it at the clamped size and sets it up as follows. Each item is
[measured S2] unless marked otherwise.

- **Mode 2027 on.** Grapheme clustering, so clusters and widths are the
  server's.
- **Kitty file uploads refused** (`SetKittyFilesElsewhere(true)`).
  Graphics queries are answered "unsupported" (§4.5).
- **Kitty keyboard protocol always on** (since 2026-12-01,
  `docs/plans/gui-and-platforms.md` G17). The emulator answers the
  program's query, and `Modes.KittyKeyboard` carries the program's flags
  to every client. Each client sends the codes that the program asked
  for as well as it can. The terminal client sets the flags in a local
  terminal with kitty support, or translates the legacy bytes of one
  without it (§8.5).
- **Colour queries** (OSC 4/10/11/12) are answered from `Options.Colors`
  (`SetReportColors`; OSC 12 from `SetThemeColors`'s cursor). `SetColors` (the `emu.Recolorer` interface)
  changes them after `New`, when another client attaches (G7,
  `server.md` §3.6). If the colours change while the program has mode
  2031 set, tuios tells it with `CSI ? 997 ; 1 n` or `CSI ? 997 ; 2 n`.
  So DECRQM reports mode 2031 as tuios keeps it, set or reset: the
  emulator offers it [D: Dan, 2026-12-13].
- **The scrollback line cap** is `min(10000, Options.ScrollbackCells /
  cols)`, set at `New` and again on every `Resize` [D23].
- **DECCOLM never changes the size.** `Snapshot` always produces the size
  of the last `Resize`. If the emulator's own size differs, the snapshot
  is fitted to it (§2.4). proto does not take this on trust: a mirror of
  any other size is a violation (§7.3).

### 6.2 `Snapshot(g)`

`Snapshot(g)` makes `g` the current screen, with the allow-list applied
(§4) and the invariants (§2.2) true:

- **Cells.**
  - Each cluster goes through `SanitizeCluster`.
  - `" "` becomes `""`.
  - Widths come from the emulator. A wide character the emulator puts in
    the last column becomes a blank (G2).
  - Continuation cells get `""` and the lead's style (G3).
  - Links go through `SanitizeLink` and then the G5 budget, in reading
    order (§4.3).
  - Colours map onto `screen.Color`, and attributes onto `Attrs`. A
    double or curly underline takes precedence over plain, so that only
    one is set (G6).
- **Cursor.** The position is clamped (G7). `Visible` and `Shape` come
  from DECTCEM and DECSCUSR.
- **Title.** `SanitizeTitle` of the emulator's current title.
- **Container and Cwd.** emu's own, kept from the last OSC 666 and OSC 7
  that passed §4.6 and §4.7.
- **Status.** emu's own list of records, kept as §4.11 says.
- **Modes.**
  - DECCKM, DECKPAM, 2004, 1004 and 1049 map directly.
  - 1007: tuios does not keep it, so emu keeps it (`watchAltScroll`).
    It is set at the start and after RIS, as in GNOME Console and kitty
    [D: Claude]. DECRST 1007 gives `AltScrollOff`, and DECSET 1007 clears
    it. DECRQM 1007 answers set (1) or reset (2), as the mode was at the
    query.
  - Mouse: 1003 gives `MouseAll`, else 1002 gives `MouseDrag`, else 1000
    gives `MouseClicks`. 9 (X10 press-only) is treated as `MouseClicks`.
  - Encoding: 1006 gives `MouseSGR`. 1005 and 1015 have no
    representation and give `MouseX10` (§11 item 10).
- **Clipboard and bell.** `Clipboard` and `Bell` are emu's own counters
  (§4.4). proto renumbers them (§7.3).
- **Left zero.** `EchoOff`, `EchoAck`, `EchoApplied`, `Rebuilt`,
  `InputConsumed`, `Root` and `Home` are always zero in emu's grid.
  They are proto's.
- **History.** emu's own window (§2.5), numbered from 0 in each
  generation. A held snapshot (§6.3) carries the history as it stands,
  not as it stood when the hold began, so `Next` never goes backwards.
- **Wraps.** tuios says, for each row and each history line, whether
  autowrap carried it on (`RowSoftWrapped`, `ScrollbackSoftWrapped`)
  and whether a wide character left its last column as padding
  (`RowPadded`, `ScrollbackPadded`). A row that tuios does not know
  ends hard, as tuios says a reader must take it.

### 6.3 Behaviour

- **Synchronised output (mode 2026).** The end of the mode is a natural
  frame boundary [measured S2], so emu holds the screen while a program
  has the mode open. The hold lives in `Snapshot`, and emu still answers
  every request (`server.md` §3.5: strictly request and response, never
  unasked):
  - **Holding.** From when the program sets 2026 until it resets it, or
    until `SyncHold` (§3) has passed since it set it, whichever is first,
    `Snapshot` gives the screen as it was just before the mode was set
    and reports that it held. Over IPC, emu answers each request in that
    time with an empty diff and the HELD flag on its last `Update`
    fragment (§11 item 12).
  - **Releasing.** The first `Snapshot` after the mode closes, or after
    `SyncHold` has passed, gives the live screen, and the diff in that
    response carries everything that changed. Once `SyncHold` has passed,
    the hold is over for that opening of the mode, even if the program
    never closes it. Only a new set of 2026 starts a new hold.
  - **Who wakes it.** A program that opens 2026, draws, closes it and
    waits for input is released by the output that closed it. A program
    that opens it and never closes it writes nothing more, so nothing
    would ask emu again. So proto owns a timer: when a response comes back
    held, proto arms `SyncHold` (unless it is already armed). When it
    fires with no request outstanding, proto sends `Flush`, a request with
    no payload whose answer is an ordinary `Update` (§11 item 12). The
    in-process emulator does the same through `emu.Holder.Held`, asked
    after each `Snapshot`.
    The timer is proto's clock, so tests drive it under `testing/synctest`
    [D18].
  - **A hostile emu** that reports HELD on every response gains nothing:
    it costs proto one `Flush` per `SyncHold`, and emu could already
    withhold any change by sending an empty diff.
- **Replies** (DA, DSR/CPR, colour reports) go to a bounded queue of
  64 KiB. When it is full, replies are dropped and counted. The reader
  never writes to the pty (§3). proto writes the queue's contents to the
  pty only if they pass `server.ValidReply` (`server.md`).
- **Panic or memory limit.** A panic in emu is never recovered in
  production: the process dies [D23]. When emu hits its `MemoryMax`, the
  kernel kills it. Either way, the spawner starts a new emu at the
  current size and proto tells the client (§7.3).
- **History (§2.5).** tuios keeps its own scrollback ring, which decides
  what scrolled off. emu empties it into its history after every chunk of
  output it parses (4 KiB, the same chunk it drains replies by) and after
  every `Resize`, and then clears the ring:
  - each line is converted as a snapshot converts a row (clusters
    sanitised, `" "` to `""`, wide characters and their continuations,
    colours and attributes), with its link dropped;
  - only the newest lines that fit the window are converted; the rest
    are only counted in `Next`;
  - a chunk that scrolls more lines than tuios' ring holds
    (`min(10000, ScrollbackCells / cols)`, at least 1000 at the clamp)
    loses the count of the excess, which only a program scrolling
    thousands of lines in 4 KiB (SU with a large count) can do; those
    lines were past the window anyway.

  Because the ring is empty whenever tuios resizes, its reflow never
  pulls history back onto a screen that grows, or rewraps lines already
  sent: the history is what scrolled off, at the width it scrolled off
  at. D23's scrollback budget still sizes the ring, and so bounds what
  one chunk can push into it.

## 7. proto and the screen (summary; `server.md` owns the details)

### 7.1 The pipeline

1. pty output goes to emu (`Output`).
2. emu replies with `Update` and `Replies`. An `Update` is a diff in this
   format, from emu's previous update to its new snapshot. The first
   `Update` of each emu generation, the answer to `Init`, is a diff from
   `screen.NewGrid(cols, rows)` at `Init`'s size, as `server.md` §3.3
   says. It is not from version 0, so a SIZE op appears at the IPC
   boundary only in the answer to a `Resize`.
3. proto applies each `Update` with `Grid.Apply` to its mirror of emu's
   grid. This is the same validating decoder the client uses.
4. proto copies the mirror into the Grid it gives SSP, with proto's own
   fields set: `EchoOff` from `pty.EchoOff`, `EchoAck` and `EchoApplied`
   (`prediction.md` §3.1), the renumbered
   counters and `Rebuilt`.
5. SSP diffs that Grid from the client's acknowledged version [paper
   §2.3, D11].

### 7.2 Counters belong to proto

`Bell`, `Clipboard.Seq` and `Rebuilt.Seq` must never go backwards on the
client, or a new emu that starts again from 0 would silence them. So
proto keeps its own counters, and compares emu's only within one emu
generation:

- **The baseline.** Each generation starts from the mirror's fresh grid,
  `NewGrid(cols, rows)`, so emu's `Bell` and `Clipboard` start at
  `0` and `{0, nil}`. Proto compares each `Update`'s result with the
  mirror before it, in the same generation. A rebuild replaces the
  mirror and its baseline. It never counts as a change: the client's
  `Bell` and `Clipboard` stay exactly as they were, so a rebuild neither
  rings the bell nor clears the user's clipboard.
- **Bell.** When the mirror's `Bell` goes up by `d`, proto adds `d` to its
  own count.
- **Clipboard.** When the mirror's `Clipboard.Seq` goes up, by any
  amount, proto increments its own `Seq` by one and takes the data.
- **Going backwards.** Within a generation, emu's counters only rise. A
  `Bell` or `Clipboard.Seq` lower than the mirror's before the `Update`,
  or `Clipboard.Data` changed without a higher `Seq`, is a violation
  (§7.3), and proto takes nothing from that `Update`. A real emulator's
  counters never fall, so only a broken or hostile emu trips this.

- **History.** proto numbers the session's history itself. When an
  `Update` raises the mirror's `History.Next` by `d`, proto's own `Next`
  rises by `d`, and the mirror's lines numbered from its old `Next` on
  are appended to proto's window (with a gap, if emu's window lost
  some, exactly as HIST's `seq` does). A rebuild starts the mirror's
  numbering again from 0 and is never a change, so the client's numbers
  carry on across it. emu's history can't go backwards: HIST refuses a
  `seq` below the base's `Next`. A `d` that would wrap proto's `Next`
  past 2^64 − 1 is a violation.

### 7.3 Rebuilds and a hostile emu

proto treats emu as hostile.

- **When emu's grid oversteps.** proto kills emu and asks the spawner to
  rebuild it (`KillEmu{violation}`) if an `Update`:
  - fails `Apply`;
  - leaves the mirror with a non-zero `EchoOff`, `EchoAck`, `Rebuilt`,
    `InputConsumed`, `Root`, `Home` or `Host`. Those fields are proto's
    alone, and
    `Root` above all: a hostile emu must not be able to say the far
    keyboard is root or, by fighting proto, that it is not (§4.8);
  - leaves the mirror at a size other than the last one proto sent, in
    `Init` or `Resize`. emu's sizes are proto's to choose: a program
    can't resize (DECCOLM and XTWINOPS are ignored, §4.5), so a
    compromised emu must not either. Without this check it could turn an
    80 × 24 session into 1000 × 500 frames, about 270 times the data
    towards the client;
  - contains a SIZE op in any answer other than one to `Resize`. SIZE
    can only be the first op (§5.4), so this is a look at the diff's
    first byte. In the answer to a `Resize` a SIZE is allowed, and the
    size check above makes it match;
  - moves `Bell` or `Clipboard` backwards (§7.2).

  Every one of these is checked on the scratch result before proto's
  mirror, counters or Grid change, so a refused `Update` changes nothing.
  `server.md` §3.5's violation list must name the same cases (§11 item
  13).
- **Starting again.** After any rebuild, proto's mirror is replaced by
  `screen.NewGrid(cols, rows)` at the size sent in the new emu's `Init`,
  and the new emu's first `Update` is diffed from that grid (§7.1). Proto
  applies it to that fresh grid, not to the old mirror. The Grid proto
  gives SSP is not reset: SSP diffs the new screen from what the client
  holds, as for any other change.
- **Telling the client.** proto increments `Rebuilt.Seq`, with reason 1
  (memory), 2 (panic, exit or a refused update) or 3 (other).
- **Getting the screen back.** The new emulator is blank, so proto should
  make the shell's foreground program repaint. The cheapest reliable way
  is a SIGWINCH from a size change and back (`server.md`). Until it
  repaints, the client sees a blank screen with the cursor where the new
  emu puts it.

## 8. The client's renderer (`internal/render`)

### 8.1 Its job

`Renderer.Render(g)` makes the user's terminal show `g`, writing only what
differs from what it drew last, and prints `g`'s new history lines into the
terminal's own scrollback (§8.7). It keeps its own copy of the last Grid it
drew. It is the only code in the client that writes to the terminal while
a session runs. Each `Render` builds the frame in a buffer and writes it
with a single `Write`, so a frame isn't interleaved with anything else.

The client draws on the local terminal's **primary** screen, so that what
it prints above the screen lands in the terminal's history (§2.5). It
switches to the alternate screen only while the remote program is on its
own (§8.5).

### 8.2 The output alphabet

`render` writes only the sequences in this table, with `n`, `r`, `c` and
`x` formatted as decimal by `strconv`. `ESC` is 0x1B, `CSI` is `ESC [`,
`OSC` is `ESC ]`, and `ST` is `ESC \` [ECMA-48, xterm].

| purpose | sequence |
|---|---|
| move | `CSI r ; c H` (1-based) |
| style | `CSI 0 ; … m`, with parameters from §8.3 |
| erase | `CSI K` (EL 0), `CSI n X` (ECH), used only as §8.3 allows; `CSI J` (ED 0) only in `Leave` |
| history | `LF` (0x0A), only with the cursor on the local terminal's last row, to scroll lines into its history (§8.7) |
| cursor | `CSI ? 25 h` / `l`, `CSI n SP q` (DECSCUSR, n 0–6) |
| frame | `CSI ? 2026 h` / `l`, only if `Capabilities.SyncUpdates` |
| screen | `CSI ? 1049 h` / `l`, `CSI ? 7 h` / `l` (DECAWM) |
| title | `OSC 2 ; <title> ST`, `CSI 22 ; 2 t` / `CSI 23 ; 2 t` (push / pop) |
| link | `OSC 8 ; ; <uri> ST`, and `OSC 8 ; ; ST` to end it |
| clipboard | `OSC 52 ; c ; <base64> ST` |
| container mark | `OSC 666 ; vte.container. ST` (clear), then `OSC 666 ; <items> ST`, each item `vte.container.name=`, `vte.container.runtime=` or `vte.container.uid=` and its escaped value, joined by `;` (§8.4) |
| mosey's marks | `OSC 666 ; vte.ext.mosey.remote=<host> ST`, `OSC 666 ; vte.ext.mosey.remote ST`, `OSC 666 ; vte.ext.mosey.root=1 ST`, `OSC 666 ; vte.ext.mosey.root ST`, and `OSC 666 ; vte.ext.mosey. ST` (clear both) (§8.8) |
| directory | `OSC 7 ; <uri> ST` |
| program status | `OSC 7501 ; state=<s>[:id=<id>][:kind=<k>][:progress=<n>][:app=<a>][:title=<base64>][:msg=<base64>] ST`, and `OSC 7501 ; state=clear[:id=<id>] ST`, only if `Capabilities.ProgramStatus` (§8.4 item 7a) |
| bell | `BEL` (0x07) |
| modes | `CSI ? 1 h/l`, `ESC =` / `ESC >`, `CSI ? 2004 h/l`, `CSI ? 1004 h/l`, `CSI ? 1007 h/l`, `CSI ? 1000 h/l`, `CSI ? 1002 h/l`, `CSI ? 1003 h/l`, `CSI ? 1006 h/l`, and `CSI = n ; 1 u` (kitty flags, only once a later slice enables them) |
| text | cell `Text` (a blank is one space, 0x20); without `Capabilities.UTF8`, `?` for any non-ASCII text (§8.3) |

There is no CR, BS, HT or any other C0 apart from ESC, BEL and LF, and LF
appears only as §8.7 writes it. Line changes are always CUP. A test checks
this (§10).

### 8.3 Drawing cells

- **Placement.** Every run of cells starts with a CUP. After any cell
  whose text is not a single printable ASCII byte (0x21–0x7E) or a blank,
  the next cell gets a fresh CUP. So a disagreement between the server's
  and the local terminal's width tables shifts nothing past that cell
  [measured S2]. A width-2 cell is written as its text, and its
  continuation is skipped.
- **Non-UTF-8 terminals.** `Capabilities.UTF8` (§11 item 14) says whether
  the local locale's codeset is UTF-8. The client reads it from the
  environment, the first of `LC_ALL`, `LC_CTYPE` and `LANG` that is set
  and non-empty: it is true if the part after the `.` (before any `@`)
  is `UTF-8` or `utf8`, ignoring case. An unset locale or `C`/`POSIX`
  counts as not UTF-8 [derived: the conservative reading, and the one a
  libc would make]. When it is false:
  - every cell whose `Text` contains a byte ≥ 0x80 is written as `?`,
    and a width-2 cell as `?` followed by a space, so the layout is
    unchanged;
  - every non-ASCII rune in a title is written as `?` (§8.4).

  Links are ASCII by §4.3, and clipboard data is base64, so with
  `UTF8` false the renderer writes no byte ≥ 0x80 at all. This matters
  because UTF-8 continuation bytes include 0x80–0x9F. Read by a
  terminal not in UTF-8 mode, `ě` (`C4 9B`) contains 8-bit CSI, and
  `ě` + U+0332 (`C4 9B CC B2`) inside one cluster reads as `CSI L` to a
  parser that strips the eighth bit. The
  per-cell CUP can't help inside a cluster or a title
  (`threat-model.md` §4.7).
- **Autowrap.** `Enter` turns autowrap off (DECAWM reset). Writing the
  last column, including the bottom-right cell, then never scrolls or
  wraps. The one exception is a join (next item).
- **A soft wrap runs on** [D: Dan, 2026-12-29]. The local terminal must
  know that a soft-wrapped row and the next are one line. Then its own
  copy and reflow keep the line whole, as for a local program. So the
  renderer lets the terminal do the wrap:
  - A join is `CUP` to the row's last cell, `CSI ? 7 h`, that cell, the
    next row's first character, and `CSI ? 7 l`. The terminal wraps
    between the two, and records the row as soft-wrapped.
  - The renderer joins row `y` only when all of these are true
    [D: Claude]:
    - The local size is known (`Resize`), and the local width is the
      grid's width.
    - Row `y` is not the last row drawn. A wrap from the last row
      scrolls.
    - The row's wrap is `WrapSoft` and not padded. After padding the
      next character is wide, and a terminal that measures it narrow
      puts it in the last column.
    - The row's last cell is one ASCII byte or a blank. Every terminal
      draws it one cell wide, so the wrap comes exactly after it.
  - Otherwise the row is placed as before, and the terminal has a hard
    end there. The copy from the local terminal then has a line break,
    as before.
  - The renderer keeps which local rows it joined. It joins again when
    the row was not joined, when the last cell or the next row's first
    character changed, or after an EL or ECH on the row: tuios ends the
    row hard on both, VTE on EL [measured: tuios; VTE's source,
    behaviour only]. Other cells change with no join, so a key typed on
    a wrapped line costs no more bytes.
  - A row that the terminal has as joined, and that the grid ends hard
    now, gets an EL from its last character, and that character again.
    EL ends the row hard in VTE, xterm and tuios.
  - A full redraw clears each row with EL, so no row is joined after it.
- **Clipping.** The renderer draws `g` at the top left of the local
  terminal.
  - Cells beyond the local width or height are not drawn.
  - A width-2 cell in the local last column is drawn as a blank.
  - Local cells outside `g` are drawn blank in the default style, once,
    after a size change or `Invalidate`.
  - The renderer needs the local size for this (§11 item 5).
- **Style.**
  - Each style change is written as one `CSI 0 ; … m`, starting from a
    reset, so the local terminal never carries a pen state the renderer
    doesn't know.
  - Attributes map as: `Bold` 1, `Faint` 2, `Italic` 3, any underline 4,
    `Blink` 5, `Reverse` 7, `Invisible` 8, `Strikethrough` 9.
  - **Styled underlines** [D: Dan, 2026-12-13]. With
    `Capabilities.StyledUnderlines`, a double underline is `4:2` and a
    curly one `4:3`. A non-default underline colour follows the colours
    as `58:2::r:g:b` (RGB) or `58:5:n` (palette), the colon forms of ITU
    T.416. Without the capability, every underline is plain 4 and the
    colour is not written.
  - `StyledUnderlines` is on only for a terminal whose own docs or
    source say it takes `4:2`, `4:3` and `58`: `TERM` containing
    `kitty`, `ghostty`, `foot`, `wezterm` or `alacritty`;
    `TERM_PROGRAM` `WezTerm` or `ghostty`; or `VTE_VERSION` 5200 or
    more (VTE 0.52). iTerm2 is left out: its docs give `4:3` but not
    `4:2`.
  - Colours:
    - `Palette(i)` for `i < 16` is 30–37 / 90–97 (fg) and 40–47 / 100–107
      (bg).
    - Other palette entries are `38;5;i` / `48;5;i`, if `Colors256`.
    - `RGB` is `38;2;r;g;b` / `48;2;r;g;b`, if `TrueColor`.
    - Without those capabilities, RGB maps to the nearest of xterm's 256
      colours, 16–255, by squared distance in sRGB. Without `Colors256`,
      any colour maps to the nearest of the 16, using xterm's default
      values for both [derived].
- **Erasing.** EL and ECH are used only for runs of blanks in the
  completely default style (default fg and bg, no attributes, no link).
  That avoids depending on the local terminal's background-colour-erase
  behaviour. Other blanks are written as spaces.
- **Invalidation.** A full redraw clears each local row with `CUP` and
  `CSI K` in the default style, then draws every cell that is not a
  default blank. It never uses ED 2: on the primary screen some terminals
  keep what ED 2 erases in their history [derived: a caution, not
  measured here], which would put a stale copy of the screen there on
  every redraw. EL erases the same cells and is not a scroll.

### 8.4 Everything else, once per frame, in this order

1. Begin a synchronised update, if supported. Hide the cursor.
2. Draw the cells that changed (§8.3).
3. **Links.** Only if `Capabilities.Hyperlinks`:
   - Open `OSC 8 ; ; <uri> ST` before a run whose cells carry a link,
     and close it with `OSC 8 ; ; ST` before anything that isn't linked.
   - Every link in the frame is closed before the frame's cursor
     placement.
   - Without the capability, link text is drawn plain.
4. **Title.** If `Title` changed, write `OSC 2 ; title ST`. The first
   frame after `Enter` writes it even when it is empty (`ESC ] 2 ; ESC
   \`), so a far empty title replaces a stale local one. `Leave` pops
   the title (§8.6), so the renderer forgets the title it wrote, and the
   next `Enter` writes it again [D: Dan, 2026-12-28]. Without
   `Capabilities.UTF8`, each non-ASCII rune of the title is written as
   `?` (§8.3).
5. **Container mark.** The client carries the far side's mark
   faithfully, as `ssh` would: whatever the far side last set is what
   the local terminal shows, and a far-side clear clears it. If
   `Container` differs from the mark it last wrote, write `OSC 666 ;
   vte.container. ST`, which unsets every property, and then, if the
   mark has any field set, `OSC 666 ; <items> ST` with one item per
   non-empty field, in the order name, runtime, uid. Clearing first is
   what removes a property the new mark lacks (a uid), using only the
   two forms flong uses [flong `tty.zig`]. Each value is written:
   - only if it passes its `Valid` test again (a field that fails is
     treated as empty);
   - with `\` written as `\\` and `;` as `\s`, VTE's escapes (§4.6);
     the allow-list leaves no newline or other control to escape;
   - without `Capabilities.UTF8`, with each non-ASCII rune as `?`.

   The client never writes a container mark of its own: one would make
   every mosey tab look like a container. Its own marks are the
   separate `vte.ext.mosey.*` termprops (item 6, §8.8). A fresh
   renderer has written no mark, so on attach or resume the first
   frame writes the grid's current one.
6. **mosey's marks** (§8.8). The remote host is the client's own
   (`SetRemote`) if it has one. Else it is `FarRemote`, if that passes
   `ValidContainerValue`. Root is `Root || FarRoot` (§8.8). If the
   remote host or root differs from what the renderer last wrote, write the changed one: `OSC 666 ;
   vte.ext.mosey.remote=<host> ST` or, for none, `OSC 666 ;
   vte.ext.mosey.remote ST`; `OSC 666 ; vte.ext.mosey.root=1 ST` or
   `OSC 666 ; vte.ext.mosey.root ST`. The host is escaped as a
   container value is (item 5) and written only if it passes
   `ValidContainerValue`.
7. **Directory.** If `Cwd` changed and is not empty, write `OSC 7 ; Cwd
   ST` after checking it again with `ValidCwd`. After a changed remote
   mark (item 6), write it again even when it did not change. An outer
   mosey emulator empties its `Cwd` when the remote mark changes (§4.7). A `Cwd` that becomes
   empty writes nothing: OSC 7 has no form that unsets the directory.
7a. **Program status** (§4.11). Only if `Capabilities.ProgramStatus`,
   which says that the local terminal answered the probe
   (`bootstrap.md` §6.2.1). Without it, write nothing. The renderer
   keeps the records it last wrote. A record that fails
   `ValidStatusRecord` again is treated as absent. Then:
   1. For each record it wrote that `Status` does not have, write a
      clear: `OSC 7501 ; state=clear:id=<id> ST`, or `OSC 7501 ;
      state=clear ST` for the root record. A clear also removes the
      records below the id in the local terminal [7501 Records and
      ids], so each record of `Status` below a cleared id must be
      written again.
   2. The local terminal now holds the records that it had, that are
      not changed and not below a cleared id, in their old order. A
      record written goes last there, as its newest update. Keep the
      longest start of `Status` that the terminal holds in that order,
      and write the rest of `Status` in order:
      `OSC 7501 ; state=<s>[:id=<id>][:kind=<k>][:progress=<p>][:app=<a>][:title=<b64>][:msg=<b64>] ST`.
      The local terminal then holds the records in the order of
      `Status`, oldest update first, and evicts as the server does. A
      server puts a changed record last, so this writes the new and the
      changed records only.
      Each pair is written only when it is set. `title` and `msg` are
      `encoding/base64.StdEncoding` of the text, encoded by the client.
   Every byte is printable ASCII, so it is the same with or without
   `Capabilities.UTF8`. The longest is under 3,300 bytes, inside the
   protocol's 4,096 [7501 Limits]. The first frame writes every record:
   a status is state, not an event such as a bell, so an attach or a
   resume shows the current one.
8. **Clipboard.** If `Capabilities.Clipboard` is set and `Clipboard.Seq`
   is greater than the last one acted on, write `OSC 52 ; c ;
   base64(Data) ST`, using `encoding/base64.StdEncoding`.
   - The first grid a renderer draws only *records* its `Seq`. Attaching
     must not replay an old write into the user's clipboard.
9. **Bell.** If `Bell` went up, write one `BEL`, however many bells were
   missed. The first grid only records the count.
10. **Modes.** Mirror the input modes that changed (§8.5).
11. **Cursor.**
   - CUP to `Cursor`, clipped to the local size.
   - DECSCUSR if `Shape` changed.
   - Show the cursor if `Visible`.
12. End the synchronised update.

**Rebuilt.** If `Rebuilt.Seq` went up, the renderer reports it to its
caller. The client tells the user: "the remote screen was reset (reason)".
In slice 1 that goes to the log, and to stderr when the session ends; a
later slice may draw a banner. The first grid only records it.

**Defence in depth.** Before writing a title, link, cluster, clipboard,
container value or directory,
the renderer checks it again with the `Valid*` functions. It drops
anything that fails, and never writes it. `Apply` already guarantees
this, but a Grid can also be built by client code (prediction's overlay,
`prediction.md` §11.3), not only by `Apply`.

### 8.5 Mirroring input modes

The client sets the user's terminal into the modes the remote program
asked for, and the terminal then produces the bytes the program expects.
The client passes those through unparsed; local input is the user's own,
not remote data (§11 item 6). Kitty keys are the one exception
(`docs/plans/gui-and-platforms.md` G17). The client asks the local
terminal at start if it supports them (`bootstrap.md` §6.2.1):

- **With support,** the renderer sets the program's flags in the local
  terminal, as for the other modes, and the client passes the codes
  through.
- **Without support** (GNOME Console and other VTE terminals),
  `internal/termkeys` decodes the legacy bytes into key events and
  encodes them again with `internal/gui/keys` for the program's flags.
  An Esc at the end of one read is the Esc key; Esc and a key in the
  same read are Alt and that key. Bytes that are not a key it knows
  (mouse reports, focus events, pasted text in bracketed paste) go
  through as they came. The translation cannot add what the legacy bytes
  lose: Shift+Enter is `\r`, and no key sends a release.

With flags 0, both send the bytes as they came. One read of the
terminal can grow in translation. So the client sends at most `MaxRead`
bytes for each part of a read, and flow control asks before each part
(`ssp.md` §10.1). Prediction reads the keys in legacy bytes in both cases
(`prediction.md` §5).

| `Modes` | written when it changes |
|---|---|
| `AppCursorKeys` | `CSI ? 1 h` / `l` |
| `AppKeypad` | `ESC =` / `ESC >` |
| `BracketedPaste` | `CSI ? 2004 h` / `l` |
| `FocusEvents` | `CSI ? 1004 h` / `l` |
| `AltScrollOff` | `CSI ? 1007 l` when the program resets 1007, `CSI ? 1007 h` when it sets it again. Until the program resets it, the client writes nothing, and the terminal keeps its own setting |
| `Mouse` | reset the old mode (`CSI ? 1000/1002/1003 l`), then set the new one (`h`) unless it is `MouseOff` |
| `MouseEncoding` | `CSI ? 1006 h` / `l` |
| `KittyKeyboard` | only to a terminal with kitty support: `CSI = flags u`, in the level that `Enter` pushed (§8.6) |
| `AltScreen` | `CSI ? 1049 h` / `l`, then a full redraw. The local terminal is on its alternate screen exactly while the remote program is on its own, so a full-screen program's screen never mixes into the local history, and the wheel does there what it does for a local full-screen program (scrollback slice; before it, the client was always on its own alternate screen) |

### 8.6 `Enter`, `Leave`, `Invalidate`

- **`Enter`** writes, in order:
  1. `CSI 22 ; 2 t` (push the title);
  2. `CSI ? 7 l`;
  3. `CSI ? 25 l`;
  4. `CSI > 0 u`, if the terminal supports kitty keys: a new level of its
     kitty flags, with none set, for the program's flags (§8.5);
  5. a CUP to the local last row, then one LF per local row: what the
     user's terminal showed scrolls into its history, as `clear` does in
     many terminals, rather than being drawn over.

  It then marks everything as needing a draw.
- **`Leave`** undoes everything it or any `Render` set, then restores the
  rest:
  1. `CSI 0 m`;
  2. the close of any open link;
  3. every mirrored mode back to off: mouse 1000/1002/1003/1006 `l`,
     1004 `l`, 2004 `l`, `ESC >`, `CSI ? 1 l`, and `CSI < u` if `Enter`
     pushed a level of kitty flags. The pop gives the terminal back its
     own flags, whatever they were. `CSI ? 1007 h` comes after 2004 `l`,
     only if the program had 1007 reset. The client cannot read the
     terminal's setting from before, and set is the default of GNOME
     Console and kitty;
  4. `CSI 0 SP q`;
  5. `CSI ? 25 h`;
  6. `CSI ? 7 h`;
  7. `CSI ? 1049 l`, if the remote program had the alternate screen;
  8. the cursor to the start of the remote cursor's row, or of the row
     after it if the cursor was not in column 0 (one LF on the last
     row), then `CSI J`, so the user's shell carries on below the last
     screen, as after `ssh`. After the alternate screen, or with nothing
     drawn, it goes to the last row and one LF;
  9. `CSI 23 ; 2 t` (pop the title);
  10. `OSC 666 ; vte.container. ST`, if a far-side mark is shown, so a
      detach or exit does not leave the local terminal labelled as the
      remote container. The client cannot read what mark the terminal
      had before it, so it restores none: the termprops are unset.
  11. `OSC 666 ; vte.ext.mosey. ST`, if either of mosey's own marks is
      shown (§8.8): the prefix unsets both, so the tab is local again.
  12. `OSC 7501 ; state=clear:id=<id> ST` for each program status
      record it wrote (§8.4 item 7a) that has no ancestor among them, or
      `OSC 7501 ; state=clear ST` if it wrote the root record. A detach
      or an exit does not leave the local terminal with a remote
      program's status [7501 States: no heartbeat, so nothing else
      removes it].

  It writes no OSC 7. There is no form that unsets the directory, and
  the client does not know which directory the local terminal last
  heard; the local shell sends its own OSC 7 when it next draws its
  prompt, which with VTE's shell integration is at once, so the remote
  directory shows only until then. A shell without that integration
  never sent one, and its terminal keeps the remote directory as a
  stale hint.

  It is safe to call twice, and the client calls it on every exit path,
  including a signal.
- **`Invalidate`** forgets what is on the terminal. Call it after a local
  resize or a SIGCONT. The next `Render` redraws everything (§8.3). It
  does not forget which history lines were printed.

### 8.7 History into the local scrollback (§2.5)

The renderer keeps `printed`, the number of the next history line to
print, and whether it has printed any. On each `Render(g)`, unless
`g.Modes.AltScreen` (history waits until the remote program leaves the
alternate screen; an honest server sends none meanwhile):

1. With `first` the number of `g`'s oldest held line:
   - the first time, it prints the whole window: on attach or resume
     the recent history comes first (§2.5);
   - if `first > printed`, it prints a **marker**, a line of its own
     reading `… N lines not shown` (`...` without `Capabilities.UTF8`),
     `N = first − printed`, then the whole window;
   - otherwise the lines numbered from `printed` on;
   - a `Next` below `printed` (no honest server sends one) resets
     `printed` and prints nothing.

   Then `printed = Next`. A reconnect (R3) keeps the renderer, so it
   prints only what it has not, and a marker for what it missed.
2. To print `k` lines with the local terminal `L` rows high, in chunks
   of at most `L`: write each line of the chunk on rows 0, 1, … with a
   CUP, `CSI 0 m`, `CSI K` and its cells (§8.3's rules), close any link and reset the pen, CUP to the local last
   row, and write one LF per line. The terminal scrolls the chunk off its
   top, into its history, in order [ECMA-48 LF; xterm: lines scrolled
   off the top of a full-screen region are saved].
   A line wider than the local terminal (it scrolled off a wider remote
   screen, before a local shrink or on a resume from a smaller device)
   is first wrapped into rows of the local width, as the terminal would
   wrap it, so its tail is not lost: its trailing default blanks are
   dropped, since they are the remote width and not text, and a wide
   character that would straddle the edge starts the next row. Each row
   is one of the `k` lines to print.
   With a known local size, a soft-wrapped history line is first joined
   to the next (a padded line loses its padding), and the joined line is
   then wrapped as above [D: Dan, 2026-12-29]. Each row of one line runs
   on into the next with a join (§8.3), when the row fills the local
   width and ends in one ASCII byte or a blank. A join is made only
   inside a chunk: the last row of a chunk ends hard [D: Claude]. So the
   local scrollback keeps a wrapped line whole, also from a wider remote
   screen.
3. Then the frame is a full redraw (§8.3), since the rows have moved.

Prediction (D12) needs nothing: the overlay is a Grid like any other,
its history is the frame's, and the full redraw draws its underlined
guesses again. A local resize redraws in full as before; the local
terminal's own reflow of its history on a resize is its own, and can
pull a few lines back over the screen (when it grows) or push a few of
the screen's rows into history (when it shrinks), so the lines at the
seam may be lost or doubled. A shrink of `k` rows doubles at most `k`
lines (the terminal pushes its top rows into its scrollback, and the
server's emulator sends the same rows as history), and a grow of `k`
rows loses at most `k` (the terminal pulls them back onto its screen,
and the full redraw paints over them); nothing else is lost or doubled,
and the order holds [measured here, with tuios as the local terminal:
a shrink of 3 doubled 3 lines and a grow of 6 lost 6,
`TestAResizeLosesOrDoublesAtMostTheRowsItMoves`]. The client does not
try to undo the local terminal's reflow.

### 8.8 The tab's marks: remote, root, container

Dan, 2026-11-16, reversing §8.4's earlier "the client never marks the
terminal itself" (commit 1aaa774): GNOME Console colours a tab red for
root, purple for remote and blue for a container, and learned the first
two from the **local** process tree, which for a mosey tab is the
client. So `sudo` inside a session never went red. The client now marks
the local terminal itself, from what it knows or the server measures.
What a far-side program prints is only a claim, as a nested mosey
client's marks are, and a claim can only add a colour, never take
red away [D: Dan, 2026-12-28].

**The termprops.** VTE takes an application's own termprops only under
`vte.ext.` (`VTE_TERMPROP_NAME_PREFIX`), with at least four
dot-separated parts, lower-case, and ignores any termprop the terminal
has not installed with `vte_install_termprop` [measured here: VTE 0.84.1
through its C API installs `vte.ext.mosey.remote` and
`vte.ext.mosey.root`, and refuses `vte.ext.mosey`, `mosey.root` and
`vte.ext.mosey.Root`]. mosey's are:

| termprop | VTE type | set | unset | meaning |
|---|---|---|---|---|
| `vte.ext.mosey.remote` | `VTE_PROPERTY_STRING` | `vte.ext.mosey.remote=<host>` | `vte.ext.mosey.remote` | the session is on another machine; the value is DESTINATION as the user typed it (`dan@blade`, `blade`, `ssh://blade:2222`), the client's own or a nested client's (**When**) |
| `vte.ext.mosey.root` | `VTE_PROPERTY_BOOL` | `vte.ext.mosey.root=1` | `vte.ext.mosey.root` | the process at the far keyboard runs as root: measured (§4.8) or a nested client's claim (**When**) |
| `vte.container.name`, `.runtime`, `.uid` | VTE's own | §8.4 item 5 | `vte.container.` | the far side's container mark, carried as today (§4.6); forgeable by design |

Each is written as `ESC ] 666 ; <item> ESC \`, never BEL-terminated
(VTE refuses that form). `OSC 666 ; vte.ext.mosey. ST` unsets both of
mosey's and leaves the container mark alone. A bare name unsets the
property: VTE then reports it as not set, which a reader takes as
false or no host. The value of `remote` uses VTE's escapes, `\\` and
`\s`, as a container value does. [Measured here, VTE 0.84.1 fed through
`vte_terminal_feed` with both installed: `root=1`, `=true` and `=TRUE`
set true and `=0`, `=false` set false; `=yes` and the BEL form change
nothing; the bare name and the `vte.ext.mosey.` prefix unset; `a\sb\\c`
reads back as `a;b\c`; an unknown `vte.ext.mosey.*` item beside a known
one is skipped and the known one still set.]

**When.**

- **remote** is set on the first frame whenever DESTINATION is not
  `localhost` (the word, in any case: `bootstrap.md` §2.2), so
  `me@localhost` and `127.0.0.1`, which go through ssh, count as remote
  as an `ssh` to them would. It does not change during a session. A
  DESTINATION that fails `ValidContainerValue` (no user can type one
  ssh would take) is written as `?`, so the fact is still told.
- **remote from a nested client.** When the client has no remote mark
  of its own, it writes the grid's `FarRemote` (§4.6). A mosey client
  nested in the session writes its own remote mark to the session's
  emulator. The emulator keeps it as `FarRemote`, and the outer client
  shows it. When the nested client leaves, it writes `vte.ext.mosey.`,
  `FarRemote` becomes empty, and the outer client unsets the mark. The
  tab is local again. A nested client killed before its `Leave` writes
  no clear, so the mark stays until a program sets or clears it. The
  client's own mark always wins: a remote session does not change its
  host for a nested one.
- **root** follows the grid's `Root || FarRoot`, written when it
  changes. `FarRoot` is the root mark of a mosey client nested in the
  session (§4.6). It is a claim, so it can only add red. When the claim
  goes, a measured `Root` keeps the mark set [D: Dan, 2026-12-28].
- Both are written by `Render` (§8.4 item 6) and unset by `Leave` (§8.6
  item 11). A fresh renderer has written neither, so a resume writes
  them again.

**Facts, not one state; the priority is Console's.** The client emits
each fact separately, and the terminal applies the priority. The tab
shows **one** state for whatever has the keyboard now:

| root | container mark | remote | tab |
|---|---|---|---|
| set | any | any | **root** (red) |
| unset | set | any | **container** (blue) |
| unset | unset | set | **remote** (purple) |
| unset | unset | unset | local |

Why the terminal and not the client: Console already ORs facts of its
own from the local process tree (a local `sudo mosey`, a local
`toolbox enter`), so it needs this order over the union whatever the
client sends, and only it can apply it; a second copy in the client
could not see the local facts and could disagree. Facts also keep the
container's name in the header while the tab is red, and the host for
the header if Console wants it.

Upstream Console 50 does not apply this order: it adds a CSS class per
status bit and its stylesheet's later rules win, playbox over remote
over root, so the patch that reads these termprops must also make root
win. For that patch:

1. `vte_install_termprop ("vte.ext.mosey.remote", VTE_PROPERTY_STRING,
   VTE_PROPERTY_FLAG_NONE)` and `vte_install_termprop
   ("vte.ext.mosey.root", VTE_PROPERTY_BOOL, VTE_PROPERTY_FLAG_NONE)`,
   once, before any terminal is made.
2. On `termprop-changed` for either: `vte.ext.mosey.root` read with
   `vte_terminal_get_termprop_bool` and true feeds `KGX_PRIVILEGED`; a
   non-empty `vte.ext.mosey.remote` feeds `KGX_REMOTE`; both alongside
   the process tree, as the container patch feeds `KGX_PLAYBOX` from
   `vte.container.name`.
3. The window takes one class, in the table's order: root, else
   playbox, else remote.
4. `mosey` comes off the process-name list of remote programs: the
   termprop says it, and says nothing for `mosey localhost`.

**Why a printed mark cannot hide root.** Root reaches the terminal only
as `vte.ext.mosey.root`. The client writes it from `Root || FarRoot`.
Only the spawner's measurement sets `Root` (§4.8). emu consumes every
`vte.ext.*` item a program prints, except `vte.ext.mosey.remote` and
`vte.ext.mosey.root` (§4.6). A printed root mark sets or clears only
`FarRoot`. proto refuses an emu grid with `Root` set (§7.3). So a
printed root mark can only add red, and nothing printed clears the red
that `Root` sets. A printed container mark adds only `vte.container.*`,
and a printed remote mark adds only `vte.ext.mosey.remote`. Both are
below root in the table. So a hostile far side can make a tab red, blue
or purple, which is accepted, and it can never take away a measured red
[D: Dan, 2026-12-28].

**Nested hops.** In a remote session, the tab already says remote. The
client asserts it for the whole session. If the far foreground program
is itself `ssh` or `mosey`, the keyboard is on yet another machine, and
the tab still says remote. A container mark above it hides the colour,
not the fact, which the terminal still holds.

In a local session, a nested mosey client marks the tab remote through
`FarRemote` (**When**). In any session, a nested client's root mark goes
through as the claim `FarRoot`. So a root shell two hops away shows as
root [D: Dan, 2026-12-28].

Out of scope (Dan, 2026-11-27): plain `ssh` inside a local session. ssh
writes no mark, so the tab stays local.

## 9. What the client must never do

1. **Never parse a remote escape sequence.** No package on the client's
   path imports a VT parser:
   - `internal/client`, `render`, `screen`, `terminal`, `userinput`,
     `ssp`, `transport`, `handshake` and `bootstrap` must not depend,
     directly or indirectly, on `tuios.dev/vt`, `internal/emu`, or
     `github.com/charmbracelet/x/ansi` or anything else that parses
     escape sequences;
   - a test enforces this with `go list -deps` (§10).

   mosey is one binary, so it does contain tuios, but only the server's
   emu role calls it.
2. **Never write a remote byte to the terminal except the six kinds in
   §1,** and each only after its allow-list check. Clipboard data only
   ever goes out base64-encoded, and container values only re-escaped by
   the client. **Never write a byte ≥ 0x80 to a terminal whose locale
   codeset is not UTF-8**: non-ASCII cell text, title and container runes
   become `?` (§8.3).
3. **Never let the remote side resize, query or reconfigure the user's
   terminal**, beyond the input modes of §8.5. It never forwards DA, DSR,
   OSC 10/11, DECRQM, XTGETTCAP or any other query. The server's emulator
   answers those.
4. **Never read the local clipboard for the server**, and never pass an
   OSC 52 read.
5. **Never use the local terminal's idea of width to place cells.** It
   places them with explicit moves, as §8.3 says. History lines too: each
   is drawn by §8.3's rules before it is scrolled away (§8.7).
6. **Never apply part of a diff.** A diff is all or nothing, and an error
   leaves the Grid as it was.
7. **Never trust a size, index or length from the wire** before it is
   checked against its bound as a `uint64`, and never add or multiply a
   wire value in a bound check: compare it alone with a constant or a
   difference of known-good state (§5.2, §5.6).

## 10. Tests and fuzzing

Every package has tests. Fuzz targets run for at least a few minutes
locally before they land, with the durations and exec counts in the
commit message, and for 10 s each in CI (`mise run fuzz-smoke`)
[architecture §6].

**`internal/screen`**

- **`FuzzApply`.** Arbitrary bytes, applied to grids held in the corpus: a
  real 80 × 24 frame, version 0, and a 1000 × 500 frame. After every call:
  - on error, the grid is `Equal` to a clone taken before;
  - on success, `Grid.Valid()` holds;
  - nothing panics;
  - the heap stays under a bound, as S2's target checked;
  - must-ignore (`versioning.md` §7): an unknown property op that may be
    ignored, inserted at any op boundary where a property op is allowed,
    gives the same result as the diff without it, error or grid; an
    unknown critical one there makes the diff an error with the grid
    unchanged;
  - fields from a later release (`versioning.md` §7 item 4): for every
    known property op in an accepted diff, a tail of any bytes added to
    its body gives the same grid; an unknown value of an open set
    (§5.4) gives the same grid as the value "unknown" reads as.

  Seeds: every example in §5.11, S2's hostile probes, and each case in
  the list below.
- **`FuzzRoundTrip`.** Two grids built from fuzz bytes by a generator that
  only makes valid grids, including wide characters, clusters, links,
  every mode and counter, and different sizes. Check E1, E2 and E3 for
  `b.Diff(a)` applied to `a`, and that the same diff with an unknown
  property op inserted after its SIZE (or at its start) and before its
  HIST (or at its end) still gives `b` when the op may be ignored, and
  is refused with `a` unchanged when it is critical. The same holds
  for a tail added to each property op of the diff: it still gives `b`.
- **`FuzzSanitize`.** For every `Sanitize*` (container values, uids and
  directories among them): the output is `Valid*`,
  `Sanitize*` is idempotent, and `Valid*(s)` is the same as
  `Sanitize*(s) == s`.
- **Unit tests**, one per rule in §5.6 and per invariant in §2.2. Among
  them:
  - SIZE outside 1..max, and SIZE that isn't first;
  - ROWS after a cell op, overlapping destinations, and a source past
    the base;
  - a width-2 cell in the last column;
  - COPY cutting a wide character;
  - REPEAT before any TEXT;
  - a link index past the table;
  - a non-minimal varint;
  - duplicate state ops (CURSOR then TEXT+HERE);
  - the cells-written budget exceeded through ERASE 0;
  - a stream ending inside a code point;
  - C1, bidi and over-long titles, and the review's probes
    `"a\u009d0;evil\u009cb"`, `"a\u009b2Jb"` and `"a\x7fb"` [measured S2];
  - `javascript:`, `file:`, `HTTP:` (accepted) and links of 2048 and 2049
    bytes;
  - clipboards of 64 KiB and 64 KiB + 1;
  - every strict prefix of every §5.11 example. Each must either fail or
    give a valid grid, and never panic;
  - **overflow probes**, each refused without a panic and quickly: ROWS,
    SKIP, ERASE, REPEAT and COPY with `n` = 2^64 − 1, 2^64 − `x` (and
    2^64 − `dst`, − `src`, − `sx` for the ops that have them) and 2^63,
    with `x`, `dst`, `src` and `sx` both 0 and non-zero, and REPEAT with
    a width-2 last character and `n` = 2^63. These are also seeds for
    `FuzzApply`: a fuzzer is unlikely to find values within a few units
    of 2^64 on its own;
  - the budget enforced before the op: a diff whose ERASED, ERASE or
    REPEAT would pass the budget is refused before it writes.

- **History.** Unit tests for HIST, HLINE and HROW: a `seq` below the
  base's `Next`, past `2^64 − 1 − HistoryLines`, or twice; a line op
  before any HLINE or after HROW; a screen op after HIST; PEN with a link
  in phase 3; HLINE of 0 or `MaxCols + 1` columns; one line more than
  `HistoryLines`, one cell more than `HistoryCells`; HROW past the base;
  HROW of a row with a link. A gap keeps none of the base's lines. A run
  of diffs from a hostile server never leaves the client holding more
  than the window. `FuzzApply`'s bases include a grid with a history,
  and its seeds every history op; `FuzzRoundTrip`'s generator makes
  histories that the next version extends, scrolls into (HROW), and
  overtakes with a gap.

- **Container and directory.** CONTAINER and CWD with each `Valid` test
  failing (a C1 in a name, a uid with a leading zero or over 2^32 − 1, a
  `file:` URI with `%1B`, an `http:` one), over their bounds, or twice,
  are refused; `FuzzApply` has seeds of both, and `FuzzRoundTrip`'s
  generator sets both.
- **Root.** ROOT with a byte other than 0 or 1, with too few bytes, or
  twice, is refused and changes nothing; ROOT with a tail sets `Root`; `FuzzApply` has seeds of it, and `FuzzRoundTrip`'s
  generator sets `Root`.
- **Far remote.** FARREMOTE that fails `ValidContainerValue`, is over
  `MaxContainerValue`, or comes twice, is refused and changes nothing.
  `FuzzApply` has seeds of it, and `FuzzRoundTrip`'s generator sets
  `FarRemote`.
- **Far root.** FARROOT with a byte other than 0 or 1, with too few
  bytes, or twice, is refused and changes nothing. It sets `FarRoot`
  and never `Root`. The same op under an unknown opcode is skipped
  [D: Dan, 2026-12-28].
- **Wrap.** WRAP with a row past the screen, more rows than the
  screen, a truncated list, a varint that is not minimal, a history
  line that HLINE did not write, history lines with no HIST, after
  HIST, or twice, is refused and changes nothing. A scroll moves the
  wraps with no WRAP, and a wrapped line that scrolls off goes as
  HROW. The same op under an unknown opcode is skipped. `FuzzApply` has
  seeds of it, `FuzzRoundTrip`'s generator sets `Wraps` and history
  wraps, and the must-ignore check puts a tail after each field.
- **Home.** HOME that fails `ValidHome` (relative, a C1, a bidi
  control, not UTF-8), is over `MaxCwd`, or comes twice, is refused and
  changes nothing. `FuzzApply` has seeds of it, `FuzzRoundTrip`'s
  generator sets `Home`, and the same op under an unknown opcode is
  skipped and changes nothing.
- **Host.** HOST that fails `ValidHost` (empty, a space, a byte outside
  printable ASCII, a short `%` escape), is over `MaxHost`, or comes
  twice, is refused and changes nothing. A client's first diff without
  ROOT or HOST is refused (§5.8). `FuzzApply` has a `FromServer` base
  and checks that an accepted first diff that changes the grid sets
  `Host`. `FuzzSanitize`
  checks that `HostFact` gives a valid host that reads back to the
  name.

- **Program status.** STATUS with a state of 0, a bad id or app, a C1
  or a bidi control in a text, an over-long text, two records with the
  same id, more than `MaxStatusRecords` records, a body over
  `MaxStatus`, or STATUS twice, is refused and changes nothing. This is
  true also when the record's state is one this build does not know.
  Values that a newer revision could send are reduced, not refused
  (§4.11): a state of 6 or 255 drops its record; a kind of 4, a kind on a record that
  is not blocked, a progress of 101 and a progress on a done record
  read as none; a tail on a record, or after the last record, is
  skipped. A record length past the body is refused. **`FuzzStatus`**
  wraps any bytes as a STATUS body and applies them to grids with and
  without records: a refused body leaves the grid `Equal` to before, and
  an accepted one leaves it valid, no larger than the body, and encodes
  back to the same grid; a tail added to any accepted record changes
  nothing. `FuzzRoundTrip`'s generator sets `Status`.

**`internal/emu`**

- **Program status through the emulator.** A report sets a record; a
  report with the same id replaces it and moves it last; a clear removes
  the subtree; a clear with no id and RIS remove all; a prompt mark
  removes working, blocked and idle and keeps done and error; a bidi
  control in a title is dropped; the 65th record, or a record that takes
  the body past `MaxStatus`, evicts the oldest. A forged or oversized
  report changes nothing.
- **`FuzzTermprops`.** Any OSC 666 body: the marks it leaves are valid,
  and a value that changed is one the body's own items explain; a body
  with a bad carried value changes nothing. It covers the container
  mark, `FarRemote` and `FarRoot`.
- **Container and directory through the emulator**: OSC 666 set, clear
  by prefix and by name, escapes round-tripping through the client's
  writer, and every refusal; OSC 7 accepted, percent-encoded, and
  refused. A program printing `vte.ext.mosey.root=1` sets only the
  claim `FarRoot`: `Root` stays false (§8.8). A value that is not a VTE
  bool changes nothing, and `vte.ext.mosey.` clears the claim. A
  program printing `vte.ext.mosey.remote=<host>` sets `FarRemote`, and
  `vte.ext.mosey.` or the bare name clears it. A bad value changes
  nothing.
- **Remote mark and directory.** A change of `FarRemote` empties `Cwd`.
  The same mark again, or a container mark alone, keeps it
  [D: Dan, 2026-12-28].

**`internal/render`**

- **mosey's marks** (§8.8): a remote host is written on the first frame
  and not again; none for localhost; `Root` written when it rises and
  unset when it falls; `Leave` unsets both with the prefix only if one
  was shown; a printed container mark never touches either. In a
  local session, the grid's `FarRemote` is written when it appears and
  unset when it goes; the client's own host wins over it; it never
  touches root; and an invalid one is never written. A nested client's
  `FarRoot` writes the root mark; when it goes, a measured `Root` keeps
  the mark.
- **Title** (§8.4 item 4): the first frame writes the title even when
  it is empty.
- **Directory after the remote mark** (§8.4 item 7): after a changed
  remote mark, `Cwd` is written again.
- **Program status** (§8.4 item 7a): nothing is written without the
  capability; with it, the first frame writes every record, a change
  writes only that record, a removed record is cleared and the records
  below it written again, and `Leave` clears what was written.

- **`FuzzEmuRoundTrip`.** Program bytes and resizes up to the clamp go
  into `emu.New`. A snapshot is taken and diffed after each half, and the
  diffs are applied to a client grid. Every snapshot must satisfy
  `Valid()`, the client must end up `Equal`, and the heap must stay
  bounded. This is S2's `FuzzRoundTrip` and `FuzzTuiosClamp`, rebuilt on
  the production types.
- **`TestDiffNotBiggerThanRaw`**: the gate in §5.12.
- **The libghostty oracle** [D23], `TestOracleAgreesWithLibghostty`: the
  corpus recordings fed to tuios and to libghostty-vt read directly, the
  screens compared cell by cell (text and width), with at most 2% allowed
  to differ (S2 measured 98.1% agreement on recorded programs). libghostty
  needs cgo and mosey builds with `CGO_ENABLED=0` [D1], so the test is
  behind the `ghostty` build tag and runs locally, not in CI. When it
  first ran, 0 of 171,480 cells differed.
- **The S2 hostile battery's cases** at 80 × 24 and at the clamp, as
  regression tests. Each must finish, stay bounded, and give a valid
  snapshot.
- **Allow-list tests through the emulator**: OSC 2 with C1 or bidi, OSC 8
  with `file:`, an OSC 52 write over the cap (dropped whole), an OSC 52
  read (never in the Grid), DECCOLM (no size change), and a wide
  character written at the margin.
- **History**: lines scrolled off the primary screen are its history, in
  order, numbered, with their styles and without links; the alternate
  screen and a region below the top make none; a held snapshot's
  history does not go backwards; a flood keeps the window and counts the
  rest; a shrinking resize's pushed rows are history.

**`internal/render`**

- **The alphabet.** Random valid grids, including hostile-but-valid
  clusters, titles and links, are rendered over random previous grids
  with every capability combination. A *test-only* recognizer then checks
  that every byte of the output belongs to §8.2's table. It reads our own
  output, never remote data.
- **Round trip through a real emulator.** `render_test` (an external test
  package) feeds the renderer's output into `tuios.dev/vt` at the same
  size and checks the result matches the Grid: cells, styles within the
  capabilities' downgrade, the cursor and the modes. This is allowed in a
  test; production `render` must not import tuios (§9).
- **Behaviour**: clipping when the local size is smaller or larger, no
  clipboard write or bell on the first grid, a single BEL for several
  bells, and `Leave` restoring every mode it set.
- **History** (§8.7), through a reference terminal with a scrollback
  (tuios, in the test): the window is printed on the first frame, each
  line exactly once after that, in order, above the screen; a gap prints
  one marker with the right count; nothing is printed while the remote
  program has the alternate screen, which is mirrored; a reconnect's
  fresh window prints only what is new.
- **Non-UTF-8 locale.** With `Capabilities.UTF8` false, random valid
  grids (with non-ASCII clusters, wide characters and non-ASCII titles)
  render to output with no byte ≥ 0x80, and the cursor and every ASCII
  cell land where they would with `UTF8` true. A table test checks the
  locale parsing (`en_US.UTF-8`, `C.utf8`, `de_DE@euro`, `C`, `POSIX`,
  unset, and `LC_ALL` overriding `LANG`).

**`internal/server` (proto's side of §7, with a fake emu)**

- A `KillEmu` and rebuild leaves the client-facing Grid's `Bell` and
  `Clipboard` unchanged: no bell, no clipboard write.
- The rebuilt emu's first `Update`, a diff from `NewGrid(cols, rows)`
  with no SIZE, applies to the fresh mirror.
- An `Update` that leaves the mirror at another size, has SIZE in an
  answer to `Output`, or lowers `Bell` or `Clipboard.Seq`, is a
  violation and changes nothing.
- Under `testing/synctest`: a program that sets 2026, draws and then
  writes nothing gets its screen to the client `SyncHold` after it set
  the mode, through proto's `Flush`; one that closes 2026 gets it on the
  closing output, with no `Flush`.

**The import rule.** A test in `internal/client` runs `go list -deps` on
the client-path packages of §9, item 1, and fails if a forbidden package
appears.

## 11. Interface changes this spec needs

These are listed for the owners to agree. `internal/` is not edited from
here (`architecture.md`: an exported signature that another owner calls is
agreed first).

1. **`Grid.Rebuilt`** (`struct{ Seq uint64; Reason uint8 }`) and opcode
   `0x58`. D23 says "tell the client" when emu is rebuilt, and the Grid has
   no field for it. Owners: screen and server-proc.
2. **`screen.ErrInvalidDiff`**: the sentinel wrapped by every `Apply`
   error (§5.9).
3. **New constants in `allow.go`**: `MaxDiff` (48 MiB, for
   `ssp.Config.MaxRemoteBytes` and the IPC `Update`), `MaxLinks` (4096)
   and `MaxLinkBytes` (1 MiB). `SyncHold` (200 ms) belongs in `emu`, and
   the 64 KiB reply queue in `server`.
4. **`Grid.Valid() error`**, which checks §2.2. Snapshot and the tests
   need it.
5. **The renderer needs the local terminal size**: for example,
   `Renderer.Resize(cols, rows int)`, which also invalidates, or a size
   argument to `New`. `Render(g)` alone can't clip (§8.3).
6. **Key handling.** `architecture.md` §3.2 says the client "encodes keys
   for the screen's current `Modes`". With §8.5's mirroring, that encoding
   is a pass-through of the local terminal's bytes, and `render` writes
   the mode changes. The bootstrap-client owner should confirm. The one
   exception is kitty keys in a terminal without kitty support: the
   client translates them (§8.5, G17).
7. **`NewGrid(0, 0)` is SSP version 0** (§2.3). `NewGrid`'s doc comment
   should say so, and that the zero values, with the cursor not visible,
   are the starting point.
8. **The client's keyboard capability.** Closed on 2026-12-01: no
   `ClientLine` field. The protocol is always on, and each client adapts
   (§6.1, `docs/plans/gui-and-platforms.md` G17).
9. **What SSP does when `Apply` fails** on the client. This spec
   recommends ending the session (§5.9). `ssp.md` decides how the error
   reaches `client.Session`, since an instruction that never applies would
   otherwise be resent forever.
10. **Mouse encodings 1005 and 1015** have no `MouseEncoding` value, so
    they are sent as X10 (§6.2). Adding them changes `Modes` and the MODES
    byte's range. That is cheap now and a format change later.
11. **Styled underlines and the underline colour** are drawn where
    `Capabilities.StyledUnderlines` is set (§8.3). Dotted and dashed
    underlines are kept as single in the Grid, so they are drawn as 4.
12. **Synchronised output over IPC** (§6.3). Owners: screen and
    server-proc. In `server.md` §3.3 and §3.5:
    - `Update`'s flags gain bit 1, HELD, meaningful only on the last
      fragment: emu's snapshot for this answer was held under mode 2026.
    - A new request, `0x13 Flush` (proto → emu), type only, length 1. emu
      answers it like `Output`, with a run of `Update` fragments (and no
      `Replies`, since no program bytes were parsed). It counts as a
      request for T4 and for "one outstanding at a time".
    - In `internal/emu`, an emulator that holds reports it through a
      separate interface, `emu.Holder` (`Held() bool`, whether the last
      `Snapshot` held), so the in-process emulator and proto's IPC
      client give `server.Session` the same signal. *Settled in the code:*
      a second interface rather than a result of `Snapshot`, so the
      `Emulator` signature the server-proc owner already builds against is
      unchanged, and a fake that never holds is still an `Emulator`.
13. **proto's violation list** in `server.md` §3.5 gains the cases of
    §7.3: a mirror at a size other than the last `Init` or `Resize`, a
    SIZE op in an answer other than one to `Resize`, and `Bell` or
    `Clipboard` going backwards within a generation. §3.6's counter
    handling follows §7.2 (a rebuild resets the baseline and is never a
    change). Owner: server-proc.
14. **`render.Capabilities.UTF8`** (§8.3), set by the client from the
    locale. Owners: screen and bootstrap-client.
15. **`Grid.InputConsumed`** (`uint64`) and opcode `0x59` CONSUMED, which
    `ssp.md` §10.1 and §10.2 require for input flow control. Taken from
    the "more state" range, so `0x5A`–`0x5F` stay reserved. emu leaves it
    zero and proto sets it, like `EchoAck` (§6.2, §7.3). Owners: screen,
    ssp and server-proc.
16. **`Grid.History`** (`screen.History{Next, Lines}`), `HistoryLines`,
    `HistoryCells`, opcodes `0x60`–`0x62` (§2.5, §5.6), and `MaxDiff`
    raised to 64 MiB (§5.12). emu fills it (§6.3), proto renumbers it
    (§7.2), `render` prints it (§8.7). Owners: screen and server-proc
    (scrollback slice).
17. **`Grid.Container`** (`screen.Container{Name, Runtime, UID}`) and
    **`Grid.Cwd`**, opcodes `0x5A` CONTAINER and `0x5B` CWD (§4.6, §4.7,
    §5.6), taken from the "more state" range, so `0x5C`–`0x5F` stay
    reserved. No protocol number change: there are no users yet, and a
    number change is Dan's to approve. emu fills
    them from tuios' `PrivateOSC` and `WorkingDirectory` callbacks, and
    `render` writes them (§8.4). Owners: screen and handshake (container
    slice).
18. **`Grid.Root`** and ROOT (§4.8, §5.6; `0xE7` since item 19) as it
    stands (Dan, 2026-11-16); the
    spawner's `pty.ForegroundRoot` and IPC `Root` (`server.md` §2.9,
    §3.3); `render.Renderer.SetRemote` for the client's remote mark
    (§8.8). Owners: screen, server and render (marks slice).
19. **Property ops** (Dan, 2026-11-17, `versioning.md`): the state ops
    CURSTYLE to ROOT become length-prefixed property ops, `0xC0`–`0xDF`
    critical (MODES, ECHO, CONSUMED) and `0xE0`–`0xFF` ignorable (the
    rest), so a later op is added without a protocol number and an older
    client skips what it does not know; `0x52`–`0x5F` become reserved
    core. Protocol 1, as if designed so. Owners: screen and all users of
    the diff (versioning slice).
20. **`Grid.FarRemote`** and FARREMOTE (`0xE8`, §4.6, §5.6; Dan,
    2026-11-27). The op may be ignored, so it needs no protocol number
    and no feature. emu fills it from `vte.ext.mosey.remote`, and
    `render` shows it when the client has no remote mark of its own
    (§8.8). Owners: screen, emu and render (nested-marks slice).
21. **`Grid.Home`** and HOME (`0xE9`, §4.9, §5.6; Dan, option A,
    2026-12-01). The op may be ignored, so it needs no protocol number
    and no feature. The spawner's `pty.ForegroundHome` and IPC `Home`
    (`server.md` §2.10, §3.3) fill it; moseygui's title bar uses it.
    Owners: screen, server and gui/titlebar (title-bar slice).
22. **`Grid.Host`** and HOST (`0xEA`, §4.10, §5.6; Dan, 2026-12-02),
    and the rule that ROOT and HOST are mandatory in a client's first
    screen (§5.8). No protocol number changes: there are no users yet
    (versioning.md §3). proto measures the host; moseygui's title bar
    and new window use it. Owners: screen, server, client and gui.

23. **`Grid.Status`** and STATUS (`0xEB`, §4.11, §5.6; Dan,
    2026-12-05). The op may be ignored, so it needs no protocol number
    and no feature. emu fills it from tuios' `ProgramStatus` callback;
    `render` writes it to a terminal that answered the probe
    (`Capabilities.ProgramStatus`, `terminal.StatusProber`). moseygui
    does not show it yet. Owners: screen, emu, render, terminal and
    client (program-status slice).

24. **A tail on each property op** (`versioning.md` §8, Dan,
    2026-12-06): every property op's body, and every STATUS record, is
    its fields, then a tail that is skipped (§5.4, §5.6). A field that
    took the rest of the body is now a string, and each STATUS record
    has a length. An unknown value of an open set in an optional field
    reads as "unknown". No op has a critical length. Protocol 1, as if
    designed so. The encoder and decoder of the property ops change,
    and so do `FuzzApply`, `FuzzRoundTrip` and `FuzzStatus`. Owners:
    screen and all users of the diff.
25. **`Modes.AltScrollOff`** and MODES's optional `m4` (§5.6, §6.2,
    §8.5; Dan, 2026-12-27): mode 1007, xterm's alternateScroll. A
    program that resets it stops the wheel's cursor keys on the
    alternate screen. It is optional, in the tail of a critical op, so
    the protocol number stays. Owners: screen, emu, render and moseygui.
26. **`Grid.FarRoot`** and FARROOT (`0xEC`, §4.6, §4.8, §5.6, §8.8;
    [D: Dan, 2026-12-28]): a nested client's root mark is carried as a
    claim, so it can only add red. The measured `Root` still wins when
    it is present. The op may be ignored, so the protocol number stays:
    a client from before it shows a nested root shell as remote. emu
    fills it from `vte.ext.mosey.root`; `render` writes the root mark
    from `Root || FarRoot`; moseygui shows red from either. Owners:
    screen, emu, render and moseygui.
27. **`Grid.Wraps`, `History.Wraps`** and WRAP (`0xED`, §2.1, §5.6;
    [D: Dan, 2026-12-28]): how each row and history line ends, for the
    screen reader's text (`accessibility.md` §4.1). The op may be
    ignored, so the protocol number stays. proto carries the history's
    wraps with its lines when it renumbers them (§7.2). moseygui's
    scrollback keeps each line's wrap. moseygui's copy uses it, and
    `render` joins soft-wrapped rows and history lines (§8.3, §8.7)
    [D: Dan, 2026-12-29]. Owners: screen, emu, server, render and
    moseygui.

## Review notes

Answers to the review of this spec. Each issue was fixed; none was
rebutted outright, and the one optional suggestion not taken says why.

1. **Bound checks overflow in `uint64`** (§5.6 ROWS, SKIP, ERASE,
   REPEAT, COPY; raised twice). Fixed. §5.2 now forbids adding or
   multiplying a wire value in a check. Each op in §5.6 checks a wire
   value alone, first against a constant or size (`dst < R`,
   `sx < C₀`), then against a difference of state already known to be
   in order (`n ≤ R − dst`, `n ≤ C − x`, `n ≤ (C − x) / W`). §5.3 states
   the invariant `x ≤ C` that makes `C − x` safe. §9 item 7 says the same.
   §10 adds unit tests and `FuzzApply` seeds at 2^64 − 1, 2^64 − `x` and
   2^63 for all five ops.
2. **The cells-written budget was optional** (raised with item 1).
   Fixed. It is now checked before each write op, as `k ≤ budget −
   written` (§5.3, §5.5, §5.6), and §5.8 says it is not an end-of-diff
   check. ERASED's extent is computed from decoder state only.
3. **Non-ASCII to a non-UTF-8 terminal** (§8). Fixed, following
   `threat-model.md` §4.7: `Capabilities.UTF8`, read from the locale,
   and when false every non-ASCII cell becomes `?` (a width-2 cell `? `)
   and every non-ASCII title rune `?` (§1, §8.2, §8.3, §8.4, §9 item 2,
   §11 item 14). The render test checks for no byte ≥ 0x80. Refusing to
   start was rejected: it would lock out a user on a Latin-1 terminal,
   and substitution is what the threat model already promises.
4. **proto didn't check the mirror's size** (§7.3). Fixed: a mirror at
   any size other than the last `Init`/`Resize` is a violation, and a
   SIZE op is allowed only in the answer to a `Resize`. The optional
   client-side check (refuse a SIZE larger than the client recently
   asked for) was not adopted. Against a hostile server (T5) it bounds
   nothing: `MaxDiff` (48 MiB) already caps every diff whatever its size,
   since PEN ops write no cells, and a 1000 × 500 grid is within the
   clamp the client must hold anyway. Against a compromised emu (T6) the
   proto check is enough, because the client only ever sees proto's own
   re-encoded diffs. And a client check would race with resizes in
   flight, refusing legitimate frames.
5. **The base of a new emu's first `Update`** (§7.1, §7.3 against
   `server.md` §3.3, §3.6). Fixed to `server.md`'s choice:
   `NewGrid(cols, rows)` at `Init`'s size, stated in §7.1 and §7.3. SIZE
   now appears at the IPC boundary only after `Resize`. Version 0
   remains SSP's starting point between proto and the client, which is
   unaffected. §10 adds a test that the rebuilt mirror applies.
6. **A rebuild cleared the clipboard and rang the bell** (§7.2). Fixed:
   counters are compared only within a generation, a rebuild resets the
   baseline and is never a change, and a counter that falls within a
   generation is a violation. A Seq increase of any size is one new
   clipboard write. §10 adds a test that a rebuild leaves the client's
   `Bell` and `Clipboard` alone.
7. **Mode 2026 against the request/response IPC** (§6.3). Fixed as the
   review proposed: emu always answers, with an empty diff and a HELD
   flag while holding. Proto owns the `SyncHold` timer and sends a new
   `Flush` request when it fires, so a program that opens 2026 and goes
   quiet is shown after at most `SyncHold`. A new message was preferred
   to a zero-length `Output` (which `server.md` forbids, and which would
   blur "program bytes" with "poll") and to a same-size `Resize` (which
   might make the emulator do resize work). The interface changes are
   §11 item 12.
