package keygaps

import (
	"testing"
)

func TestEachReadIsSortedIntoItsClasses(t *testing.T) {
	cases := []struct {
		name  string
		reads []string
		want  []Counts
	}{
		{"a letter", []string{"a"}, []Counts{{Printable: 1}}},
		{"a space", []string{" "}, []Counts{{Printable: 1}}},
		{"a two-byte rune", []string{"é"}, []Counts{{Printable: 1}}},
		{"a three-byte rune", []string{"€"}, []Counts{{Printable: 1}}},
		{"a four-byte rune", []string{"😀"}, []Counts{{Printable: 1}}},
		{"a rune split between reads", []string{"\xe2\x82", "\xac"}, []Counts{{Printable: 1}, {}}},
		{"CR", []string{"\r"}, []Counts{{Enter: 1}}},
		{"LF", []string{"\n"}, []Counts{{Enter: 1}}},
		{"DEL", []string{"\x7f"}, []Counts{{Backspace: 1}}},
		{"BS", []string{"\x08"}, []Counts{{Backspace: 1}}},
		{"Ctrl-C", []string{"\x03"}, []Counts{{Other: 1}}},
		{"a tab", []string{"\t"}, []Counts{{Other: 1}}},
		{"a stray continuation byte", []string{"\x80"}, []Counts{{Other: 1}}},
		{"a byte that is never UTF-8", []string{"\xff"}, []Counts{{Other: 1}}},
		{"a lone Esc", []string{"\x1b"}, []Counts{{Escape: 1}}},
		{"two Escs", []string{"\x1b\x1b"}, []Counts{{Escape: 2}}},
		{"an arrow key", []string{"\x1b[A"}, []Counts{{Escape: 1}}},
		{"an SS3 arrow key", []string{"\x1bOA"}, []Counts{{Escape: 1}}},
		{"a function key with parameters", []string{"\x1b[15;5~"}, []Counts{{Escape: 1}}},
		{"Alt+x", []string{"\x1bx"}, []Counts{{Escape: 1}}},
		{"Alt+é", []string{"\x1bé"}, []Counts{{Escape: 1}}},
		{"two arrow keys in one read", []string{"\x1b[A\x1b[B"}, []Counts{{Escape: 2}}},
		{"an escape sequence split between reads", []string{"\x1b[", "1;5C"}, []Counts{{Escape: 1}, {}}},
		{"a lone Esc then a letter in the next read", []string{"\x1b", "["}, []Counts{{Escape: 1}, {}}},
		{"Esc then Enter", []string{"\x1b\r"}, []Counts{{Escape: 1, Enter: 1}}},
		{"an OSC answer", []string{"\x1b]11;rgb:0000/0000/0000\x07a"}, []Counts{{Escape: 1, Printable: 1}}},
		{"an OSC answer ended by ST", []string{"\x1b]11;x\x1b\\a"}, []Counts{{Escape: 1, Printable: 1}}},
		{
			"a bracketed paste in one read",
			[]string{"\x1b[200~hello\rworld\x1b[201~"},
			[]Counts{{Paste: 1, PasteBytes: 6 + 11 + 6}},
		},
		{
			"a bracketed paste over three reads",
			[]string{"\x1b[200~hel", "lo wor", "ld\x1b[201~x"},
			[]Counts{{Paste: 1, PasteBytes: 9}, {PasteBytes: 6}, {PasteBytes: 8, Printable: 1}},
		},
		{
			"a paste end split between reads",
			[]string{"\x1b[200~ab\x1b[2", "01~c"},
			[]Counts{{Paste: 1, PasteBytes: 11}, {PasteBytes: 3, Printable: 1}},
		},
		{
			"a paste with an ESC inside",
			[]string{"\x1b[200~a\x1b\x1b[201~"},
			[]Counts{{Paste: 1, PasteBytes: 14}},
		},
		{
			// Best effort: the ESC's read counts an escape, and the read
			// that completes the marker counts the paste.
			"a paste start split between reads",
			[]string{"\x1b[20", "0~ab\x1b[201~"},
			[]Counts{{Escape: 1}, {Paste: 1, PasteBytes: 10}},
		},
		{"a CSI 2000~ is not a paste", []string{"\x1b[2000~a"}, []Counts{{Escape: 1, Printable: 1}}},
		{
			"a dictated phrase in one read",
			[]string{"the quick brown fox "},
			[]Counts{{Printable: 20}},
		},
		{
			"a dictated phrase with accents and a full stop",
			[]string{"Café crème. "},
			[]Counts{{Printable: 12}},
		},
		{
			"typed keys and an edit in one read",
			[]string{"ab\x7f\x7fcd\r"},
			[]Counts{{Printable: 4, Backspace: 2, Enter: 1}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c Classifier
			for i, r := range tc.reads {
				got := c.Classify([]byte(r))
				if got != tc.want[i] {
					t.Errorf("read %d: got %+v, want %+v", i, got, tc.want[i])
				}
				if got.Sum() > len(r) || got.PasteBytes > len(r) {
					t.Errorf("read %d: counts %+v exceed %d bytes", i, got, len(r))
				}
			}
		})
	}
}
