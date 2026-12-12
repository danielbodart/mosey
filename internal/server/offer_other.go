//go:build !linux && !darwin

package server

import "github.com/danielbodart/mosey/internal/handshake"

// offeredChannels is what a terminal session's hello offers (transport.md
// §3.6): the terminal and the agent. The server runs on Linux and macOS
// only (D22, server.md §10). A platform with no forward role offers no
// direct-tcp, direct-udp or handup, and refuses a jump line with platform
// (jump.md §5.1, §6.5). It offers ui, as on Linux and macOS (ui.md §3.4).
var offeredChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent, handshake.ChannelUI}
