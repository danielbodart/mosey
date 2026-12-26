package main

import (
	"embed"
	"fmt"

	"gioui.org/font"
	"gioui.org/font/opentype"

	"github.com/danielbodart/mosey/internal/gui/theme"
)

// The font is JetBrains Mono 2.304 (SIL OFL 1.1, fonts/OFL.txt), its four
// static styles, inside the binary (G6). Only GNOME has a system
// monospace setting, so a built-in font is the only way to look the same
// on every platform, as Ghostty and WezTerm do. The files are in the
// repository so that a plain go build works on every platform. A release
// carries OFL.txt.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

// fontRole is what a font is for: the UI's text, in the surfaces, the
// frames and the title bar (font.ui.family), or the terminal's
// (font.terminal.family). Both are JetBrains Mono in the built-in theme,
// the family name inside the font files, so nothing looks different
// (B14); a native look names its own UI font (plans/base-catalog-and-
// themes.md §4.4).
type fontRole uint8

const (
	roleUI fontRole = iota
	roleTerminal
)

// face is the font of role in the theme th, in its normal weight and
// style. "system-ui" is the OS's UI font. moseygui does not read the
// OS's setting yet, so it asks Gio for its generic sans-serif, the
// nearest that Gio knows.
func face(th *theme.Theme, role fontRole) font.Font {
	fam := th.UIFamily
	if role == roleTerminal {
		fam = th.TerminalFamily
	}
	if fam == "system-ui" {
		fam = "sans-serif"
	}
	// theme refuses a family with a comma, a quote or a backslash, so
	// Gio reads it as one name, not a list.
	return font.Font{Typeface: font.Typeface(fam)}
}

// fonts parses the embedded styles. A rune none of them has comes from a
// system font that has it (Gio's fallback).
func fonts() ([]font.FontFace, error) {
	entries, err := fontFiles.ReadDir("fonts")
	if err != nil {
		return nil, fmt.Errorf("reading the embedded fonts: %w", err)
	}
	var faces []font.FontFace
	for _, e := range entries {
		b, err := fontFiles.ReadFile("fonts/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.Name(), err)
		}
		f, err := opentype.ParseCollection(b)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", e.Name(), err)
		}
		faces = append(faces, f...)
	}
	return faces, nil
}
