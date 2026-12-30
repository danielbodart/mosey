package view

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/datetime"
	"github.com/danielbodart/mosey/internal/userenv"
)

// FuzzBuild holds Build to its invariants on any surface that the checks
// of ui.md §5.3 and §4.4 accept: the lines of a createSurface and its
// updates, as an owner sends them. Every surface from the wire is such a
// surface (FuzzDecode in ui/a2ui holds each readable one to the JSON
// checks), so this reaches what a hostile owner can make the renderer
// read. Build never panics, makes at most MaxNodes nodes, says that the
// tree is whole only when it stopped nowhere, gives each node a key of
// its own, keeps every weight in its bounds, shows no Terminal or
// Surfaces in a remote surface, gives each action the surface's seq and
// an object as its context, or in the functionCall form no event and no
// URL from a call that fails, does the same each time, and never changes
// the surface. KeyAction and KeyCall do the same for each mosey_keys
// binding.
// Parts and Select hold to checkStops.
func FuzzBuild(f *testing.F) {
	f.Add([]byte(createLine(hostsList, `{"hosts":[{"name":"localhost"},{"name":"dan-mac"}]}`)))
	f.Add([]byte(createLine(`{"id":"root","component":"List","children":{"componentId":"inner","path":"/r"}},`+
		`{"id":"inner","component":"Column","children":{"componentId":"cell","path":"/r"}},`+
		`{"id":"cell","component":"Text","text":{"@path":"/r/0"}}`, `{"r":[1,2,3]}`)))
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["a"],"justify":"spaceBetween"},{"id":"a","component":"Text","text":"a","weight":{"@path":"/w"}}`, `{"w":2}`) +
		`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/w","value":-1}}` + "\n"))
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["t"]},{"id":"t","component":"Terminal"}`, "")))
	f.Add([]byte(strings.Replace(createLine(hostsList, `{"sel":{"a":[1]}}`), `"components"`,
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+R":{"event":{"name":"refresh","context":{"s":{"@path":"/sel"}}}}}}},"components"`, 1)))
	// A Card round a Column with Dividers on both axes (stage 3 step 1).
	f.Add([]byte(createLine(`{"id":"root","component":"Card","child":"c"},{"id":"c","component":"Column","children":["d","r"]},`+
		`{"id":"d","component":"Divider"},{"id":"r","component":"Row","children":["v"]},{"id":"v","component":"Divider","axis":"vertical"}`, "")))
	// A horizontal List and the later justify values (stage 3 step 3).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["r","l"],"justify":"spaceEvenly"},`+
		`{"id":"r","component":"Row","children":["a"],"justify":"stretch"},{"id":"a","component":"Button","child":"t","action":{"event":{"name":"go"}}},`+
		`{"id":"t","component":"Text","text":"go"},{"id":"l","component":"List","children":{"componentId":"b","path":"/r"},"direction":"horizontal"},`+
		`{"id":"b","component":"Button","child":"x","action":{"event":{"name":"pick","context":{"v":{"@path":"v"}}}}},{"id":"x","component":"Text","text":{"@path":"v"}}`,
		`{"r":[{"v":1},{"v":2}]}`)))
	// Checks on a TextField and a Button, and calls in a context and in
	// a template row (step 16: B9, B24, B27).
	f.Add([]byte(createLine(`{"id":"root","component":"List","children":{"componentId":"b","path":"/r"}},`+
		`{"id":"b","component":"Button","child":"f","action":{"event":{"name":"pick","context":{"s":{"@call":"formatString","args":{"value":"${v} ${@index(offset: 1)}"}},"i":{"@call":"@index"}}}},`+
		`"@checks":[{"condition":{"@call":"regex","args":{"value":{"@path":"v"},"pattern":"^[a-z]+$"}},"message":"no"}]},`+
		`{"id":"f","component":"TextField","label":"V","value":{"@path":"v"},"@checks":[{"condition":{"@call":"required","args":{"value":{"@path":"v"}}}}]}`,
		`{"r":[{"v":"a"},{"v":""},{"v":"B"}]}`)))
	// Buttons and a key whose actions call openUrl, with a literal url,
	// a bound one in a row, one that a call makes and one that is no
	// string, and a call that gives a value (stage 3 step 18).
	f.Add([]byte(strings.Replace(createLine(`{"id":"root","component":"Column","children":["a","l","c","d"]},`+
		`{"id":"a","component":"Button","child":"at","action":{"functionCall":{"@call":"openUrl","args":{"url":"https://example.com/"}}}},{"id":"at","component":"Text","text":"a"},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},`+
		`{"id":"r","component":"Button","child":"rt","action":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"u"}}}}},{"id":"rt","component":"Text","text":{"@path":"u"}},`+
		`{"id":"c","component":"Button","child":"ct","action":{"functionCall":{"@call":"openUrl","args":{"url":{"@call":"formatString","args":{"value":"https://e.example/${/rows/0/u}"}}}}}},{"id":"ct","component":"Text","text":"c"},`+
		`{"id":"d","component":"Button","child":"dt","action":{"functionCall":{"@call":"required","args":{"value":{"@path":"/n"}}}}},{"id":"dt","component":"Text","text":"d"}`,
		`{"rows":[{"u":"https://r.example/"},{"u":7}],"n":1}`), `"components"`,
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+O":{"functionCall":{"@call":"openUrl","args":{"url":{"@path":"/rows/1/u"}}}}}}},"components"`, 1)))
	// Each align on a Row, a Column and a List (stage 3 step 3).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["r","l"],"align":"center"},{"id":"r","component":"Row","children":["a"],"align":"end"},`+
		`{"id":"a","component":"Text","text":"a"},{"id":"l","component":"List","children":["b"],"align":"start"},{"id":"b","component":"Text","text":"b"}`, "")))
	// A Text with marks, and one that binds its Markdown (stage 3 step 2).
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["a","b"]},{"id":"a","component":"Text","text":"**b** *i* `+"`c`"+`"},`+
		`{"id":"b","component":"Text","text":{"@path":"/m"},"variant":"chip"}`, `{"m":"[l](u) _x_"}`)))
	// Each form of an Icon's name, with bound values that are and are not
	// a name or a path (stage 3 step 4).
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["a","b","c","d"]},{"id":"a","component":"Icon","name":"star"},`+
		`{"id":"b","component":"Icon","name":{"@path":"/i"}},{"id":"c","component":"Icon","name":{"svgPath":"M0 0h24v24z"}},`+
		`{"id":"d","component":"Icon","name":{"svgPath":{"@path":"/p"}}}`, `{"i":"rocket","p":"M0 0a1 1 0 1 1 2 0"}`)))
	// An Image of each variant that changes its fit.
	f.Add([]byte(createLine(`{"id":"root","component":"Row","children":["a","b"]},`+
		`{"id":"a","component":"Image","url":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAAAAABX3VL4AAAAE0lEQVR4nAAGAPn/AgAAAgAAAwAAGAAF6MrxMQAAAABJRU5ErkJggg==","variant":"header"},`+
		`{"id":"b","component":"Image","url":"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAAAAABX3VL4AAAAE0lEQVR4nAAGAPn/AgAAAgAAAwAAGAAF6MrxMQAAAABJRU5ErkJggg==","fit":"none","description":{"@path":"/d"}}`, `{"d":"a square"}`)))
	// CheckBoxes: bound, in a List's rows, literal, and a bound value
	// that is no boolean (stage 3 step 6).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","l","c"]},`+
		`{"id":"a","component":"CheckBox","label":"I agree","value":{"@path":"/a"}},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},`+
		`{"id":"r","component":"CheckBox","label":{"@path":"name"},"value":{"@path":"on"}},`+
		`{"id":"c","component":"CheckBox","label":"x","value":true}`, `{"a":"yes","rows":[{"name":"n","on":true},{"on":1}]}`)))
	// Sliders: bound, with steps, a literal value outside its range, a
	// max below its min, and a range wider than a float64 holds (stage 3
	// step 7).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","c","d"]},`+
		`{"id":"a","component":"Slider","label":"Volume","value":{"@path":"/v"},"max":10,"steps":5},`+
		`{"id":"b","component":"Slider","value":99,"max":1,"min":-1},`+
		`{"id":"c","component":"Slider","value":{"@path":"/v"},"max":-5,"min":5},`+
		`{"id":"d","component":"Slider","value":{"@path":"/w"},"max":1e308,"min":-1e308,"steps":3}`, `{"v":3.3,"w":1e308}`)))
	// ChoicePickers: radio rows, filterable chips, a bound value that
	// holds a value of no option, and one in a List (stage 3 step 8).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","l"]},`+
		`{"id":"a","component":"ChoicePicker","label":"Size","options":[{"label":"Small","value":"s"},{"label":"Medium","value":"m"}],"value":{"@path":"/s"}},`+
		`{"id":"b","component":"ChoicePicker","options":[{"label":"Red","value":"r"},{"label":{"@path":"/g"},"value":"g"},{"label":"Blue","value":"r"}],`+
		`"value":["r","z"],"variant":"multipleSelection","displayStyle":"chips","filterable":true},`+
		`{"id":"l","component":"List","children":["c","x"]},{"id":"c","component":"ChoicePicker","options":[{"label":"One","value":"1"}],"value":["1"]},{"id":"x","component":"Button","child":"t","action":{"event":{"name":"go"}}},{"id":"t","component":"Text","text":"Go"}`,
		`{"s":["m","q"],"g":"Green"}`)))
	// Tabs: a literal and a bound title, a Button in the second tab, and
	// a Tabs in a List's row (stage 3 step 9).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","l"]},`+
		`{"id":"a","component":"Tabs","tabs":[{"title":"One","child":"t1"},{"title":{"@path":"/t"},"child":"b"}]},`+
		`{"id":"t1","component":"Text","text":"first"},{"id":"b","component":"Button","child":"bt","action":{"event":{"name":"go"}}},{"id":"bt","component":"Text","text":"Go"},`+
		`{"id":"l","component":"List","children":["c"]},{"id":"c","component":"Tabs","tabs":[{"title":"X","child":"x"}]},{"id":"x","component":"CheckBox","label":"x","value":true}`,
		`{"t":"Two"}`)))
	// Modals: a Button trigger, a Text trigger, a Modal in another's
	// content, and a Modal in a List's row (stage 3 step 10).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["m","l"]},`+
		`{"id":"m","component":"Modal","trigger":"b","content":"c"},{"id":"b","component":"Button","child":"bt","action":{"event":{"name":"open"}}},{"id":"bt","component":"Text","text":"Open"},`+
		`{"id":"c","component":"Column","children":["f","n"]},{"id":"f","component":"TextField","label":"Name","value":{"@path":"/n"}},`+
		`{"id":"n","component":"Modal","trigger":"nt","content":"nc"},{"id":"nt","component":"Text","text":"More"},{"id":"nc","component":"CheckBox","label":"x","value":true},`+
		`{"id":"l","component":"List","children":["lm"]},{"id":"lm","component":"Modal","trigger":"lt","content":"lc"},{"id":"lt","component":"Text","text":"row"},{"id":"lc","component":"Text","text":"in"}`,
		`{"n":"a"}`)))
	// A number field and a longText field, with values of the data
	// model that are a number, no number and lines (stage 3 step 11).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["n","m","t"]},`+
		`{"id":"n","component":"TextField","label":"Count","value":{"@path":"/n"},"variant":"number"},`+
		`{"id":"m","component":"TextField","label":"Price","value":{"@path":"/m"},"variant":"number"},`+
		`{"id":"t","component":"TextField","label":"Notes","value":{"@path":"/t"},"variant":"longText"}`,
		`{"n":7,"m":"1.","t":"one\ntwo\tthree"}`)))
	// DateTimeInputs: a date and time with a zone and bounds, a time
	// alone, a date with a value that is no date, and a min after its
	// max (stage 3 step 12).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","c"]},`+
		`{"id":"a","component":"DateTimeInput","label":"When","value":{"@path":"/w"},"enableDate":true,"enableTime":true,"min":"2026-01-01","max":{"@path":"/m"}},`+
		`{"id":"b","component":"DateTimeInput","value":{"@path":"/t"},"enableTime":true,"min":"09:00:00Z"},`+
		`{"id":"c","component":"DateTimeInput","value":"soon","min":"2027-01-01","max":"2026-01-01"}`,
		`{"w":"2026-12-29T14:30:00+01:00","m":"x","t":"23:59:60"}`)))
	// ProgressBars: bound to a number, to a string and to nothing,
	// indeterminate, a literal value outside 0 to 1, and one in a List's
	// rows (stage 3 step 13).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","c","d","l"]},`+
		`{"id":"a","component":"ProgressBar","value":{"@path":"/p"}},`+
		`{"id":"b","component":"ProgressBar","value":{"@path":"/s"},"variant":"indeterminate"},`+
		`{"id":"c","component":"ProgressBar","value":-1e308},{"id":"d","component":"ProgressBar","value":{"@path":"/none"}},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},{"id":"r","component":"ProgressBar","value":{"@path":"done"}}`,
		`{"p":0.5,"s":"half","rows":[{"done":2},{"done":0.1},{}]}`)))
	// ColorPickers: bound to a colour, to a value that is none and to a
	// number, a literal in upper case, and in a List's rows (stage 3
	// step 14).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","c","d","l"]},`+
		`{"id":"a","component":"ColorPicker","label":"Accent","value":{"@path":"/c"}},`+
		`{"id":"b","component":"ColorPicker","value":{"@path":"/x"}},{"id":"c","component":"ColorPicker","value":{"@path":"/n"}},`+
		`{"id":"d","component":"ColorPicker","value":"#ABCDEF","label":{"@path":"/c"}},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},{"id":"r","component":"ColorPicker","value":{"@path":"c"}}`,
		`{"c":"#5fe3b8","x":"red","n":3,"rows":[{"c":"#000000"},{"c":"#FFFFFF"},{}]}`)))
	// Fields in a List's rows (B35): a TextField in each row of a
	// template, a Column of two fields in one row, a DateTimeInput row,
	// a longText row, a ColorPicker row, and a List of fields in a
	// Modal, where Escape in a field must not close the Modal.
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["l","k","m"]},`+
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}},{"id":"r","component":"TextField","label":{"@path":"n"},"value":{"@path":"v"}},`+
		`{"id":"k","component":"List","children":["two","d","lt","cp","b"]},{"id":"two","component":"Column","children":["f1","f2"]},`+
		`{"id":"f1","component":"TextField","label":"First","value":{"@path":"/a"}},{"id":"f2","component":"TextField","label":"Second","value":{"@path":"/b"}},`+
		`{"id":"d","component":"DateTimeInput","value":{"@path":"/d"},"enableTime":true},{"id":"lt","component":"TextField","value":{"@path":"/t"},"variant":"longText"},`+
		`{"id":"cp","component":"ColorPicker","value":{"@path":"/c"}},{"id":"b","component":"Button","child":"bt","action":{"event":{"name":"go","context":{"a":{"@path":"/a"}}}}},{"id":"bt","component":"Text","text":"Go"},`+
		`{"id":"m","component":"Modal","trigger":"mt","content":"ml"},{"id":"mt","component":"Text","text":"Edit"},{"id":"ml","component":"List","children":["mf"]},{"id":"mf","component":"TextField","value":{"@path":"/m"}}`,
		`{"rows":[{"n":"a","v":"1"},{"n":"b","v":"2"},{"n":"c"}],"a":"x","b":"y","d":"2026-12-29T10:00:00","t":"one\ntwo","c":"#123456","m":"z"}`)))
	// FileChoosers: bound and multiple, save with a bound directory, a
	// directory one, and one in a List's row (stage 3 step 15).
	f.Add([]byte(createLine(`{"id":"root","component":"Column","children":["a","b","c","l"]},`+
		`{"id":"a","component":"FileChooser","directory":"/home/","entries":[{"label":"..","value":"/"},{"label":"a","value":"/home/a"},{"label":{"@path":"/n"},"value":"/home/b/"}],`+
		`"action":{"event":{"name":"open","context":{"f":{"@path":"/f"}}}},"value":{"@path":"/f"},"multiple":true},`+
		`{"id":"b","component":"FileChooser","directory":{"@path":"/d"},"entries":[{"label":"x","value":"/srv/x"}],"action":{"event":{"name":"s"}},"value":{"@path":"/g"},"mode":"save"},`+
		`{"id":"c","component":"FileChooser","directory":"/","entries":[{"label":"etc","value":"/etc/"},{"label":"f","value":"/f"}],"action":{"event":{"name":"d"}},"mode":"directory","value":["/etc/"]},`+
		`{"id":"l","component":"List","children":["e"]},{"id":"e","component":"FileChooser","directory":"/","entries":[],"action":{"event":{"name":"e"}}}`,
		`{"f":["/home/a","",7,"/home/a"],"n":"bee","d":"/srv","g":["/srv/x"]}`)))
	f.Fuzz(func(t *testing.T, in []byte) {
		for _, scope := range []a2ui.Scope{a2ui.Remote, a2ui.Local} {
			s := surfaceFrom(in, scope)
			if s == nil {
				continue
			}
			// A second surface from the same lines shares no memory with
			// s, so a change that Build makes anywhere in s shows.
			before := surfaceFrom(in, scope)
			local := scope == a2ui.Local
			root, full := Build(s, local)
			if !s.Equal(before) {
				t.Fatal("Build changed the surface")
			}
			again, full2 := Build(s, local)
			if full != full2 || !reflect.DeepEqual(root, again) {
				t.Fatal("two builds of one surface differ")
			}
			n, keys := 0, map[uint64]bool{}
			var walk func(*Node)
			walk = func(x *Node) {
				n++
				if keys[x.Key] {
					t.Fatalf("two nodes share the key %x", x.Key)
				}
				keys[x.Key] = true
				if x.Weight < 0 || x.Weight > MaxWeight || x.Weight != x.Weight {
					t.Fatalf("weight %v", x.Weight)
				}
				if !local && (x.Type == "Terminal" || x.Type == "Surfaces") {
					t.Fatalf("a remote surface shows a %s", x.Type)
				}
				if (x.Type == "Column" || x.Type == "Row" || x.Type == "List") && !slices.Contains([]string{"stretch", "start", "center", "end"}, x.Align) {
					t.Fatalf("a %s aligns %q", x.Type, x.Align)
				}
				if x.Type == "Image" && (x.Image == nil || x.Image.Width*x.Image.Height > a2ui.MaxImagePixels ||
					!slices.Contains([]string{"fill", "contain", "cover", "none", "scaleDown"}, x.Fit)) {
					t.Fatalf("an Image of %+v that fits %q", x.Image, x.Fit)
				}
				if x.Icon != "" && (x.Shape != nil || !slices.Contains(a2ui.IconNames, x.Icon)) {
					t.Fatalf("an Icon %q with the shape %v", x.Icon, x.Shape)
				}
				if x.Type == "ProgressBar" && (!(x.Number >= 0 && x.Number <= 1) || x.Variant != "determinate" && x.Variant != "indeterminate") {
					t.Fatalf("a ProgressBar of %v, %q", x.Number, x.Variant)
				}
				if x.Path != nil && (len(x.Path) == 0 || !inputKinds[x.Type] && x.File == NoFile) || x.Checked && x.Type != "CheckBox" && x.File != FileEntry {
					t.Fatalf("a %s with the path %v, checked %v", x.Type, x.Path, x.Checked)
				}
				if len(x.Options) > 0 && x.Type != "ChoicePicker" && x.Type != "FileChooser" || len(x.Options) > a2ui.MaxOptions {
					t.Fatalf("a %s with %d options", x.Type, len(x.Options))
				}
				if x.Type == "ChoicePicker" {
					checkChoices(t, x)
				}
				if x.Type == "DateTimeInput" {
					checkDate(t, x)
				}
				if x.Type == "FileChooser" {
					checkFiles(t, x, s.Seq)
				} else if x.File != NoFile && x.Picker == 0 {
					t.Fatalf("a %s is part %d of no chooser", x.Type, x.File)
				}
				if x.Type == "ColorPicker" {
					checkColour(t, x)
				} else if x.Part != NoPart && x.Picker == 0 {
					t.Fatalf("a %s is part %d of no picker", x.Type, x.Part)
				}
				if x.Type == "Modal" && len(x.Children) > 2 {
					t.Fatalf("a Modal with %d children", len(x.Children))
				}
				if x.Type == "Tabs" && len(x.Titles) != len(x.Children) || x.Type != "Tabs" && x.Titles != nil || len(x.Titles) > a2ui.MaxTabs {
					t.Fatalf("a %s with %d titles and %d children", x.Type, len(x.Titles), len(x.Children))
				}
				if lo, hi := SliderRange(x); x.Type == "Slider" && !(x.Number >= lo && x.Number <= hi) {
					t.Fatalf("a Slider's value %v outside [%v, %v]", x.Number, lo, hi)
				}
				if x.Type == "Text" && x.Text != markdown.Plain(x.Runs) {
					t.Fatalf("a Text's plain text %q is not its runs' %q", x.Text, x.Runs)
				}
				// A Button in the functionCall form sends no event, and
				// a call that fails opens nothing (step 18).
				switch {
				case x.Type == "Button" && x.Local:
					if x.Action.Name != "" || x.Action.Context.Kind != a2ui.Null || x.ActionErr != nil && x.OpenURL != "" {
						t.Fatalf("a local press %+v opens %q (%v)", x.Action, x.OpenURL, x.ActionErr)
					}
				case x.Type == "Button" && (x.Action.Seq != s.Seq || x.Action.Context.Kind != a2ui.Object || x.OpenURL != ""):
					t.Fatalf("action %+v", x.Action)
				}
				for _, c := range x.Children {
					walk(c)
				}
			}
			if root != nil {
				walk(root)
			}
			if n > MaxNodes || !full && n != MaxNodes {
				t.Fatalf("%d nodes, full=%v", n, full)
			}
			checkStops(t, root, AllShown{})
			checkStops(t, root, filtered("e"))
			checkStops(t, root, lastTab{})
			checkStops(t, root, closedModals{})
			for _, k := range s.Keys {
				if k.Action.Call != nil {
					// A key in the functionCall form gives no event, and
					// a call that fails opens nothing (step 18).
					open, err := KeyCall(s, k.Action, userenv.Locale{})
					if a, aerr := KeyAction(s, k.Action, userenv.Locale{}); aerr == nil || a.Context.Kind == a2ui.Object || err != nil && open != "" {
						t.Fatalf("the key %s gives %+v and opens %q (%v)", k.Key, a, open, err)
					}
					continue
				}
				// A key whose context call fails gives no context: the
				// press sends nothing (B24).
				a, err := KeyAction(s, k.Action, userenv.Locale{})
				if a.Seq != s.Seq || a.Name != k.Action.Name || a.Source != KeySource || (err == nil) != (a.Context.Kind == a2ui.Object) {
					t.Fatalf("the key %s gives %+v", k.Key, a)
				}
			}
			if !s.Equal(before) {
				t.Fatal("KeyAction changed the surface")
			}
		}
	})
}

// checkFiles holds the FileChooser x of the surface seq to its
// invariants: its parts are the directory's Text, the List, the name
// field in mode save and the confirm Button, in order, fewer only when
// MaxNodes cut them; each row is a directory's, whose press is navigate
// with its path, or a file's, with no event, and only in a mode that
// shows files; every path that a press writes is one that
// fieldedit.SetPaths takes; and every name that the name field can hold
// writes a path or nothing.
func checkFiles(t *testing.T, x *Node, seq uint64) {
	t.Helper()
	if !slices.Contains([]string{"open", "save", "directory"}, x.Variant) || x.Multiple && x.Variant != "open" {
		t.Fatalf("a FileChooser of mode %q, multiple %v", x.Variant, x.Multiple)
	}
	want := []FilePart{FileDirectory, FileList, FileConfirm}
	if x.Variant == "save" {
		want = []FilePart{FileDirectory, FileList, FileName, FileConfirm}
	}
	if len(x.Children) > len(want) {
		t.Fatalf("a FileChooser with %d parts", len(x.Children))
	}
	var chosen []string
	for _, o := range x.Options {
		if !a2ui.IsFilePath(o.Value) || x.Variant == "directory" && !IsDirEntry(o.Value) {
			t.Fatalf("an entry %q in mode %s", o.Value, x.Variant)
		}
		if o.Chosen {
			chosen = append(chosen, o.Value)
		}
	}
	for i, k := range x.Children {
		if k.File != want[i] || k.Picker != x.Key || k.ID != x.ID {
			t.Fatalf("part %d is %+v", i, k)
		}
	}
	if len(x.Children) < 2 {
		return
	}
	rows := x.Children[1].Children
	if len(rows) > len(x.Options) || len(x.Children) > 2 && len(rows) != len(x.Options) {
		t.Fatalf("%d rows of %d entries", len(rows), len(x.Options))
	}
	for i, r := range rows {
		o := x.Options[i]
		if r.Value != o.Value || !slices.Equal(r.Path, x.Path) || r.Checked != (o.Chosen && r.File == FileEntry) {
			t.Fatalf("row %d is %+v for %+v", i, r, o)
		}
		switch r.File {
		case FileDir:
			if !IsDirEntry(o.Value) || r.Action.Name != NavigateEvent || r.Action.Seq != seq || r.Action.Source != x.ID ||
				!r.Action.Context.Equal(a2ui.ObjectOf(a2ui.M(NavigatePath, a2ui.StringValue(o.Value)))) {
				t.Fatalf("a directory's row %+v", r)
			}
		case FileEntry:
			if IsDirEntry(o.Value) || r.Action.Name != "" {
				t.Fatalf("a file's row %+v", r)
			}
		default:
			t.Fatalf("row %d is part %d", i, r.File)
		}
		for _, now := range [][]string{nil, chosen, {"/x/name"}, {o.Value}} {
			if got, ok := FileChoose(x, now, r); ok && !pathsTaken(got) {
				t.Fatalf("a press on %q from %q writes %q", o.Value, now, got)
			}
		}
	}
	for _, name := range []string{"", "a", "..", NameOf(x.Directory), strings.Repeat("n", a2ui.MaxFileName)} {
		if got, ok := SaveValue(x.Directory, name); ok && (!pathsTaken(got) || name != "" && len(got) != 1) {
			t.Fatalf("the name %q in %q writes %q", name, x.Directory, got)
		}
	}
}

// pathsTaken says whether fieldedit.SetPaths takes ps: each a path, none
// twice, at most a2ui.MaxOptions.
func pathsTaken(ps []string) bool {
	if ps == nil || len(ps) > a2ui.MaxOptions {
		return false
	}
	for i, p := range ps {
		if !a2ui.IsFilePath(p) || slices.Contains(ps[:i], p) {
			return false
		}
	}
	return true
}

// checkColour holds the ColorPicker x to its invariants: its parts are
// L, C, h and the hex field, in order, fewer only when MaxNodes cut
// them, each with the picker's id, path and colour; the hex field shows
// the value as it is; and a move of each slider to any place gives a
// colour in the gamut that writes as "#rrggbb" in lower case and that
// Keep then shows.
func checkColour(t *testing.T, x *Node) {
	t.Helper()
	o, ok := ColourOf(x)
	if x.Colour != o || !ok && o != (oklch.OKLCH{}) {
		t.Fatalf("the picker of %q shows %+v", x.Value, x.Colour)
	}
	if len(x.Children) > 4 {
		t.Fatalf("a ColorPicker with %d parts", len(x.Children))
	}
	for i, k := range x.Children {
		want := []string{"Slider", "Slider", "Slider", "TextField"}[i]
		if k.Type != want || k.Part != ColourPart(i+1) || k.Picker != x.Key || k.ID != x.ID || !slices.Equal(k.Path, x.Path) || k.Colour != o || len(k.Children) > 0 {
			t.Fatalf("part %d is %+v", i, k)
		}
		if k.Type == "TextField" && k.Value != x.Value {
			t.Fatalf("the hex field shows %q of %q", k.Value, x.Value)
		}
		if k.Type != "Slider" {
			continue
		}
		for _, f := range []float64{0, 0.37, 1} {
			m := SetChannel(o, k.Part, SliderAt(k, f))
			hex := ColourHex(m)
			if !a2ui.IsColour(hex) || hex != strings.ToLower(hex) {
				t.Fatalf("a move writes %q", hex)
			}
			y := *x
			y.Value = hex
			y.Children = nil
			if !Keep(&y, m) {
				t.Fatalf("%+v does not draw as %s", m, hex)
			}
		}
	}
}

// checkDate holds the DateTimeInput x to its invariants: it has a part;
// each key on each segment, typed or spun from its draft, gives a draft
// that reads back from its bytes; and whatever it writes is "" or a
// value that datetime.Parse reads.
func checkDate(t *testing.T, x *Node) {
	if !x.HasDate && !x.HasTime {
		t.Fatal("a DateTimeInput with no part")
	}
	d := DraftOf(x, nil, false)
	drafts := []Draft{d}
	for i := range Segments(x) {
		for _, c := range []byte("09-T x") {
			e, at, _ := DateType(x, d, i, c)
			if at < 0 || at >= len(Segments(x)) {
				t.Fatalf("typing %q at %d moves to %d", c, i, at)
			}
			drafts = append(drafts, e)
		}
		e, _ := DateErase(x, d, i)
		drafts = append(drafts, e, DateSpin(x, d, i, 1, Today{Year: 2026, Month: 2, Day: 29}), DateSpin(x, d, i, -1, Today{}))
	}
	drafts = append(drafts, DateShift(x, d, 1, Today{Year: 9999, Month: 12, Day: 1}), DatePick(x, d, 2026, 2, 28))
	for _, e := range drafts {
		if again := DraftOf(x, e.Bytes(x), true); again != e {
			t.Fatalf("the draft %q reads back as %q", e.Bytes(x), again.Bytes(x))
		}
		if v, ok := DateWrite(x, e); ok && v != "" && !datetime.Valid(v) {
			t.Fatalf("the draft %q writes %q", e.Bytes(x), v)
		}
		DateShown(x, e, true)
	}
}

// checkChoices holds Choose to its invariant on the ChoicePicker x: from
// any list, choosing any option gives only values of x's options, each
// once, and one value at most when x is mutually exclusive, so that
// fieldedit.SetChoices always takes it.
func checkChoices(t *testing.T, x *Node) {
	t.Helper()
	values := OptionValues(x)
	nows := [][]string{nil, values, {"", "x", "x"}}
	if len(values) > 0 {
		nows = append(nows, []string{values[0], values[0], values[len(values)-1]})
	}
	for _, now := range nows {
		for i := -1; i <= len(x.Options); i++ {
			got := Choose(x, now, i)
			if x.Variant != "multipleSelection" && len(got) > 1 {
				t.Fatalf("a %s picker holds %v", x.Variant, got)
			}
			for j, v := range got {
				if !slices.Contains(values, v) || slices.Contains(got[:j], v) {
					t.Fatalf("choosing %d from %v gives %v, not of %v", i, now, got, values)
				}
			}
		}
	}
}

// stopKeys are the keys that Select reads, and some that it does not.
var stopKeys = []string{"Tab", "Shift+Tab", "Enter", "Space", "ArrowUp", "ArrowDown",
	"ArrowLeft", "ArrowRight", "Shift+ArrowLeft", "Shift+ArrowRight",
	"Home", "End", "PageUp", "PageDown", "Escape", "a", ""}

// inputKinds are the kinds of node that write to a path.
var inputKinds = map[string]bool{"TextField": true, "CheckBox": true, "Slider": true, "ChoicePicker": true, "DateTimeInput": true, "ColorPicker": true,
	"FileChooser": true}

// stopKinds are the kinds of node that a stop is on (ui.md §12).
var stopKinds = map[string]bool{"Button": true, "TextField": true, "CheckBox": true, "Slider": true, "ChoicePicker": true, "DateTimeInput": true, "Tabs": true, "Modal": true}

// closedModals is the renderer's state in which every Modal is closed,
// and every other child shows.
type closedModals struct{}

func (closedModals) Shows(n *Node, i int) bool { return n.Type != "Modal" || i == 0 }

// under is each node of the tree from n.
func under(n *Node) map[*Node]bool {
	in := map[*Node]bool{}
	var walk func(*Node)
	walk = func(x *Node) {
		in[x] = true
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(n)
	return in
}

// lastTab is the renderer's state in which each Tabs shows its last tab.
type lastTab struct{}

func (lastTab) Shows(n *Node, i int) bool { return n.Type != "Tabs" || i == len(n.Children)-1 }

// checkStops holds Parts and Select of ui.md §12 to their invariants on
// the tree root: Parts gives only stops of the tree, each once, with
// the index of a child of its List; and from any selection, Select never
// panics, never presses a Button that is not in parts, and never selects
// one either. A selection that is set is always on a row of parts after
// a key that Select takes.
func checkStops(t *testing.T, root *Node, ui UIState) {
	t.Helper()
	// inTree holds each node of the tree, and shown says whether it
	// shows in ui: a node under a child that ui hides does not.
	inTree, shown := map[*Node]bool{}, map[*Node]bool{}
	var walk func(*Node, bool)
	walk = func(x *Node, show bool) {
		inTree[x], shown[x] = true, show
		for i, c := range x.Children {
			walk(c, show && ui.Shows(x, i))
		}
	}
	if root != nil {
		walk(root, true)
	}
	parts := Parts(root, ui)
	// While a Modal is open, its close button is the first part, and
	// every part is the Modal's and in its content: Tab stays inside it.
	m := OpenModal(root, ui)
	var inModal map[*Node]bool
	if m != nil {
		if !IsOpen(m, ui) || len(parts) == 0 || parts[0].Rows[0].Node != m {
			t.Fatalf("the open %s %q does not start the parts %+v", m.Type, m.ID, parts)
		}
		inModal = under(m.Children[1])
	}
	opens := map[*Node]bool{}
	inParts := map[*Node]bool{}
	keys := map[uint64]bool{}
	for _, p := range parts {
		if len(p.Rows) == 0 || p.List == nil && len(p.Rows) != 1 || p.List != nil && !inTree[p.List] || p.Modal != m {
			t.Fatalf("part %+v", p)
		}
		for _, r := range p.Rows {
			if r.Node == nil || !stopKinds[r.Node.Type] || !inTree[r.Node] || !shown[r.Node] || inParts[r.Node] {
				t.Fatalf("row %+v", r)
			}
			if m != nil && r.Node != m && !inModal[r.Node] {
				t.Fatalf("the row %q is outside the open Modal %q", r.Node.ID, m.ID)
			}
			if r.Opens != nil && (r.Opens.Type != "Modal" || len(r.Opens.Children) == 0 || r.Node != r.Opens && !under(r.Opens.Children[0])[r.Node]) {
				t.Fatalf("the row %q opens the %s %q", r.Node.ID, r.Opens.Type, r.Opens.ID)
			}
			if r.Node.Type == "Modal" && r.Node != m && r.Opens != r.Node {
				t.Fatalf("the Modal %q is a row that neither opens nor closes it", r.Node.ID)
			}
			if r.Opens != nil {
				opens[r.Opens] = true
			}
			if p.List != nil && (r.Child < 0 || r.Child >= len(p.List.Children)) {
				t.Fatalf("row %+v of a List of %d children", r, len(p.List.Children))
			}
			if len(r.Items) > 0 && r.Node.Type != "ChoicePicker" {
				t.Fatalf("a %s row with items %v", r.Node.Type, r.Items)
			}
			for j, i := range r.Items {
				if i < 0 || i >= len(r.Node.Options) || j > 0 && i <= r.Items[j-1] || !ui.Shows(r.Node, i) {
					t.Fatalf("items %v of %d options", r.Items, len(r.Node.Options))
				}
			}
			inParts[r.Node] = true
			keys[r.Node.Key] = true
		}
	}
	sels := []Selection{{}, Initial(parts), {Key: 1, Set: true}}
	for _, p := range parts {
		last := p.Rows[len(p.Rows)-1].Node
		sels = append(sels, Selection{Key: last.Key, Set: true}, Into(last, 0), Selection{Key: last.Key, Set: true, Edit: Left})
		for _, r := range p.Rows {
			if IsField(r.Node) {
				sels = append(sels, Into(r.Node, 0))
			}
		}
	}
	// rowField says whether the selection sel is on a field that is a
	// row of a List: the only place where its Edit is not OnRow (B35).
	rowField := func(sel Selection) (Part, Row, bool) {
		pi, ri, ok := Find(parts, sel)
		if !ok || parts[pi].List == nil || !IsField(parts[pi].Rows[ri].Node) {
			return Part{}, Row{}, false
		}
		return parts[pi], parts[pi].Rows[ri], true
	}
	for _, sel := range sels {
		if n := Typing(parts, sel); n != nil && !inParts[n] {
			t.Fatalf("the keys type into %q, which is not in parts", n.ID)
		}
		if _, _, ok := rowField(sel); !ok && Settle(parts, sel).Edit != OnRow {
			t.Fatalf("%+v settles in a field that is no row of a List", sel)
		}
		if len(parts) > 1 {
			// Tab never goes round one part for ever: from any
			// selection, three presses at most leave its part (B35:
			// into the field, back out to the row, out of the List).
			from, _, found := Find(parts, sel)
			cur, left := sel, !found
			for range 3 {
				cur = Select(parts, cur, "Tab", 1).Sel
				if pi, _, _ := Find(parts, cur); pi != from {
					left = true
					break
				}
			}
			if !left {
				t.Fatalf("three Tabs from %+v stay in part %d", sel, from)
			}
		}
		_, inRow, inField := rowField(sel)
		inField = inField && sel.Edit == InField
		if inField {
			// In a field that is a row of a List, Escape comes back out
			// to the row and closes no Modal.
			if st := Select(parts, sel, "Escape", 1); !st.Taken || st.Close != nil || st.Sel.Key != sel.Key || st.Sel.Edit != OnRow {
				t.Fatalf("Escape in the field %q gives %+v", inRow.Node.ID, st)
			}
		}
		for _, k := range stopKeys {
			if !inField {
				break
			}
			// Every key is the field's: only Tab and Shift+Tab move the
			// selection, and only to a field of the same child.
			st := Select(parts, sel, k, 1)
			if st.Sel.Key == sel.Key {
				continue
			}
			_, to, ok := rowField(st.Sel)
			if k != "Tab" && k != "Shift+Tab" || !ok || to.Child != inRow.Child || st.Sel.Edit != InField {
				t.Fatalf("%q in the field %q moves the selection to %+v", k, inRow.Node.ID, st.Sel)
			}
		}
	}
	for _, sel := range sels {
		for _, page := range []int{-1, 0, 1, 3, 1 << 30} {
			cur := sel
			for _, k := range stopKeys {
				st := Select(parts, cur, k, page)
				if st.Press != nil && (!inParts[st.Press] || st.Press.Type != "Button" && st.Press.Type != "CheckBox") {
					t.Fatalf("%q presses a %s that is not in parts", k, st.Press.Type)
				}
				if st.Set != nil {
					lo, hi := SliderRange(st.Set)
					if !inParts[st.Set] || st.Set.Type != "Slider" || !(st.To >= lo && st.To <= hi) {
						t.Fatalf("%q sets a %s to %v of [%v, %v]", k, st.Set.Type, st.To, lo, hi)
					}
				}
				if st.Choose != nil {
					pi, ri, _ := Find(parts, st.Sel)
					if !inParts[st.Choose] || st.Choose.Type != "ChoicePicker" || st.Sel.Key != st.Choose.Key ||
						!slices.Contains(parts[pi].Rows[ri].Items, st.Sel.Item) {
						t.Fatalf("%q chooses the option %d of a %s", k, st.Sel.Item, st.Choose.Type)
					}
				}
				if st.Sel.Item == FilterItem && st.Sel != cur {
					if pi, ri, ok := Find(parts, st.Sel); !ok || !parts[pi].Rows[ri].Node.Filterable {
						t.Fatalf("%q puts the selection in the filter of a node that has none", k)
					}
				}
				if st.Open != nil && !opens[st.Open] || st.Close != nil && st.Close != m {
					t.Fatalf("%q opens %v and closes %v, with %v open", k, st.Open, st.Close, m)
				}
				if _, _, ok := rowField(cur); k == "Escape" && m != nil && st.Close != m && !(ok && cur.Edit == InField) {
					t.Fatalf("Escape does not close the open Modal %q", m.ID)
				}
				if st.Tab != nil && (!inParts[st.Tab] || st.Tab.Type != "Tabs" || st.TabTo < 0 || st.TabTo >= len(st.Tab.Children) || st.Sel.Key != st.Tab.Key) {
					t.Fatalf("%q makes the tab %d of a %s active", k, st.TabTo, st.Tab.Type)
				}
				if st.Taken && st.Sel.Set && !keys[st.Sel.Key] {
					t.Fatalf("%q selects %x, which is not in parts", k, st.Sel.Key)
				}
				if !st.Taken && st.Sel != Settle(parts, cur) {
					t.Fatalf("%q is not taken but moves the selection", k)
				}
				if _, _, ok := rowField(st.Sel); !ok && st.Sel.Edit != OnRow {
					t.Fatalf("%q leaves the Edit %v on a stop that is no field in a List", k, st.Sel.Edit)
				}
				cur = st.Sel
			}
		}
	}
}

// surfaceFrom is the surface that the lines in make, or nil when the
// first line is not an accepted createSurface. A later line that is
// refused leaves the surface as it was, as proto does.
func surfaceFrom(in []byte, scope a2ui.Scope) *a2ui.Surface {
	var s *a2ui.Surface
	for line := range bytes.Lines(in) {
		m, err := a2ui.CheckJSONLine(line, scope)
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
			if s, err = a2ui.NewSurface(3, m); err != nil {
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
