package winconsole

import (
	"errors"
	"os"
	"sync"
	"testing"
)

// A Stop that races Close either sets the event before Close closes it,
// or finds the input closed: it never sets a closed handle.
func TestAStopAfterCloseDoesNotTouchTheClosedEvent(t *testing.T) {
	for range 100 {
		in, err := NewInput(0) // Stop and Close do not use the console handle
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := in.Stop(); err != nil && !errors.Is(err, os.ErrClosed) {
				t.Errorf("stop: %v", err)
			}
		})
		if err := in.Close(); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if err := in.Stop(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("a Stop after Close gives %v", err)
		}
		if err := in.Close(); err != nil {
			t.Fatalf("a second Close gives %v", err)
		}
	}
}

// A test binary is a console program, and Windows allows one console for
// each process, so it cannot attach its parent's too. (In CI it may have
// no console, and then its parent has none to attach either.)
func TestAProcessWithAConsoleAttachesNoOther(t *testing.T) {
	if err := AttachParent(); err == nil {
		t.Fatal("AttachParent attached a second console")
	}
}
