package main

import (
	"os"
	"path/filepath"
)

// serverBinary is the static mosey next to moseygui, which runs the
// server's roles for it and is what an upload copies (G4). With cgo on,
// the Linux sandbox cannot filter every thread, so moseygui runs no role
// itself. The two binaries come from one release or one package, so they
// are the same version.
//
// If moseygui's own file is not found, it is "": then app.Main uses
// moseygui itself, and a local session fails closed in the sandbox
// rather than run unsandboxed.
func serverBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "mosey")
}
