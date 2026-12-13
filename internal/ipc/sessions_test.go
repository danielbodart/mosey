package ipc

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func fullSessions() Sessions {
	var m Sessions
	for i := range MaxSessionRecords {
		name := fmt.Sprintf("%s%03d", strings.Repeat("n", MaxSessionName-3), i)
		m.Records = append(m.Records, SessionRecord{Name: name, State: SessionState(i%3 + 1), Started: MaxSessionStarted})
	}
	return m
}

func TestTheLongestSessionsMessageIsItsBoundAndRoundTrips(t *testing.T) {
	m := fullSessions()
	b, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != MaxSessionsMessage {
		t.Errorf("the longest Sessions is %d bytes; MaxSessionsMessage is %d", len(b), MaxSessionsMessage)
	}
	got, err := Parse(Spawner, Proto, b)
	if err != nil {
		t.Fatal(err)
	}
	if g := got.(Sessions); len(g.Records) != MaxSessionRecords || g.Records[5] != m.Records[5] {
		t.Errorf("came back as %d records, %+v", len(g.Records), g.Records[5])
	}
}

// Only the spawner sends Sessions, and only to proto (server.md §3.2).
func TestSessionsTravelsOnlyFromTheSpawnerToProto(t *testing.T) {
	b, _ := Marshal(Sessions{})
	for _, ends := range [][2]Peer{{Proto, Spawner}, {Launcher, Spawner}, {Spawner, Emu}, {Emu, Proto}} {
		if _, err := Parse(ends[0], ends[1], b); !errors.Is(err, ErrMalformed) {
			t.Errorf("from %s to %s: %v", ends[0], ends[1], err)
		}
	}
}

func TestABadSessionsMessageIsRefusedWhole(t *testing.T) {
	good, _ := Marshal(Sessions{Records: []SessionRecord{{Name: "work", State: SessionNew, Started: 7}}})
	for name, b := range map[string][]byte{
		"no count":          {typeSessions},
		"count over":        {typeSessions, MaxSessionRecords + 1},
		"a record missing":  {typeSessions, 2, 1, 'a', 1, 0, 0, 0, 0, 0, 0, 0, 0},
		"an empty name":     {typeSessions, 1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0},
		"a name too long":   append([]byte{typeSessions, 1, MaxSessionName + 1}, bytes.Repeat([]byte{'a'}, 42)...),
		"not an sname":      {typeSessions, 1, 1, '-', 1, 0, 0, 0, 0, 0, 0, 0, 0},
		"a space":           {typeSessions, 1, 2, 'a', ' ', 1, 0, 0, 0, 0, 0, 0, 0, 0},
		"state 0":           {typeSessions, 1, 1, 'a', 0, 0, 0, 0, 0, 0, 0, 0, 0},
		"state 4":           {typeSessions, 1, 1, 'a', 4, 0, 0, 0, 0, 0, 0, 0, 0},
		"started too late":  {typeSessions, 1, 1, 'a', 1, 0, 0, 1, 0, 0, 0, 0, 1},
		"a name twice":      {typeSessions, 2, 1, 'a', 1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 'a', 2, 0, 0, 0, 0, 0, 0, 0, 0},
		"a byte after":      append(bytes.Clone(good), 0),
		"a time cut short":  good[:len(good)-1],
		"a record too many": append(bytes.Clone(good[:1]), append([]byte{2}, good[2:]...)...),
	} {
		if m, err := Parse(Spawner, Proto, b); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %+v, %v", name, m, err)
		}
	}
	if _, err := Marshal(Sessions{Records: []SessionRecord{{Name: "a", State: 9}}}); err == nil {
		t.Error("Marshal sent a record that Parse refuses")
	}
}

// A Start has at most one of the two kinds with no pty.
func TestAStartIsNotBothAJumpAndASessionsSession(t *testing.T) {
	b, err := Marshal(Start{Sessions: true, Cols: 1, Rows: 1, Port: 1, ClientPublic: key(), Name: "sessions"})
	if err != nil {
		t.Fatal(err)
	}
	b[1] |= startJump
	if m, err := Parse(Spawner, Proto, b); !errors.Is(err, ErrMalformed) {
		t.Errorf("a Start with both flags: %+v, %v", m, err)
	}
}

// refSessions is a second reader of the Sessions layout of server.md
// §3.3, written apart from parseSessions in the plainest form, for the
// fuzz target to hold the parser to.
func refSessions(body []byte) ([]SessionRecord, bool) {
	if len(body) == 0 || body[0] > MaxSessionRecords {
		return nil, false
	}
	count, i := int(body[0]), 1
	var out []SessionRecord
	names := map[string]bool{}
	for range count {
		if i >= len(body) {
			return nil, false
		}
		l := int(body[i])
		i++
		if l == 0 || l > 32 || i+l+9 > len(body) {
			return nil, false
		}
		name := body[i : i+l]
		for j, c := range name {
			letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
			if !letter && (j == 0 || c != '-' && c != '_' && c != '.') {
				return nil, false
			}
		}
		if names[string(name)] {
			return nil, false
		}
		names[string(name)] = true
		state := body[i+l]
		var started uint64
		for _, c := range body[i+l+1 : i+l+9] {
			started = started<<8 | uint64(c)
		}
		if state < 1 || state > 3 || started > 1<<40 {
			return nil, false
		}
		out = append(out, SessionRecord{Name: string(name), State: SessionState(state), Started: started})
		i += l + 9
	}
	return out, i == len(body)
}

// FuzzSessions holds Parse of a Sessions body to refSessions: both take
// the same bodies and read the same records, and what Parse takes
// re-marshals to the same bytes. A refused body gives no records.
func FuzzSessions(f *testing.F) {
	for _, m := range []Sessions{{}, fullSessions(), {Records: []SessionRecord{{Name: "work", State: SessionAttached, Started: 1765600000}}}} {
		b, _ := Marshal(m)
		f.Add(b[1:])
	}
	f.Add([]byte{1, 1, 'a', 1, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{2, 1, 'a', 1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 'a', 3, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, body []byte) {
		b := append([]byte{typeSessions}, body...)
		m, err := Parse(Spawner, Proto, b)
		want, ok := refSessions(body)
		if (err == nil) != ok {
			t.Fatalf("Parse %v, the reference %v, for %x", err, ok, body)
		}
		if err != nil {
			if m != nil || !errors.Is(err, ErrMalformed) {
				t.Fatalf("a refusal gave %v, %v", m, err)
			}
			return
		}
		got := m.(Sessions).Records
		if len(got) != len(want) {
			t.Fatalf("%d records; the reference reads %d", len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("record %d is %+v; the reference reads %+v", i, got[i], want[i])
			}
		}
		again, err := Marshal(m)
		if err != nil || !bytes.Equal(again, b) {
			t.Fatalf("%x re-marshals to %x, %v", b, again, err)
		}
	})
}
