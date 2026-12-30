package a2ui

import (
	"bytes"
	"flag"
	"os"
	"testing"
)

var writeCatalog = flag.Bool("write-catalog", false, "rewrite docs/spec/catalog.json from the Go table")

const catalogPath = "../../../docs/spec/catalog.json"

// TestTheCatalogDocumentIsTheGoTable keeps docs/spec/catalog.json in step
// with the Go table (ui.md §7). go test -run TestTheCatalogDocument
// -write-catalog rewrites it.
func TestTheCatalogDocumentIsTheGoTable(t *testing.T) {
	if *writeCatalog {
		if err := os.WriteFile(catalogPath, CatalogJSON(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, CatalogJSON()) {
		t.Fatal("docs/spec/catalog.json is stale: run go test ./internal/ui/a2ui -run TestTheCatalogDocument -write-catalog")
	}
}

// The codes of ui.md §7, which the TLV carries: they never change.
func TestTheCatalogHasTheCodesOfTheSpec(t *testing.T) {
	want := map[string]uint8{"Column": 1, "Row": 2, "Text": 3, "Button": 4, "List": 5, "Terminal": 6, "Surfaces": 7, "TextField": 8,
		"Image": 9, "Icon": 10, "Card": 11, "Tabs": 12, "Modal": 13, "Divider": 14, "CheckBox": 15, "ChoicePicker": 16, "Slider": 17, "DateTimeInput": 18, "ColorPicker": 19, "FileChooser": 21,
		"ProgressBar": 20}
	if len(Catalog) != len(want) {
		t.Fatalf("the catalog has %d components, ui.md §7 has %d", len(Catalog), len(want))
	}
	for name, code := range want {
		c, ok := LookupComponent(name)
		if !ok || c.Code != code {
			t.Errorf("%s: code %v, want %d", name, c, code)
		}
		if byCode, _ := LookupCode(code); byCode != c {
			t.Errorf("code %d does not find %s", code, name)
		}
		if c.LocalOnly != (code == 6 || code == 7) {
			t.Errorf("%s: LocalOnly is %v", name, c.LocalOnly)
		}
	}
}

// The TLV reads the critical section, then the optional one, each with
// strictly increasing indexes (ui.md §4.2): so the table lists every
// critical property first, in index order.
func TestEachComponentsCriticalPropertiesComeFirstInIndexOrder(t *testing.T) {
	for _, c := range Catalog {
		last, optional := uint8(0), false
		for _, p := range c.Props {
			if p.Index <= last {
				t.Errorf("%s.%s: index %d after %d", c.Name, p.Name, p.Index, last)
			}
			last = p.Index
			if p.Critical && optional {
				t.Errorf("%s.%s: a critical property after an optional one", c.Name, p.Name)
			}
			optional = optional || !p.Critical
			if (p.Kind == KEnum || p.Kind == KIcon) != (len(p.Enum) > 0) {
				t.Errorf("%s.%s: an enum list on a property of kind %d", c.Name, p.Name, p.Kind)
			}
			if got, _ := c.PropByIndex(p.Index); got.Name != p.Name {
				t.Errorf("%s: index %d finds %s", c.Name, p.Index, got.Name)
			}
		}
	}
}

// Every property kind has a JSON Schema, so catalog.json can describe a
// component that uses it (ui.md §7).
func TestEveryPropertyKindHasASchema(t *testing.T) {
	for k := KString; k <= KAccess; k++ {
		if s := propSchema(PropDef{Kind: k, Enum: []string{"a"}}); len(s) == 0 {
			t.Errorf("kind %d: an empty schema", k)
		}
	}
}
