package bootstrap

import (
	"bytes"
	"net/netip"
	"strconv"
	"time"

	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/screen"
)

// The attach socket's greeting (bootstrap.md §9.2.1): the first message a
// session's spawner sends to whoever connects to it, a launcher resuming
// the session or a lister. It is not an IPC message. It is a line of
// §6.1's open grammar (D8 V1, server.md §2.8), so a launcher of any later
// release reads every field it knows and skips the rest.
const (
	sessionMagic = "MOSEY-SESSION"
	// MaxSessionLine bounds a greeting, LF included: at most 2248 bytes
	// are used (§9.2.1).
	MaxSessionLine = 4096
	// AttachProtocol is the one number of the attach protocol (server.md
	// §2.8) this build speaks. A launcher attaches a session only if its
	// greeting says the same number (D8 V1); there is no range. It names
	// only the envelope (versioning.md §5). Reset from 2 to 1 by Dan,
	// 2026-11-17.
	AttachProtocol = 1
	// maxAttachProtocol bounds a greeting's aproto (§9.2.1).
	maxAttachProtocol = 255
	// maxUnixDigits bounds the time fields: 12 digits reach the year
	// 33658, and no int64 overflows on the way.
	maxUnixDigits = 12
)

// SessionState is what a greeting says of the session's client.
type SessionState uint8

const (
	// SessionNew: no client has attached yet.
	SessionNew SessionState = iota + 1
	// SessionAttached: a client is attached, or a resume's credential is
	// out for one (§9.2 "The lock").
	SessionAttached
	// SessionDetached: the last client said it was leaving, its
	// connection failed, or proto has not heard from it for SilentAfter
	// (§9.2).
	SessionDetached
	// SessionUnknown is a list line's state that this build does not
	// know: a word of a later release (§9.4, versioning.md §8.2 rule 5).
	// A greeting's state is critical, so it is never this.
	SessionUnknown SessionState = 0xff
)

func (s SessionState) String() string {
	switch s {
	case SessionNew:
		return "new"
	case SessionAttached:
		return "attached"
	case SessionDetached:
		return "detached"
	case SessionUnknown:
		return "?"
	}
	return "unknown"
}

// SessionLine is a session's greeting (§9.2.1).
type SessionLine struct {
	// AttachProtocol is the attach protocol the session's spawner speaks
	// (§9.2.1, server.md §2.8), 1..255. No software version is in the
	// greeting (D8 V1).
	AttachProtocol int
	SessionID      [SessionIDSize]byte
	// Name is the session's (D8 R2), an sname.
	Name string
	// Started and Since are to the second: when the session started, and
	// when State last changed.
	Started, Since time.Time
	State          SessionState
	// Peer is the last attached client's address, or the zero AddrPort
	// if none is known.
	Peer netip.AddrPort
	// PeerHost is the name that client claimed for its machine (§6.2's
	// host), or "" for none. It stands only beside Peer: Marshal leaves it
	// out without one, or when it is not a hostname.ValidClaim, and the
	// parser drops it in both cases.
	PeerHost string
	// Holder, when HasHolder, is the id of the credential that holds the
	// session: the attached connection's, or a pending resume's (§9.2.1).
	Holder    [CredentialIDSize]byte
	HasHolder bool
	// Command is the command the session was started with (a cmdtext,
	// §9.2.3), or "" if it was started without one. A plain `mosey HOST
	// [COMMAND]` resumes only a session whose Command is its own (PLAN
	// D8, option C).
	Command string
	// Foreground is the name of the program in the foreground of the
	// session's terminal (the shell, or the job it runs, such as an
	// editor), and Cwd that program's working directory, the user's home
	// shown as ~ (§9.2.1). Each is "" when the spawner could not tell.
	// They are read afresh for each greeting, and only describe.
	Foreground, Cwd string
	// Title is the terminal's title and Status the summary of its
	// program status, as the program at the keyboard last set them
	// (§9.2.1). They only describe.
	Title  string
	Status ProgramStatus
	// Unknown is the key of a critical field this build does not know:
	// ParseSessionLine sets it beside a *CriticalError. A session with
	// one is never attached, but can be named (§9.2 step 5). Marshal
	// ignores it.
	Unknown string
}

// sessionSpec is the greeting's fields (§9.2.1): what selects or restricts
// which session a launcher takes is critical, so a launcher that does not
// know such a field never takes the session on a guess; the peer and the
// times only describe.
var sessionSpec = lineSpec{
	"cmd": true, "cwd": false, "fg": false, "holder": true, "name": true,
	"peer": false, "peer-host": false, "sid": true, "since": false, "started": false, "state": true,
	"status": false, "status-app": false, "status-progress": false, "title": false,
}

// MarshalSessionLine is s as one line, LF included.
func MarshalSessionLine(s SessionLine) []byte {
	w := newLine(sessionMagic, s.AttachProtocol, MaxSessionLine)
	if s.Command != "" {
		w.addB64("cmd", true, []byte(s.Command))
	}
	addDescription(w, s.Foreground, s.Cwd)
	if s.HasHolder {
		w.addB64("holder", true, s.Holder[:])
	}
	w.add("name", true, s.Name)
	addPeer(w, s.Peer, s.PeerHost)
	w.addB64("sid", true, s.SessionID[:])
	w.add("since", false, strconv.FormatInt(s.Since.Unix(), 10))
	w.add("started", false, strconv.FormatInt(s.Started.Unix(), 10))
	w.add("state", true, s.State.String())
	addProgram(w, s.Status, s.Title)
	return w.end()
}

// ParseSessionLine reads a greeting, LF included, refusing anything not
// canonical. A launcher reads it from a socket only the user can reach,
// but it is a parser of another process's bytes, so it is fuzzed like the
// rest. A greeting with a critical field this build does not know is
// refused with a *CriticalError, but every known field is still read into
// the SessionLine returned beside it, with Unknown set, so the launcher
// can name the session it will not attach (§9.2 step 5).
func ParseSessionLine(line []byte) (SessionLine, error) {
	p, err := parseLine(line, MaxSessionLine, sessionMagic, true, sessionSpec)
	if err != nil {
		return SessionLine{}, err
	}
	var s SessionLine
	if s.AttachProtocol, err = parseAttachProtocol(p.number); err != nil {
		return SessionLine{}, err
	}
	if f, ok := p.known["cmd"]; ok {
		if s.Command, err = parseText(f, ValidCommand, "command"); err != nil {
			return SessionLine{}, err
		}
	}
	if s.Foreground, s.Cwd, err = parseDescription(p); err != nil {
		return SessionLine{}, err
	}
	if f, ok := p.known["holder"]; ok {
		s.HasHolder = true
		if err := decodeFixed(s.Holder[:], f, "holder"); err != nil {
			return SessionLine{}, err
		}
	}
	f, err := p.mandatory("name")
	if err != nil {
		return SessionLine{}, err
	}
	if !ValidSessionName(string(f)) {
		return SessionLine{}, badLine("session name %q", f)
	}
	s.Name = string(f)
	if f, ok := p.known["peer"]; ok {
		if s.Peer, err = parsePeer(f); err != nil {
			return SessionLine{}, err
		}
	}
	s.PeerHost = optionalHost(&p, "peer-host", s.Peer.IsValid())
	if f, err = p.mandatory("sid"); err != nil {
		return SessionLine{}, err
	}
	if err := decodeFixed(s.SessionID[:], f, "session id"); err != nil {
		return SessionLine{}, err
	}
	if f, err = p.mandatory("since"); err != nil {
		return SessionLine{}, err
	}
	if s.Since, err = parseUnix(f, "since"); err != nil {
		return SessionLine{}, err
	}
	if f, err = p.mandatory("started"); err != nil {
		return SessionLine{}, err
	}
	if s.Started, err = parseUnix(f, "started"); err != nil {
		return SessionLine{}, err
	}
	if f, err = p.mandatory("state"); err != nil {
		return SessionLine{}, err
	}
	if s.State, err = parseState(f); err != nil {
		return SessionLine{}, err
	}
	if s.Status, s.Title, err = parseProgram(&p); err != nil {
		return SessionLine{}, err
	}
	if err := p.canonical(MarshalSessionLine(s), "session"); err != nil {
		return SessionLine{}, err
	}
	if ce, ok := p.unknown.(*CriticalError); ok {
		s.Unknown = ce.Key
		return s, ce
	}
	return s, nil
}

// addDescription adds a session's cwd and fg fields, each only when known.
// Both lines put them straight after cmd, which is key order.
func addDescription(w *lineWriter, fg, cwd string) {
	if cwd != "" {
		w.addB64("cwd", false, []byte(cwd))
	}
	if fg != "" {
		w.addB64("fg", false, []byte(fg))
	}
}

// parseDescription reads the cwd and fg fields, each bounded before it is
// decoded and held to its own grammar.
func parseDescription(p parsed) (fg, cwd string, err error) {
	if f, ok := p.known["cwd"]; ok {
		if len(f) > b64.EncodedLen(MaxCwd) {
			return "", "", badLine("working directory of %d characters", len(f))
		}
		if cwd, err = parseText(f, ValidCwd, "working directory"); err != nil {
			return "", "", err
		}
	}
	if f, ok := p.known["fg"]; ok {
		if len(f) > b64.EncodedLen(MaxForeground) {
			return "", "", badLine("foreground name of %d characters", len(f))
		}
		if fg, err = parseText(f, ValidForeground, "foreground name"); err != nil {
			return "", "", err
		}
	}
	return fg, cwd, nil
}

// ProgramStatus is the summary of a session's program status (§9.2.1):
// the state of the record a pane shows, its progress and its app. The
// zero value is none.
type ProgramStatus struct {
	// State is 0 for none, else the record's state.
	State screen.StatusState
	// Progress is 0 to 100, set only when HasProgress, which only a
	// working or a blocked record can have.
	Progress    int
	HasProgress bool
	// App is the record's app or its nearest ancestor's, or "".
	App string
	// Unknown says the state is a word this build does not know, of a
	// later release (§9.2.1 "An unknown state"). State is then 0, and
	// a progress is kept if it is 0 to 100.
	Unknown bool
}

// maxProgressDigits bounds status-progress before it is converted: 100
// has three.
const maxProgressDigits = 3

// addProgram adds the status fields and the title, each only when known,
// in key order after state. A part that breaks its rule is left out, so
// what is written always parses.
//
// An unknown state is not written, as a parser leaves it out of the round
// trip (versioning.md §6); the app and the progress beside it are.
func addProgram(w *lineWriter, st ProgramStatus, title string) {
	if name := st.State.String(); name != "" || st.Unknown {
		if !st.Unknown {
			w.add("status", false, name)
		}
		if st.App != "" && screen.ValidStatusApp(st.App) {
			w.add("status-app", false, st.App)
		}
		if st.HasProgress && (st.Unknown || progressAllowed(st.State)) && st.Progress >= 0 && st.Progress <= 100 {
			w.add("status-progress", false, strconv.Itoa(st.Progress))
		}
	}
	if title != "" {
		w.addB64("title", false, []byte(title))
	}
}

// progressAllowed says whether a record in state s may say how far it is:
// only a working or a blocked one (screen.md §4.11).
func progressAllowed(s screen.StatusState) bool {
	return s == screen.StatusWorking || s == screen.StatusBlocked
}

// parseProgram reads the status fields and the title, each bounded
// before it is converted and held to its grammar. A status-app or
// status-progress without a status, or a progress for another known
// state, is left unread, so the line is not canonical and is refused. A
// state of a later release reads as unknown, never a refusal, and is cut
// from the round trip (§9.2.1, versioning.md §6).
func parseProgram(p *parsed) (st ProgramStatus, title string, err error) {
	if f, ok := p.known["status"]; ok {
		var known bool
		if st.State, known, err = parseStatusState(f); err != nil {
			return ProgramStatus{}, "", err
		}
		if !known {
			st.Unknown = true
			p.stripped = replaceField(p.stripped, "status", f, nil)
		}
		if f, ok := p.known["status-app"]; ok {
			// ValidStatusApp checks the length before it looks at a byte.
			if len(f) == 0 || !screen.ValidStatusApp(string(f)) {
				return ProgramStatus{}, "", badLine("status app %q", f)
			}
			st.App = string(f)
		}
		if f, ok := p.known["status-progress"]; ok && (st.Unknown || progressAllowed(st.State)) {
			if st.Progress, err = parseProgress(f); err != nil {
				return ProgramStatus{}, "", err
			}
			st.HasProgress = true
		}
	}
	if f, ok := p.known["title"]; ok {
		if len(f) > b64.EncodedLen(MaxTitle) {
			return ProgramStatus{}, "", badLine("title of %d characters", len(f))
		}
		if title, err = parseText(f, ValidTitle, "title"); err != nil {
			return ProgramStatus{}, "", err
		}
	}
	return st, title, nil
}

// parseStatusState reads a pstate (§6.2): an open set, so a word this
// build does not know is not known, never a refusal. Only a value outside
// the grammar is.
func parseStatusState(f []byte) (state screen.StatusState, known bool, err error) {
	for s := screen.StatusIdle; s <= screen.StatusError; s++ {
		if string(f) == s.String() {
			return s, true, nil
		}
	}
	if !openWord(f) {
		return 0, false, badLine("status %q", f)
	}
	return 0, false, nil
}

// openWord is the grammar of a word in an open set: 1 to 16 lower-case
// letters (§6.2).
func openWord(f []byte) bool {
	if len(f) < 1 || len(f) > 16 {
		return false
	}
	for _, c := range f {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// parseProgress reads a progress of 0 to 100 in canonical decimal,
// bounded before it is converted.
func parseProgress(f []byte) (int, error) {
	if len(f) == 0 || len(f) > maxProgressDigits || (f[0] == '0' && len(f) > 1) {
		return 0, badLine("status progress %q", f)
	}
	n := 0
	for _, c := range f {
		if c < '0' || c > '9' {
			return 0, badLine("status progress %q", f)
		}
		n = n*10 + int(c-'0')
	}
	if n > 100 {
		return 0, badLine("status progress %d", n)
	}
	return n, nil
}

// parseAttachProtocol checks a greeting's number, an aproto of
// 1..maxAttachProtocol (§9.2.1). Any such number is read: whether this
// launcher can attach a session of it is the launcher's to decide.
func parseAttachProtocol(n int) (int, error) {
	if n < 1 || n > maxAttachProtocol {
		return 0, badLine("attach protocol %d", n)
	}
	return n, nil
}

// parseState reads a session state word.
func parseState(f []byte) (SessionState, error) {
	switch string(f) {
	case "new":
		return SessionNew, nil
	case "attached":
		return SessionAttached, nil
	case "detached":
		return SessionDetached, nil
	}
	return 0, badLine("session state %q", f)
}

// parseUnix reads a decimal count of unix seconds, bounded before it is
// converted.
func parseUnix(f []byte, what string) (time.Time, error) {
	if len(f) == 0 || len(f) > maxUnixDigits || (f[0] == '0' && len(f) > 1) {
		return time.Time{}, badLine("%s %q", what, f)
	}
	var n int64
	for _, c := range f {
		if c < '0' || c > '9' {
			return time.Time{}, badLine("%s %q", what, f)
		}
		n = n*10 + int64(c-'0')
	}
	return time.Unix(n, 0), nil
}

// addPeer adds the peer and peer-host fields, which are adjacent in key
// order: the address when known, and the claimed name only beside it.
func addPeer(w *lineWriter, peer netip.AddrPort, host string) {
	if !peer.IsValid() {
		return
	}
	w.add("peer", false, peer.String())
	if hostname.ValidClaim(host) {
		w.add("peer-host", false, host)
	}
}

// parsePeer reads a peer addrport: valid, with no zone, not 4-in-6, not
// unspecified, and a non-zero port (§9.2.1, §9.4).
func parsePeer(f []byte) (netip.AddrPort, error) {
	ap, err := netip.ParseAddrPort(string(f))
	if err != nil {
		return netip.AddrPort{}, badLine("peer %q", f)
	}
	if a := ap.Addr(); a.Zone() != "" || a.Is4In6() || a.IsUnspecified() || ap.Port() == 0 {
		return netip.AddrPort{}, badLine("peer %q", f)
	}
	return ap, nil
}

// The lines of `mosey --serve=list` (§9.4): one per session, which the
// client parses and lays out itself, so a hostile server can put nothing on
// the user's terminal but fields of a printable grammar (D9).
const (
	listMagic = "MOSEY-LIST"
	// MaxListLine bounds a list line, LF included: at most 2173 bytes are
	// used (§9.4).
	MaxListLine = 4096
	// MaxListed is the most list lines the client shows [choice].
	MaxListed = 1024
)

// ListLine is one session as --serve=list prints it (§9.4).
type ListLine struct {
	Name  string
	State SessionState
	Since time.Time
	// Peer is the greeting's (§9.2.1): the last attached client's address,
	// or the zero AddrPort if none is known. PeerHost is the name that
	// client claimed, "" for none; as in the greeting, it stands only
	// beside Peer.
	Peer     netip.AddrPort
	PeerHost string
	// Command is the greeting's (§9.2.1): what the session was started
	// with, or "" for none. The parser holds it to cmdtext, valid UTF-8
	// with no control character but tab, but it is still the far side's
	// words, so the client shows it only through its own filter (D9).
	Command string
	// Foreground and Cwd are the greeting's (§9.2.1), held to their own
	// grammars by the parser and shown through the same filter.
	Foreground, Cwd string
	// Title and Status are the greeting's (§9.2.1). The parser holds the
	// title to titletext, and the client shows it through the same
	// filter.
	Title  string
	Status ProgramStatus
}

// listSpec is the list line's fields (§9.4): the list is only shown, so
// nothing in it is critical.
var listSpec = lineSpec{
	"cmd": false, "cwd": false, "fg": false, "name": false, "peer": false, "peer-host": false, "since": false, "state": false,
	"status": false, "status-app": false, "status-progress": false, "title": false,
}

// MarshalListLine is l as one line, LF included.
func MarshalListLine(l ListLine) []byte {
	w := newLine(listMagic, Version, MaxListLine)
	if l.Command != "" {
		w.addB64("cmd", false, []byte(l.Command))
	}
	addDescription(w, l.Foreground, l.Cwd)
	w.add("name", false, l.Name)
	addPeer(w, l.Peer, l.PeerHost)
	w.add("since", false, strconv.FormatInt(l.Since.Unix(), 10))
	// An unknown state is not written: a parser leaves it out of the
	// round trip (versioning.md §6).
	if l.State != SessionUnknown {
		w.add("state", false, l.State.String())
	}
	addProgram(w, l.Status, l.Title)
	return w.end()
}

// ParseListLine reads one list line, LF included, refusing anything not
// canonical. It parses what a server, possibly a hostile one, wrote, so it
// is fuzzed; everything it accepts is printable ASCII with no space, but
// the command, which is a cmdtext.
func ParseListLine(line []byte) (ListLine, error) {
	p, err := parseLine(line, MaxListLine, listMagic, false, listSpec)
	if err != nil {
		return ListLine{}, err
	}
	if p.unknown != nil {
		return ListLine{}, p.unknown
	}
	var l ListLine
	if f, ok := p.known["cmd"]; ok {
		if l.Command, err = parseText(f, ValidCommand, "command"); err != nil {
			return ListLine{}, err
		}
	}
	if l.Foreground, l.Cwd, err = parseDescription(p); err != nil {
		return ListLine{}, err
	}
	f, err := p.mandatory("name")
	if err != nil {
		return ListLine{}, err
	}
	if !ValidSessionName(string(f)) {
		return ListLine{}, badLine("session name %q", f)
	}
	l.Name = string(f)
	if f, ok := p.known["peer"]; ok {
		if l.Peer, err = parsePeer(f); err != nil {
			return ListLine{}, err
		}
	}
	l.PeerHost = optionalHost(&p, "peer-host", l.Peer.IsValid())
	if f, err = p.mandatory("state"); err != nil {
		return ListLine{}, err
	}
	// The list only describes, so its state is an open set: a word this
	// build does not know is an unknown state, never a refusal (§9.4).
	if l.State, err = parseState(f); err != nil {
		if !openWord(f) {
			return ListLine{}, err
		}
		l.State = SessionUnknown
		p.stripped = replaceField(p.stripped, "state", f, nil)
	}
	if f, err = p.mandatory("since"); err != nil {
		return ListLine{}, err
	}
	if l.Since, err = parseUnix(f, "since"); err != nil {
		return ListLine{}, err
	}
	if l.Status, l.Title, err = parseProgram(&p); err != nil {
		return ListLine{}, err
	}
	if err := p.canonical(MarshalListLine(l), "list"); err != nil {
		return ListLine{}, err
	}
	return l, nil
}

// ReadList reads what `mosey --serve=list` printed, after anything a login
// shell's rc files said (§9.4): every MOSEY-LIST line that parses, at most
// MaxListed of them, and how many protocol lines it dropped (a line that
// does not parse, or one past the bound). Lines that are not ours are
// skipped and never shown.
func ReadList(out []byte) (rows []ListLine, dropped int) {
	for len(out) > 0 {
		var line []byte
		if i := bytes.IndexByte(out, '\n'); i >= 0 {
			line, out = out[:i+1], out[i+1:]
		} else {
			line, out = out, nil
		}
		if !bytes.HasPrefix(line, []byte(listMagic+" ")) {
			continue
		}
		l, err := ParseListLine(line)
		if err != nil || len(rows) == MaxListed {
			dropped++
			continue
		}
		rows = append(rows, l)
	}
	return rows, dropped
}
