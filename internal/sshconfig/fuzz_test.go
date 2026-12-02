package sshconfig

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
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
		if rawRest[l.key] {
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
	f.Add("Host 'q' \"r\"\n User a\\ b\nHost nomatch\n Include /x\n ConnectTimeout 1h30m\nPort +22\n", "q")
	f.Add("ProxyCommand nc %h %p %r\n", "$(id)@h|x")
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
