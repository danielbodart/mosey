// Package consent makes the copy question of D7 as a local surface of
// catalog v1 (docs/spec/ui.md §7.4): the facts of the terminal's question
// (bootstrap.md §4.7.5), with No and Yes, in the group `consent`.
// moseygui shows it when it has no terminal to ask on, for example when
// the desktop started it [D: Dan, 2026-12-16, option A]. It makes the UI
// grant of MoseyForwardUI ask too (ui.md §3.4): "blade wants to show a
// window", with Refuse and Allow, in the same group, as moseygui's own
// question when galley is not there [D: Dan, 2026-12-16, step 26 (4)].
//
// It is made as the hosts list is (internal/gui/hosts): the template
// passes the socket's own checks, and the whole surface the client's, so
// it holds nothing that a program on the socket could not send. moseygui
// makes it, and knows it by its own pointer, so no remote owner can make
// it or change it. Its one hop is this machine, so its frame has the
// local colour.
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise run
// check tests it (§3.8 of docs/plans/gui-and-platforms.md).
package consent
