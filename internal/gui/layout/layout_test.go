package layout

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/uisock"
)

const catalog = `"catalogId":"` + a2ui.CatalogID + `"`

// create is a layout's createSurface line, with its LF, of the given
// components and extensions.
func create(ext string, components ...string) string {
	line := `{"version":"1.0","createSurface":{"surfaceId":"layout",` + catalog
	if len(components) > 0 {
		line += `,"components":[` + strings.Join(components, ",") + `]`
	}
	if ext != "" {
		line += `,"metadata":{"extensions":{` + ext + `}}`
	}
	return line + "}}\n"
}

func update(surface string, components ...string) string {
	return `{"version":"1.0","updateComponents":{"surfaceId":"` + surface + `","components":[` + strings.Join(components, ",") + "]}}\n"
}

func row(id string, kids ...string) string {
	return `{"id":"` + id + `","component":"Row","children":["` + strings.Join(kids, `","`) + `"]}`
}

func column(id string, kids ...string) string {
	return `{"id":"` + id + `","component":"Column","children":["` + strings.Join(kids, `","`) + `"]}`
}

func terminal(id string) string { return `{"id":"` + id + `","component":"Terminal"}` }

func surfaces(id, group string) string {
	return `{"id":"` + id + `","component":"Surfaces","group":"` + group + `"}`
}

func mustParse(t *testing.T, file string) *Layout {
	t.Helper()
	l, err := Parse(strings.NewReader(file))
	if err != nil {
		t.Fatalf("Parse(%s): %v", file, err)
	}
	return l
}

func equalLayouts(a, b *Layout) bool {
	return a.Mode == b.Mode && a.SurfaceID == b.SurfaceID && a.Surface.Equal(b.Surface) &&
		maps.Equal(a.places, b.places) && a.terminal == b.terminal
}

// The built-in layouts are Go values of the same structure as a file
// (ui.md §11): written out, each reads back through Parse, with the same
// checks as a file, to the same layout.
func TestEachBuiltinLayoutReadsBackThroughParseAsItself(t *testing.T) {
	for _, mode := range []Mode{Separate, Combined} {
		b := Builtin(mode)
		file := b.AppendJSON(nil)
		l, err := Parse(bytes.NewReader(file))
		if err != nil {
			t.Fatalf("%v: %v\n%s", mode, err, file)
		}
		if !equalLayouts(b, l) {
			t.Errorf("%v reads back as another layout\n%s", mode, file)
		}
	}
}

// ui.md §11: combined is a Row of the Terminal (weight 3) and a Column
// with one Surfaces of group "" (weight 1); separate is one window's
// Terminal, and a group with no place gets a window.
func TestTheBuiltinLayoutsAreAsTheSpecGivesThem(t *testing.T) {
	c := Builtin(Combined)
	want := create(`"mosey_mode":"combined","mosey_keys":{`+builtinKeys+`,`+
		`"Ctrl+Tab":{"event":{"name":"focusNext"}},"Ctrl+Shift+Tab":{"event":{"name":"focusPrevious"}}}`,
		`{"id":"root","component":"Row","children":["terminal","side"]}`,
		`{"id":"side","component":"Column","children":["surfaces"],"weight":1}`,
		`{"id":"surfaces","component":"Surfaces","group":""}`,
		`{"id":"terminal","component":"Terminal","weight":3}`)
	if !equalLayouts(c, mustParse(t, want)) {
		t.Errorf("combined is\n%s", c.AppendJSON(nil))
	}
	if id, ok := c.PlaceOf(""); !ok || id != "surfaces" {
		t.Errorf("combined's default place is %q, %v", id, ok)
	}
	s := Builtin(Separate)
	if !equalLayouts(s, mustParse(t, create(`"mosey_keys":{`+builtinKeys+`}`, terminal("root")))) {
		t.Errorf("separate is\n%s", s.AppendJSON(nil))
	}
	if id := s.Terminal(); id != "root" || s.Mode != Separate {
		t.Errorf("separate's terminal is %q, mode %v", id, s.Mode)
	}
	if _, ok := s.PlaceOf(""); ok {
		t.Error("separate has a default place")
	}
}

// builtinKeys are today's window keys, which both built-in layouts bind
// (ui.md §12).
const builtinKeys = `"Ctrl+Shift+N":{"event":{"name":"newWindow"}},` +
	`"Ctrl+=":{"event":{"name":"zoomIn"}},"Ctrl++":{"event":{"name":"zoomIn"}},` +
	`"Ctrl+-":{"event":{"name":"zoomOut"}},"Ctrl+0":{"event":{"name":"zoomReset"}},` +
	`"Ctrl+Shift+C":{"event":{"name":"copy"}},"Ctrl+Shift+V":{"event":{"name":"paste"}},` +
	`"Ctrl+Shift+F":{"event":{"name":"find"}},` +
	`"Shift+PageUp":{"event":{"name":"pageUp"}},"Shift+PageDown":{"event":{"name":"pageDown"}}`

func TestBuiltinGivesANewValueEachTime(t *testing.T) {
	a, b := Builtin(Combined), Builtin(Combined)
	if a == b || a.Surface == b.Surface {
		t.Fatal("two calls share a value")
	}
}

func TestTheLayoutFileIsLayoutJSONLUnderConfigMosey(t *testing.T) {
	if got := Path("/home/u/.config"); got != filepath.Join("/home/u/.config", "mosey", "layout.jsonl") {
		t.Errorf("got %q", got)
	}
	if got := Path(""); got != "" {
		t.Errorf("no config directory gives %q", got)
	}
}

// ui.md §11: if the file is absent, moseygui uses its built-in layout, and
// separate is the desktop's default.
func TestWithNoFileTheLayoutIsTheBuiltinSeparateOne(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		l, err := Load(dir)
		if err != nil {
			t.Fatalf("Load(%q): %v", dir, err)
		}
		if !equalLayouts(l, Builtin(Separate)) {
			t.Errorf("Load(%q) is not the built-in separate layout", dir)
		}
	}
}

func TestLoadReadsTheLayoutFile(t *testing.T) {
	dir := t.TempDir()
	file := create(`"mosey_mode":"combined"`, row("root", "t", "s"), terminal("t"), surfaces("s", ""))
	if err := os.MkdirAll(filepath.Join(dir, "mosey"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(dir), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !equalLayouts(l, mustParse(t, file)) || l.Mode != Combined {
		t.Errorf("Load gave\n%s", l.AppendJSON(nil))
	}
}

// Only a regular file is a layout file. The FIFO case, which the check is
// for, is in layout_unix_test.go.
func TestLoadRefusesADirectoryInTheLayoutFilesPlace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(Path(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if l, err := Load(dir); err == nil || l != nil {
		t.Errorf("a directory in the file's place gave %v, %v", l, err)
	}
}

// A later line updates the one surface of the file, with the same checks
// as on the socket (ui.md §5.3).
func TestALaterLineOfTheFileUpdatesTheLayout(t *testing.T) {
	l := mustParse(t, create("", column("root", "t"), terminal("t"))+
		update("layout", column("root", "t", "m"), surfaces("m", "machines")))
	if id, ok := l.PlaceOf("machines"); !ok || id != "m" {
		t.Errorf("machines is placed at %q, %v", id, ok)
	}
}

// Only what root reaches is drawn, so a Surfaces that root does not reach
// is no place.
func TestASurfacesThatRootDoesNotReachIsNoPlace(t *testing.T) {
	l := mustParse(t, create("", terminal("root"), surfaces("lost", "machines")))
	if _, ok := l.PlaceOf("machines"); ok {
		t.Error("an unreachable Surfaces is a place")
	}
}

// A session's window shows its Terminal (ui.md §11), and the keys go to
// it (§12). So a layout that root does not lead to one Terminal is
// refused, and moseygui keeps the layout that it shows.
func TestALayoutWithNoReachableTerminalIsRefused(t *testing.T) {
	for name, file := range map[string]string{
		"no components":           create(""),
		"only Surfaces":           create("", column("root", "m"), surfaces("m", "machines")),
		"an unreachable Terminal": create("", surfaces("root", "machines"), terminal("lost")),
	} {
		l, err := Parse(strings.NewReader(file))
		if !errors.Is(err, errLayout) || l != nil {
			t.Errorf("%s: got %v, %v", name, l, err)
		}
	}
}

// A refused file gives an error and no layout (ui.md §11): the socket's
// checks, and the local layout's own rules (newLayout, Parse).
func TestARefusedLayoutFileGivesAnErrorAndNoLayout(t *testing.T) {
	ok := create("", column("root", "t"), terminal("t"))
	for name, file := range map[string]string{
		"empty":                    "",
		"not JSON":                 "{\n",
		"a partial line at EOF":    strings.TrimSuffix(ok, "\n"),
		"a line over MaxUILine":    strings.Repeat(" ", uisock.MaxUILine) + ok,
		"the first is an update":   update("layout", terminal("root")),
		"a second createSurface":   ok + ok,
		"a deleteSurface":          ok + `{"version":"1.0","deleteSurface":{"surfaceId":"layout"}}` + "\n",
		"another surface":          ok + update("other", terminal("root")),
		"a hand-up line":           ok + `{"version":"1.0","mosey_handup":{}}` + "\n",
		"an unknown mosey ext":     create(`"mosey_slot":"x"`, terminal("root")),
		"an unknown mode":          create(`"mosey_mode":"tabs"`, terminal("root")),
		"a missing child":          create("", column("root", "t")),
		"two Terminals":            create("", row("root", "a", "b"), terminal("a"), terminal("b")),
		"two places for a group":   create("", row("root", "a", "b"), surfaces("a", "x"), surfaces("b", "x")),
		"combined with no default": create(`"mosey_mode":"combined"`, row("root", "t", "s"), terminal("t"), surfaces("s", "machines")),
		"a Terminal in a List":     create("", `{"id":"root","component":"List","children":{"componentId":"t","path":"/rows"}}`, terminal("t")),
		"a Surfaces in a Button": create("", `{"id":"root","component":"Button","child":"s","action":{"event":{"name":"go"}}}`,
			surfaces("s", "")),
		"a Terminal under a List's Column": create("", `{"id":"root","component":"List","children":["c"]}`, column("c", "t"), terminal("t")),
	} {
		l, err := Parse(strings.NewReader(file))
		if err == nil || l != nil {
			t.Errorf("%s: got %v, %v", name, l, err)
		}
	}
}

// The layout rules are the layout's, and the socket's refusals are the
// socket's: each refusal says which.
func TestALayoutRuleRefusalIsErrLayout(t *testing.T) {
	_, err := Parse(strings.NewReader(create("", row("root", "a", "b"), terminal("a"), terminal("b"))))
	if !errors.Is(err, errLayout) {
		t.Errorf("two Terminals: %v", err)
	}
	_, err = Parse(strings.NewReader(create(`"mosey_slot":"x"`)))
	if !errors.Is(err, uisock.ErrInvalid) || errors.Is(err, errLayout) {
		t.Errorf("an unknown extension: %v", err)
	}
}
