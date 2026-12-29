// Package oklch converts colours between 8-bit sRGB, the "#rrggbb" text
// form and OKLCH, the polar form of OKLab.
//
// OKLab is Björn Ottosson's space, from "A perceptual color space for
// image processing" (2020, bottosson.github.io/posts/oklab). He put the
// formulas in the public domain. CSS Color 4 (§9.2, "Oklab and OkLCh")
// uses the same space and the same matrices.
// In OKLCH, a step of lightness or of hue looks about the same size
// everywhere, so a slider on each part is a good colour control.
//
// Two users need it. The title bar makes its trust colours from an
// accent colour with GNOME Console's rule: set the lightness and scale
// the chroma (internal/gui/titlebar). The ColorPicker shows a colour as
// three sliders, L, C and h, and a "#rrggbb" field
// (docs/plans/base-catalog-and-themes.md §4.1).
//
// Not every OKLCH value is an sRGB colour. Gamut maps one that is outside:
// it keeps the lightness and the hue, and reduces the chroma until the
// colour fits. That is the core of CSS Color 4's "CSS Gamut Mapping to an
// RGB Destination" (§14.2). We do not do that algorithm's "just noticeable
// difference" step, which lets a colour clip a little to keep more
// chroma: a plain search on chroma keeps the hue exactly, and the
// ColorPicker's chroma slider then shows the chroma that the colour has.
//
// ParseHex reads a value that a remote owner sends, so it is attacker
// input: it takes exactly "#" and six hex digits, and nothing else. The
// digits can be in either case, as CSS Color 4 §5.2 says; FormatHex
// writes lower case. A
// fuzz target checks it against strconv.
//
// The package is pure Go, with no Gio and no cgo, so the root module's
// tests cover it.
package oklch
