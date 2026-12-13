package ipc

import (
	"encoding/binary"
	"fmt"
)

// The sessions list (server.md §2.16, §3.3; ui.md §7.1) [D: Dan,
// 2026-12-13]: in a sessions session, the spawner reads the greeting of
// each session of the user, as `mosey --serve=list` does, and sends proto
// the records in a Sessions message, at the start and again each time
// the list changes. proto builds the sessions list surface from them.
// Data goes one way only: proto sends the spawner nothing about the list.
//
// proto is sandboxed and the spawner is not, so the spawner is the more
// trusted side, but a session's greeting comes from that session's own
// spawner. So the message is held to the same rule as every other: every
// field is bounded and checked, and the whole message is refused on one
// bad byte (§3.1).

// MaxSessionRecords is how many records one Sessions message holds
// [choice: far more sessions than one person keeps on one host, and the
// list of that many fits in one surface, ui.md §4.3]. The spawner sends
// the oldest ones when there are more.
const MaxSessionRecords = 128

// MaxSessionStarted bounds a record's start time, in unix seconds, so
// that it is always a positive int64 [choice: 2^40 s is past the year
// 30000].
const MaxSessionStarted = 1 << 40

// SessionState is a record's state: the greeting's state (bootstrap.md
// §9.2.1). The list only shows it.
type SessionState uint8

const (
	SessionNew      SessionState = 1
	SessionAttached SessionState = 2
	SessionDetached SessionState = 3
)

func (s SessionState) String() string {
	switch s {
	case SessionNew:
		return "new"
	case SessionAttached:
		return "attached"
	case SessionDetached:
		return "detached"
	}
	return fmt.Sprintf("state %d", uint8(s))
}

// SessionRecord is one session of the list: the minimal set that the
// sessions list shows and that an attach by name needs (ui.md §7.1).
type SessionRecord struct {
	// Name is an sname (bootstrap.md §6.2): 1..MaxSessionName bytes.
	Name string
	// State is new, attached or detached.
	State SessionState
	// Started is when the session started, in unix seconds,
	// 0..MaxSessionStarted.
	Started uint64
}

// Sessions is the spawner's list of the user's sessions, for a sessions
// session's proto (server.md §2.16). Records are in the order that the
// list shows them, oldest first, each name once.
type Sessions struct {
	Records []SessionRecord
}

func (Sessions) typ() byte { return typeSessions }

// sessionRecordMax is the longest record [derived: the name's length 1,
// the name 32, the state 1, the start time 8].
const sessionRecordMax = 1 + MaxSessionName + 1 + 8

// MaxSessionsMessage is the longest Sessions message [derived: the type
// 1, the count 1, and MaxSessionRecords records of at most 42 bytes:
// 5378 bytes, well under MaxMessage].
const MaxSessionsMessage = 2 + MaxSessionRecords*sessionRecordMax

var _ = [1]struct{}{}[MaxSessionsMessage/MaxMessage] // under MaxMessage

func appendSessions(b []byte, m Sessions) []byte {
	b = append(b, byte(len(m.Records)))
	for _, r := range m.Records {
		b = append(append(b, byte(len(r.Name))), r.Name...)
		b = append(b, byte(r.State))
		b = binary.BigEndian.AppendUint64(b, r.Started)
	}
	return b
}

// parseSessions reads the body of a Sessions message, which must be all
// of body. Each length is bounded before it is used, and the message is
// built only once all of it has passed.
func parseSessions(body []byte) (Sessions, error) {
	if len(body) < 1 {
		return Sessions{}, malformed("Sessions has no count")
	}
	n := int(body[0])
	if n > MaxSessionRecords {
		return Sessions{}, malformed("Sessions has %d records, over %d", n, MaxSessionRecords)
	}
	rest := body[1:]
	records := make([]SessionRecord, 0, n)
	seen := make(map[string]bool, n)
	for i := range n {
		if len(rest) < 1 {
			return Sessions{}, malformed("Sessions record %d is missing", i)
		}
		l := int(rest[0])
		if l < 1 || l > MaxSessionName || len(rest) < 1+l+1+8 {
			return Sessions{}, malformed("Sessions record %d's name is said to be %d bytes, with %d left", i, l, len(rest)-1)
		}
		name := string(rest[1 : 1+l])
		if !validSessionName(name) {
			return Sessions{}, malformed("Sessions record %d's name is not an sname", i)
		}
		if seen[name] {
			return Sessions{}, malformed("Sessions names %q twice", name)
		}
		seen[name] = true
		state := SessionState(rest[1+l])
		if state < SessionNew || state > SessionDetached {
			return Sessions{}, malformed("Sessions record %d has state %d", i, state)
		}
		started := binary.BigEndian.Uint64(rest[2+l:])
		if started > MaxSessionStarted {
			return Sessions{}, malformed("Sessions record %d started at %d", i, started)
		}
		records = append(records, SessionRecord{Name: name, State: state, Started: started})
		rest = rest[2+l+8:]
	}
	if len(rest) != 0 {
		return Sessions{}, malformed("Sessions has %d bytes after its records", len(rest))
	}
	if n == 0 {
		// No sessions: the same value that Marshal was given for none.
		return Sessions{}, nil
	}
	return Sessions{Records: records}, nil
}

// validSessionName is bootstrap.ValidSessionName, restated here because
// ipc imports nothing of the bootstrap: 1..32 letters, digits, '-', '_'
// and '.', starting with a letter or a digit (bootstrap.md §6.2's sname).
func validSessionName(n string) bool {
	if len(n) < 1 || len(n) > MaxSessionName || !alnum(n[0]) {
		return false
	}
	for i := 0; i < len(n); i++ {
		if c := n[i]; !alnum(c) && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

func alnum(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' }
