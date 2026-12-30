package checks

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/danielbodart/mosey/internal/ui/a2regex"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/userenv"
)

// The bounds of an evaluation (doc.go).
const (
	// MaxEvals is the most calls that one Env evaluates [choice: a
	// surface holds at most a2ui.MaxCalls calls, and a template repeats
	// them for each row; 16384 is 128 calls for 128 rows].
	MaxEvals = 16384
	// MaxWork is the most work that one Env does, in the units of
	// a2regex's size times bytes [choice: room for one match of the
	// largest pattern, a2regex.MaxSize, against the longest value, 4096
	// code points of 4 bytes, which is 2001 × 16385 units; the worst
	// case, BenchmarkTheWorstWork, measured about 40 ms on an i7-8700
	// under load, once for each change of the data].
	MaxWork = 1 << 25
	// MaxString is the longest string that a call gives, in bytes: the
	// longest string of the model (tlv.MaxString).
	MaxString = tlv.MaxString
	// MaxCached is the most patterns, and the most templates, that a
	// Cache keeps [A2UI web_core keeps 256 compiled patterns].
	MaxCached = 256
)

// The errors of a call that fails.
var (
	// ErrBudget is a call past MaxEvals or MaxWork.
	ErrBudget = errors.New("the surface's calls need more work than mosey does for one view")
	// ErrNotYet is a call to a function that this build does not run yet.
	ErrNotYet = errors.New("this function is not in moseygui yet")
	// ErrNoTemplate is @index outside a template [A2UI: "@index function
	// can only be evaluated inside a collection template iteration
	// scope"].
	ErrNoTemplate = errors.New("@index outside a List template")
	// ErrTooLong is a string result over MaxString.
	ErrTooLong = errors.New("a result over the longest string")
)

// NoIndex is the Index of a Scope outside any template.
const NoIndex = -1

// Scope is where a value is evaluated: the pointer of a template's row,
// which a relative path is under, and the row's index in the innermost
// template, which @index gives (B27). Root is the scope of a surface's
// root.
type Scope struct {
	Row   a2ui.Pointer
	Index int
}

// Root is the scope outside any template.
var Root = Scope{Index: NoIndex}

// Env evaluates the calls of one surface against one copy of its data
// model. It is not safe for use by more than one goroutine; its Cache is.
type Env struct {
	data  a2ui.Value
	cache *Cache
	// locale is the user's, from main (userenv.Locale), which the format
	// functions read: formatNumber its Numeric, formatCurrency its
	// Monetary and pluralize its Messages (format.go).
	locale userenv.Locale
	evals  int
	work   int
	// spent says that a call failed for ErrBudget.
	spent bool
	// press says that Act runs an action's call: openUrl runs only then.
	press bool
}

// NewEnv is an Env over data in the user's locale that uses cache, or a
// cache of its own when cache is nil.
func NewEnv(data a2ui.Value, cache *Cache, locale userenv.Locale) *Env {
	if cache == nil {
		cache = NewCache()
	}
	return &Env{data: data, cache: cache, locale: locale}
}

// Spent says that a call failed because the Env reached MaxEvals or
// MaxWork, so that moseygui can log it once.
func (e *Env) Spent() bool { return e.spent }

// Resolve is the value of d in the scope s: its literal, what its
// binding finds, or what its call gives. ok is false when the binding
// finds nothing or the call fails, which A2UI resolves to null [A2UI
// a2ui_protocol.md, "Dynamic Value Binding Failure"].
func (e *Env) Resolve(d a2ui.Dyn, s Scope) (v a2ui.Value, ok bool) {
	if d.Call != nil {
		v, err := e.Call(d.Call, s)
		return v, err == nil
	}
	if !d.Bound {
		return d.Lit, true
	}
	return e.lookup(d.Path, s)
}

// Call is what the call c gives in the scope s, or why it fails.
func (e *Env) Call(c *a2ui.Call, s Scope) (a2ui.Value, error) {
	return e.call(c, s, 1)
}

func (e *Env) lookup(path string, s Scope) (a2ui.Value, bool) {
	p, err := a2ui.ResolvePath(s.Row, path)
	if err != nil {
		return a2ui.Value{}, false
	}
	return a2ui.Lookup(e.data, p)
}

// spend takes n units of work from the budget.
func (e *Env) spend(n int) error {
	if n > MaxWork-e.work {
		e.spent = true
		return ErrBudget
	}
	e.work += n
	return nil
}

// value is an argument's value: a binding that finds nothing is null,
// as A2UI's absent value is, and a call that fails fails its caller.
func (e *Env) value(d a2ui.Dyn, s Scope, depth int) (a2ui.Value, error) {
	if d.Call != nil {
		return e.call(d.Call, s, depth+1)
	}
	if !d.Bound {
		return d.Lit, nil
	}
	v, _ := e.lookup(d.Path, s)
	return v, nil
}

// args are the values of a call's arguments, by parameter index, with
// had saying which were given.
type args struct {
	v    [a2ui.MaxCallArgs + 1]a2ui.Value
	had  [a2ui.MaxCallArgs + 1]bool
	list []a2ui.Value
}

func (a *args) get(def *a2ui.FunctionDef, name string) (a2ui.Value, bool) {
	pd, ok := def.Param(name)
	if !ok || int(pd.Index) >= len(a.v) {
		return a2ui.Value{}, false
	}
	return a.v[pd.Index], a.had[pd.Index]
}

func (e *Env) call(c *a2ui.Call, s Scope, depth int) (a2ui.Value, error) {
	// a2ui holds a call of a line to these bounds already (checkCall).
	// The evaluator holds them again: a formatString template's calls
	// sit below its own, and the evaluator must not trust its input.
	if depth > a2ui.MaxCallDepth {
		return a2ui.Value{}, fmt.Errorf("calls nested more than %d deep", a2ui.MaxCallDepth)
	}
	if e.evals >= MaxEvals {
		e.spent = true
		return a2ui.Value{}, ErrBudget
	}
	e.evals++
	def, ok := a2ui.LookupFunctionCode(c.Fn)
	if !ok {
		return a2ui.Value{}, fmt.Errorf("the function %d is not in the table", c.Fn)
	}
	if len(c.Args) > a2ui.MaxCallArgs {
		return a2ui.Value{}, fmt.Errorf("%s has %d arguments", def.Name, len(c.Args))
	}
	var a args
	for _, x := range c.Args {
		pd, ok := def.ParamByIndex(x.Index)
		if !ok || int(x.Index) >= len(a.v) {
			return a2ui.Value{}, fmt.Errorf("%s has no parameter %d", def.Name, x.Index)
		}
		if pd.Type == a2ui.ArgBools {
			if len(x.List) > a2ui.MaxCallArgs {
				return a2ui.Value{}, fmt.Errorf("%s.%s has %d values", def.Name, pd.Name, len(x.List))
			}
			a.list = make([]a2ui.Value, 0, len(x.List))
			for _, d := range x.List {
				v, err := e.value(d, s, depth)
				if err != nil {
					return a2ui.Value{}, err
				}
				a.list = append(a.list, v)
			}
			a.had[x.Index] = true
			continue
		}
		v, err := e.value(x.Value, s, depth)
		if err != nil {
			return a2ui.Value{}, err
		}
		a.v[x.Index], a.had[x.Index] = v, true
	}
	v, err := e.run(def, &a, s, depth)
	if err != nil {
		return a2ui.Value{}, fmt.Errorf("%s: %w", def.Name, err)
	}
	return v, nil
}

// validation is A2UI's ValidationResult of a validation function. It has
// no message, so the check's own message shows [A2UI a2ui_protocol.md,
// "DynamicBoolean and CheckRule Coercion", rule 2: the CheckRule's
// message is the fallback].
func validation(valid bool) a2ui.Value {
	return a2ui.ObjectOf(a2ui.M("valid", a2ui.BoolValue(valid)))
}

func (e *Env) run(def *a2ui.FunctionDef, a *args, s Scope, depth int) (a2ui.Value, error) {
	value, _ := a.get(def, "value")
	switch def.Name {
	case "required":
		return validation(required(value)), nil
	case "regex":
		p, _ := a.get(def, "pattern")
		if p.Kind != a2ui.String {
			return a2ui.Value{}, errors.New("a pattern that is not a string")
		}
		ok, err := e.regex(value, p.S)
		return validation(ok), err
	case "length":
		lo, hasLo := a.get(def, "min")
		hi, hasHi := a.get(def, "max")
		return validation(length(value, lo, hasLo, hi, hasHi)), nil
	case "numeric":
		lo, hasLo := a.get(def, "min")
		hi, hasHi := a.get(def, "max")
		return validation(numeric(value, lo, hasLo, hi, hasHi)), nil
	case "email":
		return validation(value.Kind == a2ui.String && email(value.S)), nil
	case "and", "or":
		if len(a.list) < 2 {
			return a2ui.Value{}, errors.New("fewer than 2 values")
		}
		all, some := true, false
		for _, v := range a.list {
			b := Bool(v)
			all, some = all && b, some || b
		}
		if def.Name == "and" {
			return a2ui.BoolValue(all), nil
		}
		return a2ui.BoolValue(some), nil
	case "not":
		return a2ui.BoolValue(!Bool(value)), nil
	case "formatString":
		t, err := Text(value, MaxString)
		if err != nil {
			return a2ui.Value{}, err
		}
		return e.formatString(t, s, depth)
	case "openUrl":
		u, _ := a.get(def, "url")
		return e.openURL(u, depth)
	case "@index":
		if s.Index < 0 {
			return a2ui.Value{}, ErrNoTemplate
		}
		off := 0.0
		if o, ok := a.get(def, "offset"); ok {
			if o.Kind != a2ui.Number || math.IsNaN(o.N) || math.IsInf(o.N, 0) {
				return a2ui.Value{}, errors.New("an offset that is not a finite number")
			}
			off = o.N
		}
		return a2ui.NumberValue(float64(s.Index) + off), nil
	case "formatNumber", "formatCurrency", "pluralize":
		r, err := e.format(def, a, value)
		if err != nil {
			return a2ui.Value{}, err
		}
		if len(r) > MaxString {
			return a2ui.Value{}, ErrTooLong
		}
		return a2ui.StringValue(r), nil
	case "formatDate":
		p, _ := a.get(def, "format")
		return e.formatDate(value, p)
	}
	return a2ui.Value{}, ErrNotYet
}

// format runs the format functions that read the locale. Each category
// of the locale is the one that POSIX names for it [POSIX.1-2017 §7.3]:
// LC_NUMERIC for a number's marks, LC_MONETARY for an amount's, and
// LC_MESSAGES for pluralize, whose forms are the text of a message in
// its language.
func (e *Env) format(def *a2ui.FunctionDef, a *args, value a2ui.Value) (string, error) {
	dec, hasDec := a.get(def, "decimals")
	grp, hasGrp := a.get(def, "grouping")
	switch def.Name {
	case "formatNumber":
		return formatNumber(tag(e.locale.Numeric), value, dec, hasDec, grp, hasGrp)
	case "formatCurrency":
		code, _ := a.get(def, "currency")
		return formatCurrency(tag(e.locale.Monetary), value, code, dec, hasDec, grp, hasGrp)
	}
	return pluralize(tag(e.locale.Messages), value, func(name string) (a2ui.Value, bool) {
		return a.get(def, name)
	})
}

// regex matches value, as text, against pattern [A2UI v1.0
// a2ui_protocol.md, "regex"]: the value is String(value ?? "") in
// ECMAScript's terms, and one over a2regex.MaxValue code points does
// not match.
func (e *Env) regex(value a2ui.Value, pattern string) (bool, error) {
	re, err := e.cache.regexp(pattern)
	if err != nil {
		return false, err
	}
	// A value whose text is over 4 bytes for each code point that
	// a2regex.MaxValue allows has more code points than that.
	t, ok := jsString(value, 4*a2regex.MaxValue)
	if !ok {
		return false, nil
	}
	if err := e.spend((re.Size + 1) * (len(t) + 1)); err != nil {
		return false, err
	}
	return re.Match(t), nil
}

// Cache keeps what a surface's calls compile: its patterns and its
// templates, MaxCached of each. It is a cache only: a result is the
// same with it as without it. It is safe for use by more than one
// goroutine.
type Cache struct {
	mu        sync.Mutex
	patterns  map[string]cachedRegexp
	templates map[string]cachedTemplate
}

type cachedRegexp struct {
	re  *a2regex.Regexp
	err error
}

type cachedTemplate struct {
	t   template
	err error
}

// NewCache is an empty Cache.
func NewCache() *Cache {
	return &Cache{patterns: map[string]cachedRegexp{}, templates: map[string]cachedTemplate{}}
}

func (c *Cache) regexp(pattern string) (*a2regex.Regexp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.patterns[pattern]; ok {
		return r.re, r.err
	}
	re, err := a2regex.Compile(pattern)
	if len(c.patterns) >= MaxCached {
		clear(c.patterns) // a surface has at most a2ui.MaxCalls patterns
	}
	c.patterns[pattern] = cachedRegexp{re, err}
	return re, err
}

func (c *Cache) template(s string) (template, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.templates[s]; ok {
		return t.t, t.err
	}
	t, err := parseTemplate(s)
	if len(c.templates) >= MaxCached {
		clear(c.templates)
	}
	c.templates[s] = cachedTemplate{t, err}
	return t, err
}
