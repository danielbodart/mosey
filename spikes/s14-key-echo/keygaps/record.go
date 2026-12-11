package keygaps

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// Columns are the names of the fields of a record line, in order.
var Columns = []string{
	"t_us", "bytes", "printable", "enter", "backspace",
	"escape", "paste", "paste_bytes", "other",
}

// labelPattern is what a label may be. The label goes into the file name
// and the header, so it is short and has no path or control characters.
var labelPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// ValidLabel says whether label may name a recording.
func ValidLabel(label string) bool { return labelPattern.MatchString(label) }

// Header is the start of a recording: a line with the format and the
// label, then a line with the column names. Both start with '#', so a
// reader skips them.
func Header(label string) string {
	h := "# keygaps v1 label=" + label + "\n#"
	for i, c := range Columns {
		if i > 0 {
			h += "\t"
		}
		h += c
	}
	return h + "\n"
}

// AppendLine appends one record line: the time since the start in
// microseconds, the byte count of the read, and its counts. The line has
// only digits, tabs and its newline, so nothing that was typed can be in
// it. A negative time is written as 0.
func AppendLine(dst []byte, at time.Duration, size int, c Counts) []byte {
	us := max(at.Microseconds(), 0)
	dst = strconv.AppendInt(dst, us, 10)
	for _, v := range []int{size, c.Printable, c.Enter, c.Backspace, c.Escape, c.Paste, c.PasteBytes, c.Other} {
		dst = append(dst, '\t')
		dst = strconv.AppendInt(dst, int64(max(v, 0)), 10)
	}
	return append(dst, '\n')
}

// Recorder writes one line for each read of the keyboard. It is safe to
// call from the goroutine that reads the keyboard while another closes it.
type Recorder struct {
	mu     sync.Mutex
	w      io.Writer
	start  time.Time
	cls    Classifier
	line   []byte
	closed bool
}

// NewRecorder writes the header for label to w, and returns a Recorder
// whose times count from start. start must come from time.Now, so that
// the times use the monotonic clock and a change of the wall clock does
// not move them.
func NewRecorder(w io.Writer, label string, start time.Time) (*Recorder, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("label %q: use 1 to 32 letters, digits, - or _", label)
	}
	if _, err := io.WriteString(w, Header(label)); err != nil {
		return nil, fmt.Errorf("writing the header: %w", err)
	}
	return &Recorder{w: w, start: start}, nil
}

// errClosed is Record's answer after Close.
var errClosed = errors.New("recorder closed")

// Record classifies the bytes of one read made at time now and writes its
// line. The bytes themselves are not kept.
func (r *Recorder) Record(now time.Time, p []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errClosed
	}
	c := r.cls.Classify(p)
	r.line = AppendLine(r.line[:0], now.Sub(r.start), len(p), c)
	if _, err := r.w.Write(r.line); err != nil {
		return fmt.Errorf("writing a record line: %w", err)
	}
	return nil
}

// Close stops the recorder. Later calls to Record write nothing. It does
// not close the writer.
func (r *Recorder) Close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
}
