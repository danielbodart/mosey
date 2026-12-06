package screen

import (
	"encoding/binary"
	"strings"
	"unicode/utf8"
)

// Program status (OSC 7501, the Program Status Protocol, revision 0.4):
// the records programs set to say what they are doing
// (docs/spec/screen.md §4.11). The server's emulator keeps them; the
// client writes them again to a terminal that takes them.

// The bounds on program status (docs/spec/screen.md §3).
const (
	// MaxStatusRecords is the most records a grid holds: the fewest a
	// terminal must keep [7501 Limits]. The protocol allows 256, but each
	// can carry 2 KiB of message and every client gets the whole set.
	MaxStatusRecords = 64
	// MaxStatusID, maxStatusSegment and maxStatusDepth bound an id
	// [7501 Limits].
	MaxStatusID      = 128
	maxStatusSegment = 32
	maxStatusDepth   = 8
	// MaxStatusApp is the longest app [7501 Limits].
	MaxStatusApp = 32
	// MaxStatusTitle and MaxStatusMsg bound the decoded texts [7501
	// Limits].
	MaxStatusTitle = 192
	MaxStatusMsg   = 2048
	// MaxStatus is the longest STATUS body: under MaxProperty, so a
	// decoder that does not know STATUS steps over it (§5.4) [derived].
	MaxStatus = 64 << 10
)

// StatusState is what a program says it is doing. A clear is not a state:
// it removes records.
type StatusState uint8

const (
	StatusIdle StatusState = 1 + iota
	StatusWorking
	StatusDone
	StatusBlocked
	StatusError
)

// String is the state's name in the protocol.
func (s StatusState) String() string {
	switch s {
	case StatusIdle:
		return "idle"
	case StatusWorking:
		return "working"
	case StatusDone:
		return "done"
	case StatusBlocked:
		return "blocked"
	case StatusError:
		return "error"
	}
	return ""
}

// StatusKind is what a blocked program waits for.
type StatusKind uint8

const (
	StatusNoKind StatusKind = iota
	StatusPermission
	StatusQuestion
	StatusAuth
)

// String is the kind's name in the protocol, "" for none.
func (k StatusKind) String() string {
	switch k {
	case StatusPermission:
		return "permission"
	case StatusQuestion:
		return "question"
	case StatusAuth:
		return "auth"
	}
	return ""
}

// NoProgress is the Progress of a record that carries none: the program
// did not say how far it is [7501 Keys].
const NoProgress = 0xff

// StatusRecord is one program status record (docs/spec/screen.md §4.11).
type StatusRecord struct {
	// ID names the record: "" is the root record, and "a/b" is a child
	// of "a".
	ID    string
	State StatusState
	// Kind is set only on a blocked record.
	Kind StatusKind
	// Progress is 0 to 100 on a working or blocked record that said how
	// far it is, and NoProgress otherwise.
	Progress uint8
	// App is the program's own name, or "".
	App string
	// Title and Msg are the decoded texts, through the allow-list.
	Title, Msg string
}

// ValidStatusID says whether id is "" (the root record) or matches the
// protocol's id grammar: 1 to 8 segments of 1 to 32 bytes of
// [A-Za-z0-9_.+-], joined by "/", at most 128 bytes [7501 Keys, Limits].
func ValidStatusID(id string) bool {
	if id == "" {
		return true
	}
	if len(id) > MaxStatusID {
		return false
	}
	depth := 0
	for seg := range strings.SplitSeq(id, "/") {
		depth++
		if depth > maxStatusDepth || !segment(seg, maxStatusSegment) {
			return false
		}
	}
	return true
}

// ValidStatusApp says whether app is "" or 1 to MaxStatusApp bytes of
// [A-Za-z0-9_.+-] [7501 Keys].
func ValidStatusApp(app string) bool { return app == "" || segment(app, MaxStatusApp) }

// segment is 1 to max bytes of [A-Za-z0-9_.+-].
func segment(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_' || c == '.' || c == '+' || c == '-':
		default:
			return false
		}
	}
	return true
}

// ValidStatusText says whether SanitizeStatusText(s, max) would leave s
// alone: at most max bytes of valid UTF-8 with none of a title's
// forbidden code points or bidi marks (§4.1). The protocol refuses
// control characters and says a terminal should disarm bidi controls
// [7501 Security].
func ValidStatusText(s string, max int) bool {
	if len(s) > max {
		return false
	}
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && n == 1) || forbidden(r) || bidiMark(r) {
			return false
		}
		i += n
	}
	return true
}

// SanitizeStatusText drops what ValidStatusText refuses and cuts the rest
// to max bytes on a rune boundary, as SanitizeTitle does.
func SanitizeStatusText(s string, max int) string {
	if ValidStatusText(s, max) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if (r == utf8.RuneError && n == 1) || forbidden(r) || bidiMark(r) {
			continue
		}
		if n > max-b.Len() {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ValidStatusRecord says whether each field of r keeps its rule
// (docs/spec/screen.md §4.11): a kind only when blocked, progress only when
// working or blocked, and every string within its grammar and bound.
func ValidStatusRecord(r StatusRecord) bool {
	if r.State < StatusIdle || r.State > StatusError || r.Kind > StatusAuth {
		return false
	}
	if r.Kind != StatusNoKind && r.State != StatusBlocked {
		return false
	}
	if r.Progress != NoProgress && (r.Progress > 100 || (r.State != StatusWorking && r.State != StatusBlocked)) {
		return false
	}
	return ValidStatusID(r.ID) && ValidStatusApp(r.App) &&
		ValidStatusText(r.Title, MaxStatusTitle) && ValidStatusText(r.Msg, MaxStatusMsg)
}

// ValidStatus says whether rs is a grid's Status: at most
// MaxStatusRecords records, each valid, no two with one id, and a STATUS
// body of at most MaxStatus bytes.
func ValidStatus(rs []StatusRecord) bool {
	if len(rs) > MaxStatusRecords {
		return false
	}
	for i, r := range rs {
		if !ValidStatusRecord(r) {
			return false
		}
		for _, o := range rs[:i] {
			if o.ID == r.ID {
				return false
			}
		}
	}
	return StatusSize(rs) <= MaxStatus
}

// StatusSize is the length of the STATUS body that encodes rs (§5.6).
func StatusSize(rs []StatusRecord) int {
	n := uvarintLen(uint64(len(rs)))
	for _, r := range rs {
		n += recordSize(r)
	}
	return n
}

// recordSize is a record's encoded size, its length included.
func recordSize(r StatusRecord) int {
	n := recordBodySize(r)
	return uvarintLen(uint64(n)) + n
}

func recordBodySize(r StatusRecord) int {
	n := 3 // state, kind, progress
	for _, s := range []string{r.ID, r.App, r.Title, r.Msg} {
		n += uvarintLen(uint64(len(s))) + len(s)
	}
	return n
}

// appendStatus appends the STATUS body for rs (§5.6): the count, then
// each record as its length and its fields, so that a later release can
// add a field to a record (versioning.md §8.2, rule 7).
func appendStatus(b []byte, rs []StatusRecord) []byte {
	b = binary.AppendUvarint(b, uint64(len(rs)))
	for _, r := range rs {
		b = binary.AppendUvarint(b, uint64(recordBodySize(r)))
		b = appendString(b, r.ID)
		b = append(b, byte(r.State), byte(r.Kind), r.Progress)
		b = appendString(b, r.App)
		b = appendString(b, r.Title)
		b = appendString(b, r.Msg)
	}
	return b
}

func appendString(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

// status is STATUS: the whole set of records, each through the allow-list,
// read in full before Status changes (docs/spec/screen.md §4.11, §5.6).
func (d *decoder) status() error {
	n, err := d.varint("STATUS count", MaxStatusRecords)
	if err != nil {
		return err
	}
	var rs []StatusRecord
	var ids []string
	for range n {
		// Each record is read through a view that ends where its length
		// says, and the bytes after its fields are its tail, skipped
		// (versioning.md §8.2, rules 4 and 7).
		// The bound is the bytes left after the length itself, so it is
		// checked once the varint has been read, as for a property op.
		l, err := d.varint("STATUS record length", MaxStatus)
		if err != nil {
			return err
		}
		if l > uint64(len(d.b)-d.pos) {
			return d.fail("STATUS record of %d bytes past the body's end", l)
		}
		whole, end := d.b, d.pos+int(l)
		d.b = d.b[:end]
		r, err := d.statusRecord()
		d.b = whole
		if err != nil {
			return err
		}
		d.pos = end
		for _, id := range ids {
			if id == r.ID {
				return d.fail("STATUS with two records for id %q", r.ID)
			}
		}
		ids = append(ids, r.ID)
		keep := knownStatus(&r)
		if !ValidStatusRecord(r) {
			return d.fail("STATUS record %q outside the allow-list", r.ID)
		}
		if keep {
			rs = append(rs, r)
		}
	}
	// The bytes after the last record are STATUS's tail, which the
	// property op's reader skips (§5.4).
	d.out.Status = rs
	return nil
}

// statusRecord reads one record's fields, inside the view of its length.
func (d *decoder) statusRecord() (StatusRecord, error) {
	var r StatusRecord
	var err error
	if r.ID, err = d.str("STATUS id", 0, MaxStatusID); err != nil {
		return r, err
	}
	var f [3]byte
	for i, what := range []string{"STATUS state", "STATUS kind", "STATUS progress"} {
		if f[i], err = d.byte1(what); err != nil {
			return r, err
		}
	}
	if f[0] == 0 {
		return r, d.fail("STATUS record %q with state 0", r.ID)
	}
	r.State, r.Kind, r.Progress = StatusState(f[0]), StatusKind(f[1]), f[2]
	if r.App, err = d.str("STATUS app", 0, MaxStatusApp); err != nil {
		return r, err
	}
	if r.Title, err = d.str("STATUS title", 0, MaxStatusTitle); err != nil {
		return r, err
	}
	if r.Msg, err = d.str("STATUS msg", 0, MaxStatusMsg); err != nil {
		return r, err
	}
	return r, nil
}

// knownStatus reduces r to what this build knows, and says whether to
// keep it (docs/spec/screen.md §4.11, "Values from a newer revision").
// STATUS may be ignored, so a value that a later revision of OSC 7501
// adds must not refuse the diff: a refused diff ends the session (§5.9).
// A state this build does not know drops the record, because the client
// cannot say what it means. A kind or a progress that this build does not
// know, or does not allow with the record's state, is dropped from the
// record. The id, the app and the texts stay strict: they are far-side
// text, and they are checked whether the record is kept or not.
func knownStatus(r *StatusRecord) bool {
	keep := r.State >= StatusIdle && r.State <= StatusError
	if !keep {
		r.State = StatusIdle // only so that ValidStatusRecord checks the rest
	}
	if r.Kind > StatusAuth || r.State != StatusBlocked {
		r.Kind = StatusNoKind
	}
	if r.Progress != NoProgress && (r.Progress > 100 || (r.State != StatusWorking && r.State != StatusBlocked)) {
		r.Progress = NoProgress
	}
	return keep
}
