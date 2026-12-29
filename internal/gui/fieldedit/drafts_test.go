package fieldedit

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/secret"
)

func TestADraftStartsFromItsTextWithTheCaretAtTheEnd(t *testing.T) {
	var ds Drafts[int]
	e := ds.Of(1, "#123456", "#123456")
	if string(e.Bytes()) != "#123456" || e.Caret() != 7 || e.Anchor() != 7 {
		t.Fatalf("draft %q caret %d anchor %d", e.Bytes(), e.Caret(), e.Anchor())
	}
}

// The bug that this type fixes: the moves and the edits of a hex field
// went to two texts, so a character went to the end and not to the
// caret that showed. One draft takes both.
func TestADraftKeepsItsCaretAndSelectionFromMoveToEdit(t *testing.T) {
	var ds Drafts[int]
	ds.Of(1, "abc.txt", "abc.txt").Move(secret.Start, false)
	ds.Of(1, "abc.txt", "abc.txt").Move(secret.Right, false)
	e := ds.Of(1, "abc.txt", "abc.txt")
	if !e.Insert("x") {
		t.Fatal("the text was refused")
	}
	if got := string(e.Bytes()); got != "axbc.txt" {
		t.Errorf("after Home, Right and x the draft is %q, want %q", got, "axbc.txt")
	}
	e = ds.Of(1, "abc.txt", "abc.txt")
	e.Move(secret.Left, true)
	if got := string(e.Selected()); got != "x" {
		t.Errorf("Shift+Left selects %q, want %q", got, "x")
	}
	e.Delete()
	if got := string(e.Bytes()); got != "abc.txt" || e.Caret() != 1 {
		t.Errorf("Delete leaves %q, caret %d", got, e.Caret())
	}
	e.SelectAll()
	e.Insert("new.txt")
	if got := string(ds.Of(1, "abc.txt", "abc.txt").Bytes()); got != "new.txt" {
		t.Errorf("Ctrl+A and typing leave %q", got)
	}
}

func TestADraftHoldsWhileTheValueIsTheOneThatItWrote(t *testing.T) {
	var ds Drafts[int]
	e := ds.Of(1, "#123456", "#123456")
	e.SelectAll()
	e.Insert("#ABCDEF")
	ds.Wrote(1, "#abcdef")
	if _, ok := ds.Held(1, "#123456"); ok {
		t.Error("the draft holds for the value that it began from, after it wrote another")
	}
	held, ok := ds.Held(1, "#abcdef")
	if !ok || string(held.Bytes()) != "#ABCDEF" {
		t.Errorf("the draft for its own write: %v %q", ok, held.Bytes())
	}
}

func TestANewValueZeroesTheDraftAndStartsAnother(t *testing.T) {
	var ds Drafts[int]
	old := ds.Of(1, "#123456", "#123456")
	old.Move(secret.Start, false)
	buf := old.Bytes()[:cap(old.Bytes())]
	e := ds.Of(1, "#654321", "#654321")
	if string(e.Bytes()) != "#654321" || e.Caret() != 7 {
		t.Errorf("the new draft is %q, caret %d", e.Bytes(), e.Caret())
	}
	if !bytes.Equal(buf, make([]byte, len(buf))) || old.Len() != 0 {
		t.Error("the old draft was not zeroed")
	}
}

func TestADraftThatIsNotKeptIsZeroedAndDropped(t *testing.T) {
	var ds Drafts[int]
	a := ds.Of(1, "a", "a")
	ds.Of(2, "b", "b")
	buf := a.Bytes()[:cap(a.Bytes())]
	ds.Keep(func(k int) bool { return k == 2 })
	if _, ok := ds.Held(1, "a"); ok {
		t.Error("the dropped draft holds")
	}
	if !bytes.Equal(buf, make([]byte, len(buf))) {
		t.Error("the dropped draft was not zeroed")
	}
	if _, ok := ds.Held(2, "b"); !ok {
		t.Error("the kept draft went")
	}
}

// A draft has a TextField's fixed buffer and takes input whole or not
// at all: a text too long for it changes nothing.
func TestADraftRefusesTooLongAnInputWhole(t *testing.T) {
	var ds Drafts[int]
	e := ds.Of(1, "a", "a")
	if e.Insert(string(bytes.Repeat([]byte("x"), secret.MaxFieldText))) {
		t.Fatal("a text past the buffer was taken")
	}
	if string(e.Bytes()) != "a" {
		t.Errorf("a refused text changed the draft to %q", e.Bytes())
	}
}
