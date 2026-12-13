//go:build linux || darwin

package transport

import (
	"net/netip"
	"strconv"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ReportDestinations asks the kernel to say, with each datagram fd
// receives, which of this host's addresses it was sent to: IPV6_RECVPKTINFO
// on an IPv6 socket (which reports an IPv4 datagram on a dual-stack socket
// as a mapped address), IP_PKTINFO on an IPv4 one. The listener then
// answers from that address (server.md §2.2). The spawner calls it when it
// binds the socket: proto's sandbox has no setsockopt (server.md §6.3).
//
// Linux and macOS both report and honour these the same way [M: Linux
// 6.18 and macOS 15.7, 2026-12-13].
func ReportDestinations(fd int, ipv6 bool) error {
	if ipv6 {
		return unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_RECVPKTINFO, 1)
	}
	// IP_RECVPKTINFO on macOS has IP_PKTINFO's number.
	return unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_PKTINFO, 1)
}

// oobSize is room for the one control message ReportDestinations turns
// on, of either family, with some to spare.
var oobSize = unix.CmsgSpace(unix.SizeofInet6Pktinfo) + unix.CmsgSpace(unix.SizeofInet4Pktinfo)

// destination is the address a datagram was sent to, from its control
// messages, or the zero Addr if they do not say. The kernel wrote them, so
// they are trusted as far as their lengths. A link-local IPv6 address keeps
// its interface index as its zone, which a reply from it needs.
func destination(oob []byte) netip.Addr {
	if len(oob) == 0 {
		return netip.Addr{}
	}
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}
	}
	for _, m := range msgs {
		switch {
		case m.Header.Level == unix.IPPROTO_IPV6 && m.Header.Type == unix.IPV6_PKTINFO && len(m.Data) >= unix.SizeofInet6Pktinfo:
			pi := (*unix.Inet6Pktinfo)(unsafe.Pointer(&m.Data[0]))
			a := netip.AddrFrom16(pi.Addr).Unmap()
			if a.Is6() && a.IsLinkLocalUnicast() {
				a = a.WithZone(strconv.FormatUint(uint64(pi.Ifindex), 10))
			}
			return a
		case m.Header.Level == unix.IPPROTO_IP && m.Header.Type == unix.IP_PKTINFO && len(m.Data) >= unix.SizeofInet4Pktinfo:
			// ipi_addr, the header's destination, not ipi_spec_dst.
			pi := (*unix.Inet4Pktinfo)(unsafe.Pointer(&m.Data[0]))
			return netip.AddrFrom4(pi.Addr)
		}
	}
	return netip.Addr{}
}

// source is the control message that sends a datagram from src. An IPv4
// source goes in IP_PKTINFO's ipi_spec_dst even on a dual-stack IPv6
// socket: macOS ignores a mapped address in IPV6_PKTINFO there, and Linux
// takes either [M: Linux 6.18 and macOS 15.7, 2026-12-13].
func source(src netip.Addr) []byte {
	if src.Is4() {
		b := make([]byte, unix.CmsgSpace(unix.SizeofInet4Pktinfo))
		h := (*unix.Cmsghdr)(unsafe.Pointer(&b[0]))
		h.Level, h.Type = unix.IPPROTO_IP, unix.IP_PKTINFO
		h.SetLen(unix.CmsgLen(unix.SizeofInet4Pktinfo))
		pi := (*unix.Inet4Pktinfo)(unsafe.Pointer(&b[unix.CmsgLen(0)]))
		pi.Spec_dst = src.As4()
		return b
	}
	b := make([]byte, unix.CmsgSpace(unix.SizeofInet6Pktinfo))
	h := (*unix.Cmsghdr)(unsafe.Pointer(&b[0]))
	h.Level, h.Type = unix.IPPROTO_IPV6, unix.IPV6_PKTINFO
	h.SetLen(unix.CmsgLen(unix.SizeofInet6Pktinfo))
	pi := (*unix.Inet6Pktinfo)(unsafe.Pointer(&b[unix.CmsgLen(0)]))
	pi.Addr = src.As16()
	if idx, err := strconv.ParseUint(src.Zone(), 10, 32); err == nil {
		pi.Ifindex = uint32(idx)
	}
	return b
}
