// Package passphrase makes the passphrase question of ui.md §7.5 as a
// local surface of catalog v1: the prompt of mosey's own SSH (ssh.md
// §4.3.1), an obscured TextField, and Cancel and OK, in the group
// `consent`. moseygui shows it when it has no terminal to ask on, as it
// shows the copy question (internal/gui/consent) [D: Dan, 2026-12-19].
//
// It is an A2UI form like any other [D: Dan, 2026-12-20]: the renderer
// writes what the user types to its copy of the data model at
// /passphrase, and OK's context, and Enter's in mosey_keys, bind that
// path. So the value comes in OK's action event, which moseygui marks
// and zeroes as it does any press of a surface with an obscured field
// (ui.md §5.6). The value then goes to the waiting login through a
// channel in the process.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise run
// check tests it (§3.8 of docs/plans/gui-and-platforms.md).
package passphrase
