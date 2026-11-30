//go:build linux

package e2e

import "testing"

// The real client asks the user's terminal for its colours, and a program
// in the session that asks for the background, as vim does, is told the
// terminal's own (G7, bootstrap.md §6.2.1): the whole path, with no sshd,
// through the line, the spawner, proto and the emu role.
func TestAProgramInASessionIsToldTheBackgroundOfTheUsersTerminal(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")
	light := &screenLog{colors: "\x1b]10;rgb:1010/1010/1010\x1b\\\x1b]11;rgb:fafa/fafa/fafa\x1b\\"}
	// The program reads the answer raw, and shows it with ESC as E and
	// BEL as B, so it is printable.
	c := startLocalOn(t, light, true, m.home, "a client on a light terminal", mosey, m, "", nil,
		"stty", "raw", "-echo;", "printf", "'\\033]11;?\\007';", "head", "-c", "24", "|", "tr", "'\\033\\007'", "'EB';", "echo")
	c.shows("E]11;rgb:fafa/fafa/fafaB")
	if st := c.exits(); st != 0 {
		t.Errorf("the client exited %d", st)
	}
}
