package sshconfig

import (
	"errors"
	"fmt"
	"strings"
)

// matchHost says whether a Host line applies to host [ssh: ssh_config(5)
// PATTERNS]: at least one plain pattern matches and no negated pattern
// matches. A line of negated patterns only never matches. The comparison
// is case-sensitive, against the host as typed [ssh: checked black-box,
// OpenSSH 10.6: `Host Dan-Desktop` matches Dan-Desktop, not dan-desktop].
func matchHost(patterns []string, host string) bool {
	hit := false
	for _, p := range patterns {
		if neg, ok := strings.CutPrefix(p, "!"); ok {
			if matchPattern(neg, host) {
				return false
			}
		} else if !hit && matchPattern(p, host) {
			hit = true
		}
	}
	return hit
}

// criterion is one condition of a Match line: a name, its argument, and
// a ! before it.
type criterion struct {
	neg       bool
	name, arg string
}

// noArgument are the Match criteria that take no argument, and
// withArgument those that take one [ssh: ssh_config(5) Match].
var (
	noArgument   = map[string]bool{"all": true, "canonical": true, "final": true}
	withArgument = map[string]bool{
		"exec": true, "localnetwork": true, "host": true, "originalhost": true, "tagged": true,
		"command": true, "user": true, "localuser": true, "version": true, "sessiontype": true,
	}
)

// parseMatch reads the criteria of a Match line. A mistake here is an
// error in every block, as ssh stops with "Bad Match condition" [ssh:
// checked black-box, OpenSSH 10.6p2]:
//
//   - no criterion, an unknown one, or "!" twice;
//   - a criterion with no argument, or an empty one ("host=" or host "");
//   - all, canonical or final with "=";
//   - all that is not alone or right after one canonical or final.
//
// The names are case-insensitive. NAME=ARG is the same as NAME ARG.
func parseMatch(args []string) ([]criterion, error) {
	if len(args) == 0 {
		return nil, errors.New("needs a condition")
	}
	var cs []criterion
	for i := 0; i < len(args); i++ {
		var c criterion
		w, neg := strings.CutPrefix(args[i], "!")
		name, arg, eq := strings.Cut(w, "=")
		c.neg, c.name = neg, strings.ToLower(name)
		switch {
		case noArgument[c.name]:
			if eq {
				return nil, fmt.Errorf("%s takes no argument", name)
			}
		case withArgument[c.name]:
			if !eq {
				if i+1 == len(args) {
					return nil, fmt.Errorf("%s needs an argument", name)
				}
				i++
				arg = args[i]
			}
			if arg == "" {
				return nil, fmt.Errorf("%s needs an argument", name)
			}
			c.arg = arg
		default:
			return nil, fmt.Errorf("%q is not a condition", args[i])
		}
		cs = append(cs, c)
	}
	for i, c := range cs {
		after := i == 1 && (cs[0].name == "canonical" || cs[0].name == "final")
		if c.name == "all" && (i != len(cs)-1 || i > 0 && !after) {
			return nil, errors.New("all cannot be combined with other conditions")
		}
	}
	return cs, nil
}

// match reads a Match line and says whether its block applies (ssh.md
// §3.7). All criteria must be true [ssh: ssh_config(5) Match]. mosey
// tests all, canonical, final, host, originalhost, user and localuser.
// Any other criterion it cannot test. Then:
//
//   - if a criterion that mosey tests is false, the block cannot apply,
//     whatever the others say: it is skipped;
//   - else, if the line can apply at all (applies), the block may apply
//     to this connection, so it is an error that names the line and the
//     criterion. To skip it could drop a value that ssh would use.
//
// A line with final asks for the second pass, even where its block cannot
// apply [ssh: checked black-box, OpenSSH 10.6p2: "Match host x final",
// and one in an Include under a Host that does not apply, both start it].
// "!final" does not.
func (z *resolver) match(pos string, l line, applies bool) (bool, error) {
	cs, err := parseMatch(l.args)
	if err != nil {
		return false, fmt.Errorf("%s: Match: %w", pos, err)
	}
	ok, unknown := true, ""
	for _, c := range cs {
		var hit bool
		switch c.name {
		case "all":
			hit = true
		case "canonical":
			// mosey does not canonicalize: CanonicalizeHostname is
			// refused where it applies (ssh.md §3.5). Then canonical
			// matches only in the second pass [ssh: checked black-box,
			// OpenSSH 10.6p2: "Match canonical" applies only when a
			// Match final asks for that pass].
			hit = z.final
		case "final":
			hit = z.final
			if !c.neg {
				z.wantFinal = true
			}
		case "host":
			// The host name so far, after HostName, case-insensitive
			// [ssh: ssh_config(5); checked black-box].
			h, err := z.hostName()
			if err != nil {
				return false, err
			}
			hit = matchList(lowerASCII(c.arg), h)
		case "originalhost":
			// The host as typed, case-insensitive [ssh: checked
			// black-box, OpenSSH 10.6p2].
			hit = matchList(lowerASCII(c.arg), lowerASCII(z.host))
		case "user":
			// Case-sensitive [ssh: checked black-box].
			hit = matchList(c.arg, z.user())
		case "localuser":
			hit = matchList(c.arg, z.env.LocalUser)
		default:
			if unknown == "" {
				unknown = c.name + " " + c.arg
				if c.neg {
					unknown = "!" + unknown
				}
			}
			continue
		}
		if hit == c.neg {
			ok = false
		}
	}
	if ok && applies && unknown != "" {
		return false, fmt.Errorf("%s: mosey's own SSH cannot test Match %s, so it cannot tell if this block applies to %s", pos, unknown, z.host)
	}
	return ok, nil
}

// matchList matches s against a comma-separated list of patterns, as a
// Host line matches its patterns [ssh: ssh_config(5) PATTERNS]: one plain
// pattern matches and no negated pattern does.
func matchList(list, s string) bool {
	return matchHost(strings.Split(list, ","), s)
}

// matchPattern matches s against a pattern where * is any run of bytes
// and ? is one byte. It is iterative: on a mismatch it goes back to the
// last *, and lets it take one more byte. So a pattern of many * uses no
// stack, and the time is O(len(p) × len(s)) [derived].
func matchPattern(p, s string) bool {
	pi, si := 0, 0
	star, mark := -1, 0
	for si < len(s) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == s[si]) && p[pi] != '*':
			pi++
			si++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, si
			pi++
		case star >= 0:
			mark++
			pi, si = star+1, mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// tokens are the values of %h, %p and %r for one directive. A letter
// that is not in it is an unknown token.
type tokens map[byte]string

// errUnset is the error for ${VAR} when VAR is not set.
var errUnset = errors.New("the variable is not set")

// expand replaces the tokens of ssh_config(5) TOKENS in s: %% is a
// literal %, and each other %x must be in t. Any other % sequence, and a
// % at the end, is an error, as ssh refuses an unknown token [ssh]. With
// t nil, % is a plain character.
//
// With env not nil, it also replaces ${VAR} by the variable, in the same
// pass, so a value is never expanded again [ssh: ssh_config(5)
// ENVIRONMENT VARIABLES; checked black-box: %%${HOME} gives % and the
// home, $HOME stays]. A ${ with no }, an empty name and a variable that
// is not set are errors, as ssh refuses them [ssh: checked black-box].
func expand(s string, t tokens, env func(string) (string, bool)) (string, error) {
	if strings.IndexByte(s, '%') < 0 && (env == nil || !strings.Contains(s, "${")) {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if env != nil && s[i] == '$' && i+1 < len(s) && s[i+1] == '{' {
			end := strings.IndexByte(s[i+2:], '}')
			if end < 0 {
				return "", fmt.Errorf("%q has a ${ with no }", s)
			}
			name := s[i+2 : i+2+end]
			if name == "" {
				return "", fmt.Errorf("%q has an empty ${}", s)
			}
			v, ok := env(name)
			if !ok {
				return "", fmt.Errorf("%q: ${%s}: %w", s, name, errUnset)
			}
			b.WriteString(v)
			if b.Len() > maxValue {
				return "", fmt.Errorf("%q is longer than 4 KiB when expanded", s)
			}
			i += 2 + end
			continue
		}
		if s[i] != '%' || t == nil {
			b.WriteByte(s[i])
			continue
		}
		if i+1 == len(s) {
			return "", fmt.Errorf("%q ends with %%", s)
		}
		i++
		if s[i] == '%' {
			b.WriteByte('%')
			continue
		}
		v, ok := t[s[i]]
		if !ok {
			return "", fmt.Errorf("%q has the unknown token %%%c", s, s[i])
		}
		b.WriteString(v)
		if b.Len() > maxValue {
			return "", fmt.Errorf("%q is longer than 4 KiB when expanded", s)
		}
	}
	return b.String(), nil
}

// lowerASCII is strings.ToLower for ASCII letters only, as ssh lowers a
// host name: other bytes stay as they are.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
