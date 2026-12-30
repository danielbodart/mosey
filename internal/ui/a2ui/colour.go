package a2ui

// IsColour says whether s is a colour "#rrggbb": "#" and exactly six
// hex digits, in either case (CSS Color 4 §5.2), the one form that a
// ColorPicker takes and writes (§3.1 of
// docs/plans/base-catalog-and-themes.md). It checks the length before
// it reads a byte. The renderer's parser, internal/gui/oklch.ParseHex,
// takes the same strings: its fuzz target checks that they agree. This
// package is on the server's side too, so it does not import a package
// of the GUI.
func IsColour(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}
