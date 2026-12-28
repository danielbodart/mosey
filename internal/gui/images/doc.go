// Package images decodes the picture of an A2UI Image for moseygui, and
// keeps the decoded pictures of a window in a small cache (B2, §3.5 and
// §4.1 of docs/plans/base-catalog-and-themes.md, ui.md §7).
//
// ui/a2ui checks a picture's header on the server and on the client:
// its type, its bytes and its size in pixels (a2ui.Image). The pixels
// are decoded only here, where they are drawn, so that proto never
// spends the time or the memory of a full decode. Decode reads the
// header again before it decodes any pixel, so it holds the pixel bound
// itself and does not trust its caller.
//
// The decoders are the standard library's image/png and image/jpeg
// only: no new Go module and no C library. moseygui fetches nothing, so
// a picture is only ever the bytes that a surface holds.
//
// It is pure Go with no Gio, so that the root module's tests and fuzz
// targets cover it, as for internal/gui/view. moseygui keeps its Gio
// handle of each picture as the cache's value.
package images
