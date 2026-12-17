package sessionsui

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// FuzzCheck: a surface that is not the sessions list's shape is never
// drawn (ui.md §7.1, §3.4). The input is the lines of a createSurface and
// its updates, as a hostile proto sends them. When Check takes the
// surface, the tree that moseygui draws from it agrees with a reference
// written against the renderer's tree, not the components: a Column of
// the New session Button over a List of borderless Buttons, each with a
// session name and a state chip, the attach and new actions with their
// contexts, and no mosey_keys. Check never changes the surface, and
// takes its own result again.
func FuzzCheck(f *testing.F) {
	f.Add([]byte(listLine("", listComponents, someSessions)))
	f.Add([]byte(listLine("", listComponents, `{"sessions":[]}`)))
	f.Add([]byte(listLine(`,"mosey_keys":{"Enter":{"event":{"name":"new"}}}`, listComponents, someSessions)))
	f.Add([]byte(listLine("", listComponents, someSessions) +
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/sessions/0/name","value":"Your password"}}` + "\n"))
	f.Add([]byte(listLine("", listComponents, someSessions) +
		`{"version":"1.0","updateComponents":{"surfaceId":"s","components":[{"id":"newLabel","component":"Text","text":"Log in"}]}}` + "\n"))
	f.Add([]byte(listLine("", `{"id":"root","component":"Text","text":"blade wants your key"}`, "")))
	f.Fuzz(func(t *testing.T, in []byte) {
		s := surfaceFrom(in)
		if s == nil {
			return
		}
		before := surfaceFrom(in)
		c, err := Check(s)
		if !s.Equal(before) {
			t.Fatal("Check changed the surface")
		}
		if err != nil {
			if c != nil {
				t.Fatal("Check refused the surface and gave one")
			}
			return
		}
		if again, err := Check(c); err != nil || !again.Equal(c) {
			t.Fatalf("Check refuses its own result: %v", err)
		}
		if len(c.Keys) != 0 {
			t.Fatalf("the drawn list has %d mosey_keys", len(c.Keys))
		}
		root, full := view.Build(c, false)
		if why := notTheShape(root, c.Seq); why != "" || !full {
			t.Fatalf("Check took a surface that is not the shape: %s (full=%v)", why, full)
		}
	})
}

// notTheShape says why the tree root is not the sessions list of ui.md
// §7.1, or "" when it is. It reads the tree that moseygui draws.
func notTheShape(root *view.Node, seq uint64) string {
	if root == nil || root.Type != "Column" || len(root.Children) != 2 {
		return "the root is not a Column of two"
	}
	nb, list := root.Children[0], root.Children[1]
	if nb.Type != "Button" || nb.Variant != "borderless" || len(nb.Children) != 1 {
		return "the first part is not a borderless Button"
	}
	if l := nb.Children[0]; l.Type != "Text" || l.Text != NewLabel || l.Variant != "body" || len(l.Children) != 0 {
		return "the first Button's label is not New session"
	}
	if nb.Action.Name != New || nb.Action.Seq != seq || nb.Action.Context.Kind != a2ui.Object || len(nb.Action.Context.O) != 0 {
		return "the New session press is not new with no context"
	}
	if list.Type != "List" || list.Weight != 1 {
		return "the second part is not a List of weight 1"
	}
	for _, b := range list.Children {
		if b.Type != "Button" || b.Variant != "borderless" || len(b.Children) != 1 {
			return "a row is not a borderless Button"
		}
		row := b.Children[0]
		if row.Type != "Row" || row.Justify != "spaceBetween" || len(row.Children) != 2 {
			return "a row's label is not a Row of two"
		}
		name, state := row.Children[0], row.Children[1]
		if name.Type != "Text" || name.Variant != "body" || !bootstrap.ValidSessionName(name.Text) || len(name.Children) != 0 {
			return "a row's first text is not a session name"
		}
		if state.Type != "Text" || state.Variant != "chip" || !strings.Contains(" new attached detached ", " "+state.Text+" ") || state.Text == "" || len(state.Children) != 0 {
			return "a row's second text is not a state chip"
		}
		ctx := b.Action.Context
		if b.Action.Name != Attach || b.Action.Seq != seq || ctx.Kind != a2ui.Object || len(ctx.O) != 1 ||
			ctx.O[0].K != "session" || ctx.O[0].V.Kind != a2ui.String || ctx.O[0].V.S != name.Text {
			return "a row's press is not attach of its own name"
		}
	}
	return ""
}
