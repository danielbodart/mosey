package userenv

import "time"

// Host is what main reads from the operating system about this machine
// and this process, apart from the environment and the arguments. Each
// fact changes what mosey does, and a test would otherwise get it from
// the machine it runs on (Dan, 2026-12-03). main reads each fact once
// and gives the Host to app.Main. app gives each package only the facts
// it needs. A test builds the Host it wants. A fact that main cannot
// read is its zero value.
type Host struct {
	// Name is this machine's name (os.Hostname), or "".
	Name string
	// Dir is the working directory (os.Getwd), or "".
	Dir string
	// Executable is this program's own file (os.Executable), or "".
	Executable string
	// UID is this process's user id (os.Getuid). It names the user's
	// sessions directory and finds the user's passwd entry. A check of
	// a peer or a file owner does not use it: such a check asks the
	// kernel itself, so that both sides of the comparison come from the
	// kernel.
	UID int
	// User is the user database's name for UID (os/user.Current), or "".
	// It can differ from Login.User, which is $USER. Without cgo, Go's
	// user.Current falls back to $USER itself, but only in main.
	User string
	// UTF8Locale gives a UTF-8 locale that this host's C library
	// accepts, chosen by PickUTF8Locale from `locale -a`, or "" if it
	// lists none or cannot run. It is a function, so that only a server
	// spawner pays for the probe, and it runs the probe at most once.
	// nil means "". The session shell's LC_CTYPE comes from it when the
	// client's character set is not UTF-8 (server.md §2.5)
	// [D: Dan, 2026-12-13].
	UTF8Locale func() string
	// Zone is this host's local time zone (time.Local), which Go reads
	// from TZ and the system's zone file, or nil for UTC. moseygui's
	// DateTimeInput takes today's date in it, for its day grid (stage 3
	// step 12 of docs/plans/base-catalog-and-themes.md); no value
	// crosses a zone with it.
	Zone *time.Location
}
