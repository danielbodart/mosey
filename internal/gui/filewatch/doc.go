// Package filewatch tells moseygui that a file it reads at start may
// have changed: the layout file (docs/spec/ui.md §11) and, from step 23
// (g), the theme file (ui.md §7.2). moseygui then reads the file again and
// applies it at once, or shows why it refused it.
//
// The kernel's own watch does the work: inotify on Linux, kqueue on
// macOS and ReadDirectoryChangesW on Windows, through golang.org/x/sys,
// so there is no new dependency and no poll. Watch sits behind one portable function; on another platform it
// returns errors.ErrUnsupported (AGENTS.md), and moseygui reads the files
// only at start.
//
// The watch is of the file's directory and of that directory's parent,
// not only of the file. An agent or a tool that writes a file whole
// writes a temporary file and renames it into place, a home-manager link
// is replaced, and the directory itself ($XDG_CONFIG_HOME/mosey) may not
// exist yet when moseygui starts. A watch of the file alone would lose
// each of these. The package only says "look again": it reads no file,
// so what the file holds is checked where it is parsed (layout.Load).
//
// A change sends on C, which holds one value, so changes that come
// before moseygui reads coalesce into one look. A watch that may have
// missed an event (a full inotify queue) sends too.
package filewatch
