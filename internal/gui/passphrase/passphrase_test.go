package passphrase

import (
	"context"
	"slices"
	"testing"

	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/userenv"
)

const prompt = "Enter passphrase for key '/home/dan/.ssh/id_ed25519': "

func press(name string, ctx a2ui.Value) a2ui.ActionEvent {
	return a2ui.ActionEvent{Name: name, Context: ctx}
}

// typed is the question's surface with text in the field, as the
// renderer's copy of the data model holds it (A2UI's two-way binding).
func typed(s *a2ui.Surface, text string) *a2ui.Surface {
	d, err := a2ui.Set(s.Data, a2ui.Pointer{Member}, a2ui.StringValue(text))
	if err != nil {
		panic(err)
	}
	n := *s
	n.Data = d
	return &n
}

// ui.md §7.5: a Column of the prompt, an obscured TextField, then Cancel
// and OK; a local surface in the group consent, with one hop, this
// machine.
func TestTheQuestionIsALocalSurfaceWithAnObscuredFieldAndTwoButtons(t *testing.T) {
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
	if f := root.Children[1]; f.Type != "TextField" || f.Variant != "obscured" || f.Path.String() != "/"+Member || f.Text != "Passphrase" {
		t.Errorf("the field %+v", f)
	}
	var labels, actions []string
	for _, b := range root.Children[2].Children {
		labels, actions = append(labels, b.Children[0].Text), append(actions, b.Action.Name)
	}
	if !slices.Equal(labels, []string{"Cancel", "OK"}) || !slices.Equal(actions, []string{Cancel, OK}) {
		t.Errorf("the buttons %q %q", labels, actions)
	}
	if root.Children[2].Children[1].Variant != "primary" || root.Children[2].Justify != "end" {
		t.Error("OK is not the primary button at the end")
	}
	if got := uiview.Initial(uiview.Parts(root, uiview.AllShown{})); got.Key != root.Children[1].Key {
		t.Error("the question does not start in the field")
	}
}

// ui.md §7.5: OK's context and Enter's binding carry what the user typed,
// from the renderer's copy of the data model.
func TestOKAndEnterCarryTheTypedValue(t *testing.T) {
	q, _ := New(9, prompt, "h")
	s := typed(q.Surface(), "hunter2")
	root, _ := uiview.Build(s, false)
	ok := root.Children[2].Children[1].Action
	var enter a2ui.Action
	for _, k := range s.Keys {
		if k.Key == "Enter" {
			enter = k.Action
		}
	}
	key, err := uiview.KeyAction(s, enter, userenv.Locale{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range []a2ui.ActionEvent{ok, key} {
		if ev.Name != OK || string(a2ui.AppendValueJSON(nil, ev.Context)) != `{"passphrase":"hunter2"}` {
			t.Errorf("the press %+v", ev)
		}
	}
}

// ui.md §7.5: OK gives the value in its context as a copy of its own,
// so a wipe of the event leaves it; a later answer is dropped.
func TestOKGivesACopyOfTheValue(t *testing.T) {
	q, _ := New(9, prompt, "h")
	ev := press(OK, a2ui.ObjectOf(a2ui.M(Member, a2ui.StringValue("hunter2")))).Detach()
	q.Press(ev)
	ev.Wipe()
	v, err := q.Wait(context.Background())
	if err != nil || string(v) != "hunter2" {
		t.Fatalf("Wait = %q, %v", v, err)
	}
	q.Press(press(OK, a2ui.ObjectOf(a2ui.M(Member, a2ui.StringValue("late")))))
	q.Decline()
}

// Cancel, Escape's event, a close, the end of the lists and an OK with no
// value decline: an empty value (ssh.md §4.3.1).
func TestCancelACloseAndNoValueDecline(t *testing.T) {
	for _, answer := range []func(q *Question){
		func(q *Question) { q.Press(press(Cancel, a2ui.ObjectOf())) },
		func(q *Question) {
			q.Press(press("anything else", a2ui.ObjectOf(a2ui.M(Member, a2ui.StringValue("x")))))
		},
		func(q *Question) { q.Press(press(OK, a2ui.ObjectOf(a2ui.M(Member, a2ui.NullValue())))) },
		func(q *Question) { q.Decline() },
	} {
		q, _ := New(9, prompt, "h")
		answer(q)
		if v, err := q.Wait(context.Background()); err != nil || v == nil || len(v) != 0 {
			t.Errorf("Wait = %q, %v", v, err)
		}
	}
}

func TestWaitEndsWithItsContext(t *testing.T) {
	q, _ := New(9, prompt, "h")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if v, err := q.Wait(ctx); err == nil || v != nil {
		t.Errorf("Wait = %q, %v", v, err)
	}
}

// An OK after Wait has ended, by its context or by an answer, keeps no
// copy of the value: nobody would read it, so nobody would zero it
// (ui.md §5.6).
func TestALateOKKeepsNoCopyOfTheValue(t *testing.T) {
	for name, end := range map[string]func(q *Question){
		"by its context": func(q *Question) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			q.Wait(ctx)
		},
		"by an answer": func(q *Question) {
			q.Decline()
			q.Wait(context.Background())
		},
	} {
		t.Run(name, func(t *testing.T) {
			q, _ := New(9, prompt, "h")
			end(q)
			q.Press(press(OK, a2ui.ObjectOf(a2ui.M(Member, a2ui.StringValue("late-s3cret")))))
			select {
			case v := <-q.answer:
				t.Errorf("the question keeps %q", v)
			default:
			}
		})
	}
}

// A Text reads Markdown (B12), but the prompt is a fact: it shows
// exactly, marks and all.
func TestAPromptWithMarksShowsExactly(t *testing.T) {
	q, err := New(9, "Enter passphrase for key '/home/u/.ssh/_old_/id_*': ", "h")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := uiview.Build(q.Surface(), false)
	if got := root.Children[0].Text; got != "Enter passphrase for key '/home/u/.ssh/_old_/id_*'" {
		t.Errorf("the prompt shows %q", got)
	}
}
