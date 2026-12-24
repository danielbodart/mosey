package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/userenv"
)

// version is set at build time (scripts/build.sh); a plain go build says
// so rather than claim a release.
var version = "dev"

// main reads the arguments, the environment and the host facts, as only
// a main does (AGENTS.md, Style). It gives them to app.Main, which parses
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
		// On Windows os/user gives DOMAIN\name; ssh's default User is
		// the name alone.
		h.User = userenv.LoginName(runtime.GOOS, u.Username)
	}
	h.UTF8Locale = sync.OnceValue(probeUTF8Locale)
	return h
}

// probeUTF8Locale asks the host's own `locale -a` which locales exist and
// picks a UTF-8 one. It asks rather than assumes: glibc's C.UTF-8 is not
// built in and must be installed (glibc 2.35 NEWS), and macOS names its
// own differently, so no fixed name is a fact about every server host.
// A host whose `locale` cannot run (Alpine without musl-locales) gives "",
// and the shell's locale is then the client's, as before.
func probeUTF8Locale() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "locale", "-a")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return ""
	}
	if err := cmd.Start(); err != nil {
		return ""
	}
	// A host has hundreds of locales at most; 1 MiB is far more than
	// their names take.
	list, _ := io.ReadAll(io.LimitReader(out, 1<<20))
	if err := cmd.Wait(); err != nil {
		return ""
	}
	return userenv.PickUTF8Locale(string(list))
}
