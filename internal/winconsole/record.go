package winconsole

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// Record is one INPUT_RECORD: a 16-bit event type, 2 bytes of padding,
// and a 16-byte union, which is 20 bytes in all on amd64 and arm64
// (learn.microsoft.com, "INPUT_RECORD structure"). The union is kept as
// bytes, and read field by field in little-endian order, so Go's layout
// rules never decide where a field is.
type Record struct {
	Type uint16
	_    uint16
	Data [16]byte
}

// The event types of a Record (learn.microsoft.com, "INPUT_RECORD
// structure"). They are the same values as in golang.org/x/sys/windows,
// here again because this file has no build tag.
const (
	KeyEvent        = 0x0001
	MouseEvent      = 0x0002
	WindowSizeEvent = 0x0004
	MenuEvent       = 0x0008
	FocusEvent      = 0x0010
)

// The offsets of the KEY_EVENT_RECORD fields in Data
// (learn.microsoft.com, "KEY_EVENT_RECORD structure"): BOOL bKeyDown,
// WORD wRepeatCount, WORD wVirtualKeyCode, WORD wVirtualScanCode, WCHAR
// UnicodeChar, DWORD dwControlKeyState [derived: natural alignment].
// The Decoder does not read the scan code, at 8.
const (
	offKeyDown     = 0
	offRepeat      = 4
	offVirtualKey  = 6
	offChar        = 10
	offControlKeys = 12
)

// The parts of a key record that the Decoder reads.
const (
	// vkSpace is VK_SPACE (learn.microsoft.com, "Virtual-Key Codes").
	vkSpace = 0x20
	// ctrlPressed is LEFT_CTRL_PRESSED | RIGHT_CTRL_PRESSED
	// (learn.microsoft.com, "KEY_EVENT_RECORD structure").
	ctrlPressed = 0x0008 | 0x0004
)

// MaxRepeat bounds how many times one key record's character is
// written. The console puts a held key's repeats in one record's
// wRepeatCount, which can be up to 65535; a bound keeps one record's
// bytes small [choice: 32 repeats is more than a held key makes between
// two reads].
const MaxRepeat = 32

// MaxBytesPerRecord is the most bytes one record adds to the output: a
// held surrogate half written as U+FFFD (3 bytes), then a character of
// the Basic Multilingual Plane (at most 3 bytes in UTF-8) MaxRepeat
// times. A joined surrogate pair is 4 bytes once [derived]. A reader
// that has this much room for each record it reads never overflows.
const MaxBytesPerRecord = 3 + MaxRepeat*3

// ErrStopped is a Wait that ended because its Input was stopped.
var ErrStopped = errors.New("the console input was stopped")

// RecordSource is a queue of console records. Input is the real one;
// tests use a fake.
type RecordSource interface {
	// Wait blocks until there is at least one record to read, and then
	// returns nil, or until the source is stopped, and then returns
	// ErrStopped.
	Wait() error
	// Read reads at most len(recs) records, and at least one if Wait
	// returned nil just before.
	Read(recs []Record) (int, error)
	// Stop makes a pending Wait, and every later one, return ErrStopped.
	// It can be called from another goroutine than Wait's.
	Stop() error
}

// Decoder turns key records into UTF-8 bytes. It keeps the first half of
// a surrogate pair from one call to the next, since a pair can be split
// between two reads.
type Decoder struct {
	// NulKey is the virtual key that, with Ctrl, the console gives for a
	// NUL from the terminal, as well as Space. Under VT input, Windows
	// Terminal sends Ctrl+Space as the NUL byte, and the console makes a
	// key record of it with VkKeyScanW(0)'s key, which the keyboard
	// layout decides: VK_OEM_3 with Ctrl+Shift on a UK layout [M:
	// Windows Terminal 1.25, build 26300, SendInput Ctrl+Space and
	// Ctrl+2, 2026-12-24]. NulKeyForLayout gives it. 0 means Space only.
	NulKey uint16

	high uint16 // a high surrogate that waits for its low one, or 0
}

// Append adds to dst the bytes that recs type, and says whether one of
// them was a window size record. What it adds is always valid UTF-8:
//
//   - A key-down record with a character adds it, repeated as
//     wRepeatCount says, clamped to 1..MaxRepeat.
//   - Ctrl with Space or NulKey comes with no character, and adds NUL,
//     as a Unix terminal sends for Ctrl+Space.
//   - A surrogate pair adds its one character, even when its halves come
//     in two calls. A lone half adds U+FFFD.
//   - Key-up records, keys with no character (Shift alone, for example),
//     and focus, menu, mouse and unknown records add nothing.
//
// Each record adds at most MaxBytesPerRecord bytes.
func (d *Decoder) Append(dst []byte, recs []Record) (out []byte, resized bool) {
	for i := range recs {
		r := &recs[i]
		switch r.Type {
		case WindowSizeEvent:
			resized = true
		case KeyEvent:
			dst = d.key(dst, r)
		}
	}
	return dst, resized
}

func (d *Decoder) key(dst []byte, r *Record) []byte {
	if binary.LittleEndian.Uint32(r.Data[offKeyDown:]) == 0 {
		return dst
	}
	repeat := int(binary.LittleEndian.Uint16(r.Data[offRepeat:]))
	repeat = min(max(repeat, 1), MaxRepeat)
	c := binary.LittleEndian.Uint16(r.Data[offChar:])
	switch {
	case c == 0:
		vk := binary.LittleEndian.Uint16(r.Data[offVirtualKey:])
		ctrl := binary.LittleEndian.Uint32(r.Data[offControlKeys:])&ctrlPressed != 0
		nul := vk == vkSpace || d.NulKey != 0 && vk == d.NulKey
		if !nul || !ctrl {
			return dst // a key with no character: a modifier, or F1
		}
		dst = d.flush(dst)
		for range repeat {
			dst = append(dst, 0)
		}
	case c >= 0xd800 && c < 0xdc00:
		dst = d.flush(dst)
		d.high = c
	case c >= 0xdc00 && c < 0xe000:
		if d.high == 0 {
			return utf8.AppendRune(dst, utf8.RuneError)
		}
		r := 0x10000 + (rune(d.high)-0xd800)<<10 + (rune(c) - 0xdc00)
		d.high = 0
		dst = utf8.AppendRune(dst, r)
	default:
		dst = d.flush(dst)
		for range repeat {
			dst = utf8.AppendRune(dst, rune(c))
		}
	}
	return dst
}

// NulKeyForLayout reads VkKeyScanW's answer for NUL: the virtual key in
// the low byte, the shift state in the high byte, or 0xffff if no key
// types it (learn.microsoft.com, "VkKeyScanW function"). It gives the
// key if the shift state has Ctrl, and 0 if not: a NUL with no Ctrl is
// not a key that a user types for it.
func NulKeyForLayout(scan uint16) uint16 {
	const ctrlState = 0x02 // the high byte's Ctrl bit
	if scan == 0xffff || scan>>8&ctrlState == 0 {
		return 0
	}
	return scan & 0xff
}

// flush writes a held high surrogate, which no low one followed, as
// U+FFFD.
func (d *Decoder) flush(dst []byte) []byte {
	if d.high == 0 {
		return dst
	}
	d.high = 0
	return utf8.AppendRune(dst, utf8.RuneError)
}
