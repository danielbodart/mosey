package server

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/terminal"
)

// count is the questions the scanner finds in the outputs, one after the
// other, all kept.
func count(outputs ...[]byte) questions {
	var s scanner
	var q questions
	for _, o := range outputs {
		s.scan(o, &q)
	}
	return q
}

func total(q questions) int {
	n := 0
	for _, c := range q {
		n += int(c)
	}
	return n
}

// One of each question the list answers, and the kind it is counted as.
var questionKinds = []struct {
	q    string
	kind replyKind
}{
	{"\x1b[6n", kindCPR},
	{"\x1b[?6n", kindDECXCPR},
	{"\x1b[5n", kindDSR},
	{"\x1b[?5n", kindDSRPrivate},
	{"\x1b[?996n", kindColourScheme},
	{"\x1b[c", kindDA1},
	{"\x1b[0c", kindDA1},
	{"\x1b[>c", kindDA2},
	{"\x1b[>0c", kindDA2},
	{"\x1b[=c", kindDA3},
	{"\x1b[4$p", kindDECRQM},
	{"\x1b[?1049$p", kindDECRQMPrivate},
	{"\x1b[14t", kindWinops14},
	{"\x1b[16t", kindWinops16},
	{"\x1b[18t", kindWinops18},
	{"\x1b[?1;1;0S", kindXTSMGRAPHICS},
	{"\x1b[?2;1;0S", kindXTSMGRAPHICS},
	{"\x1b[?4m", kindModifyOtherKeys},
	{"\x1b[?u", kindKitty},
	{"\x1b[>q", kindXTVERSION},
	{"\x1b]10;?\x1b\\", kindOSC10},
	{"\x1b]11;?\x07", kindOSC11},
	{"\x1b]12;?\x07", kindOSC12},
	{"\x1b]4;255;?\x07", kindOSC4},
	{"\x1b]7501;?\x1b\\", kindStatus},
	{"\x1bP$qm\x1b\\", kindDECRQSS},
	{"\x1bP+q544e\x1b\\", kindXTGETTCAP},
}

func TestEachQuestionIsCountedAsTheKindOfItsAnswer(t *testing.T) {
	for _, c := range questionKinds {
		var want questions
		want[c.kind] = 1
		if got := count([]byte(c.q)); got != want {
			t.Errorf("%q counts %v, want one of kind %d", c.q, got, c.kind)
		}
	}
}

// The scanner and the list agree: what tuios answers to each question is
// an answer of the kind the question is counted as.
func TestTuiosAnswersEachQuestionWithItsKind(t *testing.T) {
	needs(t, "emu", func() { emu.New(80, 24, emu.Options{}) })
	for _, c := range questionKinds {
		e, err := emu.New(80, 24, emu.Options{})
		if err != nil {
			t.Fatal(err)
		}
		e.Write([]byte(c.q))
		r := e.TakeReplies()
		e.Close()
		if len(r) == 0 {
			t.Logf("%q: tuios gives no answer", c.q)
			continue
		}
		if k := kindOf(r); k != c.kind {
			t.Errorf("%q: tuios answers %q, of kind %d, want %d", c.q, r, k, c.kind)
		}
	}
}

// Several questions in one sequence count one each, as xterm answers one
// each (xterm ctlseqs, OSC 4, OSC 10, XTGETTCAP).
func TestASequenceThatAsksSeveralQuestionsCountsEach(t *testing.T) {
	for _, c := range []struct {
		q    string
		kind replyKind
		n    int
	}{
		{"\x1b]4;1;?;2;?;3;?\x07", kindOSC4, 3},
		{"\x1b]4;1;?;2;#fff;3;?\x07", kindOSC4, 2},
		{"\x1b]4;256;?\x07", kindOSC4, 0},
		{"\x1bP+q544e;436f;7a7a\x1b\\", kindXTGETTCAP, 3},
		{"\x1b]10;?;?;?\x07", kindOSC10, 1},
		{"\x1b]10;?;?;?\x07", kindOSC11, 1},
		{"\x1b]10;?;?;?\x07", kindOSC12, 1},
		{"\x1b]10;red;?\x07", kindOSC11, 1},
		{"\x1b]12;?;?\x07", kindOSC12, 1},
	} {
		if got := count([]byte(c.q))[c.kind]; int(got) != c.n {
			t.Errorf("%q counts %d of kind %d, want %d", c.q, got, c.kind, c.n)
		}
	}
}

// Ordinary output asks nothing: colours, titles, links, marks, modes,
// graphics and text, however many.
func TestOrdinaryOutputAsksNothing(t *testing.T) {
	var ls strings.Builder
	for i := range 300 {
		fmt.Fprintf(&ls, "\x1b[0m\x1b[01;34mdir%d\x1b[0m  \x1b]8;;file:///home/u/f%d\x1b\\f%d\x1b]8;;\x1b\\\r\n", i, i, i)
	}
	for _, o := range []string{
		ls.String(),
		"\x1b]0;user@host: ~\x07\x1b]2;vim\x1b\\\x1b]7;file://host/home/u\x07",
		"\x1b]133;A\x07$ \x1b]133;B\x07ls\x1b]133;C\x07\x1b]133;D;0\x07",
		"\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J\x1b[?2004h\x1b[?1000h\x1b[?2026h\x1b[?2026l",
		"\x1b[38;2;10;20;30m\x1b[48;5;200m\x1b[4:3m\x1b[58:2::1:2:3m",
		"\x1bPq#0;2;0;0;0#0~~~~\x1b\\\x1b_Gf=24,s=1,v=1;AAAA\x1b\\",
		"\x1b]52;c;aGVsbG8=\x07\x1b]4;1;#ff0000\x07\x1b]10;#ffffff\x07\x1b]7501;r;1;working\x07",
		"\x1b[1c\x1b[>1c\x1b[13t\x1b[19t\x1b[?3;1;0S\x1b[>4m\x1b[$p\x1bP>q\x1b\\",
		"\x1b[6\x18n\x1b]11;?\x18\x1bP$qm\x1a",
		"plain text, and UTF-8: café → λ",
	} {
		if got := count([]byte(o)); got != (questions{}) {
			t.Errorf("%.60q counts %v, want nothing", o, got)
		}
	}
}

// The C1 introducers start a question as ESC [, ESC ] and ESC P do. Their
// UTF-8 encodings are text, as tuios reads them: a byte inside a UTF-8
// character is never an introducer.
func TestC1IntroducersStartQuestions(t *testing.T) {
	for _, c := range []struct {
		q    string
		kind replyKind
		n    uint16
	}{
		{"\x9b6n", kindCPR, 1},
		{"\x9d11;?\x07", kindOSC11, 1},
		{"\x90$qm\x1b\\", kindDECRQSS, 1},
		{"\xc2\x9b6n", kindCPR, 0},
		{"\xce\x9b6n", kindCPR, 0},
		{"\xd8\x9d\x9bc", kindDA1, 1},
		{"\xe0\x9b6n", kindCPR, 0},
		{"\xe0\x9b\x9b6n", kindCPR, 0},
		{"\xe0\x9b\x80\x9b6n", kindCPR, 1},
		{"\x9f\x9b6n", kindCPR, 0},
		{"\xc2\x9d11;?\x07", kindOSC11, 0},
	} {
		if got := count([]byte(c.q))[c.kind]; got != c.n {
			t.Errorf("%q counts %d of kind %d, want %d", c.q, got, c.kind, c.n)
		}
	}
}

// A question cut across two Outputs, at any byte, counts the same as
// whole.
func TestAQuestionCutAtAnyByteCountsTheSame(t *testing.T) {
	probe := append(terminal.StartQuery(), "\x1bP+q544e;436f\x1b\\\x9b6n\x1b[?1049$p"...)
	want := count(probe)
	for i := range len(probe) + 1 {
		if got := count(probe[:i], probe[i:]); got != want {
			t.Errorf("cut at %d: %v, want %v", i, got, want)
		}
	}
}

// The allowance (server.md §4.1): each answer uses a question of its own
// kind, from this Output or the one before; older ones are gone.
func TestAnAnswerUsesAQuestionOfItsKindFromThisOutputOrTheOneBefore(t *testing.T) {
	cpr, da1 := kindCPR, kindDA1
	for _, c := range []struct {
		name    string
		outputs []string
		answers []replyKind
		want    []bool
	}{
		{"one question, one answer", []string{"\x1b[6n"}, []replyKind{cpr}, []bool{true}},
		{"one question, two answers", []string{"\x1b[6n"}, []replyKind{cpr, cpr}, []bool{true, false}},
		{"an answer of another kind", []string{"\x1b[6n"}, []replyKind{da1}, []bool{false}},
		{"plain text after plain text", []string{"hello", "world"}, []replyKind{cpr}, []bool{false}},
		{"a question, then plain text", []string{"\x1b[6n", "x"}, []replyKind{cpr}, []bool{true}},
		{"a question two outputs back", []string{"\x1b[6n", "x", "y"}, []replyKind{cpr}, []bool{false}},
		{"a question cut as ESC | [6n", []string{"\x1b", "[6n"}, []replyKind{cpr}, []bool{true}},
		{"a question cut as ESC [6 | n", []string{"\x1b[6", "n"}, []replyKind{cpr}, []bool{true}},
		{"a question still open", []string{"\x1b[6"}, []replyKind{cpr}, []bool{false}},
		{"a lone ESC", []string{"\x1b", "x"}, []replyKind{cpr}, []bool{false}},
	} {
		var a allowance
		for _, o := range c.outputs {
			a.output([]byte(o))
		}
		for i, k := range c.answers {
			if got := a.answer(k); got != c.want[i] {
				t.Errorf("%s: answer %d granted %v, want %v", c.name, i, got, c.want[i])
			}
		}
	}
}

// The outstanding questions of a kind are capped, so a program, or an
// attacker who writes to the pty, cannot make the counts grow.
func TestOutstandingQuestionsOfAKindAreCapped(t *testing.T) {
	var a allowance
	a.output(bytes.Repeat([]byte("\x1b[6n"), 2*MaxQuestions))
	a.output(bytes.Repeat([]byte("\x1b[6n"), 2*MaxQuestions))
	n := 0
	for a.answer(kindCPR) {
		n++
	}
	if n != 2*MaxQuestions {
		t.Errorf("%d answers, want %d", n, 2*MaxQuestions)
	}
}

// replay feeds outputs to tuios through the allowance, one request each,
// as the IPC emulator does, and returns how many of tuios' answers on the
// list passed and how many were dropped.
func replay(t testing.TB, outputs [][]byte) (passed, dropped int, lost []string) {
	e, err := emu.New(80, 24, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	var a allowance
	for _, o := range outputs {
		a.output(o)
		e.Write(o)
		r := e.TakeReplies()
		if len(r) == 0 {
			continue
		}
		tokens, err := SplitReplies(r)
		if err != nil {
			t.Fatalf("tuios answered %q, which does not split: %v", r, err)
		}
		for _, tok := range tokens {
			k := kindOf(tok)
			switch {
			case k == kindNone:
			case a.answer(k):
				passed++
			default:
				dropped++
				lost = append(lost, string(tok))
			}
		}
	}
	return passed, dropped, lost
}

// chunks cuts b into pieces of n bytes.
func chunks(b []byte, n int) [][]byte {
	var out [][]byte
	for len(b) > n {
		out = append(out, b[:n])
		b = b[n:]
	}
	return append(out, b)
}

// mosey's own client, nested in a session, asks 22 questions in one write
// (internal/terminal/colors.go) and gets all 22 answers.
func TestANestedClientGetsEveryAnswerToItsStartProbe(t *testing.T) {
	needs(t, "emu", func() { emu.New(80, 24, emu.Options{}) })
	q := terminal.StartQuery()
	if n := total(count(q)); n != 22 {
		t.Fatalf("the probe counts %d questions, want 22", n)
	}
	passed, dropped, lost := replay(t, [][]byte{q})
	if passed != 22 || dropped != 0 {
		t.Errorf("%d answers passed and %d dropped (%q), want 22 and 0", passed, dropped, lost)
	}
}

// TestReplyAllowanceCoversRealPrograms replays real programs' start-up
// output through tuios and the allowance: every answer on the list
// reaches the pty. testdata/questions holds what each program wrote in its
// first four seconds on an 80x24 pty with TERM=xterm-256color, an empty
// HOME, and tuios answering, recorded 2026-12-28 [M]: vim 9.2.1252,
// neovim 0.13.0, fish 4.10.0, tmux (new-session, -f /dev/null) and
// notcurses-info 3.0.17, from nixpkgs. Each is replayed in the requests
// MaxOutput makes, and cut into small requests, since a program's write
// can land anywhere in a request.
func TestReplyAllowanceCoversRealPrograms(t *testing.T) {
	needs(t, "emu", func() { emu.New(80, 24, emu.Options{}) })
	files, err := filepath.Glob("testdata/questions/*.out")
	if err != nil || len(files) < 5 {
		t.Fatalf("recordings %v, %v", files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{ipc.MaxOutput, 64, 7} {
			passed, dropped, lost := replay(t, chunks(b, n))
			if passed == 0 || dropped != 0 {
				t.Errorf("%s in %d-byte requests: %d answers passed and %d dropped (%q)", filepath.Base(f), n, passed, dropped, lost)
			}
		}
	}
}

// pieces cuts b where cuts says: each byte of cuts is the length of the
// next piece, and the rest is the last.
func pieces(b, cuts []byte) [][]byte {
	var out [][]byte
	for _, c := range cuts {
		n := min(int(c), len(b))
		out = append(out, b[:n])
		b = b[n:]
	}
	return append(out, b)
}

// introducers is the most questions b can hold: each needs an ESC or a
// C1 introducer of its own, or a ';' inside a string that holds several.
func introducers(b []byte) int {
	n := 0
	for _, c := range b {
		if c == esc || c == 0x9b || c == 0x9d || c == 0x90 || c == ';' {
			n++
		}
	}
	return n
}

// FuzzQuestions: never panics; the count is the same however the input
// is cut into Outputs; it never exceeds the introducers in the input; and
// an input with none asks nothing.
func FuzzQuestions(f *testing.F) {
	for _, c := range questionKinds {
		f.Add([]byte(c.q), []byte{1})
	}
	f.Add(terminal.StartQuery(), []byte{3, 100, 7})
	f.Add([]byte("\x1b]4;1;?;2;?\x07\x1bP+q544e;436f\x1b\\"), []byte{5, 5})
	f.Add([]byte("\x9b6n\xc2\x9d11;?\x07"), []byte{1, 1, 1})
	f.Fuzz(func(t *testing.T, b, cuts []byte) {
		whole := count(b)
		if cut := count(pieces(b, cuts)...); cut != whole {
			t.Fatalf("%q counts %v whole and %v cut by %v", b, whole, cut, cuts)
		}
		n := total(whole)
		if limit := introducers(b); n > limit {
			t.Fatalf("%q counts %d questions with %d introducers", b, n, limit)
		}
		if n > 0 && !slices.ContainsFunc(b, func(c byte) bool { return c == esc || c == 0x9b || c == 0x9d || c == 0x90 }) {
			t.Fatalf("%q counts %d questions with no introducer", b, n)
		}
	})
}

// FuzzQuestionsCoverTuiosAnswers: the agreement with the reference. For
// any output, cut anywhere into requests, every answer tuios gives that is
// on the list passes the allowance, so no honest answer is lost.
func FuzzQuestionsCoverTuiosAnswers(f *testing.F) {
	for _, c := range questionKinds {
		f.Add([]byte(c.q), []byte{2})
	}
	f.Add(terminal.StartQuery(), []byte{3, 100, 7})
	f.Add([]byte("\x1b]4;1;?;2;?\x07\x1bP+q544e;436f\x1b\\"), []byte{5, 5})
	f.Add([]byte("\x9b6n\x1b]11;?\x1b"), []byte{1, 1, 1})
	f.Fuzz(func(t *testing.T, b, cuts []byte) {
		if _, dropped, lost := replay(t, pieces(b, cuts)); dropped != 0 {
			t.Fatalf("%q cut by %v: tuios' answers %q were dropped", b, cuts, lost)
		}
	})
}
