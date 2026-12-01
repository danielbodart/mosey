package titlebar

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
)

// FuzzBarShowsOnlyPrintableBoundedText gives Bar a title, a directory URI
// and a container name that the remote program controls (§3.8). Whatever
// they are, each line is valid UTF-8 with only printable runes and no
// space at either end, and each line is bounded. The cleaned title is
// also stable: cleaning it again changes nothing.
func FuzzBarShowsOnlyPrintableBoundedText(f *testing.F) {
	f.Add("vim", "file://h/home/dan/src", "fedora", "blade", true)
	f.Add("a\x1b]0;x\x07\u202e", "file://h/a%1B%E2%80%AE", "\u2066n", "", false)
	f.Add(strings.Repeat("漢", 100), "file:///"+strings.Repeat("ü", 300), strings.Repeat("x", 300), "", false)
	f.Add(" \u00a0 ", "file://H/home/dan", "", "y", false)
	homes := map[string]string{"h": "/home/dan", "": "/"}
	f.Fuzz(func(t *testing.T, title, cwd, name, far string, root bool) {
		s := State{
			Title: title, Cwd: cwd, Container: screen.Container{Name: name},
			Root: root, FarRemote: far, Homes: homes,
		}
		h := Bar(s, false)
		check := func(what, line string, max int) {
			if len(line) > max {
				t.Fatalf("%s is %d bytes, more than %d: %q", what, len(line), max, line)
			}
			if !utf8.ValidString(line) {
				t.Fatalf("%s is not valid UTF-8: %q", what, line)
			}
			for _, r := range line {
				if r != ' ' && !printable(r) {
					t.Fatalf("%s has %U: %q", what, r, line)
				}
			}
			if strings.TrimSpace(line) != line {
				t.Fatalf("%s has a space at an end: %q", what, line)
			}
		}
		check("title", h.Title, MaxLine)
		check("subtitle", h.Subtitle, 2*MaxLine+len(separator))
		if again := Text(h.Title); again != h.Title {
			t.Fatalf("cleaning the title again gives %q, not %q", again, h.Title)
		}
		if root && h.Kind != Root {
			t.Fatalf("root shows as %v", h.Kind)
		}
	})
}
