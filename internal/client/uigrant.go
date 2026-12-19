package client

import (
	"log/slog"

	"github.com/danielbodart/mosey/internal/sshconfig"
)

// surfacesFor is the painter that the session offers ui with, from the
// host's MoseyForwardUI (ui.md §3.4) [D: Dan, 2026-12-16, step 26 (3)]:
// paint itself for allow, and nil, so no ui in the hello, for refuse,
// the default. There is no ask, as ssh's ForwardX11 is only yes or no:
// a new machine is refuse until the user trusts it, then allow [D: Dan,
// 2026-12-19].
func surfacesFor(paint SurfacePainter, cfg sshconfig.Resolved, host string, log *slog.Logger) SurfacePainter {
	if paint == nil {
		return nil
	}
	if cfg.ForwardUI == sshconfig.ForwardUIAllow {
		return paint
	}
	log.Info("no ui offered: MoseyForwardUI is refuse", "host", host)
	return nil
}
