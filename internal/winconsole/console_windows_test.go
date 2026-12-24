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

// go test runs the test binary on the go command's console, or on none
// in CI. Either way the console is not the test's alone, so it stays.
func TestAConsoleThatOthersShareIsKept(t *testing.T) {
	released, err := ReleaseOwnConsole()
	if err != nil || released {
		t.Fatalf("ReleaseOwnConsole gave %v, %v on a shared console", released, err)
	}
}
