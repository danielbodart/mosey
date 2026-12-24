package terminal

import (
	"errors"
	"io"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// maxRecords is the most records the pump reads at once. 64 records
// decode to at most 64 × winconsole.MaxBytesPerRecord bytes, under a
// third of stageLimit [derived; choice: a paste of 64 characters per
// read is enough].
const maxRecords = 64

// sizeWatch says Resized only when the size really changed. The console
// sends a size record for changes that keep the window's size (a change
// of the buffer alone, for example), and each signal costs the client a
// full redraw.
type sizeWatch struct {
	size       func() (cols, rows int, err error)
	signal     func()
	cols, rows int
}

// check asks for the size, and signals if it is not the last one seen.
func (w *sizeWatch) check() {
	cols, rows, err := w.size()
	if err != nil || cols == w.cols && rows == w.rows {
		return
	}
	w.cols, w.rows = cols, rows
	w.signal()
}

// pump moves records from the console to the stage while the terminal
// is raw: one goroutine, started by Raw and stopped by Restore. It reads
// records only after Wait says there are some, so it never blocks in a
// read that a stop cannot end, and only when the stage has room for
// what they decode to.
type pump struct {
	src winconsole.RecordSource
	// hangup says whether an error from src is the console going away,
	// which Read gives as io.EOF, as a hung-up tty gives on Unix. It is
	// a field so that the tests, which have no console, give their own.
	hangup func(error) bool
	stage  *stage
	dec    *winconsole.Decoder
	sizes  *sizeWatch

	stop chan struct{}
	done chan struct{}
}

// start runs the pump on a new goroutine.
func (p *pump) start() {
	p.stop = make(chan struct{})
	p.done = make(chan struct{})
	go p.run()
}

func (p *pump) run() {
	defer close(p.done)
	// The size is checked once first, so a change made while the
	// terminal was not raw is not lost.
	p.sizes.check()
	recs := make([]winconsole.Record, maxRecords)
	var out []byte
	for {
		room := p.stage.waitRoom(winconsole.MaxBytesPerRecord, p.stop)
		if room == 0 {
			return
		}
		if err := p.src.Wait(); err != nil {
			if !errors.Is(err, winconsole.ErrStopped) {
				p.stage.fail(p.ended(err))
			}
			return
		}
		select {
		case <-p.stop:
			return
		default:
		}
		n := min(maxRecords, room/winconsole.MaxBytesPerRecord)
		k, err := p.src.Read(recs[:n])
		var resized bool
		out, resized = p.dec.Append(out[:0], recs[:k])
		p.stage.put(out)
		clear(out) // keys can be a password typed to the remote
		if resized {
			p.sizes.check()
		}
		if err != nil {
			p.stage.fail(p.ended(err))
			return
		}
	}
}

// ended is the error Read gives for err from the console.
func (p *pump) ended(err error) error {
	if p.hangup(err) {
		return io.EOF
	}
	return err
}

// halt stops the pump and waits for it to end. Bytes in the stage stay
// there, so Read still gives them, in order, after Restore.
func (p *pump) halt() error {
	close(p.stop)
	err := p.src.Stop()
	<-p.done
	return err
}
