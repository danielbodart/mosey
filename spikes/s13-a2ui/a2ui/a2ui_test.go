package a2ui_test

import (
	"slices"
	"testing"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/ajson"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/docs"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/samples"
)

func TestEveryDocumentLoadsAgainstTheCatalog(t *testing.T) {
	for _, n := range docs.Names {
		if _, err := docs.Surfaces(n); err != nil {
			t.Error(err)
		}
	}
}

func TestEverySampleRoundTripsThroughJSON(t *testing.T) {
	for _, c := range samples.Cases() {
		got, err := ajson.DecodeJSONL(ajson.EncodeJSONL(c.Msgs))
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !slices.EqualFunc(got, c.Msgs, a2ui.MsgEqual) {
			t.Errorf("%s: decoded messages differ", c.Name)
		}
	}
}

func TestAnUnknownComponentIsRefused(t *testing.T) {
	_, err := ajson.DecodeJSON([]byte(`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"x","component":"WebView","url":"https://example.com"}]}}`))
	if err == nil {
		t.Fatal("accepted")
	}
}

func TestTheDiffOfTwoStatesTurnsOneIntoTheOther(t *testing.T) {
	from := samples.State()
	to := from.Clone()
	for _, m := range []a2ui.Message{samples.Progress(), samples.TaskDone(), samples.Relabel(),
		{Kind: a2ui.MRemoveComponents, Surface: "agent_tasks", IDs: []string{"pct"}},
		{Kind: a2ui.MUpdateDataModel, Surface: "agent_tasks", Path: "/plan", Value: a2ui.NullV()},
		{Kind: a2ui.MDeleteSurface, Surface: "layout"}} {
		if err := to.Apply(&m); err != nil {
			t.Fatal(err)
		}
	}
	diff := to.Messages(from)
	got := from.Clone()
	if err := got.ApplyAll(diff); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(to) {
		t.Fatal("the diff did not reach the target")
	}
	if len(to.Messages(to)) != 0 {
		t.Fatal("the diff of a state with itself is not empty")
	}
}

func TestARefusedBatchChangesNothing(t *testing.T) {
	s := samples.State()
	before := s.Clone()
	bad := []a2ui.Message{samples.Progress(), {Kind: a2ui.MUpdateDataModel, Surface: "nope", Path: "/x", Value: a2ui.NumV(1)}}
	if err := s.ApplyAll(bad); err == nil {
		t.Fatal("accepted")
	}
	if !s.Equal(before) {
		t.Fatal("changed")
	}
}

func FuzzDecodeJSON(f *testing.F) {
	for _, c := range samples.Cases() {
		for i := range c.Msgs {
			f.Add(ajson.EncodeJSON(&c.Msgs[i]))
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := ajson.DecodeJSON(b)
		if err != nil {
			return
		}
		again, err := ajson.DecodeJSON(ajson.EncodeJSON(&m))
		if err != nil || !a2ui.MsgEqual(again, m) {
			t.Fatalf("round trip: %v", err)
		}
	})
}
