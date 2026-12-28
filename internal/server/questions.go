package server

// The questions a program asks the terminal (server.md §4.1). Proto counts
// them in the bytes it sends emu, by kind, so that each answer emu gives
// must match a question of its kind [D: Dan, 2026-12-28]. emu is not
// trusted to say what was asked; proto sees the bytes itself.
//
// The scanner follows the published DEC ANSI parser state machine (Paul
// Williams, vt100.net/emu/dec_ansi_parser) where tuios does, and was
// checked against tuios' answers byte by byte (the agreement fuzz target,
// FuzzQuestionsCoverTuiosAnswers). Where the two could differ, it counts a
// question rather than miss one: an extra question costs nothing unless
// emu is hostile, and then it gains one more answer of a shape that the
// program asked for anyway. Its state is a few fixed fields, so a question
// cut across two Outputs is counted in the one that completes it, which
// is also the request tuios answers it in.

// replyKind is the kind of one question and of its answer: one per answer
// shape of server.md §4.2.
type replyKind uint8

const (
	kindNone replyKind = iota
	kindCPR
	kindDECXCPR
	kindDSR
	kindDSRPrivate
	kindColourScheme
	kindDA1
	kindDA2
	kindDA3
	kindDECRQM
	kindDECRQMPrivate
	kindWinops14
	kindWinops16
	kindWinops18
	kindXTSMGRAPHICS
	kindModifyOtherKeys
	kindKitty
	kindOSC10
	kindOSC11
	kindOSC12
	kindOSC4
	kindStatus
	kindDECRQSS
	kindXTGETTCAP
	kindXTVERSION
	numKinds
)

// MaxQuestions caps the questions of one kind that one Output can leave
// outstanding [derived: the most of one kind an honest program asks in
// one write is the whole 256-colour palette, one OSC 4 for each index].
// The cap is what keeps the counts small numbers; it is not a limit a
// real program meets.
const MaxQuestions = 256

// questions is a multiset of questions, a count per kind.
type questions [numKinds]uint16

func (q *questions) add(k replyKind, n int) {
	q[k] = uint16(min(int(q[k])+n, MaxQuestions))
}

// The scanner's states.
const (
	sGround uint8 = iota
	sEscape
	sEscapeInter // ESC then intermediates: nothing here asks anything
	sCSI
	sCSIInter
	sCSIIgnore
	sDCS
	sDCSInter
	sDCSString
	sOSC
	sIgnoreString // SOS, PM, APC, or an OSC or DCS that asks nothing
)

// scanner is the carried parser state. Every field is fixed in size, so
// state does not grow with the input, however long a sequence is.
type scanner struct {
	state uint8
	// need is how many continuation bytes the UTF-8 character in text
	// still needs.
	need uint8
	// The CSI or DCS header: the private marker (< = > ?), the last
	// intermediate, which is the one tuios acts on, and the first
	// parameter. Parameters wrap at 2^32, as tuios' do.
	marker  byte
	inter   byte
	nparams uint8 // 0 before any parameter byte, then 1
	p0      uint32
	inP0    bool
	// dcs is the kind a DCS string asks, and n how many: XTGETTCAP asks
	// one question per name, separated by ';'.
	dcs replyKind
	n   int
	// The OSC being read: its command number, the field it is in (0 is
	// the command), and that field so far.
	osc     oscField
	cmd     uint32
	field   int
	index   oscField // OSC 4: the index field before this one
	pending questions
}

// oscField is what proto keeps of one field of an OSC: its leading
// digits and their value, whether it is all digits, whether it is
// exactly "?", and whether it is "?" between blanks.
type oscField struct {
	n       int
	lead    int
	digits  bool
	value   uint32
	isQuery bool
	marks   int  // '?' bytes
	other   bool // bytes other than '?', space and tab
}

func (f *oscField) reset() { *f = oscField{digits: true} }

func (f *oscField) byte(c byte) {
	f.n++
	if c >= '0' && c <= '9' && f.digits {
		f.lead++
		f.value = f.value*10 + uint32(c-'0')
	} else {
		f.digits = false
	}
	f.isQuery = f.n == 1 && c == '?'
	switch c {
	case '?':
		f.marks++
	case ' ', '\t':
	default:
		f.other = true
	}
}

// blankQuery says whether the field is "?" with only spaces and tabs
// around it, which is how tuios reads the program-status probe.
func (f *oscField) blankQuery() bool { return f.marks == 1 && !f.other }

// number is the field's value if it is all digits.
func (f *oscField) number() (uint32, bool) { return f.value, f.digits && f.n > 0 }

// command is the value of the field's leading digits: tuios reads an OSC
// command so, and passes over what follows them in the field.
func (f *oscField) command() (uint32, bool) { return f.value, f.lead > 0 }

// scan reads p and adds the questions it completes to q.
func (s *scanner) scan(p []byte, q *questions) {
	for _, c := range p {
		s.step(c, q)
	}
}

func (s *scanner) step(c byte, q *questions) {
	if s.state == sGround && s.need > 0 && c >= 0x80 && c <= 0xbf {
		// Inside a UTF-8 character: text, even a byte that would be a C1
		// introducer on its own, as tuios reads it.
		s.need--
		return
	}
	s.need = 0
	inString := s.state == sOSC || s.state == sDCSString || s.state == sIgnoreString
	switch {
	case c == 0x18 || c == 0x1a:
		// CAN and SUB abandon any sequence; tuios answers nothing for it.
		s.state = sGround
		return
	case c == esc:
		// ESC ends a string, and tuios answers the string then, before
		// the '\' of ST arrives. It also starts a sequence anywhere.
		if inString {
			s.end(q)
		}
		s.state = sEscape
		return
	case !inString && (c == 0x9b || c == 0x9d || c == 0x90):
		// The C1 introducers, as bytes on their own; tuios reads them so
		// outside a string. A C1 byte is its 7-bit form's final byte plus
		// 0x40 (ECMA-48 §5.3).
		s.enter(c - 0x40)
		return
	case !inString && (c == 0x98 || c == 0x9e || c == 0x9f):
		// SOS, PM and APC: strings that ask nothing.
		s.state = sIgnoreString
		return
	case c >= 0x80 && !inString:
		// Any other byte above 0x7F ends an escape or a CSI or DCS
		// header, and tuios reads it, and what follows, as text.
		s.state = sGround
		s.lead(c)
		return
	}
	switch s.state {
	case sGround:
	case sEscape:
		switch {
		case c == '[' || c == ']' || c == 'P':
			s.enter(c)
		case c == 'X' || c == '^' || c == '_':
			s.state = sIgnoreString
		case c >= 0x20 && c <= 0x2f:
			s.state = sEscapeInter
		case c < 0x20 || c == 0x7f:
			// A C0 control is acted on, and DEL ignored; the escape
			// goes on.
		default:
			s.state = sGround
		}
	case sEscapeInter:
		if c >= 0x30 && c <= 0x7e {
			s.state = sGround
		}
	case sCSI, sCSIInter, sDCS, sDCSInter:
		s.header(c, q)
	case sCSIIgnore:
		if c >= 0x40 && c <= 0x7e {
			s.state = sGround
		}
	case sDCSString:
		if s.dcs == kindXTGETTCAP && c == ';' {
			s.n = min(s.n+1, MaxQuestions)
		}
	case sOSC:
		s.oscByte(c, q)
	case sIgnoreString:
	}
}

// lead starts a UTF-8 character: how many continuation bytes it needs.
// tuios reads UTF-8 so, and checks no more than that each continuation
// byte is one (0x80-0xBF), so proto does not either.
func (s *scanner) lead(c byte) {
	switch {
	case c >= 0xc2 && c <= 0xdf:
		s.need = 1
	case c >= 0xe0 && c <= 0xef:
		s.need = 2
	case c >= 0xf0 && c <= 0xf4:
		s.need = 3
	}
}

// enter starts a CSI, OSC or DCS.
func (s *scanner) enter(c byte) {
	s.marker, s.inter, s.nparams, s.p0, s.inP0 = 0, 0, 0, 0, true
	switch c {
	case '[':
		s.state = sCSI
	case 'P':
		s.state = sDCS
	case ']':
		s.state = sOSC
		s.cmd, s.field = 0, 0
		s.osc.reset()
		s.pending = questions{}
	}
}

// header reads a byte of a CSI or DCS header: parameters, intermediates,
// then a final byte.
func (s *scanner) header(c byte, q *questions) {
	dcs := s.state == sDCS || s.state == sDCSInter
	inter := s.state == sCSIInter || s.state == sDCSInter
	ignore := func() {
		if dcs {
			s.state = sIgnoreString
		} else {
			s.state = sCSIIgnore
		}
	}
	switch {
	case c < 0x20 || c == 0x7f:
		// Acted on, or ignored; the sequence goes on.
	case c >= 0x30 && c <= 0x3f && inter:
		ignore()
	case c >= '0' && c <= '9':
		s.nparams = 1
		if s.inP0 {
			s.p0 = s.p0*10 + uint32(c-'0')
		}
	case c == ';' || c == ':':
		s.nparams = 1
		s.inP0 = false
	case c >= 0x3c && c <= 0x3f:
		// A marker counts only before the parameters; tuios passes over
		// one after them, and so does proto.
		if s.marker == 0 && s.nparams == 0 {
			s.marker = c
		}
	case c >= 0x20 && c <= 0x2f:
		s.inter = c
		if dcs {
			s.state = sDCSInter
		} else {
			s.state = sCSIInter
		}
	case c >= 0x40 && c <= 0x7e:
		if dcs {
			s.state, s.dcs, s.n = sDCSString, s.dcsKind(c), 1
			return
		}
		s.state = sGround
		if k := s.csiKind(c); k != kindNone {
			q.add(k, 1)
		}
	}
}

// csiKind is what a whole CSI asks, from server.md §4.2's list.
func (s *scanner) csiKind(final byte) replyKind {
	inter, p := s.inter, s.p0
	switch {
	case s.marker == 0 && inter == 0:
		switch {
		case final == 'n' && p == 6:
			return kindCPR
		case final == 'n' && p == 5:
			return kindDSR
		case final == 'c' && p == 0:
			return kindDA1
		case final == 't' && p == 14:
			return kindWinops14
		case final == 't' && p == 16:
			return kindWinops16
		case final == 't' && p == 18:
			return kindWinops18
		}
	case s.marker == 0 && inter == '$' && final == 'p' && s.nparams != 0:
		return kindDECRQM
	case s.marker == '?' && inter == '$' && final == 'p' && s.nparams != 0:
		return kindDECRQMPrivate
	case s.marker == '?' && inter == 0:
		switch {
		case final == 'n' && p == 6:
			return kindDECXCPR
		case final == 'n' && p == 5:
			return kindDSRPrivate
		case final == 'n' && p == 996:
			return kindColourScheme
		case final == 'S' && (p == 1 || p == 2):
			return kindXTSMGRAPHICS
		case final == 'm' && p == 4:
			return kindModifyOtherKeys
		case final == 'u':
			return kindKitty
		}
	case s.marker == '>' && inter == 0:
		switch {
		case final == 'c' && p == 0:
			return kindDA2
		case final == 'q' && p == 0:
			return kindXTVERSION
		}
	case s.marker == '=' && inter == 0 && final == 'c' && p == 0:
		return kindDA3
	}
	return kindNone
}

// dcsKind is what a DCS asks, from its header.
func (s *scanner) dcsKind(final byte) replyKind {
	switch {
	case final != 'q' || s.marker != 0:
		return kindNone
	case s.inter == '$':
		return kindDECRQSS
	case s.inter == '+':
		return kindXTGETTCAP
	}
	return kindNone
}

// oscByte reads a byte of an OSC string. The questions it asks are kept
// in pending and counted only when the string ends, since tuios answers
// nothing until then.
func (s *scanner) oscByte(c byte, q *questions) {
	switch {
	case c == 0x07:
		s.end(q)
		s.state = sGround
	case c < 0x20:
		// Ignored inside a string, as tuios does.
	case c == ';':
		s.endField()
		s.field++
		s.osc.reset()
	default:
		s.osc.byte(c)
	}
}

// endField ends one field of an OSC: the command, or a field after it.
func (s *scanner) endField() {
	f := s.osc
	if s.field == 0 {
		n, ok := f.command()
		if _, all := f.number(); n == 7501 && !all {
			// The program-status probe is exactly "7501;?".
			ok = false
		}
		if !ok || !(n == 4 || n == 7501 || (n >= 10 && n <= 19)) {
			s.state = sIgnoreString
			return
		}
		s.cmd = n
		return
	}
	switch {
	case s.cmd == 4 && s.field%2 == 1:
		s.index = f
	case s.cmd == 4:
		// OSC 4 ; index ; ? asks for one palette entry, and one OSC may
		// ask for several pairs (xterm ctlseqs, OSC 4).
		if i, ok := s.index.number(); ok && i <= 255 && f.isQuery {
			s.pending.add(kindOSC4, 1)
		}
	case s.cmd >= 10 && s.cmd <= 19:
		// OSC 10 ; ? ; ? asks for 10 and then 11: each field is the next
		// dynamic colour (xterm ctlseqs, OSC 10). Only 10, 11 and 12 are
		// on the list.
		if c := s.cmd + uint32(s.field) - 1; f.isQuery && c >= 10 && c <= 12 {
			s.pending.add(kindOSC10+replyKind(c-10), 1)
		}
	case s.cmd == 7501:
		// OSC 7501 ; ? is the program-status probe, with nothing after
		// it (the Program Status Protocol 0.4, "Feature detection").
		if s.field == 1 && f.blankQuery() {
			s.pending.add(kindStatus, 1)
		} else {
			s.pending[kindStatus] = 0
			s.state = sIgnoreString
		}
	}
}

// end ends a string: what it asked is counted.
func (s *scanner) end(q *questions) {
	switch s.state {
	case sDCSString:
		if s.dcs != kindNone {
			q.add(s.dcs, s.n)
		}
	case sOSC:
		s.endField()
		if s.state != sOSC {
			return
		}
		for k, n := range s.pending {
			q.add(replyKind(k), int(n))
		}
	}
}
