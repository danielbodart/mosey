package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

// script writes a throwaway askpass program under t.TempDir(): it keeps
// its arguments and SSH_ASKPASS_PROMPT in a file beside it, then runs
// body.
func script(t *testing.T, body string) (program, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "record")
	program = filepath.Join(dir, "askpass")
	text := "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$#\" \"$1\" \"$SSH_ASKPASS_PROMPT\" >> " + record + "\n" + body + "\n"
	if err := os.WriteFile(program, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return program, record
}

func readRecord(t *testing.T, record string) string {
	t.Helper()
	b, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheAskpassProgramGetsThePromptAsItsOnlyArgument(t *testing.T) {
	program, record := script(t, "printf 'pw 1\\nsecond line\\n'")
	a := Askpass{Program: program, Environ: userenv.New([]string{"SSH_ASKPASS_PROMPT=left over"})}
	got, err := a.Passphrase(context.Background(), "Enter passphrase for key 'k': ")
	if err != nil || string(got) != "pw 1" {
		t.Fatalf("got %q, %v", got, err)
	}
	if r := readRecord(t, record); r != "1|Enter passphrase for key 'k': |left over\n" {
		t.Errorf("the program saw %q", r)
	}
}

// ssh takes a last line with no newline, and a program that fails gives
// no passphrase [ssh: checked black-box] (ssh.md §4.3.4).
func TestAnAskpassLineWithNoNewlineCountsAndAFailedProgramDeclines(t *testing.T) {
	program, _ := script(t, "printf 'pw'")
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err != nil || string(got) != "pw" {
		t.Fatalf("no newline: %q, %v", got, err)
	}
	program, _ = script(t, "echo pw; exit 1")
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("exit 1: %q, %v", got, err)
	}
	if _, err := (Askpass{Program: filepath.Join(t.TempDir(), "absent")}).Passphrase(context.Background(), "p"); err == nil {
		t.Fatal("a program that does not exist gave a passphrase")
	}
}

func TestAnAskpassLineOverMaxSecretIsRefused(t *testing.T) {
	// Shell built-ins only: the program gets no PATH here.
	program, _ := script(t, "i=0; while [ $i -lt 2000 ]; do printf x; i=$((i+1)); done; echo")
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err == nil || got != nil {
		t.Fatalf("got %d bytes, %v", len(got), err)
	}
}

// The ask question sets SSH_ASKPASS_PROMPT=confirm, and agrees as ssh
// does: exit 0 with an empty answer or yes [ssh: checked black-box].
func TestTheAskpassConfirmAgreesAsSSHDoes(t *testing.T) {
	for body, want := range map[string]bool{
		"echo yes": true, "echo YES": true, "echo": true, "true": true,
		"echo y": false, "echo no": false, "echo yes; exit 1": false,
	} {
		program, record := script(t, body)
		got, err := (Askpass{Program: program}).Confirm(context.Background(), "Add key k (c) to agent?")
		if err != nil || got != want {
			t.Errorf("%q: %v, %v, want %v", body, got, err, want)
		}
		if r := readRecord(t, record); r != "1|Add key k (c) to agent?|confirm\n" {
			t.Errorf("%q: the program saw %q", body, r)
		}
	}
}

// ssh's rules for when the askpass program asks [ssh: ssh(1); checked
// black-box, OpenSSH 10.6p2] (ssh.md §4.3.4).
func TestTheAskpassProgramAsksByTheRulesOfSSH(t *testing.T) {
	for _, c := range []struct {
		a          userenv.Askpass
		tty, notty bool
	}{
		{userenv.Askpass{}, false, false},
		{userenv.Askpass{Require: "force"}, false, false},
		{userenv.Askpass{Program: "p"}, false, false},
		{userenv.Askpass{Program: "p", Display: true}, false, true},
		{userenv.Askpass{Program: "p", Require: "force"}, true, true},
		{userenv.Askpass{Program: "p", Require: "never", Display: true}, false, false},
		{userenv.Askpass{Program: "p", Require: "prefer"}, false, false},
		{userenv.Askpass{Program: "p", Require: "prefer", Display: true}, true, true},
	} {
		if got := UseAskpass(c.a, true); got != c.tty {
			t.Errorf("%+v with a terminal: %v", c.a, got)
		}
		if got := UseAskpass(c.a, false); got != c.notty {
			t.Errorf("%+v with no terminal: %v", c.a, got)
		}
	}
}

func TestTheAskpassProgramStopsWithTheContext(t *testing.T) {
	program, _ := script(t, "exec sleep 600")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Askpass{Program: program}).Passphrase(ctx, "p"); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatal(err)
	}
}
