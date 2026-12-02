package sshconfig

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Request is what the user typed: the destination, and the ssh options
// that bootstrap.ParseSSHOptions kept, in its normal form (bootstrap.md
// §2.1, ssh.md §8).
type Request struct {
	Destination string   // host, user@host, or ssh://[user@]host[:port]
	Args        []string // -o K=V, -p N, -l U, -i F, -F FILE, each as two words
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
}

// OSEnv is the Env of this process: $HOME, the user name, the files on
// disk and /etc/ssh/ssh_config. ssh takes the home directory from the
// password database. mosey takes $HOME, because Android has no password
// database for the app (ssh.md §3.2) [choice].
func OSEnv() Env {
	home, _ := os.UserHomeDir()
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return Env{Home: home, LocalUser: name, ReadFile: readBounded, Glob: filepath.Glob, System: "/etc/ssh/ssh_config"}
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
}

// value is the first line of a directive, and where it came from.
type value struct {
	pos  string
	args []string
	rest string
}

type resolver struct {
	env   Env
	host  string
	first map[string]value // the first value of each directive
	ids   []value          // every IdentityFile, in order
	files int
	stack []string // the files being read, for loop detection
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
		z.set("user", value{pos: "the destination", args: []string{user}})
	}
	if port != "" {
		if err := z.apply("the destination", line{keyword: "Port", key: "port", args: []string{port}}, true); err != nil {
			return Resolved{}, err
		}
	}
	switch {
	case file != "":
		if err := z.read(file, 0, true, true); err != nil {
			return Resolved{}, err
		}
	default:
		if e.Home != "" {
			if err := z.read(filepath.Join(e.Home, ".ssh", "config"), 0, true, false); err != nil {
				return Resolved{}, err
			}
		}
		if e.System != "" {
			if err := z.read(e.System, 0, false, false); err != nil {
				return Resolved{}, err
			}
		}
	}
	return z.finish(r.Agent)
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
	if host == "" {
		return bad()
	}
	return user, host, port, nil
}

// commandLine applies the options as config lines, before every file
// (ssh.md §8). -l, -p and -i are User, Port and IdentityFile; the first
// on the line wins [ssh: checked black-box]. It returns the file of -F.
func (z *resolver) commandLine(args []string) (string, error) {
	file := ""
	for i := 0; i < len(args); i += 2 {
		a := args[i]
		if len(a) != 2 || a[0] != '-' {
			return "", fmt.Errorf("%q is not an ssh option", a)
		}
		if !strings.ContainsRune("oplFi", rune(a[1])) {
			return "", fmt.Errorf("ssh option %s is not supported by mosey's own SSH", a)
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
		case 'p':
			l = line{keyword: "Port", key: "port", args: []string{v}}
		case 'l':
			l = line{keyword: "User", key: "user", args: []string{v}}
		case 'i':
			l = line{keyword: "IdentityFile", key: "identityfile", args: []string{v}}
		}
		if err := z.apply("the command line", l, true); err != nil {
			return "", err
		}
	}
	return file, nil
}

// read reads one config file. Each file starts with its lines applying to
// every host; a Host line starts a block for the rest of the file
// (ssh.md §3.3). A file that does not exist is skipped, except -F's.
func (z *resolver) read(name string, depth int, user, must bool) error {
	if depth > maxDepth {
		return fmt.Errorf("%s: Include is nested more than %d deep", name, maxDepth)
	}
	clean := filepath.Clean(name)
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
	active := true
	for n, text := range strings.Split(string(data), "\n") {
		pos := name + ":" + strconv.Itoa(n+1)
		l, err := lex(text)
		if err == errEmpty {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", pos, err)
		}
		switch l.key {
		case "host":
			if len(l.args) == 0 || len(l.args) > maxPatterns {
				return fmt.Errorf("%s: Host needs 1 to %d patterns", pos, maxPatterns)
			}
			active = matchHost(l.args, z.host)
		case "match":
			// Its condition can run a program or test what ssh has
			// resolved so far: mosey cannot tell if it applies.
			return fmt.Errorf("%s: mosey's own SSH does not support %s", pos, l.keyword)
		case "include":
			if !active {
				continue
			}
			if err := z.include(pos, l, depth, user); err != nil {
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
// a glob with no match and a missing file are not errors.
func (z *resolver) include(pos string, l line, depth int, user bool) error {
	if len(l.args) == 0 {
		return fmt.Errorf("%s: Include needs a path", pos)
	}
	for _, p := range l.args {
		p, err := z.tilde(p)
		if err != nil {
			return fmt.Errorf("%s: %w", pos, err)
		}
		if !filepath.IsAbs(p) {
			if user {
				p = filepath.Join(z.env.Home, ".ssh", p)
			} else {
				p = filepath.Join(filepath.Dir(z.env.System), p)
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
			if err := z.read(n, depth+1, user, false); err != nil {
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
		if l.key == "addressfamily" && !(len(l.args) == 1 && strings.EqualFold(l.args[0], "any")) {
			ok = false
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
		z.ids = append(z.ids, v)
		return nil
	}
	z.set(l.key, v)
	return nil
}

// set keeps the first value of a directive: first match wins [ssh:
// ssh_config(5)].
func (z *resolver) set(key string, v value) {
	if _, ok := z.first[key]; !ok {
		z.first[key] = v
	}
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
	case "hostname", "user", "identityfile":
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
	case "proxycommand":
		if l.rest == "" {
			return errors.New("needs a command")
		}
	}
	return nil
}

func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 || s[0] == '+' {
		return 0, fmt.Errorf("%q is not a port", s)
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

// parseTimeout takes whole seconds up to 3600 [choice], or none. 0 is
// none too, as ssh takes it [ssh: checked black-box].
func parseTimeout(s string) (time.Duration, error) {
	if strings.EqualFold(s, "none") {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 3600 || s[0] == '+' {
		return 0, fmt.Errorf("%q is not 0 to 3600 seconds or none", s)
	}
	return time.Duration(n) * time.Second, nil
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
	defaultIdentities = []string{"~/.ssh/id_rsa", "~/.ssh/id_ecdsa", "~/.ssh/id_ecdsa_sk", "~/.ssh/id_ed25519", "~/.ssh/id_ed25519_sk"}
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
	if s, ok := arg("user"); ok {
		r.User = s
	}
	if r.User == "" {
		return Resolved{}, errors.New("no user name: set User, or the user before @")
	}
	if s, ok := arg("port"); ok {
		r.Port, _ = parsePort(s)
	}
	r.HostName = z.host
	if s, ok := arg("hostname"); ok {
		h, err := expand(s, tokens{'h': z.host})
		if err != nil {
			return Resolved{}, fmt.Errorf("%s: HostName: %w", z.first["hostname"].pos, err)
		}
		r.HostName = h
	}
	// ssh lowers the host name after the expansion [ssh: checked
	// black-box: HostName %h.LAN for Dan gives dan.lan].
	r.HostName = lowerASCII(r.HostName)
	if r.HostName == "" {
		return Resolved{}, errors.New("the host name is empty")
	}
	t := tokens{'h': r.HostName, 'p': strconv.Itoa(r.Port), 'r': r.User}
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
	var err error
	if r.UserKnownHosts, err = z.paths("userknownhostsfile", defaultUserKnown, t); err != nil {
		return Resolved{}, err
	}
	if r.GlobalKnownHosts, err = z.paths("globalknownhostsfile", defaultGlobal, t); err != nil {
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
	if s, ok := arg("stricthostkeychecking"); ok {
		r.StrictHostKeyChecking, _ = parseStrict(s)
	}
	if v, ok := z.first["proxycommand"]; ok && v.rest != "none" {
		if r.ProxyCommand, err = expand(v.rest, t); err != nil {
			return Resolved{}, fmt.Errorf("%s: ProxyCommand: %w", v.pos, err)
		}
	}
	return r, nil
}

// paths expands the first line of a known-hosts directive, or the
// defaults. One line can name several files; "none" is no file.
func (z *resolver) paths(key string, def []string, t tokens) ([]string, error) {
	v, ok := z.first[key]
	if !ok {
		v = value{pos: "the default", args: def}
	}
	if len(v.args) == 1 && v.args[0] == "none" {
		return nil, nil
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

// path expands ~ at the start, then the tokens.
func (z *resolver) path(s string, t tokens) (string, error) {
	s, err := z.tilde(s)
	if err != nil {
		return "", err
	}
	return expand(s, t)
}

// tilde expands ~ and ~/ to Env.Home. ~user is refused: mosey reads no
// password database (ssh.md §3.2).
func (z *resolver) tilde(s string) (string, error) {
	if !strings.HasPrefix(s, "~") {
		return s, nil
	}
	if s != "~" && !strings.HasPrefix(s, "~/") {
		return "", fmt.Errorf("%q: mosey expands only ~ and ~/", s)
	}
	if z.env.Home == "" {
		return "", fmt.Errorf("%q: there is no home directory", s)
	}
	return z.env.Home + s[1:], nil
}
