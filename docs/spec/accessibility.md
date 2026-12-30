# moseygui and screen readers (AT-SPI)

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Owner: **gui** slice. Packages:

- `internal/gui/atspi`: the model. It makes the objects from the
  driver's tree, answers each method call, and gives the events of each
  change. It has no D-Bus in it, so `mise run check` tests and fuzzes it.
- `cmd/moseygui/internal/atspibus`: the bus. It finds the bus, embeds
  the application with the registry, sends each call to the model, does
  the acts, and sends the events. It uses godbus, in moseygui's module
  only, so the static `mosey` does not link it.
- `cmd/moseygui/a11y.go`, `a11y_linux.go`: each window gives its tree
  at the end of a frame, and the bridge starts and stops.

On Linux, moseygui gives its windows to screen readers, such as Orca,
through AT-SPI 2 on D-Bus [D: Dan, 2026-12-27, option a]. A screen
reader reads the windows, hears the changes and presses the buttons.

## 1. One tree for the driver and the screen reader

The objects come from the driver's view tree (`driver.md` §5). That tree
holds the roles, names, states and extents, from A2UI's `accessibility`
attributes. So the work is done once, for both.

| Tree | AT-SPI object | Role | Notes |
|---|---|---|---|
| the process | the application | application | name `moseygui`, toolkit `mosey` |
| a window | a child of the application | frame | name: the window's title; `active` when it has the keyboard |
| the title bar | a panel, then a label | panel, label | name and text: the bar's facts in words (§3) |
| a window button | in the bar's panel | button | action `click` |
| the terminal | in the window | terminal | name and description (§3); text: the rows that it draws (§4.1) |
| a surface | a panel | panel | name: the frame's facts in words (`Frame.Spoken`) |
| the surface's frame | the panel's first child | label | text: the frame's facts in words |
| `Text` | | label | text: the `Text`'s text |
| `Button` | | button | name: its label's text; action `click`; no children |
| `TextField` | | entry, or password text when obscured | text: its value; editable; a placeholder is the attribute `placeholder-text`, and the description when the owner gives none, as GTK 4 gives it [D: Dan, 2026-12-30, B36] |
| an obscured field's eye | the field's child | toggle button | `checked` while the eye shows the text |
| `List` | | list | |
| other components | | the catalog's role, else panel | for example check box, separator, image |

- A component's name is its `accessibility` label, else its text. Its
  description is the `accessibility` description. The owner's
  `@accessibility` gives them: a label or a description that it gives
  replaces the one that moseygui derives [D: Dan, 2026-12-30, B36].
- A component with `accessibility` `hidden` is not there, with all that
  is in it.
- A `live` region (`polite` or `assertive`) has the attributes `live`
  and `container-live`.
- Only one object is `focused`: the selection of the surface that has
  the keys, else that surface, else the terminal, in the window that has
  the keyboard. A field in a `List`'s row is its own object, an entry
  or a date editor, and the row's selection focuses it (B35).
  `GrabFocus` on it puts the keys in the field, as a click does.
- Extents are in the window's pixels. Wayland does not tell a window
  where it is on the screen, so screen coordinates are the window's.
  An object with no rect of its own takes its children's, else its
  parent's: a screen reader skips an object of no size.
- An object's path is `/org/a11y/atspi/accessible/N`. N stays while the
  node stays, and is never used again.
- Each string is valid UTF-8 with no NUL. A bus drops a connection that
  sends other text.

## 2. On and off

[D: Claude, 2026-12-27] The bridge follows Qt's rule:

- With `AT_SPI_BUS_ADDRESS` set, the bridge is on at once, on that bus.
- Else moseygui reads `IsEnabled` and `ScreenReaderEnabled` of
  `org.a11y.Status` on the session bus (`org.a11y.Bus`, at
  `/org/a11y/bus`). The bridge is on while one of them is true. It
  follows each change.
- With no session bus, or no `org.a11y.Bus` on it, the bridge is off.

GTK 4 connects always, and Qt only on request. moseygui follows Qt,
because a bridge that no screen reader reads costs work at each frame
for nothing. Orca sets `ScreenReaderEnabled` when it starts, and the
desktop's accessibility setting sets `IsEnabled`.

Only `cmd/moseygui/main.go` reads `AT_SPI_BUS_ADDRESS`, through
`internal/gui/guienv`.

When the bridge starts, it gets the bus's address from `GetAddress`,
connects, and embeds the application with the registry
(`org.a11y.atspi.Socket.Embed`). Then each window draws a frame and gives
its tree. A window gives its tree at most each 100 ms [D: Claude]; a
frame inside that time asks for one more frame at its end, so the last
change always goes.

## 3. The trust facts as text

The frame and the title bar show security facts: the trust colour, the
hop chain, the marks (`ui.md` §13). A screen reader user must get the
same facts. So:

- A surface's panel has the name `Frame.Spoken`. A screen reader says
  it when the focus goes into the surface.
- The panel's first child is a label with the same text.
- The title bar's facts come from the typed fields of the driver's
  `bar` (`driver.md` §5), never from the drawn text
  [D: Dan, 2026-12-28]. In words, they are the kind, each hop once with
  its role and claim words, the directory, the app, the title and the
  program's mark. For example: `remote: dan-desktop › server (claim),
  claude, Fix the bar`. They are the bar's panel's name and its label's
  text, for flat review.
- **The terminal's name** is `<app> on <host>`, for example
  `claude on server` [D: Dan, 2026-12-28]. The app is the program status
  `app` word as the program sends it, with no table of display names
  [D: Dan, 2026-12-28]. With no program status, the app is
  `Terminal` [D: Claude]. The host is the last hop of the chain: the
  host that the keys go to, a claim included. The name never has the
  whole chain.
- When the bar is red for root, the name ends with ` as root`, for
  example `claude on server as root` [D: Dan, 2026-12-28]. It is the
  same root fact as the red bar: the measured root mark, or else a
  nested client's root claim (`screen.md` §8.8).
- **The terminal's description** is the program's title (OSC 2). It
  does not say the chain again.

## 4. Interfaces

| Interface | Members |
|---|---|
| `org.a11y.atspi.Accessible` | properties `Name`, `Description`, `Parent`, `ChildCount`, `Locale`, `AccessibleId`, `HelpText`; `GetChildAtIndex`, `GetChildren`, `GetIndexInParent`, `GetRelationSet` (empty), `GetRole`, `GetRoleName`, `GetLocalizedRoleName`, `GetState`, `GetAttributes`, `GetApplication`, `GetInterfaces` |
| `org.a11y.atspi.Application` (the root) | properties `ToolkitName`, `Version`, `AtspiVersion`, `Id` (the registry sets it); `GetLocale` |
| `org.a11y.atspi.Component` (each object but the root) | `Contains`, `GetAccessibleAtPoint`, `GetExtents`, `GetPosition`, `GetSize`, `GetLayer`, `GetMDIZOrder`, `GrabFocus`, `GetAlpha` |
| `org.a11y.atspi.Action` (buttons, window buttons, eyes) | property `NActions` (1); `GetName`, `GetLocalizedName`, `GetDescription`, `GetKeyBinding`, `GetActions`, `DoAction` |
| `org.a11y.atspi.Text` (labels, fields, the terminal) | properties `CharacterCount`, `CaretOffset`; `GetText`, `GetCharacterAtOffset`, `GetStringAtOffset`, `GetTextAtOffset`, `GetTextBeforeOffset`, `GetTextAfterOffset`, `GetNSelections`, `GetSelection`, `GetAttributes`, `GetAttributeValue`, `GetDefaultAttributes`, `GetDefaultAttributeSet`, `GetCharacterExtents`, `GetRangeExtents`, `GetOffsetAtPoint` |
| `org.a11y.atspi.Cache` (at `/org/a11y/atspi/cache`) | `GetItems`: no items, so a screen reader asks each object |
| `org.freedesktop.DBus.Properties` | `Get`, `GetAll`, `Set` (only the application's `Id`) |

- Text offsets count characters, not bytes. Each offset is held inside
  the text.
- A word is a run of characters with the spaces after it. A sentence is
  a line.
- `CaretOffset` is a field's caret (B34 of
  `docs/plans/base-catalog-and-themes.md`), from the tree's `caret`
  (`driver.md` §5), and -1 for a label. A field with no caret in the
  tree has it at the end of its text. The offset is held to the text.
- For a label or a field, `GetCharacterExtents` and `GetRangeExtents`
  give the whole object's extents, and `GetOffsetAtPoint` gives -1.
- A field has at most one selection, from the tree's `selection`.
  `GetNSelections` gives 1 while it has one, else 0. `GetSelection` 0
  gives its start and end; any other number gives 0, 0. A label and
  the terminal have no selection. Text attributes are none.

### 4.1 The terminal's text

The terminal's Text interface follows VTE, the terminal that Orca's
terminal script reads [D: Dan, 2026-12-28]:

- The text is the rows that the window draws, top first. Each row is in
  the text, an empty row too. When the view is scrolled back, the rows
  are the history's rows that show.
- **A line feed comes only where the line ended** [D: Dan, 2026-12-28].
  A row that the program's text soft-wrapped into the next row joins
  it with no line feed. VTE, Windows Terminal, iTerm2 and Konsole do
  this. The screen state says how each row ends (`screen.md` §2.1,
  WRAP). The last row has no line feed after it, soft-wrapped or not. A
  first row that carries on a line from above the view is not special.
  A row before a marker of lines not shown ends with a line feed.
- A row that ends hard loses its trailing blanks. A soft-wrapped row
  keeps all its cells, as the program wrote them, but the last cell of
  a padded row: the padding that a wide character left when it did not
  fit [D: Dan, 2026-12-28, as VTE]. The cursor's row keeps the blanks
  before the cursor, so the caret is in the text.
- **A line is one drawn row** [D: Dan, 2026-12-28], as in VTE, Windows
  Terminal and iTerm2. `GetStringAtOffset` and `GetTextAtOffset` at
  `LINE` give the row that holds the offset. The model keeps where
  each row starts, as VTE keeps its line breaks, because a soft wrap
  has no line feed to find. A sentence and a paragraph are a line here
  too.
- An offset counts characters (Unicode code points). A wide character
  is one character. The cell that it covers on its right adds nothing.
- **Local echo's predictions are in the text**, as the window draws them
  [D: Dan, 2026-12-28]. Under echo off nothing is predicted
  (`prediction.md`), so a password that the user types at a prompt does
  not get into the text. Only what the program echoes gets in, as on
  the screen.
- `CaretOffset` is the cursor's place. When the cursor is not in the
  view, the caret is the end of the text [D: Claude].
- `GetCharacterExtents` gives the character's cells in the window's
  pixels. Each row has one y. `GetRangeExtents` gives the union of the
  range's characters. `GetOffsetAtPoint` gives the character at the
  point, else the end of the row at that y, else -1 outside the
  terminal. Past the end of a soft-wrapped row it gives the row's last
  character, because the offset after it is on the next row
  [D: Claude]. The rows do not follow the sub-row offset of a scroll
  [D: Claude].
- The alternate screen is not a special case. There is no
  `EditableText` (§6).

When the terminal has the keyboard, it is the `focused` object (§1).
Orca's terminal script reads only the object that has the focus.

## 5. Events

Each event is a signal from the object, with the body `(siiva{sv})`:
the detail, two numbers, the data and no properties.

| Signal | When |
|---|---|
| `Event.Object.ChildrenChanged` `add` / `remove` | a window, a surface or a component comes or goes. Number: the index. Data: the child. |
| `Event.Object.PropertyChange` `accessible-name` / `accessible-description` | a name or a description changes. Data: the new text. |
| `Event.Object.TextChanged` `delete` / `insert` | a label's, a field's or the terminal's text changes. Numbers: the offset and the length in characters. Data: the text that went or came. |
| `Event.Object.TextCaretMoved` | the terminal's caret or a field's caret moves. Number: the new offset. |
| `Event.Object.TextSelectionChanged` | a field's selection changes, as GTK's entry sends it. |
| `Event.Object.StateChanged` `focused`, `active`, `checked`, `showing`, ... | a state changes. Number: 1 or 0. |
| `Event.Window.Activate` / `Deactivate` | a window gets or loses the keyboard. |

The focus that leaves comes before the focus that arrives, so a screen
reader hears where the focus went.

For each change of a text there is at most one `delete` and then at
most one `insert`, as VTE sends them. The offset of the `insert` is in
the text after the `delete`. A reader that does them on the old text
has the new text. Then, for the terminal and for a field,
`TextCaretMoved` comes, only when the caret moved, and for a field
`TextSelectionChanged`, only when its selection changed.

The model finds the terminal's change in one of two ways. It sends the
way that moves fewer characters [D: Claude, as Ghostty does]:

- the text between the common start and the common end of the old and
  the new text: what went, then what came;
- when rows scrolled off the top (the view's top row number grew), a
  delete of those rows from the top, by the row table, so a
  soft-wrapped row goes whole, and an insert of what came. This
  is only the new output, so a screen reader does not say the whole
  screen again for each line that scrolls. The model uses this way
  only when the rows that stayed did not change.

The events go at most once for each tree that a window gives (§2), so
at most each 100 ms, and only while the bridge is on.

## 6. Acts and authority

A call can act: `Action.DoAction` presses a button, a window button or
an eye, and `Component.GrabFocus` gives the focus to a field, a surface
or the terminal. Each act is a driver request (`driver.md` §4). It goes
through the handler that a click reaches, at the start of the window's
next frame (`driver.md` §8). So a screen reader can do nothing that the
user cannot. `DoAction` gives false when the window refused the act.

At most 4 acts wait for a frame at a time [D: Claude]. Each act waits
up to 5 s, and godbus gives each call a goroutine of its own. An act
past the bound gives false.

[D: Claude, 2026-12-27] moseygui has no `EditableText` interface. A
screen reader user types with the keyboard, as each user does, and Orca
reads the text that changes. Typing from the bus would be a new way to
put text into a field, also an obscured one, and the driver already
gives a program that way (`driver.md` §4). So the acts from the bus are
only what a click does.

Dan decided that the driver has full authority (`driver.md` §1). An
AT-SPI client runs as the user too. It can press Yes on the copy
question and OK on the passphrase question, as a screen reader user
must. `threat-model.md` §4.19 records it.

## 7. Obscured values

An obscured `TextField` has the role password text. Its text is one dot
for each character, also while its eye shows the text. The model makes
the dots again from the tree's value, so the secret does not reach the
bus even if the tree had it. The events of a change give dots. The dots
tell the length, as the screen does.

## 8. Hostile calls

Any process on the accessibility bus can call any object. The model
checks each call in full before it reads or does anything:

- the object, the interface and the member: else `UnknownObject`,
  `UnknownInterface` or `UnknownMethod`;
- the signature, before godbus stores an argument, and each argument's
  type: else `InvalidArgs`;
- each index, coordinate type, boundary and granularity: else
  `InvalidArgs`.

A refused call changes nothing and does no act. The only state that a
call changes is the application's `Id`.

`FuzzCall` sends any call; `FuzzTree` builds the objects from any tree;
`FuzzTerminalText` shows the terminal any two screens, with rows that
end hard, soft-wrapped or padded, replays the events on the first text,
gets the second, and sends the Text calls with any offset and point
(`internal/gui/atspi`).

## 9. Tests

- `internal/gui/atspi`: the objects, the trust facts as text, the dots,
  the acts, the refused calls, the events, and the text boundaries.
  For the terminal: the rows and the line feeds, the soft wraps with
  no line feed, a line as one drawn row across a wrap, the points on
  both rows of a wrapped line, a padded row, a wrap at the last row, a
  first row that carries on, the trailing blanks and the cursor's row,
  wide characters, the extents and the points, the
  caret event only on a change, the scroll and the common start and
  end, and a password typed under echo off, which never gets into the
  text.
- `cmd/moseygui/internal/atspibus`: the bridge on a fake bus with a fake
  registry and a reader, all godbus connections. The fake bus follows
  gokit's `dbustest`, and adds the routing between clients. The tests
  check the embed, the tree as a reader walks it, `DoAction` through the
  window, the events, the refused calls, the bound on the acts, and the
  status on the session bus. `mise run test` runs them.
- `scripts/gui-a11y.sh`: in the headless harness, a private accessibility
  bus (`dbus-daemon`) and registry (`at-spi2-registryd`), and pyatspi,
  which is libatspi, Orca's library. It reads the hosts list of
  `moseygui -list`, checks the frame's facts as text, and presses the
  localhost row with `DoAction`. The sessions list then opens. It also
  reads the terminal's name and the bar's facts for a session on this
  machine and for one that a hand-up put on top (path A and path B of
  `jump.md` §14.1). Each names each host once. In the session on this
  machine, it types `echo hello`. Then it checks that the
  `text-changed` events come, that the text holds the output line, that
  the caret is after the new prompt, and that the terminal is the
  focused object. CI's gui job runs it.

## 10. Not yet

- Each character's place in a label or a field.
- Selections in a label or the terminal, and text attributes.
- macOS and Windows, which have accessibility APIs of their own.
