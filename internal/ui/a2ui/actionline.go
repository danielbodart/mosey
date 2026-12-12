package a2ui

import (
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
// surfaceID is the owner's own id for the surface, which proto found by
// the event's seq (ui.md §6). at is when proto read the event, written in
// UTC. data is the surface's data model as proto holds it, or nil when
// the surface was not created with sendDataModel true; then the line has
// no metadata.
//
// The line is bounded [derived]: the data model is part of a surface of
// at most MaxSurface bytes of TLV, and the context is part of an event of
// at most MaxKeyEvent bytes. Compact JSON is at most about 6 bytes for one
// TLV byte (ui.md §15, MaxUILine), so the line is at most about 6 ×
// (MaxSurface + MaxKeyEvent) = 122,880 bytes plus the envelope, under
// half of the server's MaxOutQueue (ui.md §5.4).
func AppendActionLine(b []byte, surfaceID string, a ActionEvent, at time.Time, data *Value) []byte {
	b = append(b, `{"version":"`+uisock.Version+`","`+TypeAction+`":{"name":`...)
	b = appendString(b, a.Name)
	b = append(b, `,"surfaceId":`...)
	b = appendString(b, surfaceID)
	b = append(b, `,"sourceComponentId":`...)
	b = appendString(b, a.Source)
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
