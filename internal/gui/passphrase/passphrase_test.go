package passphrase

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/secret"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
)

const prompt = "Enter passphrase for key '/home/dan/.ssh/id_ed25519': "

func press(name string) a2ui.ActionEvent {
	return a2ui.ActionEvent{Name: name, Context: a2ui.ObjectOf()}
}

// ui.md §7.5: a Column of the prompt, the SecretField, then Cancel, Show
// and OK; a local surface in the group consent, with one hop, this
// machine.
func TestTheQuestionIsALocalSurfaceWithTheFieldAndThreeButtons(t *testing.T) {
	q, err := New(9, prompt, "dan-desktop")
	if err != nil {
		t.Fatal(err)
	}
	s := q.Surface()
	if s.Seq != 9 || s.Group != Group || s.Label != Label || len(s.Hops) != 1 || s.Hops[0] != (hop.Hop{Role: hop.Host, Name: "dan-desktop"}) {
		t.Fatalf("the surface %+v", s)
	}
	root, full := uiview.Build(s, false)
	if root == nil || !full || len(root.Children) != 3 {
		t.Fatal("no tree of a prompt, a field and a row")
	}
	if got := root.Children[0].Text; got != "Enter passphrase for key '/home/dan/.ssh/id_ed25519'" {
		t.Errorf("the prompt %q", got)
	}
	if f := root.Children[1]; f.Type != "SecretField" || f.Action.Name != OK {
		t.Errorf("the field %+v", f)
	}
	var labels, actions []string
	for _, b := range root.Children[2].Children {
		labels, actions = append(labels, b.Children[0].Text), append(actions, b.Action.Name)
	}
	if want := []string{"Cancel", "Show", "OK"}; !slices.Equal(labels, want) || !slices.Equal(actions, []string{Cancel, Show, OK}) {
		t.Errorf("the buttons %q %q", labels, actions)
	}
	if root.Children[2].Children[2].Variant != "primary" {
		t.Error("OK is not the primary button")
	}
	if got := uiview.Initial(uiview.Parts(root)); got.Key != root.Children[1].Key {
		t.Error("the question does not start in the field")
	}
}

// ui.md §7.5: OK gives the field's value through the channel, and zeroes
// the field; the surface never holds the value.
func TestOKGivesTheValueAndZeroesTheField(t *testing.T) {
	q, _ := New(9, prompt, "h")
	q.Edit(func(e *secret.Entry) { e.Insert("hunter2") })
	if q.Press(press(OK)) {
		t.Error("OK changed the surface")
	}
	v, err := q.Wait(context.Background())
	if err != nil || string(v) != "hunter2" {
		t.Fatalf("Wait = %q, %v", v, err)
	}
	if fieldLen(q) != 0 || bytes.Contains(a2ui.AppendValueJSON(nil, q.Surface().Data), []byte("hunter2")) {
		t.Error("the field or the surface keeps the value")
	}
	// A later answer is dropped.
	q.Edit(func(e *secret.Entry) { e.Insert("late") })
	q.Press(press(OK))
	q.Decline()
}

// Cancel, Escape's event, a close and the end of the lists decline: an
// empty value (ssh.md §4.3.1).
func TestCancelAndACloseDecline(t *testing.T) {
	for _, answer := range []func(q *Question){
		func(q *Question) { q.Press(press(Cancel)) },
		func(q *Question) { q.Press(press("anything else")) },
		func(q *Question) { q.Decline() },
	} {
		q, _ := New(9, prompt, "h")
		q.Edit(func(e *secret.Entry) { e.Insert("typed") })
		answer(q)
		if v, err := q.Wait(context.Background()); err != nil || v == nil || len(v) != 0 || fieldLen(q) != 0 {
			t.Errorf("Wait = %q, %v; the field holds %d bytes", v, err, fieldLen(q))
		}
	}
}

// Show reveals the value and becomes Hide; a second press hides it.
func TestShowRevealsTheValueAndBecomesHide(t *testing.T) {
	q, _ := New(9, prompt, "h")
	q.Edit(func(e *secret.Entry) { e.Insert("pw") })
	if !q.Press(press(Show)) || !shown(q) {
		t.Fatal("Show did not reveal the value")
	}
	root, _ := uiview.Build(q.Surface(), false)
	if got := root.Children[2].Children[1].Children[0].Text; got != "Hide" {
		t.Errorf("the button says %q", got)
	}
	q.Press(press(Show))
	root, _ = uiview.Build(q.Surface(), false)
	if shown(q) || root.Children[2].Children[1].Children[0].Text != "Show" {
		t.Error("a second Show did not hide the value")
	}
}

func TestWaitEndsWithItsContextAndZeroesTheField(t *testing.T) {
	q, _ := New(9, prompt, "h")
	q.Edit(func(e *secret.Entry) { e.Insert("typed") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, err := q.Wait(ctx); err == nil || v != nil || fieldLen(q) != 0 {
		t.Errorf("Wait = %q, %v", v, err)
	}
}

func fieldLen(q *Question) (n int) {
	q.Edit(func(e *secret.Entry) { n = e.Len() })
	return n
}

func shown(q *Question) (on bool) {
	q.Edit(func(e *secret.Entry) { on = e.Shown() })
	return on
}
