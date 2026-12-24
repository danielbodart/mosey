package sshconfig

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Request is what the user typed: the destination, and the ssh options
// that bootstrap.ParseSSHOptions kept, in its normal form (bootstrap.md
// §2.1, ssh.md §8).
type Request struct {
	Destination string   // host, user@host, or ssh://[user@]host[:port]
	Args        []string // -o K=V, -p N, -l U, -i F, -F FILE, -J HOPS, each as two words
	Agent       byte     // 'A', 'a' or 0, as bootstrap.SSHOptions.Agent
}

// Env is everything outside the request. Tests replace all of it, so no
// test reads ~/.ssh or /etc/ssh (ssh.md §9).
type Env struct {
	Home      string                       // "~" expands to it
	LocalUser string                       // the default User
	ReadFile  func(string) ([]byte, error) // may stop after MaxFile+1 bytes
	Glob      func(string) ([]string, error)
	System    string // the system config; "" for none
	// LookupEnv gives the variables for ${VAR}; nil is no variables.
	LookupEnv func(string) (string, bool)
	// UID and LocalHost are the tokens %i, %l and %L, and part of %C
	// (ssh.md §3.3). "" is unknown: the token is then an error.
	UID       string
	LocalHost string
	// SystemDir is the directory of the system ssh_config and
	// ssh_known_hosts, userenv.Dirs.SSHSystem. OSEnv reads it. "" is
	// /etc/ssh.
	SystemDir string
	// GlobalKnownHosts is GlobalKnownHostsFile's default. nil is
	// /etc/ssh/ssh_known_hosts and /etc/ssh/ssh_known_hosts2.
	GlobalKnownHosts []string
	// Windows says that the Windows path rules apply: ~\ is the home
	// as ~/ is. app sets it from the OS of the environment, which also
	// gives SystemDir, so one source sets both.
	Windows bool
}

// OSEnv is e with this machine's files: the files on disk, and
// ssh_config in e.SystemDir, /etc/ssh by default. app sets the other
// fields once, from the environment and the host facts that main read.
// On Windows the system directory is %ProgramData%\ssh: there ssh -G
// gives globalknownhostsfile __PROGRAMDATA__\ssh/ssh_known_hosts
// [M: OpenSSH_for_Windows_9.5p2, 2026-12-24]. The directory need not
// exist: a missing file is no config, as on Linux.
func OSEnv(e Env) Env {
	e.ReadFile, e.Glob = readBounded, filepath.Glob
	dir := e.SystemDir
	if dir == "" {
		dir = "/etc/ssh"
	}
	e.System = e.join(dir, "ssh_config")
	if dir != "/etc/ssh" {
		e.GlobalKnownHosts = []string{e.join(dir, "ssh_known_hosts"), e.join(dir, "ssh_known_hosts2")}
	}
	return e
}

// join, isAbs, clean and dir follow e's path rules: with e.Windows, this
// build's (package filepath), since only the Windows client sets it
// outside a test; else slash paths (package path), on any OS. So a test
// of the Unix rules, with Unix paths in memory, passes on Windows too.
func (e Env) join(elem ...string) string {
	if e.Windows {
		return filepath.Join(elem...)
	}
	return path.Join(elem...)
}

func (e Env) isAbs(p string) bool {
	if e.Windows {
		return filepath.IsAbs(p)
	}
	return path.IsAbs(p)
}

func (e Env) clean(p string) string {
	if e.Windows {
		return filepath.Clean(p)
	}
	return path.Clean(p)
}

func (e Env) dir(p string) string {
	if e.Windows {
		return filepath.Dir(p)
	}
	return path.Dir(p)
}

// readBounded reads at most MaxFile+1 bytes, so a huge file costs no
// more memory than the bound before it is refused.
func readBounded(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxFile+1))
}

// Resolved is the result for one destination: every value after the
// first-match rule, the token expansion and the defaults (ssh.md §2.1).
type Resolved struct {
	Host                  string // the host as typed
	HostName              string // lower case, as ssh -G prints it
	Port                  int
	User                  string
	IdentityFiles         []string // expanded, in order
	IdentitiesOnly        bool
	ForwardAgent          bool
	ConnectTimeout        time.Duration // 0 is the OS default
	StrictHostKeyChecking string        // as ssh -G prints it: true, false, ask or accept-new
	UserKnownHosts        []string      // expanded; empty for "none"
	GlobalKnownHosts      []string
	ProxyCommand          string // expanded; "" for none
	// ProxyJump is the jump hosts, in order, with the tokens of their
	// users and hosts expanded; nil for none or not set (ssh.md §3.10).
	// More than one hop parses, but the client stops before it
	// connects (jump.md §3).
	ProxyJump []Hop
	// ProxyJumpText is the ProxyJump value in normal form (FormatHops),
	// before the expansion; "" for none or not set. ssh -G prints the
	// last hop in this form.
	ProxyJumpText string
	// IdentityAgent is as ssh -G prints it: "" when not set, "none",
	// "SSH_AUTH_SOCK", "$VAR", or a socket path after the expansion
	// (ssh.md §3.1, §6.1).
	IdentityAgent string
	// HostKeyAlias is the name known_hosts is asked about in place of
	// HostName, lower case as ssh -G prints it; "" when not set (ssh.md
	// §5.1).
	HostKeyAlias string
	// KexAlgorithms, Ciphers and MACs are the values as written, with
	// their +, - or ^; "" when not set. Algorithms gives the list from
	// one (ssh.md §3.9).
	KexAlgorithms string
	Ciphers       string
	MACs          string
	// HostKeyAlgorithms and PubkeyAcceptedAlgorithms are the same, for
	// the host key and for the user's keys (ssh.md §3.9, §4.3, §5.2).
	HostKeyAlgorithms        string
	PubkeyAcceptedAlgorithms string
	// ForwardUI is MoseyForwardUI (ssh.md §3.11, ui.md §3.4): whether
	// moseygui offers the host the UI channel, ForwardUIAllow or
	// ForwardUIRefuse, as ssh's ForwardX11 is yes or no. Not set is
	// ForwardUIRefuse, the safe one [D: Dan, 2026-12-16, step 26 (3);
	// 2026-12-19: no ask].
	ForwardUI string
	// AddKeysToAgent is whether a key from a file that signs is added to
	// the agent, and how (ssh.md §4.3.3). Not set is AddKeysNo, ssh's
	// default.
	AddKeysToAgent AddKeys
	// BatchMode yes means that nothing asks the user: no passphrase
	// prompt (ssh.md §4.3.2) [ssh: ssh_config(5)].
	BatchMode bool
}

// AddKeysMode is the first word of AddKeysToAgent (ssh.md §4.3.3).
type AddKeysMode uint8

const (
	// AddKeysNo adds no key: no, false, or not set.
	AddKeysNo AddKeysMode = iota
	// AddKeysYes adds the key: yes, true, or a time alone.
	AddKeysYes
	// AddKeysAsk asks the user first.
	AddKeysAsk
	// AddKeysConfirm adds the key, and the agent confirms each use.
	AddKeysConfirm
)

// AddKeys is AddKeysToAgent's value (ssh.md §4.3.3) [ssh:
// ssh_config(5)]. Lifetime is the time the agent keeps the key, 0 for no
// limit; only AddKeysYes and AddKeysConfirm have one.
type AddKeys struct {
	Mode     AddKeysMode
	Lifetime time.Duration
}

// String is the value as ssh -G prints it [ssh: checked black-box,
// OpenSSH 10.6p2: false, true, ask, confirm, "confirm 3600", 3600].
func (a AddKeys) String() string {
	secs := strconv.FormatInt(int64(a.Lifetime/time.Second), 10)
	switch {
	case a.Mode == AddKeysAsk:
		return "ask"
	case a.Mode == AddKeysConfirm && a.Lifetime > 0:
		return "confirm " + secs
	case a.Mode == AddKeysConfirm:
		return "confirm"
	case a.Mode == AddKeysYes && a.Lifetime > 0:
		return secs
	case a.Mode == AddKeysYes:
		return "true"
	}
	return "false"
}

// The values of MoseyForwardUI: the family's words, as in frisket, chase
// and quoin [D: Dan, 2026-12-16, step 26 (3)]. There is no ask: a new
// machine is refuse until the user trusts it, then allow [D: Dan,
// 2026-12-19].
const (
	ForwardUIAllow  = "allow"
	ForwardUIRefuse = "refuse"
)

// value is the first line of a directive, and where it came from.
type value struct {
	pos     string
	args    []string
	rest    string
	literal bool // a User from -l or the destination: ssh expands no token in it
}

type resolver struct {
	env   Env
	host  string
	first map[string]value // the first value of each directive
	ids   []value          // every IdentityFile, in order
	files int
	stack []string // the files being read, for loop detection

	// final is true in the second pass that `Match final` asks for
	// (ssh.md §3.7). wantFinal says a Match line asked for it. hostname
	// is the host name that the first pass gave: in the second pass, Host
	// lines and Match host match it, and HostName lines change nothing.
	final     bool
	wantFinal bool
	hostname  string

	// hosts, when it is not nil, gets the patterns of each Host line,
	// and nothing else is read: HostNames lists, it does not resolve.
	hosts func([]string)
}

// Resolve gives the values for r.Destination, as ssh -G gives them for
// the subset of ssh.md §3. The files are read in the order of ssh.md
// §3.2: the command line, the destination's user and port, then -F FILE
// or ~/.ssh/config and the system file. It returns an error that names
// the file and the line for a mistake, and for a directive outside the
// subset in a block that applies.
func Resolve(r Request, e Env) (Resolved, error) {
	z := &resolver{env: e, first: map[string]value{}}
	user, host, port, err := splitDestination(r.Destination)
	if err != nil {
		return Resolved{}, err
	}
	z.host = host
	file, err := z.commandLine(r.Args)
	if err != nil {
		return Resolved{}, err
	}
	// The destination's parts come after the options [ssh: checked
	// black-box: `ssh -l a -G b@h` gives user a].
	if user != "" {
		z.set("user", value{pos: "the destination", args: []string{user}, literal: true})
	}
	if port != "" {
		if err := z.apply("the destination", line{keyword: "Port", key: "port", args: []string{port}}, true); err != nil {
			return Resolved{}, err
		}
	}
	if err := z.readFiles(file); err != nil {
		return Resolved{}, err
	}
	// `Match final` asks for a second pass over the same files. The values
	// of the first pass stay, and the first value still wins. The host
	// name is fixed first: the second pass matches Host lines and Match
	// host against it [ssh: ssh_config(5) Match; checked black-box,
	// OpenSSH 10.6p2] (ssh.md §3.7).
	if z.wantFinal {
		h, err := z.hostName()
		if err != nil {
			return Resolved{}, err
		}
		z.hostname, z.final, z.files = h, true, 0
		if err := z.readFiles(file); err != nil {
			return Resolved{}, err
		}
	}
	return z.finish(r.Agent)
}

// HostNames is the literal names of the Host lines in ~/.ssh/config and
// the system file, with the files that they include, in order, each once
// (ui.md §7.1: the hosts list). A pattern with *, ? or ! (negated),
// and a name that ValidHost refuses give no name, so `Host *` gives
// none. Only Host lines count: a Match line names no host. The other
// lines are not checked here; Resolve checks them for the host that the
// user picks.
func HostNames(e Env) ([]string, error) {
	var names []string
	seen := map[string]bool{}
	z := &resolver{env: e, first: map[string]value{}}
	z.hosts = func(patterns []string) {
		for _, p := range patterns {
			if strings.ContainsAny(p, "*?!") || !ValidHost(p) || seen[p] {
				continue
			}
			seen[p] = true
			names = append(names, p)
		}
	}
	if err := z.readFiles(""); err != nil {
		return nil, fmt.Errorf("listing the ssh config's hosts: %w", err)
	}
	return names, nil
}

// MaxHost is the longest host name that ValidHost takes, in bytes [derived:
// the largest host name that server.md §2.11 allows, as ui/hop's
// MaxHopName].
const MaxHost = 255

// ValidHost says whether s is a host that a destination can be by
// itself: what splitDestination gives as the host of s, with no user,
// no port and no ssh:// in front, and at most MaxHost bytes of UTF-8. So
// it holds no space, no control character, no @ and none of the shell's
// special characters, and does not start with "-" (badHost). It must be
// UTF-8 because the hosts list shows the name as a label, and the UI's
// values are UTF-8 (ui.md §4.2, §7.1).
func ValidHost(s string) bool {
	if len(s) > MaxHost || !utf8.ValidString(s) {
		return false
	}
	user, host, port, err := splitDestination(s)
	return err == nil && user == "" && port == "" && host == s
}

// DestinationHost is the host of the destination d: host, user@host or
// ssh://[user@]host[:port] (Request.Destination).
func DestinationHost(d string) (string, error) {
	_, host, _, err := splitDestination(d)
	return host, err
}

// readFiles reads -F FILE, or ~/.ssh/config and then the system file
// (ssh.md §3.2).
func (z *resolver) readFiles(file string) error {
	if file != "" {
		return z.read(file, 0, true, true, true)
	}
	if z.env.Home != "" {
		if err := z.read(z.env.join(z.env.Home, ".ssh", "config"), 0, true, false, true); err != nil {
			return err
		}
	}
	if z.env.System != "" {
		return z.read(z.env.System, 0, false, false, true)
	}
	return nil
}

// splitDestination cuts user@host and ssh://[user@]host[:port]. The user
// is up to the last @ [ssh: checked black-box: a@b@c is user a@b].
func splitDestination(d string) (user, host, port string, err error) {
	bad := func() (string, string, string, error) {
		return "", "", "", fmt.Errorf("%q is not a destination", d)
	}
	if len(d) == 0 || len(d) > maxValue || d[0] == '-' {
		return bad()
	}
	for i := 0; i < len(d); i++ {
		if d[i] <= ' ' || d[i] == 0x7f {
			return bad()
		}
	}
	rest, uri := strings.CutPrefix(d, "ssh://")
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		user, rest = rest[:i], rest[i+1:]
		if user == "" {
			return bad()
		}
	}
	host = rest
	if uri {
		if strings.HasPrefix(rest, "[") {
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return bad()
			}
			host, rest = rest[1:end], rest[end+1:]
			if rest != "" && rest[0] != ':' {
				return bad()
			}
			port = strings.TrimPrefix(rest, ":")
		} else if i := strings.LastIndexByte(rest, ':'); i >= 0 {
			host, port = rest[:i], rest[i+1:]
		}
		if strings.ContainsAny(host, "/[]") || strings.Contains(port, "/") || (strings.HasSuffix(rest, ":") && port == "") {
			return bad()
		}
	}
	if !validName(host, badHost) || (user != "" && !validName(user, badUser)) {
		return bad()
	}
	return user, host, port, nil
}

// badUser and badHost are the characters ssh refuses in a user or a host
// from the command line [ssh: checked black-box, OpenSSH 10.6p2, each
// printable ASCII character]. They are the shell's special characters.
// ssh puts %h and %r into ProxyCommand with no quoting, and a shell runs
// it (ssh.md §7). So a destination that mosey did not type itself, such
// as an ssh:// link or a saved target, must not run a command. A leading
// "-" is refused too, so that no name reads as an option. The config's
// own HostName and User are not checked, as ssh does not check them: the
// config is the user's own file (§5).
const (
	badUser = "\"$&'();<>\\`{|}"
	badHost = badUser + ","
)

// validName says whether s is not empty, does not start with "-", and
// holds no control character and no byte of bad.
func validName(s, bad string) bool {
	if s == "" || s[0] == '-' || strings.ContainsAny(s, bad) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

// commandLine applies the options as config lines, before every file
// (ssh.md §8). -l, -p and -i are User, Port and IdentityFile; the first
// on the line wins [ssh: checked black-box]. It returns the file of -F.
//
// -J V is -o ProxyJump=V at its place, with CommandLineJump's rules.
func (z *resolver) commandLine(args []string) (string, error) {
	if _, err := CommandLineJump(args); err != nil {
		return "", err
	}
	file := ""
	for i := 0; i < len(args); i += 2 {
		a := args[i]
		if len(a) != 2 || a[0] != '-' {
			return "", fmt.Errorf("%q is not an ssh option", a)
		}
		// bootstrap.ParseSSHOptions has already refused every other
		// option, with the user's message (ssh.md §8).
		if !strings.ContainsRune("oplFiJ", rune(a[1])) {
			return "", fmt.Errorf("%q is not an ssh option that mosey takes", a)
		}
		if i+1 == len(args) {
			return "", fmt.Errorf("ssh option %s needs a value", a)
		}
		v := args[i+1]
		var l line
		switch a[1] {
		case 'F':
			if file != "" {
				return "", errors.New("ssh option -F may be given only once")
			}
			file = v
			continue
		case 'o':
			var err error
			if l, err = lex(v); err != nil {
				return "", fmt.Errorf("ssh option -o %q: %w", v, err)
			}
			if l.key == "host" || l.key == "match" || l.key == "include" {
				return "", fmt.Errorf("ssh option -o %s is not supported by mosey's own SSH", l.keyword)
			}
			// ssh checks -o User as it checks -l [ssh: checked black-box].
			if l.key == "user" && len(l.args) == 1 && !validName(l.args[0], badUser) {
				return "", fmt.Errorf("ssh option -o %q: the user holds a character that ssh refuses", v)
			}
		case 'J':
			l = line{keyword: "ProxyJump", key: "proxyjump", args: []string{v}, rest: v}
		case 'p':
			l = line{keyword: "Port", key: "port", args: []string{v}}
		case 'l':
			// ssh takes -l as it is, with no token or variable in it.
			if len(v) > maxValue || !validName(v, badUser) {
				return "", fmt.Errorf("ssh option -l %q: the user holds a character that ssh refuses", v)
			}
			z.set("user", value{pos: "the command line", args: []string{v}, literal: true})
			continue
		case 'i':
			l = line{keyword: "IdentityFile", key: "identityfile", args: []string{v}}
		}
		if err := z.apply("the command line", l, true); err != nil {
			return "", err
		}
		// ssh checks a ProxyJump from the command line as it checks a
		// destination, whether it is used or not [ssh: checked black-box:
		// -o ProxyCommand=x -o ProxyJump='a;b' is "invalid hostname"].
		if l.key == "proxyjump" {
			if _, err := proxyJump(value{pos: "the command line", args: l.args, rest: l.rest}); err != nil {
				return "", err
			}
		}
	}
	return file, nil
}

// CommandLineJump applies ssh.md §3.10's rules for -J to the options of
// the command line, as two words each [ssh: checked black-box, OpenSSH
// 10.6p2]: -J is -o ProxyJump at its place, with only one -J and no -o
// ProxyJump before it, and no ProxyCommand of any value, none too, before
// it. jump says whether the command line gives a jump host: of ProxyJump
// and ProxyCommand the first wins, and ProxyJump none gives none. It is
// the one copy of these rules: Resolve applies it, and so does
// bootstrap.ParseSSHOptions, when mosey reads its command line, before
// any config (bootstrap.md §2). An -o value that does not lex is left to
// Resolve, which says why.
func CommandLineJump(args []string) (jump bool, err error) {
	var sawJump, sawProxy, decided bool
	for i := 0; i+1 < len(args); i += 2 {
		var l line
		switch args[i] {
		case "-J":
			if sawJump {
				return false, errors.New("only one -J is allowed; separate jump hosts with commas")
			}
			if sawProxy {
				return false, errors.New("-J cannot be used with a ProxyCommand given before it")
			}
			l = line{key: "proxyjump", args: []string{args[i+1]}}
		case "-o":
			if l, err = lex(args[i+1]); err != nil {
				l, err = line{}, nil
			} else if l.args == nil {
				l.args = []string{l.rest}
			}
		}
		switch l.key {
		case "proxyjump":
			if !decided {
				jump = !(len(l.args) == 1 && strings.EqualFold(l.args[0], "none"))
			}
			sawJump, decided = true, true
		case "proxycommand":
			sawProxy, decided = true, true
		}
	}
	return jump, nil
}

// read reads one config file. Each file starts with its lines applying to
// every host; a Host line starts a block for the rest of the file
// (ssh.md §3.3). A file that does not exist is skipped, except -F's.
// A file included from a block that does not apply is read, so that its
// values are checked, but nothing in it applies, not even after a Host *
// in it (applies is false) [ssh: checked black-box].
func (z *resolver) read(name string, depth int, user, must, applies bool) error {
	if depth > maxDepth {
		return fmt.Errorf("%s: Include is nested more than %d deep", name, maxDepth)
	}
	clean := z.env.clean(name)
	if slices.Contains(z.stack, clean) {
		return fmt.Errorf("%s: the file includes itself", name)
	}
	data, err := z.env.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) && !must {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the ssh config: %w", err)
	}
	if len(data) > MaxFile {
		return fmt.Errorf("%s: the file is larger than %d KiB", name, MaxFile>>10)
	}
	if z.files++; z.files > maxFiles {
		return fmt.Errorf("%s: more than %d config files", name, maxFiles)
	}
	z.stack = append(z.stack, clean)
	defer func() { z.stack = z.stack[:len(z.stack)-1] }()
	active := applies
	for n, text := range strings.Split(string(data), "\n") {
		pos := name + ":" + strconv.Itoa(n+1)
		l, err := lex(text)
		if err == errEmpty {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", pos, err)
		}
		if z.hosts != nil {
			// Only the Host lines and the files that Include names
			// count for the hosts list (HostNames). Every other line is
			// left to Resolve, which checks it for the host that is
			// asked for.
			switch l.key {
			case "host":
				z.hosts(l.args)
			case "include":
				if err := z.include(pos, l, depth, user, active); err != nil {
					return err
				}
			}
			continue
		}
		switch l.key {
		case "host":
			if len(l.args) == 0 || len(l.args) > maxPatterns {
				return fmt.Errorf("%s: Host needs 1 to %d patterns", pos, maxPatterns)
			}
			name := z.host
			if z.final {
				name = z.hostname
			}
			active = applies && matchHost(l.args, name)
		case "match":
			ok, err := z.match(pos, l, applies)
			if err != nil {
				return err
			}
			active = applies && ok
		case "include":
			if err := z.include(pos, l, depth, user, active); err != nil {
				return err
			}
		default:
			if err := z.apply(pos, l, active); err != nil {
				return err
			}
		}
	}
	return nil
}

// include reads the files of one Include line [ssh: ssh_config(5)]: a
// relative path is in ~/.ssh in a user file, and in the system file's
// directory in the system file. Glob matches are read in lexical order;
// a glob with no match and a missing file are not errors. ${VAR} is
// expanded; a path with a variable that is not set is skipped, as ssh
// skips it [ssh: ssh_config(5) ENVIRONMENT VARIABLES, checked black-box].
func (z *resolver) include(pos string, l line, depth int, user, active bool) error {
	if len(l.args) == 0 {
		return fmt.Errorf("%s: Include needs a path", pos)
	}
	for _, p := range l.args {
		p, err := z.tilde(p)
		if err != nil {
			return fmt.Errorf("%s: %w", pos, err)
		}
		if p, err = expand(p, nil, z.env.LookupEnv); errors.Is(err, errUnset) {
			continue
		} else if err != nil {
			return fmt.Errorf("%s: Include: %w", pos, err)
		}
		if !z.env.isAbs(p) {
			if user {
				p = z.env.join(z.env.Home, ".ssh", p)
			} else {
				p = z.env.join(z.env.dir(z.env.System), p)
			}
		}
		names := []string{p}
		if strings.ContainsAny(p, "*?[") {
			if names, err = z.env.Glob(p); err != nil {
				return fmt.Errorf("%s: Include %q: %w", pos, p, err)
			}
			slices.Sort(names)
		}
		for _, n := range names {
			if err := z.read(n, depth+1, user, false, active); err != nil {
				return err
			}
		}
	}
	return nil
}

// apply takes one directive. The values of a supported directive are
// checked in every block, as ssh checks them [ssh: checked black-box:
// `Port abc` under a Host that does not apply is an error]. Only a block
// that applies records a value, or refuses a directive (ssh.md §3.5).
func (z *resolver) apply(pos string, l line, active bool) error {
	if !supported[l.key] {
		if !active {
			return nil
		}
		_, ok := ignored[l.key]
		if want, only := ignoredIf[l.key]; only {
			ok = len(l.args) == 1 && slices.ContainsFunc(want, func(w string) bool { return strings.EqualFold(w, l.args[0]) })
		}
		if !ok && z.ignoresUnknown(l.key) {
			return nil
		}
		if !ok {
			return fmt.Errorf("%s: mosey's own SSH does not support %s", pos, l.keyword)
		}
		return nil
	}
	if err := check(l); err != nil {
		return fmt.Errorf("%s: %s: %w", pos, l.keyword, err)
	}
	if !active {
		return nil
	}
	v := value{pos: pos, args: l.args, rest: l.rest}
	if l.key == "identityfile" {
		// ssh keeps one copy of each path, as written [ssh: checked
		// black-box: IdentityFile /k twice, or -i /k and IdentityFile /k,
		// prints /k once]. The second pass of Match final reads the same
		// lines again, so this also keeps it from adding them twice.
		if !slices.ContainsFunc(z.ids, func(o value) bool { return o.args[0] == v.args[0] }) {
			z.ids = append(z.ids, v)
		}
		return nil
	}
	z.set(l.key, v)
	return nil
}

// ignoresUnknown says whether IgnoreUnknown covers the keyword key, in
// lower case (ssh.md §3.11). It covers only a keyword that OpenSSH does
// not know, as in ssh: a keyword that ssh knows is used there, so mosey
// refuses it as before (ssh.md §3.5). mosey's own keywords never reach
// here: they are supported, so always read. The first IgnoreUnknown that
// applies counts, and only for the lines after it [ssh: ssh_config(5)
// IgnoreUnknown; checked black-box, OpenSSH 10.6p2: a second line
// changes nothing, a line before it is an error, and the patterns
// match the keyword in any case].
func (z *resolver) ignoresUnknown(key string) bool {
	v, ok := z.first["ignoreunknown"]
	return ok && !openSSH[key] && matchList(lowerASCII(v.args[0]), key)
}

// set keeps the first value of a directive: first match wins [ssh:
// ssh_config(5)]. ProxyJump and ProxyCommand compete: "whichever is
// specified first will prevent later instances of the other from taking
// effect" [ssh: ssh_config(5)]. A ProxyCommand of any value, none too,
// stops a later ProxyJump; a ProxyJump with hops stops a later
// ProxyCommand; ProxyJump none stops only a later ProxyJump [ssh: checked
// black-box, OpenSSH 10.6p2] (ssh.md §3.10).
func (z *resolver) set(key string, v value) {
	if _, ok := z.first[key]; ok {
		return
	}
	switch key {
	case "proxyjump":
		if _, ok := z.first["proxycommand"]; ok {
			return
		}
	case "proxycommand":
		if j, ok := z.first["proxyjump"]; ok && !strings.EqualFold(jumpValue(j.rest), "none") {
			return
		}
	}
	z.first[key] = v
}

// check validates the arguments of a supported directive.
func check(l line) error {
	one := func() error {
		if len(l.args) != 1 {
			return errors.New("needs exactly one value")
		}
		return nil
	}
	switch l.key {
	case "hostname", "user", "identityfile", "identityagent", "hostkeyalias":
		if err := one(); err != nil {
			return err
		}
		if l.args[0] == "" {
			return errors.New("the value is empty")
		}
	case "port":
		if err := one(); err != nil {
			return err
		}
		if _, err := parsePort(l.args[0]); err != nil {
			return err
		}
	case "identitiesonly", "forwardagent":
		if err := one(); err != nil {
			return err
		}
		if _, err := parseBool(l.args[0]); err != nil {
			return err
		}
	case "connecttimeout":
		if err := one(); err != nil {
			return err
		}
		if _, err := parseTimeout(l.args[0]); err != nil {
			return err
		}
	case "stricthostkeychecking":
		if err := one(); err != nil {
			return err
		}
		if _, err := parseStrict(l.args[0]); err != nil {
			return err
		}
	case "userknownhostsfile", "globalknownhostsfile":
		if len(l.args) == 0 || slices.Contains(l.args, "") {
			return errors.New("needs one or more paths")
		}
		if len(l.args) > 1 && slices.Contains(l.args, "none") {
			return errors.New("none must be the only value")
		}
	case "kexalgorithms", "ciphers", "macs", "hostkeyalgorithms", "pubkeyacceptedalgorithms":
		if err := one(); err != nil {
			return err
		}
		keys := l.key == "hostkeyalgorithms" || l.key == "pubkeyacceptedalgorithms"
		if err := checkAlgorithms(l.args[0], keys); err != nil {
			return err
		}
	case "proxycommand":
		if l.rest == "" {
			return errors.New("needs a command")
		}
	case "proxyjump":
		return checkProxyJump(l)
	case "ignoreunknown":
		// One pattern list, its patterns cut at commas [ssh: checked
		// black-box, OpenSSH 10.6p2: two words are "extra arguments",
		// none is "no argument"].
		if err := one(); err != nil {
			return err
		}
		if l.args[0] == "" {
			return errors.New("the value is empty")
		}
	case "moseyforwardui":
		if err := one(); err != nil {
			return err
		}
		if _, err := parseForwardUI(l.args[0]); err != nil {
			return err
		}
	case "addkeystoagent":
		if _, err := parseAddKeys(l.args); err != nil {
			return err
		}
	case "batchmode":
		if err := one(); err != nil {
			return err
		}
		if _, err := parseBool(l.args[0]); err != nil {
			return err
		}
	}
	return nil
}

// parseForwardUI takes allow and refuse, in any case, as ssh takes its
// own words such as yes and no [D: Claude, 2026-12-16].
func parseForwardUI(s string) (string, error) {
	switch v := strings.ToLower(s); v {
	case ForwardUIAllow, ForwardUIRefuse:
		return v, nil
	}
	return "", fmt.Errorf("%q is not allow or refuse", s)
}

// parsePort takes a decimal number from 1 to 65535, with an optional +,
// or a service name such as http [ssh: checked black-box: Port +22 and
// Port http are taken; Port SSH, +0 and 0x16 are not]. ssh looks a name
// up with getservbyname, which is case-sensitive. net.LookupPort lowers
// the name, so a name with a capital is refused before the lookup.
func parsePort(s string) (int, error) {
	bad := fmt.Errorf("%q is not a port", s)
	if d := strings.TrimPrefix(s, "+"); d != "" && strings.Trim(d, "0123456789") == "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 1 || n > 65535 {
			return 0, bad
		}
		return n, nil
	}
	if len(s) == 0 || len(s) > 64 || s[0] < 'a' || s[0] > 'z' || strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-_.") != "" {
		return 0, bad
	}
	n, err := net.LookupPort("tcp", s)
	if err != nil || n < 1 || n > 65535 {
		return 0, bad
	}
	return n, nil
}

// parseBool takes yes and no, and true and false, in any case, as ssh
// does [ssh: checked black-box].
func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "yes", "true":
		return true, nil
	case "no", "false":
		return false, nil
	}
	return false, fmt.Errorf("%q is not yes or no", s)
}

// parseAddKeys reads AddKeysToAgent's words (ssh.md §4.3.3) [ssh:
// ssh_config(5); checked black-box with ssh -G -F, OpenSSH 10.6p2]: no,
// yes, ask or confirm in any case, false and true, confirm and a time,
// or a time alone. A time is ssh's time format, at most maxTimeout
// seconds; 0 is no lifetime, so "0" is yes and "confirm 0" is confirm.
// "yes 1h", "ask 1h", none, off and a third word are refused, as ssh
// refuses them.
func parseAddKeys(args []string) (AddKeys, error) {
	if len(args) == 0 || len(args) > 2 {
		return AddKeys{}, errors.New("needs one value, or confirm and a time")
	}
	word := strings.ToLower(args[0])
	if len(args) == 2 {
		if word != "confirm" {
			return AddKeys{}, fmt.Errorf("%q %q: only confirm takes a time", args[0], args[1])
		}
		d, err := parseLifetime(args[1])
		if err != nil {
			return AddKeys{}, err
		}
		return AddKeys{Mode: AddKeysConfirm, Lifetime: d}, nil
	}
	switch word {
	case "no", "false":
		return AddKeys{}, nil
	case "yes", "true":
		return AddKeys{Mode: AddKeysYes}, nil
	case "ask":
		return AddKeys{Mode: AddKeysAsk}, nil
	case "confirm":
		return AddKeys{Mode: AddKeysConfirm}, nil
	}
	d, err := parseLifetime(args[0])
	if err != nil {
		return AddKeys{}, fmt.Errorf("%q is not no, yes, ask, confirm or a time", args[0])
	}
	return AddKeys{Mode: AddKeysYes, Lifetime: d}, nil
}

// parseLifetime is a time of AddKeysToAgent: ssh's time format, with no
// none [ssh: checked black-box: "confirm none" is an invalid time].
func parseLifetime(s string) (time.Duration, error) {
	if strings.EqualFold(s, "none") {
		return 0, fmt.Errorf("%q is not a time", s)
	}
	return parseTimeout(s)
}

// maxTimeout is the largest ConnectTimeout ssh takes, in seconds [ssh:
// checked black-box: 2147483647 is taken, 2147483648 is not].
const maxTimeout = 1<<31 - 1

// timeUnits are the units of ssh's time format [ssh: sshd_config(5) TIME
// FORMATS], in seconds. The letters are taken in either case.
var timeUnits = map[byte]int64{'s': 1, 'm': 60, 'h': 3600, 'd': 86400, 'w': 604800}

// parseTimeout takes "none", or ssh's time format: terms of a decimal
// number and an optional unit, added together. A number with no unit is
// seconds. 0 is no timeout, as none is [ssh: checked black-box]. ssh
// refuses "None", a sum over maxTimeout, and two terms in seconds, such
// as 1s1s or 1s1, though 1m1m is taken [ssh: checked black-box]. Each
// rule here is one ssh was seen to apply, so a config that ssh takes in a
// block that does not apply does not stop mosey for every host.
func parseTimeout(s string) (time.Duration, error) {
	if s == "none" {
		return 0, nil
	}
	bad := fmt.Errorf("%q is not a time or none", s)
	var total int64
	seconds := false
	for i := 0; i < len(s); {
		j := i
		for j < len(s) && '0' <= s[j] && s[j] <= '9' {
			j++
		}
		n, err := strconv.ParseInt(s[i:j], 10, 64)
		if err != nil {
			return 0, bad
		}
		unit := byte('s')
		if j < len(s) {
			unit = s[j] | 0x20 // lower case
			j++
		}
		mult, ok := timeUnits[unit]
		if !ok || (unit == 's' && seconds) || n > maxTimeout/mult {
			return 0, bad
		}
		seconds = seconds || unit == 's'
		if total += n * mult; total > maxTimeout {
			return 0, bad
		}
		i = j
	}
	if s == "" {
		return 0, bad
	}
	return time.Duration(total) * time.Second, nil
}

// parseStrict gives the value as ssh -G prints it [ssh: checked
// black-box: yes prints true, no and off print false]. The value is kept
// for the log only: mosey never accepts an unknown key (ssh.md §5.3).
func parseStrict(s string) (string, error) {
	switch strings.ToLower(s) {
	case "yes", "true":
		return "true", nil
	case "no", "false", "off":
		return "false", nil
	case "ask":
		return "ask", nil
	case "accept-new":
		return "accept-new", nil
	}
	return "", fmt.Errorf("%q is not yes, no, ask, accept-new or off", s)
}

// The defaults of ssh_config(5) (ssh.md §3.2).
var (
	// [ssh: checked black-box: ssh -G of OpenSSH 10.6p2 with no IdentityFile]
	defaultIdentities = []string{"~/.ssh/id_rsa", "~/.ssh/id_ecdsa", "~/.ssh/id_ecdsa_sk", "~/.ssh/id_ed25519", "~/.ssh/id_ed25519_sk", "~/.ssh/id_mldsa44_ed25519"}
	defaultUserKnown  = []string{"~/.ssh/known_hosts", "~/.ssh/known_hosts2"}
	defaultGlobal     = []string{"/etc/ssh/ssh_known_hosts", "/etc/ssh/ssh_known_hosts2"}
)

// finish applies the defaults and expands the tokens. It runs after every
// file is read, because %p and %r can come from a later line than the
// line that uses them [ssh: checked black-box].
func (z *resolver) finish(agent byte) (Resolved, error) {
	r := Resolved{Host: z.host, Port: 22, User: z.env.LocalUser, StrictHostKeyChecking: "ask"}
	arg := func(key string) (string, bool) {
		v, ok := z.first[key]
		if !ok {
			return "", false
		}
		return v.args[0], true
	}
	if v, ok := z.first["user"]; ok {
		// ssh 10.6 expands tokens and ${VAR} in a User from the config or
		// -o, but not from -l or the destination [ssh: checked black-box:
		// User %h gives the host, User a% is an error]. mosey does not, so
		// it refuses them rather than log in as the literal text.
		if !v.literal && (strings.Contains(v.args[0], "%") || strings.Contains(v.args[0], "${")) {
			return Resolved{}, fmt.Errorf("%s: User %q: mosey's own SSH does not expand %% or ${} in User", v.pos, v.args[0])
		}
		r.User = v.args[0]
	}
	if r.User == "" {
		return Resolved{}, errors.New("no user name: set User, or the user before @")
	}
	if s, ok := arg("port"); ok {
		r.Port, _ = parsePort(s)
	}
	var err error
	if r.HostName, err = z.hostName(); err != nil {
		return Resolved{}, err
	}
	if r.HostName == "" {
		return Resolved{}, errors.New("the host name is empty")
	}
	if s, ok := arg("hostkeyalias"); ok {
		// ssh -G prints it in lower case, with no token or variable
		// expanded [ssh: checked black-box, OpenSSH 10.6p2].
		r.HostKeyAlias = lowerASCII(s)
	}
	// ProxyJump takes %h, %n, %p and %r, as ProxyCommand does [ssh:
	// ssh_config(5) TOKENS].
	pt := tokens{'h': r.HostName, 'n': z.host, 'p': strconv.Itoa(r.Port), 'r': r.User}
	jump := ""
	if v, ok := z.first["proxyjump"]; ok {
		hops, err := proxyJump(v)
		if err != nil {
			return Resolved{}, err
		}
		if hops != nil {
			r.ProxyJumpText = FormatHops(hops)
			// %j is the host of the last hop, as written: no token
			// expanded, no case changed, and no brackets [ssh: checked
			// black-box, OpenSSH 10.6p2: ProxyJump u@a:1,v@b:2 gives b,
			// u@[::1]:22 gives ::1, j%h gives j%h].
			jump = hops[len(hops)-1].Host
			if r.ProxyJump, err = expandHops(v.pos, hops, pt); err != nil {
				return Resolved{}, err
			}
		}
	}
	t := z.pathTokens(r, jump)
	ids := z.ids
	if len(ids) == 0 {
		for _, d := range defaultIdentities {
			ids = append(ids, value{pos: "the default", args: []string{d}})
		}
	}
	for _, v := range ids {
		p, err := z.path(v.args[0], t)
		if err != nil {
			return Resolved{}, fmt.Errorf("%s: IdentityFile: %w", v.pos, err)
		}
		r.IdentityFiles = append(r.IdentityFiles, p)
	}
	if r.UserKnownHosts, err = z.paths("userknownhostsfile", defaultUserKnown, t); err != nil {
		return Resolved{}, err
	}
	// GlobalKnownHostsFile is taken as written: no ~, no token and no
	// variable [ssh: checked black-box: ssh -G prints /x/%h and ~/g as they
	// are; ssh_config(5) TOKENS does not list it].
	global := defaultGlobal
	if z.env.GlobalKnownHosts != nil {
		global = z.env.GlobalKnownHosts
	}
	if r.GlobalKnownHosts, err = z.paths("globalknownhostsfile", global, nil); err != nil {
		return Resolved{}, err
	}
	if s, ok := arg("identitiesonly"); ok {
		r.IdentitiesOnly, _ = parseBool(s)
	}
	if s, ok := arg("forwardagent"); ok {
		r.ForwardAgent, _ = parseBool(s)
	}
	// -A and -a override ForwardAgent from every source (bootstrap.md §2.1).
	switch agent {
	case 'A':
		r.ForwardAgent = true
	case 'a':
		r.ForwardAgent = false
	}
	if s, ok := arg("connecttimeout"); ok {
		r.ConnectTimeout, _ = parseTimeout(s)
	}
	r.KexAlgorithms, _ = arg("kexalgorithms")
	r.Ciphers, _ = arg("ciphers")
	r.MACs, _ = arg("macs")
	r.HostKeyAlgorithms, _ = arg("hostkeyalgorithms")
	r.PubkeyAcceptedAlgorithms, _ = arg("pubkeyacceptedalgorithms")
	if s, ok := arg("stricthostkeychecking"); ok {
		r.StrictHostKeyChecking, _ = parseStrict(s)
	}
	if v, ok := z.first["addkeystoagent"]; ok {
		r.AddKeysToAgent, _ = parseAddKeys(v.args)
	}
	if s, ok := arg("batchmode"); ok {
		r.BatchMode, _ = parseBool(s)
	}
	r.ForwardUI = ForwardUIRefuse
	if s, ok := arg("moseyforwardui"); ok {
		r.ForwardUI, _ = parseForwardUI(s)
	}
	if v, ok := z.first["identityagent"]; ok {
		// none, SSH_AUTH_SOCK and $VAR are kept as they are: they name
		// no path, and ssh -G prints them so [ssh: ssh_config(5)
		// IdentityAgent; checked black-box: "None" is kept as written,
		// and is a path]. ${VAR} is a variable in a path.
		switch s := v.args[0]; {
		case s == "none", s == "SSH_AUTH_SOCK", strings.HasPrefix(s, "$") && !strings.HasPrefix(s, "${"):
			r.IdentityAgent = s
		default:
			if r.IdentityAgent, err = z.path(s, t); err != nil {
				return Resolved{}, fmt.Errorf("%s: IdentityAgent: %w", v.pos, err)
			}
		}
	}
	// none in any case is no proxy [ssh: checked black-box: NONE and None
	// print no proxycommand; "none # c" is a command]. ProxyCommand takes
	// only %h, %n, %p and %r [ssh: ssh_config(5) TOKENS].
	if v, ok := z.first["proxycommand"]; ok && !strings.EqualFold(v.rest, "none") {
		if r.ProxyCommand, err = expand(v.rest, pt, nil); err != nil {
			return Resolved{}, fmt.Errorf("%s: ProxyCommand: %w", v.pos, err)
		}
	}
	return r, nil
}

// hostName is the host name so far, as Match host sees it [ssh: checked
// black-box, OpenSSH 10.6p2]: in the second pass, the name the first pass
// gave; else the first HostName, with %h expanded to the host as typed;
// else the host as typed. ssh lowers it after the expansion [ssh: checked
// black-box: HostName %h.LAN for Dan gives dan.lan].
func (z *resolver) hostName() (string, error) {
	if z.final {
		return z.hostname, nil
	}
	h := z.host
	if v, ok := z.first["hostname"]; ok {
		var err error
		if h, err = expand(v.args[0], tokens{'h': z.host}, nil); err != nil {
			return "", fmt.Errorf("%s: HostName: %w", v.pos, err)
		}
	}
	return lowerASCII(h), nil
}

// user is the remote user so far, as Match user sees it: the first User,
// else the local user [ssh: checked black-box, OpenSSH 10.6p2: a User
// line after the Match line does not count].
func (z *resolver) user() string {
	if v, ok := z.first["user"]; ok {
		return v.args[0]
	}
	return z.env.LocalUser
}

// pathTokens are the tokens of IdentityFile, IdentityAgent and
// UserKnownHostsFile [ssh: ssh_config(5) TOKENS]: %%, %C, %d, %h, %i, %j,
// %k, %L, %l, %n, %p, %r and %u. jump is %j: the host of the last
// ProxyJump hop as written, or "" (ssh.md §3.3, §3.10). %i, %l, %L and
// %C are left out when Env does not know the local user ID or host name:
// they are then an error, not a wrong path.
func (z *resolver) pathTokens(r Resolved, jump string) tokens {
	t := tokens{
		'h': r.HostName, 'p': strconv.Itoa(r.Port), 'r': r.User,
		'n': z.host, 'd': z.env.Home, 'u': z.env.LocalUser, 'j': jump, 'k': z.host,
	}
	if r.HostKeyAlias != "" {
		t['k'] = r.HostKeyAlias
	}
	if z.env.UID != "" {
		t['i'] = z.env.UID
	}
	if l := z.env.LocalHost; l != "" {
		t['l'] = l
		t['L'], _, _ = strings.Cut(l, ".")
		// %C is the SHA-1 of %l%h%p%r%j, in hex [ssh: ssh_config(5)
		// TOKENS; checked black-box, OpenSSH 10.6p2]. It names a path,
		// so SHA-1 is no weakness here.
		sum := sha1.Sum([]byte(l + t['h'] + t['p'] + t['r'] + t['j']))
		t['C'] = hex.EncodeToString(sum[:])
	}
	return t
}

// paths expands the first line of a known-hosts directive, or the
// defaults. One line can name several files; "none" is no file. With no
// tokens, the paths are taken as written.
func (z *resolver) paths(key string, def []string, t tokens) ([]string, error) {
	v, ok := z.first[key]
	if !ok {
		v = value{pos: "the default", args: def}
	}
	if len(v.args) == 1 && v.args[0] == "none" {
		return nil, nil
	}
	if t == nil {
		return slices.Clone(v.args), nil
	}
	out := make([]string, 0, len(v.args))
	for _, a := range v.args {
		p, err := z.path(a, t)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", v.pos, key, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// path expands ~ at the start, then the tokens and ${VAR} in one pass, as
// ssh does for IdentityFile and UserKnownHostsFile [ssh: ssh_config(5)
// ENVIRONMENT VARIABLES; checked black-box: %%${HOME} gives % and the
// home]. A variable that is not set is an error. ssh refuses it in
// UserKnownHostsFile [ssh: checked black-box]. In IdentityFile mosey
// refuses it too, so that no key is read from a path ssh would not use
// [choice].
func (z *resolver) path(s string, t tokens) (string, error) {
	s, err := z.tilde(s)
	if err != nil {
		return "", err
	}
	return expand(s, t, z.env.LookupEnv)
}

// tilde expands ~ and ~/ to Env.Home. ~user is refused: mosey reads no
// password database (ssh.md §3.2). With Env.Windows, ~\ is the home too:
// \ is a path separator on Windows. Home + s[1:] keeps the separator
// as written, as Win32-OpenSSH does: ssh -G gives
// C:\Users\dan/.ssh/known_hosts [M: OpenSSH_for_Windows_9.5p2,
// 2026-12-24].
func (z *resolver) tilde(s string) (string, error) {
	if !strings.HasPrefix(s, "~") {
		return s, nil
	}
	if s != "~" && !strings.HasPrefix(s, "~/") && !(z.env.Windows && strings.HasPrefix(s, `~\`)) {
		return "", fmt.Errorf("%q: mosey expands only ~ and ~/", s)
	}
	if z.env.Home == "" {
		return "", fmt.Errorf("%q: there is no home directory", s)
	}
	return z.env.Home + s[1:], nil
}
