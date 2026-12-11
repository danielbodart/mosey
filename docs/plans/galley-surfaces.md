# galley surfaces: stage two

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Written on 2026-12-11, from Dan's review of `docs/spec/ui.md` (G20).
This plan is for later. Do not start it before stage one is done.

## 1. Why a stage two

Dan, 2026-12-11: first, prove that the UI work functions. Then galley
becomes a client of it. So mosey ships stage one of G20 with no change
to galley. This file keeps what we learned about galley's surfaces, so
that it is not lost.

- **Stage one** (`docs/spec/ui.md`): the container, the `ui` sub-state,
  the socket, the renderer and origins. Its surfaces are a hosts list
  and a sessions list (`ui.md` §7.1).
- **Stage two** (this file): galley shows its questions as surfaces in
  moseygui.

## 2. The approval surface

galley shows each question as an **approval** surface:

- a title;
- a text;
- a list of details;
- the buttons Approve and Deny.

Its group is `approvals` (G20 (8), `ui.md` §11). Each question is a
surface on its own socket connection, so an answer can reach only its
own question (G19 as amended 2026-12-09). galley's rules are ported
unchanged: focus, selection, withdrawal, the answers (once, for a time,
always) and presence through `quoin-presence` (G19).

## 3. Why provenance matters most here

An approval gives power. So the person must know who asks. The frame
shows only facts that mosey measured: the hop chain, the root and
container marks and the trust colour (G20 (1), `ui.md` §13). A program
cannot fake its place in the chain. Its own name shows only as a label
after the chain (G20 (4), `ui.md` §8).

Two rules of stage one protect an approval:

- **No click on a moving target** (`ui.md` §11). An owner cannot move
  another owner's button, such as Approve, under the pointer.
- **No keys without the focus** (`ui.md` §12). A surface cannot catch
  keys that the person typed for the terminal.

## 4. What it needs

- **The catalog v1 components:** `Column`, `Row`, `Text`, `Button` and
  `List` (`ui.md` §7). Stage one has them all. If the approval needs
  another component, it is a catalog change for Dan.
- **Elevated actions go through galley** (G20 (9)). mosey adds no
  approval of its own. An owner that needs approval for what an action
  does asks galley itself.
- **`SecretField`** comes with the galley inbox (G19), and its value is
  never in the data model (G20 (5), `ui.md` §5.6). Its rules are
  written when that surface is specified.
- **The connection limits.** Each galley question is a connection of
  its own. `MaxUIConns` = 32 (`ui.md` §5.1) is a bound open to
  discussion. If galley needs more, stop and tell Dan.

## 5. History: G21 and the approval

G21 item 5 first made the consent of a hand-up a galley question. On
2026-12-10 Dan replaced it (`jump.md` §16): mosey asks no question of
its own, and the agent, such as quoin-signer, decides with its own
rules. So the approval surface has no mosey producer. galley is its
only producer.

## 6. How it runs

- It runs later, with one agent that has access to both repositories,
  mosey and galley, at the same time.
- The plan can stay in this repository.
- galley's changes are galley's commits. quoin needs no change (G19).
