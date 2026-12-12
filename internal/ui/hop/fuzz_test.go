package hop

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// unknownParts says whether an accepted hops list holds a part that the
// re-encoding drops: a signature or a tail. It walks the records again
// by hand, apart from Read, so the two agree or the fuzz target says so.
func unknownParts(b []byte) bool {
	n, w := binary.Uvarint(b)
	b = b[w:]
	for range n {
		l, w := binary.Uvarint(b)
		body := b[w : w+int(l)]
		b = b[w+int(l):]
		body = body[2:]
		nl, w := binary.Uvarint(body)
		body = body[w+int(nl):]
		sl, w := binary.Uvarint(body)
		if sl != 0 || len(body) != w {
			return true
		}
	}
	return false
}

// withTails re-encodes c with a tail after every hop record.
func withTails(c Chain, tail []byte) []byte {
	b := tlv.AppendUvarint(nil, uint64(len(c)))
	for _, h := range c {
		b = append(b, record(byte(h.Role), claimByte(h.Claim), h.Name, nil, tail)...)
	}
	return b
}

// FuzzDecode holds the hop chain's reader to its invariants (ui.md §8,
// versioning.md §7):
//   - a malformed list gives no chain and leaves the error in the reader;
//   - an accepted chain passes Check, and re-encodes, without signatures
//     and tails, to bytes that read back the same: the same bytes when it
//     had none;
//   - a tail on every hop changes nothing;
//   - an unknown role in the last hop refuses that hop alone, and gives
//     the hops before it;
//   - after an unknown role, the hops given pass every check but length;
//   - role 0 in the last hop is malformed, never unknown (ui.md §8).
func FuzzDecode(f *testing.F) {
	for _, c := range sampleChains {
		f.Add(Append(nil, c))
	}
	f.Add(list(record(1, 0, "h", []byte("sig"), []byte("tail"))))
	f.Add(list(record(1, 0, "h", nil, nil), record(77, 0, "x", nil, nil)))
	f.Add(list(record(1, 0, "h", nil, nil), record(4, 0, "frisket", nil, nil)))
	f.Add(list(record(1, 0, "h", nil, nil), record(0, 0, "x", nil, nil)))
	f.Add(list(record(0, 0, "", nil, nil)))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := tlv.NewReader(b)
		c, err := Read(r)
		consumed := b[:len(b)-r.Len()]
		switch {
		case errors.Is(err, tlv.ErrUnknown):
			if errors.Is(err, tlv.ErrMalformed) || r.Err() != nil {
				t.Fatalf("an unknown role: %v, reader %v", err, r.Err())
			}
			if len(c) > 0 {
				if cerr := c.Check(); cerr != nil {
					t.Fatalf("the hops before an unknown role fail Check: %v", cerr)
				}
			}
			return
		case err != nil:
			if !errors.Is(err, tlv.ErrMalformed) || c != nil || !errors.Is(r.Err(), tlv.ErrMalformed) {
				t.Fatalf("a refusal: %v, %v, reader %v", c, err, r.Err())
			}
			return
		}
		if cerr := c.Check(); cerr != nil {
			t.Fatalf("an accepted chain fails Check: %v", cerr)
		}
		plain := Append(nil, c)
		again, _, aerr := read(plain)
		if aerr != nil || !again.Equal(c) {
			t.Fatalf("the re-encoding does not read back the same: %v", aerr)
		}
		if !unknownParts(consumed) && !bytes.Equal(plain, consumed) {
			t.Fatalf("not canonical:\n in %x\nout %x", consumed, plain)
		}
		if tailed, _, terr := read(withTails(c, consumed[:min(len(consumed), 7)])); terr != nil || !tailed.Equal(c) {
			t.Fatalf("a tail changed the chain: %v", terr)
		}
		last := withTails(c[:len(c)-1], nil)
		last[0]++
		zeroed := append(slices.Clone(last), record(0, 0, "vm", nil, nil)...)
		last = append(last, record(0xEE, 0, "vm", nil, nil)...)
		prefix, _, uerr := read(last)
		if !errors.Is(uerr, tlv.ErrUnknown) || !prefix.Equal(c[:len(c)-1]) {
			t.Fatalf("an unknown last role: %v, %v", prefix, uerr)
		}
		if z, _, zerr := read(zeroed); !errors.Is(zerr, tlv.ErrMalformed) || errors.Is(zerr, tlv.ErrUnknown) || z != nil {
			t.Fatalf("role 0 in the last hop: %v, %v", z, zerr)
		}
	})
}
