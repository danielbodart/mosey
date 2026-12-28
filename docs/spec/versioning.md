# Versioning: an open protocol, by elements and features

Owner: **all owners**. Every wire format mosey speaks follows the rules
here; each format's own spec says how, in a table of its elements.

This is how mosey's protocol grows without version numbers going up. It
replaces "a new field or a new value means a new version" (the first
form of PLAN D8 V1), under which every addition was either a bump or a
special case for an optional last field.

## 0. The decision

Dan, 2026-11-17, on why the protocol kept being bumped: "I feel like we
haven't got the design of it quite right if we're just constantly bumping
it and not being able to make additions — it's the difference between a
closed protocol and an open protocol" (an XSD closed content model,
against Schematron's rules that leave the rest open). And: "we're not
going to bump the version. We're going to imagine that this is what we
designed from the start ... we do need to make sure this is secure ... we
need to be explicit about which fields are critical or mandatory and
which aren't so we don't get some kind of security bug." On version
numbers: no minor version; features replace it ("maybe we don't need a
version number ... it's just about the features").

So, as if designed this way from the start (there are no users, and no
compatibility work is done for the builds from before it):

- every element of every message can be skipped by a receiver that does
  not know it (§2);
- every element is either **critical** or not, and an unknown critical
  element makes the receiver refuse the whole message (§3);
- every element is **mandatory** or **optional**, and a message missing a
  mandatory one is refused (§3);
- where a sender must not send something a receiver might not handle, the
  receiver first advertises the **feature** by name (§4);
- each layer keeps one protocol number, all of them **1**, and it now
  names only the envelope: the framing that lets elements be found and
  skipped (§5);
- inside an element, the fields are open in the same way: a binary
  element's known fields are followed by a tail of later fields that a
  receiver skips, and in an optional field a value the receiver does
  not know means "unknown", never a refusal (§8, Dan, 2026-12-06).

Prior art for the shape: X.509 v3 extensions, each with a critical flag
that a relying party must refuse when it cannot process the extension
[RFC 5280 §4.2]; PNG's chunk names, whose first letter's case says
whether a decoder that does not know the chunk may skip it [RFC 2083
§3.3]; TLS extensions, sent only in answer to an extension the peer
offered [RFC 8446 §4.2].

## 1. Terms

| term | meaning |
|---|---|
| **message** | one unit a parser accepts or refuses whole: a bootstrap line, an attach socket message, a hello, a screen diff, a userinput diff, a channel frame |
| **element** | one named or typed part of a message: a `key=value` field of a line, an element of a hello, an op of a diff, an event, a frame op |
| **envelope** | what a receiver must understand to find the elements and step over the ones it does not know: the line's tag and grammar, a type and its length, the fixed core of a format |
| **protocol number** | the one number per layer that names its envelope (§5) |
| **known** | defined by the spec this build implements |
| **critical** | an element that a receiver which does not know it must not ignore: it refuses the message (§3) |
| **optional / mandatory** | whether a sender may leave the element out; a missing mandatory element is refused |
| **feature** | a named capability a receiver advertises, so a sender knows it may send the elements that belong to it (§4) |
| **field** | one part of an element's body: a byte, a varint, a string, a list (§8) |
| **tail** | the bytes after the last field that a receiver knows: fields of a later release, skipped unread (§8) |
| **critical length** | `c`, a varint in front of the critical fields of an element whose spec gives it one; none does in protocol 1 (§8) |
| **open set** | the values of a field that a later release may add to: an enumeration, or the bits of a flags byte. A closed field (a count, a bound, a boolean, free text) has no new values (§8) |

## 2. Must-ignore by default

1. **Self-delimiting.** Every element carries enough of its own framing
   (its key and a value ending at a space; or a type and a length) that a
   receiver can step over it without knowing what it means. Where a
   format's elements are cheap fixed-layout codes that cannot carry a
   length without costing the format its purpose (the screen diff's cell
   ops, `screen.md` §5.1), those codes are the **core**: part of the
   envelope, all critical, and only the protocol number can add one.
   Everything outside the core is length-prefixed. Inside a binary
   element, every field carries its own size too, so that a receiver
   can find where the fields it knows end (§8).
2. **Unknown and not critical: dropped.** The receiver steps over it and
   acts as if it had not been there. It changes no state of the
   receiver's, and it is dropped **before** any state changes, as part of
   validating the message.
3. **Still bounded.** An unknown element is bounded in size and in count
   by the format (each spec's table says how), and the bound is checked
   before the element is skipped, so unknown elements cost no more than
   known ones could.
4. **Known elements are validated in full**, as before: every bound and
   every grammar, and a known element whose critical marking is not the
   one its spec gives is refused (a sender bug, and the encoding stays
   canonical). Two things inside a known element are not errors: a tail,
   and a value of an open set in an optional field that the receiver
   does not know (§8).
5. **The whole message is validated before anything changes.** Unknown
   elements do not relax this (AGENTS.md: hostile input is validated in
   full before any state changes).

## 3. Critical and mandatory

**Critical.** An unknown critical element makes the receiver refuse the
whole message, with no state changed, exactly as it refuses a malformed
one. Each format marks criticality on the wire, so a receiver can tell
without knowing the element:

| format | marking |
|---|---|
| bootstrap and attach text lines | a `!` before the key: `!cmd=…` (§6) |
| attach socket messages | bit 3 of the type: `0x40`–`0x47` critical, `0x48`–`0x4F` may be ignored (`server.md` §2.8) |
| hello elements | bit 7 of the type: clear is critical (`transport.md` §3.6) |
| screen diff | the core opcodes are all critical; a property op's bit 5: `0xC0`–`0xDF` critical, `0xE0`–`0xFF` may be ignored (`screen.md` §5.4) |
| userinput events | bit 7 of the kind: clear is critical (`ssp.md` §10.1) |
| UI diff records, UI events | bit 7 of the kind: clear is critical (`ui.md` §4.2, §6) |
| channel frame ops | bit 7 of the op: clear is critical (`agent.md` §5.1) |
| transport frame kinds | none: every unknown kind is ignored, so a kind that must not be is sent only after a feature (§4; `transport.md` §4.2) |
| SSP datagram flags, instruction encoding | none needed: they are envelope, each bit saying which fields follow and the encoding how the body reads, so every unknown one is refused (`ssp.md` §3, §4.1) |
| private IPC (spawner, proto, emu) | none: closed, every unknown type refused (§5) |

In the binary formats the marking is a bit of the type, so a type's
criticality is fixed when its number is chosen, never by a flag a sender
could get wrong for one message.

**Which elements are critical.** An element is critical when a receiver
that acted on the rest of the message without it would do something the
sender did not ask for in a way that matters: when it

- **authenticates** (a key, a PSK, a credential id),
- **restricts** or **selects** (which session, which held credential, a
  session's state, where to connect),
- **instructs** (run this command, start in this directory, type this
  text, forward the agent), or
- **changes the meaning** of other elements or of what follows (input
  modes that change how keys are encoded; echo-off, which changes what
  prediction may show).

It is not critical when it **describes** or **advises**: a size the server
clamps anyway, the locale, a name shown to the user, a time, a mark on the
tab, a window title. Ignoring one of those is a lesser display, never a
wrong action. When in doubt, critical: a refusal says so at once, while
an element wrongly ignored fails silently. Each spec's table says, for
every element, which it is and why.

**Mandatory.** A message missing a mandatory element is refused. The
mandatory elements of a message are frozen with its layer's protocol
number: a new mandatory element would make every older sender's message
refused, which is a change of envelope (§5). Every element added under a
protocol number is therefore optional.

The one exception so far: the screen's ROOT and HOST are mandatory in
the first diff a client receives (`screen.md` §5.8; Dan, 2026-12-02).
They say where the session is and whether it is root, so a client must
not draw a screen without them. A server that leaves them out could
otherwise make them labels that the user cannot trust. Mandatory is
separate from critical: both ops may be ignored where they stand. The
protocol number stays 1, because mosey has no users yet. After the
first release, a new mandatory element changes the number.

## 4. Features by name, not version

Marking covers a receiver that does not know an element: a critical one
is refused, which is safe, and the sender learns nothing until the
refusal. Where that is not good enough, the receiver advertises what it
understands first, and the sender sends only what was advertised:

- **When a feature is needed.** For an element whose refusal would cost
  more than a message (a screen diff refused ends the session, `screen.md`
  §5.9), for anything in a format with no critical marking (a transport
  frame kind, `transport.md` §4.2), and for a new value of a critical
  field (a new attach mode), which a receiver of the element would
  refuse. A new value of an optional field and a new field in a tail
  need no feature: a receiver reads "unknown", or skips the tail (§8).
- **Where it is advertised.** In the handshake hello (`transport.md`
  §3.6): each side lists the features it understands, and the server's
  answer is the intersection, as for channel types (D15). Bootstrap and
  attach lines reserve the key `features` for the same purpose, a
  comma-separated list of names in ascending order; no line carries it
  yet, because nothing needs it yet.
- **Names.** A feature is a name in a registry kept here. In the text
  lines it is written as its name; in the binary hello as its registry
  code, one byte, to keep msg1 within 1200 bytes (D5).
- **No feature was registered until G21.** Everything defined when these rules were
  adopted (2026-11-17) is part of protocol 1, and every receiver of
  protocol 1 knows it. The additions that prompted the rules need no
  feature: the screen's ROOT, CONTAINER and CWD are property ops that may
  be ignored (a mark on the tab, `screen.md` §5.4), and a ClientLine's
  `cmd`, `dir` and `type` are critical (`bootstrap.md` §6.2), so a server
  that does not know them refuses the line and the client says so.
  The screen's FARREMOTE (2026-11-27) is added in the same way, with no
  feature: a property op that may be ignored.
  The screen's HOME (2026-12-01) is added in the same way, with no
  feature: a property op that may be ignored (`screen.md` §4.9).
  The screen's HOST (2026-12-02) is added in the same way, but it is
  mandatory in a client's first screen (§3, `screen.md` §4.10).
  The screen's STATUS (2026-12-05) is added in the same way, with no
  feature: a property op that may be ignored (`screen.md` §4.11).
  The screen's FARROOT (2026-12-28) is added in the same way, with no
  feature: a property op that may be ignored (`screen.md` §4.6).
  The screen's WRAP (2026-12-28) is added in the same way, with no
  feature: a property op that may be ignored (`screen.md` §5.6).
  The ClientLine's `colors` (2026-11-30, G7) is added in the same way,
  with no feature: a field that may be ignored (`bootstrap.md` §6.2).

The UI slice (G20) adds the channel type `ui` (`transport.md` §3.6).
A client offers it only if it has a renderer (`ui.md` §3.4), and a
server sends UI frames only on a connection that negotiated it. The
channel type does the job of a feature: both sides know from the hello
what the connection carries.

The jump slice (G21, 2026-12-09) adds the first feature. A client
offers `jumped` only on a connection that goes through a jump host. A
server that knows it answers with it. Then both ends send data packets
of at most 1200 bytes, so that each fits in the jump host's DATAGRAM
frame, and neither end counts the path as local. A server without it
would send packets that do not fit, so the client refuses its msg2.

| code | name | what it allows | defined in |
|---|---|---|---|
| `0x01` | `jumped` | the server knows that the client reaches it through a jump host: it sends data packets of at most `wire.MaxHandshake` (1200 B), and `ssp.Config.Local` is false | `jump.md` §7.3, `transport.md` §4.5 |

## 5. One protocol number per layer, and it names the envelope

Each layer has one protocol number, checked for equality with no range
(D8 V1). It names the **envelope only**: the framing every element sits
in, the core of a format, and the mandatory elements. Adding an element,
a value, an op or an event never changes it. Only a change of envelope
does, and that needs Dan's approval. There is no minor version: features
(§4) do that job.

| layer | where the number is | before 2026-11-17 | now |
|---|---|---|---|
| bootstrap lines: ClientLine, CredentialLine, ErrorLine, ProbeLine, ListLine (`bootstrap.md` §6, §4.7.2, §9.4) | the second word of each line (`bootstrap.Version`) | 2 (the ListLine said 1 of its own) | **1**, one number for all five |
| the attach socket: the greeting and messages `0x40`–`0x4F` (`server.md` §2.8) | the greeting's second word (`bootstrap.AttachProtocol`) | 2 | **1** |
| the connection: the hello and everything after it (data packets, frame kinds, SSP, the screen diff's core, userinput, channel frames) | the hello's first byte (`handshake.ProtocolVersion`) | 1 | **1** |
| the handshake messages msg1 and msg2 (`transport.md` §3.5, §3.7) | their version byte, tied to the protocol name (§3.1) | 1 | **1** (unchanged: it is the layout of two messages the protocol name fixes) |

**The protocol number is not the release's MAJOR version** (Dan,
2026-12-02). A user who gets "this mosey speaks protocol 1" must be
able to act on it, so the number must change only when the envelope
does. A release changes MAJOR for other reasons too, such as a
command-line option that goes. Tied to MAJOR, the protocol number
would refuse peers that work.

The layout of a binary element's body (§8: its fields, then a tail) is
part of the envelope of each layer that has one. It changes only with
that layer's number.

`mosey --serve=protocol` prints the bootstrap number and the hello's:
`1 1` (`bootstrap.md` §4.7.2). A mismatch still fails with one line
naming both numbers ("dan-desktop's mosey speaks protocol 2; this mosey
speaks 1"), and now it can only mean a different envelope.

**What is not open.** The IPC between the spawner, proto and emu
(`server.md` §3.2, every type outside `0x40`–`0x4F`) is closed by design:
those roles are always the same executable, started from
`/proc/self/exe`, so there is never an older or newer peer to tolerate
(`server.md` §2.3). An unknown type or field there is refused as a
violation, as before, because the peer is the less trusted side (emu
parses the program's output) and ignoring anything would only widen what
it can reach. The transport's outer datagram types (`transport.md`
§2.1) are read before anything is authenticated and are dropped when
unknown, which is already ignoring them.

## 6. The text lines

Every line of `bootstrap.md` (ClientLine, CredentialLine, ErrorLine,
ProbeLine, ListLine) and the attach socket's greeting share one grammar:

```
line     = tag SP number *(SP field) LF
tag      = "MOSEY-" 1*12(%x41-5A)          ; MOSEY-CLIENT, MOSEY-CONNECT, ...
number   = "0" / (%x31-39 0*4DIGIT)        ; 0..99999, no leading zero
field    = [crit] key "=" value
crit     = "!"
key      = %x61-7A 0*15(%x61-7A / DIGIT / "-")   ; 1..16 bytes
value    = 1*(%x21-7E)                     ; printable ASCII, no space
SP       = %x20
LF       = %x0A
```

- **Frozen for ever**: the tag and the number, as the first two words of
  every line, so any build can say which number a line it cannot read
  is; and the ErrorLine's whole grammar and bound (`bootstrap.md` §6.4),
  so any build can read any other's refusal.
- **One space** between words; no leading or trailing space, no CR, no
  tab, no byte outside printable ASCII. A value runs to the next space
  or the LF; it may hold `=` and `!`, and its own grammar is its field's.
- **Keys in strictly ascending byte order**, comparing the key without
  its `!`. That refuses a duplicate, `!k=` beside `k=` included, and
  makes every set of fields one line.
- **No empty value.** An element that has nothing to say is left out:
  where the old grammar wrote `-`, the field is now absent.
- **At most `MaxFields` = 32 fields** a line [choice: twice the most any
  line defines], and each line's byte bound (its spec's `Max…Line`) holds
  whatever the fields are. Both are checked before any field is read.
- **Canonical.** A known field must be in exactly the form its marshaller
  writes, with its spec's critical marking. A parser accepts a line only
  if marshalling what it parsed gives back the line without its unknown
  fields: the round trip of known fields. Unknown fields without `!` are
  dropped; an unknown field with `!` refuses the line.
- **Unknown values** (§8.2, rule 5). A line field has no tail: its
  key already says if it is critical, and a new field is a new key. Only
  the value rule applies. A field whose values are an open set says so
  in its spec, and gives the grammar of the values a later release may
  send (for example `1*16(%x61-7A)`). In a field without `!`, a value in
  that grammar that the parser does not know reads as "unknown", as the
  field's spec says. It never refuses the line. For the round trip, the
  field counts as an unknown field. In a field with `!`, an unknown
  value refuses the line, as before. A value outside the grammar is
  malformed in either case.
- **Booleans** are `yes`; a false flag is absent. Binary values are
  base64url without padding, decoded strictly (`bootstrap.md` §6.1).

## 7. What the fuzz targets check

Every parser of these formats has a fuzz target (AGENTS.md), and each
checks, besides what it checked before:

1. **Unknown optional elements change nothing**: a message with an
   unknown element that may be ignored parses (or applies) to exactly
   what it does without it.
2. **Unknown critical elements are refused with nothing changed**: the
   same message with a critical one is refused, and the receiver's state
   is as it was.
3. **Known elements round-trip**: what is accepted re-encodes, without
   its unknown elements, to the same bytes, and parses back the same.
4. **Inside an element, the known part round-trips, and an unknown
   optional value or tail changes nothing** (§8):
   - a tail of any bytes, added to a known element that takes one,
     within its bound, gives the same result as the element without
     it;
   - a known value of an open set in an optional field, replaced by one
     the receiver does not know, gives the same result as the field's
     "unknown";
   - in an element with a critical length, a longer `c` refuses the
     message with nothing changed when the element is critical, and
     drops the element with nothing changed when it may be ignored;
   - what is accepted re-encodes, without its tails and with "unknown"
     for each unknown value, to bytes that parse back the same.

## 8. Inside an element: known fields, then a tail

**The decision.** Dan, 2026-12-06. STATUS, a property op that may be
ignored, refused the whole diff for a program state that the client did
not know, and a refused diff ends the session (`screen.md` §4.11, §5.9;
fixed for STATUS alone in bd6cafd). Dan chose "definitely A": in an
element a receiver may ignore, an unknown value of a set means
"unknown", never a refusal, and bytes after the known fields are
skipped. Then the shape: "the optional things always come at the end
... you'd have a section of criticals and new criticals would get
appended on the end, but optionals would then be in another section and
again new optionals would come on the end, but they can then be
skipped." And: "this is an important change ... even if we don't do
other things, this is a change that we need to land." No protocol
number changes. There are no users, so this is as if designed from the
start (§0).

Dan then reviewed the first form of this section, which put a critical
length in every element (2026-12-06). On optional elements: "if
there's a field that is overall optional, then skipping that completely
makes sense", so an element that may be ignored carries no critical
length. On keystrokes: "this seems mad — why would keystrokes ever have
a critical field? I think there's some judgment here." So a critical
element carries a critical length only where its spec gives a reason.

§2 and §3 make each element open: a receiver can skip an element it
does not know. This section makes each element's body open in the same
way: a later release can add a field to an element that an older
receiver knows.

### 8.1 The layout

A binary element's body is its fields, then a tail:

```
body  = fields tail
tail  = 0 or more bytes, to the end of the body: fields of a later release
```

A critical element whose spec says so has a critical length in front:

```
body      = varint(c) critical optional tail
critical  = c bytes: the critical fields, in the order the spec gives
optional  = the optional fields, in the order the spec gives
```

**Which elements carry `c`.** Only a critical element, and only one that
can get a critical field that its own fields cannot already say. A later
release has two other ways to say something critical, and both are
cheaper:

- a new critical element (a new property op in `0xC0`–`0xDF`, a new hello
  type with bit 7 clear, a new event kind or frame op below `0x80`);
- a new value of a critical field: a spare bit of a flags byte, or a
  new value of an enumeration. A receiver that does not know it refuses
  it (rule 5).

No element of protocol 1 carries `c`, except a component of the UI
diff (`ui.md` §4.2; G20 item 7): a later release can add a critical
property to a component that exists. A component's two sections are
lists of indexed props, not positional fields, and it has no tail: its
optional props fill the rest of its record, and a reader skips a prop
whose index it does not know. Each format's table gives the
reason for each critical element in one line. Whether an element
carries `c` is fixed when its type is assigned. A later release that
needs `c` in an element assigns a new type.

The binary elements are these. Each format's spec has the table of
fields:

| format | elements that take a tail | elements whose last field fills the body | where |
|---|---|---|---|
| hello | attach | channels, features | `transport.md` §3.6 |
| attach socket | `Hangup`, `HangupIfIdle`, `Reached` | `Failed` | `server.md` §2.8, §3.3 |
| screen diff | every property op, and each STATUS record | none | `screen.md` §5.4, §5.6 |
| userinput | resize | keys | `ssp.md` §10.1 |
| the UI event stream | action | none | `ui.md` §6 |
| the UI diff (TLV) | every record; each component, which also has a critical length; each hop | none | `ui.md` §4.2, §8 |
| channel frame | every op; the padding is part of the tail. The OPEN and ACCEPT of `direct-tcp` and `direct-udp` have their type's fields (the destination; the address) before the tail | none | `agent.md` §5.1, `jump.md` §4.2, §4.3 |
| `handup` messages | REJOIN, ANSWER, EXIT; the REQUEST element origin | REQUEST (its elements fill it); the REQUEST elements destination, session, new, dir, type and command | `jump.md` §13 |

Each spec gives the reason for an element whose last field fills the
body: a length to make room for a tail would cost bytes where they
count (every keystroke, the 34 bytes of the hello), and a later field
goes in a new element.

Not in the list, and not changed:

- the screen diff's core ops (§2 item 1): fixed codes with no length,
  part of the envelope;
- SSP's datagram and instruction headers, the transport's frame kinds
  and the private IPC: closed formats (§3, §5);
- `ClientLine` (0x40) and `Ready` (0x41) on the attach socket: each body
  is one text line, which is open by §6;
- the DATAGRAM frame (`transport.md` §4.5): a frame kind, so closed. Its
  payload fills the body;
- the session socket's JSON lines (`jump.md` §11.2, `ui.md` §5): JSON
  has no critical marking (§3), so every member of a mosey message is
  critical, and a later member comes only with a new message type. The
  A2UI messages follow A2UI's own rules; proto converts them to the
  TLV, which follows this section.

### 8.2 The rules

1. **Fields are self-delimiting.** A field is a fixed number of bytes, a
   varint, or a length or a count before its bytes, so a later field
   can follow it. A list of records carries a count, and each record a
   varint length (rule 7). One exception: a field may fill the rest of
   the body where its element takes no tail. The spec says so, and why.
   Such an element is closed: a later field goes in a new element.
2. **New fields go at the end.** A new field goes after the last field,
   or, in an element with `c`, after the last field of its section. A
   field is never moved, removed or put between two others.
3. **The critical length**, in an element that has one. `c` is a
   minimal varint. It is compared with the bytes left in the body
   before it is used, and before it becomes an `int`. Then the receiver
   reads the critical fields it knows:
   - they fill exactly `c` bytes: it reads them;
   - they fill fewer than `c` bytes: the element has a critical field
     that the receiver does not know. The receiver refuses it (rule 6)
     and reads no more of it;
   - `c` ends before them: if `c` ends just after a field that protocol
     1 defines, the fields after it, all added later, are absent. Else
     the element is malformed.
4. **The tail.** The receiver reads the fields it knows, in order. A
   field added after protocol 1 is absent when the body ends before it.
   The bytes after the last field it knows are the tail. The receiver
   skips the tail and reads none of it. The tail has no bound of its
   own: the element's bound holds it, and that bound is checked before
   the body is read. So a tail costs no more than an unknown element
   could.
5. **Values.** Each field's spec says if its values are an open set or
   closed. Dan, 2026-12-06: "an unknown value of a set means unknown,
   never a refusal".
   - In an optional field, a value of an open set that the receiver
     does not know reads as "unknown". The field's spec says what
     "unknown" is. Usually it is the value of a field that says
     nothing: no kind, no progress, the default shape. Unknown bits of a
     flags byte read as 0. It is never a refusal.
   - In a critical field, an unknown value is refused (rule 6), as
     before. One kind of field is not refused: an offer that the
     receiver answers with the part it takes, as the hello's channel
     types (`transport.md` §3.6). A value it does not know is not in
     its answer.
   - A closed value out of its range is malformed in either case: a
     varint that is not minimal, a string over its bound, a boolean of
     2, a value that the spec reserves as never assigned. No release
     can send it, so it is a sender's bug. It refuses the message, as
     before (§2 item 4).
   - Every field of a critical element is critical, unless its spec
     says it is optional. Every field of an element that may be ignored
     is optional, unless its spec says it is critical (a STATUS record's
     state, rule 6).
6. **What a refusal is.** An unknown critical field, or an unknown
   value in a critical field, refuses the smallest thing that a receiver
   may ignore:
   - in a critical element: the message, as an unknown critical element
     does (§3);
   - in an element that may be ignored: that element alone. It is
     dropped as an unknown element is (§2 item 2), and changes nothing;
   - in a record of a list: that record alone. The element keeps its
     other records.

   An element that is mandatory where it stands (ROOT and HOST in a
   client's first screen, `screen.md` §5.8) can get no critical field
   or critical value: a receiver that dropped it would refuse the
   message for the missing element.
7. **Records.** A list of records in an element is a varint count, then
   each record as a varint length and a body of §8.1's layout. The count
   and each length are bounded before use: the count by the list's
   bound, each length by the bytes left. A record can then grow as an
   element does.
8. **Padded bodies.** A channel frame is padded with zeros to its size
   (`agent.md` §5.1). Its padding is part of the tail. So a field added
   later must read all zeros as "absent", because a frame from an older
   sender has zeros where the field goes.
9. **Canonical.** An encoder writes every field that protocol 1
   defines, and no tail. There is one exception: an optional field at
   the end of an element is left out when it is 0, and so is each
   optional field before it that is also 0. A field that is 0 is written
   when a later field that is not 0 follows it. Thus each value has one
   encoding, the shortest one, as DER does for a field at its default
   (Dan, 2026-12-27). A receiver accepts a trailing field of 0 too, and
   reads it as absent (rule 8). A receiver checks that what it read
   re-encodes to the known part of what it got (§7 item 4); a trailing
   field of 0 is not part of that check. Each format's spec says which
   of its fields are left out this way, and tests both forms.

The cost is nothing for an element whose fields are already
self-delimiting. Where a field took the rest of the body before and its
element now takes a tail, it costs one or two bytes for the field's
length: the screen's string ops, and each STATUS record's length. Each
format's spec gives its costs.

**Which fields are critical.** §3's test, for each field: a field is
critical when a receiver that used the element without it would do
something the sender did not ask for in a way that matters.

### 8.3 Prior art

- **Cap'n Proto** structs: a struct pointer gives the sizes of the
  struct's data and pointer sections. A reader of an older schema
  ignores the fields past the end of its own. A reader of a newer
  schema reads a field past the end of a section as its default
  [Cap'n Proto encoding spec, "Structs"]. Rules 2 and 4 are the same
  idea; `c` adds a critical section in front.
- **ASN.1 extension marker**: a type written with `...` takes later
  components after the marker, and an older decoder skips them
  [ITU-T X.680, extensibility; ITU-T X.691 for the PER encoding]. The
  tail is the same thing.
- **QUIC transport parameters**: an endpoint must ignore a transport
  parameter that it does not support [RFC 9000 §7.4.2]. **TLS**: a
  server ignores an extension that it does not know in a ClientHello
  [RFC 8446 §4.2], and GREASE values keep receivers honest about it
  [RFC 8701]. These are rules for elements (§2). The critical length
  is X.509's critical flag (§0), moved inside the element.
