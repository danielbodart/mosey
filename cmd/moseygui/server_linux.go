package main

import "path/filepath"

// serverBinary is the static mosey next to moseygui, which runs the
// server's roles for it and is what an upload copies (G4). With cgo on,
// the Linux sandbox cannot filter every thread, so moseygui runs no role
// itself. The two binaries come from one release or one package, so they
// are the same version.
//
// exe is moseygui's own file, as main read it. If it is "", so is the
// result: then app.Main uses moseygui itself, and a local session fails
// closed in the sandbox rather than run unsandboxed.
func serverBinary(exe string) string {
	if exe == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "mosey")
}
