package guienv

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/galleyask"
	"github.com/danielbodart/mosey/internal/userenv"
)

func TestTheHarnessSettingsAreRead(t *testing.T) {
	g := Parse(userenv.New([]string{"MOSEYGUI_SCREEN=/tmp/s", "MOSEYGUI_KEYLOG=1", "MOSEYGUI_BUTTONS=", "HOME=/h"}))
	if g.Screen != "/tmp/s" || !g.Keylog || !g.ButtonsSet || g.Buttons != "" || g.Dirs.Home != "/h" {
		t.Errorf("%+v", g)
	}
	g = Parse(userenv.New([]string{"MOSEYGUI_KEYLOG=yes"}))
	if g.Keylog || g.ButtonsSet {
		t.Errorf("%+v", g)
	}
}

func TestGalleyIsFoundAsGalleysClientFindsIt(t *testing.T) {
	for env, want := range map[string]string{
		"GALLEY_SOCKET=/t/s\x00XDG_RUNTIME_DIR=/run/user/1": "/t/s",
		"XDG_RUNTIME_DIR=/run/user/1":                       "/run/user/1/galley/sock",
		"XDG_RUNTIME_DIR=run":                               "",
		"HOME=/h":                                           "",
	} {
		if g := Parse(userenv.New(strings.Split(env, "\x00"))); g.Galley != want {
			t.Errorf("%q: %q, want %q", env, g.Galley, want)
		}
	}
}

func TestNewWindowsDoNotInheritMoseyFrom(t *testing.T) {
	g := Parse(userenv.New([]string{bootstrap.FromVar + "=file://blade/x", "PATH=/bin"}))
	if _, ok := g.Environ.Lookup(bootstrap.FromVar); ok || g.Environ.Get("PATH") != "/bin" {
		t.Errorf("%q", g.Environ.List())
	}
}

// FuzzParse agrees with a reference reading of moseygui's variables, and
// never passes MOSEY_FROM on.
func FuzzParse(f *testing.F) {
	f.Add("MOSEYGUI_SCREEN=/s\x00MOSEYGUI_KEYLOG=1\x00MOSEYGUI_BUTTONS=close:\x00MOSEY_FROM=file://h/x")
	f.Add("MOSEYGUI_KEYLOG=1 \x00DBUS_SESSION_BUS_ADDRESS=unix:path=/run/bus\x00MOSEYGUI_KEYLOG=0")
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
		g := Parse(userenv.New(list))
		_, buttons := ref["MOSEYGUI_BUTTONS"]
		if g.Screen != ref["MOSEYGUI_SCREEN"] || g.Keylog != (ref["MOSEYGUI_KEYLOG"] == "1") ||
			g.ButtonsSet != buttons || g.Buttons != ref["MOSEYGUI_BUTTONS"] || g.BusAddress != ref["DBUS_SESSION_BUS_ADDRESS"] {
			t.Fatalf("%q: %+v", list, g)
		}
		if g.Galley != galleyask.Socket(ref["GALLEY_SOCKET"], g.Dirs.Runtime) {
			t.Fatalf("%q: galley at %q", list, g.Galley)
		}
		if _, ok := g.Environ.Lookup(bootstrap.FromVar); ok {
			t.Fatalf("%q: MOSEY_FROM passed on", list)
		}
	})
}
