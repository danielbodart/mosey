package bootstrap

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

// fuzzLine checks what every line's fuzz target owes beyond its own
// fields (versioning.md §7, bootstrap.md §12) for a line parse accepted:
// that marshalling the value gives the line less its unknown fields; that
// an unknown field added first, among, or last changes nothing; and that
// the same field marked critical is refused as a *CriticalError naming it.
func fuzzLine[T any](t *testing.T, line []byte, max int, tag string, anyNumber bool, spec lineSpec,
	parse func([]byte) (T, error), marshal func(T) []byte, v T) {
	t.Helper()
	p, err := parseLine(line, max, tag, anyNumber, spec)
	if err != nil {
		t.Fatalf("accepted %q, which the grammar refuses: %v", line, err)
	}
	if !bytes.Equal(marshal(v), p.stripped) {
		t.Fatalf("accepted %q, which re-marshals to %q", line, marshal(v))
	}
	for _, f := range []string{"a=1", "m-later=x", "zzzzzzzzzzzzzzzz=!="} {
		k := f[:strings.IndexByte(f, '=')]
		if _, known := spec[k]; known || strings.Contains(string(line), " "+k+"=") || strings.Contains(string(line), " !"+k+"=") {
			continue
		}
		with := addField(string(line), f)
		if len(with) > max || strings.Count(with, " ")-1 > MaxFields {
			continue
		}
		got, err := parse([]byte(with))
		if err != nil || !bytes.Equal(marshal(got), marshal(v)) {
			t.Fatalf("an unknown %s changed %q: %v", f, line, err)
		}
		_, err = parse([]byte(addField(string(line), "!"+f)))
		var ce *CriticalError
		if !errors.As(err, &ce) || ce.Key != k {
			t.Fatalf("an unknown !%s in %q was not refused: %v", f, line, err)
		}
	}
}

// knownFields is line as parseLine leaves it, without its unknown fields.
func knownFields(t *testing.T, line []byte, max int, tag string, spec lineSpec) []byte {
	t.Helper()
	p, err := parseLine(line, max, tag, false, spec)
	if err != nil {
		t.Fatalf("accepted %q, which the grammar refuses: %v", line, err)
	}
	return p.stripped
}

// withoutUnknownEnv is §6.2's rule written out by hand, as the fuzzer's
// reference: line with each env entry whose name is not in EnvNames left
// out, and the env field left out if no entry remains.
func withoutUnknownEnv(line []byte) []byte {
	words := strings.Split(strings.TrimSuffix(string(line), "\n"), " ")
	out := words[:0]
	for _, w := range words {
		if v, ok := strings.CutPrefix(w, "env="); ok {
			var kept []string
			for _, e := range strings.Split(v, ",") {
				n, _, _ := strings.Cut(e, "=")
				if slices.Contains(EnvNames, n) {
					kept = append(kept, e)
				}
			}
			if len(kept) == 0 {
				continue
			}
			w = "env=" + strings.Join(kept, ",")
		}
		out = append(out, w)
	}
	return []byte(strings.Join(out, " ") + "\n")
}

func FuzzParseClientLine(f *testing.F) {
	f.Add(MarshalClientLine(sampleClientLine()))
	// An env with names this build does not know, which it skips.
	f.Add([]byte(strings.Replace(string(MarshalClientLine(sampleClientLine())), " env=", " env=AAA=1,HOME=x,", 1)))
	r := sampleClientLine()
	r.Attach, r.SessionID, r.Agent, r.Env = AttachResume, [16]byte{1}, true, nil
	f.Add(MarshalClientLine(r))
	r.Holder, r.HasHolder = [8]byte{2}, true
	f.Add(MarshalClientLine(r))
	r.Attach, r.Name, r.HasHolder = AttachName, "quiet-heron", false
	f.Add(MarshalClientLine(r))
	r.Attach = AttachAuto
	f.Add(MarshalClientLine(r))
	r.Dir, r.Type = "src/my project", "claude -w x\tü"
	f.Add(MarshalClientLine(r))
	r.Attach, r.Dir, r.Type = AttachNew, "/tmp", ""
	f.Add(MarshalClientLine(r))
	r.Command = "sh -c 'echo ran-$((6*7)); exit 3'\tü"
	f.Add(MarshalClientLine(r))
	r.Attach, r.Name, r.Dir = AttachName, "work", ""
	f.Add(MarshalClientLine(r))
	f.Add(MarshalClientLine(ClientLine{Attach: AttachSessions, Cols: 80, Rows: 24, Host: "blade", Public: r.Public}))
	f.Add([]byte(addField(string(MarshalClientLine(r)), "later=1")))
	f.Add([]byte(addField(string(MarshalClientLine(r)), "!later=1")))
	r.Host = "blade.lan"
	f.Add(MarshalClientLine(r))
	f.Add([]byte(addField(string(MarshalClientLine(sampleClientLine())), "host=bad_name")))
	r.Colors = sampleColors()
	f.Add(MarshalClientLine(r))
	for _, v := range badColors[:4] {
		f.Add([]byte(addField(string(MarshalClientLine(sampleClientLine())), "colors="+v)))
	}
	r.Colors.Cursor = screen.RGB(0xff, 0x80, 0)
	f.Add(MarshalClientLine(r))
	for _, v := range badCursors[:3] {
		f.Add([]byte(addField(string(MarshalClientLine(sampleClientLine())), "cursor="+v)))
	}
	// A jump line, and one with each field a jump session cannot use
	// (server.md §2.12), which the parser refuses.
	j := sampleClientLine()
	j.Attach = AttachJump
	f.Add(MarshalClientLine(j))
	j.Agent = true
	f.Add(MarshalClientLine(j))
	j.Agent, j.Command = false, "ls"
	f.Add(MarshalClientLine(j))
	j.Command, j.Dir = "", "src"
	f.Add(MarshalClientLine(j))
	j.Dir, j.Type = "", "ls"
	f.Add(MarshalClientLine(j))
	f.Add([]byte("MOSEY-CLIENT 1 !attach=new cols=80 rows=24 !public=AAAA\n"))
	f.Add([]byte("MOSEY-CLIENT 2\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		c, err := ParseClientLine(line)
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		// An env entry with a name the parser does not know is skipped as
		// an unknown field is, and a host that is not a valid claim is
		// dropped: the line is then canonical without them.
		known := withoutBadColors(withoutBadHost(withoutUnknownEnv(line), "host", false))
		if !bytes.Equal(MarshalClientLine(c), withoutBadColors(withoutBadHost(withoutUnknownEnv(knownFields(t, line, MaxClientLine, clientMagic, clientSpec)), "host", false))) {
			t.Fatalf("accepted %q, which re-marshals to %q", line, MarshalClientLine(c))
		}
		fuzzLine(t, known, MaxClientLine, clientMagic, false, clientSpec, ParseClientLine, MarshalClientLine, c)
		if c.Host != "" && (len(c.Host) > 63 || !referenceClaim.MatchString(c.Host)) {
			t.Fatalf("accepted host %q", c.Host)
		}
		if c.Colors.Known() && !referenceColors.Match(appendColors(nil, c.Colors)) || !c.Colors.Valid() {
			t.Fatalf("accepted colours %+v", c.Colors)
		}
		for _, col := range append([]screen.Color{c.Colors.Foreground, c.Colors.Background, c.Colors.Cursor}, c.Colors.Palette[:]...) {
			if _, _, _, rgb := col.IsRGB(); col != screen.DefaultColor && !rgb {
				t.Fatalf("accepted colour %#x, neither RGB nor not known", col)
			}
		}
		if c.Cols == 0 || c.Rows == 0 || len(c.Public) != PublicKeySize {
			t.Fatalf("accepted %+v", c)
		}
		if c.Name != "" && !ValidSessionName(c.Name) || c.Attach == AttachResume && c.SessionID == ([16]byte{}) {
			t.Fatalf("accepted attach %+v", c)
		}
		for n, v := range c.Env {
			if _, ok := slices.BinarySearch(EnvNames, n); !ok || !ValidEnvValue(v) {
				t.Fatalf("accepted env %s=%q", n, v)
			}
		}
		if c.Attach == AttachJump && (c.Agent || c.Command != "" || c.Dir != "" || c.Type != "" || c.Name != "" || c.HasHolder) {
			t.Fatalf("accepted a jump line for a shell: %+v", c)
		}
		if c.Dir != "" && !referenceText(c.Dir, false) || c.Type != "" && !referenceText(c.Type, true) ||
			c.Command != "" && (!referenceText(c.Command, true) || c.Type != "") {
			t.Fatalf("accepted dir %q, type %q, command %q", c.Dir, c.Type, c.Command)
		}
	})
}

// referenceText is §6.2's dirtext and typetext written out by hand, rune
// by rune, as the fuzzer's reference for ValidDir and ValidType: 1 to
// 1024 bytes, valid UTF-8, and none of Unicode's Cc controls (U+0000 to
// U+001F and U+007F to U+009F), but a tab where tab is allowed.
func referenceText(s string, tab bool) bool {
	if len(s) < 1 || len(s) > 1024 {
		return false
	}
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n <= 1 {
			return false
		}
		if (r < 0x20 || r >= 0x7f && r <= 0x9f) && !(tab && r == '\t') {
			return false
		}
		i += n
	}
	return true
}

// Agreement with the reference, on any text: what the line's grammar
// takes is exactly what §6.2 says.
func FuzzValidDirAndType(f *testing.F) {
	for _, s := range []string{"src", "a b", "\t", "x\ty", "\x00", "\xc2\x85", "\xff", "é", strings.Repeat("x", 1025)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if ValidDir(s) != referenceText(s, false) || ValidType(s) != referenceText(s, true) || ValidCommand(s) != referenceText(s, true) {
			t.Fatalf("%q: ValidDir %v, ValidType %v, ValidCommand %v", s, ValidDir(s), ValidType(s), ValidCommand(s))
		}
	})
}

func FuzzParseCredentialLine(f *testing.F) {
	f.Add(MarshalCredentialLine(sampleCredentialLine()))
	l := sampleCredentialLine()
	l.Addr = netip.MustParseAddr("2001:db8::1")
	f.Add(MarshalCredentialLine(l))
	l.Addr = netip.Addr{}
	f.Add(MarshalCredentialLine(l))
	l.Existing = true
	f.Add(MarshalCredentialLine(l))
	f.Add([]byte(addField(string(MarshalCredentialLine(l)), "later=1")))
	f.Add([]byte(addField(string(MarshalCredentialLine(l)), "!later=1")))
	f.Fuzz(func(t *testing.T, line []byte) {
		c, err := ParseCredentialLine(line)
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		fuzzLine(t, line, MaxCredentialLine, credentialMagic, false, credentialSpec, ParseCredentialLine, MarshalCredentialLine, c)
		if a := c.Addr; a.IsValid() && (addressRule(a) != "" || a.Zone() != "" || a.Is4In6()) {
			t.Fatalf("accepted address %s", a)
		}
		if c.Port == 0 || len(c.Public) != PublicKeySize || !ValidSessionName(c.Name) {
			t.Fatalf("accepted %+v", c)
		}
	})
}

func FuzzParseErrorLine(f *testing.F) {
	f.Add([]byte("MOSEY-ERROR 1 !code=version detail=0.1.2\n"))
	f.Add([]byte("MOSEY-ERROR 0 !code=line\n"))
	f.Add([]byte("MOSEY-ERROR 99999 !code=abcdefghijklmnop\n"))
	f.Add([]byte("MOSEY-ERROR 2 !code=attach detail=2-1 later=x\n"))
	f.Add([]byte("MOSEY-ERROR 2 !code=attach !later=x\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		e, err := ParseErrorLine(line)
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		if len(line) > MaxErrorLine || len(e.Code) < 1 || len(e.Code) > 16 {
			t.Fatalf("accepted %q", line)
		}
		fuzzLine(t, line, MaxErrorLine, errorMagic, true, errorSpec, ParseErrorLine, MarshalErrorLine, e)
	})
}

// countingReader counts what ReadCredential takes from it.
type countingReader struct {
	r *bytes.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func FuzzReadCredential(f *testing.F) {
	line := MarshalCredentialLine(sampleCredentialLine())
	f.Add(line)
	f.Add(append([]byte("motd\r\nMOSE\nMOSEY\n"), line...))
	f.Add([]byte("MOSEY-ERROR 2 !code=version\n"))
	f.Add(append(bytes.Repeat([]byte("x"), 70000), line...))
	f.Add([]byte("rc noise\nMOSEY-PROBE 1 machine=x86_64 system=Linux\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &countingReader{r: bytes.NewReader(data)}
		c, err := ReadCredential(r)
		if r.n > MaxPreamble+MaxCredentialLine {
			t.Fatalf("read %d bytes", r.n)
		}
		// Whatever was returned comes from the last line read, which ends
		// what was read. The check parses that line again rather than
		// comparing bytes with the marshalled value, because a line may
		// carry an optional field this build does not know, which the
		// value drops (§6.4: a refusal from a later server still reads).
		read := data[:r.n]
		if err != nil {
			var re *RemoteError
			var nl *NoLineError
			var ns *NoServerError
			switch {
			case errors.As(err, &ns):
				lastLineParsesTo(t, read, ParseProbeLine, ns.Probe)
			case errors.As(err, &re):
				lastLineParsesTo(t, read, ParseErrorLine, re.ErrorLine)
			case errors.Is(err, ErrBadLine), errors.As(err, &nl):
			default:
				t.Fatalf("unexpected error %v", err)
			}
			return
		}
		lastLineParsesTo(t, read, ParseCredentialLine, c)
	})
}

// lastLineParsesTo fails t unless read ends a line and that last line
// parses to want.
func lastLineParsesTo[T any](t *testing.T, read []byte, parse func([]byte) (T, error), want T) {
	t.Helper()
	if len(read) == 0 || read[len(read)-1] != '\n' {
		t.Fatalf("returned a line, but what was read does not end a line: %q", read)
	}
	line := read[bytes.LastIndexByte(read[:len(read)-1], '\n')+1:]
	got, err := parse(line)
	if err != nil {
		t.Fatalf("the last line read does not parse: %v: %q", err, line)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("returned %+v, but the last line read is %+v", want, got)
	}
}

func FuzzParseProbeLine(f *testing.F) {
	f.Add([]byte("MOSEY-PROBE 1 machine=x86_64 system=Linux\n"))
	f.Add([]byte("MOSEY-PROBE 1 machine=unknown system=unknown\n"))
	f.Add([]byte("MOSEY-PROBE 2 machine=aarch64 system=Linux\n"))
	f.Add([]byte("MOSEY-PROBE 1 machine=aarch64 os=none system=Linux\n"))
	f.Add([]byte("MOSEY-PROBE 1 machine=aarch64 !os=none system=Linux\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		p, err := ParseProbeLine(line)
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		if len(line) > MaxProbeLine {
			t.Fatalf("accepted %q", line)
		}
		fuzzLine(t, line, MaxProbeLine, probeMagic, false, probeSpec, ParseProbeLine, MarshalProbeLine, p)
		if len(p.System) < 1 || len(p.System) > 64 || len(p.Machine) < 1 || len(p.Machine) > 64 {
			t.Fatalf("accepted fields %q %q", p.System, p.Machine)
		}
	})
}

// ParseSums is fed a release's SHA256SUMS from the network (§4.7.4): it
// never panics, and a hash it returns is that of a line of the input that
// names exactly name, in a file every line of which is in the grammar.
func FuzzParseSums(f *testing.F) {
	sums := []byte(strings.Repeat("0", 64) + "  mosey-0.1.2-darwin-arm64\n" + strings.Repeat("a", 64) + "  mosey-0.1.2-linux-amd64\n")
	f.Add(sums, "mosey-0.1.2-linux-amd64")
	f.Add(sums, "SHA256SUMS")
	f.Add([]byte(strings.Repeat("A", 64)+"  x\n"), "x")
	f.Fuzz(func(t *testing.T, sums []byte, name string) {
		h, err := ParseSums(sums, name)
		if err != nil {
			return
		}
		want := []byte(hex.EncodeToString(h[:]) + "  " + name + "\n")
		if !bytes.HasPrefix(sums, want) && !bytes.Contains(sums, append([]byte("\n"), want...)) {
			t.Fatalf("returned %x for %q, which no line says", h, name)
		}
		for _, line := range bytes.SplitAfter(sums, []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			if len(line) < 68 || line[64] != ' ' || line[65] != ' ' || line[len(line)-1] != '\n' || !lowerHex(line[:64]) || !validAsset(line[66:len(line)-1]) {
				t.Fatalf("accepted a file with the line %q", line)
			}
		}
	})
}

func FuzzSanitize(f *testing.F) {
	f.Add([]byte("\x1b[31mred\x1b[0m\r\n"), 3)
	f.Add([]byte("caf\xc3\xa9 \u202e \xc2\x9b"), 4)
	f.Add(bytes.Repeat([]byte("ab\x01"), 600), 7)
	f.Fuzz(func(t *testing.T, data []byte, split int) {
		var b bytes.Buffer
		w := Sanitize(&b)
		if split <= 0 || split > len(data) {
			split = len(data)
		}
		for len(data) > 0 {
			n := min(split, len(data))
			w.Write(data[:n])
			data = data[n:]
		}
		w.Close()
		checkSanitized(t, b.String())
	})
}

// FuzzSSHOptions: the split loses nothing; an accepted argv is in a
// normal form that parses again to itself, and holds only the options
// that mosey's own SSH takes (ssh.md §8); and every argv with any other
// option letter is refused, never passed on or dropped. An accepted -J
// is one that sshconfig.Resolve, the reference, does not refuse as a
// second -J or a -J after a ProxyCommand, and Jump agrees with Resolve
// wherever Resolve takes the options (ssh.md §3.10).
func FuzzSSHOptions(f *testing.F) {
	f.Add("-Ap2222\x00-o\x00User=x\x00-l\x00me")
	f.Add("-L\x008080:x:80")
	f.Add("-o\x00-X\x00-a")
	f.Add("-4vC\x00-p2222")
	f.Add("-aFcfg\x00-ik\x00-J\x00jump")
	f.Add("-o\x00ProxyCommand=x\x00-J\x00a")
	f.Add("-J\x00a\x00-AJb")
	f.Add("-o\x00 proxyjump = none\x00-o\x00ProxyCommand x")
	f.Add("-o\x00ProxyJump='none'\x00-Jx")
	f.Fuzz(func(t *testing.T, joined string) {
		args := strings.Split(joined, "\x00")
		// The split loses nothing, and what it leaves starts at a word
		// that is not an option.
		opts, rest := SplitSSHOptions(args)
		if !slices.Equal(append(slices.Clone(opts), rest...), args) || len(rest) > 0 && len(rest[0]) > 1 && rest[0][0] == '-' {
			t.Fatalf("%q split into %q and %q", args, opts, rest)
		}
		o, err := ParseSSHOptions(args)
		if refused := otherLetter(args); refused != 0 {
			if err == nil {
				t.Fatalf("%q has -%c, and was accepted as %q", args, refused, o.Args)
			}
			return
		}
		if err != nil {
			return
		}
		again, err := ParseSSHOptions(o.Args)
		if err != nil || !slices.Equal(again.Args, o.Args) || again.Agent != 0 {
			t.Fatalf("%q normalised to %q, which re-parses to %q, %v", args, o.Args, again.Args, err)
		}
		// The normalised options are pairs: a letter that takes a value,
		// then the value.
		if len(o.Args)%2 != 0 {
			t.Fatalf("%q is not pairs", o.Args)
		}
		for i := 0; i < len(o.Args); i += 2 {
			a := o.Args[i]
			if len(a) != 2 || a[0] != '-' || !strings.Contains("FiJlop", a[1:]) {
				t.Fatalf("%q in %q", a, o.Args)
			}
		}
		if again.Jump != o.Jump {
			t.Fatalf("%q: jump %v, then %v", o.Args, o.Jump, again.Jump)
		}
		if r, err := sshconfig.Resolve(sshconfig.Request{Destination: "dest", Args: o.Args}, noFiles); err == nil && (r.ProxyJump != nil) != o.Jump {
			t.Fatalf("%q: jump %v, but Resolve gives %+v", o.Args, o.Jump, r.ProxyJump)
		} else if err != nil && (strings.Contains(err.Error(), "only one -J") || strings.Contains(err.Error(), "-J cannot be used")) {
			t.Fatalf("%q: accepted, but Resolve says %v", o.Args, err)
		}
	})
}

// otherLetter is the first option letter in args, read as ssh's getopt
// reads it, that is not one of -F -i -J -l -o -p -A -a, or 0: the reference
// for FuzzSSHOptions, written from ssh.md §8 and not from passValues.
func otherLetter(args []string) byte {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || len(a) < 2 || a[0] != '-' {
			return 0 // refused for another reason, or the end
		}
		for j := 1; j < len(a); j++ {
			switch a[j] {
			case 'A', 'a':
				continue
			case 'F', 'i', 'J', 'l', 'o', 'p':
				if j == len(a)-1 {
					i++ // the value is the next word
				}
			default:
				return a[j]
			}
			break
		}
	}
	return 0
}

// noFiles is a machine with no ssh config at all, for FuzzSSHOptions'
// reference: only the command line counts.
var noFiles = sshconfig.Env{
	Home: "/home/u", LocalUser: "u", UID: "1000", LocalHost: "here",
	ReadFile: func(string) ([]byte, error) { return nil, fs.ErrNotExist },
	Glob:     func(string) ([]string, error) { return nil, nil },
}

func FuzzChooseAddr(f *testing.F) {
	f.Add([]byte{127, 0, 0, 1}, "far", []byte{198, 51, 100, 9})
	f.Add([]byte{}, "fe80::1%eth0", []byte{})
	f.Add(netip.MustParseAddr("fe80::1").AsSlice(), "x", netip.MustParseAddr("::1").AsSlice())
	f.Fuzz(func(t *testing.T, addr []byte, hostname string, resolved []byte) {
		line := sampleCredentialLine()
		line.Addr, _ = netip.AddrFromSlice(addr)
		if line.Addr.IsValid() && addressRule(line.Addr) != "" {
			return // the grammar refuses these before ChooseAddr runs
		}
		var res []netip.Addr
		for len(resolved) >= 4 {
			n := 4
			if resolved[0]&1 == 1 && len(resolved) >= 16 {
				n = 16
			}
			a, _ := netip.AddrFromSlice(resolved[:n])
			res = append(res, a)
			resolved = resolved[n:]
		}
		lookup := func(context.Context, string) ([]netip.Addr, error) { return res, nil }
		a, err := ChooseAddr(context.Background(), line, hostname, lookup)
		if err != nil {
			if !errors.Is(err, ErrBadAddr) {
				t.Fatalf("%v", err)
			}
			return
		}
		if why := addressRule(a); why != "" {
			t.Fatalf("chose %s, which is %s", a, why)
		}
		if a.Is6() && a.IsLinkLocalUnicast() && a.Zone() == "" {
			t.Fatalf("chose link-local %s with no zone", a)
		}
		if a.IsLoopback() {
			all := res
			if h, err := netip.ParseAddr(hostname); err == nil {
				all = []netip.Addr{h}
			}
			if len(all) == 0 {
				t.Fatalf("chose loopback %s with no destination", a)
			}
			for _, d := range all {
				if !d.Unmap().IsLoopback() {
					t.Fatalf("chose loopback %s for a destination with %s", a, d)
				}
			}
		}
	})
}
