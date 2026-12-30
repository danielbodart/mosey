package view

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// surfaceOf is the surface that one createSurface line makes, as proto
// and the client hold it, with seq 7.
func surfaceOf(t testing.TB, scope a2ui.Scope, components, data string) *a2ui.Surface {
	t.Helper()
	m, err := a2ui.CheckJSONLine([]byte(createLine(components, data)), scope)
	if err != nil {
		t.Fatalf("CheckJSONLine: %v", err)
	}
	s, err := a2ui.NewSurface(7, m)
	if err != nil {
		t.Fatalf("NewSurface: %v", err)
	}
	return s
}

func createLine(components, data string) string {
	body := `"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `","components":[` + components + "]"
	if data != "" {
		body += `,"dataModel":` + data
	}
	return `{"version":"1.0","createSurface":{` + body + "}}\n"
}

const hostsList = `{"id":"root","component":"Column","children":["title","list"]},` +
	`{"id":"title","component":"Text","text":"Machines","variant":"title"},` +
	`{"id":"list","component":"List","children":{"componentId":"row","path":"/hosts"},"weight":1},` +
	`{"id":"row","component":"Button","child":"name","action":{"event":{"name":"open","context":{"host":{"@path":"name"},"from":"list"}}}},` +
	`{"id":"name","component":"Text","text":{"@path":"name"}}`

func TestATemplateMakesOneNodeForEachRowWithItsOwnBindings(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, hostsList, `{"hosts":[{"name":"localhost"},{"name":"dan-mac"}]}`)
	root, full := Build(s, false)
	if !full || root == nil {
		t.Fatalf("Build = %v, %v", root, full)
	}
	if root.Type != "Column" || len(root.Children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	title, list := root.Children[0], root.Children[1]
	if title.Text != "Machines" || title.Variant != "title" {
		t.Errorf("title = %+v", title)
	}
	if list.Weight != 1 || len(list.Children) != 2 {
		t.Fatalf("list = %+v", list)
	}
	for i, want := range []string{"localhost", "dan-mac"} {
		row := list.Children[i]
		if row.Type != "Button" || row.Variant != "default" || len(row.Children) != 1 || row.Children[0].Text != want {
			t.Errorf("row %d = %+v", i, row)
		}
		a := row.Action
		if a.Seq != 7 || a.Name != "open" || a.Source != "row" {
			t.Errorf("row %d's action = %+v", i, a)
		}
		if got := string(a2ui.AppendValueJSON(nil, a.Context)); got != `{"from":"list","host":"`+want+`"}` {
			t.Errorf("row %d's context = %s", i, got)
		}
	}
	if list.Children[0].Key == list.Children[1].Key {
		t.Error("two rows of one template share a key")
	}
}

// ui.md §6, B28: a press names the path that each binding of its
// context resolved to, in a template's row too, so that the event can
// send a value equal to an edit as a reference. A literal names none.
func TestAPressNamesTheResolvedPathOfEachBindingOfItsContext(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, hostsList, `{"hosts":[{"name":"localhost"},{"name":"dan-mac"}]}`)
	root, _ := Build(s, false)
	for i, row := range root.Children[1].Children {
		want := []a2ui.Binding{{Key: "host", Path: fmt.Sprintf("/hosts/%d/name", i)}}
		if got := row.Action.Bindings; len(got) != 1 || got[0] != want[0] {
			t.Errorf("row %d's bindings = %+v, want %+v", i, got, want)
		}
	}
}

func TestAKeyStaysTheSameFromOneBuildToTheNext(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, hostsList, `{"hosts":[{"name":"a"},{"name":"b"}]}`)
	r1, _ := Build(s, false)
	s2 := surfaceOf(t, a2ui.Remote, hostsList, `{"hosts":[{"name":"x"},{"name":"y"},{"name":"z"}]}`)
	r2, _ := Build(s2, false)
	for i := range 2 {
		if r1.Children[1].Children[i].Key != r2.Children[1].Children[i].Key {
			t.Errorf("row %d's key changed with its data", i)
		}
	}
}

func TestABindingThatFindsNothingReadsAsEmptyAndAnActionGetsNull(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote,
		`{"id":"root","component":"Row","children":["t","b","n"]},`+
			`{"id":"t","component":"Text","text":{"@path":"/missing"}},`+
			`{"id":"n","component":"Text","text":{"@path":"/count"}},`+
			`{"id":"l","component":"Text","text":"go"},`+
			`{"id":"b","component":"Button","child":"l","action":{"event":{"name":"go","context":{"x":{"@path":"/missing"}}}}}`,
		`{"count":3.5}`)
	root, _ := Build(s, false)
	if root.Children[0].Text != "" {
		t.Errorf("a missing value reads as %q", root.Children[0].Text)
	}
	if root.Children[2].Text != "3.5" {
		t.Errorf("a number reads as %q", root.Children[2].Text)
	}
	if got := string(a2ui.AppendValueJSON(nil, root.Children[1].Action.Context)); got != `{"x":null}` {
		t.Errorf("context = %s", got)
	}
}

func TestAReferenceThatNamesNoComponentDrawsNothing(t *testing.T) {
	// a2ui refuses such a surface (ui.md §4.4); Build still skips the
	// reference, as A2UI says, rather than trust that.
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b"]},{"id":"a","component":"Text","text":"x"},{"id":"b","component":"Text","text":"y"}`, "")
	delete(s.Components, "b")
	root, full := Build(s, false)
	if !full || len(root.Children) != 1 || root.Children[0].ID != "a" {
		t.Errorf("Build = %+v, %v", root, full)
	}
	delete(s.Components, "root")
	if r, _ := Build(s, false); r != nil {
		t.Errorf("a surface with no root builds %+v", r)
	}
}

func TestAnUnreadableSurfaceBuildsNothing(t *testing.T) {
	if r, full := Build(&a2ui.Surface{Seq: 1, Unreadable: true}, false); r != nil || !full {
		t.Errorf("Build = %v, %v", r, full)
	}
}

func TestTheLocalOnlyComponentsShowOnlyInTheLocalLayout(t *testing.T) {
	s := surfaceOf(t, a2ui.Local, `{"id":"root","component":"Row","children":["t","p"]},{"id":"t","component":"Terminal","weight":3},{"id":"p","component":"Surfaces","group":"machines","frame":"line"}`, "")
	local, _ := Build(s, true)
	if len(local.Children) != 2 || local.Children[0].Type != "Terminal" || local.Children[0].Weight != 3 {
		t.Fatalf("local = %+v", local)
	}
	if p := local.Children[1]; p.Group != "machines" || p.Frame != "line" {
		t.Errorf("place = %+v", p)
	}
	remote, _ := Build(s, false)
	if len(remote.Children) != 0 {
		t.Errorf("a remote surface shows %+v", remote.Children)
	}
}

func TestAWeightIsHeldToItsBounds(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Row","children":["a","b","c"]},`+
		`{"id":"a","component":"Text","text":"a","weight":-2},`+
		`{"id":"b","component":"Text","text":"b","weight":1e300},`+
		`{"id":"c","component":"Text","text":"c","weight":{"@path":"/w"}}`, `{"w":"wide"}`)
	root, _ := Build(s, false)
	for i, want := range []float32{0, MaxWeight, 0} {
		if got := root.Children[i].Weight; got != want {
			t.Errorf("child %d's weight = %v, want %v", i, got, want)
		}
	}
}

func TestNestedTemplatesStopAtMaxNodes(t *testing.T) {
	// 100 rows, each a template over the same 100 rows: 10,000 rows of
	// two nodes each, from a surface of a few KiB.
	rows := strings.Repeat(`1,`, 99) + "1"
	s := surfaceOf(t, a2ui.Remote,
		`{"id":"root","component":"List","children":{"componentId":"inner","path":"/r"}},`+
			`{"id":"inner","component":"Column","children":{"componentId":"cell","path":"/r"}},`+
			`{"id":"cell","component":"Text","text":"x"}`,
		fmt.Sprintf(`{"r":[%s]}`, rows))
	root, full := Build(s, false)
	if full {
		t.Fatal("Build says the tree is whole")
	}
	if n := count(root); n != MaxNodes {
		t.Errorf("%d nodes, want %d", n, MaxNodes)
	}
}

func count(n *Node) int {
	if n == nil {
		return 0
	}
	c := 1
	for _, ch := range n.Children {
		c += count(ch)
	}
	return c
}

// A key's action (mosey_keys, ui.md §12) resolves its context from the
// data that the user sees, in the root's scope, and names the root as
// its source, so it has the form of a Button's press.
func TestAKeyActionResolvesItsContextAtTheRootAndNamesTheRoot(t *testing.T) {
	line := `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `",` +
		`"components":[{"id":"root","component":"Text","text":"x"}],"dataModel":{"sel":"far"},` +
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+R":{"event":{"name":"refresh","context":{"host":{"@path":"/sel"},"n":1}}}}}}}}` + "\n"
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(7, m)
	if err != nil {
		t.Fatal(err)
	}
	a, err := KeyAction(s, s.Keys[0].Action, userenv.Locale{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Seq != 7 || a.Name != "refresh" || a.Source != "root" {
		t.Errorf("the action is %+v", a)
	}
	if got := string(a2ui.AppendValueJSON(nil, a.Context)); got != `{"host":"far","n":1}` {
		t.Errorf("context = %s", got)
	}
	if err := a.Check(); err != nil {
		t.Errorf("the action breaks a bound: %v", err)
	}
}

// A TextField's node has its label, its value from the data model, its
// variant and the path that it writes (ui.md §7); a literal value, or one
// that binds the whole data model, has no path, so the user cannot edit
// it.
func TestATextFieldBuildsWithItsLabelValueVariantAndPath(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c"]},`+
		`{"id":"a","component":"TextField","label":{"@path":"/l"},"value":{"@path":"/pass"},"variant":"obscured","weight":2},`+
		`{"id":"b","component":"TextField","label":"Name","value":"fixed"},`+
		`{"id":"c","component":"TextField","label":"All","value":{"@path":"/"}}`, `{"l":"Password","pass":"pw"}`)
	root, full := Build(s, false)
	if !full || root == nil || len(root.Children) != 3 {
		t.Fatalf("Build = %+v, %v", root, full)
	}
	a, b, c := root.Children[0], root.Children[1], root.Children[2]
	if a.Type != "TextField" || a.Text != "Password" || a.Value != "pw" || a.Variant != "obscured" || a.Weight != 2 || a.Path.String() != "/pass" {
		t.Errorf("the obscured field: %+v", a)
	}
	if b.Variant != "shortText" || b.Value != "fixed" || b.Path != nil {
		t.Errorf("the literal field: %+v", b)
	}
	if c.Path != nil {
		t.Errorf("a field over the whole data model has the path %v", c.Path)
	}
}

// A Card holds its one child, and a Divider its axis: horizontal unless
// it says vertical (A2UI's default).
func TestACardHoldsItsChildAndADividerItsAxis(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Card","child":"c"},`+
		`{"id":"c","component":"Column","children":["t","d","v"]},{"id":"t","component":"Text","text":"Plan"},`+
		`{"id":"d","component":"Divider"},{"id":"v","component":"Divider","axis":"vertical"}`, "")
	root, _ := Build(s, false)
	if root.Type != "Card" || len(root.Children) != 1 || root.Children[0].ID != "c" {
		t.Fatalf("root = %+v", root)
	}
	kids := root.Children[0].Children
	if len(kids) != 3 || kids[1].Axis != "horizontal" || kids[2].Axis != "vertical" {
		t.Errorf("the column's children = %+v", kids)
	}
	if parts := Parts(root, AllShown{}); len(parts) != 0 {
		t.Errorf("a Card and a Divider gave stops: %+v", parts)
	}
}

// A List's direction is vertical unless it says horizontal (A2UI's
// default).
func TestAListsDirectionIsItsAxis(t *testing.T) {
	for dir, want := range map[string]string{"": "vertical", `,"direction":"horizontal"`: "horizontal", `,"direction":"vertical"`: "vertical"} {
		s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"List","children":["t"]`+dir+`},{"id":"t","component":"Text","text":"a"}`, "")
		if root, _ := Build(s, false); root.Axis != want {
			t.Errorf("%q: the axis is %q", dir, root.Axis)
		}
	}
}

// B12: a Text's text is its Markdown, as runs, and its plain text is
// what a reader sees. A bound text reads its marks too. Link syntax stays
// as it is written.
func TestATextGivesItsRunsAndItsPlainText(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c"]},`+
		`{"id":"a","component":"Text","text":"run **make** with `+"`-j4`"+`"},`+
		`{"id":"b","component":"Text","text":{"@path":"/t"}},`+
		`{"id":"c","component":"Text","text":"[docs](https://e.com/_x_)"}`, `{"t":"_dim_"}`)
	root, _ := Build(s, false)
	k := root.Children
	want := []markdown.Run{{Text: "run "}, {Text: "make", Style: markdown.Bold}, {Text: " with "}, {Text: "-j4", Style: markdown.Code}}
	if fmt.Sprint(k[0].Runs) != fmt.Sprint(want) || k[0].Text != "run make with -j4" {
		t.Errorf("a: %q, %q", k[0].Runs, k[0].Text)
	}
	if fmt.Sprint(k[1].Runs) != fmt.Sprint([]markdown.Run{{Text: "dim", Style: markdown.Italic}}) || k[1].Text != "dim" {
		t.Errorf("b: %q, %q", k[1].Runs, k[1].Text)
	}
	if len(k[2].Runs) != 1 || k[2].Runs[0].Style != 0 || k[2].Text != "[docs](https://e.com/_x_)" {
		t.Errorf("c: %q, %q", k[2].Runs, k[2].Text)
	}
}

// B32: align is stretch unless it says otherwise, as in A2UI, on a Row,
// a Column and a List.
func TestAlignIsStretchUnlessItSaysOtherwise(t *testing.T) {
	for _, typ := range []string{"Column", "Row", "List"} {
		for al, want := range map[string]string{"": "stretch", `,"align":"start"`: "start", `,"align":"center"`: "center", `,"align":"end"`: "end", `,"align":"stretch"`: "stretch"} {
			s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"`+typ+`","children":["t"]`+al+`},{"id":"t","component":"Text","text":"a"}`, "")
			if root, _ := Build(s, false); root.Align != want {
				t.Errorf("%s %q: the alignment is %q", typ, al, root.Align)
			}
		}
	}
}

// An Icon's node holds its name, or its svgPath parsed; a bound value
// that is not a name of A2UI's list, or not a path that parses, gives
// neither, so the Icon draws nothing (ui.md §7).
// An Image's node holds its picture, checked to its header, its
// description, its variant and its fit; a header with no fit covers its
// box, as A2UI's guide draws it (ui.md §7).
func TestAnImagesNodeHoldsItsPictureAndHowItFits(t *testing.T) {
	const url = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAAAAABX3VL4AAAAE0lEQVR4nAAGAPn/AgAAAgAAAwAAGAAF6MrxMQAAAABJRU5ErkJggg=="
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Row","children":["a","b","c"]},`+
		`{"id":"a","component":"Image","url":"`+url+`"},`+
		`{"id":"b","component":"Image","url":"`+url+`","variant":"header"},`+
		`{"id":"c","component":"Image","url":"`+url+`","variant":"header","fit":"contain","description":{"@path":"/d"}}`,
		`{"d":"a grey square"}`)
	root, _ := Build(s, false)
	got := root.Children
	if len(got) != 3 {
		t.Fatalf("%d images", len(got))
	}
	for i, want := range []struct{ variant, fit, text string }{
		{"mediumFeature", "fill", ""}, {"header", "cover", ""}, {"header", "contain", "a grey square"},
	} {
		n := got[i]
		if n.Variant != want.variant || n.Fit != want.fit || n.Text != want.text {
			t.Errorf("image %d: %q %q %q, want %+v", i, n.Variant, n.Fit, n.Text, want)
		}
		if n.Image == nil || n.Image.Type != "image/png" || n.Image.Width != 2 || n.Image.Height != 2 {
			t.Errorf("image %d holds %+v", i, n.Image)
		}
	}
	if parts := Parts(root, AllShown{}); len(parts) != 0 {
		t.Errorf("an Image is a stop: %v", parts)
	}
}

func TestAnIconsNodeHoldsItsNameOrItsPath(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Row","children":["a","b","c","d","e","f","g"]},`+
		`{"id":"a","component":"Icon","name":"star"},{"id":"b","component":"Icon","name":{"@path":"/i"}},`+
		`{"id":"c","component":"Icon","name":{"@path":"/bad"}},{"id":"d","component":"Icon","name":{"svgPath":"M0 0h24v24z"}},`+
		`{"id":"e","component":"Icon","name":{"svgPath":{"@path":"/p"}}},{"id":"f","component":"Icon","name":{"svgPath":{"@path":"/bad"}}},`+
		`{"id":"g","component":"Icon","name":{"@path":"/n"}}`,
		`{"i":"visibility","bad":"rocket","p":"M1 1L2 2","n":7}`)
	root, _ := Build(s, false)
	got := root.Children
	if len(got) != 7 {
		t.Fatalf("%d icons", len(got))
	}
	for i, want := range []string{"star", "visibility", "", "", "", "", ""} {
		if got[i].Type != "Icon" || got[i].Icon != want {
			t.Errorf("icon %d = %q, want %q", i, got[i].Icon, want)
		}
	}
	if len(got[3].Shape) != 4 || len(got[4].Shape) != 2 {
		t.Errorf("the paths are %v and %v", got[3].Shape, got[4].Shape)
	}
	for _, i := range []int{0, 1, 2, 5, 6} {
		if got[i].Shape != nil {
			t.Errorf("icon %d has the shape %v", i, got[i].Shape)
		}
	}
	if parts := Parts(root, AllShown{}); len(parts) != 0 {
		t.Errorf("an Icon is a stop: %v", parts)
	}
}

// A CheckBox holds its label, its state and the path that it writes. A
// value is coerced as A2UI's DynamicBoolean is, so a string that is not
// "true" is clear, and a call gives its result; a literal or a call has
// no path, so the user cannot change it [A2UI CheckBox].
func TestACheckBoxBuildsWithItsLabelStateAndPath(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c","d","l"]},`+
		`{"id":"a","component":"CheckBox","label":"I agree","value":{"@path":"/agree"}},`+
		`{"id":"b","component":"CheckBox","label":{"@path":"/name"},"value":{"@path":"/name"}},`+
		`{"id":"c","component":"CheckBox","label":"fixed","value":true},`+
		`{"id":"d","component":"CheckBox","label":"call","value":{"@call":"not","args":{"value":false}}},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},`+
		`{"id":"r","component":"CheckBox","label":"row","value":{"@path":"on"}}`,
		`{"agree":true,"name":"News","rows":[{"on":false},{"on":true}]}`)
	root, _ := Build(s, false)
	k := root.Children
	if k[0].Text != "I agree" || !k[0].Checked || k[0].Path.String() != "/agree" {
		t.Errorf("a = %+v", k[0])
	}
	if k[1].Text != "News" || k[1].Checked || k[1].Path.String() != "/name" {
		t.Errorf("a CheckBox bound to a string = %+v", k[1])
	}
	if !k[2].Checked || k[2].Path != nil || !k[3].Checked || k[3].Path != nil {
		t.Errorf("a literal = %+v, a call = %+v", k[2], k[3])
	}
	rows := k[4].Children
	if len(rows) != 2 || rows[0].Checked || !rows[1].Checked || rows[1].Path.String() != "/rows/1/on" {
		t.Errorf("the rows = %+v", rows)
	}
}

// A Slider holds its label, range, steps and path, and its value held to
// its range: a value that is no number is its min, and min is 0 when it
// is absent [A2UI Slider].
func TestASliderBuildsWithItsValueHeldToItsRange(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b","c"]},`+
		`{"id":"a","component":"Slider","label":"Volume","value":{"@path":"/v"},"max":10,"steps":5},`+
		`{"id":"b","component":"Slider","value":{"@path":"/name"},"min":2,"max":4},`+
		`{"id":"c","component":"Slider","value":-9,"max":1,"min":-1}`,
		`{"v":30,"name":"x"}`)
	root, _ := Build(s, false)
	k := root.Children
	if k[0].Text != "Volume" || k[0].Min != 0 || k[0].Max != 10 || k[0].Steps != 5 || k[0].Number != 10 || k[0].Path.String() != "/v" {
		t.Errorf("a = %+v", k[0])
	}
	if k[1].Number != 2 || k[1].Steps != 0 || k[2].Number != -1 || k[2].Path != nil {
		t.Errorf("b = %+v, c = %+v", k[1], k[2])
	}
}

// A ChoicePicker holds its label, enums, filterable, path and options,
// each with its label resolved and chosen when the value holds its
// value. A value that is no list of strings chooses none [A2UI
// ChoicePicker].
func TestAChoicePickerBuildsWithItsOptionsAndWhatIsChosen(t *testing.T) {
	s := surfaceOf(t, a2ui.Remote, `{"id":"root","component":"Column","children":["a","b"]},`+
		`{"id":"a","component":"ChoicePicker","label":"Colour","options":[{"label":"Red","value":"r"},{"label":{"@path":"/g"},"value":"g"}],`+
		`"value":{"@path":"/c"},"variant":"multipleSelection","displayStyle":"chips","filterable":true},`+
		`{"id":"b","component":"ChoicePicker","options":[{"label":"x","value":"x"}],"value":{"@path":"/g"}}`,
		`{"c":["g","z"],"g":"Green"}`)
	root, _ := Build(s, false)
	a, b := root.Children[0], root.Children[1]
	want := []Option{{Label: "Red", Value: "r"}, {Label: "Green", Value: "g", Chosen: true}}
	if a.Text != "Colour" || a.Variant != "multipleSelection" || a.Style != "chips" || !a.Filterable ||
		a.Path.String() != "/c" || !slices.Equal(a.Options, want) {
		t.Errorf("a = %+v", a)
	}
	if b.Variant != "mutuallyExclusive" || b.Style != "checkbox" || b.Filterable || b.Options[0].Chosen {
		t.Errorf("b = %+v", b)
	}
}
