package server

import (
	"errors"
	"regexp"
	"strconv"

	"github.com/danielbodart/mosey/internal/emu"
)

// The reply grammar (server.md §4). Some programs ask the terminal
// questions and read the answers from their input; emu answers, so emu's
// answers must be typed into the pty, which is exactly the capability an
// attacker who owns emu wants (S4 §3.6). So proto decides what reaches the
// pty: whole answers of the shapes below, none with a byte a line editor
// acts on as a control, so a reply can never submit a command line.
const (
	// MaxReplyToken is the longest single answer; the longest legitimate
	// one, an XTGETTCAP, is under 100 bytes [derived].
	MaxReplyToken = 256
	// ReplyQueue bounds the replies waiting for the pty, so a program that
	// never reads its input stalls only its own input [S2, reply flood].
	ReplyQueue = 64 << 10
)

const esc = 0x1b

// ErrReplies is SplitReplies' refusal: bytes no honest emulator produces.
var ErrReplies = errors.New("server: replies do not split into whole answers")

// SplitReplies splits emu's Replies into tokens (server.md §4.1): CSI
// (ESC [, parameters 0x30-0x3F, intermediates 0x20-0x2F, a final
// 0x40-0x7E), OSC (ESC ], 0x20-0x7E, then ESC \ or BEL) and DCS (ESC P,
// 0x20-0x7E, then ESC \), each at most MaxReplyToken bytes. If the bytes do
// not split exactly so, the whole message is refused: tuios never produces
// that, so emu is broken or hostile.
func SplitReplies(b []byte) ([][]byte, error) {
	if len(b) == 0 {
		return nil, ErrReplies
	}
	var tokens [][]byte
	for len(b) > 0 {
		n := tokenLength(b)
		if n == 0 || n > MaxReplyToken {
			return nil, ErrReplies
		}
		tokens = append(tokens, b[:n:n])
		b = b[n:]
	}
	return tokens, nil
}

// tokenLength is the length of the token b starts with, or 0 if it does
// not start with a whole one.
func tokenLength(b []byte) int {
	if len(b) < 3 || b[0] != esc {
		return 0
	}
	switch b[1] {
	case '[':
		i := 2
		for i < len(b) && b[i] >= 0x30 && b[i] <= 0x3f {
			i++
		}
		for i < len(b) && b[i] >= 0x20 && b[i] <= 0x2f {
			i++
		}
		if i < len(b) && b[i] >= 0x40 && b[i] <= 0x7e {
			return i + 1
		}
	case ']', 'P':
		for i := 2; i < len(b); i++ {
			switch c := b[i]; {
			case c == 0x07 && b[1] == ']':
				return i + 1
			case c == esc:
				if i+1 < len(b) && b[i+1] == '\\' {
					return i + 2
				}
				return 0
			case c < 0x20 || c > 0x7e:
				return 0
			}
		}
	}
	return 0
}

// The shapes of server.md §4.2, matched against a token's body: what lies
// between its introducer and its terminator (for CSI, the parameters,
// intermediates and final byte). P is a decimal number of 1-5 digits with
// no leading zero, or 0; H is 2-4 hex digits.
const (
	num = `(?:0|[1-9][0-9]{0,4})`
	hex = `[0-9a-fA-F]{2,4}`
)

// csiShapes are the CSI answers, each with the kind of question it
// answers.
var csiShapes = []struct {
	kind  replyKind
	shape *regexp.Regexp
}{
	{kindCPR, shape(num + `;` + num + `R`)},
	{kindDECXCPR, shape(`\?` + num + `;` + num + `(?:;` + num + `)?R`)},
	{kindDSR, shape(`0n`)},
	{kindDSRPrivate, shape(`\?0n`)},
	{kindColourScheme, shape(`\?997;[12]n`)},
	{kindDA1, shape(`\?` + num + `(?:;` + num + `){0,15}c`)},
	{kindDA2, shape(`>` + num + `;` + num + `;` + num + `c`)},
	{kindDECRQM, shape(num + `;[0-4]\$y`)},
	{kindDECRQMPrivate, shape(`\?` + num + `;[0-4]\$y`)},
	{kindWinops14, shape(`4;` + num + `;` + num + `t`)},
	{kindWinops16, shape(`6;` + num + `;` + num + `t`)},
	{kindWinops18, shape(`8;` + num + `;` + num + `t`)},
	{kindXTSMGRAPHICS, shape(`\?[12];[0-3];` + num + `S`)},
	{kindModifyOtherKeys, shape(`>4;[0-2]m`)},
	{kindKitty, shape(`\?` + num + `u`)},
}

func shape(s string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + s + `)$`) }

var (
	oscColour  = regexp.MustCompile(`^(1[012]|4;(` + num + `));rgb:` + hex + `/` + hex + `/` + hex + `$`)
	oscStatus  = regexp.MustCompile(`^7501;\?$`)
	dcsSetting = regexp.MustCompile(`^(?:0\$r|1\$r[0-9;:]{1,64}(?:m|r|s| q))$`)
	dcsTermcap = regexp.MustCompile(`^(?:0\+r|1\+r((?:[0-9a-fA-F]{2}){1,64})(?:=((?:[0-9a-fA-F]{2}){1,64}))?)$`)
	dcsDA3     = regexp.MustCompile(`^![|][0-9a-fA-F]{8}$`)
	dcsVersion = regexp.MustCompile(`^>[|]` + regexp.QuoteMeta(emu.XTVersion) + `$`)
)

// ValidReply says whether b is exactly one token on server.md §4.2's list:
// something a terminal could truthfully have answered the program. OSC 52,
// APC, other DCS, and anything with a byte outside 0x20-0x7E between the
// introducer and the terminator never are.
func ValidReply(b []byte) bool { return kindOf(b) != kindNone }

// kindOf is the kind of question b answers, or kindNone if b is not one
// token on the list.
func kindOf(b []byte) replyKind {
	if n := tokenLength(b); n == 0 || n != len(b) || n > MaxReplyToken {
		return kindNone
	}
	switch b[1] {
	case '[':
		for _, s := range csiShapes {
			if s.shape.Match(b[2:]) {
				return s.kind
			}
		}
	case ']':
		body := b[2 : len(b)-1]
		if b[len(b)-1] == '\\' {
			body = b[2 : len(b)-2]
		}
		if oscStatus.Match(body) {
			return kindStatus
		}
		m := oscColour.FindSubmatch(body)
		switch {
		case m == nil:
		case m[2] == nil:
			return kindOSC10 + replyKind(m[1][1]-'0')
		default:
			if i, err := strconv.Atoi(string(m[2])); err == nil && i <= 255 {
				return kindOSC4
			}
		}
	case 'P':
		if b[len(b)-1] != '\\' {
			return kindNone
		}
		body := b[2 : len(b)-2]
		switch {
		case dcsSetting.Match(body):
			return kindDECRQSS
		case dcsTermcap.Match(body):
			return kindXTGETTCAP
		case dcsDA3.Match(body):
			return kindDA3
		case dcsVersion.Match(body):
			return kindXTVERSION
		}
	}
	return kindNone
}

// allowance is what proto lets emu answer (server.md §4.1): the questions
// proto itself sent emu, by kind, since emu is not trusted to say what
// was asked. Each answer uses up one question of its own kind.
//
// A question can be answered in the request whose Output completes it and
// in the next one [D: Claude, 2026-12-28]. tuios answers in the first; the
// second keeps the bound the allowance had before, and covers a question
// that proto's scanner ends one byte before tuios does, at a cut between
// two Outputs. Older questions are forgotten, so a compromised emu cannot
// save answers up, and a question never answered holds no state.
type allowance struct {
	scan scanner
	// previous is what is left of the last Output's questions, current
	// this one's.
	previous, current questions
}

// output counts the questions in p, the Output of a new request.
func (a *allowance) output(p []byte) {
	a.previous, a.current = a.current, questions{}
	a.scan.scan(p, &a.current)
}

// answer uses up a question of kind k, the older first, and says whether
// there was one.
func (a *allowance) answer(k replyKind) bool {
	switch {
	case a.previous[k] > 0:
		a.previous[k]--
	case a.current[k] > 0:
		a.current[k]--
	default:
		return false
	}
	return true
}
