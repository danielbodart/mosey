package a2ui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// schemaDir holds A2UI's own JSON schemas, version 1.0, copied unchanged
// from the A2UI repository at commit aaf3b14 (its README says where
// from). Later tests check mosey's A2UI lines against them (ui.md §5.4,
// §16).
const schemaDir = "testdata/a2ui"

// schemaSums is each copied file's SHA-256 at that commit.
var schemaSums = map[string]string{
	"agent_capabilities.json":             "6a4282dfb26af95a73d960572a31b91c5d5c89d1f9e54cbb8d24c599afcbc3a2",
	"agent_to_renderer.json":              "2f575f783fdda0e4d175fe5d331661655e4a4901613262322792dae7e823761d",
	"agent_to_renderer_list.json":         "3d3fef882fe5cc22932d3a91713defaeeb329126200954c06bf9f2c56df51c56",
	"agent_to_renderer_list_wrapper.json": "e306af2521e731db673415115d55b3d0e66453945c071e34298b4cb1dff88014",
	"catalog_definition.json":             "836a48b2deb7ae76c3b68cb4e79c2faa24cba36d4d5396474894796797364d44",
	"common_types.json":                   "c4e78305be1de73eecb37f8179ba169730250611703683af291b18135a6430dc",
	"renderer_capabilities.json":          "3ebd2889764d892df16d034643ecd9e3a3fc02f298fa05577b95d9e287e703de",
	"renderer_data_model.json":            "16f7d6a9aa31fed6fd3a1deb924db14a759ff6514bfe386a0dca8c48389cdbc8",
	"renderer_to_agent.json":              "58ecde02101f0f37566b5e238dc6ef6af628c3ff312fce0e17ab7670b7215465",
	"renderer_to_agent_list.json":         "98899d7d16222207af3bfd9aab12aa7b8f68dc8b5267dcf76d867236235ec5d8",
	"renderer_to_agent_list_wrapper.json": "a0dbcaf2340def4485c287c19888aa81041ddee75e5717129457d4a39fbcc593",
	"sample.json":                         "7df58a955dfcd5241bfd5631df8fd291eb02d66f2f9a12304d5395517d64202f",
}

// The copied schemas are A2UI's, unchanged: each file is there with its
// SHA-256 at the recorded commit, is a JSON object, and names a 2020-12
// schema. No other JSON file is in the directory.
func TestA2UIsSchemasAreCopiedUnchanged(t *testing.T) {
	found, err := filepath.Glob(filepath.Join(schemaDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != len(schemaSums) {
		t.Errorf("%d JSON files in %s; want %d", len(found), schemaDir, len(schemaSums))
	}
	for name, want := range schemaSums {
		b, err := os.ReadFile(filepath.Join(schemaDir, name))
		if err != nil {
			t.Errorf("reading %s: %v", name, err)
			continue
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s is not the copy of commit aaf3b14", name)
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if doc["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
			t.Errorf("%s: $schema %v", name, doc["$schema"])
		}
	}
}
