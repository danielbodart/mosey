package a2ui

import (
	"strings"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The paths of a FileChooser (mosey's own, B3 and B4 of
// docs/plans/base-catalog-and-themes.md). A path is the owner's text: it
// names a file on the owner's host, and nothing on this side reads it
// as a local file (D16). So the only rules are the ones that make it
// text that draws and that the owner can read back: it is valid UTF-8,
// it holds no control character, and it is short enough to be a path.
// A path that ends with "/" is a directory's, as the trailing slash of
// a POSIX path names a directory (POSIX.1-2017, Base Definitions,
// "Pathname Resolution"), and every other path is a file's [D: Claude, 2026-12-29:
// the simplest mark that an owner can make, with no new member in an
// entry].

// MaxFileName bounds the name that the user types in a FileChooser of
// mode save, in bytes [NAME_MAX of Linux and of macOS, 255 bytes]. A
// path is at most tlv.MaxString, 4096 bytes, which is PATH_MAX of Linux.
const MaxFileName = 255

// IsFilePath says whether s is a path that a FileChooser takes: 1 to
// tlv.MaxString bytes of valid UTF-8 with no control character (C0, DEL
// or C1). It checks the length before it reads a byte.
func IsFilePath(s string) bool {
	if len(s) == 0 || len(s) > tlv.MaxString || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, isControl)
}

// IsDirPath says whether s is a directory's path: a path (IsFilePath)
// that ends with "/".
func IsDirPath(s string) bool { return IsFilePath(s) && s[len(s)-1] == '/' }

// IsFileName says whether s is a name that the user may type in a
// FileChooser of mode save: 1 to MaxFileName bytes of valid UTF-8 with
// no control character and no "/", and not "." or "..", which name a
// directory and not a new file [POSIX.1-2017, Base Definitions, "Filename":
// dot and dot-dot "have special meaning"].
func IsFileName(s string) bool {
	if len(s) == 0 || len(s) > MaxFileName || s == "." || s == ".." || !utf8.ValidString(s) {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r == '/' || isControl(r) })
}

// isControl is a C0 control, DEL or a C1 control: a character that
// draws nothing, or moves a terminal's cursor if a log shows it.
func isControl(r rune) bool { return r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 }

// pathRule is why the prop p of pd breaks the rules of a FileChooser's
// paths, or "": a literal directory must be a directory's path
// (PropDef.DirPath), and each entry's value, and each path of a literal
// value, must be a path (PropDef.FilePaths). A binding or a call is the
// data model's, which the renderer checks as it reads it. The JSON checks
// and the wire take the same rule, so the wire takes no surface that a
// socket line could not give.
func pathRule(pd *PropDef, p *Prop) string {
	literal := !p.Dyn.Bound && p.Dyn.Call == nil
	switch {
	case pd.DirPath && literal && !IsDirPath(p.Dyn.Lit.S):
		return "not a directory's path: a path that ends with \"/\", with no control character"
	case pd.FilePaths && pd.Kind == KOptions:
		for _, e := range p.Pairs {
			if !IsFilePath(e.Text) {
				return "an entry whose value is not a path"
			}
		}
	case pd.FilePaths && pd.Kind == KStringList && literal:
		for _, e := range p.Dyn.Lit.A {
			if !IsFilePath(e.S) {
				return "not a list of paths"
			}
		}
	}
	return ""
}
