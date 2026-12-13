//go:build !linux && !darwin

package transport

import (
	"errors"
	"net/netip"
)

// ReportDestinations is pktinfo_unix.go's, on a platform mosey does not
// serve from: no datagram says where it was sent, so the kernel chooses
// every reply's source.
func ReportDestinations(fd int, ipv6 bool) error { return errors.ErrUnsupported }

const oobSize = 0

func destination([]byte) netip.Addr { return netip.Addr{} }

func source(netip.Addr) []byte { return nil }
