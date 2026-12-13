// Package hosts makes the hosts list, a local surface of catalog v1
// (docs/spec/ui.md §7.1): one Button for each host of hostlist.List, in
// the group `machines`.
//
// It is a surface like any other, so the renderer, the placement, the
// focus and the click delay treat it as they treat a remote one. Its
// template is made with the socket's own checks (a2ui.CheckJSONLine,
// Remote scope), and the whole surface, with its rows, then passes the
// client's checks (a2ui.Surfaces.With). So it holds nothing that a
// program on the socket could not send. Two
// things make it local. Its seq is Seq, which proto never gives, so
// moseygui knows it. Its hop chain is this machine, and moseygui draws its
// frame from this machine's path, not the session's: the list comes from
// here, not from the far side [G20 (1)].
//
// It is pure Go in the root module, not in cmd/moseygui, so that mise run
// check tests it (§3.8 of docs/plans/gui-and-platforms.md).
package hosts
