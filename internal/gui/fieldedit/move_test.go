package fieldedit

import (
	"testing"

	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// B34: a move of the caret in a field that the user has not edited
// writes nothing: the data model keeps the owner's value, and an
// action's edits do not have the path.
func TestAMoveOfTheCaretWritesNothing(t *testing.T) {
	owner := write(t, login(t), "/password", a2ui.StringValue("hunter2"))
	c := New(owner)
	c.Move(password, false, false, func(e *secret.Entry) { e.Move(secret.Left, false) })
	if got := c.Of(owner); got != owner {
		t.Error("a move made a copy of the data model")
	}
	if len(c.Edits()) != 0 {
		t.Errorf("a move gave edits %v", c.Edits())
	}
	if a, k, ok := c.Caret(password); !ok || a != 6 || k != 6 {
		t.Errorf("the caret is %d, %d, %v; want 6, 6", a, k, ok)
	}
	// The next edit goes in at the moved caret, and writes.
	c.Edit(password, func(e *secret.Entry) { e.Insert("!") })
	if v, _ := a2ui.Lookup(c.Of(owner).Data, password); v.S != "hunter!2" {
		t.Errorf("the copy holds %q", v.S)
	}
	if len(c.Edits()) != 1 {
		t.Errorf("an edit after a move gave edits %v", c.Edits())
	}
}

// The owner's write at the path drops a moved text and its caret, as it
// drops an edit [D: Dan, 2026-12-23], and zeroes it.
func TestAnOwnerWriteDropsAMovedTextAndZeroesIt(t *testing.T) {
	owner := write(t, login(t), "/password", a2ui.StringValue("hunter2"))
	c := New(owner)
	var b []byte
	c.Move(password, false, false, func(e *secret.Entry) {
		e.Move(secret.Start, false)
		b = e.Bytes()
	})
	later := write(t, owner, "/password", a2ui.StringValue("x"))
	c.Of(later)
	if _, _, ok := c.Caret(password); ok {
		t.Error("the moved text outlived the owner's write")
	}
	if string(b) != string(make([]byte, 7)) {
		t.Errorf("the moved text was not zeroed: %q", b)
	}
}

// A number field's moves see the owner's number as the field shows it,
// and the field still writes nothing until the user types a number.
func TestAMoveInANumberFieldSeesTheOwnersNumber(t *testing.T) {
	owner := write(t, login(t), "/password", a2ui.NumberValue(42))
	c := New(owner)
	c.Move(password, false, true, func(e *secret.Entry) { e.Move(secret.Left, false) })
	if b, ok := c.Text(password); !ok || string(b) != "42" {
		t.Fatalf("the text is %q, %v", b, ok)
	}
	if len(c.Edits()) != 0 {
		t.Errorf("a move gave edits %v", c.Edits())
	}
	c.EditNumber(password, func(e *secret.Entry) { e.Insert("1") })
	if v, _ := a2ui.Lookup(c.Of(owner).Data, password); v.S != "412" {
		t.Errorf("the copy holds %v", v)
	}
}

// A path that holds another control's typed value takes no move: the
// move changes nothing there.
func TestAMoveTakesNoTypedValue(t *testing.T) {
	owner := login(t)
	c := New(owner)
	c.SetBool(password, true)
	called := false
	c.Move(password, false, false, func(*secret.Entry) { called = true })
	if called {
		t.Error("a move ran on a typed value")
	}
	if v, _ := a2ui.Lookup(c.Of(owner).Data, password); v.Kind != a2ui.Bool {
		t.Errorf("the path holds %v", v)
	}
}

// When a field of one line becomes a longText field, its text moves to
// the longer buffer with its caret and selection.
func TestALongerBufferKeepsTheCaret(t *testing.T) {
	owner := login(t)
	c := New(owner)
	c.Edit(password, func(e *secret.Entry) { e.Insert("abcd"); e.Select(1, 3) })
	c.EditLong(password, func(*secret.Entry) {})
	if a, k, ok := c.Caret(password); !ok || a != 1 || k != 3 {
		t.Errorf("the caret is %d, %d, %v; want 1, 3", a, k, ok)
	}
}

// FuzzCopyMoves holds a copy through any sequence of moves, edits and
// owner writes at one path: the copy writes the path only after an edit
// that no later owner write dropped, a move never changes the data
// model, and the caret stays in the text.
func FuzzCopyMoves(f *testing.F) {
	f.Add([]byte{0, 1, 0, 3, 2, 0, 4})
	f.Add([]byte{4, 4, 1, 2, 2, 0})
	f.Fuzz(func(t *testing.T, ops []byte) {
		owner := write(t, login(t), "/password", a2ui.StringValue("héllo"))
		c := New(owner)
		edited := false
		for i, op := range ops {
			switch op % 5 {
			case 0:
				c.Move(password, op&8 != 0, false, func(e *secret.Entry) { e.Move(secret.Move(int(op>>4)%8), op&0x80 != 0) })
			case 1:
				c.Edit(password, func(e *secret.Entry) { e.Insert("x") })
				edited = true
			case 2:
				owner = write(t, owner, "/password", a2ui.StringValue("o"))
				c.Of(owner)
				edited = false
			case 3:
				c.Edit(password, func(e *secret.Entry) { e.Backspace() })
				edited = true
			case 4:
				c.Move(password, false, false, func(e *secret.Entry) { e.SetCaret(int(op>>3), op&0x80 != 0) })
			}
			if got := len(c.Edits()) != 0; got != edited {
				t.Fatalf("op %d: edits %v, edited %v", i, c.Edits(), edited)
			}
			if !edited && c.Of(owner) != owner {
				t.Fatalf("op %d: the copy changed the data model with no edit", i)
			}
			if b, ok := c.Text(password); ok {
				a, k, _ := c.Caret(password)
				if a < 0 || k < 0 || a > len(b) || k > len(b) {
					t.Fatalf("op %d: the caret %d, %d is out of %q", i, a, k, b)
				}
			}
		}
	})
}
