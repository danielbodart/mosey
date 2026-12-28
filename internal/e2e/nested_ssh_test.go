//go:build linux

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every terminal window runs a local session, and the user types mosey HOST
// in it. The nested client writes its remote mark to the local session's
// emulator, which carries it as FarRemote, and the outer client marks the
// user's tab remote with the nested client's host. When the nested client
// leaves, the tab is local again (screen.md §4.6, §8.8). Both clients are
// the real binary; the far host is the throwaway sshd.
func TestANestedMoseysRemoteMarkReachesTheTab(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	s := startSSHD(t)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")

	outer := startLocal(t, "the local client", mosey, m, "", nil)
	outer.shows("$")
	if strings.Contains(outer.screen.String(), "vte.ext.mosey") {
		t.Fatalf("the local session marked the tab before anything was nested:\n%q", outer.screen.String())
	}

	mark := "\x1b]666;vte.ext.mosey.remote=" + s.host + "\x1b\\"
	unset := "\x1b]666;vte.ext.mosey.remote\x1b\\"
	outer.typeLine(mosey + " -remote " + mosey + " -- -F " + s.config + " " + s.host)
	waitFor(t, "the tab to be marked with the nested client's host", func() bool {
		return strings.Contains(outer.screen.String(), mark)
	})
	outer.typeLine("echo inner-$((6*7))")
	outer.shows("inner-42")

	marked := strings.LastIndex(outer.screen.String(), mark)
	outer.typeLine("exit")
	waitFor(t, "the tab to be local again", func() bool {
		return strings.Contains(outer.screen.String()[marked:], unset)
	})
	outer.typeLine("echo outer-$((6*7))")
	outer.shows("outer-42")

	outer.typeLine("exit")
	if status := outer.exits(); status != 0 {
		t.Errorf("the local client exited %d after exit, not 0; log:\n%s", status, outer.log())
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
}

// mosey HOST, typed in a local session, hands up (jump.md §14.1): the
// session is on this machine, so the client skips the agent check and
// connects to the host directly, with its own config and keys
// [D: Dan, 2026-12-28]. The host goes on the stack, the tab is marked
// with it, and the command in the local shell exits with the host's
// status. Then the path that still nests (an option that hand-up does
// not carry) keeps the far facts: the nested client's remote mark, a
// root mark printed two hops away as a claim, and the far title, which
// on the first frame replaces the local shell's title even when empty.
func TestALocalSessionHandsUpAndANestedOneKeepsTheFarFacts(t *testing.T) {
	skipUntilBuilt(t, allPackages...)
	s := startSSHD(t)
	m := newMachine(t)
	mosey := buildMosey(t, "e2e")
	// The client resolves the host with its own config (§14.1 step 5),
	// which is in the machine's throwaway home.
	if err := os.MkdirAll(filepath.Join(m.home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(s.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.home, ".ssh", "config"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}

	outer := startLocal(t, "the local client", mosey, m, "", []string{"-remote", mosey})
	outer.shows("$")
	mark := "\x1b]666;vte.ext.mosey.remote=" + s.host + "\x1b\\"
	outer.typeLine(mosey + " " + s.host + "; echo handed-$?-back")
	waitFor(t, "the hand-up", func() bool {
		log := outer.log()
		i := strings.Index(log, "handing up")
		return i >= 0 && strings.Contains(log[i:], "msg=connected")
	})
	waitFor(t, "the tab to be marked with the host", func() bool {
		return strings.Contains(outer.screen.String(), mark)
	})
	outer.typeLine("echo far-$((6*7))")
	outer.shows("far-42")
	outer.typeLine("exit")
	outer.shows("handed-0-back")
	if out := screenOf([]byte(outer.screen.String()), 100, 30); strings.Contains(out, "mosey:") {
		t.Errorf("mosey said something:\n%s", out)
	}

	// -remote is not carried, so this one nests (§12.1).
	outer.typeLine(`printf '\033]2;local-title\033\\'`)
	before := len(outer.screen.String())
	outer.typeLine(mosey + " -remote " + mosey + " -- -F " + s.config + " " + s.host)
	waitFor(t, "the nested client's mark and empty first title", func() bool {
		after := outer.screen.String()[before:]
		return strings.Contains(after, mark) && strings.Contains(after, "\x1b]2;\x1b\\")
	})
	outer.typeLine(`printf '\033]666;vte.ext.mosey.root=1\033\\\033]2;far-title\033\\'`)
	waitFor(t, "the far root claim and title", func() bool {
		after := outer.screen.String()[before:]
		return strings.Contains(after, "\x1b]666;vte.ext.mosey.root=1\x1b\\") && strings.Contains(after, "\x1b]2;far-title\x1b\\")
	})
	marked := len(outer.screen.String())
	outer.typeLine("exit")
	// Keys typed before the nested client has left go to it, so wait for
	// its Leave: the marks unset.
	waitFor(t, "the nested client to leave", func() bool {
		return strings.Contains(outer.screen.String()[marked:], "\x1b]666;vte.ext.mosey.remote\x1b\\")
	})
	outer.typeLine("echo outer-$((6*7))")
	outer.shows("outer-42")
	outer.typeLine("exit")
	if status := outer.exits(); status != 0 {
		t.Errorf("the local client exited %d, not 0; log:\n%s", status, outer.log())
	}
	waitFor(t, "every session's processes to end", func() bool { return len(spawners(mosey)) == 0 })
}
