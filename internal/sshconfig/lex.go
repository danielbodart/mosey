package sshconfig

import (
	"errors"
	"strings"
)

// Bounds on the config (ssh.md §3.4, §3.6) [choice]. The config is not
// attacker input, but a mistake in it must not use much memory or time.
const (
	MaxFile     = 256 << 10 // one file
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
// whitespace or one "=", then the arguments, as split cuts them. It
// returns errEmpty for a blank line or a comment.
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
	if k, ok := aliases[l.key]; ok {
		l.key = k
	}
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

// split cuts the arguments of a line at whitespace, as ssh 10.6 does
// [ssh: checked black-box]. Double and single quotes hold whitespace, and
// a quoted part joins the text next to it: a"b c"d is "ab cd". A
// backslash before \, " or ' gives that character, in quotes or not, and
// a backslash before a space outside quotes gives the space. Any other
// backslash stays. An argument that starts with # outside quotes starts
// a comment. A quote that is not closed is an error. To read quotes as
// plain text would match no Host and keep the quotes in a User: a silent
// connection to another host as another user (ssh.md §3.5).
func split(s string) ([]string, error) {
	var args []string
	i := 0
	for {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i == len(s) || s[i] == '#' {
			return args, nil
		}
		var b strings.Builder
		var quote byte
		for ; i < len(s) && (quote != 0 || !isSpace(s[i])); i++ {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				if n := s[i+1]; n == '\\' || n == '"' || n == '\'' || (n == ' ' && quote == 0) {
					b.WriteByte(n)
					i++
					continue
				}
			}
			switch {
			case quote == 0 && (c == '"' || c == '\''):
				quote = c
			case c == quote:
				quote = 0
			default:
				b.WriteByte(c)
			}
		}
		if quote != 0 {
			return nil, errors.New("a quote is not closed")
		}
		args = append(args, b.String())
	}
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
func isSpace(c byte) bool  { return c == ' ' || c == '\t' }

// aliases are the old names that ssh still reads as another directive.
// mosey reads each as its main keyword, so the classes of §3.5 apply to
// it, and IgnoreUnknown * cannot hide it (ssh.md §3.11) [ssh:
// ssh_config(5) names ChallengeResponseAuthentication and
// HostbasedKeyTypes; checked black-box with ssh -G -F, OpenSSH 10.6p2:
// each sets its main keyword in the output, the alias and its main
// keyword are one option where the first of the two wins, and
// IgnoreUnknown * does not hide the alias].
var aliases = map[string]string{
	"pubkeyacceptedkeytypes":          "pubkeyacceptedalgorithms",
	"hostbasedkeytypes":               "hostbasedacceptedalgorithms",
	"dsaauthentication":               "pubkeyauthentication",
	"challengeresponseauthentication": "kbdinteractiveauthentication",
	"skeyauthentication":              "kbdinteractiveauthentication",
	"tisauthentication":               "kbdinteractiveauthentication",
	"keepalive":                       "tcpkeepalive",
	"smartcarddevice":                 "pkcs11provider",
	"identityfile2":                   "identityfile",
}

// The classes of ssh.md §3.5. A directive that is in none of the three
// tables is refused when it applies. Match is read in sshconfig.go.
var supported = map[string]bool{
	"host": true, "hostname": true, "user": true, "port": true,
	"identityfile": true, "identitiesonly": true, "forwardagent": true,
	"connecttimeout": true, "stricthostkeychecking": true,
	"userknownhostsfile": true, "globalknownhostsfile": true,
	"include": true, "proxycommand": true, "proxyjump": true,
	"identityagent": true, "hostkeyalias": true,
	"kexalgorithms": true, "ciphers": true, "macs": true,
	"hostkeyalgorithms": true, "pubkeyacceptedalgorithms": true,
	"ignoreunknown": true,
	// mosey's own keywords (ssh.md §3.11). mosey always reads them,
	// whatever IgnoreUnknown says [D: Dan, 2026-12-16, step 26 (2)].
	"moseyforwardui": true,
	// ssh.md §4.3.2, §4.3.3 [D: Dan, 2026-12-19]: mosey asks for a key
	// file's passphrase, so both now change what it does.
	"addkeystoagent": true, "batchmode": true,
}

// openSSH is every keyword that ssh_config(5) of OpenSSH 10.6 lists, in
// lower case [ssh: ssh_config(5); checked black-box, OpenSSH 10.6p2:
// each is taken under a Host that does not apply, where an unknown
// keyword is "Bad configuration option"]. IgnoreUnknown covers only a
// keyword outside it (ssh.md §3.11): ssh does not ignore a keyword that
// it knows, so neither does mosey, and IgnoreUnknown * cannot hide a
// KnownHostsCommand.
var openSSH = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`AddKeysToAgent AddressFamily BatchMode
		BindAddress BindInterface CanonicalDomains CanonicalizeFallbackLocal
		CanonicalizeHostname CanonicalizeMaxDots CanonicalizePermittedCNAMEs
		CASignatureAlgorithms CertificateFile ChannelTimeout CheckHostIP
		Ciphers ClearAllForwardings Compression ConnectionAttempts
		ConnectTimeout ControlMaster ControlPath ControlPersist DynamicForward
		EnableEscapeCommandline EnableSSHKeysign EscapeChar
		ExitOnForwardFailure FingerprintHash ForkAfterAuthentication
		ForwardAgent ForwardX11 ForwardX11Timeout ForwardX11Trusted
		GatewayPorts GlobalKnownHostsFile GSSAPIAuthentication
		GSSAPIDelegateCredentials HashKnownHosts Host
		HostbasedAcceptedAlgorithms HostbasedAuthentication HostKeyAlgorithms
		HostKeyAlias HostName IdentitiesOnly IdentityAgent IdentityFile
		IgnoreUnknown Include IPQoS KbdInteractiveAuthentication
		KbdInteractiveDevices KexAlgorithms KnownHostsCommand LocalCommand
		LocalForward LogLevel LogVerbose MACs Match
		NoHostAuthenticationForLocalhost NumberOfPasswordPrompts
		ObscureKeystrokeTiming PasswordAuthentication PermitLocalCommand
		PermitRemoteOpen PKCS11Provider Port PreferredAuthentications
		ProxyCommand ProxyJump ProxyUseFdpass PubkeyAcceptedAlgorithms
		PubkeyAcceptedKeyTypes PubkeyAuthentication RefuseConnection
		RekeyLimit RemoteCommand RemoteForward RequestTTY RequiredRSASize
		RevokedHostKeys SecurityKeyProvider SendEnv ServerAliveCountMax
		ServerAliveInterval SessionType SetEnv StdinNull StreamLocalBindMask
		StreamLocalBindUnlink StrictHostKeyChecking SyslogFacility Tag
		TCPKeepAlive Tunnel TunnelDevice UpdateHostKeys User
		UserKnownHostsFile VerifyHostKeyDNS VersionAddendum VisualHostKey
		WarnWeakCrypto XAuthLocation`) {
		openSSH[strings.ToLower(k)] = true
	}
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
	"updatehostkeys":          "mosey never writes known_hosts",
	"addressfamily":           "with the value any only: the system resolver picks",
	"pubkeyauthentication":    "with yes or true only: public key is the one method mosey's SSH has",
	// The "off" values of methods that mosey's SSH does not have
	// [D: Dan, 2026-12-19: "I definitely want to support those"]. They
	// turn off what is already off, so they change nothing. The "on"
	// values stay refused: with them, ssh could ask for a password or
	// use a token, and mosey's SSH cannot. The spellings are what ssh
	// takes as off, in any case [ssh: checked black-box with ssh -G -F,
	// OpenSSH 10.6p2: no and false give no, NONE gives no provider].
	"kbdinteractiveauthentication": "with no or false only: mosey's SSH has no keyboard-interactive authentication",
	"passwordauthentication":       "with no or false only: mosey's SSH has no password authentication",
	"pkcs11provider":               "with none only: mosey's SSH uses no PKCS#11 provider",
	// GSSAPIAuthentication, in all its values [D: Dan, 2026-12-16:
	// "ignore GSSAPIAuthentication like ssh does"]. Stock Ubuntu's
	// /etc/ssh/ssh_config sets "GSSAPIAuthentication yes" under Host *.
	// To refuse it stopped every host there with no -F. The directive
	// only says whether GSSAPI is allowed [ssh: ssh_config(5)]: with yes,
	// ssh tries it and goes on to the other methods, as on a machine with
	// no Kerberos ticket. mosey's SSH has no GSSAPI, so neither value
	// changes what it does.
	"gssapiauthentication": "mosey's SSH has no GSSAPI, so it goes on to public key, as ssh with no Kerberos ticket",
}

// ignoredIf are the ignored directives that are ignored only with one of
// these values. With any other value, they are refused where they apply.
var ignoredIf = map[string][]string{
	"addressfamily":                {"any"},
	"pubkeyauthentication":         {"yes", "true"},
	"kbdinteractiveauthentication": {"no", "false"},
	"passwordauthentication":       {"no", "false"},
	"pkcs11provider":               {"none"},
}
