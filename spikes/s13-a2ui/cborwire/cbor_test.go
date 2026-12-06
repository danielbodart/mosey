package cborwire

import (
	"bytes"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/samples"
)

func TestEverySampleRoundTrips(t *testing.T) {
	for _, c := range samples.Cases() {
		b := Encode(c.Msgs)
		got, err := Decode(b)
		if err != nil {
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

func TestAShortFloatDecodes(t *testing.T) {
	// 0.5 is exact in float16, so the encoder writes it in three bytes.
	m := a2ui.Message{Kind: a2ui.MUpdateDataModel, Surface: "s", Path: "/p", Value: a2ui.NumV(0.5)}
	got, err := Decode(Encode([]a2ui.Message{m}))
	if err != nil || got[0].Value.N != 0.5 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, c := range samples.Cases() {
		f.Add(Encode(c.Msgs))
	}
	base := samples.State()
	f.Fuzz(func(t *testing.T, b []byte) {
		ms, err := Decode(b)
		if err != nil {
			return
		}
		// The library's decoder accepts some non-canonical forms (long
		// floats, unsorted keys), so the invariant is on the model:
		// encode, decode, same messages, and the encoding is stable.
		e := Encode(ms)
		again, err := Decode(e)
		if err != nil || !slices.EqualFunc(again, ms, a2ui.MsgEqual) {
			t.Fatalf("round trip: %v", err)
		}
		if !bytes.Equal(Encode(again), e) {
			t.Fatal("encoding not stable")
		}
		s := base.Clone()
		if err := s.ApplyAll(ms); err != nil && !s.Equal(base) {
			t.Fatalf("a refused batch changed the state: %v", err)
		}
	})
}
