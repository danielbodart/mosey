package main

import (
	"embed"
	"fmt"

	"gioui.org/font"
	"gioui.org/font/opentype"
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

// typeface is the family name inside the font files.
const typeface = "JetBrains Mono"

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
