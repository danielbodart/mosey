package askpasstest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	Main()
	os.Exit(m.Run())
}

func TestTheProgramDoesItsScriptAndRecordsHowItRan(t *testing.T) {
	record := filepath.Join(t.TempDir(), "record")
	p := Program(t, Script{Out: "pw\n", Exit: 3, Record: record})
	cmd := exec.Command(p, "Enter it: ")
	// The program needs no environment: mosey may give it none.
	cmd.Env = []string{"SSH_ASKPASS_PROMPT=confirm"}
	out, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
		t.Fatalf("exit: %v", err)
	}
	if string(out) != "pw\n" {
		t.Errorf("out %q", out)
	}
	b, err := os.ReadFile(record)
	if err != nil || string(b) != "1|Enter it: |confirm\n" {
		t.Errorf("record %q, %v", b, err)
	}
}
