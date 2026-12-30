package a2ui

import (
	"fmt"
	"math"
	"slices"

	"github.com/danielbodart/mosey/internal/ui/a2regex"
)

// The bounds of the calls (docs/plans/base-catalog-and-themes.md §3.4,
// §7). Each is a [choice] that is open to discussion (ui.md §15).
const (
	// MaxCallDepth bounds the levels of calls inside calls: a call that a
	// property holds is level 1 [choice].
	MaxCallDepth = 4
	// MaxCallArgs bounds the arguments of one call, and the items of a
	// list argument [choice: pluralize has 7 parameters].
	MaxCallArgs = 8
	// MaxChecks bounds the checks of one component [choice].
	MaxChecks = 8
	// MaxCalls bounds the calls in one surface, nested calls included
	// [choice].
	MaxCalls = 128
	// MaxPattern bounds a regex pattern, in code points [A2UI: "Patterns
	// longer than 256 code points ... are rejected"]. Go's RE2 runs in
	// time linear in the input, and a2regex bounds what a pattern
	// compiles to, so a pattern within it costs a bounded amount to
	// match.
	MaxPattern = a2regex.MaxPattern
)

// Call is a call to a function of the set (functions.go): A2UI's
// FunctionCall, {"@call": name, "args": {...}} in JSON [A2UI
// common_types.json], and form 2 of a dynamic value on the wire (ui.md
// §4.2). The client evaluates it; the server only checks it (§3.4 of
// the plan).
type Call struct {
	// Fn is the function's code (FunctionDef.Code).
	Fn uint8
	// Args are sorted by their parameter's index.
	Args []Arg
}

// Arg is one argument of a call.
type Arg struct {
	// Index is the parameter's index (ParamDef.Index).
	Index uint8
	// Value is the argument, for a parameter of every type but ArgBools.
	Value Dyn
	// List is the argument of an ArgBools parameter.
	List []Dyn
}

func (c *Call) equal(o *Call) bool {
	if c == nil || o == nil {
		return c == o
	}
	return c.Fn == o.Fn && slices.EqualFunc(c.Args, o.Args, func(a, b Arg) bool {
		return a.Index == b.Index && a.Value.equal(b.Value) && slices.EqualFunc(a.List, b.List, Dyn.equal)
	})
}

// count is the number of calls in c, c itself included.
func (c *Call) count() int {
	n := 1
	for _, a := range c.Args {
		n += a.Value.calls()
		for _, d := range a.List {
			n += d.calls()
		}
	}
	return n
}

// calls is the number of calls in d.
func (d Dyn) calls() int {
	if d.Call == nil {
		return 0
	}
	return d.Call.count()
}

// inAction is the place of an action's call in the functionCall form
// (Action). It is no value's place: the call's value goes nowhere, so it
// takes every return type, openUrl's void too [A2UI common_types.json:
// an Action's functionCall is any FunctionCall]. It is not a Kind of
// ui/tlv, which ends at Object.
const inAction Kind = 0xff

// fits says whether a function that returns r may stand where a value of
// the type want goes. Null as want is A2UI's DynamicValue: any value. A
// validation result is a boolean, as A2UI coerces one to the other
// [A2UI common_types.json, DynamicBoolean and CheckRule]. A string's
// place takes any value, which A2UI converts to a string [A2UI
// a2ui_protocol.md, "Type conversion"; its conformance cases put @index,
// a number, in a Text's text]. A number's place takes a number: @index.
// openUrl gives nothing, and no function gives a list. An action's call
// (inAction) takes every type.
func fits(r ReturnType, want Kind) bool {
	switch want {
	case inAction:
		return true
	case Null, String:
		return r != ReturnVoid
	case Bool:
		return r == ReturnBool || r == ReturnValidation
	case Number:
		return r == ReturnNumber
	}
	return false
}

// argKind is the type of value that a parameter of the type t takes.
var argKind = map[ArgType]Kind{ArgAny: Null, ArgString: String, ArgNumber: Number, ArgBool: Bool,
	ArgBools: Bool, ArgPattern: String, ArgCount: Number, ArgLitNumber: Number}

// checkCall holds c to the rules of a call (§3.4 of the plan): a
// function of the table, whose return type fits want; at most
// MaxCallArgs arguments, each of a declared parameter, once, in index
// order, and of its type; every required parameter, and one of OneOf;
// a call inside an argument at most MaxCallDepth levels deep, depth
// being c's level; and a pattern that A2UI's regex dialect and its
// safety check take (a2regex). A literal argument is a string, a number
// or a boolean: an array or an object has no use as an argument of these
// functions, and the rule keeps a call's JSON within the line's depth
// (lineDepth).
//
// The JSON checks and the wire's reader each read a call into the model,
// then both call checkCall, so a socket line and a diff get one verdict
// (FuzzCheckCall).
func checkCall(c *Call, want Kind, depth int) error {
	if depth > MaxCallDepth {
		return fmt.Errorf("calls nested more than %d deep", MaxCallDepth)
	}
	def, ok := LookupFunctionCode(c.Fn)
	if !ok {
		return fmt.Errorf("the function %d is not in the table", c.Fn)
	}
	if !fits(def.Returns, want) {
		return fmt.Errorf("%s gives a %s, which does not go here", def.Name, returnNames[def.Returns])
	}
	if len(c.Args) > MaxCallArgs {
		return fmt.Errorf("%s has %d arguments, over %d", def.Name, len(c.Args), MaxCallArgs)
	}
	for i, a := range c.Args {
		if i > 0 && a.Index <= c.Args[i-1].Index {
			return fmt.Errorf("%s: the argument %d is not after %d", def.Name, a.Index, c.Args[i-1].Index)
		}
		pd, ok := def.ParamByIndex(a.Index)
		if !ok {
			return fmt.Errorf("%s has no parameter %d", def.Name, a.Index)
		}
		if err := checkArg(pd, a, depth); err != nil {
			return fmt.Errorf("%s.%s: %w", def.Name, pd.Name, err)
		}
	}
	has := func(name string) bool {
		pd, _ := def.Param(name)
		return slices.ContainsFunc(c.Args, func(a Arg) bool { return a.Index == pd.Index })
	}
	for _, pd := range def.Params {
		if pd.Required && !has(pd.Name) {
			return fmt.Errorf("%s needs %s", def.Name, pd.Name)
		}
	}
	if len(def.OneOf) > 0 && !slices.ContainsFunc(def.OneOf, has) {
		return fmt.Errorf("%s needs one of %v", def.Name, def.OneOf)
	}
	return nil
}

// CheckCall holds c, a call at the level depth that stands where a value
// of the type want goes, to the rules of checkCall. The client's
// evaluator reads calls from a formatString template [A2UI
// a2ui_protocol.md, "String interpolation"] and holds them to the same
// rules as a call of a line (internal/gui/checks).
func CheckCall(c *Call, want Kind, depth int) error { return checkCall(c, want, depth) }

// checkArg holds one argument to its parameter's type.
func checkArg(pd *ParamDef, a Arg, depth int) error {
	want := argKind[pd.Type]
	if pd.Type == ArgBools {
		if !a.Value.equal(Dyn{}) {
			return fmt.Errorf("a list parameter with a single value")
		}
		if len(a.List) < 2 || len(a.List) > MaxCallArgs {
			return fmt.Errorf("a list of %d, not 2 to %d", len(a.List), MaxCallArgs)
		}
		for _, d := range a.List {
			if err := checkDyn(d, want, depth); err != nil {
				return err
			}
		}
		return nil
	}
	if a.List != nil {
		return fmt.Errorf("a list where one value goes")
	}
	d := a.Value
	switch pd.Type {
	case ArgPattern, ArgCount, ArgLitNumber:
		if d.Bound || d.Call != nil || d.Lit.Kind != want {
			return fmt.Errorf("not a literal of its type")
		}
	}
	switch pd.Type {
	case ArgPattern:
		// The pattern is in A2UI's regex dialect, held to its safety
		// check (a2regex), so that the owner learns at once of a pattern
		// that the client would refuse.
		if _, _, err := a2regex.Translate(d.Lit.S); err != nil {
			return fmt.Errorf("a pattern that A2UI's regex dialect refuses: %w", err)
		}
		return nil
	case ArgCount:
		if n := d.Lit.N; n < 0 || n != math.Trunc(n) {
			return fmt.Errorf("a count %v that is not a whole number of 0 or more", n)
		}
		return nil
	case ArgLitNumber:
		return nil
	}
	return checkDyn(d, want, depth)
}

// checkDyn holds a dynamic argument to the type want (Null for any): a
// literal scalar of that type, a binding, or a call one level deeper.
func checkDyn(d Dyn, want Kind, depth int) error {
	switch {
	case d.Call != nil:
		return checkCall(d.Call, want, depth+1)
	case d.Bound:
		return nil
	case want == Null:
		if k := d.Lit.Kind; k != String && k != Number && k != Bool {
			return fmt.Errorf("a literal that is not a string, a number or a boolean")
		}
	case d.Lit.Kind != want:
		return fmt.Errorf("a literal of the wrong type")
	}
	return nil
}
