package server

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real binary, with every role under Kill: the shell's MOSEY_UI is the
// session socket, ui.sock in the session's private directory (server.md
// §2.5, §2.13); a request on it reaches proto through the spawner, which
// reads nothing on it, and proto answers by jump.md §12.2. The test's
// client negotiated no handup, so the request nests as old-client; a line
// proto refuses gets A2UI's error; proto takes a surface inside its
// sandbox (ui.md §5).
func TestMoseyUIIsInTheShellsEnvironment(t *testing.T) {
	needsEverything(t)
	if testing.Short() {
		t.Skip("builds and runs the real binary")
	}
	s := serve(t, buildMosey(t, "soak"), "MOSEY_SOAK_ACTION=kill", "MOSEY_UI=/elsewhere/ui.sock")
	home := filepath.Dir(s.state)
	s.typeKeys("printenv MOSEY_UI > ui.txt; echo ui-$((6*7))\r")
	s.waitFor("the shell's answer", func(sc string) bool { return strings.Contains(sc, "ui-42") })
	b, err := os.ReadFile(filepath.Join(home, "ui.txt"))
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSuffix(string(b), "\n")
	if filepath.Base(path) != "ui.sock" || len(filepath.Base(filepath.Dir(path))) != 32 || !filepath.IsAbs(path) {
		t.Fatalf("MOSEY_UI is %q, not the session's ui.sock", path)
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("MOSEY_UI's socket: %v, %v", fi, err)
	}

	// Each connection stays open for many lines (ui.md §5.1), so each
	// answer is one line. A surface that proto takes gets no line: the
	// probe after it, which proto refuses, says that it was served.
	for line, want := range map[string]string{
		`{"version":"1.0","mosey_handup":{"destination":"b.example","command":"htop"}}` + "\n": `{"version":"1.0","mosey_handup":{"state":"nest","reason":"old-client"}}` + "\n",
		`{"version":"1.0","callAgentFunction":{}}` + "\n":                                      `{"version":"1.0","error":{"code":"unsupported","surfaceId":"","message":"unsupported message"}}` + "\n",
		create("s") + "\n" + probe + "\n":                                                      errorLine("invalid", "probe_", "invalid message"),
	} {
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(20 * time.Second))
		if _, err := c.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		past := false
		got, err := readAnswer(t, bufio.NewReader(c), &past)
		c.Close()
		if err != nil || got != want {
			t.Errorf("%.80q: proto answered %q, %v; want %q\nlog:\n%s", line, got, err, want, sessionLog(s.state))
		}
	}

	s.typeKeys("exit\r")
	s.waitForEnd()
	log := sessionLog(s.state)
	if strings.Contains(log, "emu exited") || strings.Contains(log, "proto exited\" status=\"signal") || strings.Contains(log, "violat") {
		t.Errorf("a role died:\n%s", log)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the session socket outlived the session: %v", err)
	}
}
