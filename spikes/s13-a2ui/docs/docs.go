// Package docs holds spike S13's A2UI documents, in A2UI v1.0's JSON
// Lines form: two layouts that the user owns (desktop, phone), a desktop
// layout with tabs made from the same components, and one panel that a
// program on the far side sends (tasks).
package docs

import (
	"embed"
	"fmt"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/ajson"
)

//go:embed *.jsonl
var files embed.FS

// Names are the documents.
var Names = []string{"desktop", "desktop-tabs", "phone", "tasks"}

// Load reads and checks one document.
func Load(name string) ([]a2ui.Message, error) {
	b, err := files.ReadFile(name + ".jsonl")
	if err != nil {
		return nil, err
	}
	ms, err := ajson.DecodeJSONL(b)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	return ms, nil
}

// Surfaces is the named documents applied to one empty state.
func Surfaces(names ...string) (*a2ui.Surfaces, error) {
	s := a2ui.NewSurfaces()
	for _, n := range names {
		ms, err := Load(n)
		if err != nil {
			return nil, err
		}
		if err := s.ApplyAll(ms); err != nil {
			return nil, fmt.Errorf("applying %s: %w", n, err)
		}
	}
	return s, nil
}
