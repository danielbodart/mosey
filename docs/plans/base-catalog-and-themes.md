# The base catalog, galley coverage and theme tokens: plan

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Written on 2026-12-26, from a design session with Dan. §2 lists what Dan
decided. Do not reopen it without asking Dan. Decisions marked "open"
are the first choice, not a lock.

---

## 1. Goal

Dan, 2026-12-23: "add all of the rest of the A2UI components ... that's
kind of like the base set, and then I also want to make sure that we
support all of galley's/zenity components as well ... this should give
us a kind of good base foundation".

On themes: "make sure that what we've been building with the theme side
of things could actually be used to ... support the native look and
feel ... I am actually totally fine for this first version ... to still
just be one look and feel everywhere ... I just wanna make sure that we
don't do anything that precludes us".

The work has three parts:

1. **The catalog** becomes the A2UI v1.0 basic catalog, plus the mosey
   components that galley needs (§3).
2. **The theme** holds every drawing value as a token, so a later native
   look is a theme and not a rewrite (§4).
3. **Notifications** from the terminal and from the UI become OS
   notifications on the client (§5).

## 2. Decisions

| # | Decision | Why |
|---|---|---|
| B1 | **The catalog is the full A2UI v1.0 basic catalog** (Dan, 2026-12-26). This amends the G20 and `ui.md` §7 rule "the catalog grows only when a real surface needs a component". `Video` and `AudioPlayer` wait. | A full base set lets an owner build any surface without a catalog change each time. That is the "AI-native" aim of G20. |
| B2 | **`Image` takes a `data:` URL only**, PNG or JPEG, with bounds on the bytes and the pixels (§3.5). moseygui fetches nothing. **Open:** URLs can come later, with `Video` and `AudioPlayer`. | A fetch lets a remote program make the local machine connect to any host. An owner that wants a web image fetches it and sends the bytes. |
| B3 | **mosey's own named components:** `ColorPicker`, `ProgressBar`, `FileChooser` and `Notification` (Dan: "make all of them named components in the catalogue"). The renderer builds each one from existing parts. | galley's colour selection, progress, file selection and notification have no A2UI component. One named component carries one checked value. |
| B4 | **`FileChooser` shows remote files only.** The owner fills the list for each directory. moseygui never reads a local file for it. | A remote program must never see local files (D16). |
| B5 | **galley translates; mosey covers.** galley keeps its zenity support. The galley rewrite replaces its GJS renderer with mosey's UI components, and galley turns its own wire kinds into A2UI. mosey parses no zenity arguments. mosey's catalog must cover every galley kind (§6). mosey never depends on galley (`ui.md` §3.4). | Dan, 2026-12-26: galley "already supports zenity ... its rendering engine is going to change from using the JS engine to something that's more portable". |
| B6 | **A `Modal` draws inside its own surface's panel**, within its frame. **Open:** a child surface with its own frame can come later. | A modal over the whole window could cover or fake another surface's frame (§13). |
| B7 | **`Tabs` is a normal content component.** The G11 rule "No built-in tabs" goes. The desktop default stays one session in each native window. | Dan: the rule was "my personal preference around using window managers" (PaperWM). It must not stop a client of the library. |
| B8 | **Function calls by name to a fixed local set are allowed.** Code never crosses the wire. `@checks` and `@call` name a function from the set beside the catalog. | Dan: "I don't want function calls going across the wire ... if we've got a fixed set of functions ... next to the catalogue then that's totally fine". |
| B9 | **The function set is the full A2UI basic set:** `required`, `regex`, `length`, `numeric`, `email`, `and`, `or`, `not`, `formatString`, `formatNumber`, `formatCurrency`, `formatDate`, `pluralize` and `openUrl`. `TextField.validationRegexp` too. | It matches B1. galley's calendar needs a date format. `openUrl` follows the link policy that exists. |
| B10 | **The format functions use `golang.org/x/text`.** Measure the growth of `moseygui` first. Tell Dan the number before it lands. `formatDate` is our own code, with English month names in v1. | AGENTS.md prefers `golang.org/x/*`. Plural rules and currencies are hard to get right by hand. |
| B11 | **`Icon`: Material Symbols as the built-in set**, as embedded path data, with the Apache 2.0 licence file in a release. `svgPath` is supported. | No font and no new Go dependency. A native look can swap the set later. |
| B12 | **`Text` takes a fixed Markdown subset:** bold, italic and inline code, with our own parser. Link syntax shows as plain text, exactly as written, so no URL hides behind a label. A link is a `Button` with `openUrl`. (Amended 2026-12-27: A2UI v1.0 Text Markdown has "no HTML, images, or links".) | It covers galley and most owners with no new dependency. mosey's `title` gives a heading, and `List` gives lists. |
| B13 | **`MaxKeyEvent` becomes 16 KiB.** A `longText` field has its own bound of 8 KiB. A one-line field keeps 1024 B. `MaxPendingInput` is derived again. | An editable `text-info` and a multi-line form field do not fit in 4 KiB. |
| B14 | **v1 keeps one look everywhere**, direction B ("Shell"). G6 stays. Nothing may block a later native look: GNOME, Windows 11, macOS 26 or Material 3 (§4.4). | Dan: "fine for this first version ... to still just be one look and feel everywhere". |
| B15 | **Every drawing constant becomes a theme token**, now. This includes the title bar, the white bar, the status marks and the frame. `ui.md` §7.2 is amended. | A native look needs these values most, the title bar first of all. |
| B16 | **The trust colours go in a `trust.*` group of the same `theme.json`.** There is no second file. The parser has no check that the trust colours stay different. | A second file in the same directory with the same owner is theatre. The real boundary: the catalog, the theme and the functions are defined on the client, and a remote owner sends only data, never a colour. |
| B17 | **Notifications: OSC 9 and OSC 777, plus the A2UI `Notification` component.** The title and body of OSC 99 show too, because tuios gives them to the same callback. OSC 99 buttons, replies and OSC 9;4 are not supported. | Dan: "whatever is supported by most other terminals we should support as well". |
| B18 | **The same level as other terminals, with no extra rules.** There is no host prefix, no rate limit and no rule for the focus. The text is pure data: it never goes into a shell, a helper command line or markup. A click raises the window that owns the notification. A notification never takes the focus by itself. | Dan: "no extra rules ... if you click the notification ... the Galley window pops up. We need that same behaviour". The pure-data rule removes the cause of kitty's CVE-2022-41322. |
| B19 | **Terminal notifications travel as a numbered log in the screen state**, as history does (`screen.md` §2.5). After an outage, each one arrives once, in order. `MaxNotifications` = 100, `MaxNotifyText` = 2048 B. | State sync must not lose an event that other terminals show. |
| B20 | **A new client shows no old notifications.** It shows only the ones that come after it attaches. A resumed client shows each missed one. | 100 old notifications on each attach are noise. A notification seen on another machine must not show twice. |
| B21 | **Any owner can ask moseygui to show a surface and give it the focus** (`moseyPresent`). A local owner with a valid activation token raises the surface. A remote owner gets "is ready" or the urgency mark. | Dan: "is ready is perfect". galley's Super+Enter needs the request. |
| B22 | **Gio fork patch: `xdg_activation_v1`**, with two parts: activate a window with a token, and ask for attention with no token. The attention part is done: G14 (14), `system.ActionRequestAttention` (`terminal.md` §1.6). The activation with a token is still to do, on the same binding. Upstream Gio may refuse it because an agent wrote it. The fork carries it either way. | The click on a notification, Super+Enter and "is ready" all need it. |
| B23 | **A literal argument of a call is a string, a number or a boolean.** A binding or a nested call can still give an array or an object. Revisit this rule when a real use case needs a literal array or object. | None of the 14 functions needs one. The rule keeps a call within the depth bound of a line. Dan, 2026-12-27. |
| B24 | **An action context can hold a call**, as A2UI v1.0 allows (`DynamicValue`). moseygui runs it at the press and sends the result as a plain value. It comes with the evaluator, with the same bounds as other calls and strings. | Valid A2UI must work. No code crosses the wire. Dan, 2026-12-27. |
| B25 | **moseygui supports two catalogs:** the A2UI v1.0 basic catalog (`https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json`) and mosey's catalog (`https://github.com/danielbodart/mosey/catalog/v1`). mosey's catalog restates the basic components and functions, plus mosey's own (`Terminal`, `Surfaces`, `ColorPicker`, `ProgressBar`, `FileChooser`, `Notification`). §3.7 gives the rules. | Dan: "if the catalogue ID points to ... an official catalogue Id and we've implemented that then it should be accepted". A2UI v1.0 lets one surface mix catalogs, and a custom catalog restates the basic one. |
| B26 | **moseygui advertises the basic id now**, with `Video` and `AudioPlayer` still held back (B1). Each of the two is refused with a clear error until we revisit it. | A document that uses no video or audio works today. Dan, 2026-12-27. |
| B27 | **`@index` comes with the `List` template evaluator.** It is a core A2UI v1.0 system function, not a basic-catalog function. | Valid A2UI must work. |
| B28 | **A context value can reference an edit of the same event.** When a context binding resolves to bytes equal to an edit at the same path, the client sends a reference (the path) in place of the value. proto expands it into the owner's JSON line, so the owner sees no change. Each edit is referenced at most once per event. A reference to a path that is not in the edits refuses the whole event. It is an addition in the current protocol number. | One press must not carry a value twice. A form of many fields roughly halves in size, and a full 8 KiB longText value fits in `MaxKeyEvent` (16 KiB). The two rules stop amplification and keep the owner's view exact. Dan, 2026-12-27. |
| B29 | **The UI socket sends a capabilities line first**, when an owner connects: `{"a2uiRendererCapabilities":{"1.0":{"supportedCatalogIds":[mosey's id, the basic id]}}}`, the schema's form under its own name (Dan, 2026-12-28), in the A2UI schema (`renderer_capabilities.json`). The list comes from the server's catalog table. It is an addition in the current protocol number. Check first that every owner of today accepts or skips the line. | A general A2UI library can choose a catalog itself, as A2UI intends. The list is honest: it leaves out what mosey does not support. Dan, 2026-12-27. |
| B30 | **`Text` gets no `h1` to `h5`.** A heading uses mosey's `title`. | A2UI v1.0 has only `caption` and `body`; `h1` to `h5` are v0.9 only. Dan, 2026-12-27. |
| B31 | **Only a string edit can be referenced (B28).** A boolean, a number, a list or an object goes as a literal. | A reference adds its string once more to the owner's line, at most 2 B of JSON for each byte. A value of small elements takes up to 6 B, and the longest line would pass `MaxOutQueue`. Only text fields carry large values, so nothing useful is lost. Dan, 2026-12-28. |
| B32 | **The default of `align` is `stretch`, as in A2UI v1.0.** mosey's own surfaces (hosts, consent, passphrase) set `align` explicitly, so that their look does not change. A GUI harness check confirms the look. | A valid A2UI document must look as A2UI says. mosey's own surfaces are our own code. Dan, 2026-12-28. |
| B33 | **A `List` scrolls to the focus inside a tall row**, not only to the row's top. Each row reports where its focus is. A picker inside a `List` then keeps its focused option in view, and so does any other tall row, for example a `longText` field or a `Column` of fields. | A picker in a `List` gets unbounded height, so it does not scroll itself. GTK and the web scroll to the focused widget, not to its container. Dan, 2026-12-29. |
| B34 | **Every text field has a full caret**, one-line and `longText` alike: the arrows, Home, End, a click and a drag move the caret or select text; Delete works after the caret; copy and cut work on a selection. One edit model serves both kinds of field. The caret is our own code in `secret.Entry` and `fieldedit`, not Gio's `widget.Editor` (Dan, 2026-12-29): the editor breaks the wipe of an obscured field (a growable buffer, string text, an undo history of strings, and a masked copy that copies the real text), the driver's single key path and the key log, and the whole-or-nothing paste. No IME and no undo in v1. | Typing only at the end makes an editable `text-info` (galley) hard to change, and A2UI's renderers use the platform's text box, which has a caret. Dan, 2026-12-29. |
| B35 | **A field inside a `List` is a row stop, as in the WAI-ARIA grid pattern.** Up and Down move between rows. When the selected row holds a field (a `TextField`, a `DateTimeInput`, or a `ColorPicker`'s hex field), Tab or Enter goes into the field, and every key then belongs to it. Esc or Tab comes back out to the row. Tab on a row with no field leaves the `List`, as now. A click on a field goes into it. | Today a field in a `List` is not a stop, so nobody can type in it, and zenity's `--list --editable` needs it. The `List` stays one stop, so Tab passes a long list at once. Dan, 2026-12-29. |
| B36 | **mosey follows A2UI v1.0 for five rules that agents added and that refused valid documents.** R1: `TextField` takes `placeholder` and shows it in the empty field. R2: `@accessibility` is accepted, and its label and description go to AT-SPI. R3: `@metadata` is accepted and ignored. R4: an event's `userMessage` is resolved at the press and sent to the owner. R5: an id is any string, with a length bound and no control characters, in place of the S13 subset of UAX #31. Every place that shows or logs an id escapes it. The rule from B25 applies: a valid A2UI document must work. Dan, 2026-12-30. |
| B37 | **A paste into a `longText` field changes each lone CR and each CR LF to LF**, as HTML does for a `textarea`. The rest of the whole-or-nothing rule stays: a paste that is too long is still refused. A one-line field keeps its rule for line breaks. Dan, 2026-12-30 (review R11). |
| B38 | **`formatCurrency` with a bad currency code shows the code as text beside the number**, as A2UI's conformance examples do (`INVALID-CURRENCY 1,234.56`). This covers a code that is not 3 letters and a code of 3 letters that ISO 4217 does not list. The code is plain text with the length bound of any string. It is not changed to `XXX`, because `¤` would hide the owner's mistake. Dan, 2026-12-30 (review of step 17). |
| B39 | **`formatCurrency` puts the symbol where the locale puts it**, from a small table of CLDR currency patterns (for example `#,##0.00 ¤` for de), held in mosey as data under the Unicode licence. A locale that the table does not list falls back to the symbol first. The fuzz target and the conformance tests compare the place of the symbol too. Dan, 2027-01-02 (review of step 17). |
| B40 | **A call that fails in an action context drops the press, and the client sends the owner an `INVALID_FUNCTION_CALL` error that names the call.** The owner gets either the action with every value correct, or the error: one meaning for each result, as a result or an exception. A failed value never becomes null, because null can be a valid value. Dan, 2027-01-02 (review of step 16). |
| B41 | **When the locale variables are empty, `main` asks the OS for the user's locale** as a host fact: on macOS the system settings (for example `CFLocaleCopyCurrent`, one cgo call in `moseygui`), on Windows `GetUserDefaultLocaleName`. The variables still win when they are set. Dan, 2027-01-02 (review of step 16). |
| B42 | **Every `TextField` shows its label above the field, and the placeholder inside the empty field.** The label never goes away, with or without a placeholder. This replaces the two agent rules (a label inside the empty field, and a label above only with a placeholder). Dan, 2027-01-02. |
| B43 | **The day grid of `DateTimeInput` starts on the first day of the week of the time locale's region**, from CLDR `weekData` (x/text, or a small table in mosey). A region that the table does not list falls back to Monday, as ISO 8601 says. The region comes from `LC_TIME` or from the OS (B41). Dan, 2027-01-02. |

The earlier rule "moseygui never sends desktop notifications"
(`gui-and-platforms.md` §3.1, 2026-12-05) goes. B17 to B20 replace it.

## 3. The catalog

### 3.1 The components

The codes 1 to 8 stay. The new codes follow. "Critical" means the
property that says what the component is for (`catalog.go`).

| Code | Component | Critical | Optional |
|---|---|---|---|
| 9 | `Image` | `url` | `description`, `fit`, `variant` |
| 10 | `Icon` | `name` (a name, an `svgPath` or a binding) | |
| 11 | `Card` | `child` | |
| 12 | `Tabs` | `tabs` | |
| 13 | `Modal` | `trigger`, `content` | |
| 14 | `Divider` | | `axis` |
| 15 | `CheckBox` | `label`, `value` | `checks` |
| 16 | `ChoicePicker` | `options`, `value` | `label`, `variant`, `displayStyle`, `filterable`, `checks` |
| 17 | `Slider` | `value`, `max` | `min`, `steps`, `label`, `checks` |
| 18 | `DateTimeInput` | `value` | `label`, `enableDate`, `enableTime`, `min`, `max`, `checks` |
| 19 | `ColorPicker` | `value` (`#rrggbb`) | `label` |
| 20 | `ProgressBar` | | `value` (0 to 1), `variant` (`determinate`, `indeterminate`) |
| 21 | `FileChooser` | `directory`, `entries`, `action` | `value`, `mode`, `multiple` |
| 22 | `Notification` | `title` | `body`, `action` |

- Codes 23 and 24 stay free for `Video` and `AudioPlayer`.
- `LocalOnly` stays on `Terminal` and `Surfaces` only.
- The existing components get the A2UI properties that they lack:
  - `Text`: no new variants. A2UI v1.0 has only `caption` and `body`; `h1` to `h5` are v0.9 only (B30). `title` and `chip` stay.
  - `Row` and `Column`: the `justify` values `spaceAround`, `spaceEvenly`
    and `stretch`, and `align`.
  - `List`: `direction` and `align`. `listStyle` is v0.9 only.
  - `TextField`: the variants `longText` and `number`, and
    `validationRegexp`, and `placeholder` (B36).
  - `Button`: `checks`.
- An enum value is carried by its index, so a new value is only
  appended. Where the A2UI default is not first, a new enum starts with
  the A2UI default. An unknown value reads as the first one
  (`versioning.md` §8.2 rule 5).

### 3.2 The property kinds

Literal numbers and booleans work today. These kinds are new. Each one
has a case in `catalog.go`, `json.go`, `wire.go` and `model.go`. The code
checks each count before it allocates memory.

| Kind | Holds | Used by |
|---|---|---|
| `KLitNumber`, `KLitBool` | a literal, no binding | `Slider` `min`/`steps`, `DateTimeInput` `enableDate` and `enableTime`, `ChoicePicker` `filterable` |
| `KStringList` | a list of strings, at most `MaxItems` | `ChoicePicker.value` |
| `KOptions` | `{label, value}` pairs, at most `MaxOptions` | `ChoicePicker.options`, `FileChooser.entries` |
| `KTabs` | `{title, child}` pairs, 1 to `MaxTabs` | `Tabs` |
| `KIcon` | a name index, an `svgPath` or a binding | `Icon` |
| `KImage` | `{mime, bytes}`, decoded from a literal `data:` URL | `Image.url` |
| `KChecks` | `{condition, message}` pairs, at most `MaxChecks` | `checks` |

`childIDs` also returns the children of `Tabs`.

### 3.3 Typed edits

- The write counts track paths only, so `writes.go` does not change.
  The rule "the owner's write at the path or a parent with a larger
  number wins" applies to every type.
- `fieldedit` learns four value types: bool, a finite number, a string
  list that is a subset of the option values, and a colour string.
  A text field keeps `secret.Entry`, so the wipe rule of §5.6 stays.
- The renderer writes only values that its control can make, for
  example a `Slider` value clamped to `min` and `max`.
- `MaxWrites` stays at 6. It counts the paths that the owner writes,
  not the inputs. A form that the owner writes at one path uses one
  count.

### 3.4 Functions and checks

- **The table.** A Go table `Functions` sits beside `Catalog`. Each entry
  has a name, a code, typed parameters and a return type.
  `CatalogJSON` writes it as the `functions` map of `catalog.json`. The
  sentence "There are no functions" in the catalog text goes.
- **The wire.** A function travels by its code. A dynamic value gets
  form 2, a call. An unknown form gives `ErrUnknown`, not "malformed",
  so a later build fails soft. An `Action` can be a call, A2UI's
  `functionCall` form. A2UI permits any function there; only `openUrl`
  does something. (Amended 2026-12-30: the plan said `openUrl` only, and
  A2UI's `Action` takes any `FunctionCall`.)
- **The checks.** One function, `checkCall`, runs for JSON and for the
  wire. It refuses:
  - a name or a code that is not in the table;
  - arguments that are not the declared set, or have the wrong type;
  - a call deeper than `MaxCallDepth`, or with more than `MaxCallArgs`
    arguments;
  - more than `MaxChecks` checks on one component, or more than
    `MaxCalls` calls in one surface;
  - a regex pattern longer than `MaxPattern`, or one that
    `regexp/syntax` refuses. Go's RE2 runs in linear time.
- **The evaluation** is on the client only, in a new package
  `internal/gui/checks`. It is pure, with no I/O. The server never
  evaluates, so `mosey` gets no locale code. A failed check disables
  its `Button` and shows the check's message, as A2UI says.
- **The locale** is a host fact. `cmd/moseygui/main.go` reads it once,
  into a typed, bounded BCP 47 tag. It goes to `view.Build` and to
  `checks` as a parameter. `userenv` and its test list it.
- **`openUrl`** runs only on a press, never on a change of data. It
  goes through `internal/gui/links`, as a Ctrl+click on a terminal link
  does. The press sends no event to the owner (ui.md §7).
- **A call in an action context** (B24) runs at the press. Its result
  has the same bound as any other context string.

### 3.7 The catalogs

The rules come from A2UI v1.0 (`a2ui_protocol.md`, `common_types.json`,
`renderer_capabilities.json`):

1. A surface names either catalog id as its default, or no default.
2. A component can carry `@catalogId`. A call can carry `catalogId`.
   Each takes either id.
3. An item resolves to its own id first, then to the surface default.
   An item with neither id is refused. There is no fallback.
4. A mosey-only component under the basic id is refused.
5. Any other catalog id is refused. A call is refused with
   `INVALID_FUNCTION_CALL`.
6. moseygui advertises both ids in `supportedCatalogIds`, mosey's id
   first, in the capabilities line of the UI socket (B29).
7. `Video` and `AudioPlayer` are refused under either id (B26).

The JSON check resolves each catalog id. The wire carries the component
codes only, because one implementation serves both catalogs and the
codes are unique across them. So the wire does not change, and no
protocol number changes.

### 3.5 Images

- moseygui decodes a literal `data:` URL when it checks the line. It
  reads the dimensions from the header with `image.DecodeConfig`
  before it decodes any pixel.
- A binding or a call is refused for `url`, because `MaxString` is
  4096 B.
- `Size()` does not count image bytes, so `MaxSurface` stays 16 KiB for
  the rest. `ImageSize()` has its own bound.
- A surface with images can take more than one burst of the UI channel.
  The UI channel is separate from the terminal (G20 (i)), so it does not
  stop the terminal. The diff still applies whole, so "never half a
  surface" (§3.5) stays true. Only the "one burst" aim is relaxed, and
  only for surfaces with images. At 256 kbit/s, 64 KiB takes about 2 s.

### 3.6 The present request

- A new socket line `moseyPresent {surfaceId, token}`. `token` is
  optional.
- The surface gets `Present`, a count that only goes up, and a
  `PresentToken` of printable ASCII.
- On the wire it is a new ignorable record kind, 0x86. It is outside the
  create record, so the create record stays canonical, and an old build
  skips it.
- The client acts when the count goes up. It gives the token to the
  compositor (B21, B22).

## 4. The drawing and the theme

### 4.1 The components

| Component | How it draws | Input |
|---|---|---|
| `Divider` | a line of `divider.thickness`, across the parent's axis | none |
| `Card` | a fill with `radius.card`; `card.shape` is `filled` or `outlined`; no shadow in v1 | none |
| `Text` | `title`, `chip`, `caption` and `body` as today; the Markdown subset as one label for each run | — |
| `Row`, `Column` | `flex` gets `align` and the new `justify` values; `align` defaults to `stretch` (B32), and mosey's own surfaces set it explicitly | none |
| `List` | the axis from `direction`; `list.row.shape` | a horizontal list uses Left and Right |
| `Icon` | a path in a 24×24 box, with `clip.Path`; a cache by name and size; the eye of the obscured field becomes `visibility` | none |
| `Image` | a cache of `op.ImageOp`, at most 16 images and 16 Mpx; the fit modes compute the rectangle | none |
| `CheckBox` | `control.checkbox.shape`: `box` or `switch` | Space, Enter, a click |
| `ChoicePicker` | `displayStyle` selects the look, as A2UI says: `checkbox` (the default) gives check boxes, or radio buttons when `mutuallyExclusive`; `chips` gives chips. The theme styles each look with a closed enum, `choice.list.shape` and `choice.chips.shape`, with one built-in value each. The theme never selects chips or a list. A filter field above the options, in renderer state | as a `List`; Space toggles |
| `Slider` | a track and a thumb | a drag; Left and Right; Shift for ×10; Home and End |
| `DateTimeInput` | a strict typed field (`YYYY-MM-DD`, `HH:MM`), and a day grid inside the surface, not a popover | Up and Down change the part under the cursor |
| `Tabs` | `tabs.shape`: `underline`, `pill` or `segmented`; the active tab in renderer state, by `Node.Key` | Left, Right, Home and End |
| `Modal` | a scrim clipped to the surface's panel; the frame stays readable outside it | Esc or a click on the scrim closes it; Tab stays inside it |
| `TextField` (each variant) | a caret and a selection (B34); a field of one line scrolls sideways to the caret | the arrows, Home, End, Ctrl with them, Shift to select, Backspace, Delete, Ctrl+A, Ctrl+C, Ctrl+X, Ctrl+V, a click, a drag, a double and a triple click |
| `TextField` `number` | the one-line field; only number characters | an invalid value gets an error edge and no write |
| `TextField` `longText` | its own multi-line buffer beside `fieldedit`; it wraps with the shaper | Enter adds a line; Ctrl+Enter goes to `mosey_keys`; Tab moves between stops |
| `ProgressBar` | a track and a fill; the indeterminate form slides; it asks for frames only while it shows, and it stops under the driver | none |
| `ColorPicker` | a swatch, three `Slider`s (OKLCH L, C, h) and a hex field; `titlebar/oklch.go` moves to `internal/gui/oklch` | its parts |
| `FileChooser` | `view.Build` expands it into a path `Text`, a `List` of row buttons and a name field | a directory row sends `navigate` with its path |
| `Notification` | draws nothing; it goes to `internal/gui/notify` (§5) | a click sends its action and raises the surface |

The text buffer of every field is our own (`secret.Entry`), not Gio's
`widget.Editor`, and so is its caret (B34) [D: Dan, 2026-12-29]. The
reasons:

- An obscured field's text is one fixed array that never grows, and
  the data model shares it (`a2ui.SharedString`). Every edit zeroes
  what it removes. An edit in the middle moves the bytes inside the
  array and zeroes the freed tail. The text is a `[]byte` from the key
  press to the owner's socket (`ui.md` §5.6). `widget.Editor` keeps its
  text in buffers of its own, which grow and which nobody zeroes.
- Copy and cut do nothing in an obscured field, and paste works.
- Input is whole or nothing: a text with invalid UTF-8, a control
  character or too many bytes is refused whole.
- Every key goes through the handler that a real key reaches, so the
  driver can do nothing that a user cannot, and the key log writes no
  character of a key.

One edit model serves a field of one line and a `longText` field.
`internal/gui/caret` maps the shaped glyphs to the text for a click, a
drag and the moves by drawn lines; its approach follows Gio's editor
index (`widget/index.go`), in our own code. v1 has no IME composition
in a field.

### 4.2 Focus and keys

- The stops are `Button`, `TextField`, `CheckBox`, `Slider`,
  `DateTimeInput`, the `Tabs` strip, `ChoicePicker`, the parts of
  `ColorPicker`, and a `List` of buttons. The other components are not
  stops.
- `view` gets one key table for each kind. The driver and the real keys
  use the same path.
- `Row.Button` becomes `Row.Node`. `Parts` takes a `UIState`, so the
  content of an inactive tab and of a closed modal gives no stops.
- A value key works only while its stop has the focus (§12). A key that
  the stop does not take goes on to the layout keys, then `mosey_keys`.
- A press or a drag counts only if the stop's rectangle at pointer-up
  is the same as at pointer-down (§11). Check this against the text of
  §11 before the `Slider` commit.

### 4.3 The theme

- **New token types:** `number` (each token has its own range),
  `duration` (`ms` or `s`, at most 10 s), `fontFamily` (one name, or
  `system-ui`), and a closed enum for shapes. The enum is not in the
  W3C Design Tokens format. `ui.md` §7.2 documents it as a subset
  extension, as it documents the `#rrggbb` strings.
- **The style layer.** `internal/gui/theme/styles.go` gives one resolved
  struct for each component: colours, dimensions, numbers and enums
  only. `render.go` reads no literal value.
- **The constants** move into these groups:

| Group | From |
|---|---|
| `bar.*` (text, dim text, bell flash, button circle, hover, press, padding, button box/circle/gap/inset/shape, dark lightness and chroma) | `bar.go:100-129`, `titlebar/buttons.go:126`, `titlebar/bar.go:47-48` |
| `trust.*` (root, remote, container, local) | `titlebar/bar.go:38-41` |
| `status.*` (size, gap, ok, error, spinner fade) | `status.go:76-82`, `status.go:172` |
| `frame.*` (text, dim text, panel, padding, dot size/gap/alpha) | `surfaces.go:779-786`, `render.go:1007-1009` |
| `effect.glow.*`, `state.*` (hover, selected and hover alphas) | `render.go:307-334`, `styles.go:88,104` |
| `control.padding.*`, `chip.padding.*`, `typography.line-height` | `render.go:280`, `render.go:425-427`, `render.go:575-585` |
| `menu.*` (edge, shadow, hover) | `links.go:247-249` |
| `terminal.side-pad`, `history.wrap-show` | `window.go:457`, `history.go:33` |
| `font.terminal.family`, `font.ui.family` | `font.go:22` |

- Each line number is from the survey of 2026-12-26. Check each one
  before its commit.
- The `trust.*` mapping must match the kinds in `internal/gui/frame`.
- **The UI face.** `r.mono` becomes `r.face(role)`, with the roles `ui`
  and `terminal`. Both are JetBrains Mono in v1, so the look does not
  change.
- **The bounds.** `MaxThemeTokens` (1024) and `MaxThemeFile` (64 KiB)
  stay. The built-in theme is about 450 tokens, which is an estimate. A
  test keeps the built-in theme under half of each bound.

### 4.4 Nothing blocks a native look

| Native need | How the design covers it |
|---|---|
| The side and order of the title bar buttons | `titlebar.Buttons` already lays them out from the desktop setting. macOS (left) and Windows (right) are defaults, not code. |
| The shape of the title bar buttons | `bar.button.shape` and its metrics: circles (GNOME), traffic lights (macOS), 46×32 rectangles (Windows). |
| Pill or rounded controls | `radius.*` tokens, with a full radius. |
| Switch or checkbox | the `control.checkbox.shape` enum. |
| The look of chips and of a list of options | the `choice.chips.shape` and `choice.list.shape` enums. The surface selects chips or a list with `displayStyle`, as A2UI says, not the theme. |
| The OS UI font at run time | `font.ui.family = system-ui`. SF Pro and Segoe UI Variable are not bundled, because their licences forbid it. |
| The icon set | `icon.set`, with a registry in `internal/gui/icons`. SF Symbols come from the OS on macOS only. |
| The accent colour from the OS | `color.primary` takes a base value at load time (later), from the portal, the registry or `NSColor`. |
| No platform branches | a component reads the `Theme`, never `GOOS`. |

These needs are **not** covered, and they need a decision from Dan when a
native look starts:

- **Materials** (Mica, Liquid Glass, blur) need a transparent window and
  an OS backdrop. `ui.md` §7.2 says that moseygui does not make its
  windows transparent.
- **Light and dark from the OS** need paired token sets and the
  `color-scheme` portal key.
- **Shadows and motion** are tokens only after this work. Their drawing
  code comes with the first native look.

The design values of each native look are in §9. Most of them are not
confirmed yet.

## 5. Notifications

### 5.1 The terminal path

- **The emulator.** tuios already parses OSC 9 and OSC 777 and calls
  `Callbacks.Notify(title, body)`. `internal/emu/tuios.go` adds the
  callback beside `ClipboardSet`. The callback:
  - drops a body that starts with `<digits>;` (a ConEmu form);
  - removes C0, C1 and DEL;
  - cuts the title and the body together to `MaxNotifyText` at a UTF-8
    boundary, the title first;
  - drops a notification with no title and no body;
  - appends to `Notifications {Next, Items}`, and keeps the newest
    `MaxNotifications`;
  - counts a drop in `Stats`, as `ClipboardDropped` does.
- **The wire.** A new optional property `NOTIFY` (0xEE; 0xEC is FARROOT and 0xED is WRAP), in the same form
  as history: `varint first`, `varint n`, then `n` items of `str title`,
  `str body`, then a tail.
  - The diff carries the items from the acknowledged `Next` on.
  - A `first` below the receiver's `Next` is an error.
  - The decode checks every count and string before it changes state.
  - An older client skips 0xEE and counts it against `MaxUnknownProps`.
  - It is an addition to the current protocol number.
- **proto** keeps its own numbering, as for `Bell` (§7.2). A `Next` that
  goes back inside one generation is a violation.
- `screen.md` §4.5 lists OSC 9 and OSC 777 as "never passed through".
  That line goes.

### 5.2 The client

- A new package `internal/gui/notify`:
  - `notify.go`: the portable types, and the number of the last
    notification shown, as `printed` is for history (§8.7).
  - `notify_linux.go`: `org.freedesktop.portal.Notification` through
    the existing `godbus` code. `sessionBus` moves from
    `cmd/moseygui/settings_linux.go` into `internal/gui/desktop`, so both
    use it.
  - `notify_darwin.go`: `UNUserNotificationCenter`. It needs a signed
    app bundle.
  - `notify_other.go`: `errors.ErrUnsupported`. Windows uses it until
    the Windows GUI starts.
- The text goes only as API strings. The portal's `body` is plain text,
  and `body-markup` is not used.
- A failure is logged. The bell flash still shows.
- **The click.** The portal's `ActionInvoked` carries an activation token
  in `platform-data`. moseygui keeps a map from the notification to its
  window, and it activates that window with the token (B22).
- **The A2UI `Notification`.** The renderer sends it when the surface
  first shows, and again when its title or body changes, with the same
  ID. A click sends the component's action to the owner and raises the
  surface. When the owner deletes the surface, the notification goes. The
  renderer gets states, not messages, so it keeps a set of what it sent.

## 6. galley coverage

Each galley wire kind (`galley/wire/wire.go`) and the components that
carry it. The galley rewrite does the translation (B5).

| galley kind | Components |
|---|---|
| question, info, warning, error | `Column`, `Icon`, `Text`, `Button` |
| entry (with a combo) | `TextField`, `ChoicePicker` |
| password (with `--username`) | `TextField`, `TextField` `obscured` |
| list, checklist, radiolist, multiple | `List`, `ChoicePicker`, `CheckBox` |
| list `--imagelist` | `List`, `Image` |
| list `--editable` | `List`, `TextField` |
| forms | `TextField` (all variants), `DateTimeInput`, `ChoicePicker`, `List` |
| calendar | `DateTimeInput` (`formatDate` for `--date-format`) |
| scale (`--print-partial`) | `Slider` (the owner reads the value from the data model) |
| color-selection | `ColorPicker` |
| file-selection | `FileChooser` (the files of the host that asked) |
| progress (stdin lines) | `ProgressBar`, `Text` (the owner sends `updateDataModel`) |
| text-info (`--editable`, `--checkbox`) | `Text` or `TextField` `longText`, `CheckBox` |
| notification | `Notification` |
| about | `Column`, `Image`, `Text`, `Button` |
| approval (diff, table, level, always) | `Column`, `Text` (inline code for the diff), `List`, `Card`, `Button` |

- galley's markup (Pango) maps to the Markdown subset of B12. galley
  does that mapping.
- Super+Enter uses the present request (§3.6). Today's galley gets an
  activation token for its own GTK window. How it gets the token is not
  confirmed. Check it before the present commit.

## 7. The bounds

New and changed bounds. Each one goes into `ui.md` §15 or `screen.md` §3
with its source.

| Bound | Value | Source |
|---|---|---|
| `MaxNotifications` | 100 | [D: Dan, 2026-12-26] |
| `MaxNotifyText` | 2048 B, title and body together | [kitty OSC 99 specification] |
| `MaxKeyEvent` | 16 KiB (was 4096 B) | [D: Dan, 2026-12-26, B13] |
| `MaxLongText` | 8 KiB | [D: Dan, 2026-12-26, B13] |
| `MaxPendingInput` | derived again from `MaxKeyEvent` | [derived] |
| `MaxUILine` | 262,144 B (was 131,072 B) | [derived: 64 KiB of image as base64, plus the worst case of the rest] |
| `MaxImageBytes` | 49,152 B decoded, for each image | [choice] |
| `MaxSurfaceImageBytes` | 65,536 B for each surface | [choice] |
| `MaxImages` | 4 for each surface | [choice] |
| `MaxImagePixels` | 1,048,576 | [choice] |
| `MaxOptions` | 256 | [choice: under `MaxItems`] |
| `MaxTabs` | 32 | [choice] |
| `MaxSVGPath` | 2048 B, 512 segments | [choice] |
| `MaxCallDepth` | 4 | [choice] |
| `MaxCallArgs` | 8 | [choice] |
| `MaxChecks` | 8 for each component | [choice] |
| `MaxCalls` | 128 for each surface | [choice] |
| `MaxPattern` | 256 B | [choice] |
| `MaxLocale` | 35 B | [BCP 47] |
| `MaxProperty` | grows to hold the largest `NOTIFY` | [derived] |
| `MaxUIDiff` and the §15 memory total | derived again | [derived, then measured] |

After the components land, measure again with
`MOSEY_MEASURE_UI=1 go test -run TestMeasureTheModelFactor -v ./internal/ui/a2ui`.
Add rows for 512 `CheckBox`es, a `ChoicePicker` with 256 options, 32
tabs, a deep call tree and a surface with images. Restate F and the
totals of §15.

## 8. The work

Spec first. Each commit is small and passes `mise run check`. Each one
changes its own section of the spec. Each new parser has a fuzz target,
run for a few minutes before it lands, with the time and the exec count
in the commit message.

### 8.1 Stage 0: the specs

1. This plan.
2. `ui.md` §7 and G20: the catalog-growth rule. G11: the tabs rule goes.
   `gui-and-platforms.md` §3.1: the notification rule goes.

### 8.2 Stage 1: the theme (no change to the look)

These commits do not depend on the catalog work.

1. `theme`: the types `number`, `duration`, `fontFamily` and the shape
   enum, with round-trip tests and fuzz seeds.
2. `theme`: split `builtin.go` into palette and Shell files. A test
   holds the token count and the file size.
3. `theme`, `moseygui`: effects and states into tokens. A test shows
   that the resolved values do not change.
4. `theme`, `titlebar`, `moseygui`: the bar, the window buttons and the
   status marks.
5. `theme`, `moseygui`: the menu and the terminal.
6. `theme`, `moseygui`: the frame and `trust.*`, with `ui.md` §7.2 and
   §13.
7. `moseygui`: `r.face(role)` and `font.ui.family`.
8. `view`: `Row.Node`, `UIState` and the key table. A refactor with no
   change of behaviour.

### 8.3 Stage 2: the catalog plumbing

1. The new property kinds and `childIDs`, with tests and fuzz seeds.
2. Typed edits in `fieldedit`. `MaxKeyEvent`, `MaxLongText` and
   `MaxPendingInput`, with `ssp.md` §10.1.
3. The function table, the call form, `checkCall` and `FuzzCheckCall`.
   The `functions` map in `catalog.json`.

### 8.4 Stage 3: the components

One commit for each line. Each commit holds the catalog entry, the
`view` node, the drawing, the keys, the fields in `driver/tree.go` and
the tests.

0. The catalogs (§3.7, B25 and B26): the basic id, `@catalogId` on a
   component, `catalogId` on a call, and `supportedCatalogIds`.
1. `Divider` and `Card`.
2. The Markdown subset of `Text` (B12), with its parser and fuzz
   target.
3. `Row` and `Column` `align` and `justify`; `List` `direction` and
   `align`.
4. `internal/gui/icons` with Material Symbols and the `svgPath` parser,
   then `Icon` and the eye.
5. `Image`, the image bounds, `MaxUILine` and the bursts.
6. `CheckBox`.
7. `Slider`.
8. `ChoicePicker`.
9. `Tabs`.
10. `Modal`.
11. `TextField` `number`, then `longText`.
12. `DateTimeInput`.
13. `ProgressBar`.
14. `internal/gui/oklch`, then `ColorPicker`.
15. `FileChooser`.
16. `checks` on the components, `internal/gui/checks` and the locale.
    The evaluator also gives calls in an action context (B24) and
    `@index` in a `List` template (B27).
17. The format functions with `x/text`. Measure the binary first and
    tell Dan the number (B10).
18. `openUrl` as an action.
19. A gui-smoke fixture with every component. The driver tree JSON is
    the golden file, not pixels.

### 8.5 Stage 4: notifications and present

1. `internal/screen`: `Notifications`, `NOTIFY` and its fuzz target.
2. `internal/emu`: the `Notify` callback, with its fuzz target.
3. proto: the numbering, the violations, and netsim tests:
   - `TestNotificationsDuringAnOutageArriveOnceInOrder`
   - `TestAFloodWithNobodyListeningKeepsTheNewest100`
   - `TestANewClientShowsNoOldNotifications`
   - `TestAnOldClientSkipsTheNotifyProperty`
4. `internal/gui/notify`: the portable core and a fake notifier.
5. `notify_linux.go` with the portal. A test with a fake bus shows that
   text with `'`, `\n`, `\x1b`, `<b>` and `%s` stays plain data.
6. The Gio fork: activation with a token (B22). The attention part is
   G14 (14).
7. The click: the token and the window map.
8. `moseyPresent`, record 0x86 and the client's activation.
9. The `Notification` component.
10. `notify_darwin.go`, on dan-mac.

### 8.6 Stage 5: measure

1. `TestMeasureTheModelFactor`, the burst test and the §15 totals.

## 9. The native looks: research

From the research of 2026-12-26. Values marked [V] come from a source
that we read. The other values come from the knowledge of the research
agent. They are not confirmed. Check each one before a native look uses
it.

| | Material 3 (dark) | GNOME (libadwaita) | Windows 11 (Fluent 2) | macOS 26 |
|---|---|---|---|---|
| Window background | `#141218` | `#222226` [V] | `#202020` | about `#1E1E1E` |
| Header or bar | top app bar, 64 high | `#2e2e32` [V] | caption 32 high | traffic lights on the left |
| Control radius | full (pill) for buttons | 6 | 4 [V] | capsule at large sizes |
| Overlay radius | 28 (dialog) | 12 | 8 [V] | about 10–12 |
| Control height | 40 | 34 | 32 | 22 (regular) |
| UI font | Roboto (Apache 2.0) | Adwaita Sans (OFL) [V] | Segoe UI Variable (not bundled) | SF Pro (not bundled) [V] |
| Icons | Material Symbols (Apache 2.0) | Adwaita symbolic | Fluent System Icons (MIT) | SF Symbols (Apple only) |
| Accent from the OS | none | portal `accent-color` | `UISettings` | `controlAccentColor` |
| Material | none | none: plain shadows [V] | Mica, Acrylic [V] | Liquid Glass, vibrancy |

- GNOME is the easiest look: the title bar already follows it.
  Windows 11 is next. macOS is last, because Liquid Glass needs blur.
- Sources:
  - https://raw.githubusercontent.com/GNOME/libadwaita/main/src/stylesheet/_colors.scss
  - https://learn.microsoft.com/en-us/windows/apps/design/style/rounded-corner
  - https://learn.microsoft.com/en-us/windows/apps/design/signature-experiences/materials
  - https://developer.apple.com/fonts/

## 10. Risks and unknowns

- **Images and bursts.** A surface with images no longer goes in one
  burst. The §15 memory total grows by about 72 MiB.
- **Old builds.** Dyn form 2 and the `@call` action make an old build
  refuse the surface. This is accepted: there are no users, and
  additions go into the current protocol number.
- **`x/text`** may be large. Measure first (B10).
- **The Gio patch** may not go upstream (B22).
- **The activation token** of a galley that runs on another host than
  moseygui has no use. Such a galley gets "is ready" (B21).
- **macOS notifications** need a signed app bundle. What bundle dan-mac
  uses is not confirmed.
- **The token count** of the built-in theme (about 450) is an estimate.
  Stage 1 commit 2 tests it.
- **A notification from state.** The renderer gets states, so it needs
  a set of the notifications that it sent.
- **A user's theme** can now change the trust colours. B16 accepts this.
