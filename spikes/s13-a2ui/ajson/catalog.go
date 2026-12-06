package ajson

import (
	"encoding/json"
	"fmt"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
)

// CatalogJSON is the catalog as an A2UI v1.0 catalog document
// (catalog_definition.json): JSON Schema for each component, with the
// property types as $refs to A2UI's common_types.json. An agent reads it
// to learn what it may send. docs/catalog.json is this output, and a
// test keeps it so.
func CatalogJSON() []byte {
	ct := "https://a2ui.org/specification/v1_0/common_types.json#/$defs/"
	ref := map[a2ui.PropKind]string{a2ui.KString: "DynamicString", a2ui.KNumber: "DynamicNumber", a2ui.KBool: "DynamicBoolean",
		a2ui.KChild: "Child", a2ui.KChildren: "ChildList", a2ui.KAction: "Action"}
	comps := map[string]any{}
	var anyOf []any
	for _, c := range a2ui.Catalog {
		props := map[string]any{"component": map[string]any{"const": c.Name}}
		for _, p := range c.Props {
			var s map[string]any
			if p.Kind == a2ui.KEnum {
				s = map[string]any{"type": "string", "enum": p.Enum}
			} else {
				s = map[string]any{"$ref": ct + ref[p.Kind]}
			}
			s["description"] = p.Doc
			props[p.Name] = s
		}
		comps[c.Name] = map[string]any{"type": "object", "description": c.Doc, "properties": props,
			"required": []string{"component"}}
		anyOf = append(anyOf, map[string]any{"$ref": "#/components/" + c.Name})
	}
	doc := map[string]any{
		"$schema":         "https://json-schema.org/draft/2020-12/schema",
		"$id":             "https://" + a2ui.CatalogID + "/catalog.json",
		"catalogId":       a2ui.CatalogID,
		"protocolVersion": "1.0",
		"title":           "mosey catalog (spike S13)",
		"instructions": "Layouts and panels for mosey. Terminal and Panel are slots that mosey fills; " +
			"a document never reaches into them. A far-side surface asks for a slot with " +
			"createSurface.metadata.extensions.mosey_slot. No HTML, no Markdown, no links, no images.",
		"components": comps,
		"functions": map[string]any{"formatString": map[string]any{
			"type":        "object",
			"description": "Interpolates ${/path} and ${relative} from the data model. No nested calls.",
			"returnType":  "string",
			"properties": map[string]any{"@call": map[string]any{"const": "formatString"},
				"args": map[string]any{"type": "object", "properties": map[string]any{"value": map[string]any{"$ref": ct + "DynamicString"}},
					"required": []string{"value"}, "unevaluatedProperties": false}},
			"required": []string{"@call", "args"},
		}},
		"$defs": map[string]any{
			"anyComponent": map[string]any{"oneOf": anyOf, "discriminator": map[string]any{"propertyName": "component"}},
			"anyFunction":  map[string]any{"oneOf": []any{map[string]any{"$ref": "#/functions/formatString"}}},
		},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		panic(fmt.Sprint("catalog: ", err))
	}
	return append(b, '\n')
}
