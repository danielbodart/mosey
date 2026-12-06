// Package addrwatch tells the client that one of its own addresses, or a
// default route, changed: the moment of a roam from Wi-Fi to mobile data
// (D21, transport.md §7.4).
//
// The client's UDP socket is not bound to an address, so the kernel picks
// the source of each datagram from the routes of the moment. The server
// learns of a roam only from the next datagram, and an idle client sends
// one only at its 3 s heartbeat: S5 measured a repair tail of 2.2–2.5 s
// from that wait (S5 §6, Q7). With this package the client sends at once
// (transport.Conn.LocalAddressChanged), and the server starts to
// validate the new path one trip after the change.
//
// It is a channel of empty reports, not of addresses. The client needs to
// know only that something changed: the kernel, not mosey, then picks the
// new source address. A report is a hint, so a false one costs one
// 31-byte KEEPALIVE and its answer. A burst of kernel messages (an
// address, its routes, its IPv6 twin) is coalesced: the channel holds at
// most one report, and a report that finds it full is dropped.
//
// Linux has a netlink route socket (RFC 3549 §2.3.3, rtnetlink). Other
// platforms get errors.ErrUnsupported from Watch, and the client then
// works as it did before: the server finds a roam on the client's next
// send. The parse of a netlink datagram is portable, so it is tested and
// fuzzed on every platform.
package addrwatch
