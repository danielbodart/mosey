package screen

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// ErrInvalidDiff is wrapped by every error Apply returns.
var ErrInvalidDiff = errors.New("screen: invalid diff")

type diffError struct {
	reason string
	offset int
}

func (e *diffError) Error() string {
	return fmt.Sprintf("screen: invalid diff: %s, op at offset %d", e.reason, e.offset)
}

func (e *diffError) Unwrap() error { return ErrInvalidDiff }

// The opcodes of docs/spec/screen.md §5.4: the core ops, fixed layouts
// and all critical, then the property ops, each opcode, varint length and
// body, whose bit 5 says whether a decoder that does not know one may skip
// it (versioning.md §3).
const (
	opTextLong = 0x40
	opSize     = 0x41
	opRows     = 0x42
	opScroll   = 0x43
	opPos      = 0x44
	opCol      = 0x45
	opNext     = 0x46
	opSkip     = 0x47
	opErase    = 0x48
	opErased   = 0x49
	opRepeat   = 0x4a
	opCopy     = 0x4b
	opPen      = 0x4c
	opLink     = 0x4d
	opCursor   = 0x50
	opHere     = 0x51
	// The property ops (§5.4). The critical ones change what the client
	// sends or may show: input modes, echo-off, input consumed.
	opProperty  = 0xc0
	opModes     = 0xc0
	opEcho      = 0xc1
	opConsumed  = 0xc2
	propIgnore  = 0x20 // set: may be ignored
	opCurStyle  = 0xe0
	opTitle     = 0xe1
	opBell      = 0xe2
	opClip      = 0xe3
	opRebuilt   = 0xe4
	opContainer = 0xe5
	opCwd       = 0xe6
	opRoot      = 0xe7
	opFarRemote = 0xe8
	opHome      = 0xe9
	opHost      = 0xea
	opStatus    = 0xeb
	opFarRoot   = 0xec
	opWrap      = 0xed
	// The history ops of phase 3 (§2.5, §5.6).
	opHist  = 0x60
	opHLine = 0x61
	opHRow  = 0x62
	// opTextHere is the first TEXT+HERE opcode: 0x80 + n − 1 carries n
	// stream bytes, as 0x00 + n − 1 does for TEXT.
	opTextHere = 0x80
	maxShort   = 64
)

// The bounds on property ops a decoder does not know (§5.4).
const (
	// MaxProperty bounds any property op's body: CLIP's, the largest, a
	// 10-byte varint, the 3-byte length of MaxClipboard, and MaxClipboard.
	// A known op's tail (§5.4) is held to it too.
	MaxProperty = binary.MaxVarintLen64 + 3 + MaxClipboard
	// MaxUnknownProps bounds the property ops of one diff that a decoder
	// skips [choice: more than are defined so far].
	MaxUnknownProps = 16
)

// Stream bytes (§5.5). Control bytes are free to use as markers because no
// valid cluster contains C0: they are bytes of this format, never terminal
// controls, and the client never writes them.
const (
	streamWidth1  = 0x01
	streamWidth2  = 0x02
	streamCluster = 0x03 // then a length byte, 2..MaxCluster
	// 0x04..0x1f: a cluster of b − 2 bytes, 2..29.
	streamShortClusterMax = 0x1f
	streamBlank           = 0x20
)

// PEN flags (§5.6).
const (
	penFg    = 0x01
	penBg    = 0x02
	penUl    = 0x04
	penAttrs = 0x08
	penLink  = 0x10
	penReset = 0x20
)

// The ops that may appear at most once (§5.4). CURSOR, HERE and TEXT+HERE
// share one bit, since together they may set the cursor once.
const (
	onceCursor = 1 << iota
	onceCurStyle
	onceTitle
	onceModes
	onceEcho
	onceBell
	onceClip
	onceRebuilt
	onceConsumed
	onceContainer
	onceCwd
	onceRoot
	onceFarRemote
	onceHome
	onceHost
	onceStatus
	onceFarRoot
	onceWrap
)

// Apply turns g into the grid a Diff was made towards. The diff is hostile:
// Apply validates all of it, against the bounds and the allow-list, before
// changing anything, and on error g is exactly as it was. The error wraps
// ErrInvalidDiff and says which op failed and where.
func (g *Grid) Apply(diff []byte) error {
	if len(diff) == 0 {
		return nil
	}
	if len(diff) > MaxDiff {
		return &diffError{reason: fmt.Sprintf("%d bytes, over MaxDiff", len(diff)), offset: 0}
	}
	d := newDecoder(g, diff)
	if err := d.run(); err != nil {
		return err
	}
	*g = *d.out
	return nil
}

// decoder applies one diff to a scratch copy of the base grid. Rows are
// shared with the base until the diff writes them, so a diff that changes
// one cell copies one row.
type decoder struct {
	base *Grid
	out  *Grid
	b    []byte
	pos  int
	op   int // offset of the op being read, for errors

	// c, r is the size the diff works at; the base's own is base.cols,
	// base.rows (C₀, R₀ in the spec).
	c, r int
	x, y int

	phase     int
	moved     bool // a ROWS or SCROLL was seen
	nextDst   int  // where the next row move's destinations may start
	moves     []rowMove
	touched   []bool
	pen       Style
	w         uint8
	last      Cell // Text and Width of the last character written
	hasLast   bool
	links     []string
	linkBytes int
	once      uint32
	written   int
	budget    int
	// skipped counts the property ops this decoder did not know and
	// stepped over (§5.4).
	skipped int
	// starts, when tracing, is the offset of each op, for the tests'
	// must-ignore check (versioning.md §7).
	tracing bool
	starts  []int

	// Phase 3, the history (§5.6): the number of the first line, the
	// lines so far and their cells, the line being written (nil after an
	// HROW or before any HLINE), and the screen's size, which C and the
	// write position stop meaning once they serve the line.
	hseq   uint64
	hlines [][]Cell
	// hwraps is how each of hlines ends, from WRAP, which comes before
	// HIST.
	hwraps []Wrap
	// hrows is the base row of each history line that HROW copied, in
	// order: the line ends as that row did.
	hrows  []int
	hwrote []bool // whether each of hlines was written by line ops
	hcells int
	cur    []Cell
	sc, sr int
}

type rowMove struct{ dst, src, n int }

func newDecoder(g *Grid, diff []byte) *decoder {
	out := *g
	out.owner = new(owner)
	out.lines = slices.Clone(g.lines)
	return &decoder{
		base:    g,
		out:     &out,
		b:       diff,
		c:       g.cols,
		r:       g.rows,
		x:       g.Cursor.X,
		y:       g.Cursor.Y,
		w:       1,
		touched: make([]bool, g.rows),
		budget:  2 * g.cols * g.rows,
	}
}

func (d *decoder) fail(format string, args ...any) error {
	return &diffError{reason: fmt.Sprintf(format, args...), offset: d.op}
}

func (d *decoder) run() error {
	for d.pos < len(d.b) {
		if d.tracing {
			d.starts = append(d.starts, d.pos)
		}
		d.op = d.pos
		code := d.b[d.pos]
		d.pos++
		if err := d.step(code); err != nil {
			return err
		}
	}
	if d.phase < 2 {
		d.endRowMoves()
	}
	return d.finish()
}

func (d *decoder) step(code byte) error {
	if code >= opProperty {
		// A property op touches no row and no write position, so it
		// neither ends phase 1 nor waits for it (§5.4): one skipped
		// leaves the decoder exactly as one known would, but for its
		// field.
		if d.phase == 3 {
			return d.fail("property op %#02x after HIST", code)
		}
		return d.property(code)
	}
	if d.phase == 3 {
		return d.historyStep(code)
	}
	switch code {
	case opSize:
		return d.size()
	case opRows, opScroll:
		return d.rowMove(code)
	}
	if d.phase < 2 {
		d.endRowMoves()
	}
	switch {
	case code < opTextLong:
		return d.text(int(code) + 1)
	case code == opTextLong:
		n, err := d.varint("TEXT length", uint64(len(d.b)-d.pos))
		if err != nil {
			return err
		}
		if n < 1 {
			return d.fail("TEXT of length 0")
		}
		return d.text(int(n))
	case code >= opTextHere && code < opTextHere+maxShort:
		if err := d.text(int(code-opTextHere) + 1); err != nil {
			return err
		}
		return d.here()
	}
	switch code {
	case opPos:
		return d.posOp()
	case opCol:
		x, err := d.varint("COL x", uint64(d.c-1))
		if err != nil || d.c == 0 {
			return d.orFail(err, "COL with no columns")
		}
		d.x = int(x)
		return nil
	case opNext:
		if d.y+1 >= d.r {
			return d.fail("NEXT past the last row")
		}
		d.x, d.y = 0, d.y+1
		return nil
	case opSkip:
		n, err := d.varint("SKIP", uint64(d.c-d.x))
		if err != nil {
			return err
		}
		if n < 1 {
			return d.fail("SKIP 0")
		}
		d.x += int(n)
		return nil
	case opErase:
		return d.erase()
	case opErased:
		return d.erased()
	case opRepeat:
		return d.repeat()
	case opCopy:
		return d.copyCells()
	case opPen:
		return d.penOp()
	case opLink:
		return d.linkOp()
	case opCursor:
		return d.cursorOp()
	case opHere:
		return d.here()
	case opHist:
		return d.hist()
	}
	return d.fail("unknown opcode %#02x", code)
}

// property is one property op (§5.4): its length, bounded before anything
// is read, then its body. A known op reads its fields and steps over the
// tail after them, the fields of a later release (versioning.md §8); an
// unknown one is stepped over whole, if its opcode says it may be.
func (d *decoder) property(code byte) error {
	// The bound is the bytes left after the length itself, so it is
	// checked once the varint has been read: before, it would let the
	// body run past the diff by the varint's own size.
	n, err := d.varint("property length", MaxDiff)
	if err != nil {
		return err
	}
	if n > uint64(len(d.b)-d.pos) {
		return d.fail("property op %#02x of %d bytes past the diff's end", code, n)
	}
	p, known := properties[code]
	if !known {
		switch {
		case code&propIgnore == 0:
			return d.fail("unknown critical property op %#02x", code)
		case n > MaxProperty:
			return d.fail("unknown property op %#02x of %d bytes", code, n)
		case d.skipped == MaxUnknownProps:
			return d.fail("more than %d unknown property ops", MaxUnknownProps)
		}
		d.skipped++
		d.pos += int(n)
		return nil
	}
	if n > uint64(p.max) {
		return d.fail("%s of %d bytes, over %d", p.name, n, p.max)
	}
	if err := d.onceOnly(p.once, p.name); err != nil {
		return err
	}
	// The body is read through a view that ends where it does, so no
	// field can run past it.
	whole, end := d.b, d.pos+int(n)
	d.b = d.b[:end]
	err = p.read(d)
	d.b = whole
	if err != nil {
		return err
	}
	// The tail: fields of a later release, skipped unread.
	d.pos = end
	return nil
}

// propertyOp is how a known property op is read: its name, its once bit,
// the most its body can be, tail included, and the reader of its fields.
type propertyOp struct {
	name string
	once uint32
	max  int
	read func(*decoder) error
}

var properties = map[byte]propertyOp{
	opModes:     {"MODES", onceModes, MaxProperty, (*decoder).modes},
	opEcho:      {"ECHO", onceEcho, MaxProperty, (*decoder).echo},
	opConsumed:  {"CONSUMED", onceConsumed, MaxProperty, (*decoder).consumed},
	opCurStyle:  {"CURSTYLE", onceCurStyle, MaxProperty, (*decoder).curStyle},
	opTitle:     {"TITLE", onceTitle, MaxProperty, (*decoder).title},
	opBell:      {"BELL", onceBell, MaxProperty, (*decoder).bell},
	opClip:      {"CLIP", onceClip, MaxProperty, (*decoder).clip},
	opRebuilt:   {"REBUILT", onceRebuilt, MaxProperty, (*decoder).rebuilt},
	opContainer: {"CONTAINER", onceContainer, MaxProperty, (*decoder).container},
	opCwd:       {"CWD", onceCwd, MaxProperty, (*decoder).cwd},
	opRoot:      {"ROOT", onceRoot, MaxProperty, (*decoder).root},
	opFarRemote: {"FARREMOTE", onceFarRemote, MaxProperty, (*decoder).farRemote},
	opHome:      {"HOME", onceHome, MaxProperty, (*decoder).home},
	opHost:      {"HOST", onceHost, MaxProperty, (*decoder).host},
	opStatus:    {"STATUS", onceStatus, MaxStatus, (*decoder).status},
	opFarRoot:   {"FARROOT", onceFarRoot, MaxProperty, (*decoder).farRoot},
	opWrap:      {"WRAP", onceWrap, MaxProperty, (*decoder).wrap},
}

func (d *decoder) bell() error {
	n, err := d.varint("BELL", ^uint64(0))
	d.out.Bell = n
	return err
}

func (d *decoder) consumed() error {
	n, err := d.varint("CONSUMED", ^uint64(0))
	d.out.InputConsumed = n
	return err
}

// container is CONTAINER: the whole mark, each value through the
// allow-list (docs/spec/screen.md §4.6, §5.6).
func (d *decoder) container() error {
	name, err := d.str("CONTAINER name", 0, MaxContainerValue)
	if err != nil {
		return err
	}
	runtime, err := d.str("CONTAINER runtime", 0, MaxContainerValue)
	if err != nil {
		return err
	}
	uid, err := d.str("CONTAINER uid", 0, MaxContainerUID)
	if err != nil {
		return err
	}
	c := Container{Name: name, Runtime: runtime, UID: uid}
	if !ValidContainer(c) {
		return d.fail("CONTAINER outside the allow-list")
	}
	d.out.Container = c
	return nil
}

// cwd is CWD: the directory URI, through the allow-list (§4.7, §5.6).
func (d *decoder) cwd() error {
	s, err := d.str("CWD", 0, MaxCwd)
	if err != nil {
		return err
	}
	if !ValidCwd(s) {
		return d.fail("CWD outside the allow-list")
	}
	d.out.Cwd = s
	return nil
}

// root is ROOT: one byte, 0 or 1, and nothing else (§4.8, §5.6).
func (d *decoder) root() error {
	b, err := d.byte1("ROOT")
	if err != nil {
		return err
	}
	if b > 1 {
		return d.fail("ROOT %#02x, not 0 or 1", b)
	}
	d.out.Root = b == 1
	return nil
}

// farRemote is FARREMOTE: the far side's remote mark, a string,
// through the container value's allow-list (§4.6, §5.6).
func (d *decoder) farRemote() error {
	s, err := d.str("FARREMOTE", 0, MaxContainerValue)
	if err != nil {
		return err
	}
	if !ValidContainerValue(s) {
		return d.fail("FARREMOTE outside the allow-list")
	}
	d.out.FarRemote = s
	return nil
}

// farRoot is FARROOT: the far side's root mark, one byte, 0 or 1, and
// nothing else (§4.6, §5.6).
func (d *decoder) farRoot() error {
	b, err := d.byte1("FARROOT")
	if err != nil {
		return err
	}
	if b > 1 {
		return d.fail("FARROOT %#02x, not 0 or 1", b)
	}
	d.out.FarRoot = b == 1
	return nil
}

// wrap is WRAP: how each row of the screen ends, then how each history
// line that this diff writes with HLINE ends (§5.6). Both fields are
// optional: an absent one is all hard ends.
func (d *decoder) wrap() error {
	var err error
	d.out.Wraps, err = d.wraps("WRAP rows", d.r)
	if err != nil {
		return err
	}
	d.hwraps, err = d.wraps("WRAP history lines", HistoryLines)
	return err
}

// wraps is one of WRAP's fields, for rows numbered below max: a count,
// then for each soft-wrapped row the rows skipped since the one before,
// times two, plus 1 for a padded row. Each row is checked against max
// before it is used. An absent field, or a count of 0, is nil.
func (d *decoder) wraps(what string, max int) ([]Wrap, error) {
	if d.pos == len(d.b) {
		return nil, nil
	}
	n, err := d.varint(what, uint64(max))
	if err != nil || n == 0 {
		return nil, err
	}
	var ws []Wrap
	for range n {
		v, err := d.varint(what, 2*uint64(max))
		if err != nil {
			return nil, err
		}
		y := uint64(len(ws)) + v>>1
		if y >= uint64(max) {
			return nil, d.fail("%s: row %d of %d", what, y, max)
		}
		ws = append(ws, make([]Wrap, y-uint64(len(ws)))...)
		w := WrapSoft
		if v&1 != 0 {
			w |= WrapPadded
		}
		ws = append(ws, w)
	}
	return ws, nil
}

// home is HOME: the far keyboard's home, a string, through
// ValidHome (§4.9, §5.6).
func (d *decoder) home() error {
	s, err := d.str("HOME", 0, MaxCwd)
	if err != nil {
		return err
	}
	if !ValidHome(s) {
		return d.fail("HOME outside the allow-list")
	}
	d.out.Home = s
	return nil
}

// host is HOST: the server's host name, a string, through ValidHost
// (§4.10, §5.6). It is never empty.
func (d *decoder) host() error {
	s, err := d.str("HOST", 0, MaxHost)
	if err != nil {
		return err
	}
	if !ValidHost(s) {
		return d.fail("HOST outside the allow-list")
	}
	d.out.Host = s
	return nil
}

// hist is HIST: the start of phase 3, once (§5.6).
func (d *decoder) hist() error {
	seq, err := d.varint("HIST seq", ^uint64(0)-HistoryLines)
	if err != nil {
		return err
	}
	if seq < d.base.History.Next {
		return d.fail("HIST %d below the history's next line %d", seq, d.base.History.Next)
	}
	d.phase = 3
	d.hseq = seq
	d.sc, d.sr = d.c, d.r
	d.pen, d.w, d.hasLast = Style{}, 1, false
	d.written, d.budget = 0, 2*HistoryCells
	d.c, d.x = 0, 0
	return nil
}

// historyStep is one op of phase 3: a new line, or a line op on the
// current one, and nothing else.
func (d *decoder) historyStep(code byte) error {
	switch {
	case code < opTextLong:
		return d.text(int(code) + 1)
	case code == opTextLong:
		n, err := d.varint("TEXT length", uint64(len(d.b)-d.pos))
		if err != nil {
			return err
		}
		if n < 1 {
			return d.fail("TEXT of length 0")
		}
		return d.text(int(n))
	}
	switch code {
	case opHLine:
		cols, err := d.varint("HLINE cols", MaxCols)
		if err != nil {
			return err
		}
		if cols < 1 {
			return d.fail("HLINE of 0 columns")
		}
		if err := d.historyRoom(int(cols)); err != nil {
			return err
		}
		d.cur = blankLine(nil, int(cols)).cells
		d.hlines = append(d.hlines, d.cur)
		d.hwrote = append(d.hwrote, true)
		d.hcells += int(cols)
		d.c, d.x = int(cols), 0
		return nil
	case opHRow:
		src, err := d.varint("HROW src", uint64(d.base.rows))
		if err != nil {
			return err
		}
		if src >= uint64(d.base.rows) {
			return d.fail("HROW %d of %d base rows", src, d.base.rows)
		}
		row := d.base.lines[src].cells
		if err := d.historyRoom(len(row)); err != nil {
			return err
		}
		if hasLink(row) {
			return d.fail("HROW %d has a link", src)
		}
		d.hlines = append(d.hlines, slices.Clone(row))
		d.hwrote = append(d.hwrote, false)
		d.hrows = append(d.hrows, int(src))
		d.hcells += len(row)
		d.cur, d.c, d.x = nil, 0, 0
		return nil
	case opCol:
		x, err := d.varint("COL x", uint64(max(d.c-1, 0)))
		if err != nil || d.c == 0 {
			return d.orFail(err, "COL with no history line")
		}
		d.x = int(x)
		return nil
	case opSkip:
		n, err := d.varint("SKIP", uint64(d.c-d.x))
		if err != nil {
			return err
		}
		if n < 1 {
			return d.fail("SKIP 0")
		}
		d.x += int(n)
		return nil
	case opErase:
		return d.erase()
	case opRepeat:
		return d.repeat()
	case opPen:
		return d.penOp()
	}
	return d.fail("opcode %#02x after HIST", code)
}

// historyRoom checks that one more line of cols cells fits the diff's
// share of the window (§5.6), as differences of state already in order.
func (d *decoder) historyRoom(cols int) error {
	if len(d.hlines) >= HistoryLines {
		return d.fail("more than %d history lines", HistoryLines)
	}
	if cols > HistoryCells-d.hcells {
		return d.fail("history lines over %d cells", HistoryCells)
	}
	return nil
}

func (d *decoder) orFail(err error, reason string) error {
	if err != nil {
		return err
	}
	return d.fail("%s", reason)
}

// varint reads a minimal unsigned LEB128 and checks it against max as a
// uint64, before anything converts it to an int (§5.2).
func (d *decoder) varint(what string, max uint64) (uint64, error) {
	v, n := binary.Uvarint(d.b[d.pos:])
	if n <= 0 {
		return 0, d.fail("%s: truncated or overlong varint", what)
	}
	if n > 1 && d.b[d.pos+n-1] == 0 {
		return 0, d.fail("%s: varint not minimal", what)
	}
	d.pos += n
	if v > max {
		return 0, d.fail("%s %d over its bound %d", what, v, max)
	}
	return v, nil
}

func (d *decoder) byte1(what string) (byte, error) {
	if d.pos >= len(d.b) {
		return 0, d.fail("%s: truncated", what)
	}
	b := d.b[d.pos]
	d.pos++
	return b, nil
}

func (d *decoder) str(what string, min, max int) (string, error) {
	n, err := d.varint(what+" length", uint64(max))
	if err != nil {
		return "", err
	}
	if n < uint64(min) {
		return "", d.fail("%s of %d bytes", what, n)
	}
	if n > uint64(len(d.b)-d.pos) {
		return "", d.fail("%s: truncated", what)
	}
	s := string(d.b[d.pos : d.pos+int(n)])
	d.pos += int(n)
	return s, nil
}

func (d *decoder) onceOnly(bit uint32, what string) error {
	if d.once&bit != 0 {
		return d.fail("a second %s", what)
	}
	d.once |= bit
	return nil
}

// size is SIZE, allowed only as the first op.
func (d *decoder) size() error {
	if d.op != 0 {
		return d.fail("SIZE not first")
	}
	cols, err := d.varint("SIZE cols", MaxCols)
	if err != nil {
		return err
	}
	rows, err := d.varint("SIZE rows", MaxRows)
	if err != nil {
		return err
	}
	if cols < 1 || rows < 1 {
		return d.fail("SIZE %d x %d", cols, rows)
	}
	d.out.Resize(int(cols), int(rows))
	d.c, d.r = int(cols), int(rows)
	d.x, d.y = d.out.Cursor.X, d.out.Cursor.Y
	d.touched = make([]bool, d.r)
	d.budget = 2 * d.c * d.r
	d.phase = 1
	return nil
}

// rowMove is ROWS or SCROLL, allowed only before any cell op.
func (d *decoder) rowMove(code byte) error {
	if d.phase == 2 {
		return d.fail("row move after a cell op")
	}
	d.phase = 1
	var dst, src, n uint64
	if code == opScroll {
		var err error
		if n, err = d.varint("SCROLL", uint64(d.r)); err != nil {
			return err
		}
		if n < 1 || n >= uint64(d.r) {
			return d.fail("SCROLL %d of %d rows", n, d.r)
		}
		// SCROLL n is ROWS 0 n (R − n), with the same checks.
		dst, src, n = 0, n, uint64(d.r)-n
	} else {
		var err error
		if dst, err = d.varint("ROWS dst", uint64(d.r)); err != nil {
			return err
		}
		if src, err = d.varint("ROWS src", uint64(d.base.rows)); err != nil {
			return err
		}
		if n, err = d.varint("ROWS n", uint64(d.r)); err != nil {
			return err
		}
	}
	if dst >= uint64(d.r) || src >= uint64(d.base.rows) || n < 1 ||
		n > uint64(d.r)-dst || n > uint64(d.base.rows)-src {
		return d.fail("rows %d..+%d from %d outside %d rows (base %d)", dst, n, src, d.r, d.base.rows)
	}
	if dst < uint64(d.nextDst) {
		return d.fail("row move to %d overlaps the one before", dst)
	}
	d.nextDst = int(dst + n)
	d.moved = true
	d.moves = append(d.moves, rowMove{int(dst), int(src), int(n)})
	return nil
}

// endRowMoves fixes the rows when phase 1 ends: with any row move, every
// target row starts blank unless a move names it.
func (d *decoder) endRowMoves() {
	d.phase = 2
	if !d.moved {
		return
	}
	var empty *line
	for y := range d.out.lines {
		if empty == nil {
			empty = blankLine(nil, d.c)
		}
		d.out.lines[y] = empty
	}
	for _, m := range d.moves {
		for i := range m.n {
			d.out.lines[m.dst+i] = fitLine(d.base.lines[m.src+i], d.c, nil)
		}
	}
	if d.once&onceWrap != 0 {
		return // WRAP said how each row ends, whatever moved
	}
	// Each row's wrap moves with it, and a blank row ends hard.
	var ws []Wrap
	for _, m := range d.moves {
		for i := range m.n {
			if w := d.base.Wrap(m.src + i); w != 0 {
				if ws == nil {
					ws = make([]Wrap, d.r)
				}
				ws[m.dst+i] = w
			}
		}
	}
	d.out.Wraps = ws
}

// room checks that k cells fit both the row and the budget, as the wire
// value alone against differences of state already in order (§5.2).
func (d *decoder) room(k uint64, what string) error {
	if d.x >= d.c && k > 0 {
		return d.fail("%s at column %d past width %d", what, d.x, d.c)
	}
	if k > uint64(d.c-d.x) {
		return d.fail("%s of %d cells at column %d past width %d", what, k, d.x, d.c)
	}
	if k > uint64(d.budget-d.written) {
		return d.fail("%s of %d cells over the cells-written budget", what, k)
	}
	return nil
}

func (d *decoder) put(c Cell) {
	if d.phase == 3 {
		d.cur[d.x] = c
		d.x++
		d.written++
		return
	}
	d.out.own(d.y).cells[d.x] = c
	d.touched[d.y] = true
	d.x++
	d.written++
}

// writeChar writes one character: a width-2 one also writes its
// continuation.
func (d *decoder) writeChar(text string, w uint8) error {
	if err := d.room(uint64(w), "TEXT cell"); err != nil {
		return err
	}
	d.put(Cell{Text: text, Width: w, Style: d.pen})
	if w == 2 {
		d.put(Cell{Width: 0, Style: d.pen})
	}
	d.last, d.hasLast = Cell{Text: text, Width: w}, true
	return nil
}

// text reads a stream of n bytes (§5.5).
func (d *decoder) text(n int) error {
	if n > len(d.b)-d.pos {
		return d.fail("TEXT of %d bytes truncated", n)
	}
	s := d.b[d.pos : d.pos+n]
	d.pos += n
	for i := 0; i < len(s); {
		b := s[i]
		var err error
		switch {
		case b == streamBlank:
			err = d.writeChar("", 1)
			i++
		case b > streamBlank && b < 0x7f:
			err = d.writeChar(string(s[i:i+1]), 1)
			i++
		case b == streamWidth1, b == streamWidth2:
			d.w = b
			i++
		case b >= 0xc2 && b <= 0xf4:
			r, size := utf8.DecodeRune(s[i:])
			if r == utf8.RuneError && size <= 1 {
				return d.fail("invalid UTF-8 in TEXT")
			}
			cluster := string(s[i : i+size])
			if !ValidCluster(cluster) {
				return d.fail("code point %U outside the allow-list", r)
			}
			err = d.writeChar(cluster, d.w)
			i += size
		case b >= streamCluster && b <= streamShortClusterMax:
			k := int(b) - 2
			i++
			if b == streamCluster {
				if i >= len(s) {
					return d.fail("TEXT ends inside a cluster length")
				}
				k = int(s[i])
				i++
				if k < 2 || k > MaxCluster {
					return d.fail("cluster of %d bytes", k)
				}
			}
			if k > len(s)-i {
				return d.fail("TEXT ends inside a cluster")
			}
			cluster := string(s[i : i+k])
			if !ValidCluster(cluster) {
				return d.fail("cluster %q outside the allow-list", cluster)
			}
			err = d.writeChar(cluster, d.w)
			i += k
		default:
			return d.fail("stream byte %#02x", b)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) posOp() error {
	y, err := d.varint("POS y", uint64(max(d.r-1, 0)))
	if err != nil {
		return err
	}
	x, err := d.varint("POS x", uint64(max(d.c-1, 0)))
	if err != nil {
		return err
	}
	if d.c == 0 {
		return d.fail("POS with no cells")
	}
	d.x, d.y = int(x), int(y)
	return nil
}

func (d *decoder) erase() error {
	n, err := d.varint("ERASE", uint64(d.c-d.x))
	if err != nil {
		return err
	}
	if d.x >= d.c {
		return d.fail("ERASE at column %d past width %d", d.x, d.c)
	}
	if n == 0 {
		n = uint64(d.c - d.x)
	}
	if err := d.room(n, "ERASE"); err != nil {
		return err
	}
	for range n {
		d.put(Cell{Width: 1, Style: d.pen})
	}
	return nil
}

func (d *decoder) erased() error {
	if d.x >= d.c {
		return d.fail("ERASED at column %d past width %d", d.x, d.c)
	}
	extent := (d.c - d.x) + d.c*(d.r-d.y-1)
	if extent > d.budget-d.written {
		return d.fail("ERASED of %d cells over the cells-written budget", extent)
	}
	cell := Cell{Width: 1, Style: d.pen}
	for y := d.y; y < d.r; y++ {
		from := 0
		if y == d.y {
			from = d.x
		}
		cells := d.out.own(y).cells
		for x := from; x < d.c; x++ {
			cells[x] = cell
		}
		d.touched[y] = true
	}
	d.written += extent
	return nil
}

func (d *decoder) repeat() error {
	if !d.hasLast {
		return d.fail("REPEAT with no character before it")
	}
	n, err := d.varint("REPEAT", ^uint64(0))
	if err != nil {
		return err
	}
	w := uint64(d.last.Width)
	if n < 1 || d.x >= d.c || n > uint64(d.c-d.x)/w || n > uint64(d.budget-d.written)/w {
		return d.fail("REPEAT %d of width %d at column %d of %d", n, w, d.x, d.c)
	}
	for range n {
		if err := d.writeChar(d.last.Text, d.last.Width); err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) copyCells() error {
	sy, err := d.varint("COPY sy", ^uint64(0))
	if err != nil {
		return err
	}
	sx, err := d.varint("COPY sx", ^uint64(0))
	if err != nil {
		return err
	}
	n, err := d.varint("COPY n", ^uint64(0))
	if err != nil {
		return err
	}
	if sy >= uint64(d.base.rows) || sx >= uint64(d.base.cols) || n < 1 || n > uint64(d.base.cols)-sx {
		return d.fail("COPY %d cells from (%d, %d) outside the base", n, sx, sy)
	}
	if err := d.room(n, "COPY"); err != nil {
		return err
	}
	src := d.base.lines[sy].cells[sx : sx+n]
	for _, c := range src {
		d.put(c)
	}
	return nil
}

func (d *decoder) color(what string) (Color, error) {
	kind, err := d.byte1(what)
	if err != nil {
		return 0, err
	}
	switch kind {
	case 0:
		return DefaultColor, nil
	case 1:
		i, err := d.byte1(what)
		return Palette(i), err
	case 2:
		if len(d.b)-d.pos < 3 {
			return 0, d.fail("%s: truncated", what)
		}
		c := RGB(d.b[d.pos], d.b[d.pos+1], d.b[d.pos+2])
		d.pos += 3
		return c, nil
	}
	return 0, d.fail("%s: colour kind %d", what, kind)
}

func (d *decoder) penOp() error {
	flags, err := d.byte1("PEN")
	if err != nil {
		return err
	}
	if flags == 0 || flags&0xc0 != 0 {
		return d.fail("PEN flags %#02x", flags)
	}
	pen := d.pen
	if flags&penReset != 0 {
		pen = Style{}
	}
	if flags&penFg != 0 {
		if pen.Fg, err = d.color("PEN fg"); err != nil {
			return err
		}
	}
	if flags&penBg != 0 {
		if pen.Bg, err = d.color("PEN bg"); err != nil {
			return err
		}
	}
	if flags&penUl != 0 {
		if pen.Underline, err = d.color("PEN underline"); err != nil {
			return err
		}
	}
	if flags&penAttrs != 0 {
		a, err := d.varint("PEN attrs", uint64(allAttrs))
		if err != nil {
			return err
		}
		if bitCount(Attrs(a)&underlines) > 1 {
			return d.fail("PEN with %#x: more than one underline", a)
		}
		pen.Attrs = Attrs(a)
	}
	if flags&penLink != 0 {
		if d.phase == 3 {
			return d.fail("PEN sets a link in the history")
		}
		i, err := d.varint("PEN link", uint64(len(d.links)))
		if err != nil {
			return err
		}
		pen.Link = ""
		if i > 0 {
			pen.Link = d.links[i-1]
		}
	}
	d.pen = pen
	return nil
}

func (d *decoder) linkOp() error {
	s, err := d.str("LINK", 1, MaxLink)
	if err != nil {
		return err
	}
	if !ValidLink(s) {
		return d.fail("LINK outside the allow-list")
	}
	if len(d.links) >= MaxLinks || len(s) > MaxLinkBytes-d.linkBytes {
		return d.fail("LINK past %d links or %d bytes", MaxLinks, MaxLinkBytes)
	}
	d.links = append(d.links, s)
	d.linkBytes += len(s)
	return nil
}

func (d *decoder) cursorOp() error {
	if err := d.onceOnly(onceCursor, "cursor op"); err != nil {
		return err
	}
	x, err := d.varint("CURSOR x", uint64(max(d.c-1, 0)))
	if err != nil {
		return err
	}
	y, err := d.varint("CURSOR y", uint64(max(d.r-1, 0)))
	if err != nil {
		return err
	}
	if d.c == 0 {
		return d.fail("CURSOR with no cells")
	}
	d.out.Cursor.X, d.out.Cursor.Y = int(x), int(y)
	return nil
}

func (d *decoder) here() error {
	if err := d.onceOnly(onceCursor, "cursor op"); err != nil {
		return err
	}
	if d.x >= d.c {
		return d.fail("HERE at column %d past width %d", d.x, d.c)
	}
	d.out.Cursor.X, d.out.Cursor.Y = d.x, d.y
	return nil
}

func (d *decoder) curStyle() error {
	b, err := d.byte1("CURSTYLE")
	if err != nil {
		return err
	}
	// An open set (§5.6): bits 3-6 are for a later release and read as
	// 0, and a shape this build does not know reads as the default. A
	// refused diff ends the session, so neither is an error.
	shape := CursorShape(b & 0x07)
	if shape > maxCursorShape {
		shape = 0
	}
	d.out.Cursor.Visible = b&0x80 != 0
	d.out.Cursor.Shape = shape
	return nil
}

func (d *decoder) title() error {
	s, err := d.str("TITLE", 0, MaxTitle)
	if err != nil {
		return err
	}
	if !ValidTitle(s) {
		return d.fail("TITLE outside the allow-list")
	}
	d.out.Title = s
	return nil
}

func (d *decoder) modes() error {
	if len(d.b)-d.pos < 4 {
		return d.fail("MODES: truncated")
	}
	m := d.b[d.pos : d.pos+4]
	d.pos += 4
	if m[0]&0xe0 != 0 || m[1] > byte(MouseAll) || m[2] > byte(MouseSGR) || m[3] > maxKittyFlags {
		return d.fail("MODES % x", m)
	}
	d.out.Modes = Modes{
		AppCursorKeys:  m[0]&0x01 != 0,
		AppKeypad:      m[0]&0x02 != 0,
		BracketedPaste: m[0]&0x04 != 0,
		FocusEvents:    m[0]&0x08 != 0,
		AltScreen:      m[0]&0x10 != 0,
		Mouse:          MouseMode(m[1]),
		MouseEncoding:  MouseEncoding(m[2]),
		KittyKeyboard:  m[3],
	}
	// m4 is optional, and absent from a sender of an older release: then
	// 1007 is set, as before it was carried. Its bits 1-7 are for a later
	// release and read as 0 (versioning.md §8.2, rule 5).
	if d.pos < len(d.b) {
		d.out.Modes.AltScrollOff = d.b[d.pos]&0x01 != 0
		d.pos++
	}
	return nil
}

func (d *decoder) echo() error {
	flags, err := d.byte1("ECHO")
	if err != nil {
		return err
	}
	if flags&^1 != 0 {
		return d.fail("ECHO flags %#02x", flags)
	}
	ack, err := d.varint("ECHO ack", ^uint64(0))
	if err != nil {
		return err
	}
	// ack + ahead must fit: the applied count is never below the ack, and
	// never wraps (screen.md §5.6).
	ahead, err := d.varint("ECHO ahead", ^uint64(0)-ack)
	if err != nil {
		return err
	}
	d.out.EchoOff, d.out.EchoAck, d.out.EchoApplied = flags == 1, ack, ack+ahead
	return nil
}

func (d *decoder) clip() error {
	seq, err := d.varint("CLIP seq", ^uint64(0))
	if err != nil {
		return err
	}
	s, err := d.str("CLIP", 0, MaxClipboard)
	if err != nil {
		return err
	}
	d.out.Clipboard = Clipboard{Seq: seq, Data: []byte(s)}
	return nil
}

func (d *decoder) rebuilt() error {
	seq, err := d.varint("REBUILT seq", ^uint64(0))
	if err != nil {
		return err
	}
	reason, err := d.byte1("REBUILT")
	if err != nil {
		return err
	}
	// An open set (§5.6): a reason of a later release reads as other.
	if reason > byte(RebuiltOther) {
		reason = byte(RebuiltOther)
	}
	d.out.Rebuilt = Rebuilt{Seq: seq, Reason: RebuiltReason(reason)}
	return nil
}

// finish runs the end-of-diff checks (§5.8): G2 and G3 on every row a
// write touched (rows that only moved were fitted from valid rows, which
// keeps both), G5 if the diff defined links, and G7.
func (d *decoder) finish() error {
	d.op = len(d.b)
	for y, t := range d.touched {
		if !t {
			continue
		}
		if err := validRow(d.out.lines[y].cells); err != nil {
			return d.fail("row %d: %v", y, err)
		}
	}
	if len(d.links) > 0 {
		var budget linkBudget
		for _, l := range d.out.lines {
			for _, c := range l.cells {
				if !budget.admit(c.Style.Link) {
					return d.fail("G5: more than %d links or %d bytes of links", MaxLinks, MaxLinkBytes)
				}
			}
		}
	}
	c, r := d.c, d.r
	if d.phase == 3 {
		c, r = d.sc, d.sr
		for i, l := range d.hlines {
			if !d.hwrote[i] {
				continue // a base row, valid as it was
			}
			if err := validRow(l); err != nil {
				return d.fail("history line %d: %v", i, err)
			}
		}
		ws, err := d.historyWraps()
		if err != nil {
			return err
		}
		d.out.History = d.base.History.AddWrapped(d.hseq+uint64(len(d.hlines)), d.hlines, ws)
	} else if len(d.hwraps) > 0 {
		return d.fail("WRAP for %d history lines, but no HIST", len(d.hwraps))
	}
	cur := d.out.Cursor
	if c == 0 {
		if cur.X != 0 || cur.Y != 0 {
			return d.fail("cursor away from (0, 0) on an empty grid")
		}
	} else if cur.X >= c || cur.Y >= r {
		return d.fail("cursor (%d, %d) outside %d x %d", cur.X, cur.Y, c, r)
	}
	// Rows the diff left shared with the base keep the base's owner, which
	// is no longer the grid's; the next write to them copies them, so the
	// base and any clones of it stay as they were.
	return d.mandatory()
}

// historyWraps is how each of this diff's history lines ends: a line
// that HROW copied as its base row did, and one that HLINE wrote as
// WRAP's second field says, which counts HLINE's lines only (§5.6).
func (d *decoder) historyWraps() ([]Wrap, error) {
	var ws []Wrap
	hline, hrow := 0, 0
	for i := range d.hlines {
		var w Wrap
		if d.hwrote[i] {
			w = wrapAt(d.hwraps, hline)
			hline++
		} else {
			w = d.base.Wrap(d.hrows[hrow])
			hrow++
		}
		if w != 0 {
			ws = append(ws, make([]Wrap, i-len(ws))...)
			ws = append(ws, w)
		}
	}
	if len(d.hwraps) > hline {
		return nil, d.fail("WRAP for history line %d, but HIST has %d by HLINE", len(d.hwraps)-1, hline)
	}
	return ws, nil
}

// mandatory checks that the first diff a client receives carries the
// facts the server measures, so that a client never takes a screen
// without them (§5.8, versioning.md §3). A diff that changes nothing,
// such as one of unknown ops only, is not a screen, and needs neither.
// The check is last, because it compares the whole result.
func (d *decoder) mandatory() error {
	if !d.base.fromServer || d.base.cols != 0 {
		return nil
	}
	if d.once&(onceHost|onceRoot) == onceHost|onceRoot || d.out.Equal(d.base) {
		return nil
	}
	if d.once&onceHost == 0 {
		return d.fail("the first screen has no HOST: is the server older than this client?")
	}
	return d.fail("the first screen has no ROOT: is the server older than this client?")
}
