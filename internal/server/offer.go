package server

import (
	"slices"

	"github.com/danielbodart/mosey/internal/handshake"
)

// jumpChannels is a jump session's hello (server.md §2.12, transport.md
// §3.6): no terminal, only the two forwarding types.
var jumpChannels = []handshake.ChannelType{handshake.ChannelDirectTCP, handshake.ChannelDirectUDP}

// sessionsChannels is a sessions session's hello (server.md §2.16,
// transport.md §3.6): no terminal and no forwarding, only ui
// [D: Dan, 2026-12-13].
var sessionsChannels = []handshake.ChannelType{handshake.ChannelUI}

// offersForwarding says whether this server offers direct-tcp and
// direct-udp, and so can serve a jump session (jump.md §5.1, §6.5). It
// reads the platform's offer itself, so the two cannot disagree.
func offersForwarding() bool {
	return slices.Contains(offeredChannels, handshake.ChannelDirectTCP) &&
		slices.Contains(offeredChannels, handshake.ChannelDirectUDP)
}
