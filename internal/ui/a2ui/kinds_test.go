package a2ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// probeOf is a Probe component (export_test.go) with the members after
// its id.
func probeOf(id, members string) string {
	return `{"id":"` + id + `","component":"Probe",` + members + `}`
}

// probeLine is a surface whose root is a Probe with two tabs, a and b,
// and the given members.
func probeLine(members string) string {
	tabs := `"tabs":[{"title":"A","child":"a"},{"title":{"@path":"/t"},"child":"b"}]`
	if members != "" {
		tabs += "," + members
	}
	return dataLine(`{"t":"B","pick":["x"]}`, probeOf("root", tabs), text("a"), text("b"))
}

// probeSeeds are the members of Probes that start the fuzz targets.
var probeSeeds = []string{
	"",
	`"count":2.5,"on":true,"chosen":{"@path":"/pick"},"options":[{"label":"X","value":"x"},{"label":{"@path":"/t"},"value":""}]`,
	`"chosen":["x","y"],"options":[]`,
	`"count":-1,"on":false,"chosen":[]`,
}

// Each new kind reads from JSON, crosses the wire and reads back from
// both as the same surface (ui.md §4.2, §5.3).
func TestEachNewKindCrossesTheJSONAndTheWire(t *testing.T) {
	line := probeLine(`"count":2.5,"on":true,"chosen":{"@path":"/pick"},` +
		`"options":[{"label":"X","value":"x"},{"label":{"@path":"/t"},"value":""}]`)
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	lit := surfaceOf(t, 2, probeLine(`"chosen":["x","y"],"options":[]`))
	roundTrip(t, NewSurfaces(), surfacesOf(t, lit))
	agreeWithJSON(t, lit)
}

// A literal kind takes no binding, and every kind holds its literal to
// its type (ui.md §4.2).
func TestANewKindRefusesALiteralOfAnotherTypeOrABindingWhereOnlyALiteralGoes(t *testing.T) {
	for name, members := range map[string]string{
		"a bound KLitNumber":           `"count":{"@path":"/n"}`,
		"a string KLitNumber":          `"count":"2"`,
		"a bound KLitBool":             `"on":{"@path":"/b"}`,
		"a number KLitBool":            `"on":1`,
		"a string list with a number":  `"chosen":["x",1]`,
		"a string list that is a text": `"chosen":"x"`,
		"an option with no value":      `"options":[{"label":"X"}]`,
		"an option with a member more": `"options":[{"label":"X","value":"x","icon":"i"}]`,
		"an option's number value":     `"options":[{"label":"X","value":1}]`,
		"an option's number label":     `"options":[{"label":1,"value":"x"}]`,
		"options that are an object":   `"options":{"label":"X","value":"x"}`,
	} {
		if _, err := check(t, probeLine(members), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// KOptions takes 0 to MaxOptions options and KTabs 1 to MaxTabs tabs,
// on the socket and on the wire alike.
func TestTheListKindsHoldTheirCounts(t *testing.T) {
	options := func(n int) string {
		var o []string
		for i := range n {
			o = append(o, fmt.Sprintf(`{"label":"o","value":"%d"}`, i))
		}
		return `"options":[` + strings.Join(o, ",") + `]`
	}
	if _, err := check(t, probeLine(options(MaxOptions)), Remote); err != nil {
		t.Errorf("%d options: %v", MaxOptions, err)
	}
	if _, err := check(t, probeLine(options(MaxOptions+1)), Remote); !errors.Is(err, uisock.ErrInvalid) {
		t.Errorf("%d options: %v, want a refusal", MaxOptions+1, err)
	}
	tabs := func(n int) (string, []string) {
		var ts, ids []string
		for i := range n {
			id := fmt.Sprintf("t%d", i)
			ts = append(ts, `{"title":"T","child":"`+id+`"}`)
			ids = append(ids, text(id))
		}
		return probeOf("root", `"tabs":[`+strings.Join(ts, ",")+`]`), ids
	}
	root, ids := tabs(MaxTabs)
	s := surfaceOf(t, 1, create(append([]string{root}, ids...)...))
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	for _, n := range []int{0, MaxTabs + 1} {
		root, ids := tabs(n)
		if _, err := check(t, create(append([]string{root}, ids...)...), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%d tabs: %v, want a refusal", n, err)
		}
	}
	// The wire's counts: a KTabs of none, and a KOptions of one more than
	// MaxOptions, each refuse the diff.
	for name, c := range map[string]struct {
		pd *PropDef
		n  uint64
	}{"no tabs": {&probe.Props[0], 0}, "257 options": {&probe.Props[4], MaxOptions + 1}} {
		var d decoder
		if _, _, err := d.readProp(tlv.NewReader(tlv.AppendUvarint(nil, c.n)), c.pd, tlv.NewReader(nil)); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s: %v, want malformed", name, err)
		}
	}
}

// The child of a tab is a child of its Tabs in the strict tree (ui.md
// §5.3 step 3): a missing one, or one named twice, refuses the surface.
func TestATabsChildIsAChildInTheStrictTree(t *testing.T) {
	for name, line := range map[string]string{
		"a missing child": create(probeOf("root", `"tabs":[{"title":"A","child":"a"}]`)),
		"a child twice":   create(probeOf("root", `"tabs":[{"title":"A","child":"a"},{"title":"B","child":"a"}]`), text("a")),
		"root as a tab":   create(probeOf("root", `"tabs":[{"title":"A","child":"root"}]`)),
	} {
		if _, err := newSurface(t, line); !errors.Is(err, errModel) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// A tail on an option or a tab is a later release's member: the reader
// skips it, and the surface re-encodes without it (versioning.md §8.2
// rule 4).
func TestATailOnAnOptionIsSkipped(t *testing.T) {
	rec := wireDyn(nil, Dyn{Lit: StringValue("X")})
	rec = tlv.AppendStr(rec, "x")
	rec = append(rec, 0x07) // a later release's member
	value := tlv.AppendRecord(tlv.AppendUvarint(nil, 1), rec)
	var d decoder
	p, keep, err := d.readProp(tlv.NewReader(value), &probe.Props[4], tlv.NewReader(nil))
	if err != nil || !keep || !d.lossy || len(p.Pairs) != 1 || p.Pairs[0].Text != "x" {
		t.Fatalf("readProp = %+v, %v, %v; lossy %v", p, keep, err, d.lossy)
	}
}
