package markdown

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxInput is the longest text that Parse reads for its marks
	// [derived: tlv.MaxLongText, the longest string that a surface can
	// hold (ui.md §7), so every Text of a valid surface fits]. A longer
	// text is one plain run.
	MaxInput = 8192
	// MaxRuns is the most runs that Parse gives [choice: each run is a
	// label that moseygui draws in each frame, and a few dozen marks are
	// far more than a dialog needs]. A text with more is one plain run.
	MaxRuns = 256
)

// Style is the marks of a run: any of Bold, Italic and Code.
type Style uint8

const (
	// Bold is strong emphasis: "**a**" or "__a__".
	Bold Style = 1 << iota
	// Italic is emphasis: "*a*" or "_a_".
	Italic
	// Code is inline code: "`a`". No mark inside it counts.
	Code
)

// Run is a piece of text in one style.
type Run struct {
	Text  string
	Style Style
}

// Parse is s as runs: never empty, each with a style of its own from the
// run before it. A text with no marks, or over MaxInput, or with more
// than MaxRuns runs, is one plain run of s as it is. The empty text has
// no runs.
//
// The rules:
//
//  1. A backslash before an ASCII punctuation character gives that
//     character as text. Any other backslash is text.
//  2. A run of n backticks opens inline code, and the next run of
//     exactly n backticks closes it. The text between is the code, as
//     it is: no mark counts inside. When it starts and ends with a
//     space, and is not only spaces, one space goes at each end, so
//     "“ `a` “" shows "`a`". A run with no closer is text.
//  3. Link and image syntax, "[label](destination)", is text exactly
//     as written, the backslashes too: no mark counts inside it (B12).
//     The label holds no bracket. So does "<...>" with no space, tab,
//     line end or "<" inside: an autolink or an HTML tag, as written.
//  4. "*" and "_" make emphasis by CommonMark's delimiter-run rules
//     [CommonMark 0.31.2 §6.2]: one pair is italic, two pairs are bold,
//     and "_" does not make emphasis inside a word. A mark with no
//     partner is text.
//
// The order of the rules is the order in which a character is tried,
// from the left: so a code span wins over emphasis that starts inside
// it.
func Parse(s string) []Run {
	if s == "" {
		return nil
	}
	plain := []Run{{Text: s}}
	if len(s) > MaxInput || !strings.ContainsAny(s, "\\`[<*_") {
		return plain
	}
	p := parser{s: s, noCloser: map[int]bool{}}
	p.scan()
	p.emphasis()
	runs, ok := p.runs()
	if !ok {
		return plain
	}
	return runs
}

// Plain is the text of runs: what a reader sees, with no marks.
func Plain(runs []Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// Escape is s with a backslash before each character that Parse reads
// as a mark or as the start of literal syntax, so that Parse(Escape(s))
// is one plain run of s (when it is within the bounds). mosey's own
// surfaces show a fact, such as a host name, with it, so that the fact
// shows exactly (ui.md §7).
func Escape(s string) string {
	if !strings.ContainsAny(s, "\\`[<*_") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\', '`', '[', '<', '*', '_':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// item is one piece of the text after the scan: text, code, or a run of
// "*" or "_" that may make emphasis.
type item struct {
	text string
	code bool
	// The run of a delimiter: its character, how many of it are left
	// unused, how many it had, and whether it can open and close.
	delim              byte
	left, orig         int
	canOpen, canClose  bool
	opens, closes      [2]int // by emphasis: 0 is italic, 1 is bold
	prevDelim, nxDelim int    // the delimiter list, by item index; -1 is none
	inList             bool
}

type parser struct {
	s     string
	items []item
	// text is the text since the last item, not yet an item.
	text strings.Builder
	// noCloser holds each length of backtick run that has no closer from
	// the place where it was looked for: a later search for it fails
	// too, so it is not made again. noParen says the same of ")".
	noCloser map[int]bool
	noParen  bool
	// first and last are the ends of the delimiter list.
	first, last int
}

func (p *parser) flush() {
	if p.text.Len() > 0 {
		p.items = append(p.items, item{text: p.text.String(), prevDelim: -1, nxDelim: -1})
		p.text.Reset()
	}
}

// scan cuts s into items by rules 1 to 3, and marks each run of "*" and
// "_" for rule 4.
func (p *parser) scan() {
	s := p.s
	p.first, p.last = -1, -1
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]):
			p.text.WriteByte(s[i+1])
			i += 2
		case c == '`':
			i = p.code(i)
		case c == '[':
			if end := p.link(i); end > i {
				p.text.WriteString(s[i:end])
				i = end
			} else {
				p.text.WriteByte(c)
				i++
			}
		case c == '<':
			if end := angle(s, i); end > i {
				p.text.WriteString(s[i:end])
				i = end
			} else {
				p.text.WriteByte(c)
				i++
			}
		case c == '*' || c == '_':
			i = p.delimRun(i)
		default:
			p.text.WriteByte(c)
			i++
		}
	}
	p.flush()
}

// code reads the backtick run at i (rule 2), and returns where the scan
// goes on.
func (p *parser) code(i int) int {
	s := p.s
	n := run(s, i, '`')
	open := i + n
	if !p.noCloser[n] {
		for j := open; j < len(s); {
			if s[j] != '`' {
				j++
				continue
			}
			m := run(s, j, '`')
			if m == n {
				body := s[open:j]
				if len(body) >= 2 && body[0] == ' ' && body[len(body)-1] == ' ' && strings.Trim(body, " ") != "" {
					body = body[1 : len(body)-1]
				}
				p.flush()
				p.items = append(p.items, item{text: body, code: true, prevDelim: -1, nxDelim: -1})
				return j + n
			}
			j += m
		}
		p.noCloser[n] = true
	}
	p.text.WriteString(s[i:open])
	return open
}

// link is the end of the link or image syntax that starts with the "["
// at i (rule 3), or i when there is none there.
func (p *parser) link(i int) int {
	s := p.s
	j := i + 1
	for j < len(s) && s[j] != ']' && s[j] != '[' {
		j++
	}
	if j+1 >= len(s) || s[j] != ']' || s[j+1] != '(' || p.noParen {
		return i
	}
	k := strings.IndexByte(s[j+2:], ')')
	if k < 0 {
		p.noParen = true
		return i
	}
	return j + 2 + k + 1
}

// angle is the end of the "<...>" that starts at i (rule 3), or i when
// there is none there.
func angle(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '>':
			if j == i+1 {
				return i
			}
			return j + 1
		case ' ', '\t', '\n', '\r', '\f', '<':
			return i
		}
	}
	return i
}

// delimRun reads the run of "*" or "_" at i (rule 4), and returns where
// the scan goes on. Whether it can open and close comes from the
// characters of s round it, as CommonMark says: the start and the end of
// the text count as white space.
func (p *parser) delimRun(i int) int {
	s := p.s
	c := s[i]
	n := run(s, i, c)
	before, after := ' ', ' '
	if i > 0 {
		before, _ = utf8.DecodeLastRuneInString(s[:i])
	}
	if i+n < len(s) {
		after, _ = utf8.DecodeRuneInString(s[i+n:])
	}
	left := !isSpace(after) && (!isPunct(after) || isSpace(before) || isPunct(before))
	right := !isSpace(before) && (!isPunct(before) || isSpace(after) || isPunct(after))
	open, close := left, right
	if c == '_' {
		open = left && (!right || isPunct(before))
		close = right && (!left || isPunct(after))
	}
	p.flush()
	it := item{delim: c, left: n, orig: n, canOpen: open, canClose: close, prevDelim: p.last, nxDelim: -1, inList: true}
	at := len(p.items)
	p.items = append(p.items, it)
	if p.last >= 0 {
		p.items[p.last].nxDelim = at
	} else {
		p.first = at
	}
	p.last = at
	return i + n
}

// remove takes the item at d out of the delimiter list. Its unused
// characters stay as text.
func (p *parser) remove(d int) {
	it := &p.items[d]
	if it.prevDelim >= 0 {
		p.items[it.prevDelim].nxDelim = it.nxDelim
	} else {
		p.first = it.nxDelim
	}
	if it.nxDelim >= 0 {
		p.items[it.nxDelim].prevDelim = it.prevDelim
	} else {
		p.last = it.prevDelim
	}
	it.inList = false
}

// emphasis pairs the delimiter runs, as CommonMark's "process emphasis"
// does: each closer, from the left, takes the nearest opener of the same
// character before it that may pair with it. bottom keeps, for each kind
// of closer, the place below which no opener can pair with it, so a
// search is never made twice over the same openers and the work stays
// close to linear.
func (p *parser) emphasis() {
	var bottom [2][2][3]int // by "*" or "_", whether the closer can open, its length mod 3
	for a := range bottom {
		for b := range bottom[a] {
			for c := range bottom[a][b] {
				bottom[a][b][c] = -1
			}
		}
	}
	for cl := p.first; cl >= 0; {
		c := &p.items[cl]
		if !c.canClose {
			cl = c.nxDelim
			continue
		}
		kind := &bottom[b2i(c.delim == '_')][b2i(c.canOpen)][c.orig%3]
		op := c.prevDelim
		for ; op > *kind; op = p.items[op].prevDelim {
			o := &p.items[op]
			if o.delim != c.delim || !o.canOpen {
				continue
			}
			// The rule of 3 [CommonMark §6.2, rules 9 and 10].
			if (o.canClose || c.canOpen) && (o.orig+c.orig)%3 == 0 && (o.orig%3 != 0 || c.orig%3 != 0) {
				continue
			}
			break
		}
		if op < 0 || op <= *kind {
			*kind = c.prevDelim
			next := c.nxDelim
			if !c.canOpen {
				p.remove(cl)
			}
			cl = next
			continue
		}
		o := &p.items[op]
		use := 1
		if o.left >= 2 && c.left >= 2 {
			use = 2
		}
		o.left -= use
		c.left -= use
		o.opens[use-1]++
		c.closes[use-1]++
		for d := o.nxDelim; d != cl; {
			next := p.items[d].nxDelim
			p.remove(d)
			d = next
		}
		if o.left == 0 {
			p.remove(op)
		}
		if c.left == 0 {
			next := c.nxDelim
			p.remove(cl)
			cl = next
		}
	}
}

// runs is the items as runs, each in the style of the emphasis open
// round it, with runs of one style joined. ok is false past MaxRuns.
func (p *parser) runs() (out []Run, ok bool) {
	var depth [2]int
	style := func() Style {
		var st Style
		if depth[0] > 0 {
			st |= Italic
		}
		if depth[1] > 0 {
			st |= Bold
		}
		return st
	}
	add := func(text string, st Style) bool {
		if text == "" {
			return true
		}
		if n := len(out); n > 0 && out[n-1].Style == st {
			out[n-1].Text += text
			return true
		}
		if len(out) == MaxRuns {
			return false
		}
		out = append(out, Run{Text: text, Style: st})
		return true
	}
	for _, it := range p.items {
		switch {
		case it.delim == 0 && it.code:
			if !add(it.text, style()|Code) {
				return nil, false
			}
		case it.delim == 0:
			if !add(it.text, style()) {
				return nil, false
			}
		default:
			depth[0] -= it.closes[0]
			depth[1] -= it.closes[1]
			if !add(strings.Repeat(string(it.delim), it.left), style()) {
				return nil, false
			}
			depth[0] += it.opens[0]
			depth[1] += it.opens[1]
		}
	}
	return out, true
}

// run is the length of the run of c in s at i.
func run(s string, i int, c byte) int {
	n := 0
	for i+n < len(s) && s[i+n] == c {
		n++
	}
	return n
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isASCIIPunct is CommonMark's ASCII punctuation: the printable ASCII
// characters that are neither letters, digits nor space.
func isASCIIPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// isSpace is CommonMark's Unicode white space: Zs, tab, line feed, form
// feed and carriage return.
func isSpace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\f' || r == '\r' || unicode.Is(unicode.Zs, r)
}

// isPunct is CommonMark's Unicode punctuation: the P and S categories.
func isPunct(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }
