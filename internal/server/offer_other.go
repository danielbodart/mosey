//go:build !linux

package server

import "github.com/danielbodart/mosey/internal/handshake"

// offeredChannels is what a terminal session's hello offers (transport.md
// §3.6): the terminal and the agent. Not direct-tcp and direct-udp: it is
// not measured whether proto's Seatbelt profile on macOS lets it use a
// socket it did not make, so a darwin server leaves them out until a
// measurement on dan-mac says it may (jump.md §6.5 [M], server.md §11
// item 10).
var offeredChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent}
