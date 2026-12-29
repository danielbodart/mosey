package a2ui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

func fileChooser(id, members string) string {
	return `{"id":"` + id + `","component":"FileChooser",` + members + `}`
}

// The members that a FileChooser must have, with one directory, one file
// and the parent as entries.
const chooserMembers = `"directory":"/home/dan/","entries":[{"label":"..","value":"/home/"},` +
	`{"label":"docs","value":"/home/dan/docs/"},{"label":"a.txt","value":"/home/dan/a.txt"}],` +
	`"action":{"event":{"name":"open","context":{"files":{"@path":"/files"}}}}`

// A FileChooser's properties read from JSON, cross the wire and read
// back from both as the same surface (§3.1 of
// docs/plans/base-catalog-and-themes.md, ui.md §4.2, §5.3): a bound
// value, each mode, multiple, a bound directory and labels.
func TestAFileChooserCrossesTheJSONAndTheWire(t *testing.T) {
	line := dataLine(`{"files":["/home/dan/a.txt"],"dir":"/srv/","l":"x"}`, column("root", "a", "b", "c"),
		fileChooser("a", chooserMembers+`,"value":{"@path":"/files"},"multiple":true,"weight":1`),
		fileChooser("b", `"directory":{"@path":"/dir"},"entries":[{"label":{"@path":"/l"},"value":"/srv/x"}],`+
			`"action":{"event":{"name":"save"}},"value":["/srv/x"],"mode":"save"`),
		fileChooser("c", `"directory":"/","entries":[],"action":{"event":{"name":"pick"}},"mode":"directory"`))
	s := surfaceOf(t, 1, line)
	roundTrip(t, NewSurfaces(), surfacesOf(t, s))
	agreeWithJSON(t, s)
	if p, ok := s.Components["a"].Prop(2); !ok || len(p.Pairs) != 3 || p.Pairs[1].Text != "/home/dan/docs/" {
		t.Errorf("the entries read as %+v", p)
	}
}

// directory, entries and action are critical, so each is required. A
// literal directory is a directory's path, and each entry's value and
// each path of a literal value is a path: no control character, at
// most tlv.MaxString bytes (files.go). A FileChooser that breaks a rule
// is refused with an error for the owner; a bound directory or value is
// the data model's, so the checks take it.
func TestAFileChooserRefusesAPathThatBreaksTheRules(t *testing.T) {
	entries := `"entries":[{"label":"a","value":"/a"}]`
	action := `"action":{"event":{"name":"go"}}`
	long := strings.Repeat("x", tlv.MaxString)
	for name, m := range map[string]string{
		"no directory":                  entries + `,` + action,
		"no entries":                    `"directory":"/",` + action,
		"no action":                     `"directory":"/",` + entries,
		"a directory with no slash":     `"directory":"/home",` + entries + `,` + action,
		"an empty directory":            `"directory":"",` + entries + `,` + action,
		"a directory with a tab":        `"directory":"/a\tb/",` + entries + `,` + action,
		"a directory with a line feed":  `"directory":"/a\nb/",` + entries + `,` + action,
		"a directory with a C1 control": `"directory":"/a\u009bb/",` + entries + `,` + action,
		"an entry with no value":        `"directory":"/","entries":[{"label":"a","value":""}],` + action,
		"an entry with a DEL":           `"directory":"/","entries":[{"label":"a","value":"/a\u007f"}],` + action,
		"an entry that is too long":     `"directory":"/","entries":[{"label":"a","value":"/` + long + `"}],` + action,
		"a value with an empty path":    `"directory":"/",` + entries + `,` + action + `,"value":[""]`,
		"a value with a tab":            `"directory":"/",` + entries + `,` + action + `,"value":["/a\tb"]`,
		"a value that is a string":      `"directory":"/",` + entries + `,` + action + `,"value":"/a"`,
		"an unknown mode":               `"directory":"/",` + entries + `,` + action + `,"mode":"folder"`,
		"a bound multiple":              `"directory":"/",` + entries + `,` + action + `,"multiple":{"@path":"/m"}`,
		"an unknown member":             `"directory":"/",` + entries + `,` + action + `,"filter":"*.txt"`,
	} {
		if _, err := check(t, create(fileChooser("root", m)), Remote); !errors.Is(err, uisock.ErrInvalid) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	for _, m := range []string{
		chooserMembers,
		`"directory":{"@path":"/d"},"entries":[],` + action + `,"value":{"@path":"/v"}`,
		`"directory":"/",` + entries + `,` + action + `,"value":["/a","/b/"],"mode":"open","multiple":false`,
		`"directory":"C:/Users/dan/","entries":[{"label":"Ä","value":"C:/Users/dan/Ä b.txt"}],` + action,
	} {
		if _, err := check(t, create(fileChooser("root", m)), Remote); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
}

// On the wire, a path that breaks a rule is malformed, as the JSON
// checks refuse it: no release sends it.
func TestAFileChoosersPathsOnTheWireKeepTheRules(t *testing.T) {
	read := func(prop string, b []byte) error {
		pd, _ := byName["FileChooser"].Prop(prop)
		var d decoder
		_, _, err := d.readProp(tlv.NewReader(b), pd, tlv.NewReader(nil))
		return err
	}
	dir := func(s string) []byte { return wireDyn(nil, Dyn{Lit: StringValue(s)}) }
	entries := func(s string) []byte { return wirePairs(nil, []Pair{{Label: Dyn{Lit: StringValue("x")}, Text: s}}) }
	value := func(s string) []byte { return wireDyn(nil, Dyn{Lit: ArrayOf(StringValue(s))}) }
	for _, c := range []struct {
		prop string
		b    []byte
	}{{"directory", dir("/")}, {"directory", dir("/home/")}, {"entries", entries("/a")}, {"entries", entries("/a/")},
		{"value", value("/a")}, {"directory", wireDyn(nil, Dyn{Bound: true, Path: "/d"})}} {
		if err := read(c.prop, c.b); err != nil {
			t.Errorf("%s %x: %v", c.prop, c.b, err)
		}
	}
	for _, c := range []struct {
		prop string
		b    []byte
	}{{"directory", dir("")}, {"directory", dir("/home")}, {"directory", dir("/\t/")}, {"entries", entries("")},
		{"entries", entries("/a\nb")}, {"value", value("")}, {"value", value("/\x01")}} {
		if err := read(c.prop, c.b); !errors.Is(err, tlv.ErrMalformed) {
			t.Errorf("%s %x: %v, want malformed", c.prop, c.b, err)
		}
	}
}

// FileChooser is mosey's own (B3): under the basic catalog's id it is
// refused, as its own id or as the surface's default, and under mosey's
// id it is taken (§3.7 rule 4 of docs/plans/base-catalog-and-themes.md).
func TestAFileChooserIsRefusedUnderTheBasicCatalog(t *testing.T) {
	fc := fileChooser("p", chooserMembers)
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{createIn(CatalogID, column("root", "p"), fc), true},
		{createIn(BasicCatalogID, column("root", "p"), tagged(CatalogID, fc)), true},
		{createIn(BasicCatalogID, column("root", "p"), fc), false},
		{createIn(CatalogID, column("root", "p"), tagged(BasicCatalogID, fc)), false},
	} {
		if _, err := check(t, c.line, Remote); (err == nil) != c.ok {
			t.Errorf("%s: %v, want taken %v", c.line, err, c.ok)
		}
	}
}

// A FileChooser's bound value is an input, as a ChoicePicker's is (§3.3
// of docs/plans/base-catalog-and-themes.md): the owner's write at its
// path counts, so it wins over the user's choice, also inside a tab and
// a Modal's content (fields). A literal value gives no field path.
func TestAWriteAtAFileChoosersPathCounts(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"d":[],"e":[],"f":[],"g":""}`, column("root", "a", "b", "t", "m"),
		fileChooser("a", chooserMembers+`,"value":{"@path":"/d"}`), fileChooser("b", chooserMembers+`,"value":["/x"]`),
		`{"id":"t","component":"Tabs","tabs":[{"title":"A","child":"x"},{"title":"B","child":"ta"}]}`,
		`{"id":"x","component":"Text","text":"x"}`, fileChooser("ta", chooserMembers+`,"value":{"@path":"/e"}`),
		`{"id":"m","component":"Modal","trigger":"mt","content":"ma"}`, `{"id":"mt","component":"Text","text":"open"}`,
		fileChooser("ma", chooserMembers+`,"value":{"@path":"/f"}`)))
	for p, want := range map[string]bool{"/": true, "/d": true, "/e": true, "/f": true, "/g": false} {
		if got := s.Covers(pointer(t, p)); got != want {
			t.Errorf("Covers(%s) is %v, want %v", p, got, want)
		}
	}
}

func TestIsFilePathTakesTextWithNoControlCharacter(t *testing.T) {
	for s, want := range map[string]bool{
		"/": true, "/a b/ç.txt": true, "a": true, "C:/x": true, strings.Repeat("a", tlv.MaxString): true,
		"": false, "/a\x00": false, "/a\tb": false, "/a\nb": false, "/a\x7f": false, "/a\u0085": false,
		"/\xff": false, strings.Repeat("a", tlv.MaxString+1): false,
	} {
		if IsFilePath(s) != want {
			t.Errorf("IsFilePath(%.32q) is %v, want %v", s, !want, want)
		}
	}
	for s, want := range map[string]bool{"/": true, "/a/": true, "/a": false, "": false, "/a\t/": false} {
		if IsDirPath(s) != want {
			t.Errorf("IsDirPath(%q) is %v, want %v", s, !want, want)
		}
	}
}

func TestIsFileNameTakesOneNameThatIsNoDirectory(t *testing.T) {
	for s, want := range map[string]bool{
		"a.txt": true, "...": true, ".hidden": true, "a b": true, strings.Repeat("é", MaxFileName/2): true,
		"": false, ".": false, "..": false, "a/b": false, "/": false, "a\tb": false, "a\x1b": false,
		strings.Repeat("a", MaxFileName+1): false, "\xff": false,
	} {
		if IsFileName(s) != want {
			t.Errorf("IsFileName(%.32q) is %v, want %v", s, !want, want)
		}
	}
}

// FuzzFilePaths holds the rules of a FileChooser's paths (files.go) to a
// reference that reads each rune, and the JSON checks and the wire to
// the same rules: a directory, an entry and a value are taken where and
// only where the rule says, and a surface that the checks take crosses
// the wire and reads back.
func FuzzFilePaths(f *testing.F) {
	for _, s := range []string{"/", "/home/", "/a b/ç.txt", "a", "..", ".", "a/b", "", "/a\tb", "/a\u0085", "\xff", "/\x7f/",
		strings.Repeat("x", tlv.MaxString), strings.Repeat("n", MaxFileName+1)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ref := len(s) > 0 && len(s) <= tlv.MaxString && utf8.ValidString(s)
		for _, r := range s {
			if r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f {
				ref = false
			}
		}
		if IsFilePath(s) != ref {
			t.Fatalf("IsFilePath(%q) is %v", s, !ref)
		}
		if IsDirPath(s) != (ref && strings.HasSuffix(s, "/")) {
			t.Fatalf("IsDirPath(%q) is %v", s, IsDirPath(s))
		}
		if IsFileName(s) && (!IsFilePath(s) || !IsFilePath("/"+s) || strings.Contains(s, "/") || len(s) > MaxFileName || s == "." || s == "..") {
			t.Fatalf("IsFileName(%q) takes it", s)
		}
		if !utf8.ValidString(s) {
			return // JSON would carry U+FFFD in its place
		}
		q, _ := json.Marshal(s)
		// A literal directory, an entry and a value, each in its own
		// surface: the checks take each one only when its rule does.
		for _, c := range []struct {
			members string
			want    bool
		}{
			{`"directory":` + string(q) + `,"entries":[],"action":{"event":{"name":"a"}}`, IsDirPath(s)},
			{`"directory":"/","entries":[{"label":"x","value":` + string(q) + `}],"action":{"event":{"name":"a"}}`, IsFilePath(s)},
			{`"directory":"/","entries":[],"action":{"event":{"name":"a"}},"value":[` + string(q) + `]`, IsFilePath(s)},
		} {
			line := create(fileChooser("root", c.members))
			_, err := CheckJSONLine(lf([]byte(line)), Remote)
			if (err == nil) != c.want {
				t.Fatalf("%s: %v, want taken %v", c.members, err, c.want)
			}
			if err == nil {
				roundTrip(t, NewSurfaces(), surfacesOf(t, surfaceOf(t, 1, line)))
			}
		}
	})
}
