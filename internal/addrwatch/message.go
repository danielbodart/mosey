package addrwatch

import "encoding/binary"

// The rtnetlink values the parse needs, from the Linux UAPI headers
// linux/netlink.h and linux/rtnetlink.h, which are the kernel's ABI
// (RFC 3549 §2.3.2 describes the header). They are written out here, not
// taken from golang.org/x/sys/unix, so the parse builds and is fuzzed on
// every platform.
const (
	hdrLen    = 16 // struct nlmsghdr: len u32, type u16, flags u16, seq u32, pid u32
	rtmsgLen  = 12 // struct rtmsg: family, dst_len, src_len, tos, table, protocol, scope, type (u8 each), flags u32
	alignTo   = 4  // NLMSG_ALIGNTO
	nlOverrun = 4  // NLMSG_OVERRUN: the kernel says data was lost

	rtmNewLink  = 16 // RTM_NEWLINK, for the tests' quiet messages
	rtmNewAddr  = 20 // RTM_NEWADDR
	rtmDelAddr  = 21 // RTM_DELADDR
	rtmNewRoute = 24 // RTM_NEWROUTE
	rtmDelRoute = 25 // RTM_DELROUTE
)

// changed reports whether a datagram from the kernel's route socket says
// that a local address, or a default route, changed.
//
// An address that comes or goes is a change. A route is a change only if
// it is a default route (dst_len 0): that is the route a roam replaces,
// and the one the kernel picks the client's source address from. Other
// routes (a LAN's, a container bridge's) come and go without a roam, and
// are ignored. Every other message is ignored.
//
// A datagram that does not parse is a change. The kernel is the only
// sender the watcher reads (it checks the sender's port id), so a bad
// datagram means a read was cut short or the format grew. The safe guess
// is then that something moved: a false report costs one keepalive.
//
// The header is in the host's byte order, as netlink's always is.
func changed(b []byte) bool {
	for len(b) > 0 {
		if len(b) < hdrLen {
			return true
		}
		// Bounded by len(b) before it becomes an int.
		size := binary.NativeEndian.Uint32(b[0:4])
		if size < hdrLen || uint64(size) > uint64(len(b)) {
			return true
		}
		n := int(size)
		switch binary.NativeEndian.Uint16(b[4:6]) {
		case rtmNewAddr, rtmDelAddr, nlOverrun:
			return true
		case rtmNewRoute, rtmDelRoute:
			body := b[hdrLen:n]
			if len(body) < rtmsgLen || body[1] == 0 {
				return true
			}
		}
		// Each message is padded to NLMSG_ALIGNTO; the last one can come
		// without its padding.
		next := (n + alignTo - 1) &^ (alignTo - 1)
		if next >= len(b) {
			return false
		}
		b = b[next:]
	}
	return false
}
