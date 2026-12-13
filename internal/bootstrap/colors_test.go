package bootstrap

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

// sampleColors are a dark theme with two palette entries not known.
func sampleColors() screen.Colors {
	c := screen.Colors{Foreground: screen.RGB(0xd4, 0xd4, 0xd4), Background: screen.RGB(0x1e, 0x1e, 0x1e)}
	for i := range c.Palette {
		c.Palette[i] = screen.RGB(uint8(i*16), uint8(255-i), 0x0f)
	}
	c.Palette[3], c.Palette[15] = screen.DefaultColor, screen.DefaultColor
	return c
}

// The client's colours travel on its line and come back as they went,
// a colour not known as an empty entry (§6.2, G7).
func TestAClientLineCarriesTheClientsColours(t *testing.T) {
	c := sampleClientLine()
	c.Colors = sampleColors()
	line := MarshalClientLine(c)
	want := " colors=d4d4d4,1e1e1e,00ff0f,10fe0f,20fd0f,,40fb0f,50fa0f,60f90f,70f80f,80f70f,90f60f,a0f50f,b0f40f,c0f30f,d0f20f,e0f10f, "
	if !bytes.Contains(line, []byte(want)) {
		t.Fatalf("%q has no %q", line, want)
	}
	got, err := ParseClientLine(line)
	if err != nil || got.Colors != c.Colors {
		t.Fatalf("%q gave %+v, %v", line, got.Colors, err)
	}
}

// A client that knows no colour sends no field, and a line without one
// has no colours known.
func TestAClientThatKnowsNoColourSendsNoColorsField(t *testing.T) {
	c := sampleClientLine()
	c.Colors.Palette[2] = screen.Palette(2) // not RGB: not known
	line := MarshalClientLine(c)
	if bytes.Contains(line, []byte("colors=")) {
		t.Fatalf("%q has a colors field", line)
	}
	got, err := ParseClientLine(line)
	if err != nil || got.Colors.Known() {
		t.Fatalf("%q gave %+v, %v", line, got.Colors, err)
	}
}

// badColors are colors values the shared grammar lets through but §6.2's
// colors is not: each must leave the line as if it had none.
var badColors = []string{
	strings.Repeat(",", 17),                                   // nothing known
	strings.Repeat(",", 16),                                   // 17 entries
	strings.Repeat(",", 18),                                   // 19 entries
	"D4D4D4" + strings.Repeat(",", 17),                        // upper case
	"d4d4d" + strings.Repeat(",", 17),                         // 5 digits
	"d4d4d4d" + strings.Repeat(",", 17),                       // 7 digits
	"g4d4d4" + strings.Repeat(",", 17),                        // not hex
	"#d4d4d4" + strings.Repeat(",", 17),                       // another form
	strings.Repeat("ffffff,", 17) + "ffffff,ffffff",           // too long
	"rgb:ffff/ffff/ffff" + strings.Repeat(",", 17),            // another form
	strings.Repeat("ffffff,", 18) + strings.Repeat("f", 1000), // over the bound
}

// Colours that are not the grammar are dropped, never fatal: the line
// parses as the same line without them, so a later client may send
// another form (§6.2, versioning.md §2).
func TestBadColoursAreDroppedNotFatal(t *testing.T) {
	want := MarshalClientLine(sampleClientLine())
	for _, v := range badColors {
		line := addField(string(want), "colors="+v)
		if len(line) > MaxClientLine {
			continue
		}
		got, err := ParseClientLine([]byte(line))
		if err != nil {
			t.Errorf("colors %q refused the line: %v", v, err)
			continue
		}
		if got.Colors.Known() || !bytes.Equal(MarshalClientLine(got), want) {
			t.Errorf("colors %q gave %+v, which marshals to %q", v, got.Colors, MarshalClientLine(got))
		}
	}
	// A marked colors is a known field with the wrong mark: a malformed
	// line, as for any field.
	c := sampleClientLine()
	c.Colors = sampleColors()
	marked := strings.Replace(string(MarshalClientLine(c)), " colors=", " !colors=", 1)
	if _, err := ParseClientLine([]byte(marked)); err == nil {
		t.Error("accepted a marked colors")
	}
}

// referenceColors is §6.2's colors grammar written out as a regular
// expression, the fuzzer's reference: 18 entries of six lower-case hex
// digits or nothing, not all empty.
var referenceColors = regexp.MustCompile(`^(|[0-9a-f]{6})(,(|[0-9a-f]{6})){17}$`)

// referenceCursor is §6.2's cursor grammar: six lower-case hex digits.
var referenceCursor = regexp.MustCompile(`^[0-9a-f]{6}$`)

// withoutBadColors is the reference's rule for a parsed line: a colors
// field that is not the grammar, or knows no colour, is left out, and so
// is a cursor field that is not its grammar.
func withoutBadColors(line []byte) []byte {
	words := strings.Split(strings.TrimSuffix(string(line), "\n"), " ")
	out := words[:0]
	for _, w := range words {
		if v, ok := strings.CutPrefix(w, "colors="); ok && (!referenceColors.MatchString(v) || v == strings.Repeat(",", 17)) {
			continue
		}
		if v, ok := strings.CutPrefix(w, "cursor="); ok && !referenceCursor.MatchString(v) {
			continue
		}
		out = append(out, w)
	}
	return []byte(strings.Join(out, " ") + "\n")
}

// The client's cursor colour travels in its own optional field, so a
// server that does not know it still takes the colors field
// (versioning.md §2) [D: Dan, 2026-12-13].
func TestAClientLineCarriesTheClientsCursorColour(t *testing.T) {
	c := sampleClientLine()
	c.Colors = sampleColors()
	c.Colors.Cursor = screen.RGB(0xff, 0x80, 0x0a)
	line := MarshalClientLine(c)
	if !bytes.Contains(line, []byte(" cursor=ff800a ")) {
		t.Fatalf("%q has no cursor field", line)
	}
	got, err := ParseClientLine(line)
	if err != nil || got.Colors != c.Colors {
		t.Fatalf("%q gave %+v, %v", line, got.Colors, err)
	}
	c.Colors = screen.Colors{Cursor: screen.RGB(1, 2, 3)}
	line = MarshalClientLine(c)
	if bytes.Contains(line, []byte("colors=")) || !bytes.Contains(line, []byte(" cursor=010203 ")) {
		t.Fatalf("a cursor alone: %q", line)
	}
	c.Colors.Cursor = screen.Palette(3) // not RGB: not known
	if line = MarshalClientLine(c); bytes.Contains(line, []byte("cursor=")) {
		t.Fatalf("a cursor not known: %q", line)
	}
}

// badCursors are cursor values the shared grammar lets through but §6.2's
// cursor is not.
var badCursors = []string{"FF800A", "ff800", "ff800a0", "gg800a", "#ff800a", "ff800a,", "rgb:ffff/8080/0a0a"}

// A cursor that is not the grammar is dropped, never fatal, as colors is.
func TestABadCursorColourIsDroppedNotFatal(t *testing.T) {
	want := MarshalClientLine(sampleClientLine())
	for _, v := range badCursors {
		got, err := ParseClientLine([]byte(addField(string(want), "cursor="+v)))
		if err != nil {
			t.Errorf("cursor %q refused the line: %v", v, err)
			continue
		}
		if got.Colors.Cursor != screen.DefaultColor || !bytes.Equal(MarshalClientLine(got), want) {
			t.Errorf("cursor %q gave %#x, which marshals to %q", v, got.Colors.Cursor, MarshalClientLine(got))
		}
	}
}
