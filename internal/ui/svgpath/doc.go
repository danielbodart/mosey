// Package svgpath reads SVG path data: the "d" attribute of an SVG path
// [SVG 1.1 §8.3, SVG 2 §9.3]. An Icon's svgPath is such data, drawn in a
// 24 by 24 box [A2UI basic catalog, Icon], and the built-in icon set of
// internal/gui/icons is stored as such data (B11 of
// docs/plans/base-catalog-and-themes.md).
//
// Parse gives the path as a small set of absolute segments: a move, a
// line, a quadratic or a cubic Bézier curve, and a close. It turns the
// relative commands, the horizontal and vertical lines, the smooth
// curves and the elliptical arcs into these, so that a renderer draws
// four kinds of segment and nothing else. An arc becomes up to four
// cubic curves, by the endpoint-to-centre conversion of SVG 1.1
// Appendix F.6.5 and F.6.6. The rules are written here from those specs,
// in our own words.
//
// The data is hostile: an owner's surface sends it, and a2ui checks a
// literal one on the server and on the client. So Parse bounds its input
// (MaxBytes) and its result (MaxSegments), bounds each coordinate
// (MaxCoord), and refuses the whole path at its first error. SVG itself
// draws a path up to its first error; mosey refuses it, so that a path
// either draws as written or not at all. Format writes the segments back
// as path data, and a fuzz target holds the round trip.
//
// It is in internal/ui, not internal/gui, because ui/a2ui checks a
// literal svgPath, and mosey's server links ui/a2ui; it is pure Go with
// no data, so the server links no icons.
package svgpath
