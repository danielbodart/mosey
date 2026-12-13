// Package hostlist is the list of hosts that mosey connected to, the file
// $XDG_STATE_HOME/mosey/hosts, and the hosts list that moseygui shows
// from it and from ssh_config (docs/spec/ui.md §7.1).
//
// The client adds each host that it connects to (Add), and moseygui reads
// the file (Load). So the package is outside internal/gui: the plain
// mosey writes it too. It holds no A2UI: internal/gui/hosts makes the
// surface from the names.
//
// The file is plain text, one host on each line, so that a person can
// read and edit it. A name has the grammar of a destination's host
// (sshconfig.ValidHost), because a click on it connects to it. The file
// is local, but another program of the user's can write it, so Parse
// checks all of it before it gives a name, and refuses the whole file
// for one bad line, as layout.Parse and theme.Parse do.
package hostlist
