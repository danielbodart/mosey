// Package jump is mosey's jump host (G21 slice 1; docs/spec/jump.md
// §4–§7): the two forwarding channel types, direct-tcp and direct-udp,
// that a client opens on its connection to a jump host A to reach a
// destination B that A can reach.
//
// The client's side is the Carrier (jump.md §5, §7): Connect dials A's
// jump session with a hello of the two types only, and the carrier keeps
// the connection alive with keepalives, since it has no SSP heartbeat.
// DialTCP opens a direct-tcp stream as a net.Conn with deadlines, which
// mosey's own SSH runs B's exec over. OpenFlow opens a direct-udp flow to
// the address that SSH stream reached, as a net.PacketConn, which B's
// transport runs over unchanged. For a hand-up, Over makes a carrier over
// the client's terminal connection to A's session, whose mux and
// keepalive are the session's own. When a carrier goes, its flows wait, and
// Move puts each on a new carrier: to B that is a roam (D21), and B's
// keys never change. SSP and its keys exist only on the client and on B.
//
// proto's side is the Server (jump.md §4.3–§4.5): its Accept takes each
// direct-tcp and direct-udp OPEN, asks for one socket connected to that
// OPEN's destination, and answers ACCEPT only once it has one. proto
// cannot make a socket (server.md §6.3), so the Server never makes one
// either: its Dial is the spawner's forward role, behind IPC (jump.md
// §6.1). A direct-tcp stream is then relayed to its socket as an agent
// connection is (agent.md §4.2), with the half-close of direct-tcpip (RFC
// 4254 §5.3). A direct-udp stream is only the control of a flow: the
// flow's datagrams go in DATAGRAM frames, which Run hands to the flow's
// connected UDP socket, and the socket's datagrams go back the same way.
//
// The package never parses a datagram or a byte of a stream: both are B's
// traffic, which A only carries. B's SSP and transport own order, loss and
// padding (jump.md §4.5).
package jump
