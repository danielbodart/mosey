package checks

import (
	"errors"
	"math"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// gen makes a call tree and a data model from fuzz bytes. It makes
// calls that a2ui would refuse too, deeper than MaxCallDepth and with
// arguments of any type, since the evaluator must not trust its input.
type gen struct {
	b []byte
	i int
}

func (g *gen) next() byte {
	if g.i >= len(g.b) {
		return 0
	}
	c := g.b[g.i]
	g.i++
	return c
}

var (
	fuzzStrings = []string{"", "a", "true", "FALSE", "0", " 7 ", "1e3", "x@y.io", "${/a}", "${@index(offset: 1)}",
		`\${a}`, "${t}", "${formatString(value: /t)}", "${not(value: /b)}", "日本", "${", "}", "'", "valid",
		"USD", "eur", "XYZ", "ISO", "yyyy-MM-dd HH:mm a", "EEEE, MMMM d", "2026-09-04T23:30:00-05:00",
		"2024-02-29", "+275760-09-13T00:00:00Z", "1234.5", "-0", "${formatNumber(value: /a, decimals: 2)}",
		"${pluralize(value: /a, one: 'a', other: /t)}"}
	fuzzPaths    = []string{"/a", "/b", "/a/0", "/a/1", "/t", "", "/o", "/o/valid", "a", "0", "k", "/o/k/0"}
	fuzzKeys     = []string{"a", "b", "t", "o", "k", "valid", "message", "severity"}
	fuzzPatterns = []string{"^[a-z]+$", `\d+`, "(a|b)*c", "", "^.$", `^\w+@\w+\.\w{2,}$`, "a{2,3}?", "(a+)+"}
	fuzzNumbers  = []float64{0, math.Copysign(0, -1), 1, -1, 1.5, 3, 1e21, 1e-7, 0.1, 255, -1e300,
		0.125, 2.5, 2, 100, 101, -math.MaxFloat64, 1.0004}
	// fuzzLocales are userenv.LocaleTag's tags, and ones x/text has no
	// data for.
	fuzzLocales = []string{"", "de-DE", "fr", "cy", "ar-EG", "fa", "en-IN", "sv-SE", "xx-YY", "zz"}
)

func (g *gen) value(depth int) a2ui.Value {
	switch k := g.next() % 7; {
	case k == 0:
		return a2ui.Value{}
	case k == 1:
		return a2ui.BoolValue(g.next()%2 == 0)
	case k == 2:
		return a2ui.NumberValue(fuzzNumbers[int(g.next())%len(fuzzNumbers)])
	case k == 3:
		return a2ui.StringValue(fuzzStrings[int(g.next())%len(fuzzStrings)])
	case k == 4 && depth < 4:
		n := int(g.next() % 4)
		vs := make([]a2ui.Value, n)
		for i := range vs {
			vs[i] = g.value(depth + 1)
		}
		return a2ui.ArrayOf(vs...)
	case k == 5 && depth < 4:
		var ms []a2ui.Member
		seen := map[string]bool{}
		for range g.next() % 4 {
			key := fuzzKeys[int(g.next())%len(fuzzKeys)]
			if !seen[key] {
				seen[key] = true
				ms = append(ms, a2ui.M(key, g.value(depth+1)))
			}
		}
		return a2ui.ObjectOf(ms...)
	}
	return a2ui.StringValue(string(g.b[g.i:min(len(g.b), g.i+int(g.next()%16))]))
}

func (g *gen) dyn(depth int) a2ui.Dyn {
	switch g.next() % 4 {
	case 0:
		v := g.value(3)
		return a2ui.Dyn{Lit: v}
	case 1:
		return a2ui.Dyn{Bound: true, Path: fuzzPaths[int(g.next())%len(fuzzPaths)]}
	case 2:
		if depth < a2ui.MaxCallDepth+2 {
			return a2ui.Dyn{Call: g.call(depth + 1)}
		}
	}
	return a2ui.Dyn{Lit: a2ui.StringValue(fuzzStrings[int(g.next())%len(fuzzStrings)])}
}

func (g *gen) call(depth int) *a2ui.Call {
	def := &a2ui.Functions[int(g.next())%len(a2ui.Functions)]
	c := &a2ui.Call{Fn: def.Code}
	for _, p := range def.Params {
		if g.next()%4 == 0 {
			continue
		}
		a := a2ui.Arg{Index: p.Index}
		switch p.Type {
		case a2ui.ArgBools:
			for range g.next() % 4 {
				a.List = append(a.List, g.dyn(depth))
			}
		case a2ui.ArgPattern:
			a.Value = a2ui.Dyn{Lit: a2ui.StringValue(fuzzPatterns[int(g.next())%len(fuzzPatterns)])}
		default:
			a.Value = g.dyn(depth)
		}
		c.Args = append(c.Args, a)
	}
	return c
}

// returns says whether v is of the type that def declares.
func returns(def *a2ui.FunctionDef, v a2ui.Value) bool {
	switch def.Returns {
	case a2ui.ReturnBool:
		return v.Kind == a2ui.Bool
	case a2ui.ReturnValidation:
		_, ok := validity(v)
		return ok
	case a2ui.ReturnString:
		return v.Kind == a2ui.String && len(v.S) <= MaxString
	case a2ui.ReturnNumber:
		return v.Kind == a2ui.Number
	}
	return false
}

// FuzzEval holds the evaluator, for random call trees over random data
// models with a template at /t, in a random locale, and an action's
// call (Act) to the same, to five rules: it never panics; it stays
// within MaxEvals and MaxWork; it writes nothing to the data model, so a
// refused call changes no state; a result has the function's declared
// return type, and a string fits MaxString; and the same call, data,
// scope and locale give the same result, in a new Env and in one whose
// cache is warm. The format functions (format.go, date.go) are in the
// call trees like the others.
func FuzzEval(f *testing.F) {
	f.Add([]byte{8, 1, 1, 1, 4}, "Hello ${/a} ${not(value: /b)}")
	f.Add([]byte{14, 1, 1, 2, 1}, "${@index()}")
	f.Add([]byte{1, 2, 1, 3, 1, 0}, "${${${'x'}}}")
	f.Add([]byte{5, 0, 2, 2, 2, 2, 2, 2, 2, 2}, "${length(value: /a, max: 2)}")
	f.Add([]byte{0, 3, 3, 3, 5, 2, 5, 1, 7}, `\${x} ${'a\'b'} ${1e21} ${.5}`)
	// openUrl, whose code 14 is the 14th function, with a bound url and
	// one that formatString makes from the template.
	f.Add([]byte{13, 1, 1, 0}, "https://example.com/${/a}")
	f.Add([]byte{13, 1, 2, 8, 1, 1, 6}, "https://example.com/${/a}")
	f.Add([]byte{2, 9, 2, 13, 1, 0, 2, 0, 11, 3, 0, 3, 0, 1, 2, 14, 3}, "${formatCurrency(value: -2.5, currency: 'eur', decimals: 0)}")
	f.Add([]byte{3, 28, 11, 0, 3, 25, 0, 3, 23, 2}, "${formatDate(value: '2025-03-09T15:05:00', format: 'EEEE hh:mm a')}")
	f.Add([]byte{3, 1, 12, 0, 2, 7, 3, 3, 3, 3, 3, 3, 4}, "${pluralize(value: 3, few: 'f', other: 'o')}")
	f.Fuzz(func(t *testing.T, tree []byte, tpl string) {
		g := &gen{b: tree}
		data := g.value(0)
		if data.Kind != a2ui.Object {
			data = a2ui.ObjectOf(a2ui.M("a", data))
		}
		if len(tpl) <= MaxString {
			var err error
			if data, err = a2ui.Set(data, a2ui.Pointer{"t"}, a2ui.StringValue(tpl)); err != nil {
				return
			}
		}
		c := g.call(1)
		sc := Root
		if i := int(g.next()%5) - 1; i >= 0 {
			sc = Scope{Row: a2ui.Pointer{"a"}, Index: i}
		}
		tag := fuzzLocales[int(g.next())%len(fuzzLocales)]
		loc := userenv.Locale{Numeric: tag, Monetary: tag, Time: tag, Messages: tag}
		before := a2ui.AppendValueJSON(nil, data)

		e := NewEnv(data, nil, loc)
		v, err := e.Call(c, sc)
		if e.evals > MaxEvals || e.work > MaxWork {
			t.Fatalf("%d calls and %d work, over the bounds", e.evals, e.work)
		}
		if string(a2ui.AppendValueJSON(nil, data)) != string(before) {
			t.Fatal("the evaluator wrote to the data model")
		}
		def, _ := a2ui.LookupFunctionCode(c.Fn)
		if err == nil && !returns(def, v) {
			t.Fatalf("%s gave %s", def.Name, a2ui.AppendValueJSON(nil, v))
		}
		if err != nil && !v.Equal(a2ui.Value{}) {
			t.Fatalf("a call that fails gave %s", a2ui.AppendValueJSON(nil, v))
		}
		// The same input, in a new Env, and in one with this Env's warm
		// cache.
		for _, again := range []*Env{NewEnv(data, nil, loc), NewEnv(data, e.cache, loc)} {
			v2, err2 := again.Call(c, sc)
			if (err == nil) != (err2 == nil) || !v.Equal(v2) || errors.Is(err, ErrBudget) != errors.Is(err2, ErrBudget) {
				t.Fatalf("two results: %s (%v) and %s (%v)", a2ui.AppendValueJSON(nil, v), err, a2ui.AppendValueJSON(nil, v2), err2)
			}
		}
		// The call as an action's, at a press (Act, step 18): it writes
		// nothing and stays within the bounds. A call to another function
		// opens nothing and runs as the same call as a value. openUrl as a
		// value is blocked, and at a press it gives exactly the string
		// that its url gives.
		ea := NewEnv(data, nil, userenv.Locale{})
		open, aerr := ea.Act(c, sc)
		if ea.evals > MaxEvals || ea.work > MaxWork {
			t.Fatalf("Act: %d calls and %d work, over the bounds", ea.evals, ea.work)
		}
		if string(a2ui.AppendValueJSON(nil, data)) != string(before) {
			t.Fatal("Act wrote to the data model")
		}
		if def.Name != "openUrl" {
			if open != "" || (aerr == nil) != (err == nil) {
				t.Fatalf("Act of %s gave %q, %v; as a value %v", def.Name, open, aerr, err)
			}
		} else {
			if err == nil {
				t.Fatal("openUrl ran as a value")
			}
			var url a2ui.Dyn
			had := false
			for _, a := range c.Args {
				if a.Index == 1 {
					url, had = a.Value, true
				}
			}
			uv, uerr := NewEnv(data, nil, userenv.Locale{}).value(url, sc, 1)
			gives := had && uerr == nil && uv.Kind == a2ui.String
			if aerr == nil && (!gives || open != uv.S) {
				t.Fatalf("Act opened %q; the url gives %s (%v)", open, a2ui.AppendValueJSON(nil, uv), uerr)
			}
			if aerr != nil && (open != "" || gives && !errors.Is(aerr, ErrBudget)) {
				t.Fatalf("Act failed with %v and %q, but the url gives %s", aerr, open, a2ui.AppendValueJSON(nil, uv))
			}
		}
		// The template alone, through formatString.
		fs := &a2ui.Call{Fn: 9, Args: []a2ui.Arg{{Index: 1, Value: a2ui.Dyn{Bound: true, Path: "/t"}}}}
		v, err = NewEnv(data, nil, loc).Call(fs, sc)
		if err == nil && (v.Kind != a2ui.String || len(v.S) > MaxString) {
			t.Fatalf("formatString gave %s", a2ui.AppendValueJSON(nil, v))
		}
		v2, err2 := NewEnv(data, e.cache, loc).Call(fs, sc)
		if (err == nil) != (err2 == nil) || !v.Equal(v2) {
			t.Fatalf("formatString gave two results: %v, %v", err, err2)
		}
		// The checks of a component: a pass or a message for each.
		pairs := []a2ui.Pair{{Label: a2ui.Dyn{Call: c}, Text: "m"}, {Label: a2ui.Dyn{Bound: true, Path: "/o"}}}
		r := NewEnv(data, nil, loc).Checks(pairs, sc)
		for _, m := range r.Messages {
			if m.Text == "" || m.Severity != SeverityError && m.Severity != SeverityWarning && m.Severity != SeverityInfo {
				t.Fatalf("a message %+v", m)
			}
		}
		if r.Valid != (len(r.Errors()) == 0) {
			t.Fatalf("valid %v with errors %v", r.Valid, r.Errors())
		}
	})
}
