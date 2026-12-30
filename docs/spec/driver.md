# The moseygui driver

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **gui** slice. Packages:

- `internal/gui/driver`: the request grammar, the event log, the
  socket and its peer check, the tree's types and the shell client. It
  has no Gio in it, so `mise run check` tests and fuzzes it.
- `cmd/moseygui/driver.go`: the tree from what each frame drew, the
  acts, and the screenshot.

The driver lets a program of the user read what a moseygui window
shows and act on it as the user does [D: Dan, 2026-12-20]. Dan: "I
could actually imagine using it with an agent to drive this
interface". An agent can drive moseygui with it. A person can watch
what the agent sees. The headless harness (`scripts/gui-smoke.sh`)
reads the window through it.

The driver is a product feature. It is in the release binary. It is
off by default.

## 1. Authority

When the driver is on, **any process of the user's uid has the
user's full authority in moseygui** [D: Dan, 2026-12-20, option (a)].
It can:

- read each window, surface and terminal row;
- type into the terminal and into every field, an obscured field too;
- press every button, also Yes on the copy question (ui.md §7.4) and
  OK on the passphrase question.

It cannot read the value of an obscured field (§6). This does not
make the driver safe for a hostile process: such a process can type
a command into the terminal. Turn the driver on only when you trust
every process of your uid. `threat-model.md` records the same rule.

With the driver off, moseygui makes no socket and keeps no event.

## 2. The switch

Set `MOSEYGUI_DRIVER=1` in moseygui's environment. Any other value,
and no value, keeps the driver off.

[D: Claude, 2026-12-23] The switch is an environment variable, not a
flag. moseygui's flags are mosey's own (`app.Main`), and a desktop
launcher sets none. Only `cmd/moseygui/main.go` reads it, through
`internal/gui/guienv` (AGENTS.md, `internal/userenv`).

The code is injected: moseygui holds a `driver.Sink`. Its default,
`driver.Off`, does nothing. `main` gives it a `driver.Server` only
when the switch is on.

## 3. The socket and the client

The socket is `$XDG_RUNTIME_DIR/moseygui-driver/PID.sock`, where PID
is moseygui's process id. Without `XDG_RUNTIME_DIR`, the directory is
in `TMPDIR`, else in `/tmp` (macOS has no `XDG_RUNTIME_DIR`).

- The directory has mode 0700, and the socket mode 0600.
- moseygui refuses a directory that another uid owns, or that has a
  group or other bit set.
- moseygui accepts a connection only from its own uid. It reads the
  peer's uid from the kernel (`SO_PEERCRED` on Linux, `LOCAL_PEERCRED`
  on macOS) through `internal/ipc`. It refuses the connection when it
  cannot read the uid.
- moseygui removes the socket when it ends.

On Windows the driver is a named pipe, `\\.\pipe\moseygui-driver-PID`
[D: Claude, 2026-12-24]. Windows gives a Unix socket no peer uid, so a
socket there would let any local process in.

- The pipe's security descriptor is `O:SIDD:P(A;;GA;;;SID)`, where SID
  is the user's SID. The DACL is protected and has one entry: only this
  user can open the pipe. An object with no integrity label is medium,
  so a low-integrity process of the user cannot write to it.
- moseygui makes the first instance with `FILE_FLAG_FIRST_PIPE_INSTANCE`.
  Pipe names are global, so if another process made the name first,
  `MOSEYGUI_DRIVER=1` is an error.
- The pipe refuses remote clients (`PIPE_REJECT_REMOTE_CLIENTS`).
- moseygui accepts a connection only from its own user. It impersonates
  the client at the identification level and reads the user SID of
  that token. It refuses the connection when it cannot read the SID.
  It does not open the client's process: a process of an SSH session
  (Bitvise) lets only its own logon session open it [M: Windows 11
  build 26300, Bitvise SSH Server 9.69, 2026-12-24].
- The client opens the pipe with `SECURITY_IDENTIFICATION`, so moseygui
  can identify the client but cannot act as it. The client refuses a
  pipe whose owner is not the user's SID.
- Without `-pid` or `-socket`, the client lists the pipes in
  `\\.\pipe\` and tries each one of the driver's name.
- A pipe has no half close. Without a command, the client ends when
  each request line has its reply. After an `events` request it ends
  only when moseygui closes the pipe.
- The pipe goes when moseygui ends.

Elsewhere (neither Unix nor Windows) there is no driver.

The client is `moseygui -driver` [D: Claude, 2026-12-23: a command of
moseygui itself, so it needs no other tool, such as socat, and it
knows where the socket is]:

```
moseygui -driver [-pid PID | -socket PATH] [COMMAND [ARG...]]
```

- With `-pid`, the client waits up to 60 s for that moseygui's socket,
  while the process lives.
- Without `-pid` or `-socket`, it uses the one moseygui of this user
  that has a socket. If there are more, it lists their pids and stops.
- Without a command, it sends the JSON lines from stdin and prints
  each reply line.
- `moseygui -driver help` prints the commands.

| Command | Request |
|---|---|
| `tree [-window W]` | `tree`. Prints the tree, indented. |
| `screen` | `screen`. Prints the rows, one a line. |
| `events [-from N] [-screen FILE]` | `events`. Prints each line. Writes each new screen to FILE. |
| `wait [-from N] [-timeout D] RE` | `wait`. Prints the line that matched. |
| `focus [-window W] [-surface S] [-id ID \| -node N]` | `focus` |
| `type [-window W] TEXT` | `type` |
| `key [-window W] KEY...` | One `key` request for each KEY, in order. |
| `press [-window W] [-surface S] (-id ID \| -node N)` | `press` |
| `click [-window W] [-button B] X Y` | `click` |
| `scroll [-window W] X Y STEPS` | `scroll` |
| `buttons LAYOUT` | `buttons` |
| `screenshot [-window W] FILE` | `screenshot`. Writes the PNG to FILE. |

The client exits with 0 when every reply has `"ok":true`, else with 1.

## 4. Requests

A request is one JSON object on one line, at most 16384 bytes with its
LF. The member `"op"` names the request. The driver checks the whole
line before it does anything:

- The object is flat: no nested object, no array, no `null`.
- No member comes twice. No member is unknown for the op. Text is
  valid UTF-8.
- Nothing comes after the object.

A line that fails a check gets `{"ok":false,"error":"..."}`, and
changes nothing (§8). A line over the bound gets the error, and the
driver closes the connection.

Members:

| Member | Value |
|---|---|
| `window` | `"main"`, or a surface's seq in decimal (its own window). Default: every window for `tree`, else `"main"`. |
| `surface` | A surface's seq, 0 to 2^64-1. 0 is the local layout. |
| `id` | A component's id. Not with `node`. |
| `node` | A node's key from the tree, 0 to 2^64-1. Use it when a template gives many nodes one id. |
| `text` | At most 4096 bytes. No C0 or C1 control, no DEL. Use `key` for Enter, Tab and the others. |
| `key` | A key in the grammar of ui.md §12, for example `Ctrl+Shift+N`. |
| `x`, `y` | Pixels from the window's top left, 0 to 100000. |
| `to_x`, `to_y` | Where a drag ends, as `x` and `y`. |
| `clicks` | A click's count in a quick run: 1 (default), 2 for a double click, 3 for a triple click. |
| `button` | `left` (default), `middle` or `right`. |
| `steps` | Wheel notches, -100 to 100, not 0. Positive goes down. |
| `from` | The first event seq to give. Default: 0, from the oldest line that is kept. |
| `screens` | `true`: `events` gives each new screen too. |
| `match` | A Go regular expression (RE2), at most 1024 bytes. |
| `timeout_ms` | 1 to 600000. Default 60000. |
| `layout` | A GNOME `button-layout`, printable ASCII, at most 256 bytes. |

Ops:

| Op | Members | Reply |
|---|---|---|
| `tree` | `window` | `{"ok":true,"seq":N,"tree":{...}}` (§5) |
| `screen` | none | `{"ok":true,"seq":N,"rows":["..."]}`: the terminal's text rows, with no trailing blanks. |
| `screenshot` | `window` | `{"ok":true,"seq":N,"png":"BASE64"}` |
| `events` | `from`, `screens` | A stream (§7). |
| `wait` | `from`, `match`, `timeout_ms` (`match` is required) | `{"ok":true,"seq":N,"line":"..."}`: the first line from `from` that `match` finds. |
| `focus` | `window`, `surface`, `id`, `node` | `{"ok":true,"seq":N}` |
| `type` | `window`, `text` (required) | as `focus` |
| `key` | `window`, `key` (required) | as `focus` |
| `press` | `window`, `surface`, `id` or `node` (one is required) | as `focus` |
| `click` | `window`, `x`, `y` (required), `button`, `clicks` | as `focus` |
| `scroll` | `window`, `x`, `y`, `steps` (required) | as `focus` |
| `drag` | `window`, `x`, `y`, `to_x`, `to_y` (required) | as `focus` |
| `buttons` | `layout` (required) | as `focus` |

`seq` is the seq of the last event line before the request. Thus
`wait` with `from` set to seq+1 sees every line that an act made.

What each act does:

- `focus`: with no `surface`, it gives the keys to the terminal. With
  a `surface`, it gives the keys to that surface, and with an `id` or
  `node`, to that field, `ChoicePicker` or `DateTimeInput`. A field in
  a `List`'s row gets the keys in it, as a click on it does (B35).
- `type`: the text goes where a typed key goes now, as one edit.
- `key`: a press, the text that the key types (when no Ctrl, Alt or
  Super is held), and a release, as Wayland gives them. A key with
  Super goes to the desktop, so the driver refuses it unless the
  program asks for kitty key codes.
- `press`: presses a component, as a click or Space does. With no
  `surface` in the main window, `id` can name a window button:
  `minimize`, `maximize` or `close`. `FIELD.eye` names a field's eye.
  An id may itself end in `.eye` [D: Dan, 2026-12-30, B36]: a component whose whole id
  is the `id` comes first, so the eye of a field named `a` is `a.eye`
  only while no component has the id `a.eye`. Give `node` then.
  A press on a `CheckBox` toggles it. A press on a closed `Modal` opens
  it, as a click on its trigger does, and on an open one closes it, as
  its close button does. A press on a `Button` in a `Modal`'s trigger
  sends its action and opens the `Modal`. While a `Modal` is open, a
  press or a `focus` on a component under its scrim is refused: no
  user's press reaches it. A `Slider`, a `ChoicePicker`, a
  `DateTimeInput` and a `Tabs` take no press: a click or the keys move
  or choose them. A `ProgressBar` takes no press and no click: a click
  on it goes to its surface. A `ColorPicker` takes no press itself:
  its parts take what their kinds take. Neither does a `FileChooser`:
  a press on a directory's row writes what the mode says and sends
  `navigate`, a press on a file's row chooses the file, and a press on
  its last `Button` sends its action (ui.md §7).
- `click`: a press and a release at X, Y, on what the last frame drew
  there. On a `TextField` it selects the field and puts its caret at
  the character nearest X, Y. With `clicks` 2 it selects the word
  there, and with 3 the whole text (B34). On a `Slider`'s track it
  moves the thumb to X; on a `ColorPicker`'s slider that writes the
  picker's colour. On an option of
  a `ChoicePicker` it chooses the option. On a picker's filter field it
  puts the selection in the filter. On a title of a `Tabs` it makes
  its tab active. On a part of a `DateTimeInput`'s field it selects the
  field with the cursor on that part. A click on a field in a `List`'s
  row goes into the field, so the keys type into it (B35). On a day of
  its grid it makes
  that day the date, and on an arrow it shows the month before or
  after. A day out of the range takes no click. On a `Modal`'s trigger it opens the `Modal`, after
  what the click does on the trigger's own component. On an open
  `Modal`'s scrim or close button it closes the `Modal`; under the
  scrim it reaches nothing else. In the terminal it is also a move first, as a pointer gives.
- `scroll`: in a list, it scrolls one row for each notch. On a
  `ChoicePicker` whose options scroll, it scrolls them one option for
  each notch, and on a `longText` field whose text scrolls, one line
  for each notch. In the
  terminal, it is a wheel event of STEPS notches.
- `drag`: a press of the left button at X, Y, a move to TO_X, TO_Y and
  a release there. It must start on a `TextField`: the press puts the
  caret, and the drag selects the text up to the character nearest
  TO_X, TO_Y. A drag that starts anywhere else is refused.
- `buttons`: sets the window buttons, as the settings portal does.

A key, a click and a scroll go to the named window. They do not need
the compositor's keyboard focus or pointer.

## 5. The tree

The tree says what the last frame of each window drew. Sample, the
main window with a local session:

```json
{"windows": [{
  "name": "main", "kind": "session",
  "title": "dan@server: /home/dan", "focused": true, "focus": 0,
  "size": {"w": 1280, "h": 800},
  "bar": {"hops": [{"name": "server", "role": "host"}],
          "kind": "local", "colour": "#2e2e32",
          "title": "dan@server: /home/dan", "dir": "~",
          "line": "dan@server: /home/dan", "subtitle": "server · ~",
          "focus": true, "height": 0},
  "terminal": {"rect": {"x": 0, "y": 0, "w": 1280, "h": 800},
               "cols": 150, "rows": 42, "cell": {"w": 8.40625, "h": 19},
               "side": 6},
  "layout": [{"id": "root", "node": 9963266882742597885,
              "kind": "Terminal", "enabled": true}]
}]}
```

A window has:

- `name`: `"main"`, or the seq of the surface that it shows.
- `kind`: `session` or `surface`.
- `title`, `focused` (the window has the keyboard), `focus` (the
  surface that takes the keys; 0 is the terminal), `size`.
- `stale`: true when the window drew no frame in 5 s. The tree is then
  the last that it drew.
- `bar` (main window): the trusted bar (ui.md §13), as typed facts
  [D: Dan, 2026-12-28]. A reader uses these and never parses the drawn
  text:
  - `hops`: the chain, each `name`, `role` (`host`, `root` or
    `container`) and `claim`. The hops that the client measured come
    first, then the claims (`frame.TerminalFacts`);
  - `rootClaim`: a nested client claims root, and no claim hop holds it;
  - `kind` and `colour`: the trust colour;
  - `app`: the program status app, or none;
  - `title`: the program's title (OSC 2);
  - `dir`: the directory that the bar shows, or none;
  - `line` and `subtitle`: the two lines as the bar draws them, before
    the cut to fit;
  - `mark`, `focus`, `height`, and `buttons`, the window buttons with
    their rects.
- `terminal` (main window): its `rect`, `cols`, `rows`, `cell` size,
  `side` margin and `scrolled` lines.
- `layout`: the local layout (ui.md §11) as components.
- `surfaces`: each surface that the window shows: `id` (seq), `group`,
  `place`, `rect`, `focus`, `frame` and `root`.

A surface's `frame` holds the trusted frame's facts (ui.md §13):
`hops` (each `name`, `role`, and `claim` when the hop only claims it),
`unknown`, `label`, `kind`, `colour`, `off`, `unreadable`, and
`spoken`, the text that a screen reader says for the frame.

A component has:

- `id`, `node` (the node's key), `kind` (the catalog's component, or
  `Eye`, `WindowButton`, `Terminal`), `variant`, `axis` (a Divider's
  axis or a List's direction), `align` (a Row's, a Column's or a List's
  alignment across: `stretch`, `start`, `center` or `end`).
- `image`: an `Image`'s picture: its `type` (`image/png` or
  `image/jpeg`), and its `width` and `height` in pixels from its header.
  Not its bytes. `fit` is how it fits its box. Its `text` is its
  description.
- `icon`: the icon that an `Icon` or an `Eye` draws: its name, or
  `svgPath` for an `Icon` that draws its own path. An `Icon` whose
  bound value is neither a name nor a path has none.
- `checked`: a `CheckBox`'s state, `true` or `false`. Other kinds have
  none.
- `slider`: a `Slider`'s `value`, held to its range, and its `min`,
  `max` and `steps` as the surface says them. `steps` is absent when it
  has none.
- `progress`: a determinate `ProgressBar`'s `value`, held to 0 to 1.
  An indeterminate one has none: its `variant` says so. Under the driver
  an indeterminate fill does not slide. It stays in the middle of the
  track, so each screenshot shows the same frame (ui.md §7).
- `choices`: a `ChoicePicker`'s options, each with `label`, `value`,
  `chosen` and its `rect` when it showed: an option that the filter
  hides, or that its picker scrolled out of view, has none. `filter` is the text of its filter, `variant` its
  variant and `style` its `displayStyle`.
- `tabs`: a `Tabs`'s tabs, each with `title`, `active` and its `rect`
  when it showed. Its `children` are the child of each tab, in the
  same order; only the active one's has rects.
- `date`: a `DateTimeInput`'s state: `parts`, the names of its field's
  parts in order (`year`, `month`, `day`, `hour`, `minute`), `part`,
  the one under the cursor, and `min` and `max` as the surface says
  them. With a date, `month` is the month that its grid shows
  (`2026-12`), `days` each day of it, with `day`, `chosen`, `today`,
  `enabled` (in the range) and its `rect`, and `prev` and `next` the
  rects of the arrows. Its `value` is the text that its field shows,
  with the letters of an empty part (`2026-12-DD`). `invalid` is `true`
  while the field does not write that text (ui.md §7).
- A `ColorPicker`'s `value` is its value as it is, and `invalid` is
  `true` when it is no `#rrggbb`: its swatch has the error edge. Its
  `children` are its parts, in order: a `Slider` each, `Lightness`,
  `Chroma` and `Hue`, then the `TextField` `Hex`, whose `value` is the
  text that it shows and whose `invalid` says that the text is no
  colour, which it does not write. Each part has the picker's `id`.
- A `FileChooser`'s `text` is its directory, its `variant` its mode
  (`open`, `save` or `directory`), and `multiple` is `true` when the
  user chooses any number of files. `choices` are its entries, each
  with its `label`, its path as `value`, and `chosen`, with no `rect`.
  Its `children` are its parts, in order: the `Text` of the directory,
  the `List` of rows, the `TextField` `Name` in mode `save`, and the
  `Button` of its action. Each row is a `Button`, with the action
  `navigate` for a directory's and none for a file's, whose
  accessibility description is `directory` or `file`, and a file's row
  has `checked`. Each part has the chooser's `id`.
- `open`: a `Modal`'s state, `true` or `false`. Its `rect` is its
  trigger's, and its `children` are its trigger and then its content,
  which has rects only while it is open. `dialog` and `close` are where
  the last frame drew the open dialog and its close button. A closed
  `Modal` has neither.
- `text`: a Text's or a Button's text, or a field's, a `CheckBox`'s, a
  `Slider`'s, a `ChoicePicker`'s or a `DateTimeInput`'s label. A Text's is
  its plain text, without the marks of its Markdown (ui.md §7).
- `runs`: a Text's text in runs of one style, when it has a mark (B12).
  Each run has `text`, and `bold`, `italic` and `code` when they are
  true. A Text with no mark has no `runs`.
- `caret` and `selection`: a `TextField`'s caret, and its selection
  with `start` and `end`, when it has one. Each is a character offset
  into `value` (B34). An obscured field has them too: they count its
  dots. A field that the user did not edit or move in has its caret at
  the end.
- `value`: a field's value. Dots for an obscured field (§6). For a
  `number` field, the text that the user typed, also when it is no
  number. `invalid` is `true` while that text is no number: the field
  has its error edge and does not write the text (ui.md §7).
- `checks`: the failed checks of a component's `@checks`, in order,
  each with its `message` and its `severity` (ui.md §7, "A check").
  `invalid` is `true` when one of severity `error` failed, and a
  `Button` then has `enabled` `false`.
- `obscured`, `revealed` (its eye shows the text), `selected` (the
  keyboard selection is on it), `editing` (a field that the keys type
  into: a selected field outside a `List`, or a field in a `List`'s row
  after Enter, Tab or a click; a field selected on its row only is
  `selected` and not `editing`, B35), `enabled`, `action` (a Button's).
- `rect`: where the last frame drew it, for a component that takes a
  press or a click, and for a `ProgressBar`'s track.
- `accessibility`: A2UI's `label`, `description`, `live` and `hidden`.
  moseygui derives the label from what the component shows. The owner's
  `@accessibility` replaces the label and the description that it
  gives, and sets `live` and `hidden` [D: Dan, 2026-12-30, B36].
- `placeholder`: a `TextField`'s placeholder, the text in its empty
  field [D: Dan, 2026-12-30, B36]. With one, the label shows above the field.
- `children`.

An obscured TextField has one child, its eye, with the id `FIELD.eye`.

The tree has the data that AT-SPI needs: roles from `kind`, names
from `accessibility`, states from `focus`, `selected`, `enabled`,
`revealed`, `checked` and `invalid` (`invalid-entry`), descriptions
from `accessibility` and then the messages of `checks`, and extents
from `rect`. A `ChoicePicker` is a
list box, and each of its `choices` is a radio button, or a check box
when the user can choose many, whose action is a click at its centre.
A `Tabs` is a page tab list, and each of its `tabs` is a page tab,
selected when it is active, that holds its tab's content; its action
is a click at the title's centre. A `Modal` is a panel that holds its
trigger, with an action that opens it while it is closed. While it is
open, a modal dialog follows the trigger, with a push button "Close"
first, whose action is a press on the `Modal`, then the content. A
closed `Modal`'s content is not there. A `DateTimeInput` is a date
editor whose text is its `value`, `invalid-entry` while `invalid`. Its
children are a push button for each arrow, then one for each day,
named by its date (`2026-12-29`), selected when it is `chosen`,
sensitive only when `enabled`, and whose action is a click at its
centre. A `ColorPicker` is a colour chooser named by its label, whose
description is its `value`, `invalid-entry` while `invalid`, and whose
children are its parts. A `FileChooser` is a file chooser named by its
directory, multi-selectable while `multiple`, whose children are its
parts; a file's row is a push button that is checkable, and checked
while it is chosen. The AT-SPI bridge builds its objects from this tree (`accessibility.md`).

## 6. Obscured values

The driver never gives the text of an obscured TextField:

- The tree shows one dot for each character, also when the eye shows
  the text to the user. `revealed` says that the eye is open.
- `screenshot` gives the window as the user sees it, also while an eye
  shows the text. A guard there would stop only an accident, not an
  attack: any program of the user's can read the screen without the
  driver, for example with `grim` [D: Dan, 2026-12-23].
- The event log does not hold the text. moseygui never logs it.
  While a surface has the focus, a key's line is only its type,
  `key.Event`. Text from the input method is only `key.EditEvent`
  [D: Claude, 2026-12-26].

The driver can type into the field, press its eye and press OK (§1).

## 7. Events

The event log is the list of lines that moseygui writes about what it
does: keys, focus, surfaces, the bar, presses. Each line has a seq,
from 1. The driver keeps the newest 16384 lines [D: Claude,
2026-12-23]. A reader that connects late gets each line that is still
kept.

`events` gives one JSON object a line:

- `{"seq":N,"line":"..."}` for each line from `from`.
- `{"lost":N}` when N lines before it are not kept now.
- `{"screen":["..."]}` for each new screen, with `"screens":true`.

The stream ends when moseygui ends, after the last line. A reader that
cannot keep up loses the oldest lines, and gets `lost`.

The lines are for people and tests. Their text can change in any
release.

No line holds a character that the user typed. A typed key can be part
of a password: in an obscured TextField (§6), or in the terminal while a
program has echo off. So a key line for the terminal names a character
key as `[char]`, and it names other keys, such as Return, Escape or an
arrow. A line for text from the input method is only `key.EditEvent`
[D: Claude, 2026-12-26].

## 8. How an act is done

Gio has no way to put an event into a window's queue. So each act
calls the handler that the real event reaches [D: Claude, 2026-12-23:
no patch to the Gio fork]:

- `type` and `key` go to the window's key handler, as key events and
  edit events.
- `click`, `scroll` and `drag` hit-test the rects of the last frame,
  and call the press, the eye, the field, the list or the terminal's
  pointer handler. A click and a drag on a field call the field's own
  press and drag handlers, which a real pointer calls.
- `press` and `focus` call the same press and focus code as a click
  and Tab.

Thus the driver can do nothing that the user cannot do. An act runs at
the start of the window's next frame, and the reply comes when it is
done. A read runs at the end of a frame. Each waits up to 5 s for the
frame.

A request that the driver refuses calls nothing. The fuzz target
`FuzzRequest` checks that: a refused line gets one error reply, and no
read or act.

The driver does not test Wayland itself: the compositor's keyboard
focus, the clipboard and the real pointer. The harness tests them with
`wtype`, `wl-copy` and `HARNESS_POINTER`.
