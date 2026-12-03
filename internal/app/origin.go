package app

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// origin is where the terminal started this client: what decides the
// implicit directory, and with MOSEY_FROM the host, of a session it
// creates (bootstrap.md §9.2.4). It is made once, in runClient, so that
// parseArgs stays a pure function of it.
type origin struct {
	// wd is the client's working directory, "" if it cannot be had or
	// could not be sent as a dir.
	wd string
	// from is MOSEY_FROM, which parseClientEnv kept out of every
	// environment the client passes on, and leader whether this process
	// leads its session, as a command a terminal starts does. hostname is
	// this machine's name.
	from     string
	leader   bool
	hostname string
}

// newOrigin is this process's origin, with from, MOSEY_FROM as main read
// it, and h the host facts that main read. main's os.Getwd gives $PWD
// when it names the same directory, so a path through a symlink stays as
// the shell showed it.
func newOrigin(from string, h userenv.Host) origin {
	o := origin{from: from, hostname: h.Name}
	if filepath.IsAbs(h.Dir) && bootstrap.ValidDir(h.Dir) {
		o.wd = h.Dir
	}
	// Whether this process leads its session is process identity, not a
	// host fact, so it is asked here.
	if sid, err := unix.Getsid(0); err == nil && sid == os.Getpid() {
		o.leader = true
	}
	return o
}

// remote is the host and directory MOSEY_FROM names, when it names
// another machine and the terminal itself started this client (§9.2.4).
func (o origin) remote() (host, dir string, ok bool) {
	if !o.leader || o.from == "" {
		return "", "", false
	}
	host, dir, ok = bootstrap.ParseFrom(o.from)
	if !ok || bootstrap.SameHost(host, o.hostname) {
		return "", "", false
	}
	return host, dir, true
}
