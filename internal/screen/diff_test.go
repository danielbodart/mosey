package screen_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/testkit/screentest"
)

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ascii(g *screen.Grid, x, y int, s string, st screen.Style) {
	for i := range len(s) {
		c := screen.Cell{Text: s[i : i+1], Width: 1, Style: st}
		if s[i] == ' ' {
			c.Text = ""
		}
		g.SetCell(x+i, y, c)
	}
}

// roundTrip checks E1 and E2 for to.Diff(from), and returns the diff.
func roundTrip(t testing.TB, from, to *screen.Grid) []byte {
	t.Helper()
	d := to.Diff(from)
	got := from.Clone()
	if err := got.Apply(d); err != nil {
		t.Fatalf("E1: the diff does not apply: %v\n% x", err, d[:min(len(d), 200)])
	}
	if !got.Equal(to) {
		t.Fatalf("E1: applying the diff gives another grid\n% x", d[:min(len(d), 200)])
	}
	if err := got.Valid(); err != nil {
		t.Fatalf("the result is invalid: %v", err)
	}
	if (len(d) == 0) != to.Equal(from) {
		t.Fatalf("E2: diff of %d bytes, Equal %v", len(d), to.Equal(from))
	}
	if again := to.Diff(from); !bytes.Equal(again, d) {
		t.Fatal("E4: the same inputs gave different bytes")
	}
	return d
}

func base80x24() *screen.Grid {
	g := screen.NewGrid(80, 24)
	g.Cursor.Visible = true
	return g
}

// The examples of docs/spec/screen.md §5.11, byte for byte.

func TestTheEchoOfOneKeyIsTwoBytes(t *testing.T) {
	from := base80x24()
	ascii(from, 0, 0, "$ ls", screen.Style{})
	from.Cursor.X = 4
	from.SetCell(4, 0, screen.Cell{Width: 1})
	from.Cursor.X = 5
	to := from.Clone()
	to.SetCell(5, 0, screen.Cell{Text: "l", Width: 1})
	to.Cursor.X = 6
	if d := roundTrip(t, from, to); !bytes.Equal(d, unhex(t, "80 6C")) {
		t.Fatalf("got % x", d)
	}
}

func TestABackspaceIsFiveBytes(t *testing.T) {
	from := base80x24()
	from.SetCell(5, 0, screen.Cell{Text: "l", Width: 1})
	from.Cursor.X = 6
	to := from.Clone()
	to.SetCell(5, 0, screen.Cell{Width: 1})
	to.Cursor.X = 5
	if d := roundTrip(t, from, to); len(d) > 5 {
		t.Fatalf("got % x, more than the spec's 5 bytes", d)
	}
	// The spec's own bytes decode to the same grid.
	got := from.Clone()
	if err := got.Apply(unhex(t, "45 05 51 48 01")); err != nil || !got.Equal(to) {
		t.Fatalf("the spec's bytes: %v", err)
	}
}

func TestAScrolledLineAndAPromptIsFourteenBytes(t *testing.T) {
	from := base80x24()
	for y := range 24 {
		ascii(from, 0, y, fmt.Sprintf("line %d of output", y), screen.Style{})
	}
	from.Cursor.X, from.Cursor.Y = 17, 23
	to := from.Clone()
	screentest.Scroll(to, 1)
	to.SetCell(0, 23, screen.Cell{Text: "$", Width: 1, Style: screen.Style{Fg: screen.Palette(2), Attrs: screen.Bold}})
	to.Cursor.X = 2
	want := unhex(t, "43 01 45 00 4C 09 01 02 01 00 24 50 02 17")
	if d := roundTrip(t, from, to); !bytes.Equal(d, want) {
		t.Fatalf("got % x\nwant % x", d, want)
	}
}

func TestClearIsFiveBytes(t *testing.T) {
	from := base80x24()
	for y := range 24 {
		ascii(from, 0, y, "some text on the screen", screen.Style{})
	}
	from.Cursor.X, from.Cursor.Y = 7, 12
	to := base80x24()
	if d := roundTrip(t, from, to); !bytes.Equal(d, unhex(t, "44 00 00 51 49")) {
		t.Fatalf("got % x", d)
	}
}

func TestTheFirstFrameFromVersionZero(t *testing.T) {
	to := base80x24()
	ascii(to, 0, 0, "$", screen.Style{})
	to.Cursor.X = 2
	if d := roundTrip(t, screen.NewGrid(0, 0), to); !bytes.Equal(d, unhex(t, "41 50 18 00 24 50 02 00 E0 01 80")) {
		t.Fatalf("got % x", d)
	}
}

func TestWideTextClustersAndLinksDecodeAsTheSpecSays(t *testing.T) {
	g := base80x24()
	if err := g.Apply(unhex(t, "06 02 E6 BC A2 E5 AD 97")); err != nil {
		t.Fatal(err)
	}
	if g.Cell(0, 0) != (screen.Cell{Text: "漢", Width: 2}) || g.Cell(1, 0) != (screen.Cell{}) || g.Cell(2, 0).Text != "字" {
		t.Fatalf("wide: %+v %+v %+v", g.Cell(0, 0), g.Cell(1, 0), g.Cell(2, 0))
	}
	g = base80x24()
	if err := g.Apply(unhex(t, "03 05 65 CC 81")); err != nil || g.Cell(0, 0) != (screen.Cell{Text: "é", Width: 1}) {
		t.Fatalf("cluster: %v %+v", err, g.Cell(0, 0))
	}
	g = base80x24()
	d := append([]byte{0x4d, 19}, "https://example.com"...)
	d = append(d, unhex(t, "4C 10 01 03 64 6F 63 73 4C 10 00 00 21")...)
	if err := g.Apply(d); err != nil {
		t.Fatal(err)
	}
	for x, want := range []string{"https://example.com", "https://example.com", "https://example.com", "https://example.com", ""} {
		if g.Cell(x, 0).Style.Link != want {
			t.Fatalf("cell %d link %q", x, g.Cell(x, 0).Style.Link)
		}
	}
}

// Every strict prefix of an example either fails or gives a valid grid.
func TestPrefixesOfTheExamplesNeverPanic(t *testing.T) {
	for _, ex := range examples(t) {
		for i := range len(ex) {
			g := base80x24()
			before := g.Clone()
			if err := g.Apply(ex[:i]); err != nil {
				if !g.Equal(before) {
					t.Fatalf("a failed prefix % x changed the grid", ex[:i])
				}
				continue
			}
			if err := g.Valid(); err != nil {
				t.Fatalf("prefix % x: %v", ex[:i], err)
			}
		}
	}
}

func examples(t testing.TB) [][]byte {
	link := append([]byte{0x4d, 19}, "https://example.com"...)
	return [][]byte{
		unhex(t, "80 6C"), unhex(t, "45 05 51 48 01"),
		unhex(t, "43 01 45 00 4C 09 01 02 01 00 24 50 02 17"),
		unhex(t, "44 00 00 51 49"), unhex(t, "41 50 18 00 24 50 02 00 E0 01 80"),
		unhex(t, "06 02 E6 BC A2 E5 AD 97"), unhex(t, "03 05 65 CC 81"),
		append(link, unhex(t, "4C 10 01 03 64 6F 63 73 4C 10 00")...),
		cat([]byte{0xe5, 15, 3}, []byte("box"), []byte{5}, []byte("flong"), []byte{4}, []byte("1000"), []byte{0xe6, 14, 13}, []byte("file://h/home")),
	}
}

func uv(v uint64) []byte { return binary.AppendUvarint(nil, v) }

// prop is a property op (screen.md §5.4): the opcode, its body's length
// as a varint, and the body.
func prop(code byte, body ...[]byte) []byte {
	b := cat(body...)
	return cat([]byte{code}, uv(uint64(len(b))), b)
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// sp is a string field (screen.md §5.2): its length as a varint, then
// the bytes.
func sp(parts ...[]byte) []byte {
	b := cat(parts...)
	return cat(uv(uint64(len(b))), b)
}

// invalid is one diff Apply must refuse, applied to a fresh 80 x 24 grid
// with something on it.
func refused(t *testing.T, name string, d []byte) {
	t.Helper()
	g := base80x24()
	ascii(g, 0, 0, "hello", screen.Style{})
	screentest.SetWide(g, 10, 1, "漢", screen.Style{})
	g.Cursor.X = 5
	before := g.Clone()
	err := g.Apply(d)
	if err == nil {
		t.Errorf("%s: % x was accepted", name, d)
		return
	}
	if !errors.Is(err, screen.ErrInvalidDiff) {
		t.Errorf("%s: %v does not wrap ErrInvalidDiff", name, err)
	}
	if !g.Equal(before) {
		t.Errorf("%s: a refused diff changed the grid", name)
	}
}

func TestEachRuleOfTheFormatRefusesWhatBreaksIt(t *testing.T) {
	max64 := ^uint64(0)
	for name, d := range map[string][]byte{
		"SIZE 0 cols":                             {0x41, 0, 5},
		"SIZE past MaxCols":                       cat([]byte{0x41}, uv(screen.MaxCols+1), uv(5)),
		"SIZE past MaxRows":                       cat([]byte{0x41}, uv(5), uv(screen.MaxRows+1)),
		"SIZE not first":                          {0x00, 0x41, 0x41, 10, 10},
		"ROWS after a cell op":                    {0x00, 0x41, 0x42, 0, 0, 1},
		"ROWS overlapping":                        {0x42, 0, 0, 3, 0x42, 2, 5, 1},
		"ROWS source past the base":               {0x42, 0, 24, 1},
		"ROWS n 0":                                {0x42, 0, 0, 0},
		"SCROLL whole screen":                     {0x43, 24},
		"SCROLL 0":                                {0x43, 0},
		"wide in the last column":                 {0x45, 79, 0x01, 0x02, 0xe6, 0xbc, 0xa2},
		"COPY cutting a wide char":                {0x44, 2, 0, 0x4b, 1, 10, 1},
		"REPEAT before any TEXT":                  {0x4a, 1},
		"a link index past the table":             {0x4c, 0x10, 1},
		"a non-minimal varint":                    {0x45, 0x85, 0x00},
		"CURSOR then TEXT+HERE":                   {0x50, 1, 1, 0x80, 'a'},
		"HERE twice":                              {0x51, 0x51},
		"TITLE twice":                             cat(prop(0xe1, []byte{0}), prop(0xe1, []byte{0})),
		"the budget through ERASE 0":              cat(bytes.Repeat([]byte{0x44, 0, 0, 0x48, 0}, 2*24+1)),
		"a stream ending inside a code point":     {0x01, 0xe6, 0xbc},
		"a stream ending inside a cluster":        {0x05, 0x04, 'e', 0xcc},
		"a cluster length byte missing":           {0x00, 0x03},
		"a cluster of one byte":                   {0x02, 0x03, 0x01, 'a'},
		"a control in a cluster":                  {0x03, 0x04, 'a', 0x1b},
		"C1 as a code point":                      {0x01, 0xc2, 0x9b},
		"bidi override in a cell":                 {0x02, 0xe2, 0x80, 0xae},
		"stream byte 0x00":                        {0x00, 0x00},
		"stream byte 0x7f":                        {0x00, 0x7f},
		"stream byte 0xff":                        {0x00, 0xff},
		"TEXT long of 0":                          {0x40, 0x00},
		"TEXT longer than the diff":               {0x05, 'a'},
		"unknown opcode 0x4e":                     {0x4e},
		"reserved scrollback opcode":              {0x60},
		"reserved core opcode 0x52":               {0x52, 0},
		"reserved core opcode 0x5c":               {0x5c, 1, 1},
		"reserved core opcode 0x7f":               {0x7f},
		"an unknown critical property op":         prop(0xd0, []byte("x")),
		"the last critical property opcode":       prop(0xdf),
		"an unknown property op over MaxProperty": cat([]byte{0xf0}, uv(screen.MaxProperty+1), make([]byte, screen.MaxProperty+1)),
		"too many unknown property ops":           bytes.Repeat(prop(0xf0), screen.MaxUnknownProps+1),
		"a property op longer than the diff":      {0xe1, 5, 'a'},
		"a body one past the diff's end":          {0xe0, 1},
		"a property length past 2^63":             cat([]byte{0xf0}, uv(1<<63)),
		"a property op before SIZE":               cat(prop(0xf0), []byte{0x41, 10, 10}),
		"TITLE with C1":                           prop(0xe1, sp([]byte("a\u009bb"))),
		"TITLE with bidi":                         prop(0xe1, sp([]byte("a‮b"))),
		"TITLE over MaxTitle":                     prop(0xe1, sp(bytes.Repeat([]byte("a"), screen.MaxTitle+1))),
		"LINK javascript":                         cat([]byte{0x4d}, uv(13), []byte("javascript:x1")),
		"LINK file":                               cat([]byte{0x4d}, uv(8), []byte("file:///")),
		"LINK over MaxLink":                       cat([]byte{0x4d}, uv(screen.MaxLink+1), []byte("https:"), bytes.Repeat([]byte("x"), screen.MaxLink-5)),
		"CLIP over MaxClipboard":                  prop(0xe3, []byte{1}, sp(make([]byte, screen.MaxClipboard+1))),
		"MODES reserved bits":                     prop(0xc0, []byte{0x20, 0, 0, 0}),
		"MODES mouse 4":                           prop(0xc0, []byte{0, 4, 0, 0}),
		"MODES kitty 32":                          prop(0xc0, []byte{0, 0, 0, 32}),
		"ECHO reserved bits":                      prop(0xc1, []byte{0x02, 0, 0}),
		"ECHO without ahead":                      prop(0xc1, []byte{0x00, 0}),
		"ECHO applied past uint64":                prop(0xc1, []byte{0x00}, uv(^uint64(0)), uv(1)),
		"CONSUMED twice":                          cat(prop(0xc2, []byte{1}), prop(0xc2, []byte{2})),
		"CONTAINER name with C1":                  prop(0xe5, sp([]byte("a\u009cb")), []byte{0, 0}),
		"CONTAINER name with a newline":           prop(0xe5, sp([]byte("a\nb")), []byte{0, 0}),
		"CONTAINER runtime with bidi":             prop(0xe5, []byte{0}, sp([]byte("a\u202eb")), []byte{0}),
		"CONTAINER name over the bound":           prop(0xe5, sp(bytes.Repeat([]byte("a"), screen.MaxContainerValue+1)), []byte{0, 0}),
		"CONTAINER uid with a leading zero":       prop(0xe5, []byte{0, 0}, sp([]byte("01"))),
		"CONTAINER uid past 2^32 - 1":             prop(0xe5, []byte{0, 0}, sp([]byte("4294967296"))),
		"CONTAINER uid over 10 bytes":             prop(0xe5, []byte{0, 0}, sp([]byte("10000000000"))),
		"CONTAINER truncated":                     prop(0xe5, []byte{0}),
		"CONTAINER twice":                         cat(prop(0xe5, []byte{0, 0, 0}), prop(0xe5, []byte{0, 0, 0})),
		"CWD http":                                prop(0xe6, sp([]byte("http://h/"))),
		"CWD with an encoded ESC":                 prop(0xe6, sp([]byte("file://h/%1B"))),
		"CWD with a space":                        prop(0xe6, sp([]byte("file://h/ a"))),
		"CWD over MaxCwd":                         prop(0xe6, sp([]byte("file://h/"), bytes.Repeat([]byte("x"), screen.MaxCwd-8))),
		"CWD twice":                               cat(prop(0xe6, []byte{0}), prop(0xe6, []byte{0})),
		"ROOT 2":                                  prop(0xe7, []byte{2}),
		"ROOT 0xff":                               prop(0xe7, []byte{0xff}),
		"ROOT truncated":                          prop(0xe7),
		"ROOT twice":                              cat(prop(0xe7, []byte{1}), prop(0xe7, []byte{1})),
		"FARREMOTE with C1":                       prop(0xe8, sp([]byte("a\u009cb"))),
		"FARREMOTE with a newline":                prop(0xe8, sp([]byte("a\nb"))),
		"FARREMOTE with bidi":                     prop(0xe8, sp([]byte("a\u202eb"))),
		"FARREMOTE not UTF-8":                     prop(0xe8, sp([]byte{'a', 0xff})),
		"FARREMOTE over the bound":                prop(0xe8, sp(bytes.Repeat([]byte("a"), screen.MaxContainerValue+1))),
		"FARREMOTE twice":                         cat(prop(0xe8, sp([]byte("a"))), prop(0xe8, sp([]byte("b")))),
		"HOME relative":                           prop(0xe9, sp([]byte("home/dan"))),
		"HOME with C1":                            prop(0xe9, sp([]byte("/a\u009cb"))),
		"HOME with a newline":                     prop(0xe9, sp([]byte("/a\nb"))),
		"HOME with bidi":                          prop(0xe9, sp([]byte("/a\u202eb"))),
		"HOME not UTF-8":                          prop(0xe9, sp([]byte{'/', 0xff})),
		"HOME over the bound":                     prop(0xe9, sp(append([]byte("/"), bytes.Repeat([]byte("a"), screen.MaxCwd)...))),
		"HOME twice":                              cat(prop(0xe9, sp([]byte("/a"))), prop(0xe9, sp([]byte("/b")))),
		"HOST empty":                              prop(0xea, []byte{0}),
		"HOST with a space":                       prop(0xea, sp([]byte("a b"))),
		"HOST not ASCII":                          prop(0xea, sp([]byte("漢"))),
		"HOST with a short escape":                prop(0xea, sp([]byte("a%4"))),
		"HOST over the bound":                     prop(0xea, sp(bytes.Repeat([]byte("a"), screen.MaxHost+1))),
		"HOST twice":                              cat(prop(0xea, sp([]byte("a"))), prop(0xea, sp([]byte("b")))),
		"PEN no flags":                            {0x4c, 0x00},
		"PEN reserved flag":                       {0x4c, 0x40},
		"PEN colour kind 3":                       {0x4c, 0x01, 0x03},
		"PEN attrs above 9":                       cat([]byte{0x4c, 0x08}, uv(1<<10)),
		"PEN two underlines":                      cat([]byte{0x4c, 0x08}, uv(uint64(screen.Underlined|screen.CurlyUnderline))),
		"CURSOR outside":                          {0x50, 80, 0},
		"POS outside":                             {0x44, 24, 0},
		"NEXT past the last row":                  {0x44, 23, 0, 0x46},
		"SKIP 0":                                  {0x47, 0},
		"SKIP past the edge":                      {0x45, 70, 0x47, 11},
		"HERE past the edge":                      {0x45, 79, 0x00, 'a', 0x51},
		"truncated colour":                        {0x4c, 0x01, 0x02, 1, 2},
		"truncated MODES":                         prop(0xc0, []byte{0, 0}),
		"a varint of eleven bytes":                cat([]byte{0x45}, bytes.Repeat([]byte{0x80}, 10), []byte{1}),
		// Overflow probes (§10): values near 2^64 refused, not wrapped.
		"ROWS n 2^64-1":           {0x42, 0, 0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01},
		"ROWS dst 2^64-1":         cat([]byte{0x42}, uv(max64), uv(0), uv(1)),
		"ROWS n 2^64-dst":         cat([]byte{0x42}, uv(3), uv(0), uv(max64-2)),
		"ROWS n 2^64-src":         cat([]byte{0x42}, uv(0), uv(3), uv(max64-2)),
		"ROWS n 2^63":             cat([]byte{0x42}, uv(0), uv(0), uv(1<<63)),
		"SKIP 2^64-1":             cat([]byte{0x47}, uv(max64)),
		"SKIP 2^64-x":             cat([]byte{0x45, 5, 0x47}, uv(max64-4)),
		"SKIP 2^63":               cat([]byte{0x47}, uv(1<<63)),
		"ERASE 2^64-1":            cat([]byte{0x48}, uv(max64)),
		"ERASE 2^64-x":            cat([]byte{0x45, 5, 0x48}, uv(max64-4)),
		"ERASE 2^63":              cat([]byte{0x48}, uv(1<<63)),
		"REPEAT 2^64-1":           cat([]byte{0x00, 'a', 0x4a}, uv(max64)),
		"REPEAT 2^64-x":           cat([]byte{0x00, 'a', 0x4a}, uv(max64-5)),
		"REPEAT 2^63":             cat([]byte{0x00, 'a', 0x4a}, uv(1<<63)),
		"REPEAT wide 2^63":        cat([]byte{0x03, 0x02, 0xe6, 0xbc, 0xa2, 0x4a}, uv(1<<63)),
		"REPEAT wide 2^64-1":      cat([]byte{0x03, 0x02, 0xe6, 0xbc, 0xa2, 0x4a}, uv(max64)),
		"COPY n 2^64-1":           cat([]byte{0x4b}, uv(0), uv(0), uv(max64)),
		"COPY n 2^64-sx":          cat([]byte{0x4b}, uv(0), uv(3), uv(max64-2)),
		"COPY sx 2^64-1":          cat([]byte{0x4b}, uv(0), uv(max64), uv(1)),
		"COPY sy 2^64-1":          cat([]byte{0x4b}, uv(max64), uv(0), uv(1)),
		"COPY n 2^63":             cat([]byte{0x4b}, uv(0), uv(0), uv(1<<63)),
		"COPY n 2^64-x":           cat([]byte{0x45, 5, 0x4b}, uv(0), uv(0), uv(max64-4)),
		"TEXT long length 2^64-1": cat([]byte{0x40}, uv(max64), []byte("a")),
		"TITLE length 2^64-1":     cat([]byte{0xe1}, uv(max64)),
		"LINK length 2^63":        cat([]byte{0x4d}, uv(1<<63)),
		"PEN link 2^64-1":         cat([]byte{0x4c, 0x10}, uv(max64)),
	} {
		refused(t, name, d)
	}
}

func TestTheBudgetIsCheckedBeforeTheOpWrites(t *testing.T) {
	// 2 x 2: a budget of 8 cells. ERASED from (0, 0) writes 4, twice is 8,
	// a third must be refused before it writes anything.
	g := screen.NewGrid(2, 2)
	d := []byte{0x49, 0x49}
	if err := g.Apply(d); err != nil {
		t.Fatal(err)
	}
	if err := g.Apply([]byte{0x49, 0x49, 0x49}); err == nil {
		t.Fatal("a third ERASED went past the budget")
	}
	if err := g.Apply([]byte{0x49, 0x49, 0x00, 'a', 0x4a, 1}); err == nil {
		t.Fatal("REPEAT went past the budget")
	}
}

func TestAnOversizedDiffIsRefusedUnread(t *testing.T) {
	g := base80x24()
	if err := g.Apply(make([]byte, screen.MaxDiff+1)); !errors.Is(err, screen.ErrInvalidDiff) {
		t.Fatalf("got %v", err)
	}
}

func TestAnErrorSaysWhatAndWhere(t *testing.T) {
	g := base80x24()
	err := g.Apply([]byte{0x45, 75, 0x05, 'a', 'b', 'c', 'd', 'e', 'f'})
	if err == nil || !strings.Contains(err.Error(), "column 80 past width 80") || !strings.Contains(err.Error(), "offset 2") {
		t.Fatalf("got %v", err)
	}
}

func TestRowsNotNamedByAMoveStartBlank(t *testing.T) {
	g := base80x24()
	for y := range 24 {
		ascii(g, 0, y, fmt.Sprintf("row %d", y), screen.Style{})
	}
	// Keep the status line where it is; scroll rows 0..22 by 2.
	if err := g.Apply(cat([]byte{0x42, 0, 2, 21, 0x42, 23, 23, 1})); err != nil {
		t.Fatal(err)
	}
	for y, want := range map[int]string{0: "r", 20: "r", 21: "", 22: "", 23: "r"} {
		if g.Cell(0, y).Text != want {
			t.Fatalf("row %d starts %q", y, g.Cell(0, y).Text)
		}
	}
	if g.Cell(4, 0).Text != "2" || g.Cell(4, 23).Text != "2" || g.Cell(5, 23).Text != "3" {
		t.Fatal("rows came from the wrong place")
	}
}

func TestCopyMovesCellsFromTheBase(t *testing.T) {
	g := base80x24()
	ascii(g, 0, 0, "abcdef", screen.Style{Attrs: screen.Italic})
	// Delete "c" as DCH would: copy "def" left over it, then blank the end.
	if err := g.Apply([]byte{0x44, 0, 2, 0x4b, 0, 3, 3, 0x48, 1}); err != nil {
		t.Fatal(err)
	}
	var row strings.Builder
	for x := range 6 {
		row.WriteString(g.Cell(x, 0).Text)
	}
	if row.String() != "abdef" || g.Cell(2, 0).Style.Attrs != screen.Italic {
		t.Fatalf("got %q", row.String())
	}
}

func TestSizeKeepsTheBaseAndClampsTheWritePosition(t *testing.T) {
	g := base80x24()
	ascii(g, 0, 0, "hello", screen.Style{})
	g.Cursor.X, g.Cursor.Y = 79, 23
	// SIZE 40 10, then HERE: the write position is the clamped cursor.
	if err := g.Apply([]byte{0x41, 40, 10, 0x51}); err != nil {
		t.Fatal(err)
	}
	if c, r := g.Size(); c != 40 || r != 10 || g.Cursor.X != 39 || g.Cursor.Y != 9 || g.Cell(4, 0).Text != "o" {
		t.Fatalf("%d x %d, cursor %+v", c, r, g.Cursor)
	}
}

func TestAnEmptyDiffIsTheIdentity(t *testing.T) {
	g := base80x24()
	before := g.Clone()
	if err := g.Apply(nil); err != nil || !g.Equal(before) {
		t.Fatal(err)
	}
}

func TestStateOpsRoundTrip(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Title = "漢字 — vim"
	to.Modes = screen.Modes{AppCursorKeys: true, AppKeypad: true, BracketedPaste: true, FocusEvents: true, AltScreen: true, Mouse: screen.MouseAll, MouseEncoding: screen.MouseSGR, KittyKeyboard: 31, AltScrollOff: true}
	to.EchoOff, to.EchoAck, to.EchoApplied, to.InputConsumed = true, 1<<40, 1<<40+3, 1<<50
	to.Bell = 7
	to.Clipboard = screen.Clipboard{Seq: 3, Data: []byte("\x1b]52;c;?\x07")}
	to.Rebuilt = screen.Rebuilt{Seq: 2, Reason: screen.RebuiltMemory}
	to.Cursor.Shape = 6
	to.Container = screen.Container{Name: "frisket · a;b\\c", Runtime: "flong", UID: "4294967295"}
	to.Cwd = "file://host/home/dan/%E6%BC%A2"
	to.Root = true
	to.FarRemote = "dan@blade · a;b\\c"
	to.Home = "/home/dan smith/漢"
	to.Host = "dan-blade%20x"
	roundTrip(t, from, to)
	// A mark cleared is a mark of three empty values; the directory too.
	cleared := to.Clone()
	cleared.Container, cleared.Cwd, cleared.Root, cleared.FarRemote, cleared.Home = screen.Container{}, "", false, "", ""
	roundTrip(t, to, cleared)
	// A clipboard of exactly MaxClipboard passes; the empty write clears.
	to2 := to.Clone()
	to2.Clipboard = screen.Clipboard{Seq: 4, Data: make([]byte, screen.MaxClipboard)}
	roundTrip(t, to, to2)
	to3 := to2.Clone()
	to3.Clipboard = screen.Clipboard{Seq: 5}
	roundTrip(t, to2, to3)
}

// §5.11 example 9: flong's mark and a directory, in exact bytes both ways,
// and the clear in 5 bytes.
func TestAContainerMarkAndADirectoryAreTheSpecsBytes(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Container = screen.Container{Name: "box", Runtime: "flong", UID: "1000"}
	to.Cwd = "file://h/home"
	want := examples(t)[8]
	if d := to.Diff(from); !bytes.Equal(d, want) {
		t.Fatalf("Diff = % x, want % x", d, want)
	}
	g := from.Clone()
	if err := g.Apply(want); err != nil || !g.Equal(to) {
		t.Fatalf("Apply: %v, container %+v, cwd %q", err, g.Container, g.Cwd)
	}
	cleared := to.Clone()
	cleared.Container = screen.Container{}
	if d := cleared.Diff(to); !bytes.Equal(d, []byte{0xe5, 3, 0, 0, 0}) {
		t.Fatalf("the clear is % x", d)
	}
}

// §5.11 example 10: ROOT is a one-byte body after its opcode and length,
// 1 to set and 0 to clear, and the grid's Root is the only field it
// changes. A tail after the byte is skipped.
func TestRootIsTheSpecsThreeBytesEachWay(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Root = true
	if d := to.Diff(from); !bytes.Equal(d, []byte{0xe7, 0x01, 0x01}) {
		t.Fatalf("setting Root is % x", d)
	}
	if d := from.Diff(to); !bytes.Equal(d, []byte{0xe7, 0x01, 0x00}) {
		t.Fatalf("clearing Root is % x", d)
	}
	g := from.Clone()
	if err := g.Apply([]byte{0xe7, 0x01, 0x01}); err != nil || !g.Equal(to) {
		t.Fatalf("Apply: %v, Root %v", err, g.Root)
	}
	g = from.Clone()
	if err := g.Apply([]byte{0xe7, 0x02, 0x01, 0x00}); err != nil || !g.Equal(to) {
		t.Fatalf("ROOT with a tail: %v, Root %v", err, g.Root)
	}
}

// §5.11 example 12 (versioning.md §8): a field of a later release after
// the fields this decoder knows is skipped, in every property op, and a
// value of an open set that it does not know reads as "unknown". A
// refused diff ends the session, so neither is an error. A spare value
// of a critical field still is.
func TestAFieldOrAValueFromALaterReleaseIsSkippedNotRefused(t *testing.T) {
	from := base80x24()
	for name, c := range map[string]struct {
		d    []byte
		want func(*screen.Grid)
	}{
		"BELL with a tail":          {unhex(t, "E2 03 07 AA BB"), func(g *screen.Grid) { g.Bell = 7 }},
		"MODES with a tail":         {unhex(t, "C0 06 04 00 00 00 00 09"), func(g *screen.Grid) { g.Modes.BracketedPaste = true }},
		"MODES m4 later bits":       {unhex(t, "C0 05 00 00 00 00 FF"), func(g *screen.Grid) { g.Modes.AltScrollOff = true }},
		"ECHO with a tail":          {unhex(t, "C1 04 01 05 00 FF"), func(g *screen.Grid) { g.EchoOff, g.EchoAck, g.EchoApplied = true, 5, 5 }},
		"CONSUMED with a tail":      {unhex(t, "C2 02 09 00"), func(g *screen.Grid) { g.InputConsumed = 9 }},
		"TITLE with a tail":         {cat([]byte{0xe1, 4, 2}, []byte("hi"), []byte{1}), func(g *screen.Grid) { g.Title = "hi" }},
		"CURSTYLE shape 7":          {unhex(t, "E0 01 87"), func(g *screen.Grid) { g.Cursor.Visible, g.Cursor.Shape = true, 0 }},
		"CURSTYLE reserved bits":    {unhex(t, "E0 01 0B"), func(g *screen.Grid) { g.Cursor.Visible, g.Cursor.Shape = false, 3 }},
		"REBUILT reason 4 is other": {unhex(t, "E4 02 01 04"), func(g *screen.Grid) { g.Rebuilt = screen.Rebuilt{Seq: 1, Reason: screen.RebuiltOther} }},
	} {
		want := from.Clone()
		c.want(want)
		g := from.Clone()
		if err := g.Apply(c.d); err != nil || !g.Equal(want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	refused(t, "MODES bit 5 of m0", unhex(t, "C0 04 20 00 00 00"))
	refused(t, "ECHO flags bit 1", unhex(t, "C1 03 02 00 00"))
}

// §5.11 example 17 (mode 1007, Dan, 2026-12-27): MODES ends with m4,
// an optional byte whose bit 0 is 1007 reset. The encoder writes it only
// when it is not 0. A MODES of four bytes, from this encoder or a sender
// of an older release, has no m4, and 1007 is set: the window keeps the
// wheel's keys as before. A present m4 of 0 reads the same.
func TestAlternateScrollIsAnOptionalFifthByteOfModes(t *testing.T) {
	from := base80x24()
	off := from.Clone()
	off.Modes.AltScrollOff = true
	if d := off.Diff(from); !bytes.Equal(d, unhex(t, "C0 05 00 00 00 00 01")) {
		t.Fatalf("1007 reset is % x", d)
	}
	on := off.Clone()
	on.Modes = screen.Modes{BracketedPaste: true}
	if d := on.Diff(off); !bytes.Equal(d, unhex(t, "C0 04 04 00 00 00")) {
		t.Fatalf("1007 set again is % x", d)
	}
	g := off.Clone()
	if err := g.Apply(unhex(t, "C0 05 04 00 00 00 00")); err != nil || !g.Equal(on) {
		t.Fatalf("a MODES with an m4 of 0: %v, %+v", err, g.Modes)
	}
}

// §5.11 example 13: FARREMOTE is the host as a string, and the clear is
// an empty string. Its opcode is in the range a receiver may ignore, so a
// client from before it draws the same screen without the far side's
// mark: here a decoder that skips it stands in for that client.
func TestTheFarSidesRemoteMarkIsTheSpecsBytesAndMayBeIgnored(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.FarRemote = "dan-desktop"
	want := cat([]byte{0xe8, 12, 11}, []byte("dan-desktop"))
	if d := to.Diff(from); !bytes.Equal(d, want) {
		t.Fatalf("setting FarRemote is % x", d)
	}
	if d := from.Diff(to); !bytes.Equal(d, []byte{0xe8, 0x01, 0x00}) {
		t.Fatalf("clearing FarRemote is % x", d)
	}
	g := from.Clone()
	if err := g.Apply(want); err != nil || !g.Equal(to) {
		t.Fatalf("Apply: %v, FarRemote %q", err, g.FarRemote)
	}
	if want[0]&0x20 == 0 {
		t.Fatalf("FARREMOTE %#02x is marked critical", want[0])
	}
	// The same op under an opcode this decoder does not know, as an older
	// one does not know 0xE8, is skipped and changes nothing.
	unknown := cat([]byte{0xf8}, want[1:])
	g = from.Clone()
	if err := g.Apply(unknown); err != nil || !g.Equal(from) {
		t.Fatalf("an older client's view: %v", err)
	}
}

// FARROOT is one byte, 0 or 1, under an opcode a receiver may ignore:
// a client from before it shows a nested root shell as remote, which is
// how it showed before (docs/spec/screen.md §5.6).
func TestTheFarSidesRootClaimIsOneByteAndMayBeIgnored(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.FarRoot = true
	want := []byte{0xec, 0x01, 0x01}
	if d := to.Diff(from); !bytes.Equal(d, want) {
		t.Fatalf("setting FarRoot is % x", d)
	}
	if d := from.Diff(to); !bytes.Equal(d, []byte{0xec, 0x01, 0x00}) {
		t.Fatalf("clearing FarRoot is % x", d)
	}
	g := from.Clone()
	if err := g.Apply(want); err != nil || !g.Equal(to) || g.Root {
		t.Fatalf("Apply: %v, FarRoot %v, Root %v", err, g.FarRoot, g.Root)
	}
	g = from.Clone()
	if err := g.Apply([]byte{0xec, 0x01, 0x02}); err == nil || !g.Equal(from) {
		t.Fatalf("FARROOT 2 was taken: %v", err)
	}
	unknown := cat([]byte{0xf8}, want[1:])
	g = from.Clone()
	if err := g.Apply(unknown); err != nil || !g.Equal(from) {
		t.Fatalf("an older client's view: %v", err)
	}
}

// §5.11 example 14: HOME is the home as a string, the clear is an empty
// string, and a relative home is refused. Its opcode is in the range
// a receiver may ignore, so a client from before it draws the same screen
// and shows the directory in full: a decoder that skips the same op under
// an opcode it does not know stands in for that client.
func TestTheFarHomeIsTheSpecsBytesAndMayBeIgnored(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Home = "/home/dan"
	want := cat([]byte{0xe9, 10, 9}, []byte("/home/dan"))
	if d := to.Diff(from); !bytes.Equal(d, want) {
		t.Fatalf("setting Home is % x", d)
	}
	if d := from.Diff(to); !bytes.Equal(d, []byte{0xe9, 0x01, 0x00}) {
		t.Fatalf("clearing Home is % x", d)
	}
	g := from.Clone()
	if err := g.Apply(want); err != nil || !g.Equal(to) {
		t.Fatalf("Apply: %v, Home %q", err, g.Home)
	}
	g = from.Clone()
	if err := g.Apply(cat([]byte{0xe9, 4, 3}, []byte("a/b"))); err == nil || !g.Equal(from) {
		t.Fatalf("a relative home: %v, Home %q", err, g.Home)
	}
	if want[0]&0x20 == 0 {
		t.Fatalf("HOME %#02x is marked critical", want[0])
	}
	for _, op := range [][]byte{want, {0xe9, 0x01, 0x00}, cat([]byte{0xe9, 4, 3}, []byte("a/b"))} {
		unknown := cat([]byte{0xf9}, op[1:])
		g = from.Clone()
		if err := g.Apply(unknown); err != nil || !g.Equal(from) {
			t.Fatalf("an older client's view of % x: %v", op, err)
		}
	}
}

// §5.11 example 15: HOST is the server's host name as a string. An
// empty, a spaced or a control host is refused. The opcode may be
// ignored, as HOME's may: it says where the session is, and it is not an
// instruction (versioning.md §3).
func TestTheServersHostIsTheSpecsBytes(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.Host = "dan-blade"
	want := cat([]byte{0xea, 10, 9}, []byte("dan-blade"))
	if d := to.Diff(from); !bytes.Equal(d, want) {
		t.Fatalf("setting Host is % x", d)
	}
	g := from.Clone()
	if err := g.Apply(want); err != nil || !g.Equal(to) {
		t.Fatalf("Apply: %v, Host %q", err, g.Host)
	}
	for _, bad := range [][]byte{{0xea, 1, 0}, cat([]byte{0xea, 4, 3}, []byte("a b")), cat([]byte{0xea, 4, 3}, []byte("a\x1bb")), cat([]byte{0xea, 3, 2}, []byte("%4"))} {
		g = from.Clone()
		if err := g.Apply(bad); err == nil || !g.Equal(from) {
			t.Fatalf("% x: %v, Host %q", bad, err, g.Host)
		}
	}
	if want[0]&0x20 == 0 {
		t.Fatalf("HOST %#02x is marked critical", want[0])
	}
}

// ROOT and HOST are mandatory in the first diff a client receives
// (§5.8): a server that does not send them, or a far side that removes
// them, ends the session at once, so the client never draws a screen
// without knowing where it is. ROOT goes even as 0, so a client knows
// that root was measured and is not just missing. emu's screens start
// from NewGrid(0, 0), where the rule does not apply.
func TestAClientRefusesAFirstScreenWithoutRootOrHost(t *testing.T) {
	to := base80x24()
	to.Host = "dan-blade"
	d := to.Diff(screen.NewGrid(0, 0))
	if !bytes.Contains(d, []byte{0xe7, 0x01, 0x00}) {
		t.Fatalf("the first diff has no ROOT of 0: % x", d)
	}
	g := screen.FromServer()
	if err := g.Apply(d); err != nil || !g.Equal(to) {
		t.Fatalf("a first screen with both: %v", err)
	}
	// The next diff from that screen needs neither.
	next := to.Clone()
	next.Title = "vim"
	if err := g.Apply(next.Diff(to)); err != nil {
		t.Fatalf("a later diff: %v", err)
	}
	for name, fact := range map[string][]byte{"ROOT": {0xe7, 0x01, 0x00}, "HOST": cat([]byte{0xea, 10, 9}, []byte("dan-blade"))} {
		without := bytes.Replace(d, fact, nil, 1)
		g := screen.FromServer()
		err := g.Apply(without)
		if err == nil || !strings.Contains(err.Error(), "no "+name) || !g.Equal(screen.FromServer()) {
			t.Fatalf("a first screen without %s: %v", name, err)
		}
		if err := screen.NewGrid(0, 0).Apply(without); err != nil {
			t.Fatalf("emu's first screen without %s: %v", name, err)
		}
	}
	// A title alone changes version 0, so it needs both. Unknown ops
	// alone change nothing: they are no screen, and need neither.
	if err := screen.FromServer().Apply(prop(0xe1, sp([]byte("t")))); err == nil {
		t.Fatal("a first screen of a title alone was taken")
	}
	if err := screen.FromServer().Apply(prop(0xf0, []byte("t"))); err != nil {
		t.Fatalf("a first diff of an unknown op: %v", err)
	}
}

func TestAWorstCaseFullScreenStaysWithinMaxDiffAndTheBudget(t *testing.T) {
	to := screen.NewGrid(screen.MaxCols, screen.MaxRows)
	cluster := strings.Repeat("á", 21) // 63 bytes
	for y := range screen.MaxRows {
		for x := range screen.MaxCols {
			to.SetCell(x, y, screen.Cell{Text: cluster, Width: 1, Style: screen.Style{
				Fg: screen.RGB(byte(x), byte(y), 1), Bg: screen.RGB(1, byte(x), byte(y)), Underline: screen.RGB(byte(y), 1, byte(x)),
				Attrs: screen.Attrs(x%512) &^ (screen.DoubleUnderline | screen.CurlyUnderline),
			}})
		}
	}
	d := roundTrip(t, screen.NewGrid(0, 0), to)
	if len(d) > screen.MaxDiff {
		t.Fatalf("%d bytes", len(d))
	}
	t.Logf("worst-case style churn at the clamp: %d bytes", len(d))
}

func TestRoundTripsOfGeneratedGrids(t *testing.T) {
	for i := range 3000 {
		s := screentest.Seeded(uint64(i))
		a := s.Grid(14, 7)
		b := s.Next(a, 14, 7)
		roundTrip(t, a, b)
		roundTrip(t, screen.NewGrid(0, 0), b)
		roundTrip(t, b, b)
	}
}

// A property op of a later release is stepped over when its opcode says it
// may be, wherever a property op may stand, and the diff applies as if it
// were not there; one marked critical refuses the diff (screen.md §5.4,
// §5.11 example 11, versioning.md §7).
func TestAPropertyOpFromALaterReleaseIsSkippedUnlessCritical(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	ascii(to, 0, 0, "hi", screen.Style{})
	to.Cursor.X = 2
	to.Title, to.Root = "work", true
	d := roundTrip(t, from, to)
	for _, at := range []int{0, len(d)} {
		for _, op := range [][]byte{unhex(t, "F0 03 61 62 63"), unhex(t, "FF 00"), prop(0xf8, make([]byte, screen.MaxProperty))} {
			g := from.Clone()
			if err := g.Apply(cat(d[:at], op, d[at:])); err != nil || !g.Equal(to) {
				t.Errorf("% x at %d: %v", op[:2], at, err)
			}
		}
		g := from.Clone()
		if err := g.Apply(cat(d[:at], unhex(t, "D0 03 61 62 63"), d[at:])); err == nil || !g.Equal(from) {
			t.Errorf("a critical one at %d: %v", at, err)
		}
	}
	// A property op neither ends phase 1 nor needs it ended: a row move
	// after one is still a row move.
	g := from.Clone()
	if err := g.Apply(cat(prop(0xf0), []byte{0x43, 0x01}, prop(0xe2, []byte{1}), []byte{0x42, 23, 23, 1})); err != nil || g.Bell != 1 {
		t.Errorf("row moves around property ops: %v", err)
	}
	// MaxUnknownProps of them are skipped; one more is refused.
	g = from.Clone()
	if err := g.Apply(bytes.Repeat(prop(0xf0), screen.MaxUnknownProps)); err != nil || !g.Equal(from) {
		t.Errorf("%d unknown property ops: %v", screen.MaxUnknownProps, err)
	}
}

func TestTheAppliedCountCostsOneByteInTheUsualCase(t *testing.T) {
	from := base80x24()
	to := from.Clone()
	to.EchoAck, to.EchoApplied = 300, 300
	if d := roundTrip(t, from, to); !bytes.Equal(d, unhex(t, "C1 04 00 AC 02 00")) {
		t.Fatalf("got % x", d)
	}
	to2 := to.Clone()
	to2.EchoApplied = 302
	if d := roundTrip(t, to, to2); !bytes.Equal(d, unhex(t, "C1 04 00 AC 02 02")) {
		t.Fatalf("got % x", d)
	}
}
