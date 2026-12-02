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
