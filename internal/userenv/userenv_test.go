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
	if d != (Dirs{Temp: "/tmp", SSHSystem: "/etc/ssh"}) {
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
	want := Dirs{Home: "/h", State: "/h/.local/state", Config: "/h/.config", Runtime: "/run/user/1", Temp: "/var/tmp", SSHSystem: "/etc/ssh"}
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
		fuzzParse(t, list)
		fuzzParseWindows(t, list)
	})
}

// fuzzParse is FuzzParse's check of the unix rules.
func fuzzParse(t *testing.T, list []string) {
	{
		ref := map[string]string{}
		for _, kv := range list {
			if k, v, ok := strings.Cut(kv, "="); ok {
				if _, seen := ref[k]; !seen {
					ref[k] = v
				}
			}
		}
		e := NewFor(list, "linux")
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
	}
}

// fuzzParseWindows is FuzzParse's check of the Windows rules: a name
// matches in any case, the first entry wins, and every directory is
// absolute on Windows or "".
func fuzzParseWindows(t *testing.T, list []string) {
	// ref is the reference rule: the first entry whose name is the same
	// in any case.
	ref := func(name string) (string, bool) {
		for _, kv := range list {
			if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, name) {
				return v, true
			}
		}
		return "", false
	}
	get := func(name string) string { v, _ := ref(name); return v }
	e := NewFor(list, "windows")
	for _, kv := range list {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		want, _ := ref(k)
		for _, name := range []string{k, swapASCIICase(k)} {
			if got, ok := e.Lookup(name); !ok || got != want {
				t.Fatalf("Lookup(%q) = %q, %v; want %q", name, got, ok, want)
			}
			if _, ok := e.Without(name).Lookup(k); ok {
				t.Fatalf("Without(%q) kept %q", name, k)
			}
		}
	}
	d := ParseDirs(e)
	for _, p := range []string{d.Home, d.State, d.Config, d.Runtime} {
		if p != "" && !IsAbs("windows", p) {
			t.Fatalf("%q is not absolute: %+v", p, d)
		}
	}
	if !IsAbs("windows", d.Temp) || !IsAbs("windows", d.SSHSystem) {
		t.Fatalf("Temp %q, SSHSystem %q", d.Temp, d.SSHSystem)
	}
	if d.State == "" && (IsAbs("windows", get("XDG_STATE_HOME")) || IsAbs("windows", get("LOCALAPPDATA")) || d.Home != "") {
		t.Fatalf("no State from %q", list)
	}
	sock, set := ref("SSH_AUTH_SOCK")
	if !set {
		sock = WindowsAgentPipe
	}
	if a := ParseAgent(e).Socket; a != sock {
		t.Fatalf("Agent %q, want %q", a, sock)
	}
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

// swapASCIICase is s with each ASCII letter in the other case.
func swapASCIICase(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'a' <= c|0x20 && c|0x20 <= 'z' {
			b[i] ^= 0x20
		}
	}
	return string(b)
}

// The Windows rules, checked on any OS through NewFor [D: Dan,
// 2026-12-24].

func TestWindowsNamesMatchInAnyCase(t *testing.T) {
	e := NewFor([]string{"Path=C:\\bin", "path=other", "TERM=x"}, "windows")
	if v := e.Get("PATH"); v != `C:\bin` {
		t.Errorf("PATH = %q", v)
	}
	if got := e.Without("PATH").List(); !slices.Equal(got, []string{"TERM=x"}) {
		t.Errorf("Without(PATH) = %q", got)
	}
	if _, ok := NewFor([]string{"Path=x"}, "linux").Lookup("PATH"); ok {
		t.Error("on linux Path is PATH")
	}
}

func TestWindowsDirsComeFromTheProfileVariables(t *testing.T) {
	d := ParseDirs(NewFor([]string{
		`USERPROFILE=C:\Users\u`, `HOME=/c/Users/u`, `LOCALAPPDATA=C:\Users\u\AppData\Local`,
		`APPDATA=C:\Users\u\AppData\Roaming`, `TEMP=C:\Users\u\AppData\Local\Temp`, `ProgramData=D:\PD`,
	}, "windows"))
	want := Dirs{
		Home: `C:\Users\u`, State: `C:\Users\u\AppData\Local`, Config: `C:\Users\u\AppData\Roaming`,
		Temp: `C:\Users\u\AppData\Local\Temp`, SSHSystem: `D:\PD\ssh`,
	}
	if d != want {
		t.Errorf("got %+v, want %+v", d, want)
	}
}

func TestWindowsXDGVariablesStillWin(t *testing.T) {
	d := ParseDirs(NewFor([]string{`XDG_STATE_HOME=C:/s`, `XDG_CONFIG_HOME=\\srv\c`, `LOCALAPPDATA=C:\l`, `APPDATA=C:\a`}, "windows"))
	if d.State != `C:/s` || d.Config != `\\srv\c` {
		t.Errorf("got %+v", d)
	}
}

func TestWindowsDirsFallBackToTheProfile(t *testing.T) {
	d := ParseDirs(NewFor([]string{`USERPROFILE=C:\Users\u\`}, "windows"))
	want := Dirs{
		Home: `C:\Users\u\`, State: `C:\Users\u\AppData\Local`, Config: `C:\Users\u\AppData\Roaming`,
		Temp: `C:\Users\u\AppData\Local\Temp`, SSHSystem: `C:\ProgramData\ssh`,
	}
	if d != want {
		t.Errorf("got %+v, want %+v", d, want)
	}
}

func TestWindowsDropsAnMSYSHomeAndNeverGivesNoTemp(t *testing.T) {
	d := ParseDirs(NewFor([]string{"HOME=/c/Users/u", `SystemRoot=C:\WINDOWS`}, "windows"))
	if d.Home != "" || d.State != "" || d.Config != "" || d.Temp != `C:\WINDOWS\Temp` {
		t.Errorf("got %+v", d)
	}
	if d := ParseDirs(NewFor(nil, "windows")); d.Temp != `C:\Windows\Temp` {
		t.Errorf("got %+v", d)
	}
}

func TestIsAbsKnowsEachOSsRules(t *testing.T) {
	for _, c := range []struct {
		goos, p string
		want    bool
	}{
		{"linux", "/x", true},
		{"linux", `C:\x`, false},
		{"darwin", "x", false},
		{"windows", `C:\x`, true},
		{"windows", `c:/x`, true},
		{"windows", `C:`, false},
		{"windows", `C:x`, false},
		{"windows", `\x`, false},
		{"windows", `/x`, false},
		{"windows", `\\srv\share`, true},
		{"windows", `\\.\pipe\a`, true},
		{"windows", `//./pipe/a`, true},
		{"windows", `\\\x`, false},
		{"windows", `1:\x`, false},
	} {
		if got := IsAbs(c.goos, c.p); got != c.want {
			t.Errorf("IsAbs(%q, %q) = %v", c.goos, c.p, got)
		}
	}
}

func TestWindowsLoginFallsBackToUSERNAME(t *testing.T) {
	if l := ParseLogin(NewFor([]string{"USERNAME=u"}, "windows")); l.User != "u" {
		t.Errorf("got %+v", l)
	}
	if l := ParseLogin(NewFor([]string{"USER=a", "USERNAME=b"}, "windows")); l.User != "a" {
		t.Errorf("got %+v", l)
	}
	if l := ParseLogin(NewFor([]string{"USERNAME=u"}, "linux")); l.User != "" {
		t.Errorf("got %+v", l)
	}
}

func TestLoginNameDropsTheWindowsDomain(t *testing.T) {
	for _, c := range []struct{ goos, in, want string }{
		{"windows", `DESKTOP-1\dan`, "dan"},
		{"windows", "dan", "dan"},
		{"linux", `a\b`, `a\b`},
	} {
		if got := LoginName(c.goos, c.in); got != c.want {
			t.Errorf("LoginName(%q, %q) = %q", c.goos, c.in, got)
		}
	}
}

func TestWindowsAgentDefaultsToTheServicePipe(t *testing.T) {
	if a := ParseAgent(NewFor(nil, "windows")); a.Socket != WindowsAgentPipe {
		t.Errorf("got %+v", a)
	}
	// A set SSH_AUTH_SOCK wins, even when empty.
	if a := ParseAgent(NewFor([]string{"SSH_AUTH_SOCK="}, "windows")); a.Socket != "" {
		t.Errorf("got %+v", a)
	}
	if a := ParseAgent(NewFor(nil, "linux")); a.Socket != "" {
		t.Errorf("got %+v", a)
	}
}

func TestTerminalDefaultsAddTERMAndCOLORTERMOnlyOnWindows(t *testing.T) {
	e := TerminalDefaults(NewFor([]string{"COLORTERM=", "A=1"}, "windows"))
	if e.Get("TERM") != "xterm-256color" || e.Get("COLORTERM") != "truecolor" || e.Get("A") != "1" {
		t.Errorf("got %q", e.List())
	}
	if e := TerminalDefaults(NewFor([]string{"term=vt100"}, "windows")); e.Get("TERM") != "vt100" {
		t.Errorf("a set TERM changed: %q", e.List())
	}
	if e := TerminalDefaults(NewFor(nil, "linux")); len(e.List()) != 0 {
		t.Errorf("linux got %q", e.List())
	}
}
