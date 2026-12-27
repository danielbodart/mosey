package guienv

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

func TestTheDriverIsOnOnlyForOne(t *testing.T) {
	// HOME is the home directory by the Unix rules, so the OS is pinned.
	g := Parse(userenv.NewFor([]string{"MOSEYGUI_DRIVER=1", "HOME=/h"}, "linux"))
	if !g.Driver || g.Dirs.Home != "/h" {
		t.Errorf("%+v", g)
	}
	for _, v := range []string{"MOSEYGUI_DRIVER=yes", "MOSEYGUI_DRIVER=", "MOSEYGUI_DRIVER=0", "HOME=/h"} {
		if g := Parse(userenv.New([]string{v})); g.Driver {
			t.Errorf("%s: %+v", v, g)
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
	f.Add("MOSEYGUI_DRIVER=1\x00MOSEY_FROM=file://h/x")
	f.Add("MOSEYGUI_DRIVER=1 \x00DBUS_SESSION_BUS_ADDRESS=unix:path=/run/bus\x00MOSEYGUI_DRIVER=0")
	f.Add("AT_SPI_BUS_ADDRESS=unix:path=/run/user/1000/at-spi/bus_0\x00AT_SPI_BUS_ADDRESS=x")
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
		if g.Driver != (ref["MOSEYGUI_DRIVER"] == "1") || g.BusAddress != ref["DBUS_SESSION_BUS_ADDRESS"] ||
			g.ATSPIBus != ref["AT_SPI_BUS_ADDRESS"] {
			t.Fatalf("%q: %+v", list, g)
		}
		if _, ok := g.Environ.Lookup(bootstrap.FromVar); ok {
			t.Fatalf("%q: MOSEY_FROM passed on", list)
		}
	})
}
