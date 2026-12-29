package userenv

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// readers are the calls and values that read, or change, the process's
// environment or arguments, or that read a host fact (Host), by package.
// Only a main uses them (Dan, 2026-12-03; AGENTS.md, Style): it reads
// each once and gives it to app.Main, which parses it into a typed value.
//
// os.Getuid is not here. A check of a peer or a file owner compares with
// the kernel's own value, so it calls os.Getuid itself.
var readers = map[string][]string{
	"os": {
		"Args", "Environ", "Getenv", "LookupEnv", "ExpandEnv",
		"Setenv", "Unsetenv", "Clearenv",
		// These read HOME, XDG_CACHE_HOME, XDG_CONFIG_HOME and TMPDIR.
		"UserHomeDir", "UserCacheDir", "UserConfigDir", "TempDir",
		// The host facts.
		"Hostname", "Getwd", "Executable",
	},
	"os/user": {"Current", "Lookup", "LookupId", "LookupGroup", "LookupGroupId"},
	"syscall": {
		"Environ", "Getenv", "Setenv", "Unsetenv", "Clearenv", "Getwd",
		// The same reads in syscall on Windows.
		"GetEnvironmentVariable", "SetEnvironmentVariable", "GetCommandLine",
		"GetComputerName", "GetCurrentDirectory", "GetModuleFileName",
	},
	"golang.org/x/sys/unix": {"Getwd"},
	// The local time zone, which Go reads from TZ and the system's zone
	// file (Host.Zone).
	"time": {"Local"},
	// The Windows calls that read the environment, the command line or
	// a host fact [D: Dan, 2026-12-24: the Windows client].
	"golang.org/x/sys/windows": {
		"Getenv", "Setenv", "Unsetenv", "Clearenv", "Environ", "Getwd",
		"GetEnvironmentVariable", "SetEnvironmentVariable", "ExpandEnvironmentStrings",
		"GetCommandLine", "GetComputerName", "GetComputerNameEx", "GetCurrentDirectory",
		"GetModuleFileName", "GetUserNameEx", "GetUserProfileDirectory", "KnownFolderPath",
	},
}

// allowed are the files outside cmd/*/main.go that may read the
// environment or a host fact, each with the reason.
var allowed = map[string]string{
	"internal/testkit/sshdtest/sshdtest.go":       "a test helper: the throwaway sshd's far side gets the test's own PATH, to find its tools",
	"internal/testkit/netsim/mahimahi.go":         "test infrastructure no binary contains: the developer says where the Mahimahi traces are cached",
	"internal/testkit/uiowner/main.go":            "a test owner with its own main, never shipped: the socket the harness names",
	"internal/testkit/askpasstest/askpasstest.go": "a test's askpass program, never shipped: the test binary finds its script beside its own file and acts on its arguments",
	"scripts/dragsrc/main.go":                     "a test aid with its own main, never shipped: the harness's Wayland display",
	"scripts/vpointer/main.go":                    "a test aid with its own main, never shipped: the harness's Wayland display",
	"internal/server/emurole.go":                  "sets time.Local to UTC before the sandbox, so that no log loads the zone file; it reads no zone",
}

// TestOnlyMainReadsTheEnvironmentOrAHostFact parses every Go file of the
// module and of cmd/moseygui. It fails on a read of the environment, the
// arguments or a host fact outside cmd/*/main.go and the allowed files.
//
// It parses rather than greps, so that it follows an import under
// another name, catches a function value (os.Getenv passed on) as well as
// a call, and skips the comments and strings that name these functions.
//
// _test.go files are not checked: a test binary re-executes itself as a
// role and reads which one from its environment and arguments, and a
// harness finds its tools on PATH. A test also reads the host facts that
// a real tool, such as ssh -G, reads. What ships is what this guards; the
// tests of the parse functions build typed values instead.
func TestOnlyMainReadsTheEnvironmentOrAHostFact(t *testing.T) {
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
			// The spikes are records with modules of their own (AGENTS.md,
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
				t.Errorf("%s:%s reads the environment, the arguments or a host fact: only main does (give it the typed value it needs)", rel, r)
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

// envReads is each use of readers in the Go file file, as "LINE: NAME".
func envReads(t *testing.T, file string) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parsing %s: %v", file, err)
	}
	names := map[string]string{} // local name -> package path
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if _, ok := readers[p]; !ok {
			continue
		}
		// Each of readers' packages is named as its path's last element.
		name := path.Base(p)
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
// not one that a comment or a string names. It finds the host facts too,
// but not os.Getuid, which the checks of a peer or an owner use.
func TestTheGuardFindsEveryKindOfRead(t *testing.T) {
	src := `package p

import (
	osx "os"
	"os/exec"
	"os/user"
	u "os/user"
	"syscall"

	"golang.org/x/sys/unix"
	"golang.org/x/sys/windows"
)

// os.Getenv in a comment is not a read.
var s = "os.Getenv"
var get = osx.Getenv
var args = osx.Args

func f(c *exec.Cmd) {
	_, _ = osx.LookupEnv("X")
	_ = syscall.Environ()
	_ = c.Environ()
	_, _ = osx.Hostname()
	_, _ = u.Current()
	_, _ = user.LookupId("0")
	_, _ = unix.Getwd()
	_ = osx.Getuid()
}

var exe = osx.Executable
var wenv = windows.Getenv
`
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got := envReads(t, path)
	want := []string{
		"16: os.Getenv", "17: os.Args", "20: os.LookupEnv", "21: syscall.Environ", "22: c.Environ",
		"23: os.Hostname", "24: os/user.Current", "25: os/user.LookupId", "26: golang.org/x/sys/unix.Getwd", "30: os.Executable",
		"31: golang.org/x/sys/windows.Getenv",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
