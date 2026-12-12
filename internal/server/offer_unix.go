//go:build linux || darwin

package server

import "github.com/danielbodart/mosey/internal/handshake"

// offeredChannels is what a terminal session's hello offers (transport.md
// §3.6): the terminal, the agent, direct-tcp and direct-udp, so that a
// hand-up can use any session (jump.md §4.1, §6.5), and handup, on which
// proto asks for one (§13). A hand-up needs all three (§12.2), so handup
// goes only where the other two do. Linux and macOS both have the forward
// role. On macOS, proto's Seatbelt profile lets it use the sockets that
// the role connected, with no rule added (jump.md §6.5 [M: dan-mac,
// 2026-12-10]). It also offers ui: proto runs the UI's endpoint for a
// client that offers ui, and only a client with a renderer does
// (ui.md §3.4, transport.md §4.4).
var offeredChannels = []handshake.ChannelType{
	handshake.ChannelTerminal, handshake.ChannelAgent,
	handshake.ChannelDirectTCP, handshake.ChannelDirectUDP,
	handshake.ChannelHandup, handshake.ChannelUI,
}
