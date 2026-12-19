package userenv

import (
	"path/filepath"
	"slices"
	"strings"
)

// Environ is the process environment as main read it: NAME=value
// strings, in order. The zero Environ is an empty environment. It is
// never changed in place; Without makes a new one.
type Environ struct {
	list []string
}

// New is the Environ of list, os.Environ's form. The list is copied, so
// the caller may change its own.
func New(list []string) Environ {
	return Environ{list: slices.Clone(list)}
}

// Lookup is name's value and whether it is set. With name twice, the
// first one counts, as Go's os.Getenv reads it.
func (e Environ) Lookup(name string) (string, bool) {
	for _, kv := range e.list {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v, true
		}
	}
	return "", false
}

// Get is name's value, or "" if it is not set.
func (e Environ) Get(name string) string {
	v, _ := e.Lookup(name)
	return v
}

// List is the environment as a child process takes it (exec.Cmd.Env): a
// copy, so the caller may append to it. It is never nil, even for the
// zero Environ: a nil exec.Cmd.Env would give the child this process's
// own environment, read behind main's back.
func (e Environ) List() []string {
	return append([]string{}, e.list...)
}

// Without is e less every entry for each of names.
func (e Environ) Without(names ...string) Environ {
	out := make([]string, 0, len(e.list))
	for _, kv := range e.list {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(names, name) {
			out = append(out, kv)
		}
	}
	return Environ{list: out}
}

// Dirs are the user's directories, with their fallbacks applied once.
// Each is an absolute path or "": a relative value in the environment
// names no directory that every process of this user agrees on, since
// each resolves it against its own working directory.
type Dirs struct {
	// Home is $HOME.
	Home string
	// State is the XDG state directory: $XDG_STATE_HOME, else
	// Home/.local/state, else "".
	State string
	// Config is the XDG config directory: $XDG_CONFIG_HOME, else
	// Home/.config, else "". moseygui reads its layout and theme files
	// from Config/mosey (ui.md §7.2, §11).
	Config string
	// Runtime is $XDG_RUNTIME_DIR.
	Runtime string
	// Temp is $TMPDIR, else /tmp. It is never "".
	Temp string
}

// ParseDirs is the Dirs that e gives.
func ParseDirs(e Environ) Dirs {
	d := Dirs{
		Home:    absolute(e.Get("HOME")),
		State:   absolute(e.Get("XDG_STATE_HOME")),
		Config:  absolute(e.Get("XDG_CONFIG_HOME")),
		Runtime: absolute(e.Get("XDG_RUNTIME_DIR")),
		Temp:    absolute(e.Get("TMPDIR")),
	}
	if d.State == "" && d.Home != "" {
		d.State = filepath.Join(d.Home, ".local", "state")
	}
	if d.Config == "" && d.Home != "" {
		d.Config = filepath.Join(d.Home, ".config")
	}
	if d.Temp == "" {
		d.Temp = "/tmp"
	}
	return d
}

// absolute is p if it is an absolute path, else "".
func absolute(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return ""
}

// Login is who the user is, as the login (sshd, or the desktop) told
// this process. A CGO_ENABLED=0 binary cannot ask NSS (D1), so for an
// LDAP or sssd user these are the only way to know (server.md §2.5).
type Login struct {
	// User is $USER as set, or "". It may be any string: whoever makes a
	// path of it checks it first.
	User string
	// Shell is $SHELL if it is an absolute path, else "". Whether it is
	// an executable file is a fact of the file system, checked when the
	// shell starts.
	Shell string
}

// ParseLogin is the Login that e gives.
func ParseLogin(e Environ) Login {
	return Login{User: e.Get("USER"), Shell: absolute(e.Get("SHELL"))}
}

// Agent is the user's ssh agent, as ssh finds it.
type Agent struct {
	// Socket is $SSH_AUTH_SOCK as set, or "" for no agent.
	Socket string
}

// ParseAgent is the Agent that e gives.
func ParseAgent(e Environ) Agent {
	return Agent{Socket: e.Get("SSH_AUTH_SOCK")}
}

// Askpass is how ssh chooses an askpass program for a prompt (ssh.md
// §4.3.4) [ssh: ssh(1), ssh-add(1); checked black-box, OpenSSH 10.6p2].
type Askpass struct {
	// Program is $SSH_ASKPASS, or "" when it is not set or empty: then
	// mosey runs no program.
	Program string
	// Require is $SSH_ASKPASS_REQUIRE in lower case when it is force,
	// prefer or never, else "": ssh reads the word in any case, and any
	// other value as no value [ssh: checked black-box].
	Require string
	// Display says that $DISPLAY or $WAYLAND_DISPLAY is set and not
	// empty: a desktop that an askpass program can show on.
	Display bool
}

// ParseAskpass is the Askpass that e gives.
func ParseAskpass(e Environ) Askpass {
	a := Askpass{Program: e.Get("SSH_ASKPASS"), Display: e.Get("DISPLAY") != "" || e.Get("WAYLAND_DISPLAY") != ""}
	switch r := strings.ToLower(e.Get("SSH_ASKPASS_REQUIRE")); r {
	case "force", "prefer", "never":
		a.Require = r
	}
	return a
}

// SearchPath is $PATH split into its directories, in order, as
// filepath.SplitList splits it: an empty entry stays, and means the
// working directory to a shell.
type SearchPath []string

// ParseSearchPath is the SearchPath that e gives; nil if PATH is unset
// or empty.
func ParseSearchPath(e Environ) SearchPath {
	p := e.Get("PATH")
	if p == "" {
		return nil
	}
	return SearchPath(filepath.SplitList(p))
}

// UIVar names the session socket in a session's shell (server.md §2.5,
// jump.md §11.1).
const UIVar = "MOSEY_UI"

// UI is the session socket of the mosey session that this process runs
// in, if any (jump.md §11.1). A `mosey B` asks on it to hand B up to the
// attached client (§12.1).
type UI struct {
	// Socket is $MOSEY_UI if it is an absolute path, else "": hand-up
	// is tried only with an absolute path (§12.1), since a relative one
	// names no socket that the spawner made.
	Socket string
}

// ParseUI is the UI that e gives.
func ParseUI(e Environ) UI {
	return UI{Socket: absolute(e.Get(UIVar))}
}
