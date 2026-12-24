package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"testing"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/testkit/askpasstest"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// plainFrontend draws the terminal's screens only.
type plainFrontend struct{}

func (plainFrontend) Open() (terminal.Terminal, client.Painter, error) { return nil, nil, nil }

// surfaceFrontend draws surfaces too.
type surfaceFrontend struct {
	plainFrontend
	paint client.SurfacePainter
}

func (f surfaceFrontend) SurfacePainter() client.SurfacePainter { return f.paint }

type surfaces struct{}

func (surfaces) Surfaces(*a2ui.Surfaces)          {}
func (surfaces) Actions() <-chan a2ui.ActionEvent { return nil }

// Only a frontend that draws surfaces gives the client a SurfacePainter,
// so plain mosey, whose frontend is nil, never offers ui (ui.md §9).
func TestOnlyAFrontendThatDrawsSurfacesGivesASurfacePainter(t *testing.T) {
	if p := surfacesOf(nil); p != nil {
		t.Errorf("the terminal mosey was started in gives %v, want none", p)
	}
	if p := surfacesOf(plainFrontend{}); p != nil {
		t.Errorf("a frontend with no surfaces gives %v, want none", p)
	}
	want := surfaces{}
	if p := surfacesOf(surfaceFrontend{paint: want}); p != want {
		t.Errorf("a frontend with surfaces gives %v, want its painter", p)
	}
}

// hostsFront shows the hosts list for -list (moseygui).
type hostsFront struct{ plainFrontend }

func (hostsFront) ShowHosts() error { return nil }

// -list shows the hosts list only in a frontend that has one, and only
// with no HOST and no ssh options: the list is of this computer (ui.md
// §7.1).
func TestListShowsTheHostsListOnlyInAFrontendWithOneAndWithNoHost(t *testing.T) {
	parse := func(args ...string) cli {
		t.Helper()
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return c
	}
	if hf, err := hostsFrontend(parse("-list"), hostsFront{}, true); hf == nil || err != nil {
		t.Errorf("moseygui -list gives %v, %v; want the hosts list", hf, err)
	}
	for _, f := range []Frontend{nil, plainFrontend{}} {
		if hf, err := hostsFrontend(parse("-list"), f, true); hf != nil || err != nil {
			t.Errorf("-list in %T gives %v, %v; want the table of sessions", f, hf, err)
		}
	}
	if hf, err := hostsFrontend(parse("-new"), hostsFront{}, true); hf != nil || err != nil {
		t.Errorf("moseygui -new gives %v, %v; want a session", hf, err)
	}
	for _, args := range [][]string{{"-list", "far"}, {"-list", "localhost"}, {"-list", "--", "-p", "22", "far"}} {
		var u *bootstrap.UsageError
		if hf, err := hostsFrontend(parse(args...), hostsFront{}, true); hf != nil || !errors.As(err, &u) {
			t.Errorf("moseygui %q gives %v, %v; want a usage error", args, hf, err)
		}
	}
	if usageOf(hostsFront{}) == usage || !strings.Contains(usageOf(hostsFront{}), "moseygui -list") || usageOf(nil) != usage {
		t.Error("the -h text does not say what -list does in each frontend")
	}
}

// asker puts the copy question itself.
type asker struct{ plainFrontend }

func (asker) Ask(string) (string, error) { return "from the frontend", nil }

// A frontend that asks gets D7's question; any other gets the line on
// the terminal (ui.md §7.4).
func TestAFrontendThatAsksGetsTheCopyQuestion(t *testing.T) {
	if a, err := askOf(asker{})("q"); a != "from the frontend" || err != nil {
		t.Errorf("the asker's answer is %q, %v", a, err)
	}
	if askOf(nil) == nil || askOf(plainFrontend{}) == nil {
		t.Error("the terminal gives no way to ask")
	}
}

// passFrontend asks for passphrases and questions itself, as moseygui
// does (ui.md §7.5).
type passFrontend struct {
	plainFrontend
	questions *[]string
}

func (f passFrontend) Passphrase(context.Context, string) ([]byte, error) {
	return []byte("from the frontend"), nil
}

func (f passFrontend) Ask(q string) (string, error) {
	*f.questions = append(*f.questions, q)
	return "Yes", nil
}

func TestAPassphraserAsksForThePassphraseAndTheAddKeyQuestion(t *testing.T) {
	var qs []string
	p := promptsOf(passFrontend{questions: &qs}, clientEnv{})
	if b, err := p.Passphrase(context.Background(), "p: "); err != nil || string(b) != "from the frontend" {
		t.Fatalf("passphrase %q, %v", b, err)
	}
	if ok, err := p.Ask(context.Background(), "Add key k (c) to agent?"); err != nil || !ok {
		t.Fatalf("ask %v, %v", ok, err)
	}
	if want := []string{"mosey: Add key k (c) to agent? [y/N] "}; !slices.Equal(qs, want) {
		t.Errorf("questions %q, want %q", qs, want)
	}
}

// AddKeysToAgent's ask defaults to no: only y or yes agrees (ssh.md
// §4.3.3) [D: Dan, 2026-12-19].
func TestTheAddKeyQuestionAgreesOnlyToYOrYes(t *testing.T) {
	for answer, want := range map[string]bool{"y": true, "YES": true, " yes\t": true, "": false, "n": false, "yeah": false, "Y es": false} {
		ask := addKeyAsk(func(context.Context, string) (string, error) { return answer, nil })
		if got, err := ask(context.Background(), "q"); err != nil || got != want {
			t.Errorf("%q: %v, %v, want %v", answer, got, err, want)
		}
	}
	ask := addKeyAsk(func(context.Context, string) (string, error) { return "yes", errors.New("closed") })
	if got, err := ask(context.Background(), "q"); err == nil || got {
		t.Errorf("an error agreed: %v, %v", got, err)
	}
}

// askpassProgram is a throwaway askpass program that answers
// from-askpass. It is this test binary (askpasstest), so the tests run
// on Windows too.
func askpassProgram(t *testing.T) string {
	t.Helper()
	return askpasstest.Program(t, askpasstest.Script{Out: "from-askpass\n"})
}

// moseygui asks on its own surface unless SSH_ASKPASS_REQUIRE is prefer
// or force [D: Claude, 2026-12-19] (ssh.md §4.3.2, §4.3.4).
func TestSSHAskpassRequireSendsAFrontendsPromptsToTheProgram(t *testing.T) {
	program := askpassProgram(t)
	for _, c := range []struct {
		a    userenv.Askpass
		want string
	}{
		{userenv.Askpass{Program: program, Display: true}, "from the frontend"},
		{userenv.Askpass{Program: program, Require: "prefer", Display: true}, "from-askpass"},
		{userenv.Askpass{Program: program, Require: "force"}, "from-askpass"},
		{userenv.Askpass{Program: program, Require: "never", Display: true}, "from the frontend"},
	} {
		var qs []string
		p := promptsOf(passFrontend{questions: &qs}, clientEnv{askpass: c.a})
		if b, err := p.Passphrase(context.Background(), "p: "); err != nil || string(b) != c.want {
			t.Errorf("%+v: %q, %v, want %q", c.a, b, err, c.want)
		}
	}
}

// A terminal frontend with prefer and a display, or force, asks through
// the program (ssh.md §4.3.4).
func TestSSHAskpassRequireSendsATerminalsPromptsToTheProgram(t *testing.T) {
	program := askpassProgram(t)
	for _, a := range []userenv.Askpass{{Program: program, Require: "force"}, {Program: program, Require: "prefer", Display: true}} {
		p := promptsOf(plainFrontend{}, clientEnv{askpass: a})
		if b, err := p.Passphrase(context.Background(), "p: "); err != nil || string(b) != "from-askpass" {
			t.Errorf("%+v: %q, %v", a, b, err)
		}
		if ok, err := p.Ask(context.Background(), "Add key k (c) to agent?"); err != nil || ok {
			t.Errorf("%+v: the answer from-askpass agreed: %v, %v", a, ok, err)
		}
	}
}

// Where the OS runs no server (Windows), a moseygui with no HOST shows
// the hosts list, as -list does; any other command for this machine
// stays a usage error (refuseLocal). With local sessions, a bare
// moseygui opens a session [D: Dan, 2026-12-24].
func TestWithoutLocalSessionsABareMoseyguiShowsTheHostsList(t *testing.T) {
	parse := func(args ...string) cli {
		t.Helper()
		c, err := parseArgs(args, origin{})
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return c
	}
	for _, args := range [][]string{{}, {"-a"}, {"-predict", "never"}} {
		if hf, err := hostsFrontend(parse(args...), hostsFront{}, false); hf == nil || err != nil {
			t.Errorf("moseygui %q without local sessions gives %v, %v; want the hosts list", args, hf, err)
		}
		if hf, err := hostsFrontend(parse(args...), hostsFront{}, true); hf != nil || err != nil {
			t.Errorf("moseygui %q with local sessions gives %v, %v; want a session", args, hf, err)
		}
		if hf, err := hostsFrontend(parse(args...), nil, false); hf != nil || err != nil {
			t.Errorf("mosey %q gives %v, %v; mosey has no hosts list", args, hf, err)
		}
	}
	for _, args := range [][]string{{"blade"}, {"localhost"}, {"-new"}, {"-s", "work"}, {"-kill", "work"}, {"-dir", "/x"}, {"-type", "ls"}} {
		if hf, err := hostsFrontend(parse(args...), hostsFront{}, false); hf != nil || err != nil {
			t.Errorf("moseygui %q without local sessions gives %v, %v; want no hosts list", args, hf, err)
		}
	}
}
