package askpasstest

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Script is what the program does when it runs.
type Script struct {
	// Out is what it writes to its stdout.
	Out string
	// Exit is its exit status.
	Exit int
	// Hang makes it wait, after Out, until it is killed.
	Hang bool
	// Record, if not "", is a file to which it appends one line:
	// its number of arguments, its first argument and
	// $SSH_ASKPASS_PROMPT, with | between them.
	Record string
}

// scriptSuffix names the file beside the program that holds its Script.
const scriptSuffix = ".askpass.json"

// Program is a new askpass program under t.TempDir() that does s. It is
// the running test binary, so the test's package must call Main from
// TestMain.
func Program(t testing.TB, s Script) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("finding the test binary: %v", err)
	}
	name := "askpass"
	if runtime.GOOS == "windows" {
		// Windows runs a file only by its extension.
		name += ".exe"
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.Link(self, p); err != nil {
		// A temporary directory on another file system takes no link.
		if err := copyFile(self, p); err != nil {
			t.Fatalf("copying the test binary: %v", err)
		}
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+scriptSuffix, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Main does the Script and exits if this process is a Program, and
// returns at once if it is not.
func Main() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	b, err := os.ReadFile(self + scriptSuffix)
	if err != nil {
		return
	}
	var s Script
	if err := json.Unmarshal(b, &s); err != nil {
		fmt.Fprintf(os.Stderr, "askpasstest: reading the script: %v\n", err)
		os.Exit(125)
	}
	if s.Record != "" {
		first := ""
		if len(os.Args) > 1 {
			first = os.Args[1]
		}
		line := fmt.Sprintf("%d|%s|%s\n", len(os.Args)-1, first, os.Getenv("SSH_ASKPASS_PROMPT"))
		f, err := os.OpenFile(s.Record, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err == nil {
			_, err = f.WriteString(line)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "askpasstest: writing the record: %v\n", err)
			os.Exit(125)
		}
	}
	os.Stdout.WriteString(s.Out)
	if s.Hang {
		time.Sleep(time.Hour)
	}
	os.Exit(s.Exit)
}
