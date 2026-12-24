package userenv

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Environ is the process environment as main read it: NAME=value
// strings, in order. The zero Environ is an empty environment of this
// build's OS. It is never changed in place; Without makes a new one.
//
// An Environ knows its OS, because the OS changes how a name matches and
// which variables give a directory. A test of the Windows rules runs on
// Linux with NewFor(list, "windows") [D: Dan, 2026-12-24].
type Environ struct {
	list []string
	// goos is the OS whose rules apply, as runtime.GOOS names it. ""
	// is this build's OS.
	goos string
}

// New is the Environ of list, os.Environ's form, with this build's OS
// rules. The list is copied, so the caller may change its own.
func New(list []string) Environ {
	return NewFor(list, runtime.GOOS)
}

// NewFor is the Environ of list with the rules of goos, a runtime.GOOS
// value. Only a test gives an OS other than runtime.GOOS.
func NewFor(list []string, goos string) Environ {
	return Environ{list: slices.Clone(list), goos: goos}
}

// OS is the OS whose rules e follows, as runtime.GOOS names it.
func (e Environ) OS() string {
	if e.goos == "" {
		return runtime.GOOS
	}
	return e.goos
}

// windows says whether e follows the Windows rules.
func (e Environ) windows() bool { return e.OS() == "windows" }

// sameName says whether a and b are the same variable. Windows compares
// the names without case: Path and PATH are one variable [Microsoft:
// "Environment Variables", Win32 docs]. Go's os.Getenv does the same on
// Windows.
func (e Environ) sameName(a, b string) bool {
	if e.windows() {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Lookup is name's value and whether it is set. With name twice, the
// first one counts, as Go's os.Getenv reads it.
func (e Environ) Lookup(name string) (string, bool) {
	for _, kv := range e.list {
		if k, v, ok := strings.Cut(kv, "="); ok && e.sameName(k, name) {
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
		if !slices.ContainsFunc(names, func(n string) bool { return e.sameName(n, name) }) {
			out = append(out, kv)
		}
	}
	return Environ{list: out, goos: e.goos}
}

// withDefault is e with name=value added at the end if name is not set
// or is empty.
func (e Environ) withDefault(name, value string) Environ {
	if e.Get(name) != "" {
		return e
	}
	return Environ{list: append(e.Without(name).list, name+"="+value), goos: e.goos}
}

// Dirs are the user's directories, with their fallbacks applied once.
// Each is an absolute path or "": a relative value in the environment
// names no directory that every process of this user agrees on, since
// each resolves it against its own working directory.
type Dirs struct {
	// Home is $HOME. On Windows it is %USERPROFILE%, else $HOME, as Go's
	// os.UserHomeDir reads it there.
	Home string
	// State is the XDG state directory: $XDG_STATE_HOME, else
	// Home/.local/state, else "". On Windows it is $XDG_STATE_HOME, else
	// %LOCALAPPDATA%, else Home\AppData\Local, else "" [D: Dan,
	// 2026-12-24]. The client keeps client.log, the hosts list and the
	// upload consent in State/mosey.
	State string
	// Config is the XDG config directory: $XDG_CONFIG_HOME, else
	// Home/.config, else "". moseygui reads its layout and theme files
	// from Config/mosey (ui.md §7.2, §11). On Windows it is
	// $XDG_CONFIG_HOME, else %APPDATA%, else Home\AppData\Roaming, else
	// "" [D: Dan, 2026-12-24].
	Config string
	// Runtime is $XDG_RUNTIME_DIR.
	Runtime string
	// Temp is $TMPDIR, else /tmp. It is never "". On Windows it is
	// $TMPDIR, else %TMP%, else %TEMP%, else Home\AppData\Local\Temp,
	// else %SystemRoot%\Temp, else C:\Windows\Temp, the order of
	// Windows' GetTempPath2 [Microsoft: GetTempPath2W].
	Temp string
	// SSHSystem is the directory of the system-wide ssh_config and
	// ssh_known_hosts: /etc/ssh, or on Windows %ProgramData%\ssh. On
	// Windows, ssh -G gives globalknownhostsfile
	// __PROGRAMDATA__\ssh/ssh_known_hosts [M: OpenSSH_for_Windows_9.5p2,
	// 2026-12-24]. The directory need not exist. It is never "".
	SSHSystem string
}

// ParseDirs is the Dirs that e gives.
func ParseDirs(e Environ) Dirs {
	if e.windows() {
		return parseWindowsDirs(e)
	}
	d := Dirs{
		Home:      e.absolute(e.Get("HOME")),
		State:     e.absolute(e.Get("XDG_STATE_HOME")),
		Config:    e.absolute(e.Get("XDG_CONFIG_HOME")),
		Runtime:   e.absolute(e.Get("XDG_RUNTIME_DIR")),
		Temp:      e.absolute(e.Get("TMPDIR")),
		SSHSystem: "/etc/ssh",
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

// parseWindowsDirs is ParseDirs for Windows. An XDG variable still wins,
// so that a user who sets one gets it [D: Dan, 2026-12-24]. A path in
// MSYS form (/c/Users/u, from Git Bash) is not absolute here, so it is
// dropped: a native program cannot open it.
func parseWindowsDirs(e Environ) Dirs {
	first := func(names ...string) string {
		for _, n := range names {
			if p := e.absolute(e.Get(n)); p != "" {
				return p
			}
		}
		return ""
	}
	d := Dirs{
		Home:    first("USERPROFILE", "HOME"),
		State:   first("XDG_STATE_HOME", "LOCALAPPDATA"),
		Config:  first("XDG_CONFIG_HOME", "APPDATA"),
		Runtime: first("XDG_RUNTIME_DIR"),
		Temp:    first("TMPDIR", "TMP", "TEMP"),
	}
	if d.State == "" && d.Home != "" {
		d.State = windowsJoin(d.Home, "AppData", "Local")
	}
	if d.Config == "" && d.Home != "" {
		d.Config = windowsJoin(d.Home, "AppData", "Roaming")
	}
	if d.Temp == "" && d.Home != "" {
		d.Temp = windowsJoin(d.Home, "AppData", "Local", "Temp")
	}
	if d.Temp == "" {
		root := first("SystemRoot", "windir")
		if root == "" {
			root = `C:\Windows`
		}
		d.Temp = windowsJoin(root, "Temp")
	}
	data := first("ProgramData", "ALLUSERSPROFILE")
	if data == "" {
		data = `C:\ProgramData`
	}
	d.SSHSystem = windowsJoin(data, "ssh")
	return d
}

// absolute is p if it is an absolute path by e's OS rules, else "".
func (e Environ) absolute(p string) string {
	if isAbs(e.OS(), p) {
		return p
	}
	return ""
}

// isAbs says whether p is an absolute path on goos. It does not depend
// on the OS that runs it, so a test on Linux checks the Windows rules.
// On Windows a path is absolute with a drive letter and a separator
// (C:\x or C:/x), or as a UNC or device path (\\server\share,
// \\.\pipe\x, or the same with /) [Microsoft: "File path formats on
// Windows systems"]. C:x and \x are relative to a current drive or
// directory, so they are not absolute. On every other OS, a path is
// absolute when it starts with /.
func isAbs(goos, p string) bool {
	if goos != "windows" {
		return strings.HasPrefix(p, "/")
	}
	sep := func(c byte) bool { return c == '\\' || c == '/' }
	if len(p) >= 3 && p[1] == ':' && sep(p[2]) && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z') {
		return true
	}
	// A UNC path needs a name after the two separators.
	return len(p) >= 3 && sep(p[0]) && sep(p[1]) && !sep(p[2])
}

// windowsJoin joins elem to base with \, as filepath.Join does on
// Windows, whatever OS runs it. base is absolute and the elements are
// plain names.
func windowsJoin(base string, elem ...string) string {
	base = strings.TrimRight(base, `\/`)
	return base + `\` + strings.Join(elem, `\`)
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

// ParseLogin is the Login that e gives. Windows sets %USERNAME%, not
// $USER, so on Windows User is $USER, else %USERNAME%.
func ParseLogin(e Environ) Login {
	l := Login{User: e.Get("USER"), Shell: e.absolute(e.Get("SHELL"))}
	if l.User == "" && e.windows() {
		l.User = e.Get("USERNAME")
	}
	return l
}

// LoginName is the user name that ssh takes by default for username,
// the user database's name on goos. On Windows, os/user gives
// DOMAIN\name: whoami gives dan-desktop\dan on the Windows test host
// [M: Windows 11 26300, 2026-12-24]. ssh's default User is the name
// without the domain [D: Dan, 2026-12-24]. On other OSes it is username.
func LoginName(goos, username string) string {
	if goos == "windows" {
		if i := strings.LastIndexByte(username, '\\'); i >= 0 {
			return username[i+1:]
		}
	}
	return username
}

// Agent is the user's ssh agent, as ssh finds it.
type Agent struct {
	// Socket is $SSH_AUTH_SOCK as set, or "" for no agent. On Windows,
	// with SSH_AUTH_SOCK not set, it is the named pipe of the
	// Windows ssh-agent service, WindowsAgentPipe, which is where
	// Win32-OpenSSH's ssh looks then.
	Socket string
}

// WindowsAgentPipe is the named pipe of the ssh-agent service that
// Windows includes. Win32-OpenSSH's ssh uses it when SSH_AUTH_SOCK is
// not set. The pipe is there only while the service runs. With the
// service stopped, ssh-add -l says "No such file or directory", that
// is, no agent [M: OpenSSH_for_Windows_9.5p2, 2026-12-24].
const WindowsAgentPipe = `\\.\pipe\openssh-ssh-agent`

// ParseAgent is the Agent that e gives.
func ParseAgent(e Environ) Agent {
	s, ok := e.Lookup("SSH_AUTH_SOCK")
	if !ok && e.windows() {
		s = WindowsAgentPipe
	}
	return Agent{Socket: s}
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
	return UI{Socket: e.absolute(e.Get(UIVar))}
}

// TerminalDefaults is e with the terminal variables that a Windows
// console does not set but has: TERM=xterm-256color and
// COLORTERM=truecolor, each when it is not set or empty. Off Windows it
// is e. The Windows console takes 256 and 24-bit colour in its virtual
// terminal mode [Microsoft: "Console Virtual Terminal Sequences",
// Extended Colors], and the client turns that mode on. The server's
// shell gets the TERM, so that its programs draw in colour
// [D: Dan, 2026-12-24].
func TerminalDefaults(e Environ) Environ {
	if !e.windows() {
		return e
	}
	return e.withDefault("TERM", "xterm-256color").withDefault("COLORTERM", "truecolor")
}
