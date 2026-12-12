package a2ui_test

import (
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userinput"
)

// The UI event stream restates the input stream's bounds, because the
// package imports nothing from the terminal side (G20 (2)). ui.md §6 and
// §3.6 say they are the same: this test, which may import both, keeps them
// so.
func TestTheUIEventStreamHasTheInputStreamsBounds(t *testing.T) {
	for _, b := range []struct {
		name     string
		ui, term int
	}{
		{"MaxKeyEvent", a2ui.MaxKeyEvent, userinput.MaxKeyEvent},
		{"MaxPendingInput", a2ui.MaxPendingInput, userinput.MaxPendingInput},
		{"MaxDiffBytes", a2ui.MaxDiffBytes, userinput.MaxDiffBytes},
		{"MaxDiffEvents", a2ui.MaxDiffEvents, userinput.MaxDiffEvents},
		{"RetainBytes", a2ui.RetainBytes, userinput.RetainBytes},
	} {
		if b.ui != b.term {
			t.Errorf("%s is %d on the UI event stream and %d on the input stream", b.name, b.ui, b.term)
		}
	}
}
