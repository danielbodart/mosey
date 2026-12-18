// Package galleyask puts moseygui's UI grant (docs/spec/ui.md §3.4) to
// the user's galley, the window where the family's questions stack
// (PLAN D16, D17). The grant is a local trust decision, so the local
// galley asks it when galley is there [D: Dan, 2026-12-16, step 26 (4)].
//
// It speaks galley's own protocol on the user's own socket,
// $XDG_RUNTIME_DIR/galley/sock, as `galley --question --no-markup
// --ok-label=Allow --cancel-label=Refuse` does. That is galley's way for
// a program of the user's own to ask, as sudo's askpass and chase's
// approver do. galley's services socket is for system users only: it
// admits a caller by its uid, and moseygui runs as the user, so it has
// no uid of its own to be admitted by [D: Claude, 2026-12-18]. The
// checks are those of galley's own client (its internal/client.Dial):
// the socket's directory is this user's alone, and the process that
// listens runs as this user. A process of this user could pass those
// checks, but it could also write MoseyForwardUI allow into the user's
// ssh config, so a stronger check would protect nothing.
//
// The package is a small client written from galley's wire format, not
// an import of galley's module: D17 allows no hard dependency on
// galley, and a question needs only four of its fields.
//
// It is in the root module, not in cmd/moseygui, so that mise run check
// tests it and fuzzes its reading of the window's lines.
package galleyask
