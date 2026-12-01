package main

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// split reads requests back: object, opcode and arguments as words.
func split(t *testing.T, b []byte) [][]uint32 {
	t.Helper()
	var out [][]uint32
	for len(b) > 0 {
		if len(b) < 8 {
			t.Fatalf("a short header: % x", b)
		}
		size := int(binary.LittleEndian.Uint32(b[4:]) >> 16)
		if size < 8 || size > len(b) || size%4 != 0 {
			t.Fatalf("a request of size %d in %d bytes", size, len(b))
		}
		var words []uint32
		words = append(words, binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])&0xffff)
		for i := 8; i < size; i += 4 {
			words = append(words, binary.LittleEndian.Uint32(b[i:]))
		}
		out = append(out, words)
		b = b[size:]
	}
	return out
}

func TestEachCommandEndsWithAFrame(t *testing.T) {
	for _, line := range []string{"move 1 2", "press left", "release right", "wheel -2"} {
		b, err := command(line, 7)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		reqs := split(t, b)
		last := reqs[len(reqs)-1]
		if last[0] != vpointer || last[1] != 4 || len(last) != 2 {
			t.Errorf("%q ends with %v, want a frame", line, last)
		}
	}
}

func TestMoveIsAnAbsoluteMotionOnTheOutput(t *testing.T) {
	b, _ := command("move 100 50", 7)
	got := split(t, b)[0]
	want := []uint32{vpointer, 1, 7, 100, 50, outputW, outputH}
	if !slices.Equal(got, want) {
		t.Errorf("move gives %v, want %v", got, want)
	}
}

func TestAPressAndAReleaseNameTheLinuxButton(t *testing.T) {
	b, _ := command("press middle", 3)
	if got, want := split(t, b)[0], []uint32{vpointer, 2, 3, 0x112, 1}; !slices.Equal(got, want) {
		t.Errorf("press gives %v, want %v", got, want)
	}
	b, _ = command("release left", 4)
	if got, want := split(t, b)[0], []uint32{vpointer, 2, 4, 0x110, 0}; !slices.Equal(got, want) {
		t.Errorf("release gives %v, want %v", got, want)
	}
}

func TestAWheelUpIsANegativeNotchCount(t *testing.T) {
	b, _ := command("wheel -2", 5)
	reqs := split(t, b)
	if got, want := reqs[0], []uint32{vpointer, 5, 0}; !slices.Equal(got, want) {
		t.Errorf("the source is %v, want %v", got, want)
	}
	neg := func(n int32) uint32 { return uint32(n) }
	if got, want := reqs[1], []uint32{vpointer, 7, 5, 0, neg(-2 * wheelNotch * 256), neg(-2)}; !slices.Equal(got, want) {
		t.Errorf("the wheel is %v, want %v", got, want)
	}
}

func TestABadCommandSendsNothing(t *testing.T) {
	for _, line := range []string{"", "jump", "move 1", "move -1 0", "move 1280 0", "press thumb", "wheel 0", "wheel x"} {
		if b, err := command(line, 0); err == nil || b != nil {
			t.Errorf("%q gives %x, %v; want an error and no bytes", line, b, err)
		}
	}
}

func TestAStringIsNULTerminatedAndPadded(t *testing.T) {
	if got, want := stringArg("abc"), []byte{4, 0, 0, 0, 'a', 'b', 'c', 0}; !bytes.Equal(got, want) {
		t.Errorf("stringArg(abc) = % x, want % x", got, want)
	}
	s, rest, ok := parseString(append(stringArg("wl_seat"), 9, 0, 0, 0))
	if !ok || s != "wl_seat" || !bytes.Equal(rest, []byte{9, 0, 0, 0}) {
		t.Errorf("parseString = %q, % x, %v", s, rest, ok)
	}
}

func TestAStringLongerThanItsEventIsRefused(t *testing.T) {
	if _, _, ok := parseString([]byte{200, 0, 0, 0, 'a', 0, 0, 0}); ok {
		t.Error("a string past the end of its event was read")
	}
}
