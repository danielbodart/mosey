package testkit

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// prefix is the import path of this folder. A package under it is test
// support, so only tests and other testkit packages may import it.
const prefix = "github.com/danielbodart/mosey/internal/testkit"

// TestOnlyTestsImportTheTestkit parses the imports of every Go file of the
// module and of cmd/moseygui, which is under it. It fails on a non-test
// file outside internal/testkit that imports a testkit package: then
// test support would be linked into a binary that ships.
//
// It parses rather than greps, so that a comment or a string that names
// the path is not an import.
func TestOnlyTestsImportTheTestkit(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("not at the module root: %v", err)
	}
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// The spikes are records with modules of their own (CLAUDE.md,
			// Layout); the rest hold no Go of this module.
			if rel == "spikes" || rel == "dist" || rel == "testdata" || rel == "internal/testkit" ||
				strings.HasPrefix(d.Name(), ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		checked++
		for _, imp := range testkitImports(t, path) {
			t.Errorf("%s imports %s: only tests may import internal/testkit", rel, imp)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked only %d files: is the walk wrong?", checked)
	}
}

// testkitImports is each import of a testkit package in the Go file file.
func testkitImports(t *testing.T, file string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parsing %s: %v", file, err)
	}
	var found []string
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			found = append(found, p)
		}
	}
	return found
}

// The guard finds an import under another name and a blank import, and
// not a comment, a string or a path that only starts the same.
func TestTheGuardFindsEveryTestkitImport(t *testing.T) {
	src := `package p

// "github.com/danielbodart/mosey/internal/testkit/netsim" in a comment.
import (
	n "github.com/danielbodart/mosey/internal/testkit/netsim"
	_ "github.com/danielbodart/mosey/internal/testkit/guiload"
	"github.com/danielbodart/mosey/internal/testkitother"
)

var s = "github.com/danielbodart/mosey/internal/testkit/sshdtest"
var _ = n.New
`
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got := testkitImports(t, path)
	want := []string{prefix + "/netsim", prefix + "/guiload"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
