// Package icons holds moseygui's built-in icon sets, as path data that
// internal/ui/svgpath reads, and the registry that the theme's icon.set
// names one from (B11 and §4.4 of docs/plans/base-catalog-and-themes.md,
// ui.md §7.2).
//
// v1 has one set, Material Symbols, for the names of A2UI v1.0's Icon
// [A2UI basic catalog, Icon]: the outlined style at 24 px, weight 400,
// grade 0 and fill 1, as A2UI's own web renderer draws them. The data is
// Google's, under the Apache License 2.0 (LICENSE, DEPENDENCIES.md), and
// scripts/material-symbols.sh writes material.go from Google's files at
// a pinned commit. There is no font and no new Go module: an icon is a
// path, which moseygui fills with clip.Path in the colour of the text
// round it.
//
// A set is a registry entry, not code, so that a native look can name
// its own set later (SF Symbols, Fluent, Adwaita), and a component
// never asks which platform it runs on (§4.4 of the plan).
//
// It is pure Go with no Gio, so that the root module's tests cover it,
// as for internal/gui/view.
package icons
