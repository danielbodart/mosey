package mouse

import "github.com/danielbodart/mosey/internal/screen"

// AltScrollKeys is the number of cursor keys that one wheel step sends on
// the alternate screen [D]: the same three rows that one notch scrolls
// the history (wheelRow in cmd/moseygui), so the wheel moves a pager or
// an editor as far as it moves the shell's history.
const AltScrollKeys = 3

// AltScroll says whether the wheel sends cursor keys in place of
// scrolling (Dan, 2026-12-01, §3.2): the program is on the alternate
// screen, which has no history, and it does not ask for mouse reports.
// GNOME Console, kitty, and xterm with mode 1007 (alternateScroll) do
// the same, so less, man and vim scroll with the wheel.
//
// xterm's mode 1007 lets a program turn this off. screen.Modes has no
// field for 1007, so it is on for every program. To carry it needs a
// new field in the screen state, which needs Dan's approval.
func AltScroll(m screen.Modes) bool {
	return m.AltScreen && m.Mouse == screen.MouseOff
}

// AltScrollBytes is the keys for n wheel steps on the alternate screen,
// down if n > 0 and up if n < 0: AltScrollKeys Down or Up keys for each
// step. The keys are in the program's cursor-key mode, as xterm sends
// them for mode 1007: SS3 A while DECCKM is set, CSI A otherwise. n is
// bounded by MaxSteps, as Wheel.Steps gives it.
func AltScrollBytes(m screen.Modes, n int) []byte {
	final := byte('B')
	if n < 0 {
		final, n = 'A', -n
	}
	n = min(n, MaxSteps)
	intro := byte('[')
	if m.AppCursorKeys {
		intro = 'O'
	}
	b := make([]byte, 0, 3*AltScrollKeys*n)
	for range AltScrollKeys * n {
		b = append(b, 0x1b, intro, final)
	}
	return b
}
