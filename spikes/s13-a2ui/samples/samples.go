// Package samples is the messages spike S13 measures and fuzzes from:
// the documents, one progress update, one component change and one
// action, each as the model and as a state change.
package samples

import (
	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/docs"
)

// Case is one message to measure.
type Case struct {
	Name string
	Msgs []a2ui.Message
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Progress is the agent's progress update: A2UI's updateDataModel at a
// JSON Pointer path.
func Progress() a2ui.Message {
	return a2ui.Message{Kind: a2ui.MUpdateDataModel, Surface: "agent_tasks", Path: "/progress", Value: a2ui.NumV(0.6)}
}

// TaskDone marks one task done: a deeper path, a string value.
func TaskDone() a2ui.Message {
	return a2ui.Message{Kind: a2ui.MUpdateDataModel, Surface: "agent_tasks", Path: "/tasks/2/status", Value: a2ui.StrV("done")}
}

// Relabel is one component change: the Approve button's label becomes a
// bound text.
func Relabel() a2ui.Message {
	return a2ui.Message{Kind: a2ui.MUpdateComponents, Surface: "agent_tasks", Components: []a2ui.Component{{
		ID: "approve_label", Type: "Text",
		Props: []a2ui.Prop{{Name: "text", Dyn: a2ui.Dyn{Kind: a2ui.DLit, Lit: a2ui.StrV("Approve the plan")}}},
	}}}
}

// Approve is the action a press of Approve sends back.
func Approve() a2ui.Message {
	return a2ui.Message{Kind: a2ui.MAction, Surface: "agent_tasks", Name: "approve", Source: "approve",
		Context: []a2ui.Field{a2ui.F("plan", a2ui.StrV("p7"))}}
}

// Cases are the measured messages, in the findings' order.
func Cases() []Case {
	cs := []Case{{"tasks panel, initial", must(docs.Load("tasks"))}}
	for _, n := range []string{"desktop", "desktop-tabs", "phone"} {
		cs = append(cs, Case{n + " layout", must(docs.Load(n))})
	}
	return append(cs,
		Case{"progress update", []a2ui.Message{Progress()}},
		Case{"task status update", []a2ui.Message{TaskDone()}},
		Case{"component change", []a2ui.Message{Relabel()}},
		Case{"Approve action", []a2ui.Message{Approve()}},
	)
}

// State is a renderer's state with the tasks panel and the desktop
// layout: the base the fuzz targets apply to.
func State() *a2ui.Surfaces {
	return must(docs.Surfaces("desktop", "tasks"))
}
