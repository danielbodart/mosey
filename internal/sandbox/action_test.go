package sandbox

import (
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// D22 locks Kill on amd64, and every green commit is a release (D10), so
// check fails on any build whose amd64 action is anything else (server.md
// §6.1).
func TestReleaseAction(t *testing.T) {
	for _, arch := range []Arch{AMD64, ARM64} {
		if builtAction[arch] != Kill {
			t.Errorf("%s is built with %s; a release needs kill (D22)", arch, builtAction[arch])
		}
	}
}

func TestEveryArchitectureHasABuiltAction(t *testing.T) {
	for _, arch := range arches {
		if _, ok := builtAction[arch]; !ok {
			t.Errorf("%s has no action", arch)
		}
	}
}

// A release build takes no action from the environment (server.md §6.1).
func TestAReleaseBuildIgnoresTheSoakAction(t *testing.T) {
	if soakBuild {
		t.Skip("a soak build")
	}
	if got := ParseAction(userenv.New([]string{"MOSEY_SOAK_ACTION=log"})); got != DefaultAction() {
		t.Errorf("got %s", got)
	}
}

func TestASoakBuildTakesTheSoakAction(t *testing.T) {
	if !soakBuild {
		t.Skip("a release build")
	}
	if got := ParseAction(userenv.New([]string{"MOSEY_SOAK_ACTION=log"})); got != Log {
		t.Errorf("got %s", got)
	}
	if got := ParseAction(userenv.New([]string{"MOSEY_SOAK_ACTION=nonsense"})); got != DefaultAction() {
		t.Errorf("got %s", got)
	}
}

func TestEveryActionIsParsedFromItsName(t *testing.T) {
	for _, a := range []Action{Kill, Errno, Log, Trap} {
		if got, ok := parseActionName(a.String()); !ok || got != a {
			t.Errorf("%s: %s %v", a, got, ok)
		}
	}
}

// FuzzParseActionName round-trips with String: a name is taken exactly
// when it is one an Action prints, and gives that Action.
func FuzzParseActionName(f *testing.F) {
	for _, s := range []string{"kill", "errno", "log", "trap", "unknown", "KILL", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		a, ok := parseActionName(name)
		if ok != (a.String() == name) || !ok && a != 0 {
			t.Fatalf("%q: %s %v", name, a, ok)
		}
	})
}
