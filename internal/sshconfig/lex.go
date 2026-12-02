package sshconfig

import (
	"errors"
	"strings"
)

// Bounds on the config (ssh.md §3.4, §3.6) [choice]. The config is not
// attacker input, but a mistake in it must not use much memory or time.
const (
	MaxFile     = 256 << 10 // one file, as bootstrap.MaxConfig
	maxLine     = 4 << 10
	maxPatterns = 256 // the patterns of one Host line
	maxValue    = 4 << 10
	maxDepth    = 16 // Include depth
	maxFiles    = 64 // all files together
)

// line is one directive: the keyword and its arguments.
type line struct {
	keyword string   // as written, for messages
	key     string   // lower case
	args    []string // the arguments, quotes removed
	rest    string   // the text after the keyword, for the raw directives
}

// rawRest are the directives whose value is the rest of the line as it
// is, quotes included: a shell reads it, not ssh (ssh.md §3.3, §7).
var rawRest = map[string]bool{
	"proxycommand":      true,
	"localcommand":      true,
	"remotecommand":     true,
	"knownhostscommand": true,
}

var errEmpty = errors.New("empty line")

// lex reads one line of config [ssh: ssh_config(5)]: a keyword, then
// whitespace or one "=", then the arguments. An argument may be in double
// quotes to hold spaces. An argument that starts with # starts a comment.
// It returns errEmpty for a blank line or a comment.
func lex(s string) (line, error) {
	if len(s) > maxLine {
		return line{}, errors.New("the line is longer than 4 KiB")
	}
	s = strings.TrimSuffix(s, "\r")
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 0x20 && c != '\t') || c == 0x7f {
			return line{}, errors.New("the line holds a control character")
		}
	}
	s = strings.TrimLeft(s, " \t")
	if s == "" || s[0] == '#' {
		return line{}, errEmpty
	}
	i := 0
	for i < len(s) && (isLetter(s[i]) || i > 0 && '0' <= s[i] && s[i] <= '9') {
		i++
	}
	if i == 0 || (i < len(s) && !isSpace(s[i]) && s[i] != '=') {
		return line{}, errors.New("the line does not start with a keyword")
	}
	l := line{keyword: s[:i], key: strings.ToLower(s[:i])}
	s = strings.TrimLeft(s[i:], " \t")
	if s != "" && s[0] == '=' {
		s = strings.TrimLeft(s[1:], " \t")
	}
	l.rest = strings.TrimRight(s, " \t")
	if rawRest[l.key] {
		return l, nil
	}
	args, err := split(l.rest)
	if err != nil {
		return line{}, err
	}
	l.args = args
	return l, nil
}

// split cuts the arguments of a line at whitespace, with double quotes.
func split(s string) ([]string, error) {
	var args []string
	for {
		s = strings.TrimLeft(s, " \t")
		switch {
		case s == "" || s[0] == '#':
			return args, nil
		case s[0] == '"':
			end := strings.IndexByte(s[1:], '"')
			if end < 0 {
				return nil, errors.New("a quote is not closed")
			}
			args, s = append(args, s[1:1+end]), s[2+end:]
			if s != "" && !isSpace(s[0]) {
				return nil, errors.New("a closing quote is not followed by a space")
			}
		default:
			end := strings.IndexAny(s, " \t")
			if end < 0 {
				end = len(s)
			}
			if strings.IndexByte(s[:end], '"') >= 0 {
				return nil, errors.New("a quote is inside an argument")
			}
			args, s = append(args, s[:end]), s[end:]
		}
	}
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
func isSpace(c byte) bool  { return c == ' ' || c == '\t' }

// The classes of ssh.md §3.5. A directive that is in none of the three
// tables, and Match, is refused when it applies.
var supported = map[string]bool{
	"host": true, "hostname": true, "user": true, "port": true,
	"identityfile": true, "identitiesonly": true, "forwardagent": true,
	"connecttimeout": true, "stricthostkeychecking": true,
	"userknownhostsfile": true, "globalknownhostsfile": true,
	"include": true, "proxycommand": true,
}

// ignored are the directives that change nothing for the bootstrap: it
// runs one command with no tty, no forwarding but the agent, and no user
// in front of it (bootstrap.md §4.1). The value is the reason.
var ignored = map[string]string{
	"forwardx11":              "the bootstrap opens no X11 channel",
	"forwardx11trusted":       "the bootstrap opens no X11 channel",
	"clearallforwardings":     "the bootstrap sets up no port forwarding",
	"localforward":            "the bootstrap sets up no port forwarding",
	"remoteforward":           "the bootstrap sets up no port forwarding",
	"dynamicforward":          "the bootstrap sets up no port forwarding",
	"controlmaster":           "mosey's SSH shares no connection",
	"controlpath":             "mosey's SSH shares no connection",
	"controlpersist":          "mosey's SSH shares no connection",
	"requesttty":              "the bootstrap asks for no tty",
	"escapechar":              "there is no tty to read an escape from",
	"permitlocalcommand":      "mosey's SSH runs no LocalCommand",
	"localcommand":            "mosey's SSH runs no LocalCommand",
	"remotecommand":           "the bootstrap gives its own command",
	"sessiontype":             "the bootstrap gives its own command",
	"stdinnull":               "the bootstrap gives its own stdin",
	"forkafterauthentication": "the bootstrap stays in the foreground",
	"tunnel":                  "the bootstrap opens no tunnel",
	"tunneldevice":            "the bootstrap opens no tunnel",
	"sendenv":                 "the bootstrap sends no environment",
	"setenv":                  "the bootstrap sends no environment",
	"serveraliveinterval":     "the bootstrap is two lines long",
	"serveralivecountmax":     "the bootstrap is two lines long",
	"tcpkeepalive":            "the bootstrap is two lines long",
	"hashknownhosts":          "mosey never writes known_hosts",
	"checkhostip":             "mosey checks the host key by name only",
	"visualhostkey":           "there is no prompt to show a key in",
	"loglevel":                "mosey's SSH writes its own messages",
	"compression":             "the bootstrap sends little data",
	"addkeystoagent":          "mosey's SSH adds no key to the agent",
	"updatehostkeys":          "mosey never writes known_hosts",
	"addressfamily":           "with the value any only: the system resolver picks",
}
