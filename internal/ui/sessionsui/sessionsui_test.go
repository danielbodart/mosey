package sessionsui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// listJSON is the sessions list as JSON lines: the same components as
// Message, as a hostile proto could send them over the wire.
const listComponents = `{"id":"root","component":"Column","children":["new","list"],"align":"start"},` +
	`{"id":"new","component":"Button","child":"newLabel","action":{"event":{"name":"new"}},"variant":"borderless"},` +
	`{"id":"newLabel","component":"Text","text":"New session"},` +
	`{"id":"list","component":"List","children":{"componentId":"row","path":"/sessions"},"weight":1,"align":"start"},` +
	`{"id":"row","component":"Button","child":"label","action":{"event":{"name":"attach","context":{"session":{"@path":"name"}}}},"variant":"borderless"},` +
	`{"id":"label","component":"Row","children":["name","state"],"justify":"spaceBetween","align":"center"},` +
	`{"id":"name","component":"Text","text":{"@path":"label"}},` +
	`{"id":"state","component":"Text","text":{"@path":"state"},"variant":"chip"}`

const someSessions = `{"sessions":[{"name":"work","label":"work","state":"detached"},{"name":"a._b_","label":"a.\\_b\\_","state":"attached"}]}`

// listLine is a createSurface of the sessions list with the given extra
// extensions (each after a comma), components and data.
func listLine(ext, components, data string) string {
	body := `"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `",` +
		`"metadata":{"extensions":{"mosey_group":"sessions","mosey_label":"sessions"` + ext + `}},` +
		`"components":[` + components + "]"
	if data != "" {
		body += `,"dataModel":` + data
	}
	return `{"version":"1.0","createSurface":{` + body + "}}\n"
}

// surfaceFrom is the surface that the lines in make, or nil when the
// first line is not an accepted createSurface. A later line that is
// refused leaves the surface as it was, as proto does.
func surfaceFrom(in []byte) *a2ui.Surface {
	var s *a2ui.Surface
	for line := range bytes.Lines(in) {
		m, err := a2ui.CheckJSONLine(line, a2ui.Remote)
		if err != nil {
			if s == nil {
				return nil
			}
			continue
		}
		if s == nil {
			if m.Kind != a2ui.CreateSurface {
				return nil
			}
			if s, err = a2ui.NewSurface(1, m); err != nil {
				return nil
			}
			continue
		}
		if next, err := s.Apply(m); err == nil && next.Size() <= a2ui.MaxSurface {
			s = next
		}
	}
	return s
}

func mustSurface(t *testing.T, lines string) *a2ui.Surface {
	t.Helper()
	s := surfaceFrom([]byte(lines))
	if s == nil {
		t.Fatalf("the lines make no surface: %s", lines)
	}
	return s
}

func TestMessageWithSessionsHasTheShape(t *testing.T) {
	s, err := a2ui.NewSurface(1, Message())
	if err != nil {
		t.Fatal(err)
	}
	s.Data = a2ui.ObjectOf(a2ui.M("sessions", a2ui.ArrayOf(
		Row("work", "new"), Row("a._b_", "detached"))))
	if _, err := Check(s); err != nil {
		t.Fatal(err)
	}
}

// A session's Text binds its label, the name escaped, so a name full of
// Markdown's marks shows exactly as written (B12, ui.md §7.1), and the
// action still binds the name as it is. bootstrap.ValidSessionName lets
// only "_" and "." of these through to the wire, but the label is right
// for any name.
func TestASessionNameWithMarksShowsExactly(t *testing.T) {
	for _, name := range []string{"a._b_", "__init__", "a*b*c", "**x**", "`code`", `back\slash\*`, "[x](y)", "<https://e.com>", "*_`\\[x](y)_*"} {
		r := Row(name, "new")
		if got := markdown.Plain(markdown.Parse(member(t, r, "label"))); got != name {
			t.Errorf("%q shows as %q", name, got)
		}
		if runs := markdown.Parse(member(t, r, "label")); len(runs) != 1 || runs[0].Style != 0 {
			t.Errorf("%q shows with marks: %+v", name, runs)
		}
		if got := member(t, r, "name"); got != name {
			t.Errorf("%q has the name %q", name, got)
		}
	}
}

// A label that is not the name escaped is refused: it could show marks,
// or a name that the row does not attach to.
func TestALabelThatIsNotTheNameEscapedIsRefused(t *testing.T) {
	for name, data := range map[string]string{
		"marks":        `{"sessions":[{"name":"a._b_","label":"a._b_","state":"new"}]}`,
		"another name": `{"sessions":[{"name":"work","label":"play","state":"new"}]}`,
		"no label":     `{"sessions":[{"name":"work","state":"new","x":"work"}]}`,
		"a number":     `{"sessions":[{"name":"work","label":1,"state":"new"}]}`,
	} {
		if _, err := Check(mustSurface(t, listLine("", listComponents, data))); err == nil {
			t.Errorf("%s: a row with that label passes", name)
		}
	}
}

// member is the string member k of the object v.
func member(t *testing.T, v a2ui.Value, k string) string {
	t.Helper()
	for _, m := range v.O {
		if m.K == k {
			return m.V.S
		}
	}
	t.Fatalf("%v has no %q", v, k)
	return ""
}

// The JSON form of the list, as a host could send it, is the same shape:
// the check reads the surface, not how it came.
func TestTheListAsJSONHasTheShape(t *testing.T) {
	if _, err := Check(mustSurface(t, listLine("", listComponents, someSessions))); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(mustSurface(t, listLine("", listComponents, `{"sessions":[]}`))); err != nil {
		t.Fatal(err)
	}
}

// A host cannot bind a key on the list: Check gives it with no
// mosey_keys, and leaves the host's surface as it was.
func TestTheListIsDrawnWithNoMoseyKeys(t *testing.T) {
	s := mustSurface(t, listLine(`,"mosey_keys":{"Enter":{"event":{"name":"new"}}}`, listComponents, someSessions))
	c, err := Check(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Keys) != 0 || len(s.Keys) != 1 {
		t.Errorf("the drawn list has %d keys, the host's %d", len(c.Keys), len(s.Keys))
	}
}

// Every surface that is not the sessions list's shape is dropped: a host
// whose MoseyForwardUI is refuse shows no window of its own (ui.md §3.4,
// §7.1).
func TestASurfaceThatIsNotTheShapeIsDropped(t *testing.T) {
	swap := func(old, new string) string {
		if !strings.Contains(listComponents, old) {
			t.Fatalf("%q is not in the list", old)
		}
		return strings.Replace(listComponents, old, new, 1)
	}
	for name, lines := range map[string]string{
		"another text":     listLine("", swap(`"text":"New session"`, `"text":"Type your password"`), someSessions),
		"another action":   listLine("", swap(`"name":"new"`, `"name":"open"`), someSessions),
		"another context":  listLine("", swap(`{"session":{"@path":"name"}}`, `{"session":{"@path":"name"},"x":"y"}`), someSessions),
		"another variant":  listLine("", swap(`"variant":"chip"`, `"variant":"title"`), someSessions),
		"a primary button": listLine("", swap(`"name":"new"}},"variant":"borderless"`, `"name":"new"}},"variant":"primary"`), someSessions),
		"no weight":        listLine("", swap(`,"weight":1`, ``), someSessions),
		"a hosts list":     listLine("", `{"id":"root","component":"Text","text":"blade wants your key"}`, ""),
		"another group":    strings.Replace(listLine("", listComponents, someSessions), `"mosey_group":"sessions"`, `"mosey_group":"consent"`, 1),
		"another label":    strings.Replace(listLine("", listComponents, someSessions), `"mosey_label":"sessions"`, `"mosey_label":"windows"`, 1),
		"no frame":         listLine(`,"mosey_frame":"off"`, listComponents, someSessions),
		"a sentence name":  listLine("", listComponents, `{"sessions":[{"name":"Enter your password","label":"Enter your password","state":"new"}]}`),
		"another state":    listLine("", listComponents, `{"sessions":[{"name":"work","label":"work","state":"login now"}]}`),
		"a third member":   listLine("", listComponents, `{"sessions":[{"name":"work","label":"work","state":"new","x":"y"}]}`),
		"a number name":    listLine("", listComponents, `{"sessions":[{"name":1,"label":"1","state":"new"}]}`),
		"no state":         listLine("", listComponents, `{"sessions":[{"name":"work","label":"work","x":"new"}]}`),
		"more data":        listLine("", listComponents, `{"sessions":[],"x":"y"}`),
		"no data":          listLine("", listComponents, ""),
	} {
		s := surfaceFrom([]byte(lines))
		if s == nil {
			t.Fatalf("%s: the lines make no surface", name)
		}
		if _, err := Check(s); err == nil {
			t.Errorf("%s: Check takes it", name)
		}
	}
	if _, err := Check(nil); err == nil {
		t.Error("Check takes no surface")
	}
	if _, err := Check(&a2ui.Surface{Unreadable: true, Group: Group}); err == nil {
		t.Error("Check takes an unreadable surface")
	}
}
