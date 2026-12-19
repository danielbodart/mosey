package userenv

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTheFirstOfTwoEntriesWinsAsInGetenv(t *testing.T) {
	e := New([]string{"A=1", "B=", "A=2", "NOEQUALS"})
	if v, ok := e.Lookup("A"); v != "1" || !ok {
		t.Errorf("A = %q, %v", v, ok)
	}
	if v, ok := e.Lookup("B"); v != "" || !ok {
		t.Errorf("B = %q, %v; want set and empty", v, ok)
	}
	if _, ok := e.Lookup("NOEQUALS"); ok {
		t.Error("an entry with no = is set")
	}
	if _, ok := e.Lookup("C"); ok {
		t.Error("C is set")
	}
}

func TestNewAndListCopyTheList(t *testing.T) {
	list := []string{"A=1"}
	e := New(list)
	list[0] = "A=changed"
	got := e.List()
	got[0] = "A=also changed"
	if e.Get("A") != "1" {
		t.Errorf("A = %q", e.Get("A"))
	}
	if (Environ{}).List() == nil {
		t.Error("the zero Environ's List is nil, which exec reads as this process's environment")
	}
}

func TestWithoutDropsEveryEntryOfTheNames(t *testing.T) {
	e := New([]string{"A=1", "B=2", "A=3", "C=4"}).Without("A", "C")
	if got := e.List(); !slices.Equal(got, []string{"B=2"}) {
		t.Errorf("got %q", got)
	}
}

func TestDirsTakeOnlyAbsolutePaths(t *testing.T) {
	d := ParseDirs(New([]string{"HOME=home", "XDG_STATE_HOME=state", "XDG_CONFIG_HOME=config", "XDG_RUNTIME_DIR=run", "TMPDIR=tmp"}))
	if d != (Dirs{Temp: "/tmp"}) {
		t.Errorf("got %+v", d)
	}
}

func TestStateFallsBackToHome(t *testing.T) {
	d := ParseDirs(New([]string{"HOME=/home/u"}))
	if d.State != "/home/u/.local/state" || d.Home != "/home/u" {
		t.Errorf("got %+v", d)
	}
	d = ParseDirs(New([]string{"HOME=/home/u", "XDG_STATE_HOME=/s"}))
	if d.State != "/s" {
		t.Errorf("got %+v", d)
	}
}

func TestConfigFallsBackToHome(t *testing.T) {
	d := ParseDirs(New([]string{"HOME=/home/u"}))
	if d.Config != "/home/u/.config" {
		t.Errorf("got %+v", d)
	}
	d = ParseDirs(New([]string{"HOME=/home/u", "XDG_CONFIG_HOME=/c"}))
	if d.Config != "/c" {
		t.Errorf("got %+v", d)
	}
	if d = ParseDirs(New([]string{"XDG_CONFIG_HOME=/c"})); d.Config != "/c" {
		t.Errorf("got %+v", d)
	}
}

func TestDirsAreAsSet(t *testing.T) {
	d := ParseDirs(New([]string{"HOME=/h", "XDG_RUNTIME_DIR=/run/user/1", "TMPDIR=/var/tmp"}))
	want := Dirs{Home: "/h", State: "/h/.local/state", Config: "/h/.config", Runtime: "/run/user/1", Temp: "/var/tmp"}
	if d != want {
		t.Errorf("got %+v, want %+v", d, want)
	}
}

func TestLoginShellMustBeAbsolute(t *testing.T) {
	if l := ParseLogin(New([]string{"USER=u", "SHELL=bash"})); l != (Login{User: "u"}) {
		t.Errorf("got %+v", l)
	}
	if l := ParseLogin(New([]string{"SHELL=/bin/zsh"})); l.Shell != "/bin/zsh" {
		t.Errorf("got %+v", l)
	}
}

func TestAgentIsSSHAuthSock(t *testing.T) {
	if a := ParseAgent(New([]string{"SSH_AUTH_SOCK=/run/a.sock"})); a.Socket != "/run/a.sock" {
		t.Errorf("got %+v", a)
	}
	if a := ParseAgent(New(nil)); a.Socket != "" {
		t.Errorf("got %+v", a)
	}
}

func TestSearchPathSplitsAsAShellDoes(t *testing.T) {
	if p := ParseSearchPath(New([]string{"PATH=/a::/b"})); !slices.Equal(p, SearchPath{"/a", "", "/b"}) {
		t.Errorf("got %q", p)
	}
	if p := ParseSearchPath(New(nil)); p != nil {
		t.Errorf("got %q", p)
	}
}

// FuzzParse checks every parse of this package against a reference
// reading of the same list: the first entry of a name wins, every
// directory is absolute or "", and nothing panics.
func FuzzParse(f *testing.F) {
	f.Add("HOME=/h\x00XDG_STATE_HOME=s\x00HOME=/other\x00PATH=/a:/b\x00TMPDIR=")
	f.Add("XDG_RUNTIME_DIR=/run/user/1\x00SHELL=/bin/sh\x00USER=me\x00SSH_AUTH_SOCK=/a")
	f.Add("=\x00==\x00A")
	f.Fuzz(func(t *testing.T, joined string) {
		list := strings.Split(joined, "\x00")
		ref := map[string]string{}
		for _, kv := range list {
			if k, v, ok := strings.Cut(kv, "="); ok {
				if _, seen := ref[k]; !seen {
					ref[k] = v
				}
			}
		}
		e := New(list)
		for k, want := range ref {
			if got, ok := e.Lookup(k); !ok || got != want {
				t.Fatalf("Lookup(%q) = %q, %v; want %q", k, got, ok, want)
			}
		}
		if !slices.Equal(e.List(), list) {
			t.Fatal("List is not the list")
		}
		d := ParseDirs(e)
		for _, p := range []string{d.Home, d.State, d.Config, d.Runtime} {
			if p != "" && !filepath.IsAbs(p) {
				t.Fatalf("%q is not absolute: %+v", p, d)
			}
		}
		if !filepath.IsAbs(d.Temp) {
			t.Fatalf("Temp %q", d.Temp)
		}
		if d.Home != "" && d.Home != ref["HOME"] {
			t.Fatalf("Home %q, HOME %q", d.Home, ref["HOME"])
		}
		if d.State == "" && (filepath.IsAbs(ref["XDG_STATE_HOME"]) || filepath.IsAbs(ref["HOME"])) {
			t.Fatalf("no State from %q", list)
		}
		if d.Config == "" && (filepath.IsAbs(ref["XDG_CONFIG_HOME"]) || filepath.IsAbs(ref["HOME"])) {
			t.Fatalf("no Config from %q", list)
		}
		l := ParseLogin(e)
		if l.User != ref["USER"] || l.Shell != "" && l.Shell != ref["SHELL"] {
			t.Fatalf("Login %+v", l)
		}
		if ParseAgent(e).Socket != ref["SSH_AUTH_SOCK"] {
			t.Fatal("Agent")
		}
		if got := strings.Join(ParseSearchPath(e), ":"); got != ref["PATH"] {
			t.Fatalf("SearchPath %q, PATH %q", got, ref["PATH"])
		}
		for k := range ref {
			if _, ok := e.Without(k).Lookup(k); ok {
				t.Fatalf("Without(%q) kept it", k)
			}
		}
	})
}

// jump.md §12.1: hand-up is tried only when MOSEY_UI is an absolute path.
func TestMoseyUIIsTakenOnlyAsAnAbsolutePath(t *testing.T) {
	if u := ParseUI(New([]string{"MOSEY_UI=/run/user/1/mosey/ab/ui.sock"})); u.Socket != "/run/user/1/mosey/ab/ui.sock" {
		t.Errorf("got %+v", u)
	}
	for _, v := range []string{"MOSEY_UI=ui.sock", "MOSEY_UI=", "OTHER=/x"} {
		if u := ParseUI(New([]string{v})); u != (UI{}) {
			t.Errorf("%s gives %+v", v, u)
		}
	}
}

func TestParseAskpassReadsSSHsVariables(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want Askpass
	}{
		{nil, Askpass{}},
		{[]string{"SSH_ASKPASS=/bin/ap", "SSH_ASKPASS_REQUIRE=FORCE"}, Askpass{Program: "/bin/ap", Require: "force"}},
		{[]string{"SSH_ASKPASS=", "SSH_ASKPASS_REQUIRE=bogus", "DISPLAY="}, Askpass{}},
		{[]string{"SSH_ASKPASS_REQUIRE=Prefer", "WAYLAND_DISPLAY=wayland-0"}, Askpass{Require: "prefer", Display: true}},
		{[]string{"SSH_ASKPASS_REQUIRE=never", "DISPLAY=:0"}, Askpass{Require: "never", Display: true}},
	} {
		if got := ParseAskpass(New(c.env)); got != c.want {
			t.Errorf("%q: %+v, want %+v", c.env, got, c.want)
		}
	}
}
