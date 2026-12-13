package clipwrite

import (
	"strings"

	"github.com/danielbodart/mosey/internal/screen"
)

// Writes is one session's clipboard count. The zero value has seen no
// grid.
type Writes struct {
	seq  uint64
	seen bool
}

// Take looks at a new grid's clipboard. It gives the text to write and
// true when the grid has a new write to make: the session shows, and
// the write fits. It always records the grid's count.
func (w *Writes) Take(c screen.Clipboard, shown bool) (string, bool) {
	rose := w.seen && c.Seq > w.seq
	w.seq, w.seen = c.Seq, true
	if !rose || !shown || len(c.Data) > screen.MaxClipboard {
		return "", false
	}
	return strings.ToValidUTF8(string(c.Data), "�"), true
}
