package checks

import (
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// DefaultMessage is the message of a failed check that has none of its
// own [A2UI web_core: "Validation failed"].
const DefaultMessage = "Validation failed"

// The severities of a ValidationResult [A2UI a2ui_protocol.md,
// "ValidationResult Structure"].
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Message is what one failed check says, and how much it counts: only a
// failed check of severity error makes a component invalid.
type Message struct {
	Text     string
	Severity string
}

// Result is what a component's @checks give: whether it is valid, and
// the messages of the checks that failed, in the surface's order.
type Result struct {
	Valid    bool
	Messages []Message
}

// Errors are the texts of the messages of severity error.
func (r Result) Errors() []string {
	var out []string
	for _, m := range r.Messages {
		if m.Severity == SeverityError {
			out = append(out, m.Text)
		}
	}
	return out
}

// Checks evaluates a component's @checks in the scope s (a2ui's KChecks:
// each Pair is a condition and its message) [A2UI a2ui_protocol.md,
// "DynamicBoolean and CheckRule Coercion", rule 2, and "Validation Rule
// Failure"]:
//
//   - A condition that gives true, or a ValidationResult whose valid is
//     true, passes.
//   - One that gives false fails with the check's message, severity
//     error.
//   - A ValidationResult whose valid is false fails with its own message,
//     or the check's when it has none, and its own severity, or error.
//   - Any other value is coerced as a DynamicBoolean is (Bool).
//   - A condition that fails to evaluate fails with the check's message,
//     or the error's when it has none, severity error.
//
// A message that is still empty is DefaultMessage.
func (e *Env) Checks(pairs []a2ui.Pair, s Scope) Result {
	r := Result{Valid: true}
	for _, p := range pairs {
		m, ok := e.check(p, s)
		if ok {
			continue
		}
		if m.Text == "" {
			m.Text = DefaultMessage
		}
		if m.Severity == SeverityError {
			r.Valid = false
		}
		r.Messages = append(r.Messages, m)
	}
	return r
}

func (e *Env) check(p a2ui.Pair, s Scope) (Message, bool) {
	var v a2ui.Value
	if p.Label.Call != nil {
		var err error
		if v, err = e.Call(p.Label.Call, s); err != nil {
			text := p.Text
			if text == "" {
				text = err.Error()
			}
			return Message{Text: text, Severity: SeverityError}, false
		}
	} else {
		v, _ = e.Resolve(p.Label, s)
	}
	if valid, ok := validity(v); ok {
		if valid {
			return Message{}, true
		}
		m := Message{Text: p.Text, Severity: SeverityError}
		if t, ok := member(v, "message"); ok && t.Kind == a2ui.String && t.S != "" {
			m.Text = t.S
		}
		if sv, ok := member(v, "severity"); ok && sv.Kind == a2ui.String &&
			(sv.S == SeverityWarning || sv.S == SeverityInfo) {
			m.Severity = sv.S
		}
		return m, false
	}
	if Bool(v) {
		return Message{}, true
	}
	return Message{Text: p.Text, Severity: SeverityError}, false
}

func member(v a2ui.Value, k string) (a2ui.Value, bool) {
	for _, m := range v.O {
		if m.K == k {
			return m.V, true
		}
	}
	return a2ui.Value{}, false
}
