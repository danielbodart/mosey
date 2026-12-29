package checks

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The bounds of a template [A2UI web_core expression_parser.ts].
const (
	// MaxTemplateDepth is how deep interpolations and arguments nest in
	// one template [A2UI: MAX_DEPTH 100].
	MaxTemplateDepth = 100
	// MaxParts is the most parts of one template [A2UI:
	// MAX_EXPRESSION_PARTS 1000].
	MaxParts = 1000
)

// template is a formatString template, parsed: its parts in order, each
// a literal text or a value to convert to text.
type template []part

type part struct {
	text  string
	value *a2ui.Dyn
}

// formatString is A2UI's formatString: the template's text, with each
// ${expression} replaced by its value as text [A2UI a2ui_protocol.md,
// "String interpolation"].
func (e *Env) formatString(s string, sc Scope, depth int) (a2ui.Value, error) {
	// The parse costs its length, cached or not, so that the result does
	// not depend on what the cache holds.
	if err := e.spend(len(s) + 1); err != nil {
		return a2ui.Value{}, err
	}
	t, err := e.cache.template(s)
	if err != nil {
		return a2ui.Value{}, err
	}
	w := writer{max: MaxString}
	for _, p := range t {
		if p.value == nil {
			w.put(p.text)
			continue
		}
		v, err := e.value(*p.value, sc, depth)
		if err != nil {
			return a2ui.Value{}, err
		}
		w.text(v)
		if w.over {
			return a2ui.Value{}, ErrTooLong
		}
	}
	if w.over {
		return a2ui.Value{}, ErrTooLong
	}
	return a2ui.StringValue(w.b.String()), nil
}

// parseTemplate reads a formatString template, as A2UI's expression
// parser does [A2UI web_core expression_parser.ts, and its conformance
// cases, conformance/core/expressions.yaml]: text, "\${" for a literal
// "${", and "${expression}". An expression is a string in ' or " with
// the escapes \n, \t and \r; a number; true, false or null, which is "";
// a path; a call name(arg: expression, ...) of a function of the set;
// @index(...); or a nested ${...}. A call is held to the rules of a call
// of a line (a2ui.CheckCall), at the level 1: the evaluator bounds the
// depth below the formatString call.
func parseTemplate(s string) (template, error) {
	if !strings.Contains(s, "${") {
		if s == "" {
			return nil, nil
		}
		return template{{text: s}}, nil
	}
	p := &tparser{s: s}
	var t template
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			t = append(t, part{text: text.String()})
			text.Reset()
		}
	}
	for p.i < len(s) {
		if len(t) >= MaxParts {
			return nil, fmt.Errorf("a template of more than %d parts", MaxParts)
		}
		switch {
		case strings.HasPrefix(s[p.i:], "${"):
			p.i += 2
			content, err := p.interpolation()
			if err != nil {
				return nil, err
			}
			d, err := parseExpression(content, 1)
			if err != nil {
				return nil, err
			}
			if d.Call != nil {
				if err := a2ui.CheckCall(d.Call, a2ui.Null, 1); err != nil {
					return nil, fmt.Errorf("a call in the template: %w", err)
				}
			}
			if !d.Bound && d.Call == nil {
				// A literal is its text at once; "" is no part [A2UI].
				lit, err := Text(d.Lit, MaxString)
				if err != nil {
					return nil, err
				}
				text.WriteString(lit)
				continue
			}
			flush()
			t = append(t, part{value: &d})
		case strings.HasPrefix(s[p.i:], `\${`):
			text.WriteString("${")
			p.i += 3
		default:
			j := p.i + 1
			for j < len(s) && !strings.HasPrefix(s[j:], "${") && !strings.HasPrefix(s[j:], `\${`) {
				j++
			}
			text.WriteString(s[p.i:j])
			p.i = j
		}
	}
	flush()
	return t, nil
}

type tparser struct {
	s string
	i int
}

// interpolation is the text of an interpolation up to its "}", which it
// skips: braces nest, and a quoted string's braces do not count.
func (p *tparser) interpolation() (string, error) {
	start, depth := p.i, 1
	for p.i < len(p.s) && depth > 0 {
		c := p.s[p.i]
		p.i++
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		case '\'', '"':
			for p.i < len(p.s) {
				d := p.s[p.i]
				p.i++
				if d == '\\' {
					p.i++
				} else if d == c {
					break
				}
			}
		}
	}
	if depth > 0 || p.i > len(p.s) {
		return "", errors.New("an interpolation with no '}'")
	}
	return p.s[start : p.i-1], nil
}

// expr reads one expression.
type expr struct {
	s string
	i int
}

func parseExpression(s string, depth int) (a2ui.Dyn, error) {
	s = strings.TrimFunc(s, jsSpace)
	if s == "" {
		return lit(a2ui.StringValue("")), nil
	}
	x := &expr{s: s}
	d, err := x.expression(depth)
	if err != nil {
		return a2ui.Dyn{}, err
	}
	if x.i < len(s) {
		return a2ui.Dyn{}, fmt.Errorf("characters after the expression: %.32q", s[x.i:])
	}
	return d, nil
}

func lit(v a2ui.Value) a2ui.Dyn { return a2ui.Dyn{Lit: v} }

func (x *expr) peek() rune {
	if x.i >= len(x.s) {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(x.s[x.i:])
	return r
}

func (x *expr) next() rune {
	r, n := utf8.DecodeRuneInString(x.s[x.i:])
	x.i += n
	return r
}

func (x *expr) skipSpace() {
	for x.i < len(x.s) && jsSpace(x.peek()) {
		x.next()
	}
}

func (x *expr) expression(depth int) (a2ui.Dyn, error) {
	if depth > MaxTemplateDepth {
		return a2ui.Dyn{}, fmt.Errorf("a template nested more than %d deep", MaxTemplateDepth)
	}
	x.skipSpace()
	rest := x.s[x.i:]
	switch {
	case rest == "":
		return lit(a2ui.StringValue("")), nil
	case strings.HasPrefix(rest, "${"):
		x.i += 2
		p := &tparser{s: x.s, i: x.i}
		content, err := p.interpolation()
		if err != nil {
			return a2ui.Dyn{}, err
		}
		x.i = p.i
		return parseExpression(content, depth+1)
	case rest[0] == '\'' || rest[0] == '"':
		return x.quoted()
	case x.numberStart():
		return x.number()
	}
	for _, k := range []struct {
		word string
		v    a2ui.Value
	}{{"true", a2ui.BoolValue(true)}, {"false", a2ui.BoolValue(false)}, {"null", a2ui.StringValue("")}} {
		if strings.HasPrefix(rest, k.word) {
			if r, _ := utf8.DecodeRuneInString(rest[len(k.word):]); len(rest) == len(k.word) || !idContinue(r) {
				x.i += len(k.word)
				return lit(k.v), nil
			}
		}
	}
	token, err := x.pathOrName()
	if err != nil {
		return a2ui.Dyn{}, err
	}
	x.skipSpace()
	if x.peek() == '(' && x.i < len(x.s) {
		return x.call(token, depth)
	}
	if strings.HasPrefix(token, "@") {
		return a2ui.Dyn{}, fmt.Errorf("no '(' after %.32q", token)
	}
	if token == "" {
		return lit(a2ui.StringValue("")), nil
	}
	return a2ui.Dyn{Bound: true, Path: token}, nil
}

// pathOrName reads a path, of XID_Continue and "/", "." and "-", or a
// system function's name, "@" and ASCII letters, digits and "_".
func (x *expr) pathOrName() (string, error) {
	start := x.i
	if x.peek() == '@' {
		x.next()
		if c := x.peek(); !(c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') || x.i >= len(x.s) {
			return "", errors.New("an '@' that starts no name")
		}
		for x.i < len(x.s) {
			c := x.peek()
			if !(c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
				break
			}
			x.next()
		}
		return x.s[start:x.i], nil
	}
	for x.i < len(x.s) {
		c := x.peek()
		if !idContinue(c) && c != '/' && c != '.' && c != '-' {
			break
		}
		x.next()
	}
	return x.s[start:x.i], nil
}

// call reads the arguments of a call to name, and makes the call. A
// name that is not a function of the set fails, as a call that the
// renderer does not have does in a template [A2UI: "a part that calls a
// function the renderer does not implement fails"].
func (x *expr) call(name string, depth int) (a2ui.Dyn, error) {
	def, ok := a2ui.LookupFunction(name)
	if !ok {
		return a2ui.Dyn{}, fmt.Errorf("the template calls %.32q, which is not a function of the set", name)
	}
	x.next() // (
	x.skipSpace()
	c := &a2ui.Call{Fn: def.Code}
	for x.i < len(x.s) && x.peek() != ')' {
		argName := x.identifier()
		x.skipSpace()
		if x.peek() != ':' || x.i >= len(x.s) {
			return a2ui.Dyn{}, fmt.Errorf("no ':' after the argument name %.32q of %s", argName, name)
		}
		x.next()
		if argName == "" {
			return a2ui.Dyn{}, fmt.Errorf("no argument name before ':' in %s", name)
		}
		pd, ok := def.Param(argName)
		if !ok {
			return a2ui.Dyn{}, fmt.Errorf("%s has no parameter %.32q", name, argName)
		}
		x.skipSpace()
		v, err := x.expression(depth + 1)
		if err != nil {
			return a2ui.Dyn{}, err
		}
		// A name given twice keeps its last value, as an ECMAScript
		// object does [A2UI web_core parseFunctionCall].
		c.Args = slices.DeleteFunc(c.Args, func(a a2ui.Arg) bool { return a.Index == pd.Index })
		if len(c.Args) >= a2ui.MaxCallArgs {
			return a2ui.Dyn{}, fmt.Errorf("%s has more than %d arguments", name, a2ui.MaxCallArgs)
		}
		c.Args = append(c.Args, a2ui.Arg{Index: pd.Index, Value: v})
		x.skipSpace()
		if x.peek() == ',' && x.i < len(x.s) {
			x.next()
			x.skipSpace()
		}
	}
	if x.peek() != ')' || x.i >= len(x.s) {
		return a2ui.Dyn{}, fmt.Errorf("no ')' after the arguments of %s", name)
	}
	x.next()
	slices.SortFunc(c.Args, func(a, b a2ui.Arg) int { return int(a.Index) - int(b.Index) })
	return a2ui.Dyn{Call: c}, nil
}

// identifier reads an argument name: XID_Start, then XID_Continue.
func (x *expr) identifier() string {
	if x.i >= len(x.s) || !idStart(x.peek()) {
		return ""
	}
	start := x.i
	x.next()
	for x.i < len(x.s) && idContinue(x.peek()) {
		x.next()
	}
	return x.s[start:x.i]
}

func (x *expr) quoted() (a2ui.Dyn, error) {
	q := x.next()
	var b strings.Builder
	for x.i < len(x.s) {
		c := x.next()
		switch {
		case c == '\\':
			if x.i >= len(x.s) {
				return a2ui.Dyn{}, errors.New("a string with no closing quote")
			}
			switch n := x.next(); n {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteRune(n)
			}
		case c == q:
			return lit(a2ui.StringValue(b.String())), nil
		default:
			b.WriteRune(c)
		}
	}
	return a2ui.Dyn{}, errors.New("a string with no closing quote")
}

func (x *expr) numberStart() bool {
	s := x.s[x.i:]
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	return s != "" && (isDigit(s[0]) || s[0] == '.' && len(s) > 1 && isDigit(s[1]))
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func (x *expr) number() (a2ui.Dyn, error) {
	start := x.i
	if c := x.s[x.i]; c == '+' || c == '-' {
		x.i++
	}
	for x.i < len(x.s) && (isDigit(x.s[x.i]) || x.s[x.i] == '.') {
		x.i++
	}
	if x.i < len(x.s) && (x.s[x.i] == 'e' || x.s[x.i] == 'E') {
		x.i++
		if x.i < len(x.s) && (x.s[x.i] == '+' || x.s[x.i] == '-') {
			x.i++
		}
		for x.i < len(x.s) && isDigit(x.s[x.i]) {
			x.i++
		}
	}
	t := x.s[start:x.i]
	if !decimal(t) {
		return a2ui.Dyn{}, fmt.Errorf("a number %.32q that is not a decimal literal", t)
	}
	n, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsInf(n, 0) {
		return a2ui.Dyn{}, fmt.Errorf("a number %.32q out of range", t)
	}
	return lit(a2ui.NumberValue(n + 0)), nil // + 0 makes -0 0 [A2UI]
}

// idStart and idContinue are Unicode's XID_Start and XID_Continue [UAX
// #31], as Go's unicode tables give them: ID_Start and ID_Continue,
// which differ from the XID sets only in a few characters that NFKC
// changes.
func idStart(r rune) bool {
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start) &&
		!unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}

func idContinue(r rune) bool {
	return idStart(r) || unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue) &&
		!unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}
