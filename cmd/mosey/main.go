package main

import (
	"os"
	"os/user"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/userenv"
)

// version is set at build time (scripts/build.sh); a plain go build says
// so rather than claim a release.
var version = "dev"

// main reads the arguments, the environment and the host facts, as only
// a main does (CLAUDE.md, Style). It gives them to app.Main, which parses
// them.
func main() {
	os.Exit(app.Main(os.Args, os.Environ(), readHost(), app.Options{Version: version}))
}

// readHost reads each host fact once. A fact that it cannot read stays
// at its zero value.
func readHost() userenv.Host {
	h := userenv.Host{UID: os.Getuid()}
	if name, err := os.Hostname(); err == nil {
		h.Name = name
	}
	if dir, err := os.Getwd(); err == nil {
		h.Dir = dir
	}
	if exe, err := os.Executable(); err == nil {
		h.Executable = exe
	}
	if u, err := user.Current(); err == nil {
		h.User = u.Username
	}
	return h
}
