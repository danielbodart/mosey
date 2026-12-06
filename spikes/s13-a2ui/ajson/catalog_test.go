package ajson

import (
	"bytes"
	"os"
	"testing"
)

// TestTheCatalogDocumentIsTheCatalog keeps docs/catalog.json in step with
// the Go table. S13_WRITE=1 rewrites it.
func TestTheCatalogDocumentIsTheCatalog(t *testing.T) {
	const path = "../docs/catalog.json"
	if os.Getenv("S13_WRITE") == "1" {
		if err := os.WriteFile(path, CatalogJSON(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, CatalogJSON()) {
		t.Fatal("docs/catalog.json is stale: run with S13_WRITE=1")
	}
}
