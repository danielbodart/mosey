package sshconfig

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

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
			b.WriteString(" " + l.rest)
		} else {
			for _, a := range l.args {
				b.WriteString(` "` + a + `"`)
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
		got, err := expand(s, tokens{'h': "HOST", 'p': "22", 'r': "user"})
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
