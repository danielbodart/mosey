package hop

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The bounds of a chain (ui.md §15).
const (
	// MaxHops is the most hops in one chain [choice: G21 allows one jump
	// host; 8 leaves room for claims].
	MaxHops = 8
	// MaxHopName is the most bytes in one hop's name [derived: the
	// largest host name that server.md §2.11 allows]. proto writes the
	// server's plain host name, so every host name it can have must fit
	// (ui.md §8, Dan 2026-12-12).
	MaxHopName = 255
)

// Role is what a hop is, and so its trust colour (ui.md §8, §13). It is
// an open set: a later release may add a role, such as a VM. Role 0 is
// never assigned, so a zeroed hop never reads as a hop: it is malformed,
// not unknown (ui.md §8, as the hello's element type 0x00).
type Role uint8

// The roles that version 1 knows. Container is the only boundary role:
// any boundary that a tool such as chase or frisket makes looks the
// same to the user (ui.md §8, §14).
const (
	Host      Role = 1
	Root      Role = 2
	Container Role = 3
)

// Known says whether this build knows the role.
func (r Role) Known() bool { return r >= Host && r <= Container }

func (r Role) String() string {
	switch r {
	case Host:
		return "host"
	case Root:
		return "root"
	case Container:
		return "container"
	}
	return fmt.Sprintf("role %d", uint8(r))
}

// Hop is one entry of a chain.
type Hop struct {
	Role Role
	// Claim is true for a hop that a relay added and mosey did not
	// measure (G20 (4)).
	Claim bool
	// Name is the host or container name: 1..MaxHopName bytes
	// of UTF-8, as it came. It is hostile on the client until
	// titlebar.HopName cleans it (ui.md §8).
	Name string
}

// Chain is a surface's hops, from the server's own hop outwards: the
// measured hops, then the claims.
type Chain []Hop

// Equal says whether two chains hold the same hops in the same order.
func (c Chain) Equal(o Chain) bool {
	if len(c) != len(o) {
		return false
	}
	for i := range c {
		if c[i] != o[i] {
			return false
		}
	}
	return true
}

// Check holds a chain to the rules that Read checks (ui.md §8, §4.4):
// 1..MaxHops hops of known roles, each name 1..MaxHopName bytes of
// UTF-8, a measured first hop, and no measured hop after a claim. proto
// checks the chain it writes with it, so that what it sends is read.
func (c Chain) Check() error {
	if len(c) == 0 || len(c) > MaxHops {
		return fmt.Errorf("checking a hop chain: %d hops, want 1..%d", len(c), MaxHops)
	}
	for i, h := range c {
		if !h.Role.Known() {
			return fmt.Errorf("checking hop %d: %v is not a role this build knows", i, h.Role)
		}
		if len(h.Name) == 0 || len(h.Name) > MaxHopName || !utf8.ValidString(h.Name) {
			return fmt.Errorf("checking hop %d: a name of %d bytes, want 1..%d of UTF-8", i, len(h.Name), MaxHopName)
		}
	}
	return checkOrder(c)
}

// checkOrder is the order of a chain (ui.md §8): it starts with a
// measured hop, so the first hop is the server's own as mosey measured
// it, and a claim is never in front of a measured hop, so a relay cannot
// make a claim look measured.
func checkOrder(c Chain) error {
	if len(c) > 0 && c[0].Claim {
		return errors.New("checking a hop chain: the first hop is a claim, not measured")
	}
	for i := 1; i < len(c); i++ {
		if c[i-1].Claim && !c[i].Claim {
			return fmt.Errorf("checking a hop chain: hop %d is measured, after a claim", i)
		}
	}
	return nil
}

// Append appends the chain's records: their count, then each hop as a
// record of its fields with an empty signature and no tail (ui.md §8,
// versioning.md §8.2 rule 9). c must pass Check.
func Append(b []byte, c Chain) []byte {
	b = tlv.AppendUvarint(b, uint64(len(c)))
	var body []byte
	for _, h := range c {
		body = append(body[:0], byte(h.Role), claimByte(h.Claim))
		body = tlv.AppendStr(body, h.Name)
		body = tlv.AppendBytes(body, nil) // the signature: none in version 1
		b = tlv.AppendRecord(b, body)
	}
	return b
}

func claimByte(claim bool) byte {
	if claim {
		return 1
	}
	return 0
}

// Read reads a chain's records from r: the hops list of a create record
// (ui.md §4.2, §8).
//
// It gives one of three results. A chain that passes Check, and nil. A
// malformed list: nil and an error that wraps tlv.ErrMalformed, which
// refuses the whole diff; r holds the error too. Or a hop of a role that
// this build does not know: the hops before it, and an error that wraps
// tlv.ErrUnknown (versioning.md §8.2 rule 6). Then the caller holds the
// surface as unreadable, with those hops, and r stands after the list:
// the records after the unknown hop are framed but not read, because a
// receiver reads no more of a refused record (rule 3).
func Read(r *tlv.Reader) (Chain, error) {
	n := r.Count(MaxHops)
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("reading the hop chain: %w", err)
	}
	if n == 0 {
		return fail(r, errors.New("reading the hop chain: no hops, so no measured first hop"))
	}
	c := make(Chain, 0, n)
	var unknown error
	for i := range n {
		rec := r.Record()
		if err := r.Err(); err != nil {
			return nil, fmt.Errorf("reading hop %d: %w", i, err)
		}
		if unknown != nil {
			continue
		}
		h, err := readHop(rec)
		switch {
		case errors.Is(err, tlv.ErrUnknown):
			unknown = fmt.Errorf("reading hop %d: %w", i, err)
		case err != nil:
			return fail(r, fmt.Errorf("reading hop %d: %w", i, err))
		default:
			c = append(c, h)
		}
	}
	if err := checkOrder(c); err != nil {
		return fail(r, err)
	}
	return c, unknown
}

func fail(r *tlv.Reader, err error) (Chain, error) {
	if !errors.Is(err, tlv.ErrMalformed) {
		err = fmt.Errorf("%w: %w", tlv.ErrMalformed, err)
	}
	r.Fail(err)
	return nil, err
}

// readHop reads one hop record: role, claim and name, critical; the
// signature, optional; then the tail (ui.md §8).
func readHop(rec *tlv.Reader) (Hop, error) {
	role := Role(rec.Byte())
	if err := rec.Err(); err != nil {
		return Hop{}, err
	}
	if role == 0 {
		// Role 0 is never assigned (ui.md §8): no release can send it,
		// so a zeroed hop refuses the whole diff.
		return Hop{}, fmt.Errorf("%w: the role 0, which is never assigned", tlv.ErrMalformed)
	}
	if !role.Known() {
		// An open set in a critical field: a later release's role
		// refuses the hop, and nothing more of it is read (versioning.md
		// §8.2 rules 3, 5).
		return Hop{}, fmt.Errorf("%w: the role %d", tlv.ErrUnknown, uint8(role))
	}
	h := Hop{Role: role}
	switch claim := rec.Byte(); claim {
	case 0, 1:
		h.Claim = claim == 1
	default:
		// A boolean of 2 is a closed value out of range (rule 5).
		rec.Fail(fmt.Errorf("%w: the claim byte %d", tlv.ErrMalformed, claim))
	}
	h.Name = rec.Str(MaxHopName)
	if rec.Err() == nil && h.Name == "" {
		rec.Fail(fmt.Errorf("%w: an empty hop name", tlv.ErrMalformed))
	}
	// Version 1 reads nothing from the signature (G20 (4)); it is framed
	// so that the tail after it can be found.
	rec.Bytes(rec.Len())
	rec.Skip()
	return h, rec.Err()
}
