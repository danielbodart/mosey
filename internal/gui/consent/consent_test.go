package consent

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The two forms of the terminal's question (client.question), as the
// client puts them.
const (
	copyQuestion     = "mosey: blade has no mosey this one can use. Copy this one (linux/amd64, 12.3 MB) to ~/.local/bin/ there? [Y/n] "
	downloadQuestion = "mosey: phone has no mosey this one can use. Download mosey 0.709.1 for linux/arm64 from GitHub and copy it to ~/.local/bin/ there? [Y/n] "
)

func TestTheSurfaceShowsTheFactsOfTheTerminalsQuestion(t *testing.T) {
	for q, facts := range map[string][]string{
		copyQuestion:     {"blade", "Copy this one", "linux/amd64", "12.3 MB", "~/.local/bin/"},
		downloadQuestion: {"phone", "Download mosey 0.709.1", "linux/arm64", "GitHub", "~/.local/bin/"},
	} {
		text := Text(q)
		for _, f := range facts {
			if !strings.Contains(text, f) {
				t.Errorf("%q drops %q", text, f)
			}
		}
		if strings.Contains(text, "[Y/n]") || strings.HasPrefix(text, "mosey: ") {
			t.Errorf("%q keeps the terminal's words", text)
		}
	}
}

// buttons is the question's tree as the renderer draws it: its text, and
// each Button's label and action.
func buttons(t *testing.T, s *a2ui.Surface) (text string, labels, actions []string) {
	t.Helper()
	root, full := uiview.Build(s, false)
	if root == nil || !full || len(root.Children) != 2 {
		t.Fatal("the question builds no full tree of a text and a row")
	}
	text = root.Children[0].Text
	for _, b := range root.Children[1].Children {
		if b.Type != "Button" || len(b.Children) != 1 {
			t.Fatalf("a button is %s", b.Type)
		}
		labels = append(labels, b.Children[0].Text)
		actions = append(actions, b.Action.Name)
	}
	return text, labels, actions
}

func TestTheQuestionIsALocalSurfaceWithNoThenYes(t *testing.T) {
	s, err := Surface(7, copyQuestion, "dan-desktop")
	if err != nil {
		t.Fatal(err)
	}
	if s.Seq != 7 || s.Group != Group {
		t.Fatalf("seq %d group %q", s.Seq, s.Group)
	}
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		t.Fatalf("the client's checks refuse the question: %v", err)
	}
	text, labels, actions := buttons(t, s)
	if text != Text(copyQuestion) {
		t.Errorf("the text is %q", text)
	}
	if strings.Join(labels, ",") != "No,Yes" || strings.Join(actions, ",") != No+","+Yes {
		t.Errorf("the buttons are %q with %q", labels, actions)
	}
	f := frame.FactsOf(frame.Path{Here: "dan-desktop"}, frame.Surface{Hops: s.Hops, Label: s.Label})
	if f.Kind != titlebar.Local || f.Chain() != "dan-desktop" {
		t.Fatalf("the frame is %v %q; want local dan-desktop", f.Kind, f.Chain())
	}
	if s, err := Surface(7, copyQuestion, ""); err != nil || s.Hops[0].Name != frame.Unnamed {
		t.Fatalf("an unknown host name gives %+v, %v", s, err)
	}
}

func TestAQuestionTheClientWouldRefuseGivesNoSurface(t *testing.T) {
	if s, err := Surface(7, "\xff\xfe", "here"); err == nil || s != nil {
		t.Fatalf("Surface took a question that is not UTF-8: %v", err)
	}
}

// Only a press on Yes gives the line "yes", which the client takes as
// the terminal's yes; every other event is no.
func TestOnlyYesAgrees(t *testing.T) {
	for name, want := range map[string]string{Yes: "yes", No: "no", "": "no", "YES": "no", "open": "no"} {
		if got := Answer(a2ui.ActionEvent{Name: name}); got != want {
			t.Errorf("a press of %q answers %q; want %q", name, got, want)
		}
	}
}

// Enter answers Yes and Escape answers No: the question defaults to
// yes (step 26 (9)). They are the surface's own keys, so a key that the
// layout uses still comes first (ui.md §12).
func TestEnterAnswersYesAndEscapeNo(t *testing.T) {
	s, err := Surface(7, copyQuestion, "here")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, k := range s.Keys {
		keys[k.Key] = Answer(a2ui.ActionEvent{Name: k.Action.Name})
	}
	if len(keys) != 2 || keys["Enter"] != "yes" || keys["Escape"] != "no" {
		t.Fatalf("the keys answer %v", keys)
	}
}

// The first answer counts: a press that comes after a close, or after
// the end, changes nothing.
func TestTheFirstAnswerCounts(t *testing.T) {
	q, err := New(7, copyQuestion, "here")
	if err != nil {
		t.Fatal(err)
	}
	q.Give("no")
	q.Give("yes")
	if a := q.Wait(); a != "no" {
		t.Fatalf("the answer is %q; want the first, no", a)
	}
}

// ui.md §7.5: AddKeysToAgent's ask question, which ends in [y/N], is the
// copy question's surface but defaults to no: No is the primary button,
// and Enter and Escape answer No.
func TestTheAskQuestionDefaultsToNo(t *testing.T) {
	const ask = "mosey: Add key /home/dan/.ssh/id_ed25519 (dan@blade) to agent? [y/N] "
	s, err := Surface(7, ask, "here")
	if err != nil {
		t.Fatal(err)
	}
	text, labels, actions := buttons(t, s)
	if text != "Add key /home/dan/.ssh/id_ed25519 (dan@blade) to agent?" {
		t.Errorf("the text is %q", text)
	}
	if strings.Join(labels, ",") != "No,Yes" || strings.Join(actions, ",") != No+","+Yes {
		t.Errorf("the buttons are %q with %q", labels, actions)
	}
	root, _ := uiview.Build(s, false)
	if no, yes := root.Children[1].Children[0], root.Children[1].Children[1]; no.Variant != "primary" || yes.Variant == "primary" {
		t.Errorf("No is %q and Yes is %q", no.Variant, yes.Variant)
	}
	for _, k := range s.Keys {
		if Answer(a2ui.ActionEvent{Name: k.Action.Name}) != "no" {
			t.Errorf("%s answers %s", k.Key, k.Action.Name)
		}
	}
	if s.Label != "agent" {
		t.Errorf("the label is %q", s.Label)
	}
	if !DefaultNo(ask) || DefaultNo(copyQuestion) {
		t.Error("DefaultNo is wrong")
	}
}

// A Text reads Markdown (B12), but the question is a fact: it shows
// exactly, marks and all.
func TestAQuestionWithMarksShowsExactly(t *testing.T) {
	q := "mosey: _build_ has no mosey this one can use. Copy this one (linux/amd64, 1 MB) to ~/*bin*/ there? [Y/n] "
	s, err := Surface(7, q, "here")
	if err != nil {
		t.Fatal(err)
	}
	if text, _, _ := buttons(t, s); text != Text(q) {
		t.Errorf("the question shows %q, not %q", text, Text(q))
	}
}
