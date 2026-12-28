package frame

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/titlebar"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

// FuzzFactsShowOnlyPrintableBoundedText gives FactsOf a hop chain and a
// label from the wire, which are hostile (ui.md §8), on any of the
// client's paths. Whatever they are:
//
//   - the frame's line is valid UTF-8 of printable runes, with no space
//     at an end, and bounded, as the title bar's fuzz targets check;
//   - each name from the wire is HopName's text or Unnamed, so it has no
//     space, no separator and no tick: the line has exactly one
//     Separator between two hops, and LabelSeparator only before the
//     label;
//   - the chain has one hop for each client hop and each surface hop
//     after the first, up to an unknown role;
//   - the spoken text starts with the kind and has one word for each
//     claim, root and container hop, and NeedsNewer only when the
//     surface is unreadable;
//   - a claim never changes the colour, a measured root hop or an
//     unreadable chain always gives root, and frame-off holds only for
//     one measured host or root hop in a local session.
func FuzzFactsShowOnlyPrintableBoundedText(f *testing.F) {
	f.Add(uint8(0), []byte{1, 0, 3, 0}, "blade", "trusted › prod ✓", "", "label", false, true)
	f.Add(uint8(1), []byte{2, 0, 1, 1, 9, 0}, "srv", "a\x1b]0;x\x07‮", "ㅤ", "✓", true, true)
	f.Add(uint8(2), []byte{1, 1, 3, 0, 2, 0}, strings.Repeat("漢", 100), strings.Repeat("x", 300), "b̈ü️", " · ", false, false)
	f.Add(uint8(3), []byte{}, "", "", "", "", true, true)
	f.Fuzz(func(t *testing.T, path uint8, roles []byte, n0, n1, n2, label string, unknown, off bool) {
		paths := []Path{
			{Here: "blade", Server: "blade"},
			{Here: "blade", Remote: "srv", Server: "srv.example"},
			{Here: "blade", Remote: "b", Jump: "a", Server: "b.internal"},
			{Here: "blade", Remote: "srv"},
		}
		p := paths[int(path)%len(paths)]
		names := []string{n0, n1, n2}
		var chain hop.Chain
		for i := 0; i+1 < len(roles) && len(chain) < hop.MaxHops; i += 2 {
			chain = append(chain, hop.Hop{Role: hop.Role(roles[i]), Claim: roles[i+1]&1 == 1, Name: names[len(chain)%len(names)]})
		}
		s := Surface{Hops: chain, UnknownHop: unknown, Label: label, FrameOff: off, Unreadable: path&0x80 != 0}
		fs := FactsOf(p, s)

		// The spoken text has every trust fact in words, and no name
		// from the wire can add or hide one.
		spoken := fs.Spoken()
		if !utf8.ValidString(spoken) || !strings.HasPrefix(spoken, fs.Kind.String()+": ") {
			t.Fatalf("the spoken text %q is not valid UTF-8 or does not start with %v", spoken, fs.Kind)
		}
		if got := strings.Count(spoken, ClaimWord); got != fs.Claims() {
			t.Fatalf("the spoken text %q has %d claim words, want %d", spoken, got, fs.Claims())
		}
		roots, containers := 0, 0
		for _, h := range fs.Hops {
			roots += b2i(h.Role == hop.Root)
			containers += b2i(h.Role == hop.Container)
		}
		if strings.Count(spoken, RootWord) != roots || strings.Count(spoken, ContainerWord) != containers {
			t.Fatalf("the spoken text %q does not have %d root and %d container words", spoken, roots, containers)
		}
		if strings.Contains(spoken, NeedsNewer) != s.Unreadable || fs.Unreadable != s.Unreadable {
			t.Fatalf("the spoken text %q and Unreadable %v for an unreadable surface %v", spoken, fs.Unreadable, s.Unreadable)
		}

		line := fs.Line()
		clientHops := 1
		if p.Jump != "" {
			clientHops = 2
		}
		max := (clientHops+hop.MaxHops)*(titlebar.MaxLine+len(Separator)) + len(UnknownMark) + len(LabelSeparator) + titlebar.MaxLine
		if len(line) > max {
			t.Fatalf("the line is %d bytes, more than %d", len(line), max)
		}
		if !utf8.ValidString(line) || strings.TrimSpace(line) != line {
			t.Fatalf("the line %q is not valid UTF-8 or has a space at an end", line)
		}
		for _, r := range line {
			if r != ' ' && !unicode.IsPrint(r) && r != '‍' {
				t.Fatalf("the line %q has %U", line, r)
			}
		}

		// The names from the wire, and the label.
		known := 0
		for i, h := range chain {
			if !h.Role.Known() {
				break
			}
			known = i + 1
		}
		wire := fs.Hops[clientHops:]
		if want := max0(known - 1); len(wire) != want {
			t.Fatalf("%d hops from the wire, want %d of %d known", len(wire), want, known)
		}
		for _, h := range wire {
			if h.Name != Unnamed {
				checkName(t, "hop name", h.Name)
			}
		}
		if fs.Label != "" {
			checkName(t, "label", fs.Label)
		}
		// The client's names are fixed here and hold no separator, so
		// the separators in the line are exactly those between hops.
		hops := len(fs.Hops)
		if fs.Unknown {
			hops++
		}
		if got := strings.Count(line, Separator); got != hops-1 {
			t.Fatalf("the line %q has %d hop separators, want %d", line, got, hops-1)
		}
		if got, want := strings.Count(line, LabelSeparator), b2i(fs.Label != ""); got != want {
			t.Fatalf("the line %q has %d label separators, want %d", line, got, want)
		}

		// The colour.
		measuredRoot, unread := false, unknown || known < len(chain)
		for i := range known {
			if chain[i].Claim {
				break
			}
			measuredRoot = measuredRoot || chain[i].Role == hop.Root
		}
		if (measuredRoot || unread) != (fs.Kind == titlebar.Root) {
			t.Fatalf("kind %v for measured root %v, unreadable %v", fs.Kind, measuredRoot, unread)
		}
		noClaims := s
		noClaims.Hops = nil
		for _, h := range chain {
			if h.Claim || !h.Role.Known() {
				break
			}
			noClaims.Hops = append(noClaims.Hops, h)
		}
		if known < len(chain) {
			noClaims.UnknownHop = true
		}
		if k := FactsOf(p, noClaims).Kind; k != fs.Kind {
			t.Fatalf("the claims change the kind from %v to %v", k, fs.Kind)
		}

		// Frame-off.
		ownListener := len(chain) == 1 && !chain[0].Claim && (chain[0].Role == hop.Host || chain[0].Role == hop.Root)
		want := off && !unknown && p.Remote == "" && p.Jump == "" && ownListener
		if fs.Off != want || fs.OffIgnored != (off && !want) {
			t.Fatalf("off %v ignored %v, want off %v", fs.Off, fs.OffIgnored, want)
		}
	})
}

// checkName fails unless name is HopName's text: only runes of its
// allow-list, so no space, separator or tick, and a "…" only at the end,
// where Text cut it.
func checkName(t *testing.T, what, name string) {
	t.Helper()
	if name == "" {
		t.Fatalf("an empty %s", what)
	}
	runes := []rune(name)
	for i, r := range runes {
		if r == '…' && i == len(runes)-1 {
			continue
		}
		if !hopRune(r) {
			t.Fatalf("the %s %q has %U", what, name, r)
		}
	}
}

// hopRune is HopName's allow-list, written again from its documentation
// so that a change there cannot pass unseen.
func hopRune(r rune) bool {
	switch {
	case unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
		return false
	case r == '.', r == '-', r == '_', r == ':':
		return true
	case unicode.IsLetter(r):
		return !unicode.IsTitle(r)
	case unicode.IsMark(r):
		return !unicode.Is(unicode.Me, r)
	}
	return unicode.IsDigit(r)
}

func max0(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// FuzzTerminalFactsPutClaimsAfterMeasuredHops gives TerminalFacts the
// facts that a far program writes, which are hostile (screen.md §4.6,
// §4.7), on any of the client's paths. Whatever they are:
//
//   - the client's measured hops come first, none a claim, and every hop
//     after them is a claim;
//   - each claim's name is HopName's text, so it has no space and no
//     separator: the chain has one Separator between each two hops;
//   - root, measured or claimed, always gives the root colour, and no
//     claim gives it without a root mark;
//   - with a nested client's mark, a directory shows only when the OSC 7
//     URI names no host or a host that the mark names: never another
//     machine's [D: Dan, 2026-12-28].
func FuzzTerminalFactsPutClaimsAfterMeasuredHops(f *testing.F) {
	f.Add("dan-desktop", "", "", "dan-desktop", "file://dan-desktop/home/dan", "server", "", false, false)
	f.Add("blade", "srv", "gw", "srv.example", "file://chase-trusted/x", "", "trusted", true, false)
	f.Add("blade", "", "", "blade", "file://a%20%E2%80%BA%20b/x", "n · x", "› ✓", false, true)
	f.Fuzz(func(t *testing.T, here, remote, jump, server, cwd, far, cont string, root, farRoot bool) {
		p := Path{Here: here, Remote: remote, Jump: jump, Server: server}
		fs := TerminalFacts(p, Terminal{Root: root, FarRemote: far, FarRoot: farRoot, Cwd: cwd, Container: cont})
		m := 1
		if titlebar.Text(jump) != "" {
			m = 2
		}
		if len(fs.Hops) < m {
			t.Fatalf("%d hops, fewer than the %d measured", len(fs.Hops), m)
		}
		for i, h := range fs.Hops {
			if h.Claim != (i >= m) {
				t.Fatalf("hop %d %+v: claim %v with %d measured", i, h, h.Claim, m)
			}
			if h.Claim && (h.Name == "" || strings.ContainsAny(h.Name, " ›·")) {
				t.Fatalf("claim %q is not HopName's text", h.Name)
			}
		}
		if (root || farRoot) != (fs.Kind == titlebar.Root) {
			t.Fatalf("root %v, far root %v: kind %v", root, farRoot, fs.Kind)
		}
		if n := strings.Count(fs.Chain(), Separator); n < len(fs.Hops)-1 {
			t.Fatalf("chain %q has %d separators for %d hops", fs.Chain(), n, len(fs.Hops))
		}
		if titlebar.HopName(far) != "" && fs.Dir != "" && !titlebar.CwdOwnHost(cwd) {
			h := titlebar.CwdHost(cwd)
			d, _ := sshconfig.DestinationHost(far)
			if h == "" || (!strings.EqualFold(h, titlebar.HopName(far)) && !strings.EqualFold(h, titlebar.HopName(d))) {
				t.Fatalf("directory %q of %q shows under the mark %q", fs.Dir, cwd, far)
			}
		}
	})
}
