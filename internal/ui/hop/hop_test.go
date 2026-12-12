package hop

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// record writes one hop record by hand, with any role, claim byte,
// signature and tail, so a test can send what Append never writes.
func record(role, claim byte, name string, sig, tail []byte) []byte {
	body := []byte{role, claim}
	body = tlv.AppendStr(body, name)
	body = tlv.AppendBytes(body, sig)
	body = append(body, tail...)
	return tlv.AppendRecord(nil, body)
}

func list(records ...[]byte) []byte {
	b := tlv.AppendUvarint(nil, uint64(len(records)))
	for _, r := range records {
		b = append(b, r...)
	}
	return b
}

func read(b []byte) (Chain, *tlv.Reader, error) {
	r := tlv.NewReader(b)
	c, err := Read(r)
	return c, r, err
}

var sampleChains = []Chain{
	{{Role: Host, Name: "dan-desktop"}},
	{{Role: Root, Name: "server"}},
	{{Role: Host, Name: "dan-desktop"}, {Role: Container, Name: "chase-trusted"}},
	{{Role: Host, Name: "h"}, {Role: Container, Name: "frisket"}, {Role: Host, Name: "relay", Claim: true}, {Role: Root, Name: "far", Claim: true}},
	{{Role: Host, Name: strings.Repeat("n", MaxHopName)}, {Role: Host, Name: "ü"}, {Role: Host, Name: "3"}, {Role: Host, Name: "4"},
		{Role: Host, Name: "5"}, {Role: Host, Name: "6"}, {Role: Host, Name: "7"}, {Role: Host, Name: "8", Claim: true}},
}

func TestAChainRoundTripsToTheSameBytes(t *testing.T) {
	for _, c := range sampleChains {
		if err := c.Check(); err != nil {
			t.Fatalf("a sample fails Check: %v", err)
		}
		b := Append(nil, c)
		got, r, err := read(b)
		if err != nil || r.Len() != 0 {
			t.Fatalf("reading %x: %v, %d bytes left", b, err, r.Len())
		}
		if !got.Equal(c) {
			t.Fatalf("read %v, want %v", got, c)
		}
		if again := Append(nil, got); !bytes.Equal(again, b) {
			t.Fatalf("re-encoding gave %x, want %x", again, b)
		}
	}
}

func malformed(t *testing.T, b []byte) {
	t.Helper()
	c, r, err := read(b)
	if !errors.Is(err, tlv.ErrMalformed) || errors.Is(err, tlv.ErrUnknown) || c != nil {
		t.Fatalf("reading %x: %v, %v; want ErrMalformed and no chain", b, c, err)
	}
	if !errors.Is(r.Err(), tlv.ErrMalformed) {
		t.Fatalf("the reader does not hold the error: %v", r.Err())
	}
}

func TestAChainMustStartWithAMeasuredHop(t *testing.T) {
	malformed(t, list())
	malformed(t, list(record(1, 1, "relay", nil, nil)))
	malformed(t, list(record(1, 1, "relay", nil, nil), record(1, 0, "h", nil, nil)))
	for _, c := range []Chain{nil, {{Role: Host, Name: "relay", Claim: true}}} {
		if c.Check() == nil {
			t.Fatalf("Check took %v", c)
		}
	}
}

func TestAMeasuredHopAfterAClaimIsRefused(t *testing.T) {
	malformed(t, list(record(1, 0, "h", nil, nil), record(1, 1, "relay", nil, nil), record(3, 0, "box", nil, nil)))
	c := Chain{{Role: Host, Name: "h"}, {Role: Host, Name: "relay", Claim: true}, {Role: Container, Name: "box"}}
	if c.Check() == nil {
		t.Fatal("Check took a measured hop after a claim")
	}
}

func TestAClaimAfterAMeasuredHopIsValid(t *testing.T) {
	c, _, err := read(list(record(1, 0, "h", nil, nil), record(3, 1, "relay", nil, nil)))
	if err != nil || len(c) != 2 || !c[1].Claim {
		t.Fatalf("got %v, %v", c, err)
	}
}

func TestMoreThanMaxHopsIsRefused(t *testing.T) {
	recs := make([][]byte, MaxHops+1)
	for i := range recs {
		recs[i] = record(1, 0, "h", nil, nil)
	}
	malformed(t, list(recs...))
	c := make(Chain, MaxHops+1)
	for i := range c {
		c[i] = Hop{Role: Host, Name: "h"}
	}
	if c.Check() == nil {
		t.Fatal("Check took more than MaxHops hops")
	}
}

func TestAHopNameMustBeOneToMaxHopNameBytesOfUTF8(t *testing.T) {
	for _, name := range []string{"", strings.Repeat("n", MaxHopName+1), "\xff"} {
		malformed(t, list(record(1, 0, name, nil, nil)))
		if (Chain{{Role: Host, Name: name}}).Check() == nil {
			t.Fatalf("Check took the name %q", name)
		}
	}
}

func TestAClaimByteOtherThanZeroOrOneIsMalformed(t *testing.T) {
	malformed(t, list(record(1, 2, "h", nil, nil)))
}

func TestACutShortHopIsMalformed(t *testing.T) {
	full := record(1, 0, "h", nil, nil)
	body := full[1:]
	for n := 0; n < len(body); n++ {
		malformed(t, list(tlv.AppendRecord(nil, body[:n])))
	}
}

func TestASignatureAndATailChangeNothing(t *testing.T) {
	want := Chain{{Role: Host, Name: "h"}, {Role: Container, Name: "box"}}
	b := list(record(1, 0, "h", []byte("a signature, unread"), []byte("a tail")), record(3, 0, "box", nil, []byte{0}))
	got, r, err := read(b)
	if err != nil || r.Len() != 0 || !got.Equal(want) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestAnUnknownRoleGivesTheHopsBeforeItAndReadsOnAfterTheList(t *testing.T) {
	b := list(record(1, 0, "h", nil, nil), record(200, 7, "", nil, nil), record(3, 9, "", nil, nil))
	b = append(b, 0x42)
	got, r, err := read(b)
	if !errors.Is(err, tlv.ErrUnknown) || errors.Is(err, tlv.ErrMalformed) {
		t.Fatalf("an unknown role: %v, want ErrUnknown", err)
	}
	if !got.Equal(Chain{{Role: Host, Name: "h"}}) {
		t.Fatalf("the hops before it: %v", got)
	}
	if r.Err() != nil || r.Byte() != 0x42 {
		t.Fatalf("the reader does not stand after the list: %v", r.Err())
	}
	// An unknown first hop gives no hops. Role 4 was sandbox in a draft;
	// version 1 does not know it (ui.md §8).
	got, _, err = read(list(record(4, 0, "h", nil, nil)))
	if !errors.Is(err, tlv.ErrUnknown) || len(got) != 0 {
		t.Fatalf("an unknown first hop: %v, %v", got, err)
	}
	for _, role := range []Role{4, 5} {
		if (Chain{{Role: role, Name: "vm"}}).Check() == nil {
			t.Fatalf("Check took the unknown role %d", role)
		}
	}
}

// Role 0 is never assigned (ui.md §8), so a zeroed hop is malformed and
// refuses the whole list, in any place.
func TestAHopWithRole0IsMalformedNotUnknown(t *testing.T) {
	malformed(t, list(record(0, 0, "h", nil, nil)))
	malformed(t, list(record(1, 0, "h", nil, nil), record(0, 0, "x", nil, nil)))
	malformed(t, list(record(1, 0, "h", nil, nil), record(0, 0, "", nil, nil), record(1, 1, "c", nil, nil)))
	if (Chain{{Role: 0, Name: "h"}}).Check() == nil {
		t.Fatal("Check took role 0")
	}
}

func TestARecordThatRunsPastTheListIsMalformedEvenAfterAnUnknownHop(t *testing.T) {
	b := list(record(9, 0, "x", nil, nil))
	b[0] = 2 // a second record that is not there
	b = append(b, 5)
	malformed(t, b)
}
