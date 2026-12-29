package a2ui

import (
	"slices"
	"testing"
)

// A TextField's variant number is A2UI's [A2UI basic catalog,
// TextField.variant]. It is the fourth value of the enum, so it goes on
// the wire as index 3, after the values that were there before (plan
// §3.1: a new enum value is only appended). It reads from JSON, crosses
// the wire and reads back from both as the same surface (ui.md §4.2,
// §5.3).
func TestANumberFieldCrossesTheJSONAndTheWire(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"age":"42"}`, column("root", "n"), variantField("n", "/age", "number")))
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if v := fieldVariant(s.Components["n"]); v != "number" {
		t.Errorf("the variant reads as %q", v)
	}
	pd, _ := s.Components["n"].Def().Prop("variant")
	if i := slices.Index(pd.Enum, "number"); i != 3 {
		t.Errorf("number is at %d in the enum, want 3: %v", i, pd.Enum)
	}
}

// A number field's value is a string, as A2UI's DynamicString says, so
// its path is an input as a shortText field's is: the owner's write
// there counts (ui.md §4.1). It is a field of one line, so a long value
// at its path is refused, as at a shortText field's (ui.md §7).
func TestANumberFieldIsAFieldOfOneLine(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"age":"42"}`, column("root", "n"), variantField("n", "/age", "number")))
	if !s.Covers(pointer(t, "/age")) {
		t.Error("the owner's write at a number field's path does not count")
	}
	if fs := s.fields(); len(fs) != 1 || fs[0].long || fs[0].obscured {
		t.Errorf("the field reads as %+v, want one plain field", fs)
	}
}
