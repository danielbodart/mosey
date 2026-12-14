package server

import (
	"bytes"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// shellTERM is the shell's TERM whatever the client sent: the shell's
// programs talk to the server's emulator, not to the client's terminal
// (D9), and tuios emulates an xterm with 256 colours and truecolor
// (server.md §2.5) [derived].
const shellTERM = "xterm-256color"

// shellVTEVersion is the shell's VTE_VERSION whatever the client sent
// (server.md §2.5) [D: Dan, 2026-12-04]. The server's emulator reads the
// shell's OSC 7 and OSC 666, not the client's terminal, so the server
// sets the variable itself. Without it, VTE's vte.sh writes no OSC 7.
// Then a client that starts with no VTE_VERSION (moseygui from the
// desktop) never gets the shell's directory.
//
// No VTE release matches tuios. So the value is the oldest one that
// passes each known VTE_VERSION gate whose feature tuios has [derived]:
//   - 3405: vte.sh writes OSC 7 and OSC 666 from here [M: VTE 0.84.1
//     etc/profile.d/vte.sh, line 23].
//   - 3900: Neovim sends DECSCUSR and OSC 12 from here [Neovim
//     src/nvim/tui/tui.c, patch_terminfo_bugs, augment_terminfo].
//   - 5102: Neovim sends styled underlines and SGR 58 from here [same].
//   - 5400: Neovim asks for the kitty keyboard protocol or
//     modifyOtherKeys from here. Below it, Neovim keeps legacy keys
//     [same].
//
// tuios has all of these (screen.md §6.1, §11 item 11; tuios.dev/vt
// osc.go, csi_sgr.go, modify_other_keys.go). A higher value claims a
// later VTE, with features that nobody checked against tuios.
const shellVTEVersion = "5400"

// shellCOLORTERM is the session shell's COLORTERM, whatever the client's
// terminal can show [D: Dan, 2026-12-13; server.md §2.5]. The shell's
// programs talk to the server's emulator, which keeps each cell's full
// RGB colour, and each client's renderer maps that down to what its own
// terminal shows (render.nearest). It is the rule of shellTERM and of
// G17's kitty keys: the server offers everything, each client adapts.
const shellCOLORTERM = "truecolor"

// clientVars are the names a ClientLine may carry (bootstrap.md §6.2).
var clientVars = map[string]bool{
	"LANG": true, "LANGUAGE": true, "LC_ADDRESS": true, "LC_ALL": true,
	"LC_COLLATE": true, "LC_CTYPE": true, "LC_IDENTIFICATION": true, "LC_MEASUREMENT": true,
	"LC_MESSAGES": true, "LC_MONETARY": true, "LC_NAME": true, "LC_NUMERIC": true,
	"LC_PAPER": true, "LC_TELEPHONE": true, "LC_TIME": true, "TERM": true,
	"VTE_VERSION": true,
}

// validVar re-checks a ClientLine value against bootstrap.md §6.2's vchar
// alphabet, 1-64 bytes, whatever the parser accepted: the spawner trusts no
// other process's parse.
func validVar(v string) bool {
	if len(v) < 1 || len(v) > 64 {
		return false
	}
	for _, c := range []byte(v) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '_' || c == '@' || c == ':' || c == '+' || c == '-':
		default:
			return false
		}
	}
	return true
}

// shellEnv is the login shell's environment (server.md §2.5): base, which
// is Env.Shell (sshd's over ssh, so SSH_CONNECTION, USER, PATH and the
// rest are as an ssh login has them; the allow-list of localShellBase for
// a local start), except that SSH_TTY names no tty of
// this session, sshd's SSH_AUTH_SOCK dies with the bootstrap connection,
// TERM, COLORTERM and VTE_VERSION are the emulator's, the locale comes
// from the client but its character set is UTF-8 (utf8CType, with utf8
// the host's UTF-8 locale or ""), MOSEY_UI is uiSock or unset, and hop,
// if not "", goes first on PATH (hopDir).
func shellEnv(base []string, from map[string]string, utf8, agentSock, uiSock, hop string, log *slog.Logger) []string {
	var env []string
	path, hasPath := "", false
	for _, kv := range base {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "SSH_TTY", name == "SSH_AUTH_SOCK", name == uiEnv, name == "COLORTERM", clientVars[name]:
			continue
		case name == "PATH" && hop != "":
			// The last PATH wins, as getenv would read it.
			path, hasPath = value, true
			continue
		}
		env = append(env, kv)
	}
	if hop != "" {
		if hasPath && path != "" {
			hop += ":" + path
		}
		env = append(env, "PATH="+hop)
	}
	env = append(env, "TERM="+shellTERM, "COLORTERM="+shellCOLORTERM, "VTE_VERSION="+shellVTEVersion)
	if agentSock != "" {
		// mosey's own agent socket replaces sshd's, which dies with the
		// bootstrap login (server.md §2.5, §2.7).
		env = append(env, "SSH_AUTH_SOCK="+agentSock)
	}
	if uiSock != "" {
		// This session's own socket. One that sshd's environment had is
		// another session's, or nobody's: a `mosey B` here must never
		// hand B up through it (server.md §2.5, §2.13).
		env = append(env, uiEnv+"="+uiSock)
	}
	vars := make(map[string]string, len(from))
	for name, value := range from {
		if name == "TERM" || name == "VTE_VERSION" {
			// The emulator's own, set above.
			continue
		}
		if !clientVars[name] || !validVar(value) {
			log.Warn("dropping a variable from the client's line", "name", printableASCII(name, 32))
			continue
		}
		vars[name] = value
	}
	vars = utf8CType(vars, utf8, log)
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		env = append(env, name+"="+vars[name])
	}
	return env
}

// utf8CType is the client's locale variables vars with the character set
// made UTF-8 (server.md §2.5) [D: Dan, 2026-12-13]. The server's emulator
// is always UTF-8, so a shell whose LC_CTYPE is C or Latin-1, because the
// first client had LANG=C or no locale, would write and read bytes the
// emulator takes for something else, for the whole life of the session.
//
// If the effective LC_CTYPE (LC_ALL, else LC_CTYPE, else LANG) is not
// UTF-8 and the host has a UTF-8 locale, utf8 (main's probe), LC_CTYPE
// becomes utf8. The language and the formats (LANG, LC_MESSAGES, LC_TIME
// and the rest) stay the client's. LC_ALL overrides LC_CTYPE, so a
// non-UTF-8 LC_ALL is spread out: LANG takes its value and the other
// LC_* the client sent go, which gives every other category the same
// value as before, and then LC_CTYPE is utf8. With no utf8, vars is
// returned as it is: no name is safe to guess (glibc 2.35 NEWS).
func utf8CType(vars map[string]string, utf8 string, log *slog.Logger) map[string]string {
	effective := vars["LC_ALL"]
	if effective == "" {
		effective = vars["LC_CTYPE"]
	}
	if effective == "" {
		effective = vars["LANG"]
	}
	if userenv.UTF8Codeset(effective) {
		return vars
	}
	if utf8 == "" {
		log.Warn("the client's character set is not UTF-8, and this host lists no UTF-8 locale", "locale", printableASCII(effective, 64))
		return vars
	}
	if all := vars["LC_ALL"]; all != "" {
		for name := range vars {
			if strings.HasPrefix(name, "LC_") {
				delete(vars, name)
			}
		}
		vars["LANG"] = all
		log.Info("the client's LC_ALL is not UTF-8: it becomes LANG, with LC_CTYPE UTF-8", "lc_all", all, "lc_ctype", utf8)
	}
	vars["LC_CTYPE"] = utf8
	return vars
}

// hopDir is the directory to put first on the session shell's PATH, or ""
// (D7, bootstrap.md §4.7.9, server.md §2.5): ~/.local/bin when this
// server is the ~/.local/bin/mosey D7 installs, the same file as exe (the
// running binary: /proc/self/exe), and path, PATH, has no mosey of its own
// (so lacks ~/.local/bin), so `mosey otherhost` in the session finds it.
// home is $HOME as userenv parsed it, absolute or "" for none.
// A server Nix, a package or -remote put anywhere else, or a host whose
// PATH already has a mosey, changes nothing. Nor does a ~/.local/bin that
// breaks the installer's rules (bootstrap.md §4.7.2, §4.7.7), which the
// probe checks but -remote ~/.local/bin/mosey skips: it would put
// commands others can write first on the shell's PATH. A login profile that assigns
// PATH outright undoes it; the stock Debian, Ubuntu and Fedora profiles
// then put ~/.local/bin back themselves, and NixOS needs mosey from Nix
// (Dan, 2026-11-16).
func hopDir(home string, path userenv.SearchPath, exe string) string {
	if home == "" {
		return ""
	}
	dir := filepath.Join(home, ".local", "bin")
	if !installersRulesHold(home) {
		return ""
	}
	installed, err := os.Stat(filepath.Join(dir, "mosey"))
	if err != nil {
		return ""
	}
	self, err := os.Stat(exe)
	if err != nil || !os.SameFile(self, installed) {
		return ""
	}
	for _, d := range path {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		if st, err := os.Stat(filepath.Join(d, "mosey")); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return ""
		}
	}
	return dir
}

// installersRulesHold says whether home's ~/.local/bin is one the probe
// would run ~/.local/bin/mosey from (bootstrap.md §4.7.2, ssh.go's
// probeCommand): neither ~/.local/bin nor the file a symlink, both and
// ~/.local this user's, and none of them nor home writable by its group
// or others.
func installersRulesHold(home string) bool {
	local := filepath.Join(home, ".local")
	bin := filepath.Join(local, "bin")
	file := filepath.Join(bin, "mosey")
	for _, p := range []string{bin, file} {
		if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	for _, p := range []string{home, local, bin, file} {
		fi, err := os.Stat(p)
		if err != nil {
			return false
		}
		// The file's own mode is the installer's 0700; the probe checks
		// only the directories', so a mode bit there is not refused.
		if p != file && fi.Mode().Perm()&0o022 != 0 {
			return false
		}
		if p == home {
			continue
		}
		// The kernel gives the owner, so the uid to compare is the
		// kernel's own too.
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Getuid() {
			return false
		}
	}
	return true
}

// checkCredential is the spawner's check of proto's Credential (server.md
// §3.4): the line must parse, carry exactly the address, port and name
// the spawner itself owns, and re-marshal to the same bytes, so what
// reaches stdout is canonical printable ASCII and nothing a compromised
// proto chose beyond the four fields only it knows.
func checkCredential(line []byte, advertised netip.Addr, port uint16, name string) error {
	cl, err := bootstrap.ParseCredentialLine(line)
	if err != nil {
		return err
	}
	defer clear(cl.PSK[:])
	if cl.Addr != advertised || cl.Port != port || cl.Name != name {
		return errCredentialFields
	}
	canonical := bootstrap.MarshalCredentialLine(cl)
	defer clear(canonical)
	if !bytes.Equal(canonical, line) {
		return errCredentialCanonical
	}
	return nil
}

type credentialError string

func (e credentialError) Error() string { return string(e) }

const (
	errCredentialFields    = credentialError("the credential line's address, port or name is not the spawner's")
	errCredentialCanonical = credentialError("the credential line is not canonical")
)
