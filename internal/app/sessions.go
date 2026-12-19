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
// with the default ssh config (ui.md §7.1). sshArgs are ssh options
// before the host, as after -- on mosey's command line: moseygui gives
// none, and a test gives -F with its throwaway config, so that it reads
// no /etc/ssh (ssh.md §9). stderr gets ssh's filtered stderr, as a
// session's Stderr does. A host with no mosey gets D7's copy as a plain
// `mosey host` does, with -upload's default, ask: ask puts the question,
// as Options.Ask in client.Options does, and o.Server, or this binary,
// is what is copied (bootstrap.md §4.7) [D: Dan, 2026-12-14]. passphrase
// asks for a key file's passphrase, and with it ask also puts
// AddKeysToAgent's question (ssh.md §4.3.2, §4.3.3); a nil passphrase
// asks neither.
func Sessions(ctx context.Context, environ []string, h userenv.Host, o Options, sshArgs []string, host string, paint client.SurfacePainter, stderr io.Writer, ask func(question string) (string, error), passphrase func(ctx context.Context, prompt string) ([]byte, error), log *slog.Logger) error {
	e := userenv.New(environ)
	self, _ := startup.Detect(runtime.GOOS, h.Executable, h.Dir, nil)
	ce := parseClientEnv(e)
	args := []string{host}
	if len(sshArgs) > 0 {
		args = append(append([]string{"--"}, sshArgs...), host)
	}
	c, err := parseArgs(args, newOrigin(ce.from, h))
	if err != nil {
		return fmt.Errorf("the host %q: %w", host, err)
	}
	c.ssh.Self = clientSelf(o, self)
	c.ssh.Environ = ce.environ
	// mosey's own SSH is the only SSH (D6 as amended 2026-12-03).
	prompts := sshclient.Prompts{Passphrase: passphrase}
	if ask != nil && passphrase != nil {
		prompts.Ask = addKeyAsk(func(_ context.Context, q string) (string, error) { return ask(q) })
	}
	c.ssh.Transport = sshclient.OS(sshconfig.OSEnv(sshEnv(ce, h)), ce.agent, ce.environ).WithPrompts(prompts)
	return client.DialSessions(ctx, client.Options{
		SSH:     c.ssh,
		Version: o.Version,
		Stderr:  stderr,
		Log:     log,
		Agent:   ce.agent,
		Dirs:    ce.dirs,
		Host:    hostname.Claim(h.Name),
		Upload:  c.upload,
		Ask:     ask,
	}, paint)
}
