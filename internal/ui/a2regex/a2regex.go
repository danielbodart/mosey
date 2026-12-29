package a2regex

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The bounds of a pattern and of a value [A2UI v1.0 a2ui_protocol.md,
// "regex safety check"], and of what a pattern compiles to.
const (
	// MaxPattern is the most code points that a pattern has [A2UI: "longer
	// than 256 code points" is rejected].
	MaxPattern = 256
	// MaxValue is the most code points of a value that regex matches; a
	// longer value does not match, and is no error [A2UI].
	MaxValue = 4096
	// MaxCount is the largest count of a {n} or {n,m} repeat: RE2's
	// limit, which Go's regexp/syntax holds.
	MaxCount = 1000
	// MaxSize bounds what a pattern compiles to, in the units of Size:
	// about one instruction of Go's regexp program each [choice: a
	// pattern of 256 code points such as (?:a{1000}){1000} would
	// otherwise compile to a program of a million instructions, tens of
	// MiB, and every match of it would walk them all].
	MaxSize = 2000
)

// Code is the class of a refusal, as A2UI's conformance cases name it.
type Code string

// The codes of a refusal [A2UI conformance core/functions.yaml].
const (
	TooLong     Code = "PATTERN_TOO_LONG"
	Unsupported Code = "UNSUPPORTED_SYNTAX"
	Nested      Code = "NESTED_QUANTIFIER"
	Overlapping Code = "OVERLAPPING_ALTERNATION"
	Adjacent    Code = "ADJACENT_OVERLAP"
)

// Error is a pattern that the dialect or its safety check refuses.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Detail) }

func refuse(c Code, format string, a ...any) *Error {
	return &Error{Code: c, Detail: fmt.Sprintf(format, a...)}
}

// Regexp is a pattern of the dialect, compiled.
type Regexp struct {
	re *regexp.Regexp
	// Size is the pattern's size (Translate): what one match costs for
	// each code point of the value, about.
	Size int
}

// Compile translates pattern (Translate) and compiles the result.
func Compile(pattern string) (*Regexp, error) {
	src, size, err := Translate(pattern)
	if err != nil {
		return nil, err
	}
	re, err := regexp.Compile(src)
	if err != nil {
		// Translate ran regexp/syntax's parser on src, so this is a bug
		// of this package; the pattern is refused, never run.
		return nil, refuse(Unsupported, "%v", err)
	}
	return &Regexp{re: re, Size: size}, nil
}

// Match says whether the pattern matches anywhere in value, as
// ECMAScript's RegExp.prototype.test does [A2UI: "search semantics"]. A
// value longer than MaxValue code points does not match [A2UI].
func (r *Regexp) Match(value string) bool {
	if utf8.RuneCountInString(value) > MaxValue {
		return false
	}
	return r.re.MatchString(value)
}

// Translate parses pattern in A2UI's regex dialect, holds it to the
// safety check, and gives the same pattern in Go's regexp syntax, with
// its size: about the number of instructions of its program, at most
// MaxSize. The pattern is refused whole at its first error.
func Translate(pattern string) (string, int, error) {
	if !utf8.ValidString(pattern) {
		return "", 0, refuse(Unsupported, "a pattern that is not UTF-8")
	}
	if n := utf8.RuneCountInString(pattern); n > MaxPattern {
		return "", 0, refuse(TooLong, "%d code points, over %d", n, MaxPattern)
	}
	p := &parser{src: []rune(pattern)}
	tree := p.disjunction()
	if p.err == nil && p.i < len(p.src) {
		p.fail("an unmatched )")
	}
	if p.err != nil {
		return "", 0, p.err
	}
	switch {
	case nestedQuantifier(tree):
		return "", 0, refuse(Nested, "a repeat of more than one over an unbounded repeat")
	case overlappingAlternation(tree):
		return "", 0, refuse(Overlapping, "an unbounded repeat of branches that can start with the same character")
	case adjacentOverlap(tree):
		return "", 0, refuse(Adjacent, "two unbounded repeats of overlapping characters side by side")
	}
	size := sizeOf(tree)
	if size > MaxSize {
		return "", 0, refuse(Unsupported, "a pattern of size %d, over %d", size, MaxSize)
	}
	var b strings.Builder
	emit(&b, tree)
	src := b.String()
	if _, err := syntax.Parse(src, syntax.Perl); err != nil {
		return "", 0, refuse(Unsupported, "RE2 refuses it: %v", err)
	}
	return src, size, nil
}

// --- The tree ---

type kind uint8

const (
	kEmpty kind = iota
	kSet
	kAnchor
	kGroup
	kRepeat
	kCat
	kAlt
)

// node is one part of a pattern. A set is a literal, a class, a class
// escape or the dot: what one code point can be. An anchor is ^, $, \b
// or \B, written in Go's form. A repeat has max -1 for no upper bound.
type node struct {
	k       kind
	set     set
	anchor  string
	capture bool
	subs    []*node
	min     int
	max     int
	lazy    bool
}

// --- The parser ---

type parser struct {
	src []rune
	i   int
	err *Error
}

func (p *parser) fail(format string, a ...any) {
	if p.err == nil {
		p.err = refuse(Unsupported, format, a...)
	}
}

// peek is the code point off places on, or -1 past the end.
func (p *parser) peek(off int) rune {
	if p.i+off >= len(p.src) {
		return -1
	}
	return p.src[p.i+off]
}

func (p *parser) disjunction() *node {
	alts := []*node{p.alternative()}
	for p.err == nil && p.peek(0) == '|' {
		p.i++
		alts = append(alts, p.alternative())
	}
	if len(alts) == 1 {
		return alts[0]
	}
	return &node{k: kAlt, subs: alts}
}

func (p *parser) alternative() *node {
	var items []*node
	for p.err == nil {
		if c := p.peek(0); c == -1 || c == '|' || c == ')' {
			break
		}
		items = append(items, p.term())
	}
	switch len(items) {
	case 0:
		return &node{k: kEmpty}
	case 1:
		return items[0]
	}
	return &node{k: kCat, subs: items}
}

func (p *parser) term() *node {
	var anchor string
	switch c := p.peek(0); {
	case c == '^':
		anchor = `\A`
	case c == '$':
		anchor = `\z`
	case c == '\\' && p.peek(1) == 'b':
		anchor = `\b`
	case c == '\\' && p.peek(1) == 'B':
		anchor = `\B`
	}
	if anchor != "" {
		if anchor == `\b` || anchor == `\B` {
			p.i += 2
		} else {
			p.i++
		}
		if quantifierStart(p.peek(0)) {
			p.fail("a repeat of an assertion")
		}
		return &node{k: kAnchor, anchor: anchor}
	}
	return p.quantifier(p.atom())
}

func quantifierStart(c rune) bool { return c == '*' || c == '+' || c == '?' || c == '{' }

func (p *parser) atom() *node {
	c := p.peek(0)
	switch c {
	case '.':
		p.i++
		return &node{k: kSet, set: dotSet}
	case '(':
		return p.group()
	case '[':
		return &node{k: kSet, set: p.class()}
	case '\\':
		p.i++
		switch e := p.peek(0); e {
		case 'd', 'D', 'w', 'W', 's', 'S':
			p.i++
			return &node{k: kSet, set: classEscape(e)}
		}
		return &node{k: kSet, set: one(p.charEscape(false))}
	case '*', '+', '?', '{':
		p.fail("a repeat of nothing")
	case ']', '}':
		p.fail("a lone %c", c)
	default:
		p.i++
		return &node{k: kSet, set: one(c)}
	}
	return &node{k: kEmpty}
}

func (p *parser) group() *node {
	p.i++ // (
	g := &node{k: kGroup, capture: true}
	if p.peek(0) == '?' {
		switch p.peek(1) {
		case ':':
			p.i += 2
			g.capture = false
		case '=', '!':
			p.fail("a lookahead: Go's RE2 has none")
		case '<':
			if n := p.peek(2); n == '=' || n == '!' {
				p.fail("a lookbehind")
			} else {
				p.fail("a named group")
			}
		default:
			p.fail("an inline flag or a group that the dialect does not have")
		}
	}
	if p.err != nil {
		return g
	}
	g.subs = []*node{p.disjunction()}
	if p.err == nil && p.peek(0) != ')' {
		p.fail("an unclosed group")
	}
	p.i++
	return g
}

func (p *parser) quantifier(a *node) *node {
	if p.err != nil {
		return a
	}
	r := &node{k: kRepeat, subs: []*node{a}}
	switch p.peek(0) {
	case '*':
		r.min, r.max = 0, -1
		p.i++
	case '+':
		r.min, r.max = 1, -1
		p.i++
	case '?':
		r.min, r.max = 0, 1
		p.i++
	case '{':
		p.i++
		lo, ok := p.count()
		if !ok {
			p.fail("a { that is no repeat")
			return a
		}
		r.min, r.max = lo, lo
		if p.peek(0) == ',' {
			p.i++
			r.max = -1
			if p.peek(0) != '}' {
				if r.max, ok = p.count(); !ok {
					p.fail("a { that is no repeat")
					return a
				}
			}
		}
		if p.peek(0) != '}' {
			p.fail("a { that is no repeat")
			return a
		}
		p.i++
		if r.max != -1 && r.min > r.max {
			p.fail("a repeat {%d,%d} out of order", r.min, r.max)
			return a
		}
		if r.min > MaxCount || r.max > MaxCount {
			p.fail("a repeat count over %d, which RE2 refuses", MaxCount)
			return a
		}
	default:
		return a
	}
	if p.peek(0) == '?' {
		r.lazy = true
		p.i++
	}
	return r
}

// count reads decimal digits; a value past MaxCount reads as
// MaxCount+1, so that no count overflows.
func (p *parser) count() (int, bool) {
	n, digits := 0, 0
	for c := p.peek(0); c >= '0' && c <= '9'; c = p.peek(0) {
		if n <= MaxCount {
			n = n*10 + int(c-'0')
		}
		digits++
		p.i++
	}
	return min(n, MaxCount+1), digits > 0
}

// charEscape reads the escape after a backslash that stands for one code
// point. In a class, \b is U+0008 and \- is "-" [ECMAScript ClassEscape].
func (p *parser) charEscape(inClass bool) rune {
	c := p.peek(0)
	p.i++
	switch c {
	case 't':
		return '\t'
	case 'n':
		return '\n'
	case 'v':
		return '\v'
	case 'f':
		return '\f'
	case 'r':
		return '\r'
	case '0':
		if d := p.peek(0); d >= '0' && d <= '9' {
			p.fail("a legacy octal escape")
		}
		return 0
	case 'x':
		return p.hex(2)
	case 'u':
		return p.unicodeEscape()
	case -1:
		p.fail("a backslash at the end")
		return 0
	}
	switch {
	case c >= '1' && c <= '9':
		p.fail("a backreference")
	case c == 'c':
		p.fail(`a \c escape`)
	case c == 'k':
		p.fail("a named backreference")
	case c == 'p' || c == 'P':
		p.fail("a Unicode property escape")
	case inClass && c == 'b':
		return '\b'
	case inClass && c == '-':
		return '-'
	case strings.ContainsRune(`^$\.*+?()[]{}|/`, c):
		return c
	default:
		p.fail(`an escape \%c that the dialect does not have`, c)
	}
	return 0
}

// hex reads exactly n hex digits.
func (p *parser) hex(n int) rune {
	v := rune(0)
	for range n {
		d, ok := hexDigit(p.peek(0))
		if !ok {
			p.fail("an escape without its %d hex digits", n)
			return 0
		}
		v = v<<4 | d
		p.i++
	}
	return v
}

func hexDigit(c rune) (rune, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// unicodeEscape reads the rest of \uHHHH or \u{H...}. Two escapes of a
// surrogate pair are one code point, as in ECMAScript's Unicode mode. A
// lone surrogate stands for no character of a valid UTF-8 value.
func (p *parser) unicodeEscape() rune {
	if p.peek(0) == '{' {
		p.i++
		v, digits := rune(0), 0
		for {
			d, ok := hexDigit(p.peek(0))
			if !ok {
				break
			}
			if v <= utf8.MaxRune {
				v = v<<4 | d
			}
			digits++
			p.i++
		}
		if digits == 0 || p.peek(0) != '}' || v > utf8.MaxRune {
			p.fail(`a \u{...} escape that is no code point`)
			return 0
		}
		p.i++
		return v
	}
	v := p.hex(4)
	if p.err == nil && v >= 0xD800 && v <= 0xDBFF && p.peek(0) == '\\' && p.peek(1) == 'u' {
		save := p.i
		p.i += 2
		lo := p.hex(4)
		if p.err == nil && lo >= 0xDC00 && lo <= 0xDFFF {
			return 0x10000 + (v-0xD800)<<10 + (lo - 0xDC00)
		}
		p.err, p.i = nil, save
	}
	return v
}

// class reads a character class [...] or [^...].
func (p *parser) class() set {
	p.i++ // [
	neg := false
	if p.peek(0) == '^' {
		neg = true
		p.i++
	}
	var rs []rng
	for p.err == nil && p.peek(0) != ']' {
		if p.peek(0) == -1 {
			p.fail("an unclosed class")
			return nil
		}
		a, aSet := p.classAtom()
		if p.peek(0) == '-' && p.peek(1) != ']' && p.peek(1) != -1 {
			p.i++
			b, bSet := p.classAtom()
			if aSet || bSet {
				p.fail("a range with a class escape at one end")
				return nil
			}
			if a[0].lo > b[0].lo {
				p.fail("a range out of order")
				return nil
			}
			rs = append(rs, rng{a[0].lo, b[0].lo})
			continue
		}
		rs = append(rs, a...)
	}
	p.i++ // ]
	s := norm(rs)
	if neg {
		s = s.negate()
	}
	return s
}

// classAtom is one member of a class: a code point, or the set of a
// class escape (isSet).
func (p *parser) classAtom() (s set, isSet bool) {
	c := p.peek(0)
	if c != '\\' {
		p.i++
		return one(c), false
	}
	p.i++
	switch e := p.peek(0); e {
	case 'd', 'D', 'w', 'W', 's', 'S':
		p.i++
		return classEscape(e), true
	case 'B':
		p.fail(`a \B in a class`)
		return one(0), false
	}
	return one(p.charEscape(true)), false
}

// --- The sets ---

type rng struct{ lo, hi rune }

// set is a set of code points: ranges sorted, disjoint and apart.
type set []rng

func one(c rune) set { return set{{c, c}} }

// norm sorts and merges rs.
func norm(rs []rng) set {
	if len(rs) == 0 {
		return nil
	}
	s := make(set, len(rs))
	copy(s, rs)
	// An insertion sort: a class has at most MaxPattern members.
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].lo < s[j-1].lo; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	out := s[:1]
	for _, r := range s[1:] {
		last := &out[len(out)-1]
		if r.lo <= last.hi+1 {
			last.hi = max(last.hi, r.hi)
			continue
		}
		out = append(out, r)
	}
	return out
}

func union(a, b set) set { return norm(append(append([]rng{}, a...), b...)) }

// negate is the code points that s does not hold.
func (s set) negate() set {
	var out set
	next := rune(0)
	for _, r := range s {
		if r.lo > next {
			out = append(out, rng{next, r.lo - 1})
		}
		next = r.hi + 1
	}
	if next <= utf8.MaxRune {
		out = append(out, rng{next, utf8.MaxRune})
	}
	return out
}

func overlap(a, b set) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i].hi < b[j].lo:
			i++
		case b[j].hi < a[i].lo:
			j++
		default:
			return true
		}
	}
	return false
}

// The sets of ECMAScript's class escapes, which A2UI keeps: \d and \w
// are ASCII, \s is WhiteSpace and LineTerminator [ECMAScript §12.2,
// §12.3; Unicode category Zs], and the dot is every code point but a
// LineTerminator [A2UI].
var (
	digitSet = set{{'0', '9'}}
	wordSet  = set{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}
	spaceSet = norm([]rng{{'\t', '\r'}, {' ', ' '}, {0xA0, 0xA0}, {0x1680, 0x1680}, {0x2000, 0x200A},
		{0x2028, 0x2029}, {0x202F, 0x202F}, {0x205F, 0x205F}, {0x3000, 0x3000}, {0xFEFF, 0xFEFF}})
	dotSet = norm([]rng{{'\n', '\n'}, {'\r', '\r'}, {0x2028, 0x2029}}).negate()
)

func classEscape(e rune) set {
	switch e {
	case 'd':
		return digitSet
	case 'D':
		return digitSet.negate()
	case 'w':
		return wordSet
	case 'W':
		return wordSet.negate()
	case 's':
		return spaceSet
	}
	return spaceSet.negate()
}

// --- The safety check [A2UI v1.0 a2ui_protocol.md, "regex safety
// check"]. The rules are A2UI's, with its terms: a group whose only
// content is one item counts as that item (unwrap), first is the set of
// characters that can start a match, and chars the set of all that a
// match can hold. ---

func unwrap(n *node) *node {
	for n.k == kGroup {
		n = n.subs[0]
	}
	return n
}

func nullable(n *node) bool {
	switch n.k {
	case kEmpty, kAnchor:
		return true
	case kSet:
		return false
	case kGroup:
		return nullable(n.subs[0])
	case kRepeat:
		return n.min == 0 || nullable(n.subs[0])
	case kCat:
		for _, s := range n.subs {
			if !nullable(s) {
				return false
			}
		}
		return true
	}
	for _, s := range n.subs { // kAlt
		if nullable(s) {
			return true
		}
	}
	return false
}

func first(n *node) set {
	switch n.k {
	case kEmpty, kAnchor:
		return nil
	case kSet:
		return n.set
	case kGroup:
		return first(n.subs[0])
	case kRepeat:
		if n.max == 0 {
			return nil
		}
		return first(n.subs[0])
	case kCat:
		var acc set
		for _, s := range n.subs {
			acc = union(acc, first(s))
			if !nullable(s) {
				break
			}
		}
		return acc
	}
	var acc set // kAlt
	for _, s := range n.subs {
		acc = union(acc, first(s))
	}
	return acc
}

func chars(n *node) set {
	switch n.k {
	case kEmpty, kAnchor:
		return nil
	case kSet:
		return n.set
	case kRepeat:
		if n.max == 0 {
			return nil
		}
	}
	var acc set
	for _, s := range n.subs {
		acc = union(acc, chars(s))
	}
	return acc
}

// any says whether f holds for n or any part of it.
func anyNode(n *node, f func(*node) bool) bool {
	if f(n) {
		return true
	}
	for _, s := range n.subs {
		if anyNode(s, f) {
			return true
		}
	}
	return false
}

func unbounded(n *node) bool { return n.k == kRepeat && n.max == -1 }

// nestedQuantifier is rule 2: a repeat whose upper bound is over 1 of
// a part that holds an unbounded repeat.
func nestedQuantifier(t *node) bool {
	return anyNode(t, func(n *node) bool {
		return n.k == kRepeat && (n.max == -1 || n.max > 1) && anyNode(n.subs[0], unbounded)
	})
}

// overlappingAlternation is rule 3: an unbounded repeat of an
// alternation two of whose branches can start with the same character.
func overlappingAlternation(t *node) bool {
	return anyNode(t, func(n *node) bool {
		if !unbounded(n) {
			return false
		}
		alt := unwrap(n.subs[0])
		if alt.k != kAlt {
			return false
		}
		firsts := make([]set, len(alt.subs))
		for i, b := range alt.subs {
			firsts[i] = first(unwrap(b))
			for j := range i {
				if overlap(firsts[i], firsts[j]) {
					return true
				}
			}
		}
		return false
	})
}

// adjacentOverlap is rule 4: two unbounded repeats with overlapping
// characters in one concatenation, with only items between them that
// can match the empty string.
func adjacentOverlap(t *node) bool {
	return anyNode(t, func(n *node) bool {
		if n.k != kCat {
			return false
		}
		for i, x := range n.subs {
			ux := unwrap(x)
			if !unbounded(ux) {
				continue
			}
			xs := chars(ux.subs[0])
			for _, y := range n.subs[i+1:] {
				if uy := unwrap(y); unbounded(uy) && overlap(xs, chars(uy.subs[0])) {
					return true
				}
				if !nullable(y) {
					break
				}
			}
		}
		return false
	})
}

// sizeOf is about the instructions of the program that n compiles to,
// held to MaxSize+1 so that it never overflows: RE2 writes a repeat out
// once for each count.
func sizeOf(n *node) int {
	sat := func(v int) int { return min(v, MaxSize+1) }
	switch n.k {
	case kEmpty:
		return 0
	case kSet, kAnchor:
		return 1
	case kRepeat:
		s := sizeOf(n.subs[0]) + 1
		times := n.max
		if times == -1 {
			times = n.min + 1
		}
		return sat(s * max(times, 1))
	}
	total := len(n.subs) // a group's captures, an alternation's splits
	for _, s := range n.subs {
		total = sat(total + sizeOf(s))
	}
	return total
}

// --- The Go form ---

func emit(b *strings.Builder, n *node) {
	switch n.k {
	case kSet:
		emitSet(b, n.set)
	case kAnchor:
		b.WriteString(n.anchor)
	case kGroup:
		if n.capture {
			b.WriteByte('(')
		} else {
			b.WriteString("(?:")
		}
		emit(b, n.subs[0])
		b.WriteByte(')')
	case kRepeat:
		b.WriteString("(?:")
		emit(b, n.subs[0])
		b.WriteByte(')')
		switch {
		case n.min == 0 && n.max == -1:
			b.WriteByte('*')
		case n.min == 1 && n.max == -1:
			b.WriteByte('+')
		case n.min == 0 && n.max == 1:
			b.WriteByte('?')
		case n.max == -1:
			fmt.Fprintf(b, "{%d,}", n.min)
		case n.min == n.max:
			fmt.Fprintf(b, "{%d}", n.min)
		default:
			fmt.Fprintf(b, "{%d,%d}", n.min, n.max)
		}
		if n.lazy {
			b.WriteByte('?')
		}
	case kCat:
		for _, s := range n.subs {
			emit(b, s)
		}
	case kAlt:
		for i, s := range n.subs {
			if i > 0 {
				b.WriteByte('|')
			}
			emit(b, s)
		}
	}
}

// emitSet writes s as a class of ranges, without the surrogates, which
// no valid UTF-8 value holds and Go's syntax does not take. An empty set
// is a class that matches nothing.
func emitSet(b *strings.Builder, s set) {
	var out set
	for _, r := range s {
		if r.lo <= 0xDFFF && r.hi >= 0xD800 {
			if r.lo < 0xD800 {
				out = append(out, rng{r.lo, 0xD7FF})
			}
			if r.hi > 0xDFFF {
				out = append(out, rng{0xE000, r.hi})
			}
			continue
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		b.WriteString(`[^\x00-\x{10FFFF}]`)
		return
	}
	b.WriteByte('[')
	for _, r := range out {
		writeRune(b, r.lo)
		if r.hi != r.lo {
			b.WriteByte('-')
			writeRune(b, r.hi)
		}
	}
	b.WriteByte(']')
}

func writeRune(b *strings.Builder, c rune) {
	b.WriteString(`\x{`)
	b.WriteString(strconv.FormatInt(int64(c), 16))
	b.WriteByte('}')
}
