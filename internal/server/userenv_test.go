package server

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

func TestParseEnvTakesEachPartOnce(t *testing.T) {
	e := ParseEnv(userenv.New([]string{
		"HOME=/home/u", "XDG_RUNTIME_DIR=/run/user/1", "USER=u", "SHELL=/bin/zsh",
		"PATH=/a:/b", "SSH_CONNECTION=10.0.0.1 50000 10.0.0.2 22",
	}), 1000)
	if e.UID != 1000 {
		t.Errorf("uid %d", e.UID)
	}
	if e.Dirs.Home != "/home/u" || e.Dirs.Runtime != "/run/user/1" || e.Login != (userenv.Login{User: "u", Shell: "/bin/zsh"}) {
		t.Errorf("%+v", e)
	}
	if !slices.Equal(e.Path, userenv.SearchPath{"/a", "/b"}) {
		t.Errorf("path %q", e.Path)
	}
	if want := netip.MustParseAddr("10.0.0.2"); e.Reached != want {
		t.Errorf("reached %+v", e.Reached)
	}
	if e.Environ.Get("USER") != "u" {
		t.Error("the environment is not passed on whole")
	}
}

// terminalEnviron is a client's environment in a kitty tab of a tmux
// window with a dev shell and a virtualenv, on a Wayland desktop.
var terminalEnviron = []string{
	"HOME=/home/u", "USER=u", "LOGNAME=u", "SHELL=/bin/zsh", "MAIL=/var/mail/u",
	"PATH=/nix/store/x-dev/bin:/proj/.venv/bin:/run/current-system/sw/bin",
	"XDG_RUNTIME_DIR=/run/user/1000", "XDG_SEAT=seat0", "XDG_VTNR=2",
	"WAYLAND_DISPLAY=wayland-1", "DISPLAY=:0", "XAUTHORITY=/run/user/1000/xauth",
	"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus", "XDG_CURRENT_DESKTOP=niri",
	"XDG_SESSION_TYPE=wayland", "XDG_SESSION_ID=3", "XDG_SESSION_CLASS=user", "XDG_SESSION_DESKTOP=niri",
	"TERM_PROGRAM=kitty", "TERM_PROGRAM_VERSION=0.40", "KITTY_WINDOW_ID=4", "KITTY_PID=99",
	"WEZTERM_PANE=1", "ALACRITTY_WINDOW_ID=5", "WINDOWID=123", "TMUX=/tmp/tmux-1000/default,1,0",
	"TMUX_PANE=%1", "STY=1.pts-0", "IN_NIX_SHELL=impure", "VIRTUAL_ENV=/proj/.venv",
	"DIRENV_DIR=-/proj", "SHLVL=3", "OLDPWD=/proj", "_=/usr/bin/mosey", "XDG_STATE_HOME=/home/u/.state",
	"TMPDIR=/tmp/nix-shell.abc", "__NIXOS_SET_ENVIRONMENT_DONE=1",
}

// A local start, which has no SSH_CONNECTION, gives the shell a login's
// environment (server.md §2.5) [D: Dan, 2026-12-14]: the login and
// desktop session variables, sshd's minimal PATH, and none of the
// terminal's, the multiplexer's or the project's, which would be false
// for every later client. The launcher and spawner keep the whole one.
func TestALocalStartsShellGetsOnlyTheLoginAndDesktopVariables(t *testing.T) {
	e := ParseEnv(userenv.New(terminalEnviron), 1000)
	got := map[string]string{}
	for _, kv := range shellEnv(e.Shell.List(), map[string]string{"LANG": "en_GB.UTF-8"}, "", "/run/user/1000/mosey/a", "/run/user/1000/mosey/u", "", discardLog()) {
		k, v, _ := strings.Cut(kv, "=")
		if _, dup := got[k]; dup {
			t.Errorf("%s twice", k)
		}
		got[k] = v
	}
	want := map[string]string{
		"HOME": "/home/u", "USER": "u", "LOGNAME": "u", "SHELL": "/bin/zsh", "MAIL": "/var/mail/u",
		"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "XDG_RUNTIME_DIR": "/run/user/1000",
		"XDG_SEAT": "seat0", "XDG_VTNR": "2",
		"WAYLAND_DISPLAY": "wayland-1", "DISPLAY": ":0", "XAUTHORITY": "/run/user/1000/xauth",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus", "XDG_CURRENT_DESKTOP": "niri",
		"XDG_SESSION_TYPE": "wayland", "XDG_SESSION_ID": "3", "XDG_SESSION_CLASS": "user", "XDG_SESSION_DESKTOP": "niri",
		"TERM": shellTERM, "COLORTERM": shellCOLORTERM, "VTE_VERSION": shellVTEVersion, "LANG": "en_GB.UTF-8",
		"SSH_AUTH_SOCK": "/run/user/1000/mosey/a", uiEnv: "/run/user/1000/mosey/u",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s=%q, want %q", k, got[k], v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("the shell has %s=%q", k, got[k])
		}
	}
	if !slices.Equal(e.Path, userenv.SearchPath{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}) {
		t.Errorf("hopDir reads PATH %q, not the shell's", e.Path)
	}
	if !slices.Equal(e.Environ.List(), terminalEnviron) || e.Dirs.State != "/home/u/.state" {
		t.Error("the launcher's and the spawner's own environment is not the whole one")
	}
}

// An ssh start's shell has sshd's environment as it is (server.md §2.5):
// sshd built it for the login, so nothing in it is a terminal's.
func TestAnSSHStartsShellKeepsSSHDsEnvironment(t *testing.T) {
	environ := append([]string{"SSH_CONNECTION=10.0.0.1 50000 10.0.0.2 22", "SSH_CLIENT=10.0.0.1 50000 22"}, terminalEnviron...)
	e := ParseEnv(userenv.New(environ), 1000)
	if !slices.Equal(e.Shell.List(), environ) {
		t.Errorf("the shell's base is %q, not sshd's whole environment", e.Shell.List())
	}
	if !slices.Equal(e.Path, userenv.SearchPath{"/nix/store/x-dev/bin", "/proj/.venv/bin", "/run/current-system/sw/bin"}) {
		t.Errorf("path %q", e.Path)
	}
}

// FuzzParseReached agrees with a reference reading of SSH_CONNECTION
// (server.md §2.2): the third of exactly four fields, if it is an address
// a client could have reached, is advertised, unmapped and with no zone;
// anything else is not.
func FuzzParseReached(f *testing.F) {
	for _, s := range []string{
		"10.0.0.1 50000 10.0.0.2 22", "::ffff:10.0.0.1 50000 ::ffff:10.0.0.2 22",
		"127.0.0.1 50000 127.0.0.1 22", "fe80::1%eth0 50000 fe80::2%eth0 22",
		"", "10.0.0.1 50000 0.0.0.0 22", "a b 255.255.255.255 d", "a b ff02::1 d",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := ParseReached(s)
		var want netip.Addr
		if fields := strings.Fields(s); len(fields) == 4 {
			if a, err := netip.ParseAddr(fields[2]); err == nil {
				a = a.Unmap().WithZone("")
				if !a.IsUnspecified() && !a.IsMulticast() && a != netip.MustParseAddr("255.255.255.255") {
					want = a
				}
			}
		}
		if got != want {
			t.Fatalf("%q: %+v, want %+v", s, got, want)
		}
	})
}
