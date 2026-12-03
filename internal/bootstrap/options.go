package bootstrap

import (
	"fmt"
	"strings"
)

// SSHOptions are the user's ssh options (§2.1), normalised to one flag per
// argument and each option's value as an argument of its own, with -A and
// -a taken out.
type SSHOptions struct {
	Args []string
	// Agent is the last of -A ('A') and -a ('a') given, or 0 for neither:
	// ssh's own last-wins rule (D25).
	Agent byte
}

// The ssh option letters that mosey's own SSH takes (§2.1, ssh.md §8):
// these, which each take a value, and -A and -a. Every other letter is
// refused here, when the command line is read, and not later by the SSH.
// Saying so is kinder than silently lacking what the user asked for.
const (
	passValues  = "Filop"
	agentLetter = "Aa"
)

// SSHValueLetters are the ssh option letters that take a value: what
// mosey's shell completion needs to find DESTINATION after -- as
// SplitSSHOptions does.
const SSHValueLetters = passValues

// UsageError is a mistake on the command line (exit 2).
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

// SplitSSHOptions splits what follows mosey's -- into the ssh options and
// the rest, which starts at DESTINATION (§2): the first word that is not
// an option or an option's separate value, by ssh's getopt rules for the
// options mosey takes. It judges nothing: ParseSSHOptions then reads the
// options, and refuses every other one.
func SplitSSHOptions(args []string) (opts, rest []string) {
	i := 0
	for i < len(args) {
		a := args[i]
		if len(a) < 2 || a[0] != '-' {
			break
		}
		i++
		for j := 1; j < len(a) && a != "--"; j++ {
			if strings.IndexByte(passValues, a[j]) >= 0 {
				if j == len(a)-1 {
					i++ // the value is the next word
				}
				break
			}
		}
	}
	i = min(i, len(args))
	return args[:i], args[i:]
}

// ParseSSHOptions reads the options given after --, with ssh's getopt
// rules: clusters (-Ap2222), values attached (-p2222, -oUser=x) or
// separate (-p 2222). A bare word, a second --, a letter that mosey's own
// SSH does not take, or a missing value is a *UsageError.
func ParseSSHOptions(args []string) (SSHOptions, error) {
	var o SSHOptions
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return SSHOptions{}, &UsageError{"mosey: -- may be given only once"}
		}
		if len(a) < 2 || a[0] != '-' {
			return SSHOptions{}, &UsageError{fmt.Sprintf("mosey: %q is not an ssh option", a)}
		}
		for j := 1; j < len(a); j++ {
			l := a[j]
			switch {
			case strings.IndexByte(agentLetter, l) >= 0:
				o.Agent = l
			case strings.IndexByte(passValues, l) >= 0:
				value := a[j+1:]
				if value == "" {
					if i+1 == len(args) {
						return SSHOptions{}, &UsageError{fmt.Sprintf("mosey: ssh option -%c needs a value", l)}
					}
					i++
					value = args[i]
				}
				o.Args = append(o.Args, "-"+string(l), value)
				j = len(a) // the value was the rest of the argument
			default:
				return SSHOptions{}, &UsageError{fmt.Sprintf("mosey: ssh option -%c is not supported by mosey's own SSH", l)}
			}
		}
	}
	return o, nil
}
