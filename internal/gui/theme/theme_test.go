package theme

import (
	"bytes"
	"errors"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/gui/icons"
	"github.com/danielbodart/mosey/internal/screen"
)

func parse(t *testing.T, s string) (*Theme, error) {
	t.Helper()
	return Parse(strings.NewReader(s))
}

func mustParse(t *testing.T, s string) *Theme {
	t.Helper()
	th, err := parse(t, s)
	if err != nil {
		t.Fatalf("Parse: %v\n%s", err, s)
	}
	return th
}

func TestTheFirstSixteenColoursAreDraculas(t *testing.T) {
	p := Builtin().Palette
	if got, want := p[1], rgb(0xff5555); got != want {
		t.Errorf("red is %v, want %v", got, want)
	}
	if got, want := p[15], rgb(0xffffff); got != want {
		t.Errorf("bright white is %v, want %v", got, want)
	}
}

func TestTheBuiltInTerminalIsDracula(t *testing.T) {
	b := Builtin()
	cases := map[string][2]color.NRGBA{
		"foreground": {b.Foreground, rgb(0xf8f8f2)},
		"background": {b.Background, rgb(0x282a36)},
		"cursor":     {b.Cursor, {0xf8, 0xf8, 0xf2, 0xa0}},
		"selection":  {b.Selection, rgb(0x44475a)},
		"match":      {b.Match, rgb(0xffb86c)},
	}
	for name, c := range cases {
		if c[0] != c[1] {
			t.Errorf("%s is %v, want %v", name, c[0], c[1])
		}
	}
	if b.Body != (TextStyle{14, 400}) || b.Title != (TextStyle{17.5, 700}) {
		t.Errorf("text: body %v title %v", b.Body, b.Title)
	}
}

func TestTheBuiltInSurfacesAreDirectionB(t *testing.T) {
	b := Builtin()
	mint := rgb(0x5fe3b8)
	cases := map[string][2]color.NRGBA{
		"focus":          {b.Focus, mint},
		"primary button": {b.Button("primary").Fill, mint},
		"primary text":   {b.Button("primary").Content, rgb(0x0d0f14)},
		"panel":          {b.SurfaceContainer, {0x14, 0x16, 0x1d, 0xf0}},
		"text":           {b.OnSurface, rgb(0xe4e6eb)},
		"dim text":       {b.OnSurfaceVariant, rgb(0x9aa0ab)},
		"edge":           {b.OutlineVariant, {0xff, 0xff, 0xff, 0x12}},
	}
	for name, c := range cases {
		if c[0] != c[1] {
			t.Errorf("%s is %v, want %v", name, c[0], c[1])
		}
	}
	sizes := map[string][2]float64{
		"pad": {b.Pad, 4}, "gap": {b.Gap, 12}, "row": {b.RowHeight, 44},
		"window radius": {b.WindowRadius, 14}, "row radius": {b.RowRadius, 10},
		"button radius": {b.ButtonRadius, 9}, "chip radius": {b.ChipRadius, 6},
		"ring": {b.Ring, 2}, "edge": {b.Edge, 1},
	}
	for name, v := range sizes {
		if v[0] != v[1] {
			t.Errorf("%s is %v, want %v", name, v[0], v[1])
		}
	}
}

func TestTheFocusColourIsNoTrustColour(t *testing.T) {
	// The frame's trust colours are red, blue and purple (ui.md §13): a
	// focus ring must not look like one. The hue of the focus colour is
	// held away from them.
	f := Builtin().Focus
	r, g, bl := float64(f.R), float64(f.G), float64(f.B)
	if !(g > r && g > bl) {
		t.Errorf("the focus colour %v is not green first: it can read as a trust colour", f)
	}
}

func TestTheCubeAndGreyRampAreXterms(t *testing.T) {
	cases := map[int]color.NRGBA{
		16:  {0, 0, 0, 0xff},
		17:  {0, 0, 95, 0xff},
		21:  {0, 0, 255, 0xff},
		196: {255, 0, 0, 0xff},
		231: {255, 255, 255, 0xff},
		232: {8, 8, 8, 0xff},
		255: {238, 238, 238, 0xff},
	}
	for i, want := range cases {
		if got := Builtin().Palette[i]; got != want {
			t.Errorf("colour %d is %v, want %v", i, got, want)
		}
	}
}

func TestResolveGivesTheDefaultOnlyForTheDefaultColour(t *testing.T) {
	b := Builtin()
	def := color.NRGBA{1, 2, 3, 0xff}
	if got := b.Resolve(screen.DefaultColor, def); got != def {
		t.Errorf("default resolves to %v, want %v", got, def)
	}
	if got := b.Resolve(screen.Palette(4), def); got != b.Palette[4] {
		t.Errorf("palette 4 resolves to %v, want %v", got, b.Palette[4])
	}
	if got, want := b.Resolve(screen.RGB(10, 20, 30), def), (color.NRGBA{10, 20, 30, 0xff}); got != want {
		t.Errorf("RGB resolves to %v, want %v", got, want)
	}
}

func TestReportedColoursAreWhatIsDrawn(t *testing.T) {
	th := mustParse(t, `{"terminal":{"$type":"color","background":{"$value":"#102030"},"cursor":{"$value":"#ff800a"},"ansi":{"3":{"$value":"#abcdef"}}}}`)
	c := th.Reported()
	if got := th.Resolve(c.Cursor, color.NRGBA{}); got != rgb(0xff800a) || th.Cursor != rgb(0xff800a) {
		t.Errorf("reported cursor draws as %v, want #ff800a", got)
	}
	if got := th.Resolve(c.Foreground, color.NRGBA{}); got != th.Foreground {
		t.Errorf("reported foreground draws as %v, want %v", got, th.Foreground)
	}
	if got := th.Resolve(c.Background, color.NRGBA{}); got != rgb(0x102030) {
		t.Errorf("reported background draws as %v, want #102030", got)
	}
	for i, c := range c.Palette {
		if got := th.Resolve(c, color.NRGBA{}); got != th.Palette[i] {
			t.Errorf("reported colour %d draws as %v, want %v", i, got, th.Palette[i])
		}
	}
	if th.Palette[3] != rgb(0xabcdef) {
		t.Errorf("ansi 3 is %v, want #abcdef", th.Palette[3])
	}
}

func TestAFileOverridesOnlyTheTokensItNames(t *testing.T) {
	th := mustParse(t, `{"color":{"primary":{"$type":"color","$value":"#ff0000"}}}`)
	want := *Builtin()
	want.Primary = rgb(0xff0000)
	if *th != want {
		t.Errorf("the theme differs from the built-in one in more than color.primary")
	}
}

func TestAChangedPaletteColourChangesEachTokenThatNamesIt(t *testing.T) {
	th := mustParse(t, `{"shell":{"mint":{"$type":"color","$value":"#010203"}}}`)
	if th.Primary != rgb(0x010203) || th.Focus != rgb(0x010203) {
		t.Errorf("color.primary is %v and color.focus %v, want the new mint", th.Primary, th.Focus)
	}
	if th.Tint() != (color.NRGBA{1, 2, 3, 0x1f}) {
		t.Errorf("the tint is %v, want the new mint, light", th.Tint())
	}
	if h := th.HoverTint(); h.R != 1 || h.G != 2 || h.B != 3 || h.A == 0 || h.A >= th.Tint().A {
		t.Errorf("the hover tint is %v, want the new mint, lighter than the selection's", h)
	}
	if th.Palette[4] != Builtin().Palette[4] {
		t.Error("ansi 4 changed, but it has its own token")
	}
}

func TestTheFormatsColourAndDimensionFormsAreRead(t *testing.T) {
	th := mustParse(t, `{
		"color": {"$type": "color",
			"primary": {"$value": {"colorSpace": "srgb", "components": [1, 0.5, 0], "alpha": 0.5, "hex": "#ff8000"}},
			"on-primary": {"$value": "#11223344"}},
		"spacing": {"$type": "dimension",
			"pad": {"$value": {"value": 0.5, "unit": "rem"}},
			"1": {"$value": "6px"}},
		"radius": {"button": {"$type": "dimension", "$value": "{spacing.1}"}},
		"typography": {"title": {"weight": {"$type": "fontWeight", "$value": "semi-bold"}},
			"body": {"weight": {"$type": "fontWeight", "$value": 300}}}
	}`)
	if th.Primary != (color.NRGBA{0xff, 0x80, 0, 0x80}) {
		t.Errorf("the object colour is %v", th.Primary)
	}
	if th.OnPrimary != (color.NRGBA{0x11, 0x22, 0x33, 0x44}) {
		t.Errorf("the hex colour with alpha is %v", th.OnPrimary)
	}
	if th.Pad != 8 || th.ButtonRadius != 6 {
		t.Errorf("pad %v (0.5rem), radius %v (spacing.1 = 6px)", th.Pad, th.ButtonRadius)
	}
	if th.Title.Weight != 600 || th.Body.Weight != 300 {
		t.Errorf("weights: title %d, body %d", th.Title.Weight, th.Body.Weight)
	}
}

func TestAReferenceCycleIsRefused(t *testing.T) {
	_, err := parse(t, `{"color":{"$type":"color","primary":{"$value":"{color.a}"},"a":{"$value":"{color.b}"},"b":{"$value":"{color.a}"}}}`)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("a cycle gives %v", err)
	}
	if _, err := parse(t, `{"x":{"$type":"color","$value":"{x}"}}`); err == nil {
		t.Fatal("a token that names itself is accepted")
	}
}

func TestEachBadFileIsRefused(t *testing.T) {
	cases := map[string]string{
		"a reference to no token":           `{"color":{"primary":{"$type":"color","$value":"{color.nothing}"}}}`,
		"an unused reference to no token":   `{"x":{"$type":"color","$value":"{y}"}}`,
		"a known token of another type":     `{"color":{"primary":{"$type":"dimension","$value":"4px"}}}`,
		"a typed reference to another type": `{"color":{"primary":{"$type":"color","$value":"{spacing.1}"}}}`,
		"a value with no type":              `{"color":{"primary":{"$value":"#ffffff"}}}`,
		"another type":                      `{"x":{"$type":"cubicBezier","$value":[0,0,1,1]}}`,
		"a composite type":                  `{"x":{"$type":"shadow","$value":{}}}`,
		"an expression":                     `{"x":{"$type":"dimension","$value":"{spacing.1} * 2"}}`,
		"a $ref":                            `{"x":{"$ref":"#/spacing/1"}}`,
		"$extensions":                       `{"color":{"$extensions":{}}}`,
		"$extends":                          `{"g":{"$extends":"{color}"}}`,
		"a token with a child":              `{"spacing":{"pad":{"x":{"$type":"dimension","$value":"1px"}}}}`,
		"a member in a token":               `{"x":{"$type":"color","$value":"#ffffff","y":{}}}`,
		"a name with a dot":                 `{"a.b":{"$type":"color","$value":"#ffffff"}}`,
		"a name with a brace":               `{"a{":{"$type":"color","$value":"#ffffff"}}`,
		"a duplicate name":                  `{"x":{"$type":"color","$value":"#ffffff"},"x":{"$type":"color","$value":"#000000"}}`,
		"a short hex":                       `{"x":{"$type":"color","$value":"#fff"}}`,
		"another colour space":              `{"x":{"$type":"color","$value":{"colorSpace":"display-p3","components":[1,1,1]}}}`,
		"a component over 1":                `{"x":{"$type":"color","$value":{"colorSpace":"srgb","components":[2,0,0]}}}`,
		"a negative dimension":              `{"x":{"$type":"dimension","$value":"-1px"}}`,
		"a dimension too large":             `{"x":{"$type":"dimension","$value":{"value":100,"unit":"rem"}}}`,
		"another unit":                      `{"x":{"$type":"dimension","$value":"1em"}}`,
		"a weight of 0":                     `{"x":{"$type":"fontWeight","$value":0}}`,
		"a weight that is not whole":        `{"x":{"$type":"fontWeight","$value":400.5}}`,
		"not an object":                     `[]`,
		"two values":                        `{} {}`,
		"bad JSON":                          `{"x":`,
		"empty":                             ``,
		"a scalar member":                   `{"x":1}`,
	}
	for name, s := range cases {
		if th, err := parse(t, s); err == nil || th != nil {
			t.Errorf("%s: accepted\n%s", name, s)
		}
	}
}

func TestAFileWithNoTokensIsTheBuiltInTheme(t *testing.T) {
	if th := mustParse(t, `{"$description":"empty"}`); *th != *Builtin() {
		t.Error("an empty theme differs from the built-in one")
	}
}

func TestTheBoundsAreHeld(t *testing.T) {
	big := `{"$description":"` + strings.Repeat("a", MaxFile) + `"}`
	if _, err := parse(t, big); err == nil {
		t.Error("a file over MaxFile is accepted")
	}
	// The top object and MaxDepth+1 groups, then the token.
	deep := strings.Repeat(`{"g":`, MaxDepth+2) + `{"$type":"color","$value":"#ffffff"}` + strings.Repeat("}", MaxDepth+2)
	if _, err := parse(t, deep); err == nil || !strings.Contains(err.Error(), "deeper") {
		t.Errorf("a token past MaxDepth groups gives %v, want a refusal for its depth", err)
	}
	var b strings.Builder
	b.WriteString(`{"$type":"color"`)
	for i := range MaxTokens + 1 {
		b.WriteString(`,"t` + strconv.Itoa(i) + `":{"$value":"#ffffff"}`)
	}
	b.WriteString("}")
	if _, err := parse(t, b.String()); err == nil {
		t.Error("a file of more than MaxTokens tokens is accepted")
	}
	if _, err := parse(t, `{"`+strings.Repeat("n", MaxName+1)+`":{"$type":"color","$value":"#ffffff"}}`); err == nil {
		t.Error("a name over MaxName is accepted")
	}
}

func TestTheBuiltInThemeReadsBackFromItsJSON(t *testing.T) {
	b := Builtin().AppendJSON(nil)
	if th := mustParse(t, string(b)); *th != *Builtin() {
		t.Errorf("the built-in theme's JSON reads as another theme\n%s", b)
	}
}

func TestEachVariantMapsToItsTokens(t *testing.T) {
	b := Builtin()
	if b.Text("caption") != b.Caption || b.Text("title") != b.Title || b.Text("body") != b.Body || b.Text("shout") != b.Body {
		t.Error("a Text variant maps to the wrong tokens")
	}
	if got := b.Button("primary"); got.Fill != b.Primary || got.Content != b.OnPrimary || got.Radius != b.ButtonRadius || got.Row {
		t.Errorf("primary is %v", got)
	}
	if got := b.Button("borderless"); got.Fill.A != 0 || got.Content != b.OnSurface || !got.Row ||
		got.Height != b.RowHeight || got.Radius != b.RowRadius {
		t.Errorf("borderless is %v", got)
	}
	if got := b.Button("loud"); got != b.Button("default") || got.Fill != b.SecondaryContainer || got.Edge != b.Outline {
		t.Errorf("an unknown variant is %v, not the default", got)
	}
}

func TestACaptionIsDimmerOutsideAFilledButton(t *testing.T) {
	b := Builtin()
	row, primary := b.Button("borderless"), b.Button("primary")
	cases := []struct {
		variant string
		in      *ButtonStyle
		want    color.NRGBA
	}{
		{"caption", nil, b.OnSurfaceVariant},
		{"body", nil, b.OnSurface},
		{"caption", &row, b.OnSurfaceVariant},
		{"body", &row, b.OnSurface},
		{"caption", &primary, b.OnPrimary},
		{"title", &primary, b.OnPrimary},
	}
	for _, c := range cases {
		if got := b.TextColour(c.variant, c.in); got != c.want {
			t.Errorf("%s in %v is %v, want %v", c.variant, c.in, got, c.want)
		}
	}
	if b.OnSurfaceVariant == b.OnSurface {
		t.Error("a caption is as bright as the body")
	}
}

func TestLoadGivesTheBuiltInThemeWithNoFile(t *testing.T) {
	if th, err := Load(t.TempDir()); err != nil || th != Builtin() {
		t.Fatalf("Load with no file: %v, %v", th, err)
	}
	if th, err := Load(""); err != nil || th != Builtin() {
		t.Fatalf("Load with no config directory: %v, %v", th, err)
	}
}

func TestLoadReadsTheFileAndRefusesABadOne(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"color":{"primary":{"$type":"color","$value":"#000001"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	th, err := Load(dir)
	if err != nil || th.Primary != rgb(1) {
		t.Fatalf("Load: %v, primary %v", err, th)
	}
	if err := os.WriteFile(p, []byte(`{"x":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if th, err := Load(dir); err == nil || th != nil || !strings.Contains(err.Error(), p) {
		t.Fatalf("a bad file gives %v, %v", th, err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("a directory in the file's place is read")
	}
}

func TestARefusalIsATypedError(t *testing.T) {
	_, err := ParseTokens(bytes.NewReader([]byte(`{"x":1}`)))
	if !errors.Is(err, errTheme) {
		t.Fatalf("%v is not a theme error", err)
	}
}

func TestTheLargestFontSizeDrawsUnderGiosLimitAtAnyScale(t *testing.T) {
	big := TextStyle{Size: MaxDimension}
	for _, scale := range []float32{1, 1.5, 2, 3, 4} {
		if px := big.SizeSp(scale) * scale; px > MaxTextPx || px < MaxTextPx-1 {
			t.Errorf("at scale %g, %g sp draws at %g px, want %d", scale, big.Size, px, MaxTextPx)
		}
	}
	if got := (TextStyle{Size: 14}).SizeSp(2); got != 14 {
		t.Errorf("14 sp at scale 2 is %g sp, want it unchanged", got)
	}
}

func TestATokenInTheDeepestGroupCanBeReferenced(t *testing.T) {
	// MaxDepth groups and then the token: MaxDepth+1 names in its path.
	names := make([]string, MaxDepth+1)
	for i := range names {
		names[i] = "g" + strconv.Itoa(i)
	}
	var b strings.Builder
	b.WriteString(`{"$type":"color",`)
	for _, n := range names {
		b.WriteString(`"` + n + `":{`)
	}
	b.WriteString(`"$value":"#123456"`)
	b.WriteString(strings.Repeat("}", len(names)))
	b.WriteString(`,"color":{"primary":{"$value":"{` + strings.Join(names, ".") + `}"}}}`)
	th := mustParse(t, b.String())
	if got := th.Primary; got != (color.NRGBA{0x12, 0x34, 0x56, 0xff}) {
		t.Errorf("color.primary = %v, want the deepest token's #123456", got)
	}
}

// The built-in theme stays under half of each bound of a file (ui.md
// §15), so a user's file can hold all of it and as much again
// (plans/base-catalog-and-themes.md §4.3).
func TestTheBuiltInThemeIsUnderHalfOfEachBound(t *testing.T) {
	if n := len(builtin()); n > MaxTokens/2 {
		t.Errorf("the built-in theme has %d tokens, over %d", n, MaxTokens/2)
	}
	if n := len(Builtin().AppendJSON(nil)); n > MaxFile/2 {
		t.Errorf("the built-in theme's JSON is %d bytes, over %d", n, MaxFile/2)
	}
}

// The effects, the states and the paddings were constants in moseygui
// before they were tokens (B15): the built-in theme gives the values
// that it drew with, so the look does not change.
func TestTheEffectsAndStatesAreWhatMoseyguiDrewBefore(t *testing.T) {
	b := Builtin()
	nums := map[string][2]float64{
		"glow steps": {b.GlowSteps, 6}, "glow alpha": {b.GlowAlpha, 0.18},
		"button hover": {b.ButtonHover, 0.10}, "line height": {b.LineHeight, 1.5},
	}
	for name, c := range nums {
		if c[0] != c[1] {
			t.Errorf("%s is %v, want %v", name, c[0], c[1])
		}
	}
	// The tints were the focus colour at 0x1f and at half of it, 0x0f,
	// of 0xff.
	if got := b.Tint(); got != (color.NRGBA{0x5f, 0xe3, 0xb8, 0x1f}) {
		t.Errorf("the tint is %v", got)
	}
	if got := b.HoverTint(); got != (color.NRGBA{0x5f, 0xe3, 0xb8, 0x0f}) {
		t.Errorf("the hover tint is %v", got)
	}
	// In px with the pad of 4: a chip 8 by 2, a row 12 by 4, a button
	// 16 by 8 and a field 12 by 8.
	pads := map[string][2]Padding{
		"chip": {b.ChipPad, {2, 0.5}}, "row": {b.RowPad, {3, 1}},
		"button": {b.ButtonPad, {4, 2}}, "field": {b.FieldPad, {3, 2}},
	}
	for name, c := range pads {
		if c[0] != c[1] {
			t.Errorf("the %s's padding is %v, want %v", name, c[0], c[1])
		}
	}
}

func TestANumberTokenOutsideItsRangeIsRefused(t *testing.T) {
	cases := map[string]string{
		"an alpha over 1":         `{"state":{"selected":{"alpha":{"$type":"number","$value":1.5}}}}`,
		"a negative padding":      `{"chip":{"padding":{"x":{"$type":"number","$value":-1}}}}`,
		"steps that are not one":  `{"effect":{"glow":{"steps":{"$type":"number","$value":2.5}}}}`,
		"no steps":                `{"effect":{"glow":{"steps":{"$type":"number","$value":0}}}}`,
		"a reference too large":   `{"x":{"$type":"number","$value":9},"effect":{"glow":{"alpha":{"$value":"{x}"}}}}`,
		"a number as a dimension": `{"typography":{"line-height":{"$type":"dimension","$value":"2px"}}}`,
	}
	for name, s := range cases {
		if _, err := parse(t, s); err == nil {
			t.Errorf("%s: accepted\n%s", name, s)
		}
	}
	th := mustParse(t, `{"x":{"$type":"number","$value":0.5},"effect":{"glow":{"alpha":{"$value":"{x}"},"steps":{"$type":"number","$value":32}}}}`)
	if th.GlowAlpha != 0.5 || th.GlowSteps != 32 {
		t.Errorf("glow alpha %v, steps %v, want 0.5 and 32", th.GlowAlpha, th.GlowSteps)
	}
}

// The title bar, its window buttons and the status mark were constants
// in moseygui and in titlebar before they were tokens (B15): the
// built-in theme gives the values that they drew with.
func TestTheBarAndTheStatusMarkAreWhatMoseyguiDrewBefore(t *testing.T) {
	b := Builtin()
	white := rgb(0xffffff)
	bar := BarStyle{
		Text: white, Dim: color.NRGBA{0xff, 0xff, 0xff, 0x8c}, TextSize: FontSize,
		TitleWeight: 700, SubtitleWeight: 400, Pad: 4, BellFlash: 0.35, BellTime: 150 * time.Millisecond,
		Button: BarButtonStyle{Box: 34, Circle: 24, Gap: 3, Inset: 7, Stroke: 1.5,
			Fill: 0.10, Hover: 0.15, Press: 0.30, Shape: "circle"},
	}
	if b.Bar != bar {
		t.Errorf("the bar is %+v, want %+v", b.Bar, bar)
	}
	status := StatusStyle{Size: 16, Gap: 7, Stroke: 2, OK: rgb(0x33d17a), Error: rgb(0xe62d42),
		Glyph: white, SpinnerFade: 0.85, Track: 0.25, SpinnerSteps: 12, SpinnerTurn: time.Second}
	if b.Status != status {
		t.Errorf("the status mark is %+v, want %+v", b.Status, status)
	}
}

func TestABarButtonShapeOutsideItsSetIsRefused(t *testing.T) {
	if _, err := parse(t, `{"bar":{"button":{"shape":{"$type":"shape","$value":"square"}}}}`); err == nil {
		t.Error("a shape that moseygui does not draw is accepted")
	}
	if th := mustParse(t, `{"bar":{"button":{"shape":{"$type":"shape","$value":"circle"}}}}`); th.Bar.Button.Shape != "circle" {
		t.Errorf("the shape is %q", th.Bar.Button.Shape)
	}
}

// The menu and the terminal's margins and lines were constants in
// moseygui, menu, cursor and decor before they were tokens (B15): the
// built-in theme gives the values that they drew with.
func TestTheMenuAndTheTerminalAreWhatMoseyguiDrewBefore(t *testing.T) {
	b := Builtin()
	m := MenuStyle{
		Edge: color.NRGBA{0xff, 0xff, 0xff, 0x1c}, Shadow: color.NRGBA{A: 0x60}, Hover: color.NRGBA{0xff, 0xff, 0xff, 0x1c},
		ShortcutAlpha: 0.55, EdgeWidth: 1, ShadowOffset: 2, Pad: 0.4, Row: 1.75, Gap: 3,
	}
	if b.Menu != m {
		t.Errorf("the menu is %+v, want %+v", b.Menu, m)
	}
	// A shortcut was the text at 0x8c.
	if a := math.Round(0xff * b.Menu.ShortcutAlpha); a != 0x8c {
		t.Errorf("a shortcut's alpha is %v, want 0x8c", a)
	}
	if b.SidePad != 6 || b.LineRatio != 0.04 || b.CurlHeight != 0.075 || b.WrapShow != 2*time.Second {
		t.Errorf("side %v, line %v, curl %v, wrapped %v", b.SidePad, b.LineRatio, b.CurlHeight, b.WrapShow)
	}
}

// A bell's flash ends before the next may start, and a spinner turns at
// least each 100 ms, so neither draws without end.
func TestADurationTokenOutsideItsRangeIsRefused(t *testing.T) {
	cases := map[string]string{
		"a flash as long as the gap": `{"bar":{"bell-time":{"$type":"duration","$value":"500ms"}}}`,
		"a turn of no time":          `{"status":{"spinner-turn":{"$type":"duration","$value":"0ms"}}}`,
		"one spoke":                  `{"status":{"spinner-steps":{"$type":"number","$value":1}}}`,
	}
	for name, s := range cases {
		if _, err := parse(t, s); err == nil {
			t.Errorf("%s: accepted\n%s", name, s)
		}
	}
	th := mustParse(t, `{"bar":{"bell-time":{"$type":"duration","$value":"0.499s"}},"status":{"spinner-turn":{"$type":"duration","$value":"10s"}}}`)
	if th.Bar.BellTime != 499*time.Millisecond || th.Status.SpinnerTurn != 10*time.Second {
		t.Errorf("bell %v, turn %v", th.Bar.BellTime, th.Status.SpinnerTurn)
	}
}

// The trust colours and the frame were constants in titlebar and in
// moseygui before they were tokens (B15, B16): the built-in theme gives
// the values that they drew with.
func TestTheTrustColoursAndTheFrameAreWhatMoseyguiDrewBefore(t *testing.T) {
	b := Builtin()
	trust := TrustStyle{Root: rgb(0xe62d42), Container: rgb(0x3584e4), Remote: rgb(0x9141ac),
		Local: rgb(0x2e2e32), Lightness: 0.32, Chroma: 0.32}
	if b.Trust != trust {
		t.Errorf("the trust colours are %+v, want %+v", b.Trust, trust)
	}
	fr := FrameStyle{Text: rgb(0xf8f8f2), Dim: color.NRGBA{0xf8, 0xf8, 0xf2, 0x8c}, Panel: rgb(0x44475a),
		DimMix: 0.5, TextSize: FontSize, PadX: 12, PadY: 6, DotSize: 8, DotGap: 8, DotMix: 0.55}
	if b.Frame != fr {
		t.Errorf("the frame is %+v, want %+v", b.Frame, fr)
	}
}

// The parser has no check that the trust colours stay different (B16):
// the file is the user's own, on the client, and no surface sends a
// colour.
func TestAFileCanGiveEachTrustKindTheSameColour(t *testing.T) {
	th := mustParse(t, `{"trust":{"$type":"color","root":{"$value":"#808080"},"container":{"$value":"{trust.root}"},"remote":{"$value":"{trust.root}"},"local":{"$value":"{trust.root}"}}}`)
	if g := rgb(0x808080); th.Trust.Root != g || th.Trust.Container != g || th.Trust.Remote != g || th.Trust.Local != g {
		t.Errorf("the trust colours are %+v", th.Trust)
	}
}

// Both fonts are JetBrains Mono, the font inside moseygui, so the UI
// looks as it did before it had a font of its own (B14).
func TestBothFontsAreJetBrainsMono(t *testing.T) {
	b := Builtin()
	if b.UIFamily != "JetBrains Mono" || b.TerminalFamily != "JetBrains Mono" {
		t.Errorf("the UI's font is %q and the terminal's %q", b.UIFamily, b.TerminalFamily)
	}
	th := mustParse(t, `{"font":{"ui":{"family":{"$type":"fontFamily","$value":"system-ui"}}}}`)
	if th.UIFamily != "system-ui" || th.TerminalFamily != "JetBrains Mono" {
		t.Errorf("the UI's font is %q and the terminal's %q", th.UIFamily, th.TerminalFamily)
	}
}

// A Card is a fill by default and an edge with no fill when card.shape
// says "outlined"; another shape is refused. A Divider is a hairline of
// the edge's width (§4.1 of docs/plans/base-catalog-and-themes.md).
func TestACardIsAFillOrAnEdgeAndADividerIsAHairline(t *testing.T) {
	b := Builtin()
	c := b.Card()
	if c.Fill != b.SurfaceContainerHigh || c.Edge.A != 0 || c.Radius != b.RowRadius || c.Pad != (Padding{3, 3}) {
		t.Errorf("the built-in card = %+v", c)
	}
	if b.DividerThickness != b.Edge || b.DividerColour() != b.OutlineVariant {
		t.Errorf("the divider is %v in %v", b.DividerThickness, b.DividerColour())
	}
	th := mustParse(t, `{"card":{"shape":{"$type":"shape","$value":"outlined"}}}`)
	if c := th.Card(); c.Fill.A != 0 || c.Edge != th.OutlineVariant || c.Width != th.Edge {
		t.Errorf("an outlined card = %+v", c)
	}
	if _, err := parse(t, `{"card":{"shape":{"$type":"shape","$value":"shadow"}}}`); err == nil {
		t.Error("a card shape that moseygui does not draw is accepted")
	}
}

// B12: a bold run is the heavier of its Text's weight and
// typography.strong.weight, and inline code is on the chip's fill with
// the chip's corner, with no space above and below, so a line with code
// is no higher than one without.
func TestTheMarksOfATextAreTokens(t *testing.T) {
	b := Builtin()
	if b.Strong(b.Body.Weight) != 700 || b.Strong(900) != 900 {
		t.Errorf("bold is %d in the body, %d at 900", b.Strong(b.Body.Weight), b.Strong(900))
	}
	if c := b.Code(); c.Fill != b.SurfaceContainerHigh || c.Radius != b.ChipRadius || c.Pad != (Padding{1, 0}) {
		t.Errorf("the built-in code = %+v", c)
	}
	th := mustParse(t, `{"typography":{"strong":{"weight":{"$type":"fontWeight","$value":600}}},"code":{"fill":{"$type":"color","$value":"#102030"}}}`)
	if th.Strong(400) != 600 || th.Code().Fill != (color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff}) {
		t.Errorf("a file's marks: %d, %+v", th.Strong(400), th.Code())
	}
}

// icon.set takes the name of each set of the registry and nothing else,
// and the built-in theme names Material Symbols at A2UI's 24 px (B11).
func TestIconSetNamesASetOfTheRegistry(t *testing.T) {
	if !slices.Equal(iconSets, icons.Names()) {
		t.Errorf("icon.set takes %v; the registry has %v", iconSets, icons.Names())
	}
	if b := Builtin(); b.IconSet != icons.MaterialSymbols || b.IconSize != 24 {
		t.Errorf("the built-in icons are %q at %v", b.IconSet, b.IconSize)
	}
	if _, err := parse(t, `{"icon":{"set":{"$type":"shape","$value":"sf-symbols"}}}`); err == nil {
		t.Error("a set that the registry does not have is accepted")
	}
}

// A CheckBox is a box by default and a switch when
// control.checkbox.shape says so; another shape is refused (§4.1 and
// §4.4 of docs/plans/base-catalog-and-themes.md). A checked one takes the
// primary colour, so it follows color.primary.
// A Slider's track, thumb and colours come from the theme.
func TestASlidersLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	if s := b.Slider(); s.Track != 4 || s.Thumb != 20 || s.Gap != 8 || s.Done != b.Primary || s.Rest != b.SecondaryContainer || s.Handle != b.Primary {
		t.Errorf("the built-in Slider = %+v", s)
	}
	th := mustParse(t, `{"control":{"slider":{"thumb":{"$type":"dimension","$value":{"value":28,"unit":"px"}}}}}`)
	if s := th.Slider(); s.Thumb != 28 || s.Track != 4 {
		t.Errorf("a theme's Slider = %+v", s)
	}
}

// A ChoicePicker's marks and chips come from the theme, and each
// display style's look is a closed enum with one value in v1.
func TestAChoicePickersLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	if b.ChoiceListShape != "marks" || b.ChoiceChipsShape != "outlined" {
		t.Errorf("the shapes %q, %q", b.ChoiceListShape, b.ChoiceChipsShape)
	}
	if m := b.ChoiceMark(true, true); m.Round || m.Fill != b.Primary || m.Mark != b.OnPrimary || m.Size != 18 {
		t.Errorf("a chosen check box %+v", m)
	}
	if m := b.ChoiceMark(false, true); !m.Round || m.Radius != 9 || m.Dot != 8 || m.Edge != b.Primary || m.Mark != b.Primary {
		t.Errorf("a chosen radio button %+v", m)
	}
	if m := b.ChoiceMark(false, false); m.Edge != b.OnSurfaceVariant || m.Mark.A != 0 {
		t.Errorf("a clear radio button %+v", m)
	}
	if c := b.Chip(true); c.H != 32 || c.Pad != 12 || c.Radius != 8 || c.Fill != b.SecondaryContainer || c.Text != b.OnSecondaryContainer {
		t.Errorf("a chosen chip %+v", c)
	}
	if c := b.Chip(false); c.Fill.A != 0 || c.Edge != b.Outline {
		t.Errorf("a clear chip %+v", c)
	}
	for _, bad := range []string{
		`{"choice":{"list":{"shape":{"$type":"shape","$value":"chips"}}}}`,
		`{"choice":{"chips":{"shape":{"$type":"shape","$value":"marks"}}}}`,
	} {
		if _, err := parse(t, bad); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestACheckBoxIsABoxOrASwitchFromTheTheme(t *testing.T) {
	b := Builtin()
	on, off := b.CheckBox(true), b.CheckBox(false)
	if on.Shape != "box" || on.W != 18 || on.H != 18 || on.Fill != b.Primary || on.Mark != b.OnPrimary || on.Edge.A != 0 {
		t.Errorf("a checked box = %+v", on)
	}
	if off.Fill.A != 0 || off.Edge != b.OnSurfaceVariant || off.Width != b.Ring || off.Gap != 8 {
		t.Errorf("a clear box = %+v", off)
	}
	th := mustParse(t, `{"control":{"checkbox":{"shape":{"$type":"shape","$value":"switch"}}}}`)
	on, off = th.CheckBox(true), th.CheckBox(false)
	if on.Shape != "switch" || on.W != 36 || on.H != 20 || on.Radius != 10 || on.Inset != 3 || on.Fill != th.Primary {
		t.Errorf("a checked switch = %+v", on)
	}
	if off.Fill != th.SecondaryContainer || off.Edge != th.Outline || off.Mark != th.OnSurfaceVariant {
		t.Errorf("a clear switch = %+v", off)
	}
	if _, err := parse(t, `{"control":{"checkbox":{"shape":{"$type":"shape","$value":"toggle"}}}}`); err == nil {
		t.Error("a CheckBox shape that moseygui does not draw is accepted")
	}
}

// A Tabs strip's look comes from the theme: the built-in theme draws an
// underline, and tabs.shape takes only its three looks.
func TestATabsLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	st := b.Tabs()
	if st.Shape != "underline" || st.H != 48 || st.Pad != 16 || st.Indicator != 3 || st.Line != b.OutlineVariant {
		t.Errorf("the strip %+v", st)
	}
	if a := b.Tab(true); a.Text != b.Primary || a.Mark != b.Primary || a.Fill.A != 0 {
		t.Errorf("an active tab %+v", a)
	}
	if i := b.Tab(false); i.Text != b.OnSurfaceVariant || i.Mark.A != 0 || i.Fill.A != 0 {
		t.Errorf("an inactive tab %+v", i)
	}
	pill, err := parse(t, `{"tabs":{"shape":{"$type":"shape","$value":"pill"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if a := pill.Tab(true); a.Fill != pill.SecondaryContainer || a.Text != pill.OnSecondaryContainer || pill.Tabs().Line.A != 0 {
		t.Errorf("an active pill %+v", a)
	}
	if _, err := parse(t, `{"tabs":{"shape":{"$type":"shape","$value":"chips"}}}`); err == nil {
		t.Error("tabs.shape takes chips")
	}
}

// A Modal's look comes from the theme: the built-in theme draws a dialog
// over a scrim of black at 32%, and modal.shape takes only the looks
// that moseygui draws.
func TestAModalsLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	st := b.Modal()
	if st.Shape != "dialog" || st.Scrim != (color.NRGBA{A: 0x52}) || st.Fill != b.SurfaceContainerHigh || st.Edge != b.OutlineVariant ||
		st.Radius != b.WindowRadius || st.Pad != 24 || st.MinWidth != 280 || st.MaxWidth != 560 || st.Close != 40 || st.Glyph != b.IconSize {
		t.Errorf("the Modal %+v", st)
	}
	red, err := parse(t, `{"color":{"scrim":{"$type":"color","$value":"#ff000080"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if red.Modal().Scrim != (color.NRGBA{R: 0xff, A: 0x80}) {
		t.Errorf("the scrim %v", red.Modal().Scrim)
	}
	if _, err := parse(t, `{"modal":{"shape":{"$type":"shape","$value":"sheet"}}}`); err == nil {
		t.Error("modal.shape takes a look that moseygui does not draw")
	}
}

// A number TextField's error edge comes from the theme: Adwaita's red, as
// wide as the focus ring, and a theme file can change both.
func TestAFieldsErrorEdgeComesFromTheTheme(t *testing.T) {
	b := Builtin()
	if b.Error != b.Status.Error || b.FieldErrorEdge != b.Ring {
		t.Errorf("the error edge is %v at %v", b.Error, b.FieldErrorEdge)
	}
	th, err := parse(t, `{"color":{"error":{"$type":"color","$value":"#ff8800"}},"control":{"field":{"error-edge":{"$type":"dimension","$value":{"value":3,"unit":"px"}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if th.Error != (color.NRGBA{R: 0xff, G: 0x88, A: 0xff}) || th.FieldErrorEdge != 3 {
		t.Errorf("the theme file's error edge is %v at %v", th.Error, th.FieldErrorEdge)
	}
}

// A longText field's box is at least 3 lines high and its tab stops are
// every 8 characters by default; a theme file changes both, within their
// ranges, and only to whole numbers.
func TestALongTextFieldsLinesAndTabStopsComeFromTheTheme(t *testing.T) {
	b := Builtin()
	if b.FieldLongLines != 3 || b.FieldTabSize != 8 {
		t.Errorf("the built-in theme gives %v lines and tab stops of %v", b.FieldLongLines, b.FieldTabSize)
	}
	th, err := parse(t, `{"control":{"field":{"long":{"lines":{"$type":"number","$value":5}},"tab-size":{"$type":"number","$value":4}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if th.FieldLongLines != 5 || th.FieldTabSize != 4 {
		t.Errorf("the theme file gives %v lines and tab stops of %v", th.FieldLongLines, th.FieldTabSize)
	}
	for _, bad := range []string{
		`{"control":{"field":{"long":{"lines":{"$type":"number","$value":0}}}}}`,
		`{"control":{"field":{"long":{"lines":{"$type":"number","$value":2.5}}}}}`,
		`{"control":{"field":{"tab-size":{"$type":"number","$value":17}}}}`,
	} {
		if _, err := parse(t, bad); err == nil {
			t.Errorf("%s is taken", bad)
		}
	}
}

// A DateTimeInput's look comes from the theme: 40 px days 8 px from the
// field, Material 3's colours, and a theme file can change each value.
func TestADateTimeInputsLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	s := b.Date()
	if s.Cell != 40 || s.Gap != 8 || s.Chosen != b.Primary || s.OnChosen != b.OnPrimary || s.Today != b.Primary ||
		s.Text != b.OnSurface || s.Disabled.A >= b.OnSurface.A || s.Segment != b.Tint() {
		t.Errorf("the built-in look is %+v", s)
	}
	th, err := parse(t, `{"control":{"date":{"cell":{"$type":"dimension","$value":{"value":32,"unit":"px"}},"disabled":{"$type":"number","$value":0.5}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s := th.Date(); s.Cell != 32 || s.Disabled.A != uint8(math.Round(float64(th.OnSurface.A)*0.5)) {
		t.Errorf("the theme file's look is %+v", s)
	}
}

// A ProgressBar's look comes from the theme: a 4 px track with round
// ends, Material 3's colours, and a fill of 40% that slides in 2 s. A
// theme file can change each value, and a share of 0, which would draw
// no fill, is refused.
func TestAProgressBarsLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	s := b.Progress()
	if s.Track != 4 || s.Radius != 2 || s.Fill != b.Primary || s.Rest != b.SecondaryContainer || s.Share != 0.4 || s.Cycle != 2*time.Second {
		t.Errorf("the built-in look is %+v", s)
	}
	th, err := parse(t, `{"control":{"progress":{"track":{"$type":"dimension","$value":{"value":8,"unit":"px"}},`+
		`"cycle":{"$type":"duration","$value":{"value":900,"unit":"ms"}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s := th.Progress(); s.Track != 8 || s.Cycle != 900*time.Millisecond || s.Share != 0.4 {
		t.Errorf("the theme file's look is %+v", s)
	}
	if _, err := parse(t, `{"control":{"progress":{"share":{"$type":"number","$value":0}}}}`); err == nil {
		t.Error("control.progress.share takes 0")
	}
}

// A ColorPicker's look comes from the theme: a swatch of 40 px with a
// Button's corner, a TextField's edge and the field's error edge, and its
// parts 8 px apart. A theme file can change each value.
func TestAColorPickersLookComesFromTheTheme(t *testing.T) {
	b := Builtin()
	s := b.Colour()
	if s.Swatch != 40 || s.Radius != b.ButtonRadius || s.Gap != 8 || s.Edge != b.Outline || s.Width != b.Edge ||
		s.Error != b.Error || s.ErrorWidth != b.FieldErrorEdge {
		t.Errorf("the built-in look is %+v", s)
	}
	th, err := parse(t, `{"control":{"colour":{"swatch":{"$type":"dimension","$value":{"value":24,"unit":"px"}}}},`+
		`"radius":{"swatch":{"$type":"dimension","$value":{"value":0,"unit":"px"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s := th.Colour(); s.Swatch != 24 || s.Radius != 0 || s.Gap != 8 {
		t.Errorf("the theme file's look is %+v", s)
	}
}

// A FileChooser's look comes from the theme: at most 360 px high. A
// theme file can change it.
func TestAFileChoosersLookComesFromTheTheme(t *testing.T) {
	if s := Builtin().File(); s.Height != 360 {
		t.Errorf("the built-in look is %+v", s)
	}
	th, err := parse(t, `{"control":{"file":{"height":{"$type":"dimension","$value":{"value":200,"unit":"px"}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s := th.File(); s.Height != 200 {
		t.Errorf("the theme file's look is %+v", s)
	}
}

// A List's least height comes from the theme: 1 row. A theme file can
// change it, and a value that is not a whole number from 1 to 16 is
// refused.
func TestAListsLeastRowsComeFromTheTheme(t *testing.T) {
	if n := Builtin().ListMinRows; n != 1 {
		t.Errorf("the built-in least rows are %v", n)
	}
	th, err := parse(t, `{"control":{"list":{"min-rows":{"$type":"number","$value":4}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if n := th.ListMinRows; n != 4 {
		t.Errorf("the theme file's least rows are %v", n)
	}
	for _, v := range []string{"0", "17", "2.5"} {
		if _, err := parse(t, `{"control":{"list":{"min-rows":{"$type":"number","$value":`+v+`}}}}`); err == nil {
			t.Errorf("least rows of %s were taken", v)
		}
	}
}
