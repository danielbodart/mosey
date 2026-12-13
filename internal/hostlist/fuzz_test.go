package hostlist

import (
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// FuzzParse checks the hosts file's parser (ui.md §7.1, §16): an
// accepted file gives at most MaxNames valid names, each once, which
// Format and Parse give back; a refused file gives no names; and With on
// what it gave keeps the file within what Parse takes, with the new name
// last.
func FuzzParse(f *testing.F) {
	f.Add([]byte("dan-mac\nbox\n"), "new")
	f.Add([]byte("a\n\nb\na"), "a")
	f.Add([]byte("u@h\n"), "x")
	f.Add([]byte("-oProxyCommand=x\n"), "y")
	f.Add([]byte(" a\n"), "z")
	f.Add([]byte("\xff\xfe\n"), "\xc3")
	f.Add([]byte(strings.Repeat("h\n", 3)), strings.Repeat("x", 255))
	f.Fuzz(func(t *testing.T, b []byte, add string) {
		names, err := Parse(b)
		if err != nil {
			if names != nil {
				t.Fatalf("a refused file gave names %q", names)
			}
			return
		}
		if len(b) > MaxFile || len(names) > MaxNames {
			t.Fatalf("accepted %d bytes and %d names", len(b), len(names))
		}
		seen := map[string]bool{}
		for _, n := range names {
			// tlv.ValidText is the UI's string rule (ui.md §4.2): the name
			// shows as a label, so the socket must take it.
			if !sshconfig.ValidHost(n) || !tlv.ValidText(n) || seen[n] {
				t.Fatalf("name %q is not valid, not UI text, or comes twice", n)
			}
			seen[n] = true
		}
		again, err := Parse(Format(names))
		if err != nil || !slices.Equal(again, names) {
			t.Fatalf("round trip gave %q, %v; want %q", again, err, names)
		}
		if !sshconfig.ValidHost(add) {
			return
		}
		was := slices.Clone(names)
		out := With(names, add)
		if !slices.Equal(names, was) {
			t.Fatal("With changed its input")
		}
		if out[len(out)-1] != add && !slices.Contains(names, add) {
			t.Fatalf("With did not put %q last", add)
		}
		back, err := Parse(Format(out))
		if err != nil || !slices.Equal(back, out) {
			t.Fatalf("With gave a file that Parse does not give back: %v", err)
		}
	})
}
