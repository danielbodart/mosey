package userenv

import (
	"go/ast"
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

// readers are the calls and values that read, or change, the process's
// environment or arguments, by package. Only a main uses them (Dan,
// 2026-12-03; CLAUDE.md, Style): it reads both once and gives them to
// app.Main, which parses them into typed values.
var readers = map[string][]string{
	"os": {
		"Args", "Environ", "Getenv", "LookupEnv", "ExpandEnv",
		"Setenv", "Unsetenv", "Clearenv",
		// These read HOME, XDG_CACHE_HOME, XDG_CONFIG_HOME and TMPDIR.
		"UserHomeDir", "UserCacheDir", "UserConfigDir", "TempDir",
	},
	"syscall": {"Environ", "Getenv", "Setenv", "Unsetenv", "Clearenv"},
}

// allowed are the files outside cmd/*/main.go that may read the
// environment, each with the reason.
var allowed = map[string]string{
	"internal/sshdtest/sshdtest.go": "a test helper: the throwaway sshd's far side gets the test's own PATH, to find its tools",
	"internal/netsim/mahimahi.go":   "test infrastructure no binary contains: the developer says where the Mahimahi traces are cached",
	"scripts/dragsrc/main.go":       "a test aid with its own main, never shipped: the harness's Wayland display",
	"scripts/vpointer/main.go":      "a test aid with its own main, never shipped: the harness's Wayland display",
}

// TestOnlyMainReadsTheEnvironment parses every Go file of the module and
// of cmd/moseygui and fails on a read of the environment or the
// arguments outside cmd/*/main.go and the allowed files.
//
// It parses rather than greps, so that it follows an import under
// another name, catches a function value (os.Getenv passed on) as well as
// a call, and skips the comments and strings that name these functions.
//
// _test.go files are not checked: a test binary re-executes itself as a
// role and reads which one from its environment and arguments, and a
// harness finds its tools on PATH. What ships is what this guards; the
// tests of the parse functions build typed values instead.
func TestOnlyMainReadsTheEnvironment(t *testing.T) {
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
			if rel == "spikes" || rel == "dist" || rel == "testdata" || strings.HasPrefix(d.Name(), ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		if dir, file := filepath.Split(rel); file == "main.go" && strings.HasPrefix(dir, "cmd/") && strings.Count(dir, "/") == 2 {
			return nil
		}
		checked++
		for _, r := range envReads(t, path) {
			if _, ok := allowed[rel]; !ok {
				t.Errorf("%s:%s reads the environment or the arguments: only main does (give it the typed value it needs)", rel, r)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("checked only %d files: is the walk wrong?", checked)
	}
	for f := range allowed {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("%s is allowed but is gone: take it off the list", f)
		}
	}
}

// envReads is each use in the file at path of readers, as "LINE: NAME".
func envReads(t *testing.T, path string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	names := map[string]string{} // local name -> package path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if _, ok := readers[p]; !ok {
			continue
		}
		name := p
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[name] = p
	}
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		// exec.Cmd's Environ method reads this process's environment when
		// Env is nil, as os.Environ does.
		if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 0 {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Environ" {
				if x, ok := sel.X.(*ast.Ident); !ok || names[x.Name] == "" {
					found = append(found, strconv.Itoa(fset.Position(sel.Pos()).Line)+": "+exprString(sel))
				}
			}
			return true
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if p, ok := names[x.Name]; ok && slices.Contains(readers[p], sel.Sel.Name) {
			found = append(found, strconv.Itoa(fset.Position(sel.Pos()).Line)+": "+p+"."+sel.Sel.Name)
		}
		return true
	})
	return found
}

func exprString(sel *ast.SelectorExpr) string {
	if x, ok := sel.X.(*ast.Ident); ok {
		return x.Name + "." + sel.Sel.Name
	}
	return "(...)." + sel.Sel.Name
}

// The guard finds a read under another import name and as a value, and
// not one that a comment or a string names.
func TestTheGuardFindsEveryKindOfRead(t *testing.T) {
	src := `package p

import (
	osx "os"
	"os/exec"
	"syscall"
)

// os.Getenv in a comment is not a read.
var s = "os.Getenv"
var get = osx.Getenv
var args = osx.Args

func f(c *exec.Cmd) {
	_, _ = osx.LookupEnv("X")
	_ = syscall.Environ()
	_ = c.Environ()
}
`
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got := envReads(t, path)
	want := []string{"11: os.Getenv", "12: os.Args", "15: os.LookupEnv", "16: syscall.Environ", "17: c.Environ"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
