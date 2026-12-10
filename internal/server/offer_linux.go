package server

import "github.com/danielbodart/mosey/internal/handshake"

// offeredChannels is what a terminal session's hello offers (transport.md
// §3.6): the terminal, the agent, and on Linux, which has the forward
// role, direct-tcp and direct-udp, so that a hand-up can use any session
// (jump.md §4.1, §6.5), and handup, on which proto asks for one (§13). A
// hand-up needs all three (§12.2), so handup goes only where the other
// two do.
var offeredChannels = []handshake.ChannelType{
	handshake.ChannelTerminal, handshake.ChannelAgent,
	handshake.ChannelDirectTCP, handshake.ChannelDirectUDP,
	handshake.ChannelHandup,
}
