package keygaps

import (
	"testing"
	"time"
)

// FuzzClassify feeds any bytes, split into two reads at any point. The
// invariants: the counts of a read never exceed its byte count, and its
// record line holds only digits, tabs and the newline, so no input byte
// can reach a recording.
func FuzzClassify(f *testing.F) {
	for _, s := range []string{
		"a", "é", "\x1b[A", "\x1bOA", "\x1b[200~hi\x1b[201~", "\x1b[20", "\x1b]11;x\x07",
		"the quick brown fox ", "ab\x7f\r", "\xe2\x82\xac", "\xff\x80",
	} {
		f.Add([]byte(s), uint(1))
	}
	f.Fuzz(func(t *testing.T, data []byte, split uint) {
		at := int(split % uint(len(data)+1))
		var c Classifier
		for i, read := range [][]byte{data[:at], data[at:]} {
			n := c.Classify(read)
			if n.Sum() > len(read) || n.PasteBytes > len(read) {
				t.Fatalf("read %d: counts %+v exceed %d bytes", i, n, len(read))
			}
			if n.Printable < 0 || n.Enter < 0 || n.Backspace < 0 || n.Escape < 0 ||
				n.Paste < 0 || n.PasteBytes < 0 || n.Other < 0 {
				t.Fatalf("read %d: a negative count %+v", i, n)
			}
			line := AppendLine(nil, time.Duration(split)*time.Microsecond, len(read), n)
			if !onlyDigitsTabsNewlines(line) {
				t.Fatalf("read %d: the line %q holds more than digits and tabs", i, line)
			}
		}
	})
}
