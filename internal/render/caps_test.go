package render_test

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/emu"
	"github.com/danielbodart/mosey/internal/render"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/userenv"
)

// environ is the Environ of the map, as main would read it on Linux. The
// tests give the OS, so that they say the same on every OS.
func environ(m map[string]string) userenv.Environ {
	return environFor(m, "linux")
}

func environFor(m map[string]string, goos string) userenv.Environ {
	var list []string
	for k, v := range m {
		list = append(list, k+"="+v)
	}
	return userenv.NewFor(list, goos)
}

// A Windows console sets no TERM, no COLORTERM and no UTF-8 locale, but
// takes all three in its virtual terminal mode. Only Windows Terminal,
// which sets WT_SESSION, takes OSC 8 [D: Dan, 2026-12-24].
func TestAWindowsConsoleHasColourAndUTF8AndWindowsTerminalHasLinks(t *testing.T) {
	caps := render.ParseCapabilities(environFor(nil, "windows"))
	if !caps.TrueColor || !caps.Colors256 || !caps.UTF8 || caps.Hyperlinks {
		t.Errorf("console host: %+v", caps)
	}
	caps = render.ParseCapabilities(environFor(map[string]string{"WT_SESSION": "0b1e"}, "windows"))
	if !caps.TrueColor || !caps.UTF8 || !caps.Hyperlinks {
		t.Errorf("Windows Terminal: %+v", caps)
	}
	if caps := render.ParseCapabilities(environFor(map[string]string{"WT_SESSION": "0b1e"}, "linux")); caps.UTF8 || caps.Colors256 || caps.Hyperlinks {
		t.Errorf("linux with WT_SESSION: %+v", caps)
	}
}

func TestLocaleParsing(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		utf8 bool
	}{
		{map[string]string{"LANG": "en_US.UTF-8"}, true},
		{map[string]string{"LANG": "C.utf8"}, true},
		{map[string]string{"LANG": "en_GB.utf-8@euro"}, true},
		{map[string]string{"LANG": "de_DE@euro"}, false},
		{map[string]string{"LANG": "de_DE.ISO-8859-1"}, false},
		{map[string]string{"LANG": "C"}, false},
		{map[string]string{"LANG": "POSIX"}, false},
		{map[string]string{}, false},
		{map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, false},
		{map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "C"}, true},
		{map[string]string{"LC_ALL": "", "LC_CTYPE": "en_US.UTF-8", "LANG": "C"}, true},
	} {
		if got := render.UTF8Locale(environ(c.env)); got != c.utf8 {
			t.Errorf("%v: %v, want %v", c.env, got, c.utf8)
		}
	}
}

func TestCapabilitiesFromTheEnvironment(t *testing.T) {
	caps := render.ParseCapabilities(environ(map[string]string{"TERM": "xterm-kitty", "COLORTERM": "truecolor", "LANG": "en_US.UTF-8"}))
	if !caps.TrueColor || !caps.Colors256 || !caps.Hyperlinks || !caps.UTF8 {
		t.Fatalf("kitty: %+v", caps)
	}
	caps = render.ParseCapabilities(environ(map[string]string{"TERM": "vt100"}))
	if caps.TrueColor || caps.Colors256 || caps.Hyperlinks || caps.UTF8 {
		t.Fatalf("vt100: %+v", caps)
	}
}

func TestVTEAndTermProgramTakeLinks(t *testing.T) {
	for _, env := range []map[string]string{{"VTE_VERSION": "7600"}, {"TERM_PROGRAM": "WezTerm"}, {"TERM": "foot"}} {
		if !render.ParseCapabilities(environ(env)).Hyperlinks {
			t.Errorf("%v: no hyperlinks", env)
		}
	}
}

// Styled underlines and SGR 58 are written only to a terminal whose own
// docs say it takes them [D: Dan, 2026-12-13].
func TestStyledUnderlinesOnlyForTerminalsKnownToTakeThem(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"TERM": "xterm-kitty"}, true},
		{map[string]string{"TERM": "xterm-ghostty"}, true},
		{map[string]string{"TERM": "foot"}, true},
		{map[string]string{"TERM": "foot-extra"}, true},
		{map[string]string{"TERM": "wezterm"}, true},
		{map[string]string{"TERM": "alacritty"}, true},
		{map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "WezTerm"}, true},
		{map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "ghostty"}, true},
		{map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "5200"}, true},
		{map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "8401"}, true},
		{map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "5102"}, false},
		{map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "x"}, false},
		{map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "iTerm.app"}, false},
		{map[string]string{"TERM": "xterm-256color"}, false},
		{map[string]string{"TERM": "screen-256color"}, false},
		{map[string]string{"TERM": "screen-256color", "VTE_VERSION": "8401"}, false},
		{map[string]string{"TERM": "tmux-256color", "TERM_PROGRAM": "WezTerm"}, false},
	} {
		if got := render.ParseCapabilities(environ(c.env)).StyledUnderlines; got != c.want {
			t.Errorf("%v: %v, want %v", c.env, got, c.want)
		}
	}
}

// FuzzParseCapabilities agrees with a reference reading of the
// variables, written from the doc comment rather than the code, by the
// unix rules and by the Windows rules.
func FuzzParseCapabilities(f *testing.F) {
	f.Add("xterm-256color", "truecolor", "", "", "", "", "en_US.UTF-8", "")
	f.Add("xterm-kitty", "24BIT", "vscode", "1", "C", "", "", "")
	f.Add("vt100", "", "", "", "", "de_DE.utf8@euro", "C", "0b1e")
	f.Add("", "", "WezTerm", "", "", "", "", "")
	f.Fuzz(func(t *testing.T, term, colorterm, program, vte, lcAll, lcCtype, lang, wt string) {
		env := map[string]string{"TERM": term, "COLORTERM": colorterm, "TERM_PROGRAM": program, "VTE_VERSION": vte, "LC_ALL": lcAll, "LC_CTYPE": lcCtype, "LANG": lang, "WT_SESSION": wt}
		for _, v := range env {
			// A value with a NUL is not one main could read.
			if strings.ContainsRune(v, 0) {
				t.Skip()
			}
		}
		if got, want := render.ParseCapabilities(environ(env)), refCapabilities(env, false); got != want {
			t.Fatalf("unix: got %+v, want %+v", got, want)
		}
		if got, want := render.ParseCapabilities(environFor(env, "windows")), refCapabilities(env, true); got != want {
			t.Fatalf("windows: got %+v, want %+v", got, want)
		}
	})
}

// refCapabilities is FuzzParseCapabilities's reference. On a Windows
// console an empty TERM is render.ConsoleTERM, colour is 24-bit, UTF-8
// is on, and WT_SESSION adds hyperlinks.
func refCapabilities(env map[string]string, console bool) render.Capabilities {
	term, colorterm, program, vte := env["TERM"], env["COLORTERM"], env["TERM_PROGRAM"], env["VTE_VERSION"]
	if console && term == "" {
		term = render.ConsoleTERM
	}
	tc := console || strings.EqualFold(colorterm, "truecolor") || strings.EqualFold(colorterm, "24bit")
	want := render.Capabilities{
		TrueColor:   tc,
		Colors256:   tc || strings.Contains(term, "256color") || strings.Contains(term, "direct"),
		Clipboard:   true,
		SyncUpdates: true,
		Hyperlinks: vte != "" || program == "iTerm.app" || program == "WezTerm" || program == "vscode" || program == "ghostty" ||
			strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") || strings.Contains(term, "foot") ||
			strings.Contains(term, "wezterm") || strings.Contains(term, "alacritty") || strings.Contains(term, "contour") ||
			console && env["WT_SESSION"] != "",
		StyledUnderlines: strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") || strings.Contains(term, "foot") ||
			strings.Contains(term, "wezterm") || strings.Contains(term, "alacritty"),
	}
	multiplexer := strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux")
	if v, err := strconv.Atoi(vte); !multiplexer && (program == "WezTerm" || program == "ghostty" || err == nil && v >= 5200) {
		want.StyledUnderlines = true
	}
	if console {
		want.UTF8 = true
		return want
	}
	locale := env["LANG"]
	if env["LC_ALL"] != "" {
		locale = env["LC_ALL"]
	} else if env["LC_CTYPE"] != "" {
		locale = env["LC_CTYPE"]
	}
	if i := strings.IndexByte(locale, '.'); i >= 0 {
		cs := locale[i+1:]
		if j := strings.IndexByte(cs, '@'); j >= 0 {
			cs = cs[:j]
		}
		want.UTF8 = strings.EqualFold(cs, "utf-8") || strings.EqualFold(cs, "utf8")
	}
	return want
}

// The session's shell always has COLORTERM=truecolor (server.md §2.5), so
// programs write 24-bit SGRs. The emulator keeps them as RGB, and the
// client draws them as they are on a truecolor terminal, and maps them to
// the 256 colours on a terminal whose COLORTERM is unset.
func TestTwentyFourBitColourFromTheSessionIsMappedDownOnlyForTheLocalTerminal(t *testing.T) {
	e, err := emu.New(4, 1, emu.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	e.Write([]byte("\x1b[38;2;255;0;0;48;2;95;135;175mx"))
	g := screen.NewGrid(0, 0)
	e.Snapshot(g)
	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"truecolor", map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, "38;2;255;0;0;48;2;95;135;175m"},
		{"COLORTERM unset", map[string]string{"TERM": "xterm-256color"}, "38;5;196;48;5;67m"},
	} {
		var out bytes.Buffer
		if err := render.New(&out, render.ParseCapabilities(environ(c.env))).Render(g); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), c.want+"x") {
			t.Errorf("%s: %q has no %q", c.name, out.String(), c.want+"x")
		}
	}
}
