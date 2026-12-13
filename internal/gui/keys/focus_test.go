package keys_test

import (
	"bytes"
	"testing"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/gui/keys"
	"github.com/danielbodart/mosey/internal/screen"
)

// modes is the grid's modes after the program wrote b, as moseygui sees
// them.
func modes(t *testing.T, b string) screen.Modes {
	t.Helper()
	e, err := emu.New(10, 2, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	e.Write([]byte(b))
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	return g.Modes
}

// A program that sets mode 1004 gets CSI I when the window gains the
// focus and CSI O when it loses it; one that has not, or has reset it,
// gets nothing.
func TestAProgramWithMode1004GetsFocusReports(t *testing.T) {
	on := modes(t, "\x1b[?1004h").FocusEvents
	if !on {
		t.Fatal("the grid does not show mode 1004 after CSI ? 1004 h")
	}
	if got := keys.Focus(true, on); !bytes.Equal(got, []byte("\x1b[I")) {
		t.Errorf("focus in: %q, want CSI I", got)
	}
	if got := keys.Focus(false, on); !bytes.Equal(got, []byte("\x1b[O")) {
		t.Errorf("focus out: %q, want CSI O", got)
	}
	for _, b := range []string{"", "\x1b[?1004h\x1b[?1004l"} {
		off := modes(t, b).FocusEvents
		if got := keys.Focus(true, off); got != nil {
			t.Errorf("after %q, focus in: %q, want nothing", b, got)
		}
		if got := keys.Focus(false, off); got != nil {
			t.Errorf("after %q, focus out: %q, want nothing", b, got)
		}
	}
}
