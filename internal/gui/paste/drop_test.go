package paste

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestADropGivesEachFileURIAsItsPath(t *testing.T) {
	cases := []struct {
		list string
		want []string
	}{
		{"", nil},
		{"file:///tmp/a\r\n", []string{"/tmp/a"}},
		{"file:///tmp/a%20b\r\nfile://localhost/x%27y\r\n", []string{"/tmp/a b", "/x'y"}},
		{"# a comment\r\n\r\nfile:///no-crlf", []string{"/no-crlf"}},
		{"file:///lf-only\nfile:///b\n", []string{"/lf-only", "/b"}},
		// Not a local file: the URI stays as it is.
		{"https://example.com/a?b#c\r\n", []string{"https://example.com/a?b#c"}},
		{"file://host/share/a\r\n", []string{"file://host/share/a"}},
		{"file:relative\r\nfile://\r\nfile:///a?q\r\nfile:///a?\r\n", []string{"file:relative", "file://", "file:///a?q", "file:///a?"}},
		{"file:///bad%zz\r\n", []string{"file:///bad%zz"}},
	}
	for _, c := range cases {
		if got := DropPaths(c.list); !slices.Equal(got, c.want) {
			t.Errorf("DropPaths(%q) = %q, want %q", c.list, got, c.want)
		}
	}
}

func TestADroppedFileGivesTheQuotedPathToPaste(t *testing.T) {
	got := QuotePath(DropPaths("file:///tmp/it%27s%20here\r\nfile:///x\r\n")...)
	if want := `'/tmp/it'\''s here' '/x' `; got != want {
		t.Errorf("the drop's text is %q, want %q", got, want)
	}
}

func FuzzDroppedFileURIsGiveBackTheirPaths(f *testing.F) {
	for _, s := range []string{
		"/tmp/a", "/tmp/a b\x00/x", "/it's", "//host/x", "/a?b#c\x00/%20",
		"/a\r\nb", "/\x00/", "/é/\xff",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, joined string) {
		// A path cannot hold NUL, so NUL separates the paths. A drop
		// gives absolute paths.
		paths := strings.Split(joined, "\x00")
		var list strings.Builder
		for i, p := range paths {
			if !strings.HasPrefix(p, "/") {
				paths[i] = "/" + p
			}
			// As the Gio fork writes a drop (app/drop.go, G14).
			list.WriteString((&url.URL{Scheme: "file", Path: paths[i]}).String())
			list.WriteString("\r\n")
		}
		if got := DropPaths(list.String()); !slices.Equal(got, paths) {
			t.Fatalf("DropPaths(%q) = %q, want %q", list.String(), got, paths)
		}
	})
}

func FuzzADropGivesOneNonEmptyPathForEachURILine(f *testing.F) {
	for _, s := range []string{
		"", "file:///a\r\n", "#c\r\n\r\nx\n", "file://\r\n", "file:///%zz", "\r", "\n\n#\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, list string) {
		want := 0
		for line := range strings.Lines(list) {
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			if line != "" && line[0] != '#' {
				want++
			}
		}
		got := DropPaths(list)
		if len(got) != want {
			t.Fatalf("DropPaths(%q) = %q: %d paths, want %d", list, got, len(got), want)
		}
		for _, p := range got {
			if p == "" {
				t.Fatalf("DropPaths(%q) = %q: an empty path", list, got)
			}
		}
	})
}
