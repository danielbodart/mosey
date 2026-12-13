//go:build linux || darwin

package server

import (
	"slices"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/ipc"
)

// SessionsPoll is how often a sessions session's spawner reads every
// session's greeting again, to keep the list live (server.md §2.16)
// [choice: a session that starts or ends shows within two seconds, and a
// read of a few greetings costs little]. A poll, not a watch of the
// directory, because an attach and a detach change the greeting and not
// the directory, and it works the same on every platform.
const SessionsPoll = 2 * time.Second

// sessionsSessionName is every sessions session's name, on its credential
// line. Nothing lists a sessions session, so the name tells no two apart.
const sessionsSessionName = "sessions"

// sessionRecords is the user's sessions in dir, as `mosey --serve=list`
// reads them (bootstrap.md §9.4), as the records of a Sessions message:
// oldest first, each name once, at most ipc.MaxSessionRecords. A session
// whose greeting does not parse is left out. So is one of a state that
// this build does not know: to show it as another state would be wrong.
func sessionRecords(dir string) []ipc.SessionRecord {
	type row struct {
		started time.Time
		rec     ipc.SessionRecord
	}
	var rows []row
	for _, s := range liveSessions(dir) {
		s.f.Close()
		g, err := bootstrap.ParseSessionLine(s.greeting)
		if err != nil && g.Unknown == "" {
			continue
		}
		state, ok := recordState(g.State)
		if !ok || !bootstrap.ValidSessionName(g.Name) {
			continue
		}
		started := g.Started.Unix()
		started = max(0, min(started, ipc.MaxSessionStarted))
		rows = append(rows, row{started: g.Started, rec: ipc.SessionRecord{Name: g.Name, State: state, Started: uint64(started)}})
	}
	slices.SortStableFunc(rows, func(a, b row) int { return a.started.Compare(b.started) })
	var out []ipc.SessionRecord
	seen := map[string]bool{}
	for _, r := range rows {
		// Two sessions of one name can exist for a moment (a race of two
		// launchers): the older one shows, and the message stays valid.
		if seen[r.rec.Name] || len(out) == ipc.MaxSessionRecords {
			continue
		}
		seen[r.rec.Name] = true
		out = append(out, r.rec)
	}
	return out
}

// recordState is the record's state for a greeting's.
func recordState(s bootstrap.SessionState) (ipc.SessionState, bool) {
	switch s {
	case bootstrap.SessionNew:
		return ipc.SessionNew, true
	case bootstrap.SessionAttached:
		return ipc.SessionAttached, true
	case bootstrap.SessionDetached:
		return ipc.SessionDetached, true
	}
	return 0, false
}

// sendSessions reads the list and sends it to proto if it changed since
// the last one sent, or if none was sent yet. Data goes one way: proto
// sends nothing about the list back (server.md §2.16).
func (s *spawner) sendSessions() error {
	recs := sessionRecords(s.sessionsDir())
	if s.sent != nil && slices.Equal(recs, s.sent) {
		return nil
	}
	if err := s.ctl.Send(ipc.Sessions{Records: recs}); err != nil {
		s.log.Warn("sending proto the sessions list", "err", err)
		return err
	}
	if recs == nil {
		recs = []ipc.SessionRecord{}
	}
	s.sent = recs
	return nil
}
