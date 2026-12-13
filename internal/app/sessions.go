package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime"

	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/hostname"
	"github.com/danielbodart/mosey/internal/sshclient"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/startup"
	"github.com/danielbodart/mosey/internal/userenv"
)

// Sessions opens the sessions list of host, a name from the hosts list,
// and shows it with paint until ctx is done or the connection ends
// (ui.md §3.7, §7.1). environ and h are what main read, as for Main, and
// o is Main's options: o.Server is the mosey that runs a local session's
// server. The host is reached as a click resolves it: the bare name,
// with the default ssh config (ui.md §7.1). stderr gets ssh's filtered
// stderr, as a session's Stderr does.
func Sessions(ctx context.Context, environ []string, h userenv.Host, o Options, host string, paint client.SurfacePainter, stderr io.Writer, log *slog.Logger) error {
	e := userenv.New(environ)
	self, _ := startup.Detect(runtime.GOOS, h.Executable, h.Dir, nil)
	ce := parseClientEnv(e)
	c, err := parseArgs([]string{host}, newOrigin(ce.from, h))
	if err != nil {
		return fmt.Errorf("the host %q: %w", host, err)
	}
	c.ssh.Self = clientSelf(o, self)
	c.ssh.Environ = ce.environ
	// mosey's own SSH is the only SSH (D6 as amended 2026-12-03).
	c.ssh.Transport = sshclient.OS(sshconfig.OSEnv(sshEnv(ce, h)), ce.agent, ce.environ)
	return client.DialSessions(ctx, client.Options{
		SSH:    c.ssh,
		Stderr: stderr,
		Log:    log,
		Agent:  ce.agent,
		Dirs:   ce.dirs,
		Host:   hostname.Claim(h.Name),
	}, paint)
}
