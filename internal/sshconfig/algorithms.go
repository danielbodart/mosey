package sshconfig

import (
	"fmt"
	"slices"
	"strings"
)

// checkAlgorithms validates a KexAlgorithms, Ciphers, MACs,
// HostKeyAlgorithms or PubkeyAcceptedAlgorithms value as OpenSSH 10.6p2
// does [ssh: checked black-box with ssh -G]. A - list takes anything,
// patterns too: "-" alone removes nothing. Any other list, after an
// optional + or ^, needs a name and skips an empty name: "a,,b" is a and
// b. Only the key lists (patterns true) take * or ? there: ssh takes
// "HostKeyAlgorithms ssh-*" but refuses "Ciphers aes*". mosey does not
// check the names themselves: the system file is shared with OpenSSH,
// which knows names that mosey does not, and Algorithms drops them
// (ssh.md §3.9).
func checkAlgorithms(s string, patterns bool) error {
	if strings.HasPrefix(s, "-") {
		return nil
	}
	list := s
	if strings.HasPrefix(list, "+") || strings.HasPrefix(list, "^") {
		list = list[1:]
	}
	if strings.Trim(list, ",") == "" {
		return fmt.Errorf("%q has no algorithm name", s)
	}
	if !patterns && strings.ContainsAny(list, "*?") {
		return fmt.Errorf("%q: only a list that starts with - takes a pattern", s)
	}
	return nil
}

// Algorithms is the list that a KexAlgorithms, Ciphers, MACs,
// HostKeyAlgorithms or PubkeyAcceptedAlgorithms value gives, as OpenSSH
// assembles it [ssh: ssh_config(5)], over accepted: mosey's own list, in
// mosey's order (ssh.md §3.9).
//
//   - "" (not set): accepted.
//   - "+a,b": accepted, then a and b.
//   - "-a,b": accepted, less each name that a or b matches.
//   - "^a,b": a and b, then the rest of accepted.
//   - "a,b": a and b.
//
// A name may be a pattern with * and ?: in a - list it removes each name
// it matches; elsewhere (key lists only, see checkAlgorithms) it stands
// for each name of accepted that it matches, in accepted's order, as ssh
// expands it [ssh: checked black-box, "HostKeyAlgorithms ssh-*"]. An
// empty name is skipped. Then the result keeps only the names in
// accepted, each once, in the configured order. So a value can drop or reorder mosey's
// algorithms but never add one. The result can be empty: the caller
// refuses the host then.
func Algorithms(value string, accepted []string) []string {
	if value == "" {
		return slices.Clone(accepted)
	}
	expand := func(list string) []string {
		var out []string
		for _, n := range strings.Split(list, ",") {
			for _, a := range accepted {
				if matchPattern(n, a) {
					out = append(out, a)
				}
			}
		}
		return out
	}
	var list []string
	switch value[0] {
	case '+':
		list = append(slices.Clone(accepted), expand(value[1:])...)
	case '-':
		drop := strings.Split(value[1:], ",")
		for _, a := range accepted {
			if !slices.ContainsFunc(drop, func(p string) bool { return matchPattern(p, a) }) {
				list = append(list, a)
			}
		}
	case '^':
		list = append(expand(value[1:]), accepted...)
	default:
		list = expand(value)
	}
	var out []string
	for _, a := range list {
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
