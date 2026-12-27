package a2ui

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/uisock"
)

// The catalogs of §3.7 of docs/plans/base-catalog-and-themes.md: mosey's
// catalog and A2UI's basic catalog, B25 and B26.

// createIn is a createSurface line with the members def (the surface's
// catalogId, or "" for none) and the components cs.
func createIn(def string, cs ...string) string {
	cat := ""
	if def != "" {
		cat = `"catalogId":"` + def + `",`
	}
	return `{"version":"1.0","createSurface":{"surfaceId":"s",` + cat + `"components":[` + strings.Join(cs, ",") + `]}}`
}

func updateOf(cs ...string) string {
	return `{"version":"1.0","updateComponents":{"surfaceId":"s","components":[` + strings.Join(cs, ",") + `]}}`
}

// tagged is a component object with an @catalogId member in front.
func tagged(id, component string) string {
	return `{"@catalogId":"` + id + `",` + strings.TrimPrefix(component, "{")
}

// Rule 1: a surface names either id as its default, or none.
func TestASurfaceTakesEitherCatalogAsItsDefaultOrNone(t *testing.T) {
	for def, want := range map[string]CatalogRef{CatalogID: MoseyCatalog, BasicCatalogID: BasicCatalog, "": NoCatalog} {
		line := `{"version":"1.0","createSurface":{"surfaceId":"s"}}`
		if def != "" {
			line = `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + def + `"}}`
		}
		m := mustCheck(t, line, Remote)
		if m.Catalog != want {
			t.Errorf("%q: the default is %d, want %d", def, m.Catalog, want)
		}
		s, err := NewSurface(1, m)
		if err != nil || s.Catalog != want {
			t.Errorf("%q: the surface's default is %v, %v", def, s, err)
		}
	}
}

// Rules 2 and 3: an item resolves to its own id first, then to the
// surface's default. An item with neither is refused: no fallback.
func TestAnItemTakesItsOwnCatalogThenTheSurfacesAndNeverAFallback(t *testing.T) {
	call := `{"id":"root","component":"Text","text":{"@call":"formatString","args":{"value":"x"}}}`
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{createIn(BasicCatalogID, text("root")), true},
		{createIn(CatalogID, text("root")), true},
		{createIn("", tagged(BasicCatalogID, text("root"))), true},
		{createIn("", tagged(CatalogID, text("root"))), true},
		{createIn("", text("root")), false},
		{createIn(BasicCatalogID, call), true},
		{createIn("", tagged(BasicCatalogID, call)), false},
		{createIn("", tagged(BasicCatalogID, strings.Replace(call, `"args"`, `"catalogId":"`+BasicCatalogID+`","args"`, 1))), true},
		{createIn("", tagged(BasicCatalogID, strings.Replace(call, `"args"`, `"catalogId":"`+CatalogID+`","args"`, 1))), true},
	} {
		_, err := check(t, c.line, Remote)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v, want taken %v", c.line, err, c.ok)
		}
		if err != nil && !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v is not uisock.ErrInvalid", c.line, err)
		}
	}
}

// Rule 3 for a later message: an updateComponents names no default of
// its own, so its items take the default of the surface that it changes.
func TestAnUpdatesItemsTakeTheDefaultOfTheirSurface(t *testing.T) {
	update := updateOf(column("root", "t"), text("t"))
	for def, ok := range map[string]bool{CatalogID: true, BasicCatalogID: true, "": false} {
		s, err := NewSurface(1, mustCheck(t, createIn(def, tagged(CatalogID, text("root"))), Remote))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Apply(mustCheck(t, update, Remote)); (err == nil) != ok {
			t.Errorf("default %q: %v, want taken %v", def, err, ok)
		}
		// An item with its own id needs no default.
		if _, err := s.Apply(mustCheck(t, updateOf(tagged(BasicCatalogID, column("root", "t")), tagged(CatalogID, text("t"))), Remote)); err != nil {
			t.Errorf("default %q, items with their own ids: %v", def, err)
		}
	}
}

// Rule 4: a component of mosey's own is refused under the basic id, as
// its own id or as the default it takes. Terminal and Surfaces are the
// mosey components that exist now, so the local layout shows the rule.
func TestAMoseyComponentUnderTheBasicCatalogIsRefused(t *testing.T) {
	term := `{"id":"t","component":"Terminal"}`
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{createIn(CatalogID, column("root", "t"), term), true},
		{createIn(BasicCatalogID, column("root", "t"), tagged(CatalogID, term)), true},
		{createIn(BasicCatalogID, column("root", "t"), term), false},
		{createIn(CatalogID, column("root", "t"), tagged(BasicCatalogID, term)), false},
	} {
		if _, err := check(t, c.line, Local); (err == nil) != c.ok {
			t.Errorf("%s: %v, want taken %v", c.line, err, c.ok)
		}
	}
	s, err := NewSurface(0, mustCheck(t, createIn(BasicCatalogID, column("root", "c"), text("c")), Local))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(mustCheck(t, updateOf(column("root", "t"), term), Local)); err == nil {
		t.Error("a Terminal with no id joined a surface whose default is the basic catalog")
	}
}

// Rule 5: any other id is refused. A call's refusal is A2UI's
// INVALID_FUNCTION_CALL; the others are "invalid".
func TestAnotherCatalogIDIsRefusedAndACallsIsAnInvalidFunctionCall(t *testing.T) {
	const other = "https://example.com/catalog.json"
	for line, code := range map[string]uisock.Code{
		createIn(other): uisock.CodeInvalid,
		createIn(CatalogID, tagged(other, text("root"))): uisock.CodeInvalid,
		createIn(CatalogID, `{"id":"root","component":"Text","text":{"@call":"formatString","catalogId":"`+other+`","args":{"value":"x"}}}`):                              uisock.CodeInvalidCall,
		createIn(CatalogID, `{"id":"root","component":"Text","text":{"@call":"formatString","catalogId":"`+strings.TrimSuffix(CatalogID, "1")+`","args":{"value":"x"}}}`): uisock.CodeInvalidCall,
	} {
		_, err := check(t, line, Remote)
		if err == nil {
			t.Errorf("%s was taken", line)
			continue
		}
		if got, _ := uisock.ErrorFor(err); got != code {
			t.Errorf("%s: the code %q, want %q", line, got, code)
		}
	}
}

// Rule 7 (B26): Video and AudioPlayer are refused under either id, and
// the error says why.
func TestVideoAndAudioPlayerAreRefusedWithAReason(t *testing.T) {
	for _, name := range []string{"Video", "AudioPlayer"} {
		for _, def := range []string{CatalogID, BasicCatalogID} {
			_, err := check(t, createIn(def, `{"id":"root","component":"`+name+`","url":"https://example.com/a"}`), Remote)
			if !errors.Is(err, uisock.ErrInvalid) || !strings.Contains(err.Error(), name+" is not supported yet") {
				t.Errorf("%s under %s: %v", name, def, err)
			}
		}
	}
}

// Rule 6: mosey's id first, then the basic one; catalog.json names both.
func TestTheSupportedCatalogsAreMoseysFirstThenTheBasicOne(t *testing.T) {
	if !slices.Equal(SupportedCatalogIDs, []string{CatalogID, BasicCatalogID}) {
		t.Errorf("SupportedCatalogIDs = %v", SupportedCatalogIDs)
	}
	if doc := CatalogJSON(); !bytes.Contains(doc, []byte(BasicCatalogID)) {
		t.Error("catalog.json does not name the basic catalog")
	}
}

// The wire does not change (§3.7): a surface under the basic id and the
// same surface under mosey's give the same create record, as the TLV
// carries the component and function codes only.
func TestTheCatalogIDsDoNotReachTheWire(t *testing.T) {
	cs := []string{column("root", "t"), `{"id":"t","component":"Text","text":{"@call":"formatString","args":{"value":"x"}}}`}
	var records [][]byte
	for _, def := range []string{CatalogID, BasicCatalogID} {
		s, err := NewSurface(1, mustCheck(t, createIn(def, cs...), Remote))
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, s.AppendCreate(nil))
	}
	if !bytes.Equal(records[0], records[1]) {
		t.Error("the basic catalog's surface has another create record than mosey's")
	}
}
