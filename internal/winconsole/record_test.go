package winconsole

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// key is a key record as the console makes it.
func key(down bool, char uint16, repeat uint16, vk uint16, ctrl uint32) Record {
	r := Record{Type: KeyEvent}
	if down {
		binary.LittleEndian.PutUint32(r.Data[offKeyDown:], 1)
	}
	binary.LittleEndian.PutUint16(r.Data[offRepeat:], repeat)
	binary.LittleEndian.PutUint16(r.Data[offVirtualKey:], vk)
	binary.LittleEndian.PutUint16(r.Data[offChar:], char)
	binary.LittleEndian.PutUint32(r.Data[offControlKeys:], ctrl)
	return r
}

func down(char uint16) Record { return key(true, char, 1, 0, 0) }

// encode is the records a console gives when s is typed: a key-down and
// a key-up for each UTF-16 unit, and Ctrl+Space for NUL.
func encode(s string) []Record {
	var recs []Record
	for _, u := range utf16.Encode([]rune(s)) {
		if u == 0 {
			recs = append(recs, key(true, 0, 1, vkSpace, 0x0008), key(false, 0, 1, vkSpace, 0x0008))
			continue
		}
		recs = append(recs, down(u), key(false, u, 1, 0, 0))
	}
	return recs
}

func decode(recs ...Record) (string, bool) {
	var d Decoder
	out, resized := d.Append(nil, recs)
	return string(out), resized
}

func TestARecordIsTwentyBytesAsInputRecordIs(t *testing.T) {
	if n := unsafe.Sizeof(Record{}); n != 20 {
		t.Fatalf("Record is %d bytes", n)
	}
	if off := unsafe.Offsetof(Record{}.Data); off != 4 {
		t.Fatalf("the union is at %d", off)
	}
}

func TestKeyDownGivesItsCharacterAndKeyUpNothing(t *testing.T) {
	if got, _ := decode(down('a'), key(false, 'a', 1, 0, 0), down('é')); got != "aé" {
		t.Fatalf("%q", got)
	}
	if got, _ := decode(key(false, 'x', 1, 0, 0)); got != "" {
		t.Fatalf("key-up gave %q", got)
	}
}

func TestASurrogatePairSplitBetweenTwoCallsIsJoined(t *testing.T) {
	pair := utf16.Encode([]rune("😀"))
	var d Decoder
	out, _ := d.Append(nil, []Record{down(pair[0])})
	if len(out) != 0 {
		t.Fatalf("the high half alone gave %q", out)
	}
	out, _ = d.Append(out, []Record{down(pair[1])})
	if string(out) != "😀" {
		t.Fatalf("%q", out)
	}
}

func TestALoneSurrogateBecomesTheReplacementCharacter(t *testing.T) {
	if got, _ := decode(down(0xdc00), down('a')); got != "\uFFFDa" {
		t.Errorf("lone low: %q", got)
	}
	if got, _ := decode(down(0xd800), down('a')); got != "\uFFFDa" {
		t.Errorf("high then a: %q", got)
	}
	if got, _ := decode(down(0xd800), down(0xd801), down(0xdc00)); got != "\uFFFD\U00010400" {
		t.Errorf("two highs: %q", got)
	}
}

func TestAResizeRecordSaysResizedAndWritesNothing(t *testing.T) {
	got, resized := decode(Record{Type: WindowSizeEvent})
	if got != "" || !resized {
		t.Fatalf("%q %v", got, resized)
	}
	if _, resized := decode(down('a')); resized {
		t.Fatal("a key said resized")
	}
}

func TestFocusMenuMouseAndUnknownRecordsAreIgnored(t *testing.T) {
	recs := []Record{{Type: FocusEvent}, {Type: MenuEvent}, {Type: MouseEvent}, {Type: 0x40}}
	for i := range recs {
		recs[i].Data[offKeyDown] = 1
		recs[i].Data[offChar] = 'x'
	}
	got, resized := decode(recs...)
	if got != "" || resized {
		t.Fatalf("%q %v", got, resized)
	}
}

func TestTheRepeatCountIsClamped(t *testing.T) {
	if got, _ := decode(key(true, 'a', 3, 0, 0)); got != "aaa" {
		t.Errorf("3: %q", got)
	}
	if got, _ := decode(key(true, 'a', 0, 0, 0)); got != "a" {
		t.Errorf("0: %q", got)
	}
	if got, _ := decode(key(true, 'a', 65535, 0, 0)); len(got) != MaxRepeat {
		t.Errorf("65535: %d bytes", len(got))
	}
}

func TestCtrlSpaceGivesNUL(t *testing.T) {
	if got, _ := decode(key(true, 0, 1, vkSpace, 0x0004)); got != "\x00" {
		t.Errorf("right ctrl: %q", got)
	}
	if got, _ := decode(key(true, 0, 1, vkSpace, 0)); got != "" {
		t.Errorf("space with no ctrl and no char: %q", got)
	}
	if got, _ := decode(key(true, 0, 1, 0x10, 0x0008)); got != "" {
		t.Errorf("ctrl+shift: %q", got)
	}
}

// The answers of the terminal to the colour probe come as key records
// under VT input [M: Windows Terminal 1.25, 2026-12-24], and must come
// out as the same bytes, in order.
func TestATerminalsAnswerComesOutAsItsBytes(t *testing.T) {
	answer := "\x1b]10;rgb:cccc/cccc/cccc\x1b\\\x1b[?0u\x1b[?61;4;6c"
	if got, _ := decode(encode(answer)...); got != answer {
		t.Fatalf("%q", got)
	}
}

// records reads fuzz bytes as records, 20 bytes each, with Type in the
// first two.
func records(b []byte) []Record {
	recs := make([]Record, len(b)/20)
	for i := range recs {
		p := b[i*20:]
		recs[i].Type = binary.LittleEndian.Uint16(p) % 0x20
		copy(recs[i].Data[:], p[4:20])
	}
	return recs
}

func FuzzDecodeRecords(f *testing.F) {
	seed := func(recs []Record) []byte {
		var b []byte
		for _, r := range recs {
			b = binary.LittleEndian.AppendUint16(b, r.Type)
			b = append(b, 0, 0)
			b = append(b, r.Data[:]...)
		}
		return b
	}
	f.Add(seed(encode("hello, 😀\x00")), 3)
	f.Add(seed([]Record{down(0xd800), {Type: WindowSizeEvent}, down(0xdc00), key(true, 'x', 999, 0, 0)}), 1)
	f.Fuzz(func(t *testing.T, b []byte, cut int) {
		recs := records(b)
		var whole Decoder
		one, resized := whole.Append(nil, recs)
		if !utf8.Valid(one) {
			t.Fatalf("not UTF-8: %q", one)
		}
		if len(one) > len(recs)*MaxBytesPerRecord {
			t.Fatalf("%d bytes from %d records", len(one), len(recs))
		}
		if len(recs) == 0 {
			return
		}
		cut = int(uint(cut) % uint(len(recs)+1))
		var split Decoder
		two, r1 := split.Append(nil, recs[:cut])
		two, r2 := split.Append(two, recs[cut:])
		if !bytes.Equal(one, two) || resized != (r1 || r2) || whole != split {
			t.Fatalf("split at %d: %q %v, whole: %q %v", cut, two, r1 || r2, one, resized)
		}
	})
}

func FuzzKeysRoundTrip(f *testing.F) {
	f.Add("hello")
	f.Add("\x00\x1b[A😀é\r")
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			s = string([]rune(s)) // what UTF-16 can carry
		}
		if got, _ := decode(encode(s)...); got != s {
			t.Fatalf("%q came back as %q", s, got)
		}
	})
}
