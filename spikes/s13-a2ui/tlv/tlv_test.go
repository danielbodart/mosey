package tlv

import (
	"bytes"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/samples"
)

func TestEverySampleRoundTripsExactly(t *testing.T) {
	for _, c := range samples.Cases() {
		b := Encode(c.Msgs)
		got, skipped, err := Decode(b)
		if err != nil || skipped != 0 {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !slices.EqualFunc(got, c.Msgs, a2ui.MsgEqual) {
			t.Errorf("%s: decoded messages differ", c.Name)
		}
		if !bytes.Equal(Encode(got), b) {
			t.Errorf("%s: re-encoding differs", c.Name)
		}
	}
}

func TestAnIgnorableRecordIsSkipped(t *testing.T) {
	b := append([]byte{0x80 | 9, 2, 0xde, 0xad}, Encode([]a2ui.Message{samples.Progress()})...)
	ms, skipped, err := Decode(b)
	if err != nil || skipped != 1 || len(ms) != 1 {
		t.Fatalf("got %d messages, %d skipped, %v", len(ms), skipped, err)
	}
}

func TestAnUnknownCriticalRecordIsRefused(t *testing.T) {
	if _, _, err := Decode([]byte{9, 1, 0}); err == nil {
		t.Fatal("accepted")
	}
}

func TestANonMinimalVarintIsRefused(t *testing.T) {
	b := Encode([]a2ui.Message{{Kind: a2ui.MDeleteSurface, Surface: "x"}})
	// The length 2 written in two bytes.
	bad := append([]byte{b[0], 0x82, 0x00}, b[2:]...)
	if _, _, err := Decode(bad); err == nil {
		t.Fatal("accepted")
	}
}

func FuzzDecode(f *testing.F) {
	for _, c := range samples.Cases() {
		f.Add(Encode(c.Msgs))
	}
	base := samples.State()
	f.Fuzz(func(t *testing.T, b []byte) {
		ms, skipped, err := Decode(b)
		if err != nil {
			return
		}
		// Canonical: what is accepted re-encodes to the same bytes.
		if skipped == 0 && !bytes.Equal(Encode(ms), b) {
			t.Fatalf("not canonical:\n in %x\nout %x", b, Encode(ms))
		}
		again, _, err := Decode(Encode(ms))
		if err != nil || !slices.EqualFunc(again, ms, a2ui.MsgEqual) {
			t.Fatalf("round trip: %v", err)
		}
		// A batch the state refuses changes nothing.
		s := base.Clone()
		if err := s.ApplyAll(ms); err != nil && !s.Equal(base) {
			t.Fatalf("a refused batch changed the state: %v", err)
		}
	})
}
