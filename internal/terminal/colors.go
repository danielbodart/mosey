package terminal

import (
	"bytes"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
)

// Colorer is a Terminal that can give its own colours: its default
// foreground and background, its 16 palette colours and its cursor
// colour. The client puts them in the ClientLine, so the server's
// emulator answers a program's OSC 10, 11, 4 and 12 with what the user
// sees (G7, bootstrap.md §6.2.1).
//
// A GUI's terminal knows its colours and returns them as they are. TTY
// asks the terminal it runs in. A colour that is not known is
// DefaultColor.
type Colorer interface {
	Colors() screen.Colors
}

// The bounds of TTY's query (bootstrap.md §6.2.1).
const (
	// MaxColorReplies is the most bytes the query reads: the 19 answers
	// are at most 19 × 27 bytes and a DA1 answer at most 99, so the rest
	// is room for keys the user types meanwhile [derived].
	MaxColorReplies = 4096
	// ColorWait is the longest the query waits for the DA1 answer. Only a
	// terminal that does not answer DA1 waits this long [choice: a few
	// round trips over a slow ssh hop].
	ColorWait = time.Second
)

// StatusProber is a Terminal that can say if it takes program status,
// OSC 7501 (docs/spec/screen.md §4.11): then the client writes the
// session's records to it. If not, it writes none.
type StatusProber interface {
	ProgramStatus() bool
}

// KittyProber is a Terminal that can say if it supports the kitty
// keyboard protocol (docs/plans/gui-and-platforms.md G17 (2)): then the
// client sets the program's flags in it, and forwards the codes it sends.
// If not, the client translates its xterm bytes (G17 (3)).
type KittyProber interface {
	KittyKeys() bool
}

// Colors asks the terminal for its colours (bootstrap.md §6.2.1): in raw
// mode, the OSC 10, 11 and 4 queries, the kitty keyboard query, the
// program-status probe and a DA1 query after them, then it reads until
// the DA1 answer, MaxColorReplies bytes or ColorWait. Keys the user
// typed meanwhile are kept, and Read gives them first. The mode is put
// back as it was. A colour with no answer is DefaultColor. The terminal
// is asked once; later calls, KittyKeys and ProgramStatus give the same
// answers.
func (t *TTY) Colors() screen.Colors {
	t.probe()
	return t.colors
}

// KittyKeys says whether the terminal answered the kitty keyboard query
// that Colors sends (G17). It asks the terminal if Colors has not.
func (t *TTY) KittyKeys() bool {
	t.probe()
	return t.found.kitty
}

// ProgramStatus says whether the terminal answered the program-status
// probe that Colors sends (docs/spec/screen.md §4.11). It asks the
// terminal if Colors has not.
func (t *TTY) ProgramStatus() bool {
	t.probe()
	return t.found.status
}

// probe sends the query once, and keeps the answers.
func (t *TTY) probe() {
	t.probed.Do(func() { t.colors, t.found = t.ask() })
}

func (t *TTY) ask() (screen.Colors, features) {
	wasRaw := t.isRaw()
	if !wasRaw {
		if err := t.Raw(); err != nil {
			return screen.Colors{}, features{}
		}
		defer t.Restore()
	}
	if _, err := t.out.Write(colorQuery); err != nil {
		return screen.Colors{}, features{}
	}
	buf := make([]byte, 0, MaxColorReplies)
	deadline := time.Now().Add(ColorWait)
	for len(buf) < cap(buf) {
		if c, f, typed, done := parseColorReplies(buf, false); done {
			t.giveBack(typed)
			return c, f
		}
		wait := time.Until(deadline)
		if wait <= 0 || !t.readable(wait) {
			break
		}
		n, err := t.readSome(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err != nil {
			break
		}
	}
	c, f, typed, _ := parseColorReplies(buf, true)
	t.giveBack(typed)
	return c, f
}

var (
	_ Colorer      = (*TTY)(nil)
	_ KittyProber  = (*TTY)(nil)
	_ StatusProber = (*TTY)(nil)
)

// colorQuery asks for the foreground (OSC 10), the background (OSC 11),
// the cursor (OSC 12) and palette 0..15 (OSC 4), one sequence each, then for the kitty
// keyboard flags (CSI ? u), then the program-status probe (OSC 7501 ; ?),
// then for DA1: the terminal answers in order and always answers DA1, so
// its answer marks the end, and a terminal that knows no OSC colour query,
// kitty keys or program status costs no wait. A terminal without kitty
// keys or program status does not answer that query, so the order decides
// each question with no timeout (kitty's keyboard-protocol document,
// "Detection of support for this protocol"; G17; the Program Status
// Protocol 0.4, "Feature detection").
var colorQuery = func() []byte {
	b := []byte("\x1b]10;?\x1b\\\x1b]11;?\x1b\\\x1b]12;?\x1b\\")
	for i := range 16 {
		b = append(b, "\x1b]4;"...)
		b = appendDec(b, i)
		b = append(b, ";?\x1b\\"...)
	}
	return append(b, "\x1b[?u\x1b]7501;?\x1b\\\x1b[c"...)
}()

// StartQuery is a copy of colorQuery: proto's reply allowance test replays
// it, so that a nested client is known to get every answer (server.md §12).
func StartQuery() []byte { return append([]byte(nil), colorQuery...) }

func appendDec(b []byte, n int) []byte {
	if n >= 10 {
		b = append(b, byte('0'+n/10))
	}
	return append(b, byte('0'+n%10))
}

const (
	esc = 0x1b
	bel = 0x07
	// maxOSC is the longest OSC answer the parser waits for the end of:
	// a colour answer is at most 27 bytes, and a program-status answer
	// with both of revision 0.4's lists under 100, so a longer run is not
	// one (bootstrap.md §6.2.1) [derived].
	maxOSC = 256
)

// features is what the terminal said it supports, from the same query as
// its colours.
type features struct {
	// kitty: it answered the kitty keyboard query (G17).
	kitty bool
	// status: it answered the program-status probe (OSC 7501).
	status bool
}

// parseColorReplies reads what the terminal sent after colorQuery: the
// colours it answered, what else it supports, the bytes
// that are not answers (keys the user typed, in order), and whether the
// DA1 answer has come. Bytes after the DA1 answer are typed bytes too.
//
// While more may come (final false), a sequence cut off at the end of b
// makes it say it is not done, so the caller reads on. Once final, such a
// tail is typed bytes.
func parseColorReplies(b []byte, final bool) (c screen.Colors, f features, typed []byte, done bool) {
	var set [19]bool
	for i := 0; i < len(b); {
		if b[i] != esc {
			typed = append(typed, b[i])
			i++
			continue
		}
		if i+1 >= len(b) {
			if !final {
				return c, f, typed, false
			}
			typed = append(typed, b[i])
			i++
			continue
		}
		switch b[i+1] {
		case ']':
			body, n, ok := oscAt(b[i:])
			if !ok && n == 0 && !final {
				return c, f, typed, false
			}
			if !ok {
				// Not an answer: the ESC is a key, and so is the rest.
				typed = append(typed, b[i])
				i++
				continue
			}
			if statusAnswer(body) {
				f.status = true
			} else {
				takeColor(body, &c, &set)
			}
			i += n
		case '[':
			n, answer, complete := csiAt(b[i:])
			if !complete && !final {
				return c, f, typed, false
			}
			if !complete {
				typed = append(typed, b[i])
				i++
				continue
			}
			switch answer {
			case da1Answer:
				return c, f, append(typed, b[i+n:]...), true
			case kittyAnswer:
				f.kitty = true
				i += n
				continue
			}
			// A key such as an arrow, typed meanwhile.
			typed = append(typed, b[i:i+n]...)
			i += n
		default:
			typed = append(typed, b[i])
			i++
		}
	}
	return c, f, typed, false
}

// statusAnswer says whether an OSC body is the answer to the
// program-status probe: "7501;", then "?", alone or followed by ":" and
// the lists revision 0.4 may add, which are not read: a terminal ignores a
// report with a state it does not know, as one without support does.
// Space and tab around the "?" are allowed, as around any value [Program
// Status Protocol 0.4, Syntax, Feature detection].
func statusAnswer(body []byte) bool {
	rest, ok := bytes.CutPrefix(body, []byte("7501;"))
	if !ok {
		return false
	}
	first, _, _ := bytes.Cut(rest, []byte(":"))
	return string(bytes.Trim(first, " \t")) == "?"
}

// oscAt reads an OSC string at the start of b (ESC ] … ST, ST being ESC \
// or BEL) of at most maxOSC bytes, and returns its body and its length.
// Cut off within the bound, it returns n 0 and not ok; malformed or over
// the bound, n 1 and not ok.
func oscAt(b []byte) (body []byte, n int, ok bool) {
	for j := 2; j < len(b) && j < maxOSC; j++ {
		switch c := b[j]; {
		case c == bel:
			return b[2:j], j + 1, true
		case c == esc:
			if j+1 >= len(b) {
				return nil, 0, false
			}
			if b[j+1] == '\\' {
				return b[2:j], j + 2, true
			}
			return nil, 1, false
		case c < 0x20 || c > 0x7e:
			return nil, 1, false
		}
	}
	if len(b) < maxOSC {
		return nil, 0, false
	}
	return nil, 1, false
}

// The answers csiAt knows.
const (
	noAnswer = iota
	// da1Answer is CSI ? … c.
	da1Answer
	// kittyAnswer is CSI ? flags u: the terminal's kitty keyboard flags.
	// No key sends a CSI with ?, so a key typed meanwhile is never one.
	kittyAnswer
)

// csiAt reads a CSI at the start of b: ESC [, parameters 0x30–0x3F,
// intermediates 0x20–0x2F, one final byte 0x40–0x7E. It says how long it
// is, which answer it is, and whether it is complete; a CSI with a byte
// outside those ranges is complete at that byte's place, as two bytes
// typed.
func csiAt(b []byte) (n int, answer int, complete bool) {
	j := 2
	for j < len(b) && b[j] >= 0x30 && b[j] <= 0x3f {
		j++
	}
	params := b[2:j]
	for j < len(b) && b[j] >= 0x20 && b[j] <= 0x2f {
		j++
	}
	if j >= len(b) {
		return 0, noAnswer, false
	}
	if b[j] < 0x40 || b[j] > 0x7e {
		return 2, noAnswer, true
	}
	switch {
	case j != 2+len(params) || len(params) == 0 || params[0] != '?':
	case b[j] == 'c' && len(params) > 1:
		return j + 1, da1Answer, true
	case b[j] == 'u' && digits(params[1:]):
		return j + 1, kittyAnswer, true
	}
	return j + 1, noAnswer, true
}

// digits is true for one or more decimal digits.
func digits(b []byte) bool {
	for _, c := range b {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(b) > 0
}

// takeColor sets the colour an OSC 10, 11, 12 or 4 answer names, unless
// an earlier answer set it. Anything else is dropped.
func takeColor(body []byte, c *screen.Colors, set *[19]bool) {
	var slot int
	var spec []byte
	switch {
	case bytes.HasPrefix(body, []byte("10;")):
		slot, spec = 0, body[3:]
	case bytes.HasPrefix(body, []byte("11;")):
		slot, spec = 1, body[3:]
	case bytes.HasPrefix(body, []byte("12;")):
		slot, spec = 18, body[3:]
	case bytes.HasPrefix(body, []byte("4;")):
		idx, rest, ok := bytes.Cut(body[2:], []byte(";"))
		i, okIdx := smallIndex(idx)
		if !ok || !okIdx {
			return
		}
		slot, spec = 2+i, rest
	default:
		return
	}
	col, ok := parseRGB(spec)
	if !ok || set[slot] {
		return
	}
	set[slot] = true
	switch slot {
	case 0:
		c.Foreground = col
	case 1:
		c.Background = col
	case 18:
		c.Cursor = col
	default:
		c.Palette[slot-2] = col
	}
}

// smallIndex reads a palette index 0..15 in decimal, no leading zero.
func smallIndex(b []byte) (int, bool) {
	switch {
	case len(b) == 1 && b[0] >= '0' && b[0] <= '9':
		return int(b[0] - '0'), true
	case len(b) == 2 && b[0] == '1' && b[1] >= '0' && b[1] <= '5':
		return 10 + int(b[1]-'0'), true
	}
	return 0, false
}

// parseRGB reads rgb:R/G/B, each 1 to 4 hex digits, scaled to 8 bits as
// XParseColor does: v × 255 / (16^n − 1), rounded.
func parseRGB(spec []byte) (screen.Color, bool) {
	rest, ok := bytes.CutPrefix(spec, []byte("rgb:"))
	if !ok {
		return screen.DefaultColor, false
	}
	parts := bytes.Split(rest, []byte("/"))
	if len(parts) != 3 {
		return screen.DefaultColor, false
	}
	var v [3]uint8
	for i, p := range parts {
		if len(p) < 1 || len(p) > 4 {
			return screen.DefaultColor, false
		}
		var n uint32
		for _, d := range p {
			switch {
			case d >= '0' && d <= '9':
				n = n<<4 | uint32(d-'0')
			case d >= 'a' && d <= 'f':
				n = n<<4 | uint32(d-'a'+10)
			case d >= 'A' && d <= 'F':
				n = n<<4 | uint32(d-'A'+10)
			default:
				return screen.DefaultColor, false
			}
		}
		top := uint32(1)<<(4*len(p)) - 1
		v[i] = uint8((n*255*2 + top) / (2 * top))
	}
	return screen.RGB(v[0], v[1], v[2]), true
}
