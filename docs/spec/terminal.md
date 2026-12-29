# The moseygui terminal window

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **gui** slice. Packages:

- `internal/gui/titlebar`, `internal/gui/statusmark`,
  `internal/gui/desktop` and `internal/gui/theme`: the title bar, the
  program status mark, the desktop settings, the bar colours and the
  zoom.
- `internal/gui/scrollback`, `internal/gui/selection`,
  `internal/gui/paste` and `internal/gui/menu`: the history, the
  search, the selection, the paste filter and the right-click menu.
- `internal/gui/mouse` and `internal/gui/keys`: the mouse reports and
  the key codes.
- `internal/gui/links`, `internal/gui/newwindow`, `internal/gui/blink`,
  `internal/gui/cursor`, `internal/gui/decor`, `internal/gui/clipwrite`
  and `internal/gui/bell`: the other features of §6 to §10.
- `cmd/moseygui`: the Gio window. It connects the window's events to
  these packages.

This spec gives the rules of moseygui's terminal window: the title
bar, the scrollback, the selection and the paste, the mouse, the keys
and the other features of v1. The decisions that it uses (G1 to G21)
are in `docs/plans/gui-and-platforms.md` §2.

This spec does not cover:

- the A2UI surfaces, the layout and the frame of a surface: `ui.md`;
- the screen state that the server sends: `screen.md`;
- screen readers: `accessibility.md`;
- the driver: `driver.md`;
- hand-up and the jump host: `jump.md`.

## 1. The title bar

### 1.1 Two lines

The bar has two lines, as in GNOME Console.

- **The top line** is `● App · Title`: the program status mark, the
  record's app and the title that the program sets (§1.6).
- **The second line** is `host · ~/path`: where the shell is, and the
  directory from OSC 7. The user can always see where a window is
  [D: Dan, 2026-12-02].

The second line starts with the server's host. The server measures
it and sends it as HOST (`screen.md` §4.10). A client refuses a
session without it.

The order of the hosts is a surface frame's (`ui.md` §13,
`frame.TerminalFacts`): the measured hops, then the claims
[D: Dan, 2026-12-28]. When the shell names another host, the name
follows after `›`: `frisket › chase-trusted · ~/src`. So output can
add a host, but never take the place of the server's.

The claims are these:

- a nested client's remote mark;
- the OSC 7 host, when it names a host other than `localhost`, so a
  chase container shows `chase-trusted`;
- the container name, from the OSC 666 mark.

The claims go in this order. A nested client's remote mark ranks above
the OSC 7 host [D: Dan, 2026-12-28]. The container name comes last
(`frame.TerminalFacts`) [D: Claude]. The far side writes the OSC 7 host,
so it is a label only: the colour is the mark to trust.

**A name from output cannot fake a hop, a separator or a tick**
[D: Dan, 2026-12-04]. The shell's host keeps only these runes
(`titlebar.HopName`):

- letters;
- decimal digits;
- combining marks;
- `.` `-` `_` `:`.

All other runes go, so `trusted › prod` shows as `trustedprod`. A name
with nothing left falls through to the next source. The server's host
and the title keep their own rules.

**The directory.** The directory line writes the far home as `~`
(Dan, option A). The server measures `HOME` of the far keyboard's
program and sends it as optional state, HOME (`0xE9`, `screen.md`
§4.9, `server.md` §2.10). The bar uses it whatever host OSC 7 names,
so a container or a remote host shows `~/path`. The window's own home
is only the fallback for a server that does not send HOME, and only in
a local session.

A subtitle too wide for the bar loses the start of the path, not its
end: `frisket › trusted · …/mosey/cmd`.

### 1.2 The bar colour

The bar colour follows the kgx patches and the terminal indicator
design (`screen.md` §8.8). It shows one colour for what has the
keyboard now, by this priority: root, then container, then remote,
then local.

- Root is red, container is blue, remote is purple, and local is
  Adwaita's dark grey.
- Console makes each colour from an Adwaita accent colour. In dark
  mode, it sets the OKLCH lightness to 0.32 and the chroma to 32% of
  the accent's chroma. moseygui uses the same rule.

### 1.3 The facts

The facts come from the screen state that the server sends:

- `Title`, `Cwd`, `Container` and `Root`;
- `FarRemote` and `FarRoot`;
- `Home` and `Host`.

The client knows "remote" itself. `frame.TerminalFacts` orders the
facts as a surface's frame (`ui.md` §13) [D: Dan, 2026-12-28].

### 1.4 Decorations and window states

- **moseygui draws the bar itself** (client-side decorations). The Gio
  fork asks the compositor for this mode (G14).
- When the compositor draws the decorations itself, the window draws
  no bar. sway does that for a tiled window.
- The mode is what the compositor says, also when it refuses a
  request. The fork's Gio reads the `xdg_toplevel` states (G14 (8)).
- xdg-shell has no minimised state. A minimised window counts as
  minimised until the user reaches it again.
- A double-click on the bar maximises or restores the window
  (G14 (9)).
- While the window is tiled, Gio gives no resize edges. moseygui draws
  no rounded corners or shadow, so it has nothing more to hide.

### 1.5 Window buttons

The window buttons are as in GNOME (Dan, 2026-12-01). No Wayland
protocol gives their size, so they use libadwaita's header bar
metrics:

- a circle of 24 dp in a square of 34 dp, and the square takes the
  clicks;
- 3 dp between the squares;
- 7 dp from the window's edge;
- centred on the bar's height.

The window reads GNOME's `button-layout` from the XDG settings portal,
and follows its changes. Without a portal it uses GNOME's default,
`appmenu:close`: only a close button, on the right.

On Windows the layout is `:minimize,maximize,close`, as on every
Windows window. Windows has no setting for it
(`desktop.WindowsButtons`).

The driver's `buttons` command sets the layout for the harness
(`driver.md`).

### 1.6 Program status (OSC 7501)

The aim is herdr's: "never hunt for the stuck one". The user can see
from each window if its program works, waits for the user, or is
done (Dan: "do moseygui", 2026-12-05). The records come in the grid's
`Status` (`screen.md` §4.11).

- **One record.** The bar shows the record that `mosey -list` shows:
  `emu.Summary`, which is progstatus's rule. The most urgent state
  wins: blocked, error, done, working, idle.
- **One line, as herdr (Dan, 2026-12-06).** The top line of the bar is
  `● App · Title`: the mark, the record's app and the title that the
  program sets. The mark sits just before the text. The three are
  centred as one group (Dan: "join this back up like they do in
  herdr").
  - A part that is not there goes with its ` · `.
  - A title that is the app, but for case, shows once.
  - A line too wide loses the end of the title, with "…". The app
    stays whole.
- **The app stays** while the program has any record, in every state:
  working, blocked, done, error, idle, and a done or error that is
  seen. Dan: "I wasn't expecting the bit that says Claude Code to
  disappear". herdr also keeps the name while the program runs. Only
  the mark follows the rules below. When the program clears its last
  record, the line is the title alone.
- **The mark** is drawn by mosey from the state, and never from text.
  - idle shows nothing.
  - working is a spinner.
  - A working record with a progress shows a ring that fills from the
    top.
  - blocked is a red circle with a white "!".
  - error is a red circle with a white "×".
  - done is a green dot.
- **Seen.** done and error are events. Each done or error mark shows
  until the window has the focus. Then it counts as seen and goes, and
  the next record's mark shows (herdr: "finished while you were
  looking elsewhere"). A record that comes while the window has the
  focus is seen at once. The program's report must change for the mark
  to come again.
- **The spinner** turns once each second in 12 steps [D]. The window
  asks Gio for a frame only at the next step, only while the spinner
  shows, and never while the window is minimised. Gio draws only on
  the compositor's frame callback, so a hidden window draws nothing.
- **Trust stays apart.** 7501 is far-side input that any program can
  forge. The mark never changes the bar's colour or the hop chain. A
  red mark is a small circle. Root makes the whole bar red.
- **Text.**
  - The bar keeps only the app grammar (`[A-Za-z0-9_.+-]`) and cuts
    the app to 16 runes, as `-list` does.
  - The bar checks the app again (`statusmark.IsApp`), so the app has
    no ` · ` and no look-alike of it.
  - The title keeps the bar's title rule.
  - The record's `title` and `msg` do not go into the bar or the
    window title.
  - The title that the program sets may have a ` · `, so with no app
    it can look like `App · Title`. That is acceptable: the title was
    already far-side text on this line, and the app is far-side text
    too. Neither carries trust. The trust is in the colour and the hop
    chain, which do not change.
  - The title cannot take the app's place: the app always leads.
  - No glyph cleaning of the title is done. Dan has not seen Claude
    Code put a glyph in its title since the status works.
- **The window title carries no status** (Dan, 2026-12-06).
- **The urgency hint** [D: Dan, 2026-12-27]. A mark that changes to
  blocked while the window does not have the focus asks the desktop
  for attention (GO10).
  - On Wayland it is the fork's `system.ActionRequestAttention`
    (G14 (14)). The window asks for its own activation with an
    `xdg_activation_v1` token that has no input serial. So the
    compositor does not give it the focus, but marks it as one that
    wants attention. sway marks it urgent, and GNOME shows its own
    "is ready" message.
  - On Windows the taskbar button flashes (`FlashWindowEx`), because
    Gio gives the HWND (`gui-and-platforms.md` §6.1).
  - Gio does nothing with the action on macOS.
  - The status can change on the session's goroutine, but Gio takes a
    window's actions only on the goroutine of its events. So the event
    loop makes the request.
- **Code.** The rules are in `internal/gui/statusmark`, pure Go: the
  mark, seen, the app cut and the app that stays. The joined line and
  its cut are in `internal/gui/titlebar` (`Bar`, `FitTitle`).

## 2. Scrollback

### 2.1 The history

- moseygui keeps its own history. It adds each line from the screen
  state's `History` once, by number, as the terminal client prints it
  into the local terminal (`screen.md` §2.5 and §8.7).
- A fresh terminal client prints the whole window, up to
  `HistoryLines` (1000), not one screenful (Dan, 2026-12-01, 3103319).
  moseygui takes the whole window too.
- The mouse wheel, the touchpad and Shift+Page Up and Page Down
  scroll. They scroll as in GNOME Console (§2.3).
- A key or a paste for the program puts the view back at the bottom,
  as in GNOME Terminal.
- A selection can cover history rows.

### 2.2 Search

Ctrl+Shift+F finds text in the history and on the screen.

- A bar on the bottom row shows the search text. The match shows in
  orange.
- Enter goes to the next match up. Shift+Enter goes to the next match
  down. Esc closes the bar.
- The search ignores case unless the text has a capital letter.

The search wraps round at each end, shows "wrapped" for a short time,
and shows the position, for example "3 of 17" (Dan, 2026-12-01, step
7d).

- Enter at the oldest match goes to the newest. Shift+Enter at the
  newest goes to the oldest.
- The bar shows "(wrapped)" for 2 seconds, or until the next key.
- The position counts from the newest match, so Enter counts up.
- A count reads each row once: about 0.6 ms for 1000 rows, and 6 ms at
  the history's cap of 10000 rows (`BenchmarkCount`).

### 2.3 Scrolling as in GNOME Console

Dan found moseygui slow to scroll next to Console (2026-12-02).
Console is VTE in a GTK 4 scrolled window that scrolls in pixels.
Dan's decisions:

- the view can stop between rows;
- moseygui uses GTK's constants, cited as [M] of GTK 4.25
  (`internal/gui/scrollback/glide.go`);
- one wheel notch is one notch on GNOME too.

The rules:

- **Part rows.** The view can stop between rows. The rows then show
  lower, and the row above shows in the gap. Selection, links and the
  pointer find the row under the pointer with this offset.
- **A wheel notch** moves the view (page height)^(2/3) pixels at once,
  with the page height in points (GTK's
  `get_wheel_detent_scroll_step`). On a 1280x800 window that is 86
  pixels (42 rows of 19 pixels), about 4.5 rows.
- **The touchpad** moves the view 2.5 times the finger distance,
  scaled to the display (GTK's `MAGIC_SCROLL_FACTOR`).
- **The glide.** When the fingers leave the touchpad, the view glides.
  - The speed is the finger distance of the last 150 ms over its time.
  - The glide slows by e^(−4t) and goes v/4 further.
  - It ends below 0.1 pixels a second, or when less than half a pixel
    is left, on the nearest whole pixel to that limit.
  - The half pixel is ours [D]. Without it, a glide at 5000 pixels a
    second draws about 0.7 s of frames that change at most one pixel
    (Dan, 2026-12-02).
  - A new flick in the same direction adds part of the old glide's
    speed: none below 0.33 times it, all of it at 1 times, and at most
    6 times it.
- **A glide stops** at the top of the history and at the screen. It
  also stops on these (Dan confirmed the stop on a move, 2026-12-02):
  - a new scroll;
  - a key or a button press;
  - a move of the pointer, as in GTK;
  - a search step;
  - Shift+Page Up or Down;
  - the alternate screen.
- **New output does not move a view that is up in the history.** The
  view stays on the same rows, as in Console (VTE's scroll-on-output
  is off). A view at the bottom stays at the bottom. Dan, 2026-12-02:
  "when I scroll up I want it to sit there until I scroll down". A
  program that redraws all the time (Claude Code's clock) must not
  pull the view back.
- **The alternate screen and mouse reports.** On the alternate screen
  and for a program with mouse reports, there is no glide and no part
  row. One notch is one step: three keys, or one wheel button. A
  touchpad gives one step for each row of finger distance (three rows
  for the keys).
- **Gio's own fling does not scroll the window.** The window ignores
  its kinetic events. The window uses the Gio fork's scroll source,
  notch count and scroll stop (G14 (12)).
- **The window counts the notches.** mutter sends an axis value of 10
  a notch to a client of `wl_seat` version 5, and sway sends 15.

The cost of a glide frame, with software rendering (llvmpipe) in the
harness:

- at 1280x800, 3.6 ms on average (170 frames in 2.7 s, before the
  half-pixel end), of which moseygui's own layout is 0.5 ms;
- at 3840x2160, 75 ms (13 frames a second), of which moseygui's own
  layout is 3.2 ms, and Gio's drawing on llvmpipe the rest.

Each frame draws everything, so normal output costs the same. A GPU
draws much faster.

### 2.4 The alternate screen

While the program is on the alternate screen and does not ask for
mouse reports, one wheel notch sends three Up or Down keys in the
program's cursor-key mode (Dan, 2026-12-01, step 7d). GNOME Console,
kitty and xterm's mode 1007 do the same.

- The keys are CSI A and B, or SS3 A and B while DECCKM is set
  (`mouse.AltScroll` and `mouse.AltScrollBytes`).
- If the program turns 1007 off, the wheel does nothing.
  `Modes.AltScrollOff` carries it, in an
  optional byte of MODES (`screen.md` §5.6).
- 1007 is set until a program resets it, as in GNOME Console and
  kitty.
- The terminal client mirrors 1007 to the local terminal (`screen.md`
  §8.5).

## 3. Selection and paste

### 3.1 Selection

- Drag selects text. A double-click selects a word. A triple-click
  selects a line.
- Shift+click and Shift+drag always select text, also while a program
  gets the mouse (§4).
- A selection can cover history rows (§2.1).

### 3.2 A copy keeps a soft-wrapped line whole

A copy keeps a soft-wrapped line whole [D: Dan, 2026-12-29], as VTE,
Konsole, Windows Terminal and iTerm2 do. The emulator's fact
(`screen.Wrap`, `screen.md` §2.1) tells which rows end in a soft wrap.

- A copy puts no line feed at a soft wrap. A hard end gives a line
  feed.
- A soft-wrapped row keeps its trailing spaces: the program wrote
  them. A hard end loses its trailing blanks.
- A padded row loses its last cell, the padding that a wide character
  left [D: Claude, as VTE and the screen reader's text].
- A double-click word and a triple-click line continue across a soft
  wrap, from the history into the screen too.
- A line does not continue into a marker row (lines not held)
  [D: Claude].

### 3.3 Copy and paste

- Ctrl+Shift+C copies. Ctrl+Shift+V pastes. A held Ctrl+Shift+V pastes
  once.
- A paste uses bracketed paste when the program asks for it.
- **A paste never ends bracketed paste early.** moseygui removes
  `ESC[201~` from the pasted text. Otherwise the rest of the text runs
  as typed keys.
- A middle-click paste goes through the same paste filter.

### 3.4 Primary selection

A selection also goes to the Wayland primary selection. A
middle-click pastes it. The clipboard does not change. This needs the
Gio fork (G14 (2)).

### 3.5 The right-click menu

- The menu has Copy, Paste, and Open link when the pointer is on a
  link (`internal/gui/menu`).
- Each item shows its shortcut at the right. The menu has a margin,
  taller rows and rounded corners (Dan, 2026-12-02).
- Escape closes it.
- While the program has the mouse, a right-click goes to the program,
  and Shift+right-click opens the menu (§4).

## 4. Mouse

- Mouse reporting is off by default. In a plain shell, the mouse
  selects text.
- It is on only while the program asks for it. The screen state's
  `Modes.Mouse` and `Modes.MouseEncoding` say which events and which
  format. When the program exits, it goes off again.
- Shift+click and Shift+drag always select text, also while a program
  gets the mouse.
- The compositor draws the mouse pointer in the desktop's theme and
  size (G14 (10)).

## 5. Keys

- moseygui sends xterm key sequences by default. This includes F1–F12,
  Insert, and the modifier codes, for example `ESC[1;5D` for
  Ctrl+Left.
- **Kitty keyboard protocol.** While the program asks for it
  (`Modes.KittyKeyboard`), moseygui sends kitty key codes. Then Claude
  Code and other programs get Shift+Enter and Ctrl+Enter. The server
  passes a program's flags (G17).
- The fork's Gio gives Caps Lock and Num Lock, the key's unshifted
  character in the user's layout, and a keypad flag (G14 (6), (7)).
  The window sends them. It uses a US table only where Gio does not
  give the character. A keypad key sends kitty's keypad code.
- IME and compose keys work, through Wayland text-input-v3. Gio sends
  IME text only to a widget that opens the text input and answers
  Gio's snippet and selection requests (S8 §5).
- The window queues keys and never drops one (G16).

## 6. Links

Ctrl+click opens an http or https URL (G15). OSC 8 hyperlinks also
work. The URL shows when the pointer is on the link. While the program
has the mouse, Ctrl+Shift+click opens a link.

- On Linux the window runs xdg-open, and on macOS open, with the URL
  as its one argument, with no shell.
- On Windows it calls `ShellExecuteW` with the URL as the file and no
  parameters (`links.Open`).
- On Windows a URL with `"` is refused. The shell puts the URL in the
  browser's command line, often in quotes (`links.ShellOpenable`).

## 7. New window and hand-up

### 7.1 New window

Ctrl+Shift+N opens a new moseygui where the shell is, as GNOME Console
with mosey's patch does (Dan, 2026-12-02). A held key opens one
window.

- For a shell on this machine, the new window starts in its
  directory.
- For a shell on another host, the new window gets the OSC 7 URI in
  `MOSEY_FROM`. It runs as the leader of its own session, so mosey
  connects to that host (`bootstrap.md` §9.2.4).
- With no OSC 7 host, it uses the same host as the bar
  (`internal/gui/newwindow`).
- When the OSC 7 host is the server's own name, the new window uses
  the name that the user typed instead. The server's name may not
  resolve here.

**Through a jump host (G21).** In a window whose top session is
through a jump host (a hand-up, or `-J`), the new window opens through
the same chain (`jump.md` §14.4).

- It runs `-J USER@HOST:PORT -new [-dir DIR] -- [OPTIONS] B`.
- A's host is as the user typed it, with A's resolved user and port.
- B keeps its own ssh options.
- There is no `MOSEY_FROM`.
- The new window makes its own jump connection to A.

Other windows keep the rule above.

### 7.2 Hand-up

`mosey B`, typed in a session on A, opens B in the same window, on
top of A, through the client's connection to A (G21). When B ends, A
comes back.

- The window keeps a stack of sessions. Each session keeps its own
  grid, scrollback, search and title.
- Only the top gets the keys and the frame.
- The bar shows the measured chain `A › B`.

mosey asks no question of its own: the agent decides about the login to
B with its own rules (`jump.md` §14.2) [D: Dan, 2026-12-19]. The spec
is `jump.md`.

## 8. Font and cursor

### 8.1 Font zoom

- Ctrl+plus and Ctrl+= zoom in. Ctrl+minus zooms out. Ctrl+0 resets
  the zoom. The keypad keys work too.
- The font stays JetBrains Mono.
- The steps go from half size to three times (`theme.Zoom`).
- The window keeps its size, so the columns and rows change and the
  session gets the new size.
- The title bar does not zoom.

### 8.2 Cursor blink

While the window has the keyboard focus, the cursor blinks as in GNOME
Console (Dan, 2026-12-01; `internal/gui/blink`).

- On Linux the window reads GNOME's `cursor-blink`,
  `cursor-blink-time` and `cursor-blink-timeout` from the settings
  portal. The defaults are true, 1200 ms and 10 s.
- On Windows it reads `CursorBlinkRate` and `CaretTimeout` from
  `HKCU\Control Panel\Desktop`. It follows their changes with
  `RegNotifyChangeKeyValue`. The rate is half of a cycle, and -1 is no
  blink (`desktop.FromWindows`).
- A key, a paste, new output or the focus starts the cycle again with
  the cursor on.
- After the timeout the cursor stays on, and the window draws no more
  frames for it.
- A steady DECSCUSR shape does not blink.

### 8.3 Cursor shapes

The server's emulator reports the DECSCUSR number that the program
sent (Dan, 2026-12-01). tuios alone reads 0 as 1, and 2 as its own
start state, so a steady block blinked.

- The window draws an underline (3, 4) on the cell's bottom and a bar
  (5, 6) at its left edge, opaque (`internal/gui/cursor`).
- The underline and the bar are as thick as GNOME Console's: 0.04 of
  the cell's height, at least one logical pixel. We measured Console
  50 in the harness: 1 px at scale 1 (a 9x20 cell), 2 px at scale 2.
- A block stays translucent.
- Without the focus, every shape looks as with it.

## 9. File drop

Drag a file onto the window to paste its path. This needs the Gio fork
(G14 (3)).

- A `file://` URI gives its path. Another URI stays as it is.
- The path is quoted for the shell.

## 10. What a program asks of the terminal

The server's emulator offers programs the full feature set, and each
client draws what it can (Dan, 2026-12-13). moseygui is a full client,
so it handles all that the emulator offers:

- **Underlines and strikethrough.** Double and curly underlines, the
  underline colour (SGR 58) and strikethrough (`internal/gui/decor`,
  `theme.Cell`). Blink (SGR 5) is not drawn yet.
- **Focus reports.** With mode 1004 set, the window sends CSI I and
  CSI O when it gains and loses the focus (`keys.Focus`).
- **OSC 52.** Clipboard writes go to the system clipboard, by the
  terminal client's rules (`internal/gui/clipwrite`, D27). Reads stay
  refused.
- **The bell.** A bell flashes the title bar for 150 ms, at most once
  in 500 ms (`internal/gui/bell`). There is no sound and no desktop
  notification. A window with the compositor's decorations, or in a
  full screen, has no bar and shows no flash.

## 11. Desktop entry

- `cmd/moseygui/moseygui.desktop` ("Mosey Terminal") runs
  `moseygui -new -close-if-idle` with mosey's icon.
- The build sets the Wayland app ID to `moseygui`, so GNOME matches
  the window to the file.
- The Nix package installs both. `programs.mosey.gui.enable` puts the
  package on a NixOS machine.
- The search provider can open moseygui after the switch (G10).

## 12. The driver

`MOSEYGUI_DRIVER=1` lets a program of the user read and drive the
window [D: Dan, 2026-12-20]. The spec is `driver.md`. When it is on,
any process of the user's uid has the user's authority in moseygui
(`threat-model.md` §4.18).

## 13. Tests

The logic is in pure-Go packages under `internal/gui/`, so `mise run
check` tests them. Attacker input gets fuzz targets
(`gui-and-platforms.md` §3.8). These packages have them:

- `internal/gui/statusmark`: the mark, seen, the app cut and the app
  that stays.
- `internal/gui/titlebar`: the joined line and its cut (`Bar`,
  `FitTitle`), and `HopName`.

Unit tests:

- `internal/gui/scrollback`: `BenchmarkCount` measures the count of
  §2.2.

`scripts/gui-smoke.sh` runs the real window in the headless harness
(`scripts/gui-harness.sh`: headless sway). It reads each window
through the driver (`driver.md`). It uses `wtype`, `wl-copy` and
`HARNESS_POINTER` for Wayland's own focus, clipboard and pointer. The
seat gets a virtual pointer (`scripts/vpointer`). It checks these:

- **The title bar (§1).**
  - The two lines, the colour, the window buttons (minimise, maximise,
    close) and a drag to move.
  - In a local session, the directory line writes the user's home as
    `~`.
  - `~` for an OSC 7 host that is not this machine, and a long path
    that keeps the name and its last part.
  - A drag after a minimise, the double-click, sway's refusal of a
    maximise, and the full screen and tiling that sway sets.
  - The default button layout, and a click on each of the three
    buttons where the key log puts them.
  - The program status: working, progress, blocked, done, the app
    after a seen done, idle with the app, and the title alone after a
    clear.
  - The urgency hint: sway marks the window urgent, and the mark goes
    when the window gets the focus.
- **The scrollback (§2).**
  - The history, the scrolling and the search.
  - The wrap and the count of the search, in both directions.
  - A notch with sway's value 15 and with GNOME's 10, in the history
    and for a program with mouse reports.
  - The glide: vpointer's `swipe DY MS` sends finger events with their
    own times, then the stop. The harness checks the glide's speed
    (5000 pixels a second), where it ends (1750 pixels up), and that
    it took more than one frame.
  - The alternate screen with `less`: one notch moves the file by
    three lines. After `printf '\e[?1007l'`, a notch in `less` sends no
    key.
- **Selection and paste (§3).** The harness reads and sets the
  clipboard and the primary selection with `wl-copy` and `wl-paste`
  (wl-clipboard, a test tool only).
  - The selection, Ctrl+Shift+C and the primary selection.
  - Ctrl+Shift+C puts exactly the selected text in the clipboard.
  - A selection fills the primary selection and does not change the
    clipboard.
  - Ctrl+Shift+V pastes text that another program copied, also in
    bracketed paste.
  - The right-click menu.
- **Mouse (§4).** The mouse reports.
- **Keys (§5).** The whole kitty path: the shell pushes the flags, and
  the window sends the codes. Ctrl+a with Caps Lock, and the keypad 1.
  The harness's virtual keyboard makes its own keymap, so only the
  fork's test checks a UK layout.
- **Links (§6).** Ctrl+click and the URL under the pointer.
- **New window (§7.1).** A new window on this machine, and a new
  window on B through A, with A on a port that is not 22.
- **Font zoom (§8.1).** The new size, with `stty size`.
- **Cursor (§8.2, §8.3).** The blink, a steady underline, a steady
  bar, a steady block, and the blink again after DECSCUSR 1. The
  rectangles in the key log and their pixels. It saves
  `moseygui-cursor-{underline,bar,block}.png`.
- **File drop (§9).** A drag source of its own (`scripts/dragsrc`,
  pure Go, as `vpointer`) drops two paths, one with a space and a
  single quote. The window pastes them quoted, nothing runs, and the
  shell then reads the paths back as they are.
- **What a program asks (§10).** The focus reports, the clipboard
  write and the bell's key log line. It saves `moseygui-styles.png`.

The harness and the window:

- sway draws the decorations of a tiled window, so the harness makes
  the window float.
- sway does not maximise a floating window, so the restore button is
  not checked there.
- The tiling step needs the fork's early acks (G14 (11)). wlroots 0.20
  (sway 1.12) sends a decoration mode only when the mode differs from
  the mode of the last configure that the window acked. Without the
  early acks, the window kept server-side decorations after sway
  floated it again. WAYLAND_DEBUG on both ends showed this. A user who floats
  a window by hand is much slower than an ack, so only scripts hit
  this.
- The cursor's pixels are read again on each try, because the
  cursor's rectangle can come too early.

Not tested:

- a container (tested by hand only, with `unshare -U -r` and
  `bwrap`);
- macOS, where the server sends no home yet.
