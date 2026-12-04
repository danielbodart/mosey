package titlebar

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// HopName is s made safe to show as a name in the hop chain: the shell's
// host, from the OSC 7 URI, the container name or a nested client's
// FarRemote (Host). It is "" when nothing in s may show, and Host then
// takes the next source.
//
// The remote program writes these names, so a name must not be able to
// fake a hop (" › "), the separator (" · ") or a tick that marks a
// verified hop (✓, ☑, 🗸 and the like). The rule is an allow-list, so a
// look-alike that a later Unicode version adds is dropped too
// [D: Dan, 2026-12-04]. HopName keeps:
//
//   - letters and digits in the categories that IDNA2008 permits in a
//     label: Ll, Lu, Lo, Lm and Nd (RFC 5892 §2.1, LetterDigits). An IDN
//     host name (RFC 5890 §2.3.2.1) and a container name in any script
//     stay readable. Lt, Nl and No (as Ⅻ and ①) are not in that set;
//   - the combining marks Mn and Mc of the same set, but only after a
//     kept letter, digit or mark. A mark at the start would sit on the
//     space before it. Me (enclosing marks, as the keycap U+20E3) is not
//     in the set;
//   - but not the variation selectors and the other default ignorable
//     runes, which IDNA2008 also refuses (RFC 5892 §2.3). U+FE0F makes
//     the rune before it draw as an emoji, and a Hangul filler
//     (U+3164) is a letter that draws as a space;
//   - "-" and "." of a host name (RFC 1123 §2.1, RFC 952);
//   - "_", which Docker and Podman permit in a container name
//     ([a-zA-Z0-9][a-zA-Z0-9_.-]*). A container launcher, as flong,
//     writes the container's name in the OSC 666 mark
//     (docs/spec/screen.md §4.6);
//   - ":", for an IPv6 address in the OSC 7 host (RFC 3986 §3.2.2). The
//     brackets go, so the address shows alone.
//
// It drops all else: symbols (So, Sm, Sk, Sc), other punctuation (as
// "›", "·" and ">"), spaces, controls and format characters. A dropped
// rune leaves no gap, so "trusted › prod" shows as "trustedprod", one
// hop. The result is then cut to MaxLine bytes as Text cuts it.
//
// Letters that look like other letters stay possible (RFC 5890 §4.4
// leaves that to the registry), but no letter is a separator or a tick.
// The server's own host does not come here: it is printable ASCII that
// the server measures (screen.ValidHost, docs/spec/screen.md §4.10).
func HopName(s string) string {
	var b strings.Builder
	base := false
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		switch {
		case r == utf8.RuneError && n == 1, ignorable(r):
			continue
		case unicode.In(r, unicode.Ll, unicode.Lu, unicode.Lo, unicode.Lm, unicode.Nd):
			base = true
		case unicode.In(r, unicode.Mn, unicode.Mc):
			if !base {
				continue
			}
		case strings.ContainsRune(".-_:", r):
			base = false
		default:
			continue
		}
		b.WriteRune(r)
	}
	return Text(b.String())
}

// ignorable says whether r is a variation selector or another default
// ignorable code point (Unicode PropList: Variation_Selector,
// Other_Default_Ignorable_Code_Point). The other default ignorables are
// in category Cf, which HopName drops anyway.
func ignorable(r rune) bool {
	return unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}
