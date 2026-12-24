package links

import "testing"

// Open refuses before it calls the shell, so this test opens nothing.
func TestOpenRefusesWhatTheShellMustNotBeGiven(t *testing.T) {
	for _, uri := range []string{"file:///C:/Windows/System32/calc.exe", `https://example.com/"`, "mailto:a@b.example"} {
		if err := Open(uri); err == nil {
			t.Errorf("Open(%q) did not refuse", uri)
		}
	}
}
