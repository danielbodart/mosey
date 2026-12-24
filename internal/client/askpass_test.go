package client

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/testkit/askpasstest"
	"github.com/danielbodart/mosey/internal/userenv"
)

// script is a throwaway askpass program under t.TempDir() that does s
// and keeps its arguments and SSH_ASKPASS_PROMPT in a file beside it,
// record. It is this test binary (askpasstest), so the tests run on
// Windows too.
func script(t *testing.T, s askpasstest.Script) (program, record string) {
	t.Helper()
	s.Record = filepath.Join(t.TempDir(), "record")
	return askpasstest.Program(t, s), s.Record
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
	program, record := script(t, askpasstest.Script{Out: "pw 1\nsecond line\n"})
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
	program, _ := script(t, askpasstest.Script{Out: "pw"})
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err != nil || string(got) != "pw" {
		t.Fatalf("no newline: %q, %v", got, err)
	}
	program, _ = script(t, askpasstest.Script{Out: "pw\n", Exit: 1})
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("exit 1: %q, %v", got, err)
	}
	if _, err := (Askpass{Program: filepath.Join(t.TempDir(), "absent")}).Passphrase(context.Background(), "p"); err == nil {
		t.Fatal("a program that does not exist gave a passphrase")
	}
}

func TestAnAskpassLineOverMaxSecretIsRefused(t *testing.T) {
	program, _ := script(t, askpasstest.Script{Out: strings.Repeat("x", 2000) + "\n"})
	if got, err := (Askpass{Program: program}).Passphrase(context.Background(), "p"); err == nil || got != nil {
		t.Fatalf("got %d bytes, %v", len(got), err)
	}
}

// The ask question sets SSH_ASKPASS_PROMPT=confirm, and agrees as ssh
// does: exit 0 with an empty answer or yes [ssh: checked black-box].
func TestTheAskpassConfirmAgreesAsSSHDoes(t *testing.T) {
	for _, c := range []struct {
		body askpasstest.Script
		want bool
	}{
		{askpasstest.Script{Out: "yes\n"}, true}, {askpasstest.Script{Out: "YES\n"}, true},
		{askpasstest.Script{Out: "\n"}, true}, {askpasstest.Script{}, true},
		{askpasstest.Script{Out: "y\n"}, false}, {askpasstest.Script{Out: "no\n"}, false},
		{askpasstest.Script{Out: "yes\n", Exit: 1}, false},
	} {
		body, want := c.body, c.want
		program, record := script(t, body)
		got, err := (Askpass{Program: program}).Confirm(context.Background(), "Add key k (c) to agent?")
		if err != nil || got != want {
			t.Errorf("%+v: %v, %v, want %v", body, got, err, want)
		}
		if r := readRecord(t, record); r != "1|Add key k (c) to agent?|confirm\n" {
			t.Errorf("%+v: the program saw %q", body, r)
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
	program, _ := script(t, askpasstest.Script{Hang: true})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Askpass{Program: program}).Passphrase(ctx, "p"); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatal(err)
	}
}
