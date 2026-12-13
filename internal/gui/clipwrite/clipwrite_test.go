package clipwrite_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/gui/clipwrite"
	"github.com/danielbodart/mosey/internal/screen"
)

func clip(seq uint64, data string) screen.Clipboard {
	return screen.Clipboard{Seq: seq, Data: []byte(data)}
}

// A program's OSC 52 write reaches the emulator's grid, and moseygui
// writes it to the clipboard once: the next grid repeats it, and that
// writes nothing.
func TestAProgramsClipboardWriteIsWrittenOnce(t *testing.T) {
	e, err := emu.New(10, 2, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	var w clipwrite.Writes
	if _, ok := w.Take(g.Clipboard, true); ok {
		t.Fatal("the first grid wrote the clipboard")
	}
	e.Write([]byte("\x1b]52;c;aGVsbG8=\x1b\\")) // "hello"
	e.Snapshot(g)
	if got, ok := w.Take(g.Clipboard, true); !ok || got != "hello" {
		t.Fatalf("got %q, %v; want \"hello\", true", got, ok)
	}
	if got, ok := w.Take(g.Clipboard, true); ok {
		t.Fatalf("the same grid wrote %q again", got)
	}
}

// An attach starts with the grid as it stands: its last write is old,
// and is not made again (screen.md §8.4).
func TestTheFirstGridOnlyRecordsTheCount(t *testing.T) {
	var w clipwrite.Writes
	if got, ok := w.Take(clip(7, "old"), true); ok {
		t.Fatalf("the first grid wrote %q", got)
	}
	if got, ok := w.Take(clip(8, "new"), true); !ok || got != "new" {
		t.Fatalf("got %q, %v; want \"new\", true", got, ok)
	}
}

// A session under the top of the stack is not seen, so its write is not
// made, and it is not made later when the session shows.
func TestAWriteFromASessionThatDoesNotShowIsDropped(t *testing.T) {
	var w clipwrite.Writes
	w.Take(clip(1, ""), true)
	if got, ok := w.Take(clip(2, "hidden"), false); ok {
		t.Fatalf("a hidden session wrote %q", got)
	}
	if got, ok := w.Take(clip(2, "hidden"), true); ok {
		t.Fatalf("the hidden write came later: %q", got)
	}
}

func TestACountThatGoesBackWritesNothing(t *testing.T) {
	var w clipwrite.Writes
	w.Take(clip(5, ""), true)
	if got, ok := w.Take(clip(3, "back"), true); ok {
		t.Fatalf("wrote %q", got)
	}
	if _, ok := w.Take(clip(4, "up"), true); !ok {
		t.Fatal("a rise after the drop wrote nothing")
	}
}

func TestAnOverLongWriteIsNotMade(t *testing.T) {
	var w clipwrite.Writes
	w.Take(clip(0, ""), true)
	if _, ok := w.Take(clip(1, strings.Repeat("x", screen.MaxClipboard+1)), true); ok {
		t.Fatal("a write over MaxClipboard was made")
	}
	if got, ok := w.Take(clip(2, strings.Repeat("x", screen.MaxClipboard)), true); !ok || len(got) != screen.MaxClipboard {
		t.Fatalf("a write of MaxClipboard: %d bytes, %v", len(got), ok)
	}
}

func TestAnEmptyWriteEmptiesTheClipboard(t *testing.T) {
	var w clipwrite.Writes
	w.Take(clip(0, ""), true)
	if got, ok := w.Take(clip(1, ""), true); !ok || got != "" {
		t.Fatalf("got %q, %v; want \"\", true", got, ok)
	}
}

func TestBytesThatAreNotUTF8BecomeReplacementCharacters(t *testing.T) {
	var w clipwrite.Writes
	w.Take(clip(0, ""), true)
	got, ok := w.Take(clip(1, "a\xffb\xc3"), true)
	if !ok || got != "a�b�" {
		t.Fatalf("got %q, %v", got, ok)
	}
}

// Whatever the program sends, the text is UTF-8, never over the limit,
// and only a rise of the count writes. UTF-8 data is written as it is,
// byte for byte, and a grid whose count does not rise again writes
// nothing more.
func FuzzTake(f *testing.F) {
	f.Add(uint64(0), uint64(1), uint64(1), []byte("hello"), true)
	f.Add(uint64(3), uint64(2), uint64(4), []byte("\xff\xfe"), true)
	f.Add(uint64(1), uint64(2), uint64(0), []byte{}, false)
	f.Fuzz(func(t *testing.T, first, next, again uint64, data []byte, shown bool) {
		var w clipwrite.Writes
		if _, ok := w.Take(screen.Clipboard{Seq: first}, true); ok {
			t.Fatal("the first grid wrote")
		}
		got, ok := w.Take(screen.Clipboard{Seq: next, Data: data}, shown)
		if ok && (next <= first || !shown || len(data) > screen.MaxClipboard) {
			t.Fatalf("wrote with the count %d after %d, shown %v, %d bytes", next, first, shown, len(data))
		}
		if !ok && next > first && shown && len(data) <= screen.MaxClipboard {
			t.Fatal("a new write that fits was not made")
		}
		if !utf8.ValidString(got) {
			t.Fatalf("%q is not UTF-8", got)
		}
		if ok && utf8.Valid(data) && got != string(data) {
			t.Fatalf("UTF-8 data %q was written as %q", data, got)
		}
		if again <= next {
			if got, ok := w.Take(screen.Clipboard{Seq: again, Data: data}, true); ok {
				t.Fatalf("the count %d after %d wrote %q", again, next, got)
			}
		}
	})
}
