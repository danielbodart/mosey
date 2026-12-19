package sshconfig

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// quote puts s in double quotes, with \ and " escaped, so split reads it
// back as s.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// FuzzSplit: every line split accepts gives arguments that, each quoted
// and joined, split gives back the same (ssh.md §3.6).
func FuzzSplit(f *testing.F) {
	for _, s := range []string{`a"b c"d 'e\'f' g\ h \\ "#x" #c`, `'a'"'"'b'`, `a\`, `""`, `"a\\"b"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		args, err := split(s)
		if err != nil {
			return
		}
		var q []string
		for _, a := range args {
			q = append(q, quote(a))
		}
		again, err := split(strings.Join(q, " "))
		if err != nil || !slices.Equal(args, again) {
			t.Fatalf("split(%q) = %q; quoted %q gives %q, %v", s, args, strings.Join(q, " "), again, err)
		}
	})
}

// normalForm prints every directive of a config as keyword "arg" "arg",
// or as keyword and the raw rest for the raw directives: no comments,
// no blank lines, no = and every argument in quotes.
func normalForm(t *testing.T, config string) (string, bool) {
	var b strings.Builder
	for _, text := range strings.Split(config, "\n") {
		l, err := lex(text)
		if err == errEmpty {
			continue
		}
		if err != nil {
			t.Fatalf("an accepted config has a line lex refuses: %q: %v", text, err)
		}
		n := len(b.String())
		b.WriteString(l.keyword)
		// ProxyJump is read from its rest too, as ssh reads it
		// (jumpValue), so its quotes stay as written.
		if rawRest[l.key] || l.key == "proxyjump" {
			// " = " so that a rest that starts with = is not read as
			// the separator.
			b.WriteString(" = " + l.rest)
		} else {
			for _, a := range l.args {
				b.WriteString(" " + quote(a))
			}
		}
		if b.Len()-n > maxLine {
			return "", false // the quotes made the line too long
		}
		b.WriteByte('\n')
	}
	return b.String(), true
}

// FuzzParse: Resolve never panics and gives the same answer twice; a
// refused config gives no values; and an accepted config, printed back in
// normal form and read again, gives the same Resolved (ssh.md §9).
func FuzzParse(f *testing.F) {
	f.Add("Host dan-blade dan-desktop\n  HostName %h.lan\n  IdentityFile ~/.ssh/k.pub\n  UserKnownHostsFile none\n  ProxyCommand wake %h %p\nHost *\n  ForwardAgent no\n", "dan-desktop")
	f.Add("User = \"a b\" # c\nHost a* !ab\nPort 7\nInclude /x\nStrictHostKeyChecking off\n", "a1")
	f.Add("Host unix/*\n ProxyUseFdpass yes\nHost *\nConnectTimeout 5\nIdentityFile /k/%r@%h:%p\n", "ssh://u@h:22")
	f.Add("Match all\n", "h")
	f.Add("Host a\n HostName %h.lan\nMatch host a.lan user local,!x\n Port 5\nMatch final originalhost A\n User f\nMatch canonical\n IdentityAgent ~/s/%C\n", "a")
	f.Add("Match localuser root host github.com\n IdentityAgent /run/a/sock\n IdentityFile /k.pub\n IdentitiesOnly yes\n", "github.com")
	f.Add("Match exec true host=h\n User x\nMatch !exec \"x\" !host h\n ProxyJump j\n", "h")
	f.Add("Host modem\n HostkeyAlgorithms +ssh-rsa\n PubkeyAuthentication no\n IdentityAgent none\nHostKeyAlias A\nBatchMode yes\n", "modem")
	f.Add("Host 'q' \"r\"\n User a\\ b\nHost nomatch\n Include /x\n ConnectTimeout 1h30m\nPort +22\n", "q")
	f.Add("ProxyCommand nc %h %p %r\n", "$(id)@h|x")
	f.Add("Include /x\nHost *\n    SendEnv LANG LC_*\n    HashKnownHosts yes\n    GSSAPIAuthentication yes\n", "h")
	f.Add("Host h\n KexAlgorithms -sntrup*,,\nCiphers ^chacha20-poly1305@openssh.com,,aes256-gcm@openssh.com\nMACs +hmac-sha2-512-etm@openssh.com\n", "h")
	f.Add("Host h\n HostKeyAlgorithms ^ssh-mldsa44-*,ssh-ed25519\nPubkeyAcceptedKeyTypes -sk-*\nPubkeyAcceptedAlgorithms ssh-ed25519\n", "h")
	f.Add("IgnoreUnknown Mosey*,Foo\nHost h\n MoseyForwardUI Refuse\n MoseyLater 1\nHost *\n MoseyForwardUI allow\n Foo bar\n", "h")
	f.Add("IgnoreUnknown !x,*\nMoseyForwardUI refuse\nIgnoreUnknown y\nx 1\n", "h")
	f.Add("Host *\n PasswordAuthentication no\n KbdInteractiveAuthentication FALSE\n PKCS11Provider none\nHost other\n PasswordAuthentication yes\n SmartcardDevice /p.so\n", "h")
	f.Fuzz(func(t *testing.T, config, dest string) {
		run := func(c string) (Resolved, error) {
			env := memEnv(map[string]string{"/cfg": c, "/x": "Port 1\nHost b\nUser x\n"})
			return Resolve(Request{Destination: dest, Args: []string{"-F", "/cfg"}}, env)
		}
		r, err := run(config)
		r2, err2 := run(config)
		if (err == nil) != (err2 == nil) || !reflect.DeepEqual(r, r2) {
			t.Fatalf("two runs differ: %+v %v / %+v %v", r, err, r2, err2)
		}
		if err != nil {
			if !reflect.DeepEqual(r, Resolved{}) {
				t.Fatalf("a refused config gave values: %+v", r)
			}
			return
		}
		// The host from the destination reaches ProxyCommand's %h, and so
		// a shell (ssh.md §7): it holds nothing a shell reads.
		if !validName(r.Host, badHost) {
			t.Fatalf("the destination %q gave the host %q", dest, r.Host)
		}
		normal, ok := normalForm(t, config)
		if !ok {
			return
		}
		rn, err := run(normal)
		if err != nil {
			t.Fatalf("the normal form %q is refused: %v", normal, err)
		}
		if !reflect.DeepEqual(r, rn) {
			t.Fatalf("the normal form %q gives %+v, the config gives %+v", normal, rn, r)
		}
	})
}

// FuzzIgnoreUnknown: under IgnoreUnknown *, a line of a keyword that
// neither OpenSSH nor mosey knows changes nothing, wherever it is after
// that line; and with no IgnoreUnknown, the same line at the top is
// refused (ssh.md §3.11). mosey's own keywords are known, so a line of
// one is not such a line. An old name that ssh still reads (aliases) is
// not unknown either: the line acts as the line of its main keyword, with
// or without IgnoreUnknown *.
func FuzzIgnoreUnknown(f *testing.F) {
	f.Add("Host h\n Port 2\n", "MoseyLater", "x y", "h")
	f.Add("Match final\n User u\nHost *\n MoseyForwardUI allow\n", "Bogus", "1", "u@h")
	f.Add("IgnoreUnknown Foo\nPort 3\n", "Foo2", "", "h")
	f.Add("Host h\n Port 2\n", "DSAAuthentication", "no", "h")
	f.Add("User u\n", "ChallengeResponseAuthentication", "yes", "h")
	f.Add("Port 4\n", "SkeyAuthentication", "no", "h")
	f.Add("Port 4\n", "TISAuthentication", "no", "h")
	f.Add("Host *\n Port 4\n", "KeepAlive", "no", "h")
	f.Add("Port 4\n", "IdentityFile2", "/k", "h")
	f.Add("Port 4\n", "SmartcardDevice", "/p", "h")
	f.Add("Port 4\n", "SmartcardDevice", "none", "h")
	f.Add("Port 4\n", "ChallengeResponseAuthentication", "false", "h")
	f.Add("Port 4\n", "HostbasedKeyTypes", "ssh-ed25519", "h")
	f.Fuzz(func(t *testing.T, config, keyword, value, dest string) {
		if len(config) > 16<<10 {
			return
		}
		l, err := lex(keyword + " " + value)
		if err == nil && l.keyword == keyword && l.key != strings.ToLower(keyword) {
			main := l.key + " " + value
			if len(main) > maxLine {
				// The main keyword is longer than the alias (tcpkeepalive
				// for KeepAlive), so its line can pass the line limit
				// where the alias's does not: the two are not the same
				// line then.
				return
			}
			for _, top := range []string{"", "IgnoreUnknown *\n"} {
				env := func(line string) Env {
					return memEnv(map[string]string{"/cfg": top + line + "\n" + config})
				}
				r, err := Resolve(Request{Destination: dest, Args: []string{"-F", "/cfg"}}, env(keyword+" "+value))
				rm, errm := Resolve(Request{Destination: dest, Args: []string{"-F", "/cfg"}}, env(main))
				if !reflect.DeepEqual(r, rm) || (err == nil) != (errm == nil) {
					t.Fatalf("the alias line %q acts unlike %q under %q in %q: %+v %v, then %+v %v", keyword+" "+value, main, top, config, r, err, rm, errm)
				}
			}
			return
		}
		if err != nil || l.keyword != keyword || supported[l.key] || openSSH[l.key] ||
			l.key == "host" || l.key == "match" || l.key == "include" {
			return
		}
		if _, ok := ignored[l.key]; ok {
			return
		}
		run := func(c string) (Resolved, error) {
			env := memEnv(map[string]string{"/cfg": c, "/x": "Port 1\nHost b\nUser x\n"})
			return Resolve(Request{Destination: dest, Args: []string{"-F", "/cfg"}}, env)
		}
		line := keyword + " " + value
		base := "IgnoreUnknown *\n" + strings.TrimSuffix(config, "\n")
		r, err := run(base)
		rw, errw := run(base + "\n" + line + "\n")
		if !reflect.DeepEqual(r, rw) || (err == nil) != (errw == nil) || (err != nil && err.Error() != errw.Error()) {
			t.Fatalf("the covered line %q changed %q: %+v %v, then %+v %v", line, base, r, err, rw, errw)
		}
		if _, err := DestinationHost(dest); err != nil {
			return
		}
		if _, err := run(line + "\n" + config); err == nil {
			t.Fatalf("the unknown line %q at the top of %q is taken with no IgnoreUnknown", line, config)
		}
	})
}

// cannotApply are block headers that match no connection: a Host line of
// only negated patterns never matches, the local user of memEnv is
// "local", and "*" matches every host. None holds canonical, which
// applies in the second pass that a final elsewhere asks for, or final,
// which asks for that pass and so may change the result (ssh.md §3.7).
var cannotApply = []string{
	"Host !*",
	"Match !all",
	"Match localuser !local",
	"Match exec \"x\" !host *",
	"Match !originalhost * exec x",
	"Match localnetwork 10.0.0.0/8 localuser nobody",
	"Match localuser nobody",
}

// FuzzBlockThatCannotApply: a block that cannot apply to the connection
// never changes the result or the error (ssh.md §3.7, rule 1). The one
// exception is a line that ssh refuses in every block, such as a bad
// value: then the error names a line of the block, and the block alone
// is refused too. The block holds directives only: a Host, Match or
// Include line would start another block or read another file.
func FuzzBlockThatCannotApply(f *testing.F) {
	f.Add("Host h\n Port 2\n", byte(0), " ProxyJump j\n HostkeyAlgorithms +ssh-rsa\n Port 7\n", "h")
	f.Add("Match host h\n User u\n", byte(1), "IdentityAgent none\nUser x\nIdentityFile /k\n", "u@h")
	f.Add("Match final\n Port 5\n", byte(3), "Port abc\n", "h")
	f.Add("IdentityFile /k\n", byte(6), "IdentityFile /k\nIdentityFile /j\n", "h")
	f.Fuzz(func(t *testing.T, config string, header byte, body, dest string) {
		if len(config)+len(body) > 16<<10 {
			return
		}
		var lines []string
		for _, text := range strings.Split(body, "\n") {
			if l, err := lex(text); err == nil && (l.key == "host" || l.key == "match" || l.key == "include") {
				continue
			}
			lines = append(lines, text)
		}
		block := cannotApply[int(header)%len(cannotApply)] + "\n" + strings.Join(lines, "\n") + "\n"
		run := func(c string) (Resolved, error) {
			env := memEnv(map[string]string{"/cfg": c, "/x": "Port 1\nHost b\nUser x\n"})
			return Resolve(Request{Destination: dest, Args: []string{"-F", "/cfg"}}, env)
		}
		config = strings.TrimSuffix(config, "\n")
		r, err := run(config)
		rw, errw := run(config + "\n" + block)
		if reflect.DeepEqual(r, rw) && (err == nil) == (errw == nil) && (err == nil || err.Error() == errw.Error()) {
			return
		}
		// A line ssh refuses in every block: the error names a line of
		// the block, and the block alone is refused too.
		header1 := strings.Count(config, "\n") + 2
		n := 0
		if errw == nil || !strings.HasPrefix(errw.Error(), "/cfg:") {
			t.Fatalf("the block %q changed the result: %+v %v, then %+v %v", block, r, err, rw, errw)
		}
		if _, scan := fmt.Sscanf(errw.Error(), "/cfg:%d:", &n); scan != nil || n < header1 {
			t.Fatalf("the block %q changed the error: %v, then %v", block, err, errw)
		}
		if _, alone := run(block); alone == nil {
			t.Fatalf("the block %q is refused after %q (%v), but not alone", block, config, errw)
		}
	})
}

// FuzzProxyJump: a ProxyJump value is refused, or its hops print back to
// their normal form, which reads back as the same hops and prints the
// same (jump.md §18, ssh.md §3.10). Each hop is also a destination of its
// own with the same user, host and port, and -J with the value gives the
// same text in Resolved, or an error.
func FuzzProxyJump(f *testing.F) {
	for _, s := range []string{
		"j", "none", "NONE", "u1@a:2201,[::1]:2202", "ssh://u@j:022/", "a:http", "a@b@c", "ssh://u:pw@j", "[a]:2",
		"j%h", "u%r@j-%n:1", "a,,b", "[[a]", "[]", "fe80::1", "ssh://[::1]", "a;b", "none,a", "a:", "j:%p",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		hops, err := ParseProxyJump(v)
		r, rerr := Resolve(Request{Destination: "dest", Args: []string{"-J", v}}, memEnv(map[string]string{}))
		if err != nil {
			if rerr == nil {
				t.Fatalf("%q is refused (%v), but -J takes it: %+v", v, err, r)
			}
			return
		}
		if rerr == nil && r.ProxyJumpText != FormatHops(hops) {
			t.Fatalf("-J %q gave the text %q, the hops print %q", v, r.ProxyJumpText, FormatHops(hops))
		}
		if hops == nil {
			if !strings.EqualFold(v, "none") {
				t.Fatalf("%q gave no hops", v)
			}
			return
		}
		// What mosey takes, ssh's own check in a file takes too.
		if lenient, err := parseHops(v, false); err != nil || !reflect.DeepEqual(lenient, hops) {
			t.Fatalf("%q: strict %+v, ssh's check %+v %v", v, hops, lenient, err)
		}
		s := FormatHops(hops)
		again, err := ParseProxyJump(s)
		if err != nil || !reflect.DeepEqual(again, hops) || FormatHops(again) != s {
			t.Fatalf("%q gave %+v; its normal form %q gives %+v %v", v, hops, s, again, err)
		}
		for _, h := range hops {
			d := Request{}.ForHop(h).Destination
			user, host, port, err := splitDestination(d)
			want := ""
			if h.Port != 0 {
				want = strconv.Itoa(h.Port)
			}
			if err != nil || user != h.User || host != h.Host || port != want {
				t.Fatalf("the hop %+v is the destination %q: %q %q %q %v", h, d, user, host, port, err)
			}
		}
	})
}

// referenceMatch is ssh_config(5)'s pattern as a regular expression.
func referenceMatch(p, s string) bool {
	var re strings.Builder
	re.WriteString(`(?s)^`)
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '*':
			re.WriteString(`.*`)
		case '?':
			re.WriteString(`.`)
		default:
			re.WriteString(regexp.QuoteMeta(p[i : i+1]))
		}
	}
	re.WriteString(`$`)
	return regexp.MustCompile(re.String()).MatchString(s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// FuzzMatch: the matcher agrees with a reference built on regexp. The
// inputs are ASCII, because the regexp's . is a rune and ours is a byte.
func FuzzMatch(f *testing.F) {
	f.Add("*.lan", "dan-desktop.lan")
	f.Add("a*b?c", "axxbyc")
	f.Add("**a**", "bab")
	f.Fuzz(func(t *testing.T, p, s string) {
		if !isASCII(p) || !isASCII(s) || len(p) > 256 || len(s) > 256 {
			return
		}
		if got, want := matchPattern(p, s), referenceMatch(p, s); got != want {
			t.Fatalf("matchPattern(%q, %q) = %v, the reference says %v", p, s, got, want)
		}
	})
}

var validTokens = regexp.MustCompile(`^(?s:[^%]|%[hpr%])*$`)

// FuzzExpand: expand fails exactly when the value has an unknown token or
// a % at the end, and otherwise agrees with a strings.Replacer that does
// the same replacements from left to right.
func FuzzExpand(f *testing.F) {
	f.Add("/k/%r@%h:%p 100%%")
	f.Add("%%h%")
	f.Add("%x")
	ref := strings.NewReplacer("%%", "%", "%h", "HOST", "%p", "22", "%r", "user")
	f.Fuzz(func(t *testing.T, s string) {
		got, err := expand(s, tokens{'h': "HOST", 'p': "22", 'r': "user"}, nil)
		if valid := validTokens.MatchString(s); (err == nil) != valid {
			if err == nil || !strings.Contains(err.Error(), "4 KiB") {
				t.Fatalf("expand(%q): %v, but valid is %v", s, err, valid)
			}
			return
		}
		if err == nil && got != ref.Replace(s) {
			t.Fatalf("expand(%q) = %q, the reference gives %q", s, got, ref.Replace(s))
		}
	})
}

// pieces cuts a value into what expand reads, leftmost first: a closed
// ${...}, an open ${..., a % and the byte after it, text, or a lone $.
var pieces = regexp.MustCompile(`(?s)\$\{[^}]*\}|\$\{.*|%.?|[^%$]+|\$`)

// referenceVars expands s as ssh_config(5) says, by a second method: a
// variable set to "<name>" for names that start with a letter, and unset
// for the rest. A value is never read again, so its % and ${ stay.
func referenceVars(s string) (string, bool) {
	t := map[string]string{"%%": "%", "%h": "HOST", "%p": "22", "%r": "user"}
	var b strings.Builder
	for _, p := range pieces.FindAllString(s, -1) {
		switch {
		case strings.HasPrefix(p, "${") && strings.HasSuffix(p, "}") && len(p) > 3:
			name := p[2 : len(p)-1]
			if !isLetter(name[0]) {
				return "", false
			}
			b.WriteString("<" + name + ">")
		case strings.HasPrefix(p, "${"):
			return "", false // not closed, or empty
		case p[0] == '%':
			v, ok := t[p]
			if !ok {
				return "", false
			}
			b.WriteString(v)
		default:
			b.WriteString(p)
		}
	}
	return b.String(), true
}

// FuzzExpandVars: with variables, expand agrees with referenceVars: the
// same errors and the same result.
func FuzzExpandVars(f *testing.F) {
	f.Add("${HOME}/k/%r %%${A}")
	f.Add("$${A}${B")
	f.Add("${}${1}%${A}")
	env := func(k string) (string, bool) {
		if !isLetter(k[0]) {
			return "", false
		}
		return "<" + k + ">", true
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, err := expand(s, tokens{'h': "HOST", 'p': "22", 'r': "user"}, env)
		want, ok := referenceVars(s)
		if err != nil && strings.Contains(err.Error(), "4 KiB") {
			return
		}
		if (err == nil) != ok || got != want {
			t.Fatalf("expand(%q) = %q, %v; the reference gives %q, %v", s, got, err, want, ok)
		}
	})
}

// FuzzParseAddKeys: an AddKeysToAgent value that parses prints, as ssh
// -G prints it, a value that parses to the same (ssh.md §4.3.3).
func FuzzParseAddKeys(f *testing.F) {
	for _, s := range []string{"yes", "no", "ask", "confirm", "confirm 1h", "1h30m", "00", "confirm 0", "TRUE", "2147483647", "yes 1h", "none", "confirm none", "1s1s"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a, err := parseAddKeys(strings.Fields(s))
		if err != nil {
			return
		}
		if a.Mode > AddKeysConfirm || a.Lifetime < 0 || a.Lifetime > maxTimeout*time.Second {
			t.Fatalf("%q: %+v out of range", s, a)
		}
		if (a.Mode == AddKeysNo || a.Mode == AddKeysAsk) && a.Lifetime != 0 {
			t.Fatalf("%q: %+v has a lifetime", s, a)
		}
		b, err := parseAddKeys(strings.Fields(a.String()))
		if err != nil || b != a {
			t.Fatalf("%q: %+v prints %q, which reads as %+v, %v", s, a, a.String(), b, err)
		}
	})
}
