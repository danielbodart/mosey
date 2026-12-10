package sshconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Hop is one jump host of ProxyJump or -J (ssh.md §3.10, jump.md §3).
// Port 0 is "not given": the hop's own config, or 22, gives the port.
// User "" is the same for the user.
type Hop struct {
	User string
	Host string
	Port int
}

// String gives the hop in normal form, [user@]host[:port], with the host
// in brackets when it holds a ':'. ssh -G prints the last hop so [ssh:
// checked black-box, OpenSSH 10.6p2: -J ssh://u@a:022/ prints u@a:22,
// -J u@[::1]:22 prints u@[::1]:22, -J [a] prints a, -J a:http prints
// a:80].
func (h Hop) String() string {
	var b strings.Builder
	if h.User != "" {
		b.WriteString(h.User + "@")
	}
	if strings.Contains(h.Host, ":") {
		b.WriteString("[" + h.Host + "]")
	} else {
		b.WriteString(h.Host)
	}
	if h.Port != 0 {
		b.WriteString(":" + strconv.Itoa(h.Port))
	}
	return b.String()
}

// FormatHops gives hops in normal form, joined by commas. ParseProxyJump
// reads it back as the same hops.
func FormatHops(hops []Hop) string {
	s := make([]string, len(hops))
	for i, h := range hops {
		s[i] = h.String()
	}
	return strings.Join(s, ",")
}

// ParseProxyJump reads the value of -J, or of ProxyJump in a line that
// applies, with mosey's rules (ssh.md §3.10). It gives nil for "none" in
// any case. The tokens are not expanded: Resolve does that, per hop.
func ParseProxyJump(v string) ([]Hop, error) {
	if len(v) > maxValue {
		return nil, errors.New("the ProxyJump value is longer than 4 KiB")
	}
	if strings.EqualFold(v, "none") {
		return nil, nil
	}
	return parseHops(v, true)
}

// parseHops cuts a comma list of hops. A list with an empty hop is
// refused [ssh: checked black-box: a,,b, ,a and a, are refused].
//
// strict is mosey's rule for a value that is used: every hop's host and
// user must be names that a destination may hold (ssh.md §3.2). ssh
// checks them so for -J and -o ProxyJump, but not in a file [ssh: checked
// black-box: -J 'a;b' is refused, ProxyJump a;b in a file is taken]. The
// file's check (strict false) is ssh's own, because it runs in every
// block: a value that ssh takes in a block that does not apply must not
// stop mosey for every host (ssh.md §3.7).
func parseHops(v string, strict bool) ([]Hop, error) {
	parts := strings.Split(v, ",")
	hops := make([]Hop, 0, len(parts))
	for _, p := range parts {
		h, err := parseHop(p, strict)
		if err != nil {
			return nil, err
		}
		hops = append(hops, h)
	}
	// ssh takes none:, [none] and ssh://none as one hop to a host named
	// none, but prints it as none, which reads back as no jump host [ssh:
	// checked black-box, OpenSSH 10.6p2]. mosey refuses the one hop that
	// cannot print as itself.
	if h := hops[0]; strict && len(hops) == 1 && h.User == "" && h.Port == 0 && strings.EqualFold(h.Host, "none") {
		return nil, fmt.Errorf("%q is not a jump host: write none for no jump host", v)
	}
	return hops, nil
}

// parseHop reads [user@]host[:port] or ssh://[user@]host[:port][/]. Each
// rule is one ssh was seen to apply [ssh: checked black-box, OpenSSH
// 10.6p2]:
//
//   - The user is up to the last @, and is not empty: a@b@c is the user
//     a@b at c.
//   - A host in brackets may hold ':', for IPv6: [::1]:2202. Outside
//     brackets, one ':' starts the port, so ::1 and a:1:2 are refused.
//   - ssh:// takes one trailing /, and no brackets and no %: ssh://[::1]
//     and ssh://j%h are refused.
//   - The host holds no /. The port is empty (no port), or what Port
//     takes: a:, a:022, a:+22 and a:http are taken; a:0, a:65536 and
//     a:%p are not. So a port never holds a token.
func parseHop(p string, strict bool) (Hop, error) {
	bad := func() (Hop, error) { return Hop{}, fmt.Errorf("%q is not a jump host", p) }
	rest, uri := strings.CutPrefix(p, "ssh://")
	if uri {
		rest = strings.TrimSuffix(rest, "/")
		if strings.Contains(rest, "%") {
			return bad()
		}
	}
	var h Hop
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		h.User, rest = rest[:i], rest[i+1:]
		if h.User == "" {
			return bad()
		}
	}
	port := ""
	if strings.HasPrefix(rest, "[") {
		end := strings.IndexByte(rest, ']')
		if uri || end < 0 {
			return bad()
		}
		h.Host, rest = rest[1:end], rest[end+1:]
		if rest != "" {
			if rest[0] != ':' {
				return bad()
			}
			port = rest[1:]
		}
	} else {
		h.Host, port, _ = strings.Cut(rest, ":")
		if h.Host == "" {
			return bad()
		}
	}
	if strings.Contains(h.Host, "/") {
		return bad()
	}
	if port != "" {
		n, err := parsePort(port)
		if err != nil {
			return bad()
		}
		h.Port = n
	}
	if strict && !strictHop(h) {
		return bad()
	}
	return h, nil
}

// strictHop says whether the host and the user of h are names that a
// destination may hold (ssh.md §3.2): no shell character, no leading -,
// no control character, and no space. The host also holds no bracket
// and no /, so that the hop prints back as itself, and that it is a
// destination of its own (Request.ForHop), which is at most maxValue
// long. ssh takes -J '[[a]' as the host [a, and -J '[]' as an empty host;
// mosey refuses both.
func strictHop(h Hop) bool {
	if len(h.User)+len(h.Host) > maxValue-len("ssh://@[]:65535") {
		return false
	}
	if !validName(h.Host, badHost) || strings.ContainsAny(h.Host, " []/") {
		return false
	}
	// A user that starts with ssh:// would print as the other form.
	return h.User == "" || validName(h.User, badUser) && !strings.Contains(h.User, " ") && !strings.HasPrefix(h.User, "ssh://")
}

// jumpValue is a ProxyJump line's value as ssh reads it from a file: the
// rest of the line up to the first #, with no quote or backslash removed
// [ssh: checked black-box, OpenSSH 10.6p2: ProxyJump a#b gives a,
// ProxyJump "a b" gives "a b" with its quotes, and ProxyJump a\ b gives
// a\ b].
func jumpValue(rest string) string {
	v, _, _ := strings.Cut(rest, "#")
	return strings.TrimRight(v, " \t")
}

// checkProxyJump is the check of a ProxyJump line in every block: ssh's
// own, so that it refuses only what ssh refuses [ssh: checked black-box:
// ProxyJump a,,b under a Host that does not apply is an error].
func checkProxyJump(l line) error {
	v := jumpValue(l.rest)
	if v == "" {
		return errors.New("needs a value")
	}
	if strings.EqualFold(v, "none") {
		return nil
	}
	_, err := parseHops(v, false)
	return err
}

// proxyJump is the ProxyJump that applies, read with mosey's rules: the
// hops as written, and nil for none. ssh keeps quotes, backslashes and
// spaces in a ProxyJump from a file as part of the host, and stops at a
// # inside a word, where every other directive reads them as ssh.md §3.3
// says. mosey refuses such a value rather than connect to a host that
// ssh would not (ssh.md §3.10).
func proxyJump(v value) ([]Hop, error) {
	raw := jumpValue(v.rest)
	if len(v.args) != 1 || v.args[0] != raw {
		return nil, fmt.Errorf("%s: ProxyJump: mosey's own SSH takes no quotes, backslashes, spaces or # in ProxyJump", v.pos)
	}
	hops, err := ParseProxyJump(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: ProxyJump: %w", v.pos, err)
	}
	return hops, nil
}

// expandHops expands the tokens of each hop's user and host: %h, %n, %p,
// %r and %% [ssh: ssh_config(5) TOKENS; checked black-box, OpenSSH
// 10.6p2, by a ProxyCommand that ssh ran for the hop:
// ProxyJump u%r@j-%h-%n-%p-%r-%% gave the hop's user and host with the
// destination's values]. ssh expands each hop after the split, so a
// comma from a token does not make two hops [ssh: checked black-box:
// HostName a,b with ProxyJump x%h is "hostname contains invalid
// characters"]. The result must be a name a destination may hold, as the
// value was before the expansion. A ':' from %h is taken, as an IPv6
// address: the hop then prints in brackets.
func expandHops(pos string, hops []Hop, t tokens) ([]Hop, error) {
	out := make([]Hop, len(hops))
	for i, h := range hops {
		var err error
		if h.Host, err = expand(h.Host, t, nil); err != nil {
			return nil, fmt.Errorf("%s: ProxyJump: %w", pos, err)
		}
		if h.User != "" {
			if h.User, err = expand(h.User, t, nil); err != nil {
				return nil, fmt.Errorf("%s: ProxyJump: %w", pos, err)
			}
		}
		if !strictHop(h) {
			return nil, fmt.Errorf("%s: ProxyJump: the jump host %q holds a character that mosey refuses", pos, h.String())
		}
		out[i] = h
	}
	return out, nil
}

// ForHop is the request that resolves the jump host h, as ssh resolves it
// [ssh: ssh_config(5) ProxyJump: the destination's config "is not
// generally applied to jump hosts"]. It keeps only -F: the file of -F
// applies to every hop [ssh: checked black-box, 2026-12-10], and the
// other options are the destination's own (ssh.md §3.10). The hop's user
// and port go in the destination, so they come before the hop's User
// and Port lines, as a destination's do (ssh.md §3.2).
func (r Request) ForHop(h Hop) Request {
	var args []string
	for i := 0; i+1 < len(r.Args); i += 2 {
		if r.Args[i] == "-F" {
			args = append(args, r.Args[i], r.Args[i+1])
		}
	}
	return Request{Destination: "ssh://" + h.String(), Args: args}
}

// OwnArgs is the destination's own options in a command line of two
// words each: all but -J, -o ProxyJump and -o ProxyCommand, which say
// how to reach the destination and not how to log in to it. A new window
// through the same jump host gives them after its own -J (jump.md
// §14.4), so that -F, -l, -p, -i and -o still apply to the destination.
// An -o value that does not lex is kept: Resolve says why, as it did for
// the first command.
func OwnArgs(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "-J":
			continue
		case "-o":
			if l, err := lex(args[i+1]); err == nil && (l.key == "proxyjump" || l.key == "proxycommand") {
				continue
			}
		}
		out = append(out, args[i], args[i+1])
	}
	return out
}
