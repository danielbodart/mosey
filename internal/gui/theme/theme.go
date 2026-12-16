package theme

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/danielbodart/mosey/internal/screen"
)

// FileName is the theme file in the user's config directory, under
// mosey/ (ui.md §7.2).
const FileName = "theme.json"

// Path is the theme file's path, from userenv.Dirs.Config, or "" when
// there is no config directory. Only main reads the environment, so the
// caller passes the directory down (AGENTS.md, internal/userenv).
func Path(configDir string) string {
	if configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "mosey", FileName)
}

// Theme is one checked theme, each token that moseygui draws with
// resolved to its value. It is never changed in place: a new file gives
// a new Theme, so a window's frame can hold one while the watch reads
// the next.
type Theme struct {
	// The terminal's colours (G6, G7).
	Foreground, Background, Cursor, Selection, Match color.NRGBA
	// Palette is the 256 colours of the indexed palette: the theme's 16
	// ANSI colours, then xterm's 6x6x6 cube and its grey ramp, which a
	// theme does not change.
	Palette [256]color.NRGBA
	// The surfaces' colours, by Material Design 3's names (ui.md §7.2).
	// Focus is the colour of the focus ring and of a selected row's tint.
	Surface, SurfaceContainer, SurfaceContainerHigh, OnSurface, OnSurfaceVariant color.NRGBA
	Primary, OnPrimary, SecondaryContainer, OnSecondaryContainer                 color.NRGBA
	Focus, Outline, OutlineVariant                                               color.NRGBA
	// The sizes, in dp: Pad is the space around each Text and Button,
	// Gap the space between the surfaces of one place, RowHeight a row's
	// least height, the radii the corners of a window, a row, a button
	// and a chip, Ring the width of the focus ring and Edge the width of
	// the hairline edge.
	Pad, Gap, RowHeight                               float64
	WindowRadius, RowRadius, ButtonRadius, ChipRadius float64
	Ring, Edge                                        float64
	// The text of each variant of Text (ui.md §7).
	Body, Caption, Title TextStyle
}

// TextStyle is the size, in sp, and the weight, from 1 to 1000 as in
// CSS, of a variant of text.
type TextStyle struct {
	Size   float64
	Weight int
}

// known is each token that moseygui draws with, its type, and where it
// goes in a Theme. A file can hold other tokens, for its references, but
// it cannot give one of these another type.
var known = func() []knownToken {
	k := []knownToken{
		col("terminal.foreground", func(t *Theme) *color.NRGBA { return &t.Foreground }),
		col("terminal.background", func(t *Theme) *color.NRGBA { return &t.Background }),
		col("terminal.cursor", func(t *Theme) *color.NRGBA { return &t.Cursor }),
		col("terminal.selection", func(t *Theme) *color.NRGBA { return &t.Selection }),
		col("terminal.match", func(t *Theme) *color.NRGBA { return &t.Match }),
		col("color.surface", func(t *Theme) *color.NRGBA { return &t.Surface }),
		col("color.surface-container", func(t *Theme) *color.NRGBA { return &t.SurfaceContainer }),
		col("color.surface-container-high", func(t *Theme) *color.NRGBA { return &t.SurfaceContainerHigh }),
		col("color.on-surface", func(t *Theme) *color.NRGBA { return &t.OnSurface }),
		col("color.on-surface-variant", func(t *Theme) *color.NRGBA { return &t.OnSurfaceVariant }),
		col("color.primary", func(t *Theme) *color.NRGBA { return &t.Primary }),
		col("color.on-primary", func(t *Theme) *color.NRGBA { return &t.OnPrimary }),
		col("color.secondary-container", func(t *Theme) *color.NRGBA { return &t.SecondaryContainer }),
		col("color.on-secondary-container", func(t *Theme) *color.NRGBA { return &t.OnSecondaryContainer }),
		col("color.focus", func(t *Theme) *color.NRGBA { return &t.Focus }),
		col("color.outline", func(t *Theme) *color.NRGBA { return &t.Outline }),
		col("color.outline-variant", func(t *Theme) *color.NRGBA { return &t.OutlineVariant }),
		dim("spacing.pad", func(t *Theme) *float64 { return &t.Pad }),
		dim("spacing.gap", func(t *Theme) *float64 { return &t.Gap }),
		dim("size.row", func(t *Theme) *float64 { return &t.RowHeight }),
		dim("radius.window", func(t *Theme) *float64 { return &t.WindowRadius }),
		dim("radius.row", func(t *Theme) *float64 { return &t.RowRadius }),
		dim("radius.button", func(t *Theme) *float64 { return &t.ButtonRadius }),
		dim("radius.chip", func(t *Theme) *float64 { return &t.ChipRadius }),
		dim("border.focus", func(t *Theme) *float64 { return &t.Ring }),
		dim("border.edge", func(t *Theme) *float64 { return &t.Edge }),
		dim("typography.body.size", func(t *Theme) *float64 { return &t.Body.Size }),
		wgt("typography.body.weight", func(t *Theme) *int { return &t.Body.Weight }),
		dim("typography.caption.size", func(t *Theme) *float64 { return &t.Caption.Size }),
		wgt("typography.caption.weight", func(t *Theme) *int { return &t.Caption.Weight }),
		dim("typography.title.size", func(t *Theme) *float64 { return &t.Title.Size }),
		wgt("typography.title.weight", func(t *Theme) *int { return &t.Title.Weight }),
	}
	for i := range 16 {
		k = append(k, col(ansiPath(i), func(t *Theme) *color.NRGBA { return &t.Palette[i] }))
	}
	return k
}()

type knownToken struct {
	path string
	typ  Type
	set  func(*Theme, any)
	get  func(*Theme) any
}

func col(p string, f func(*Theme) *color.NRGBA) knownToken {
	return knownToken{p, Color, func(t *Theme, v any) { *f(t) = v.(color.NRGBA) }, func(t *Theme) any { return *f(t) }}
}

func dim(p string, f func(*Theme) *float64) knownToken {
	return knownToken{p, Dimension, func(t *Theme, v any) { *f(t) = v.(float64) }, func(t *Theme) any { return *f(t) }}
}

func wgt(p string, f func(*Theme) *int) knownToken {
	return knownToken{p, FontWeight, func(t *Theme, v any) { *f(t) = v.(int) }, func(t *Theme) any { return *f(t) }}
}

// builtinTheme is the built-in theme, resolved once.
var builtinTheme = func() *Theme {
	t, err := build(builtin())
	if err != nil {
		panic("the built-in theme is refused: " + err.Error())
	}
	return t
}()

// Builtin is the built-in theme: Dracula (G6) for the terminal, and
// direction B for the surfaces. The caller must not
// change it.
func Builtin() *Theme { return builtinTheme }

// Load reads the theme file under configDir (Path). With no config
// directory, or no file, the theme is the built-in one. A refused file
// gives an error and no theme: the caller keeps the theme that it shows,
// and shows the error (ui.md §7.2).
func Load(configDir string) (*Theme, error) {
	p := Path(configDir)
	if p == "" {
		return Builtin(), nil
	}
	// Only a regular file, opened with no wait, as layout.Load reads the
	// layout file: a FIFO in its place would stop every later read of
	// the watch.
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return Builtin(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the theme file: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading the theme file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("reading the theme file: %s is not a regular file", p)
	}
	t, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("reading the theme file %s: %w", p, err)
	}
	return t, nil
}

// Parse reads a theme file, puts its tokens over the built-in ones, and
// resolves each token (ui.md §7.2). A reference to a token that does not
// exist, a cycle of references, a path that is both a token and a group,
// and a token that moseygui draws with of another type are refused. It
// holds nothing between calls, so a refused file changes no state.
func Parse(r io.Reader) (*Theme, error) {
	file, err := ParseTokens(r)
	if err != nil {
		return nil, err
	}
	all := builtin()
	for p, t := range file {
		all[p] = t
	}
	return build(all)
}

// build resolves all and makes the Theme of its known tokens.
func build(all Tokens) (*Theme, error) {
	// A path that is a token and also a group, such as a file's
	// spacing.pad.x over the built-in spacing.pad: the format has no
	// token with children. Sorted, so that the error names one path
	// whatever the map's order.
	paths := slices.Sorted(func(yield func(string) bool) {
		for p := range all {
			if !yield(p) {
				return
			}
		}
	})
	for _, p := range paths {
		for i := range len(p) {
			if p[i] == '.' {
				if _, ok := all[p[:i]]; ok {
					return nil, refuse("%s is a token, and %s is in it", p[:i], p)
				}
			}
		}
	}
	memo := map[string]Token{}
	for _, p := range paths {
		if _, err := resolve(all, p, memo); err != nil {
			return nil, err
		}
	}
	t := &Theme{}
	for _, k := range known {
		v := memo[k.path]
		if v.Type != k.typ {
			return nil, refuse("%s is a %v, not a %v", k.path, v.Type, k.typ)
		}
		k.set(t, v.Value)
	}
	cube(&t.Palette)
	return t, nil
}

// resolve is p's value: its own, or the one of the token that its
// reference names, to the end of the chain. A token with a type and a
// reference must name a token of that type. memo holds each token
// already resolved, so the work is linear in the tokens.
func resolve(all Tokens, p string, memo map[string]Token) (Token, error) {
	if v, ok := memo[p]; ok {
		return v, nil
	}
	var chain []string
	cur := p
	var v Token
	for {
		if m, ok := memo[cur]; ok {
			v = m
			break
		}
		if slices.Contains(chain, cur) {
			return Token{}, refuse("a cycle of references: %s", strings.Join(append(chain, cur), " -> "))
		}
		t, ok := all[cur]
		if !ok {
			return Token{}, refuse("%s names %s, which is not a token", chain[len(chain)-1], cur)
		}
		chain = append(chain, cur)
		if t.Ref == "" {
			v = t
			break
		}
		cur = t.Ref
	}
	for _, c := range chain {
		if want := all[c].Type; want != NoType && want != v.Type {
			return Token{}, refuse("%s is a %v, and names a %v", c, want, v.Type)
		}
		memo[c] = v
	}
	return v, nil
}

// cube sets the colours past the 16 of the theme: xterm's 6x6x6 cube and
// its grey ramp.
func cube(p *[256]color.NRGBA) {
	// xterm's cube levels: 0, then 95 to 255 in steps of 40.
	level := func(i int) uint8 {
		if i == 0 {
			return 0
		}
		return uint8(55 + 40*i)
	}
	for i := range 216 {
		p[16+i] = color.NRGBA{R: level(i / 36), G: level(i / 6 % 6), B: level(i % 6), A: 0xff}
	}
	// xterm's grey ramp: 8 to 238 in steps of 10.
	for i := range 24 {
		v := uint8(8 + 10*i)
		p[232+i] = color.NRGBA{R: v, G: v, B: v, A: 0xff}
	}
}

// AppendJSON appends t as a theme file: each token that moseygui draws
// with, as a value with its type. Parse reads it back to t.
func (t *Theme) AppendJSON(b []byte) []byte {
	root := map[string]any{}
	for _, k := range known {
		names := strings.Split(k.path, ".")
		g := root
		for _, n := range names[:len(names)-1] {
			next, ok := g[n].(map[string]any)
			if !ok {
				next = map[string]any{}
				g[n] = next
			}
			g = next
		}
		var v any
		switch x := k.get(t).(type) {
		case color.NRGBA:
			v = fmt.Sprintf("#%02x%02x%02x%02x", x.R, x.G, x.B, x.A)
		case float64:
			v = map[string]any{"value": x, "unit": "px"}
		case int:
			v = x
		}
		g[names[len(names)-1]] = map[string]any{"$type": k.typ.String(), "$value": v}
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		panic("encoding a theme: " + err.Error())
	}
	return append(append(b, out...), '\n')
}

// Resolve is the colour a pixel gets for c, with def for DefaultColor.
func (t *Theme) Resolve(c screen.Color, def color.NRGBA) color.NRGBA {
	if i, ok := c.IsPalette(); ok {
		return t.Palette[i]
	}
	if r, g, b, ok := c.IsRGB(); ok {
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}
	}
	return def
}

// Reported is the theme as screen colours: the foreground, the
// background, the 16 ANSI colours and the cursor, as the client reports
// them to the server (G7), so that a program's OSC 10, 11, 4 and 12
// queries get what the window draws [D: Dan, 2026-12-13].
func (t *Theme) Reported() screen.Colors {
	c := screen.Colors{Foreground: toScreen(t.Foreground), Background: toScreen(t.Background), Cursor: toScreen(t.Cursor)}
	for i := range c.Palette {
		c.Palette[i] = toScreen(t.Palette[i])
	}
	return c
}

func toScreen(c color.NRGBA) screen.Color { return screen.RGB(c.R, c.G, c.B) }
