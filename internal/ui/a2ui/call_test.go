package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2regex"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// callJSON is a call to fn with the members of args, as JSON.
func callJSON(fn, args string) string { return `{"@call":"` + fn + `","args":{` + args + `}}` }

// checksOf is a Probe's @checks member with the given conditions.
func checksOf(conditions ...string) string {
	var cs []string
	for _, c := range conditions {
		cs = append(cs, `{"condition":`+c+`,"message":"no"}`)
	}
	return `"@checks":[` + strings.Join(cs, ",") + `]`
}

var (
	required   = callJSON("required", `"value":{"@path":"/t"}`)
	emailCheck = callJSON("email", `"value":{"@path":"/t"}`)
	format     = callJSON("formatString", `"value":"hello ${/t}"`)
)

// A call in a property and in the checks reads from JSON, crosses the
// wire and reads back from both as the same surface (ui.md §4.2, §5.3).
func TestACallCrossesTheJSONAndTheWire(t *testing.T) {
	for _, members := range []string{
		`"label":` + format,
		checksOf(required, `{"@path":"/ok"}`, callJSON("and", `"values":[`+required+`,`+emailCheck+`,true]`)),
		checksOf(callJSON("length", `"value":{"@path":"/t"},"min":1`), callJSON("regex", `"value":"x","pattern":"^[a-z]+$"`),
			callJSON("numeric", `"value":{"@path":"/n"},"max":9.5`), callJSON("not", `"value":`+callJSON("or", `"values":[false,{"@path":"/b"}]`))),
		`"label":` + callJSON("pluralize", `"value":{"@path":"/n"},"one":"one item","other":`+callJSON("formatNumber", `"value":{"@path":"/n"},"grouping":false`)),
		`"options":[{"label":` + callJSON("formatDate", `"value":{"@path":"/d"},"format":"HH:mm"`) + `,"value":"d"}]`,
		`"label":{"@call":"@index"}`, `"label":{"@call":"@index","args":{"offset":{"@path":"/n"}}}`,
		`"label":` + callJSON("required", `"value":{"@path":"/t"}`),
	} {
		s := surfaceOf(t, 1, probeLine(members))
		roundTrip(t, NewSurfaces(), surfacesOf(t, s))
		agreeWithJSON(t, s)
	}
}

// Each rule of a call (§3.4 of docs/plans/base-catalog-and-themes.md)
// refuses a socket line that breaks it.
func TestACallThatBreaksARuleIsRefused(t *testing.T) {
	deep := `{"@path":"/b"}`
	for range MaxCallDepth {
		deep = callJSON("not", `"value":`+deep)
	}
	many := strings.TrimSuffix(strings.Repeat("true,", MaxCallArgs+1), ",")
	for name, members := range map[string]string{
		"an unknown function":        `"label":` + callJSON("uppercase", `"value":"x"`),
		"@index with an unknown arg": `"label":{"@call":"@index","args":{"step":1}}`,
		"@index in a string list":    `"chosen":{"@call":"@index"}`,
		"a call with no args":        `"label":{"@call":"formatString"}`,
		"a catalogId":                `"label":{"@call":"formatString","args":{"value":"x"},"catalogId":"c"}`,
		"an unknown argument":        `"label":` + callJSON("formatString", `"value":"x","locale":"en"`),
		"a missing argument":         `"label":` + callJSON("pluralize", `"value":1`),
		"length with no bound":       checksOf(callJSON("length", `"value":"x"`)),
		"a negative length":          checksOf(callJSON("length", `"value":"x","min":-1`)),
		"a length that is not whole": checksOf(callJSON("length", `"value":"x","max":1.5`)),
		"a bound length":             checksOf(callJSON("length", `"value":"x","max":{"@path":"/m"}`)),
		"a number for a string":      checksOf(callJSON("email", `"value":1`)),
		"a literal object":           checksOf(callJSON("required", `"value":{"a":1}`)),
		"a literal list":             checksOf(callJSON("required", `"value":[1]`)),
		"a null":                     checksOf(callJSON("required", `"value":null`)),
		"and of one":                 checksOf(callJSON("and", `"values":[true]`)),
		"and of too many":            checksOf(callJSON("and", `"values":[`+many+`]`)),
		"and of a value":             checksOf(callJSON("and", `"values":true`)),
		"a string in and":            checksOf(callJSON("and", `"values":[true,"x"]`)),
		"a bound pattern":            checksOf(callJSON("regex", `"value":"x","pattern":{"@path":"/p"}`)),
		"a pattern over MaxPattern":  checksOf(callJSON("regex", `"value":"x","pattern":"`+strings.Repeat("a", MaxPattern+1)+`"`)),
		"a pattern RE2 refuses":      checksOf(callJSON("regex", `"value":"x","pattern":"(a"`)),
		"a backreference":            checksOf(callJSON("regex", `"value":"x","pattern":"(a)\\1"`)),
		"calls too deep":             checksOf(callJSON("not", `"value":`+deep)),
		"a void call":                `"label":` + callJSON("openUrl", `"url":"https://example.com"`),
		"a literal condition":        checksOf(`true`),
		"too many checks":            checksOf(slices.Repeat([]string{required}, MaxChecks+1)...),
		"a call in a literal kind":   `"count":` + format,
		"a call in a string list":    `"chosen":` + format,
		"a string call in and":       checksOf(callJSON("and", `"values":[true,`+format+`]`)),
		"a string as a condition":    checksOf(format),
		"an index as a condition":    checksOf(`{"@call":"@index"}`),
	} {
		if _, err := check(t, probeLine(members), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// An action's context takes a call as any value, which the renderer
// resolves at the press (B24): it reads from JSON, crosses the wire and
// reads back as the same surface. A call that gives nothing (openUrl) is
// refused there, as a call is in a property.
func TestAnActionsContextTakesACall(t *testing.T) {
	button := func(v string) string {
		return create(`{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","context":{"x":`+v+`}}}}`, text("l"))
	}
	s := surfaceOf(t, 1, button(format))
	if c := s.Components["root"]; c.calls() != 1 {
		t.Errorf("the Button holds %d calls, want 1", c.calls())
	}
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	for name, v := range map[string]string{
		"a call that gives nothing": callJSON("openUrl", `"url":"https://example.com"`),
		"a call with no args":       `{"@call":"required"}`,
	} {
		if _, err := check(t, button(v), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

// The calls of a context and of mosey_keys count in MaxCalls (B24).
func TestTheCallsOfAContextCountInMaxCalls(t *testing.T) {
	ctx := func(n int) string {
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `"k%d":%s`, i, format)
		}
		return `{` + b.String() + `}`
	}
	keys := `"metadata":{"extensions":{"mosey_keys":{"Enter":{"event":{"name":"k","context":` + ctx(MaxCalls/2) + `}}}}}`
	button := func(n int) string {
		return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,` + keys + `,"components":[` +
			`{"id":"root","component":"Button","child":"l","action":{"event":{"name":"go","context":` + ctx(n) + `}}},` + text("l") + `]}}`
	}
	if _, err := newSurface(t, button(MaxCalls-MaxCalls/2)); err != nil {
		t.Fatalf("%d calls: %v", MaxCalls, err)
	}
	if _, err := newSurface(t, button(MaxCalls-MaxCalls/2+1)); !errors.Is(err, errModel) {
		t.Fatalf("%d calls: %v, want a refusal", MaxCalls+1, err)
	}
}

// A surface holds at most MaxCalls calls, nested ones included (§3.4 of
// the plan).
func TestASurfaceHoldsAtMostMaxCallsCalls(t *testing.T) {
	// Each Probe holds 1 + 2 calls: an and of two requireds.
	surface := func(probes int) string {
		cs := []string{column("root", ids(probes)...)}
		for i := range probes {
			id := fmt.Sprintf("p%d", i)
			cs = append(cs, probeOf(id, `"tabs":[{"title":"T","child":"`+id+`t"}],`+
				checksOf(callJSON("and", `"values":[`+required+`,`+required+`]`))), text(id+"t"))
		}
		return create(cs...)
	}
	if _, err := newSurface(t, surface(MaxCalls/3)); err != nil {
		t.Fatalf("%d calls: %v", MaxCalls/3*3, err)
	}
	if _, err := newSurface(t, surface(MaxCalls/3+1)); !errors.Is(err, errModel) {
		t.Fatalf("%d calls: %v, want a refusal", (MaxCalls/3+1)*3, err)
	}
}

func ids(n int) []string {
	var s []string
	for i := range n {
		s = append(s, fmt.Sprintf("p%d", i))
	}
	return s
}

// A function, a parameter or a dynamic form that this build does not
// know is a later release's: it makes only its surface unreadable, and
// the diff applies (ui.md §4.2, versioning.md §8.2 rule 6).
func TestAnUnknownFunctionParameterOrFormMakesOnlyItsSurfaceUnreadable(t *testing.T) {
	call := func(code, index uint64) []byte {
		b := []byte{dynCall}
		b = tlv.AppendUvarint(b, code)
		b = tlv.AppendUvarint(b, 1)
		b = tlv.AppendUvarint(b, index)
		return wireDyn(b, Dyn{Lit: StringValue("x")})
	}
	for name, value := range map[string][]byte{
		"an unknown function":  call(99, 1),
		"an unknown parameter": call(9, 5),
		"an unknown form":      {3, 0},
	} {
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(value), &probe.Props[5], tlv.NewReader(nil))
		if !errors.Is(err, tlv.ErrUnknown) || errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s: %v, want unknown", name, err)
		}
	}
	// In an action's context a call is a later release's in the same
	// way, but the forms are closed: another form is malformed.
	ctx := func(value []byte) []byte {
		b := tlv.AppendStr(nil, "go")
		b = tlv.AppendUvarint(b, 1)
		b = tlv.AppendStr(b, "k")
		return append(b, value...)
	}
	if _, err := readAction(tlv.NewReader(ctx(call(9, 1))), false); err != nil {
		t.Errorf("a formatString call in a context: %v", err)
	}
	if _, err := readAction(tlv.NewReader(ctx(call(99, 1))), false); !errors.Is(err, tlv.ErrUnknown) || errors.Is(err, tlv.ErrMalformed) {
		t.Errorf("an unknown function in a context: %v, want unknown", err)
	}
	if _, err := readAction(tlv.NewReader(ctx([]byte{3, 0})), false); !errors.Is(err, tlv.ErrMalformed) {
		t.Errorf("an unknown form in a context: %v, want malformed", err)
	}
}

// The function table is A2UI's basic set (B9), with codes and indexes
// that go up from 1 in table order, so that an addition only appends.
func TestTheFunctionTableIsTheBasicSetInCodeOrder(t *testing.T) {
	want := []string{"required", "regex", "length", "numeric", "email", "and", "or", "not",
		"formatString", "formatNumber", "formatCurrency", "formatDate", "pluralize", "openUrl", "@index"}
	if len(Functions) != len(want) {
		t.Fatalf("%d functions, want %d", len(Functions), len(want))
	}
	for i, f := range Functions {
		if f.Name != want[i] || int(f.Code) != i+1 {
			t.Errorf("function %d is %s with code %d, want %s with code %d", i, f.Name, f.Code, want[i], i+1)
		}
		for j, p := range f.Params {
			if int(p.Index) != j+1 {
				t.Errorf("%s.%s has index %d, want %d", f.Name, p.Name, p.Index, j+1)
			}
		}
		if len(f.Params) > MaxCallArgs {
			t.Errorf("%s has %d parameters, over MaxCallArgs", f.Name, len(f.Params))
		}
		for _, n := range f.OneOf {
			if _, ok := f.Param(n); !ok {
				t.Errorf("%s: OneOf names %s, which is not a parameter", f.Name, n)
			}
		}
	}
}

// The functions map of catalog.json is the Go table: each function's
// parameters, its required ones and its return type (§3.4 of the plan).
// TestTheCatalogDocumentIsTheGoTable keeps the file equal to
// CatalogJSON; this test reads that document back.
func TestTheCatalogsFunctionsAreTheGoTable(t *testing.T) {
	var doc struct {
		Functions map[string]struct {
			ReturnType string `json:"returnType"`
			Properties struct {
				Call struct {
					Const string `json:"const"`
				} `json:"@call"`
				Args struct {
					Properties map[string]any `json:"properties"`
					Required   []string       `json:"required"`
				} `json:"args"`
			} `json:"properties"`
		} `json:"functions"`
	}
	if err := json.Unmarshal(CatalogJSON(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Functions) != len(Functions)-1 {
		t.Fatalf("catalog.json has %d functions, the table %d with @index", len(doc.Functions), len(Functions))
	}
	for _, f := range Functions {
		if f.System {
			if _, ok := doc.Functions[f.Name]; ok {
				t.Errorf("catalog.json lists the system function %s", f.Name)
			}
			continue
		}
		got, ok := doc.Functions[f.Name]
		if !ok || got.Properties.Call.Const != f.Name || got.ReturnType != returnNames[f.Returns] {
			t.Errorf("%s: %+v", f.Name, got)
			continue
		}
		var required []string
		for _, p := range f.Params {
			if _, ok := got.Properties.Args.Properties[p.Name]; !ok {
				t.Errorf("%s: no parameter %s", f.Name, p.Name)
			}
			if p.Required {
				required = append(required, p.Name)
			}
		}
		if len(got.Properties.Args.Properties) != len(f.Params) || !slices.Equal(got.Properties.Args.Required, required) {
			t.Errorf("%s: the parameters %v, required %v", f.Name, got.Properties.Args.Properties, got.Properties.Args.Required)
		}
	}
}

// refCheck is a reference for checkCall, written apart from it from the
// rules of §3.4 of the plan, for FuzzCheckCall: whether a call at the
// level depth that stands where a value of the type want goes keeps
// every rule.
func refCheck(c *Call, want Kind, depth int) bool {
	var def *FunctionDef
	for i := range Functions {
		if Functions[i].Code == c.Fn {
			def = &Functions[i]
		}
	}
	if def == nil || depth > MaxCallDepth || len(c.Args) > MaxCallArgs {
		return false
	}
	// An action's call (inAction) takes every function, openUrl's void
	// too [A2UI common_types.json, Action].
	gives := map[ReturnType][]Kind{ReturnString: {String, Null, inAction}, ReturnBool: {Bool, String, Null, inAction},
		ReturnValidation: {Bool, String, Null, inAction}, ReturnNumber: {Number, String, Null, inAction}, ReturnVoid: {inAction}}
	if !slices.Contains(gives[def.Returns], want) {
		return false
	}
	scalar := func(k Kind) bool { return k == String || k == Number || k == Bool }
	// dynOK is a dynamic argument of the type k (Null for any).
	var dynOK func(d Dyn, k Kind) bool
	dynOK = func(d Dyn, k Kind) bool {
		if d.Call != nil {
			return refCheck(d.Call, k, depth+1)
		}
		if d.Bound {
			return true
		}
		if k == Null {
			return scalar(d.Lit.Kind)
		}
		return d.Lit.Kind == k
	}
	literal := func(d Dyn, k Kind) bool { return d.Call == nil && !d.Bound && d.Lit.Kind == k }
	given := map[string]bool{}
	last := -1
	for _, a := range c.Args {
		if int(a.Index) <= last {
			return false
		}
		last = int(a.Index)
		var p *ParamDef
		for i := range def.Params {
			if def.Params[i].Index == a.Index {
				p = &def.Params[i]
			}
		}
		if p == nil {
			return false
		}
		given[p.Name] = true
		// noValue: the argument holds no single value, as a list's does.
		noValue := !a.Value.Bound && a.Value.Call == nil && a.Value.Path == "" && a.Value.Lit.Equal(Value{})
		ok := false
		switch p.Type {
		case ArgBools:
			ok = noValue && len(a.List) >= 2 && len(a.List) <= MaxCallArgs
			for _, d := range a.List {
				ok = ok && dynOK(d, Bool)
			}
		case ArgPattern:
			if a.List == nil && literal(a.Value, String) {
				_, _, err := a2regex.Translate(a.Value.Lit.S)
				ok = err == nil
			}
		case ArgCount:
			ok = a.List == nil && literal(a.Value, Number) && a.Value.Lit.N >= 0 && a.Value.Lit.N == math.Floor(a.Value.Lit.N)
		case ArgLitNumber:
			ok = a.List == nil && literal(a.Value, Number)
		default:
			ok = a.List == nil && dynOK(a.Value, map[ArgType]Kind{ArgAny: Null, ArgString: String, ArgNumber: Number, ArgBool: Bool}[p.Type])
		}
		if !ok {
			return false
		}
	}
	for _, p := range def.Params {
		if p.Required && !given[p.Name] {
			return false
		}
	}
	if len(def.OneOf) > 0 && !slices.ContainsFunc(def.OneOf, func(n string) bool { return given[n] }) {
		return false
	}
	return true
}

// wantOf is the type that a fuzzed call stands for.
var wantOf = []Kind{Null, String, Bool, Number, Array, inAction}

// FuzzCheckCall holds the checks of a call (§3.4 of
// docs/plans/base-catalog-and-themes.md) to three rules. The JSON and
// the wire agree: a call that the wire reads and checkCall takes has a
// JSON form that the JSON checks read back to the same call and take,
// and a call that the JSON checks take has a wire form that reads back
// to the same call and is taken. checkCall agrees with refCheck, a
// reference written apart from it. And a refusal from the wire is
// malformed or unknown, nothing else. The input is read both as the
// wire form of a dynamic value and as JSON text.
func FuzzCheckCall(f *testing.F) {
	for _, c := range []string{required, emailCheck, format,
		callJSON("and", `"values":[`+required+`,`+emailCheck+`,true]`),
		callJSON("length", `"value":{"@path":"/t"},"min":1,"max":8`),
		callJSON("regex", `"value":"x","pattern":"^[a-z]+(\\.[a-z]+)*$"`),
		callJSON("numeric", `"value":{"@path":"/n"},"max":9.5`),
		callJSON("not", `"value":`+callJSON("or", `"values":[false,{"@path":"/b"}]`)),
		callJSON("pluralize", `"value":{"@path":"/n"},"one":"one","other":`+callJSON("formatNumber", `"value":1,"decimals":2,"grouping":true`)),
		callJSON("formatCurrency", `"value":{"@path":"/n"},"currency":"EUR"`),
		callJSON("formatDate", `"value":{"@path":"/d"},"format":"HH:mm"`),
		callJSON("openUrl", `"url":"https://example.com"`),
		callJSON("openUrl", `"url":{"@path":"/u"}`),
		callJSON("openUrl", `"url":`+format),
		callJSON("length", `"value":"x"`),
		`{"@call":"@index"}`, `{"@call":"@index","args":{"offset":1}}`,
		callJSON("regex", `"value":"x","pattern":"(a|ab)*c"`),
	} {
		v, err := parseValue([]byte(c), true, "")
		if err != nil {
			f.Fatal(err)
		}
		r := &reader{}
		d := r.propDyn("seed", v)
		if r.err != nil {
			f.Fatal(r.err)
		}
		for want := range wantOf {
			f.Add(wireDyn(nil, d), byte(want))
		}
		f.Add([]byte(c), byte(0))
	}
	f.Fuzz(func(t *testing.T, b []byte, w byte) {
		want := wantOf[int(w)%len(wantOf)]
		// The wire form.
		vr := tlv.NewReader(b)
		if d, err := readPropDyn(vr, 0); err != nil {
			if !errors.Is(err, tlv.ErrMalformed) && !errors.Is(err, tlv.ErrUnknown) {
				t.Fatalf("a refusal %v that is neither malformed nor unknown", err)
			}
		} else if d.Call != nil {
			err := checkCall(d.Call, want, 1)
			if ref := refCheck(d.Call, want, 1); (err == nil) != ref {
				t.Fatalf("checkCall says %v, the reference %v, for %x", err, ref, b)
			}
			if err == nil {
				j := appendDyn(nil, d, false)
				v, perr := parseValue(j, true, "")
				r := &reader{}
				jd := r.propDyn("fuzz", v)
				if perr != nil || r.err != nil || jd.Call == nil || !jd.equal(d) {
					t.Fatalf("the JSON of a call that the wire takes reads as another: %v, %v\n%s", perr, r.err, j)
				}
				if err := checkCall(jd.Call, want, 1); err != nil {
					t.Fatalf("the JSON checks refuse a call that the wire takes: %v\n%s", err, j)
				}
			}
		}
		// The JSON form.
		if !json.Valid(b) {
			return
		}
		v, err := parseValue(b, true, "")
		if err != nil || v.Kind != Object {
			return
		}
		r := &reader{}
		d := r.propDyn("fuzz", v)
		if r.err != nil || d.Call == nil {
			return
		}
		err = checkCall(d.Call, want, 1)
		if ref := refCheck(d.Call, want, 1); (err == nil) != ref {
			t.Fatalf("checkCall says %v, the reference %v, for %s", err, ref, b)
		}
		if err != nil {
			return
		}
		wb := wireDyn(nil, d)
		wr := tlv.NewReader(wb)
		got, err := readPropDyn(wr, 0)
		if err != nil || wr.Len() != 0 || !got.equal(d) {
			t.Fatalf("the wire form of a call that the JSON checks take reads as another: %v\n%s\n%x", err, b, wb)
		}
		if err := checkCall(got.Call, want, 1); err != nil {
			t.Fatalf("checkCall refuses the wire form of a call that it took from JSON: %v", err)
		}
	})
}
