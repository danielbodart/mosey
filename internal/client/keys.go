package client

import (
	"sync/atomic"

	"github.com/danielbodart/mosey/internal/gui/keys"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/termkeys"
)

// keyRead is one part of a read from the terminal: send goes into the
// input stream for the program, and view to prediction, which reads keys
// in xterm's bytes (prediction.md §5).
type keyRead struct{ send, view []byte }

// keyCoder is how the keys read from the terminal reach the program (G17,
// docs/plans/gui-and-platforms.md). Frame runs on the loop's goroutine and
// Chunk on the reader's, so an implementation keeps what they share safe.
type keyCoder[R any] interface {
	// Frame gives it the newest screen, whose kitty flags it encodes for.
	Frame(g R)
	// Chunk takes the first part of one read b: what to send, what
	// prediction sees, and how many bytes of b that is. It sends at most
	// MaxRead bytes, so one part adds no more to the input stream than one
	// read did before (ssp.md §10.1). The reader gives it the rest of b
	// next, before it reads again.
	Chunk(b []byte) (keyRead, int)
}

// passKeys is the keyCoder of a loop that has none: each read goes as it
// came.
func passKeys(b []byte) (keyRead, int) {
	c := append([]byte(nil), b...)
	return keyRead{send: c, view: c}, len(b)
}

// gridKeys is the session's keyCoder: it follows the program's kitty
// flags in each screen's Modes.KittyKeyboard.
//
//   - local: the local terminal sends kitty codes itself, because the
//     renderer set the program's flags in it (G17 (2)); or a GUI's window
//     encodes them (G17 (1)). The bytes go as they came. Prediction gets
//     termkeys.Legacy of them, so typed text is still predicted when the
//     program asks for every key as a code (ReportAllKeys).
//   - not local: the local terminal sends xterm's bytes, as GNOME Console
//     does. A termkeys.Translator encodes them again for the program's
//     flags (G17 (3)). Prediction gets the xterm bytes, which it already
//     reads.
//
// With flags 0 both send the bytes as they came, as before G17.
type gridKeys struct {
	local bool
	flags atomic.Uint32
	// tr is used only on the reader's goroutine.
	tr termkeys.Translator
}

func (k *gridKeys) Frame(g *screen.Grid) {
	if g != nil {
		k.flags.Store(uint32(g.Modes.KittyKeyboard))
	}
}

func (k *gridKeys) Chunk(b []byte) (keyRead, int) {
	f := keys.KittyFlags(k.flags.Load())
	if k.local {
		r, n := passKeys(b)
		if f != 0 {
			r.view = termkeys.Legacy(r.send)
		}
		return r, n
	}
	send, n := k.tr.Translate(b, f, MaxRead)
	return keyRead{send: send, view: append([]byte(nil), b[:n]...)}, n
}

var _ keyCoder[*screen.Grid] = (*gridKeys)(nil)
