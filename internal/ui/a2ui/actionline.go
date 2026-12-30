package a2ui

import (
	"slices"
	"time"

	"github.com/danielbodart/mosey/internal/uisock"
)

// TypeAction is the type of the action line that proto writes to an owner
// (ui.md §5.4) [A2UI renderer_to_agent.json].
const TypeAction = "action"

// ExtDataModel is the member of action.metadata.extensions that carries
// the surface's data model when the surface was created with
// sendDataModel true (ui.md §5.4). A2UI v1.0 puts the data model in the
// metadata of the A2A message that carries the action, but the socket has
// no such envelope, and action.metadata permits only extensions [A2UI
// agent_to_renderer.json, renderer_to_agent.json]. The name has the id
// grammar that A2UI asks of an extension key, and mosey owns the mosey_
// prefix (ui.md §5.2).
const ExtDataModel = "mosey_dataModel"

// timestampLayout is RFC 3339 with milliseconds (ui.md §5.4) [RFC 3339].
// A2UI asks for a date-time [A2UI renderer_to_agent.json].
const timestampLayout = "2006-01-02T15:04:05.000Z07:00"

// AppendActionLine appends the action line of ui.md §5.4, its LF
// included, in compact JSON with the member names of A2UI v1.0's
// renderer_to_agent.json:
//
//	{"version":"1.0","action":{"name":N,"surfaceId":S,"sourceComponentId":C,"timestamp":T,"context":{…}}}
//
// An event with a userMessage has it after sourceComponentId (B36).
//
// surfaceID is the owner's own id for the surface, which proto found by
// the event's seq (ui.md §6). at is when proto read the event, written in
// UTC. data is the data model to send, a.DataModel of the surface's, or
// nil when the surface was not created with sendDataModel true; with
// none, the line has no metadata.
//
// The line is bounded [derived]: the data model is part of a surface of
// at most MaxSurface bytes of TLV, with the event's edits, and the
// context is part of an event of at most MaxKeyEvent bytes. Compact JSON
// is at most about 6 bytes for one TLV byte (ui.md §15, MaxUILine). A
// reference in the context (ui.md §6, B28) adds the string of its edit
// once more: each edit is referenced at most once, and only a string, so
// at most MaxKeyEvent bytes of strings, at most 2 bytes of JSON for each
// byte. So the line is at most about 6 × (MaxSurface + MaxKeyEvent) + 2
// × MaxKeyEvent = 229,376 bytes plus the envelope, under the server's
// MaxOutQueue (ui.md §5.4).
//
// For a marked event (ActionEvent.Secret) the room for the longest line
// comes first, so no growth leaves part of an obscured TextField's value
// in an old array that nobody zeroes; the caller zeroes the line once it
// is written (ui.md §5.6).
func AppendActionLine(b []byte, surfaceID string, a ActionEvent, at time.Time, data *Value) []byte {
	if a.Secret {
		b = slices.Grow(b, maxActionLine)
	}
	b = append(b, `{"version":"`+uisock.Version+`","`+TypeAction+`":{"name":`...)
	b = appendString(b, a.Name)
	b = append(b, `,"surfaceId":`...)
	b = appendString(b, surfaceID)
	b = append(b, `,"sourceComponentId":`...)
	b = appendString(b, a.Source)
	if a.HasUserMessage {
		b = append(b, `,"userMessage":`...)
		b = appendString(b, a.UserMessage)
	}
	b = append(b, `,"timestamp":"`...)
	b = at.UTC().AppendFormat(b, timestampLayout)
	b = append(b, `","context":`...)
	ctx := a.Context
	if ctx.Kind != Object {
		// readActionEvent and Act let only an object through; an empty
		// event still writes A2UI's required object.
		ctx = emptyObject()
	}
	b = appendValue(b, ctx)
	if data != nil {
		b = append(b, `,"metadata":{"extensions":{"`+ExtDataModel+`":`...)
		b = appendValue(b, *data)
		b = append(b, "}}"...)
	}
	return append(b, "}}\n"...)
}

// maxActionLine is room for the longest action line [derived]: 8 bytes
// of JSON for each byte of the TLV of a surface and an event, which is
// more than the 6 of ui.md §15 with the 2 × MaxKeyEvent of the
// referenced strings (above), and 1 KiB for the envelope, whose ids are
// each at most MaxID bytes and 6 bytes of JSON for each.
const maxActionLine = 8*(MaxSurface+MaxKeyEvent) + 1024

// DataModel is the data model that the action line carries for a
// surface with sendDataModel (ui.md §5.4): s's data model as proto holds
// it, with a's edits written in order, as the renderer holds it [A2UI:
// the renderer sends its own data model]. An edit that Set refuses, such
// as a path through a string, is skipped. If the result breaks the value
// rules of ui.md §4.2, a long string only at a longText field of s
// included (checkData), the line carries s's data model as it is [D:
// Claude, 2026-12-20: proto never sends what its own checks refuse].
func (a ActionEvent) DataModel(s *Surface) Value {
	data := s.Data
	d := data
	for _, e := range a.Edits {
		p, err := ParsePointer(e.Path)
		if err != nil || len(p) == 0 {
			continue
		}
		if nd, err := Set(d, p, e.Value); err == nil && nd.Kind == Object {
			d = nd
		}
	}
	if len(a.Edits) == 0 {
		return data
	}
	n := *s
	n.Data = d
	if n.checkData() != nil {
		return data
	}
	return d
}
