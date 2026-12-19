package ipc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"

	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/screen"
)

// Peer is one of the server's roles, as an end of a socketpair.
type Peer uint8

const (
	Launcher Peer = iota + 1
	Spawner
	Proto
	Emu
	// ForwardRole is the forward role (server.md §2.14): it and the
	// spawner exchange only ForwardRequest and ForwardAnswer, never a
	// Message.
	ForwardRole
)

func (p Peer) String() string {
	switch p {
	case Launcher:
		return "launcher"
	case Spawner:
		return "spawner"
	case Proto:
		return "proto"
	case Emu:
		return "emu"
	case ForwardRole:
		return "forward"
	}
	return "unknown"
}

// Limits of server.md §3.3 and §8. ipc imports nothing of the roles'
// packages (architecture §1), only hostname, the one rule for a claimed
// name, so the bounds it shares with screen, emu and handshake are restated
// here, and the server's tests check they agree.
const (
	// MaxMessage bounds every message, well under the default
	// net.core.wmem_default (212992) that bounds one seqpacket message, so
	// no host needs tuning [derived].
	MaxMessage = 65536
	// MaxOutput is the most program output in one Output: proto reads the
	// pty in 16 KiB chunks [derived].
	MaxOutput = 16384
	// MaxReplies is the most reply bytes emu may send for one request:
	// tuios' longest single answers are hundreds of bytes [derived, S2].
	MaxReplies = 4096
	// MaxFragment is the largest Update fragment: what is left of a
	// message after its type and flags.
	MaxFragment = MaxMessage - 2
	// MaxClientLine and MaxCredentialLine are bootstrap.md §6.2 and §6.3's.
	MaxClientLine     = 8192
	MaxCredentialLine = 2048
	// MaxExitReason and MaxFailed bound the human-readable texts.
	MaxExitReason = 200
	MaxFailed     = 512
	// MaxCols and MaxRows are screen.MaxCols and screen.MaxRows (D23).
	MaxCols = 1000
	MaxRows = 500
	// MaxScrollbackCells is ten times D23's budget, room for the
	// configurable clamp.
	MaxScrollbackCells = 10 * 1_000_000
	// PublicKeySize is an X-Wing encapsulation key (D20, S1).
	PublicKeySize = 1216
	// MaxEmuPause is the longest EmuPaused, an hour.
	MaxEmuPause = 3600
	// MaxSessionName is bootstrap.MaxSessionName (bootstrap.md §6.2).
	MaxSessionName = 32
	// CredentialIDSize is a credential id (D20, transport.md §3.4).
	CredentialIDSize = 8
)

// The types of server.md §3.2. The high nibble names the direction.
const (
	typeStart       = 0x01
	typeEmuLink     = 0x02
	typeShellExit   = 0x03
	typeAgentConn   = 0x04
	typeResume      = 0x05
	typeEmuPaused   = 0x06
	typeRoot        = 0x07
	typeHome        = 0x08
	typeUIConn      = 0x09
	typeForwardConn = 0x0A
	typeSessions    = 0x0C
	typeInit        = 0x10
	typeOutput      = 0x11
	typeResize      = 0x12
	typeFlush       = 0x13
	typeRecolor     = 0x14
	typeUpdate      = 0x20
	typeReplies     = 0x21
	typeCredential  = 0x30
	typeExit        = 0x31
	typeKillEmu     = 0x32
	typeAttached    = 0x33
	typeDetached    = 0x34
	typeFirstOutput = 0x35
	typeDescribe    = 0x36
	typeForward     = 0x37
	typeReceived    = 0x39
	// 0x40 to 0x4F are the attach protocol, open across releases
	// (server.md §2.8); everything else is private to one build, and
	// closed.
	typeClientLine   = 0x40
	typeReady        = 0x41
	typeFailed       = 0x42
	typeHangup       = 0x43
	typeHangupIfIdle = 0x44
	// typeReached is the first type of the half that may be ignored: a
	// spawner that does not know it skips it and resumes as before.
	typeReached = 0x48
	// attachIgnorable is the attach protocol's critical mark: a type of
	// 0x48 to 0x4F that this build does not know may be skipped, while
	// one of 0x40 to 0x47 is refused like any malformed message
	// (server.md §2.8, versioning.md §3).
	attachIgnorable = 0x08
)

// MaxSkipped is how many attach messages of types this build does not know
// one connection skips before it refuses the next (server.md §2.8)
// [choice: no exchange needs more].
const MaxSkipped = 4

// ErrSkipped is Parse's answer to an attach message this build does not
// know whose type says it may be ignored (server.md §2.8): not malformed,
// but nothing to act on, and Conn.Recv reads past it.
var ErrSkipped = errors.New("ipc: an attach message this build does not know, which may be ignored")

// skippable says whether t, from from to to, is an attach message this
// build does not know that may be ignored: only between a launcher (or
// lister) and a spawner, the one pair of peers that may be different
// releases, and only of the ignorable half of the attach range.
func skippable(from, to Peer, t byte) bool {
	attach := from == Launcher && to == Spawner || from == Spawner && to == Launcher
	_, known := routes[t]
	return attach && !known && t&0xf0 == typeClientLine&0xf0 && t&attachIgnorable != 0
}

// Message is one IPC message.
type Message interface {
	typ() byte
}

// Start is the spawner's first message to proto: what proto needs to mint
// the credential and serve the session. Only proto holds keys (S4), so the
// spawner hands over the client's public key and the facts the credential
// line must carry, which it checks when the line comes back (§3.4).
type Start struct {
	// Jump is flags bit 0: a jump session, with no pty, emu or shell
	// (server.md §2.12). It carries the UDP socket alone, proto expects
	// no EmuLink, and it ignores Cols, Rows and Colors.
	Jump bool
	// Sessions is flags bit 1: a sessions session, with no pty, emu or
	// shell (server.md §2.16). As with Jump, it carries the UDP socket
	// alone, and proto ignores Cols, Rows and Colors. A Start has at most
	// one of Jump and Sessions.
	Sessions   bool
	Cols, Rows uint16
	// Port is the bound UDP port.
	Port uint16
	// Addr is the address advertised to the client, or the zero Addr for
	// none (the line's "-").
	Addr netip.Addr
	// ClientPublic is the client's one-shot X-Wing key (D20).
	ClientPublic []byte
	// Name is the session's (D8 R2), which proto puts in every credential
	// line it mints: 1..MaxSessionName bytes, checked by the spawner as an
	// sname before it sends it, and here only for its length and bytes.
	Name string
	// Colors are the client's, the ClientLine's colors (G7), for the
	// first emu's Init.
	Colors Colors
	// ClientHost is the name the client claimed for its machine, the
	// ClientLine's host (bootstrap.md §6.2), or "" for none. Proto gives
	// it to Mint, so a REVOKED frame can name this client (transport.md
	// §8.3).
	ClientHost string
	UDP        *os.File // the bound socket, never connected
	PTY        *os.File // the master; nil in a jump session
}

// startJump and startSessions are Start's flags bits 0 and 1 (server.md
// §3.3).
const (
	startJump     = 0x01
	startSessions = 0x02
)

// NoPTY says whether the Start is for a session with no pty: a jump
// session or a sessions session. It then carries the UDP socket alone.
func (m Start) NoPTY() bool { return m.Jump || m.Sessions }

// EmuEnd is how the previous emu ended, as an EmuLink tells proto.
type EmuEnd uint8

const (
	EmuFirst     EmuEnd = 0 // no previous emu
	EmuExited    EmuEnd = 1
	EmuSignalled EmuEnd = 2 // includes a seccomp SIGSYS
	EmuMemory    EmuEnd = 3 // over its memory limit
	EmuKilled    EmuEnd = 4 // killed because proto asked
)

// EmuLink hands proto its end of a new emu's socketpair: once after Start,
// then once per restart.
type EmuLink struct {
	Generation uint32
	Reason     EmuEnd
	// Status is the previous emu's exit code, or minus its signal.
	Status int32
	Conn   *os.File
}

// AgentConn hands proto one connection accepted on the session's agent
// socket (server.md §2.7, §3.3), non-blocking so proto can wrap it inside
// its sandbox. Proto serves it over an agent channel or closes it.
type AgentConn struct{ Conn *os.File }

// Origin is who made a connection to the session socket, as the spawner
// measured it by SO_PEERCRED (server.md §2.13, jump.md §11.1).
type Origin uint8

const (
	// OriginUser is a process of the session's own user.
	OriginUser Origin = 0
	// OriginRoot is a process of root.
	OriginRoot Origin = 1
)

func (o Origin) String() string {
	switch o {
	case OriginUser:
		return "user"
	case OriginRoot:
		return "root"
	}
	return "unknown"
}

// UIConn hands proto one connection accepted on the session socket
// (server.md §2.13, §3.3), non-blocking as AgentConn's, with the origin
// the spawner measured. Proto reads its lines; the spawner reads none.
type UIConn struct {
	Origin Origin
	Conn   *os.File
}

// ShellExit tells proto the login shell has exited.
type ShellExit struct{ Status int32 }

// Resume asks proto for a credential for its own session, bound to a
// resuming client's one-shot key (D8, server.md §2.6). The spawner has
// checked the key; proto answers with exactly one Credential.
type Resume struct {
	ClientPublic []byte
	// Addr is the address the credential line must carry, or the zero
	// Addr for none (the line's "-"): the address this attach's ssh
	// reached if it gave one, else the session's own (server.md §2.2).
	Addr netip.Addr
	// Colors are the resuming client's (G7). Proto gives them to emu only
	// when a client connects with the credential it mints (server.md
	// §3.6).
	Colors Colors
	// ClientHost is as Start's: the resuming client's claimed name.
	ClientHost string
}

// EmuPaused tells proto that emu's restart budget is spent and no emu
// will start for Seconds (server.md §5.2).
type EmuPaused struct{ Seconds uint16 }

// Root tells proto whether the process at the far keyboard, the leader of
// the pty's foreground process group, runs as uid 0, as the spawner
// measured it (server.md §2.9, screen.md §4.8). Only the spawner can: proto
// cannot open /proc inside its sandbox. Sent only when it changes.
type Root struct{ Root bool }

// Home tells proto the home directory of the process at the far
// keyboard, from HOME in its environment, as the spawner measured it, or
// "" when it is not known (server.md §2.10, screen.md §4.9). Like Root,
// only the spawner can read /proc. Sent only when it changes. Parse
// takes only a home that screen.ValidHome passes.
type Home struct{ Home string }

// Init is proto's first request on each emu: the size and the colours emu
// answers colour queries with.
type Init struct {
	Cols, Rows      uint16
	ScrollbackCells uint32
	Colors          Colors
}

// Colors are screen.Colors as IPC carries them, each a screen.Color value:
// the attached client's foreground, background, 16 palette colours and
// cursor colour, which emu answers OSC 10, 11, 4 and 12 with (G7). 0 is
// not known.
type Colors struct {
	Foreground, Background uint32
	Palette                [16]uint32
	Cursor                 uint32
}

// colorsSize is Colors on the wire: 19 colours of 4 bytes.
const colorsSize = 19 * 4

// Recolor changes the colours emu answers colour queries with, when
// another client attaches (G7, server.md §3.3).
type Recolor struct{ Colors Colors }

// Output is program output for emu to parse.
type Output struct{ Data []byte }

// Resize changes emu's window size. proto sets the pty's own with
// TIOCSWINSZ on the master.
type Resize struct{ Cols, Rows uint16 }

// Flush asks emu for its screen with no new output, to release a screen
// held under synchronised output (screen.md §6.3).
type Flush struct{}

// Update is one fragment of emu's answer: a screen diff in the client's own
// format. A diff is a run of fragments ending in one with More clear.
type Update struct {
	More bool
	// Held says, on the last fragment, that emu's snapshot was held under
	// synchronised output (mode 2026).
	Held     bool
	Fragment []byte
}

// Replies are emu's answers to the program's queries in the request's
// output, which proto passes on only if they match the reply grammar.
type Replies struct{ Data []byte }

// Credential is proto's answer to Start: the line the spawner prints,
// already encoded, with its newline.
type Credential struct{ Line []byte }

// ExitCode is why proto ended the session.
type ExitCode uint8

const (
	ShellExited ExitCode = 1
	// 2 was "the client closed" and is refused since the resume slice: a
	// client leaving never ends a session (bootstrap.md §9.3).
	NoClient ExitCode = 3
	// 4 was "emu failed" and is refused: an emu failure never ends a
	// session (server.md §5.2).
	ExitError ExitCode = 5
	// JumpEnded ends a jump session: its client sent END, or nothing
	// authentic came for JumpIdle (server.md §2.12).
	JumpEnded ExitCode = 6
)

// Exit tells the spawner the session is over and why.
type Exit struct {
	Code   ExitCode
	Reason string
}

// KillReason is why proto wants emu killed.
type KillReason uint8

const (
	KillDeadline  KillReason = 1 // a request outstanding for longer than T4
	KillViolation KillReason = 2 // emu broke the protocol (server.md §3.5)
)

// KillEmu asks the spawner to kill emu generation Generation and start
// another.
type KillEmu struct {
	Generation uint32
	Why        KillReason
}

// Attached tells the spawner a client has confirmed a credential, or that
// a client proto had reported silent is heard again: the first stops its
// backstop timer (bootstrap.md §4.5), and each is what the attach socket's
// greeting says (server.md §2.6). Credential is the id the connection was
// made with, the greeting's holder; Peer is the client's validated
// address, or the zero AddrPort while it has none; Host is the name that
// client claimed, the greeting's peer-host, or "" for none.
type Attached struct {
	Credential [CredentialIDSize]byte
	Peer       netip.AddrPort
	Host       string
}

// Detached tells the spawner the attached client has gone, with no other
// in its place: the session waits for a resume (server.md §2.4).
type Detached struct{}

// FirstOutput tells the spawner the shell has written its first output
// to the pty, its prompt as a rule, so -type's text can be typed after it
// and show once (bootstrap.md §9.2.3). Only proto reads the master, so
// only proto can tell.
type FirstOutput struct{}

// Received tells the spawner proto has the fd of a message that carried
// one to it: an AgentConn, a UIConn or a ForwardConn with status 0. Of is
// that message's type. Proto sends one for each such message, in the
// order they came, and the spawner keeps its copy of each fd until its
// Received comes (server.md §3.3). On darwin a socket whose only
// references are in flight can be flushed by the kernel's collector of
// in-flight descriptors, so the sender must not let go of it first.
type Received struct {
	Of byte
}

// ReceivedFor is proto's Received for m, and whether m is a message that
// proto acknowledges: one of the spawner's that carries an fd proto
// keeps, past the bootstrap (EmuLink is held until emu exits instead).
func ReceivedFor(m Message) (Received, bool) {
	switch m := m.(type) {
	case AgentConn, UIConn:
		return Received{Of: m.typ()}, true
	case ForwardConn:
		if m.Status == ForwardOK {
			return Received{Of: typeForwardConn}, true
		}
	}
	return Received{}, false
}

// Describe tells the spawner what the program at the keyboard says of
// itself, for the greeting's title and status fields (server.md §3.3,
// bootstrap.md §9.2.1): the screen's title, and the program status
// record a pane shows. Proto sends it when either changes.
type Describe struct {
	// Title is the screen's title, which screen.ValidTitle passes, or ""
	// for none.
	Title string
	// State is 0 for no record, else the record's state.
	State screen.StatusState
	// Progress is 0 to 100 for a working or blocked record that said how
	// far it is, and screen.NoProgress otherwise.
	Progress uint8
	// App is the record's app or its nearest ancestor's, which
	// screen.ValidStatusApp passes, or "".
	App string
}

// ClientLine is the bootstrap line, as the launcher read it from ssh's
// stdin, with its newline.
type ClientLine struct{ Line []byte }

// Ready is the spawner's word that the session is up, with the credential
// line for the launcher to print.
type Ready struct{ Line []byte }

// Failed is the spawner's word that the session did not start, and why.
type Failed struct{ Text string }

// Hangup asks a session's spawner, over its attach socket, to hang the
// shell up: `mosey -kill` (bootstrap.md §9.5).
type Hangup struct{}

// Reached tells a session's spawner, over its attach socket and before
// the ClientLine of a resume, the address that this attach's ssh reached:
// the launcher's own SSH_CONNECTION, by the same rules as at a start
// (server.md §2.2, §2.6). Addr is never the zero Addr: a launcher with no
// address sends no Reached.
type Reached struct{ Addr netip.Addr }

// HangupIfIdle asks a session's spawner, over its attach socket, to hang
// the shell up only if Credential still holds (or last held) the session
// and the shell is idle: local `mosey -close-if-idle` (server.md §2.4).
type HangupIfIdle struct {
	Credential [CredentialIDSize]byte
}

func (Start) typ() byte        { return typeStart }
func (EmuLink) typ() byte      { return typeEmuLink }
func (ShellExit) typ() byte    { return typeShellExit }
func (AgentConn) typ() byte    { return typeAgentConn }
func (Resume) typ() byte       { return typeResume }
func (EmuPaused) typ() byte    { return typeEmuPaused }
func (Root) typ() byte         { return typeRoot }
func (Home) typ() byte         { return typeHome }
func (UIConn) typ() byte       { return typeUIConn }
func (Init) typ() byte         { return typeInit }
func (Output) typ() byte       { return typeOutput }
func (Resize) typ() byte       { return typeResize }
func (Flush) typ() byte        { return typeFlush }
func (Recolor) typ() byte      { return typeRecolor }
func (Update) typ() byte       { return typeUpdate }
func (Replies) typ() byte      { return typeReplies }
func (Credential) typ() byte   { return typeCredential }
func (Exit) typ() byte         { return typeExit }
func (KillEmu) typ() byte      { return typeKillEmu }
func (Attached) typ() byte     { return typeAttached }
func (Detached) typ() byte     { return typeDetached }
func (FirstOutput) typ() byte  { return typeFirstOutput }
func (Describe) typ() byte     { return typeDescribe }
func (Received) typ() byte     { return typeReceived }
func (ClientLine) typ() byte   { return typeClientLine }
func (Ready) typ() byte        { return typeReady }
func (Failed) typ() byte       { return typeFailed }
func (Hangup) typ() byte       { return typeHangup }
func (HangupIfIdle) typ() byte { return typeHangupIfIdle }
func (Reached) typ() byte      { return typeReached }
func (Forward) typ() byte      { return typeForward }
func (ForwardConn) typ() byte  { return typeForwardConn }

// route is who may send a type to whom, and how many fds it carries:
// anyFDs for a type whose count depends on its fields (fdCount).
type route struct {
	from, to Peer
	fds      int
}

// anyFDs marks a route whose message says how many fds it carries.
const anyFDs = -1

var routes = map[byte]route{
	typeStart:        {Spawner, Proto, anyFDs},
	typeEmuLink:      {Spawner, Proto, 1},
	typeShellExit:    {Spawner, Proto, 0},
	typeAgentConn:    {Spawner, Proto, 1},
	typeResume:       {Spawner, Proto, 0},
	typeEmuPaused:    {Spawner, Proto, 0},
	typeRoot:         {Spawner, Proto, 0},
	typeHome:         {Spawner, Proto, 0},
	typeUIConn:       {Spawner, Proto, 1},
	typeForwardConn:  {Spawner, Proto, anyFDs},
	typeSessions:     {Spawner, Proto, 0},
	typeInit:         {Proto, Emu, 0},
	typeOutput:       {Proto, Emu, 0},
	typeResize:       {Proto, Emu, 0},
	typeFlush:        {Proto, Emu, 0},
	typeRecolor:      {Proto, Emu, 0},
	typeUpdate:       {Emu, Proto, 0},
	typeReplies:      {Emu, Proto, 0},
	typeCredential:   {Proto, Spawner, 0},
	typeExit:         {Proto, Spawner, 0},
	typeKillEmu:      {Proto, Spawner, 0},
	typeAttached:     {Proto, Spawner, 0},
	typeDetached:     {Proto, Spawner, 0},
	typeFirstOutput:  {Proto, Spawner, 0},
	typeDescribe:     {Proto, Spawner, 0},
	typeForward:      {Proto, Spawner, 0},
	typeReceived:     {Proto, Spawner, 0},
	typeClientLine:   {Launcher, Spawner, 0},
	typeReady:        {Spawner, Launcher, 0},
	typeFailed:       {Spawner, Launcher, 0},
	typeHangup:       {Launcher, Spawner, 0},
	typeHangupIfIdle: {Launcher, Spawner, 0},
	typeReached:      {Launcher, Spawner, 0},
}

// ErrMalformed is wrapped by every refusal of a message: a violation by the
// peer, never something to skip (server.md §3.1).
var ErrMalformed = errors.New("ipc: malformed message")

func malformed(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMalformed, fmt.Sprintf(format, args...))
}

// files is the fds a message carries, in order.
func files(m Message) []*os.File {
	switch m := m.(type) {
	case Start:
		if m.NoPTY() {
			return []*os.File{m.UDP}
		}
		return []*os.File{m.UDP, m.PTY}
	case EmuLink:
		return []*os.File{m.Conn}
	case AgentConn:
		return []*os.File{m.Conn}
	case UIConn:
		return []*os.File{m.Conn}
	case ForwardConn:
		if m.Status == ForwardOK {
			return []*os.File{m.Conn}
		}
	}
	return nil
}

// fdCount is how many fds m must arrive with: its route's count, or for
// ForwardConn one with status 0 and none with any other, and for Start
// two, or one in a jump session (server.md §3.3).
func fdCount(m Message) int {
	switch m := m.(type) {
	case ForwardConn:
		if m.Status == ForwardOK {
			return 1
		}
		return 0
	case Start:
		if m.NoPTY() {
			return 1
		}
		return 2
	}
	return routes[m.typ()].fds
}

// withFiles is m with fs attached; fs has the count routes says.
func withFiles(m Message, fs []*os.File) Message {
	switch v := m.(type) {
	case Start:
		v.UDP = fs[0]
		if !v.NoPTY() {
			v.PTY = fs[1]
		}
		return v
	case EmuLink:
		v.Conn = fs[0]
		return v
	case AgentConn:
		v.Conn = fs[0]
		return v
	case UIConn:
		v.Conn = fs[0]
		return v
	case ForwardConn:
		v.Conn = fs[0]
		return v
	}
	return m
}

// Marshal encodes m without its fds, refusing anything Parse would: a
// message is checked before it is sent as well as when it arrives, so a
// bug shows up on the side that has it.
func Marshal(m Message) ([]byte, error) {
	b := []byte{m.typ()}
	switch m := m.(type) {
	case Start:
		var flags byte
		if m.Jump {
			flags |= startJump
		}
		if m.Sessions {
			flags |= startSessions
		}
		b = append(b, flags)
		b = binary.BigEndian.AppendUint16(b, m.Cols)
		b = binary.BigEndian.AppendUint16(b, m.Rows)
		b = binary.BigEndian.AppendUint16(b, m.Port)
		b = appendAddr(b, m.Addr)
		b = append(b, m.ClientPublic...)
		b = append(append(b, byte(len(m.Name))), m.Name...)
		b = appendColors(b, m.Colors)
		b = appendHost(b, m.ClientHost)
	case EmuLink:
		b = binary.BigEndian.AppendUint32(b, m.Generation)
		b = append(b, byte(m.Reason))
		b = binary.BigEndian.AppendUint32(b, uint32(m.Status))
	case ShellExit:
		b = binary.BigEndian.AppendUint32(b, uint32(m.Status))
	case Resume:
		b = append(b, m.ClientPublic...)
		b = appendAddr(b, m.Addr)
		b = appendColors(b, m.Colors)
		b = appendHost(b, m.ClientHost)
	case EmuPaused:
		b = binary.BigEndian.AppendUint16(b, m.Seconds)
	case Root:
		if m.Root {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	case Home:
		b = append(b, m.Home...)
	case UIConn:
		b = append(b, byte(m.Origin))
	case Received:
		b = append(b, m.Of)
	case Init:
		b = binary.BigEndian.AppendUint16(b, m.Cols)
		b = binary.BigEndian.AppendUint16(b, m.Rows)
		b = binary.BigEndian.AppendUint32(b, m.ScrollbackCells)
		b = appendColors(b, m.Colors)
	case Recolor:
		b = appendColors(b, m.Colors)
	case Output:
		b = append(b, m.Data...)
	case Resize:
		b = binary.BigEndian.AppendUint16(b, m.Cols)
		b = binary.BigEndian.AppendUint16(b, m.Rows)
	case Attached:
		b = append(b, m.Credential[:]...)
		b = appendAddr(b, m.Peer.Addr())
		if m.Peer.Addr().IsValid() {
			b = binary.BigEndian.AppendUint16(b, m.Peer.Port())
		}
		b = appendHost(b, m.Host)
	case Describe:
		b = append(b, byte(m.State), m.Progress, byte(len(m.App)))
		b = append(append(b, m.App...), m.Title...)
	case Flush, Detached, FirstOutput, AgentConn, Hangup:
	case Update:
		var flags byte
		if m.More {
			flags |= updateMore
		}
		if m.Held {
			flags |= updateHeld
		}
		b = append(append(b, flags), m.Fragment...)
	case Replies:
		b = append(b, m.Data...)
	case Credential:
		b = append(b, m.Line...)
	case Exit:
		b = append(append(b, byte(m.Code)), m.Reason...)
	case KillEmu:
		b = binary.BigEndian.AppendUint32(b, m.Generation)
		b = append(b, byte(m.Why))
	case ClientLine:
		b = append(b, m.Line...)
	case Ready:
		b = append(b, m.Line...)
	case Failed:
		b = append(b, m.Text...)
	case HangupIfIdle:
		b = append(b, m.Credential[:]...)
	case Reached:
		b = appendAddr(b, m.Addr)
	case Forward:
		b = binary.BigEndian.AppendUint32(b, m.ID)
		b = appendForwardRequest(b, ForwardRequest{Kind: m.Kind, Port: m.Port, Host: m.Host})
	case Sessions:
		if len(m.Records) > MaxSessionRecords {
			return nil, fmt.Errorf("ipc: %d session records, over %d", len(m.Records), MaxSessionRecords)
		}
		b = appendSessions(b, m)
	case ForwardConn:
		if m.Status != ForwardOK && m.Addr.IsValid() {
			return nil, fmt.Errorf("ipc: a ForwardConn with status %d has an address", m.Status)
		}
		b = binary.BigEndian.AppendUint32(b, m.ID)
		b = appendForwardResult(b, m.Status, m.Addr)
	default:
		return nil, fmt.Errorf("ipc: cannot marshal %T", m)
	}
	r := routes[m.typ()]
	if _, err := Parse(r.from, r.to, b); err != nil {
		return nil, fmt.Errorf("ipc: refusing to send %T: %w", m, err)
	}
	return b, nil
}

const (
	updateMore = 1 << 0
	updateHeld = 1 << 1
)

// Parse decodes one message that from sent to, refusing anything outside
// its type's fixed layout, and any type that does not travel that way. A
// message that carries fds comes back without them; Conn.Recv attaches
// them.
func Parse(from, to Peer, b []byte) (Message, error) {
	if len(b) == 0 {
		return nil, malformed("empty")
	}
	if len(b) > MaxMessage {
		return nil, malformed("%d bytes is over %d", len(b), MaxMessage)
	}
	t := b[0]
	if skippable(from, to, t) {
		return nil, ErrSkipped
	}
	r, ok := routes[t]
	if !ok {
		return nil, malformed("unknown type %#02x", t)
	}
	if r.from != from || r.to != to {
		return nil, malformed("type %#02x does not travel from %s to %s", t, from, to)
	}
	body := b[1:]
	fixed := func(n int) error {
		if len(body) != n {
			return malformed("type %#02x is %d bytes, not %d", t, len(b), n+1)
		}
		return nil
	}
	ranged := func(lo, hi int) error {
		if len(body) < lo || len(body) > hi {
			return malformed("type %#02x carries %d bytes, not %d..%d", t, len(body), lo, hi)
		}
		return nil
	}
	u16 := func(i int) uint16 { return binary.BigEndian.Uint16(body[i:]) }
	u32 := func(i int) uint32 { return binary.BigEndian.Uint32(body[i:]) }

	switch t {
	case typeStart:
		if len(body) < 8 {
			return nil, malformed("Start is short")
		}
		if body[0]&^(startJump|startSessions) != 0 || body[0] == startJump|startSessions {
			return nil, malformed("Start has flags %#02x", body[0])
		}
		m := Start{Jump: body[0]&startJump != 0, Sessions: body[0]&startSessions != 0, Cols: u16(1), Rows: u16(3), Port: u16(5)}
		if err := size(m.Cols, m.Rows); err != nil {
			return nil, err
		}
		if m.Port == 0 {
			return nil, malformed("Start has port 0")
		}
		addr, rest, err := parseAddr(body[7:], "Start")
		if err != nil {
			return nil, err
		}
		m.Addr = addr
		if !advertisable(m.Addr) {
			return nil, malformed("Start advertises %s", m.Addr)
		}
		if len(rest) < PublicKeySize+2 {
			return nil, malformed("Start's public key and name are %d bytes", len(rest))
		}
		pub := rest[:PublicKeySize]
		n := int(rest[PublicKeySize])
		rest = rest[PublicKeySize+1:]
		if n < 1 || n > MaxSessionName || n > len(rest) {
			return nil, malformed("Start's name is said to be %d bytes, with %d left", n, len(rest))
		}
		name := rest[:n]
		if !printable(name) || bytes.IndexByte(name, ' ') >= 0 {
			return nil, malformed("Start's name is not printable ASCII")
		}
		colors, rest, err := parseColors(rest[n:], "Start")
		if err != nil {
			return nil, err
		}
		host, err := parseHost(rest, "Start")
		if err != nil {
			return nil, err
		}
		m.ClientPublic = append([]byte(nil), pub...)
		m.Name, m.Colors, m.ClientHost = string(name), colors, host
		return m, nil
	case typeEmuLink:
		if err := fixed(9); err != nil {
			return nil, err
		}
		m := EmuLink{Generation: u32(0), Reason: EmuEnd(body[4]), Status: int32(u32(5))}
		if m.Generation == 0 {
			return nil, malformed("EmuLink generation 0")
		}
		if m.Reason > EmuKilled {
			return nil, malformed("EmuLink reason %d", m.Reason)
		}
		if (m.Reason == EmuFirst) != (m.Generation == 1) || (m.Reason == EmuFirst && m.Status != 0) {
			return nil, malformed("EmuLink generation %d, reason %d, status %d", m.Generation, m.Reason, m.Status)
		}
		return m, nil
	case typeAgentConn:
		return AgentConn{}, fixed(0)
	case typeShellExit:
		if err := fixed(4); err != nil {
			return nil, err
		}
		return ShellExit{Status: int32(u32(0))}, nil
	case typeResume:
		if len(body) < PublicKeySize {
			return nil, malformed("Resume's public key is %d bytes, not %d", len(body), PublicKeySize)
		}
		addr, rest, err := parseAddr(body[PublicKeySize:], "Resume")
		if err != nil {
			return nil, err
		}
		if !advertisable(addr) {
			return nil, malformed("Resume advertises %s", addr)
		}
		colors, rest, err := parseColors(rest, "Resume")
		if err != nil {
			return nil, err
		}
		host, err := parseHost(rest, "Resume")
		if err != nil {
			return nil, err
		}
		return Resume{ClientPublic: append([]byte(nil), body[:PublicKeySize]...), Addr: addr, Colors: colors, ClientHost: host}, nil
	case typeEmuPaused:
		if err := fixed(2); err != nil {
			return nil, err
		}
		m := EmuPaused{Seconds: u16(0)}
		if m.Seconds == 0 || m.Seconds > MaxEmuPause {
			return nil, malformed("EmuPaused for %d s", m.Seconds)
		}
		return m, nil
	case typeRoot:
		if err := fixed(1); err != nil {
			return nil, err
		}
		if body[0] > 1 {
			return nil, malformed("Root %#02x, not 0 or 1", body[0])
		}
		return Root{Root: body[0] == 1}, nil
	case typeUIConn:
		if err := fixed(1); err != nil {
			return nil, err
		}
		if body[0] > byte(OriginRoot) {
			return nil, malformed("UIConn origin %d", body[0])
		}
		return UIConn{Origin: Origin(body[0])}, nil
	case typeSessions:
		m, err := parseSessions(body)
		if err != nil {
			return nil, err
		}
		return m, nil
	case typeHome:
		if err := ranged(0, screen.MaxCwd); err != nil {
			return nil, err
		}
		if !screen.ValidHome(string(body)) {
			return nil, malformed("Home outside the allow-list")
		}
		return Home{Home: string(body)}, nil
	case typeInit:
		if err := fixed(8 + colorsSize); err != nil {
			return nil, err
		}
		m := Init{Cols: u16(0), Rows: u16(2), ScrollbackCells: u32(4)}
		if err := size(m.Cols, m.Rows); err != nil {
			return nil, err
		}
		if m.ScrollbackCells == 0 || m.ScrollbackCells > MaxScrollbackCells {
			return nil, malformed("Init scrollback %d cells", m.ScrollbackCells)
		}
		c, _, err := parseColors(body[8:], "Init")
		if err != nil {
			return nil, err
		}
		m.Colors = c
		return m, nil
	case typeRecolor:
		if err := fixed(colorsSize); err != nil {
			return nil, err
		}
		c, _, err := parseColors(body, "Recolor")
		if err != nil {
			return nil, err
		}
		return Recolor{Colors: c}, nil
	case typeOutput:
		if err := ranged(1, MaxOutput); err != nil {
			return nil, err
		}
		return Output{Data: append([]byte(nil), body...)}, nil
	case typeResize:
		if err := fixed(4); err != nil {
			return nil, err
		}
		m := Resize{Cols: u16(0), Rows: u16(2)}
		return m, size(m.Cols, m.Rows)
	case typeFlush:
		return Flush{}, fixed(0)
	case typeUpdate:
		if err := ranged(1, MaxFragment+1); err != nil {
			return nil, err
		}
		flags := body[0]
		if flags&^(updateMore|updateHeld) != 0 {
			return nil, malformed("Update flags %#02x", flags)
		}
		if flags&updateMore != 0 && flags&updateHeld != 0 {
			// HELD describes the whole answer, so it rides only on the
			// last fragment.
			return nil, malformed("Update is HELD with MORE")
		}
		return Update{More: flags&updateMore != 0, Held: flags&updateHeld != 0, Fragment: append([]byte(nil), body[1:]...)}, nil
	case typeReplies:
		if err := ranged(1, MaxReplies); err != nil {
			return nil, err
		}
		return Replies{Data: append([]byte(nil), body...)}, nil
	case typeCredential, typeReady:
		if err := line(body, MaxCredentialLine); err != nil {
			return nil, err
		}
		if t == typeReady {
			return Ready{Line: append([]byte(nil), body...)}, nil
		}
		return Credential{Line: append([]byte(nil), body...)}, nil
	case typeExit:
		if err := ranged(1, 1+MaxExitReason); err != nil {
			return nil, err
		}
		m := Exit{Code: ExitCode(body[0])}
		switch m.Code {
		case ShellExited, NoClient, ExitError, JumpEnded:
		default:
			return nil, malformed("Exit code %d", m.Code)
		}
		if !printable(body[1:]) {
			return nil, malformed("Exit reason is not printable ASCII")
		}
		m.Reason = string(body[1:])
		return m, nil
	case typeKillEmu:
		if err := fixed(5); err != nil {
			return nil, err
		}
		m := KillEmu{Generation: u32(0), Why: KillReason(body[4])}
		if m.Generation == 0 || (m.Why != KillDeadline && m.Why != KillViolation) {
			return nil, malformed("KillEmu generation %d why %d", m.Generation, m.Why)
		}
		return m, nil
	case typeAttached:
		if len(body) < CredentialIDSize+1 {
			return nil, malformed("Attached is short")
		}
		m := Attached{Credential: [CredentialIDSize]byte(body[:CredentialIDSize])}
		addr, rest, err := parseAddr(body[CredentialIDSize:], "Attached")
		if err != nil {
			return nil, err
		}
		if addr.IsValid() {
			if len(rest) < 2 {
				return nil, malformed("Attached is %d bytes", len(b))
			}
			port := binary.BigEndian.Uint16(rest)
			if port == 0 {
				return nil, malformed("Attached has port 0")
			}
			m.Peer, rest = netip.AddrPortFrom(addr, port), rest[2:]
		}
		if m.Host, err = parseHost(rest, "Attached"); err != nil {
			return nil, err
		}
		return m, nil
	case typeDetached:
		return Detached{}, fixed(0)
	case typeFirstOutput:
		return FirstOutput{}, fixed(0)
	case typeDescribe:
		return parseDescribe(body)
	case typeReceived:
		if err := fixed(1); err != nil {
			return nil, err
		}
		switch body[0] {
		case typeAgentConn, typeUIConn, typeForwardConn:
			return Received{Of: body[0]}, nil
		}
		return nil, malformed("Received of type %#02x, which carries no fd proto keeps", body[0])
	case typeForward:
		if len(body) < 4 {
			return nil, malformed("Forward is short")
		}
		r, err := parseForwardRequest(body[4:], "Forward")
		if err != nil {
			return nil, err
		}
		return Forward{ID: u32(0), Kind: r.Kind, Port: r.Port, Host: r.Host}, nil
	case typeForwardConn:
		if len(body) < 4 {
			return nil, malformed("ForwardConn is short")
		}
		status, addr, err := parseForwardResult(body[4:], "ForwardConn")
		if err != nil {
			return nil, err
		}
		return ForwardConn{ID: u32(0), Status: status, Addr: addr}, nil
	case typeHangup:
		// Its fields, none, then a tail of fields from a later release,
		// skipped: an attach message, open to a later release
		// (server.md §2.8, versioning.md §8). MaxMessage bounds it.
		return Hangup{}, nil
	case typeHangupIfIdle:
		// The credential id, then a tail, skipped, as for Hangup.
		if len(body) < CredentialIDSize {
			return nil, malformed("HangupIfIdle is %d bytes", len(b))
		}
		return HangupIfIdle{Credential: [CredentialIDSize]byte(body[:CredentialIDSize])}, nil
	case typeReached:
		// The address, then a tail, skipped, as for Hangup.
		addr, _, err := parseAddr(body, "Reached")
		if err != nil {
			return nil, err
		}
		if !addr.IsValid() || !advertisable(addr) {
			return nil, malformed("Reached carries %s", addr)
		}
		return Reached{Addr: addr}, nil
	case typeClientLine:
		if err := line(body, MaxClientLine); err != nil {
			return nil, err
		}
		return ClientLine{Line: append([]byte(nil), body...)}, nil
	case typeFailed:
		if err := ranged(1, MaxFailed); err != nil {
			return nil, err
		}
		if !printable(body) {
			return nil, malformed("Failed text is not printable ASCII")
		}
		return Failed{Text: string(body)}, nil
	}
	return nil, malformed("unknown type %#02x", t)
}

// appendColors writes c as 19 big-endian screen.Color values: the
// foreground, the background, palette 0..15, then the cursor (server.md
// §3.3).
func appendColors(b []byte, c Colors) []byte {
	b = binary.BigEndian.AppendUint32(b, c.Foreground)
	b = binary.BigEndian.AppendUint32(b, c.Background)
	for _, p := range c.Palette {
		b = binary.BigEndian.AppendUint32(b, p)
	}
	return binary.BigEndian.AppendUint32(b, c.Cursor)
}

// parseColors reads appendColors' layout from the front of b and returns
// the rest. Every colour must be a ValidColor: both ends are this build,
// so anything else is a bug of the sender's.
func parseColors(b []byte, what string) (Colors, []byte, error) {
	if len(b) < colorsSize {
		return Colors{}, nil, malformed("%s's colours are %d bytes, not %d", what, len(b), colorsSize)
	}
	var all [19]uint32
	for i := range all {
		all[i] = binary.BigEndian.Uint32(b[4*i:])
		if !ValidColor(all[i]) {
			return Colors{}, nil, malformed("%s colour %#08x", what, all[i])
		}
	}
	return Colors{Foreground: all[0], Background: all[1], Palette: [16]uint32(all[2:18]), Cursor: all[18]}, b[colorsSize:], nil
}

// appendHost writes a claimed host name as its length, 0 for none, and its
// bytes. Marshal refuses what parseHost would, so a bad name is a bug of
// the sender's, found where it is.
func appendHost(b []byte, host string) []byte {
	return append(append(b, byte(len(host))), host...)
}

// parseHost reads appendHost's layout, which must be all of b: a length of
// 0, or of 1..hostname.Max and a hostname.ValidClaim of that length.
// Unlike the bootstrap lines, which drop a bad name, a bad one here is
// malformed: both ends are this build, and its sender checked it first.
func parseHost(b []byte, what string) (string, error) {
	if len(b) < 1 {
		return "", malformed("%s has no host name length", what)
	}
	if int(b[0]) != len(b)-1 {
		return "", malformed("%s's host name is %d bytes, said to be %d", what, len(b)-1, b[0])
	}
	if len(b) == 1 {
		return "", nil
	}
	if h := string(b[1:]); hostname.ValidClaim(h) {
		return h, nil
	}
	return "", malformed("%s's host name is not a host name", what)
}

// appendAddr writes an address as its family (0 for none, 4 or 6) and its
// bytes.
func appendAddr(b []byte, a netip.Addr) []byte {
	switch {
	case !a.IsValid():
		return append(b, 0)
	case a.Is4():
		v := a.As4()
		return append(append(b, 4), v[:]...)
	}
	v := a.As16()
	return append(append(b, 6), v[:]...)
}

// parseAddr reads appendAddr's layout from the front of b and returns the
// rest. It refuses a mapped or unspecified address, which no peer or
// advertised address may be, and a zone cannot be written.
func parseAddr(b []byte, what string) (netip.Addr, []byte, error) {
	if len(b) < 1 {
		return netip.Addr{}, nil, malformed("%s is short", what)
	}
	var a netip.Addr
	rest := b[1:]
	switch b[0] {
	case 0:
		return a, rest, nil
	case 4:
		if len(rest) < 4 {
			return a, nil, malformed("%s is short", what)
		}
		a, rest = netip.AddrFrom4([4]byte(rest[:4])), rest[4:]
	case 6:
		if len(rest) < 16 {
			return a, nil, malformed("%s is short", what)
		}
		a, rest = netip.AddrFrom16([16]byte(rest[:16])), rest[16:]
		if a.Is4In6() {
			return netip.Addr{}, nil, malformed("%s's address is IPv4 mapped", what)
		}
	default:
		return a, nil, malformed("%s has address family %d", what, b[0])
	}
	if a.IsUnspecified() {
		return netip.Addr{}, nil, malformed("%s has address %s", what, a)
	}
	return a, rest, nil
}

// advertisable says whether a, as parseAddr gave it, may be the address
// a credential line carries: none, or one that is not multicast or the
// limited broadcast (server.md §2.2, bootstrap.md §6.3). parseAddr has
// already refused an unspecified or mapped one.
func advertisable(a netip.Addr) bool {
	return !a.IsValid() || !a.IsMulticast() && a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// describeHead is Describe's fixed part: state, progress and the app's
// length.
const describeHead = 3

// MaxDescribe is the longest Describe body [derived: the head, the
// longest app and the longest title].
const MaxDescribe = describeHead + screen.MaxStatusApp + screen.MaxTitle

// parseDescribe reads Describe (server.md §3.3): every field within its
// rule, each length bounded before it is used, so the spawner, which is
// not sandboxed, takes nothing from proto that the greeting could not
// carry.
func parseDescribe(body []byte) (Message, error) {
	if len(body) < describeHead || len(body) > MaxDescribe {
		return nil, malformed("Describe carries %d bytes", len(body))
	}
	m := Describe{State: screen.StatusState(body[0]), Progress: body[1]}
	if m.State > screen.StatusError {
		return nil, malformed("Describe state %d", m.State)
	}
	if m.Progress != screen.NoProgress &&
		(m.Progress > 100 || m.State != screen.StatusWorking && m.State != screen.StatusBlocked) {
		return nil, malformed("Describe progress %d for state %d", m.Progress, m.State)
	}
	n := int(body[2])
	if n > screen.MaxStatusApp || describeHead+n > len(body) {
		return nil, malformed("Describe app of %d bytes", n)
	}
	m.App = string(body[describeHead : describeHead+n])
	if m.State == 0 && n > 0 || !screen.ValidStatusApp(m.App) {
		return nil, malformed("Describe app outside the allow-list")
	}
	m.Title = string(body[describeHead+n:])
	if !screen.ValidTitle(m.Title) {
		return nil, malformed("Describe title outside the allow-list")
	}
	return m, nil
}

func size(cols, rows uint16) error {
	if cols < 1 || cols > MaxCols || rows < 1 || rows > MaxRows {
		return malformed("size %dx%d is outside 1..%d x 1..%d", cols, rows, MaxCols, MaxRows)
	}
	return nil
}

// line checks a bootstrap line as carried whole: at most max bytes, ending
// in its one newline. Its grammar is bootstrap's, checked by whoever reads
// it.
func line(b []byte, max int) error {
	if len(b) < 1 || len(b) > max {
		return malformed("a line of %d bytes is outside 1..%d", len(b), max)
	}
	if b[len(b)-1] != '\n' {
		return malformed("a line without its newline")
	}
	return nil
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// ValidColor says whether c is a screen.Color in one of its three forms:
// the default (0), a palette entry (1<<24 | 0..255), or RGB (2<<24 | rgb).
func ValidColor(c uint32) bool {
	switch c >> 24 {
	case 0:
		return c == 0
	case 1:
		return c&0xffffff <= 0xff
	case 2:
		return true
	}
	return false
}
