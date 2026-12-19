// Package passphrase makes the passphrase question of ui.md §7.5 as a
// local surface of catalog v1: the prompt of mosey's own SSH (ssh.md
// §4.3.1), a SecretField, and Cancel, Show and OK, in the group
// `consent`. moseygui shows it when it has no terminal to ask on, as it
// shows the copy question (internal/gui/consent) [D: Dan, 2026-12-19].
//
// The value never goes into the surface: the field's characters are in a
// secret.Entry, and OK gives them to the waiting login through a channel
// in the process. So the value is in no action event, data model or log
// (ui.md §5.6).
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise run
// check tests it (§3.8 of docs/plans/gui-and-platforms.md).
package passphrase
