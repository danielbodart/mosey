# UI discussion: notes for a conversation

<!-- Simplified Technical English (ASD-STE100). -->

> **Nothing in this document is decided.** It is a conversation piece. It
> collects what exists, what Dan said so far, the options, and the open
> questions, so that a new session can start the UI discussion with the
> full context. Do not build anything from it. A decision goes into
> PLAN.md or into `docs/plans/gui-and-platforms.md`, not here.

Written 2026-12-06, at the end of a session about herdr, tuios and
program status.

## 1. Why this discussion

Dan: "I think we've got a bigger discussion that we need to talk about,
which is UIs in general." The session looked at two agent runtimes with
strong UIs, herdr and tuios. Dan likes much of their UI. The question is
what mosey's UI should be: in moseygui, in a terminal, and for plugins.

**The herdr work is a plan only.** Dan, 2026-12-06: "all of this work
around the herdr stuff is all just coming up with a plan, it's not
guaranteed that we're actually gonna do this."

## 2. What exists now (on trunk)

- **moseygui** is a Gio window with its own title bar
  (`docs/plans/gui-and-platforms.md` §3.1):
  - Top line: the terminal's title.
  - Second line: the hop chain and the folder ("host · ~/path").
  - The bar colour shows what has the keyboard now: root, then
    container, then remote, then local (`screen.md` §8.8).
- **Program status (OSC 7501)** goes through mosey end to end:
  - The server's emulator keeps the records (`screen.md` §4.11).
  - The client writes them to a local terminal that answers the probe.
  - `mosey -list` shows the status and the title.
  - moseygui shows a status mark in the title bar.
- **The status marks in moseygui:** a spinner for working, a ring that
  fills for progress, a red `!` for blocked, a red `×` for error, a dot
  for done, and nothing for idle. Done and error go after the window has
  had the focus.
- **In progress when this was written:** the app name and the title join
  on one line, as herdr does ("claude · title"), and the app name stays
  while the program has a status record, also when idle.
- **Trust rules that any design must keep:**
  - The marks that matter for safety are native and measured, never
    printed by the far side: the hop chain, root, container and the host
    colour (`terminal-indicator-design`, D9, commit e3c90ec).
  - Far-side text shows only through allow-lists and caps.
  - Prediction and the thin client are not negotiable (train use).

## 3. What Dan said so far

| Topic | What Dan said |
|---|---|
| Desktop notifications | No. Removed completely (f46ae8e). "Do not add them again." |
| Status prefix on the OS window title | No. Removed (b798c40). |
| A tray indicator, as galley has (StatusNotifierItem) | Dan's idea. **Parked** for this discussion. |
| Progress mark | If we adopt herdr's style: herdr's ring, filled by the percentage. If not: keep the current marks. |
| App name and title | Join them on one line, as herdr does. |
| Looking at herdr first | Dan noted that the first status design did not look at herdr's UI first. Check prior art before copying a feature. |

## 4. Prior art

### 4.1 herdr 2 (herdr-app): JS mods

- Almost all of herdr-app's UI is JavaScript "mods" in QuickJS: tabs,
  spaces, the agents list, peek, menus, toasts. Layouts are JSON files.
- A mod gets the `herdr` API (spaces, panes, agents, terminals, run) and
  the `gpui-kit` element tree with a Tailwind-like style chain.
- Mods are code with no sandbox. They run on the client.
- Spike S9 ran two shipped mods without changes in goja, drawn on Gio
  (`docs/spikes/s9-herdr-mods/FINDINGS.md`):
  - about 1,500 lines of Go for the layer the two mods need;
  - an estimate of about 17,000 lines for all mods;
  - goja adds 9.6 MB to the binary.

**How herdr draws status** (herdr-app `defaults/mods`, `src/settings.rs`):

| State | herdr |
|---|---|
| Colours | From the terminal palette: working yellow, blocked red, done blue, idle dim |
| working | A ring spinner: a faint circle and a quarter arc, one turn in 900 ms |
| blocked | A tinted pill, "Needs you", or a small square with `!` |
| done | A small blue dot |
| idle | A small hollow ring, in the agents list only |
| error | Shown as blocked |
| progress | Not shown |
| Elsewhere | A status bar ("N agents · M need you") and a dock badge |

**How herdr shows titles:**

- herdr removes an agent's own status glyph from the start of a title
  ("✳ ", "⠋ - ").
- It uses the title only when the title says something: not the program
  name, not a path, not `user@host`.
- It shows the title in tabs, in the agents list ("space · title"), and
  in pane headers.

### 4.2 tuios: TML, a declarative markup

- `tuios.dev/tml` is a markup for terminal surfaces. It uses a strict
  subset of XML, or JSON. It has a fixed catalog of about 60 components:
  layout, text, tables, charts, forms, cards, tabs, toasts, progress and
  status.
- A document holds state, bindings and a small expression language with
  a step budget. **No code in a document runs.**
- A click or a key goes back to the owner process as an event. The owner
  answers with a JSON Patch to the state. **The owner can be on another
  host.**
- `tuios.dev/loom` draws TML into terminal cells. guios, the tuios GUI,
  draws the same documents. **One document works in a terminal and in a
  GUI.**
- Plugins are separate processes in any language. They have grants
  (`ui`, `read`, `write`), but no sandbox.
- tml and loom are about 18,800 lines of Go, MIT, and tml uses only the
  standard library.

### 4.3 tuios in general

- tuios already answers herdr 1's socket API (77 of 102 methods) and runs
  herdr 1 plugins without changes.
- It has an Inbox for approvals and questions from all sessions and
  hosts.
- It has a tmux shim that gives Claude Code agent teams real panes.
- It has agent detection from the process and the screen, as a
  standalone module (`tuios.dev/harness`).

## 5. The options for discussion

These are options, not proposals.

| Option | What it means | For | Against |
|---|---|---|---|
| **A. herdr-style JS mods** | moseygui hosts herdr-app's mods (S9's direction) | herdr's community and UI; powerful | code runs on the client; a large layer (about 17k lines); the binary grows; only for the GUI |
| **B. TML-style markup** | plugins send declarative documents; mosey draws them | data, not code; works across hosts; one document for terminal and GUI; fits D9 | cannot draw custom chrome; another vendor's catalog, or our own |
| **C. Native chrome + markup panels** | mosey draws its own chrome (bar, tabs, marks), and plugins add panels in a markup | trusted marks stay native; small; safe | less flexible than herdr's mods |
| **D. Native only** | no UI extension | simplest | no plugin ecosystem |

## 6. Open questions

1. Which option, or which mix?
2. Is the target herdr 1 (socket API and CLI plugins, the large
   ecosystem today), herdr 2 (hc and mods, where herdr's effort now
   goes), tuios's own formats, or none?
3. Many panes: one mosey session for each pane, or several screens in
   one session? The protocol review recommends one session for each pane
   first, then a measurement (`docs/plans/protocol-robustness.md`, a
   draft that is not on trunk).
4. A tray indicator: one icon for all moseygui windows, the most urgent
   state, the number of blocked sessions, and a menu of sessions. How do
   windows find each other, if each window is its own process?
5. herdr's title cleaning: do we need it? Dan did not see Claude Code put
   a glyph in its title after status worked.
6. An Inbox, as tuios has: where would it show (terminal, GUI, tray)?
7. A terminal UI as well as moseygui: does mosey in a plain terminal get
   any chrome?

## 7. Where to read more

- `docs/spikes/s9-herdr-mods/FINDINGS.md`: herdr's mods on Gio.
- `docs/plans/gui-and-platforms.md`: moseygui's design and its locked
  decisions.
- `docs/spec/screen.md` §4.11 and §8.8: program status, and the indicator
  priority.
- `~/Projects/herdrdev/herdr-app/defaults/` (mods, layouts,
  `AGENTS.md`): herdr's UI.
- `~/Projects/tuios/tml/README.md`, `~/Projects/tuios/docs/PLUGINS.md`:
  tuios's markup and plugins.
