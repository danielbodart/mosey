//go:build windows

package main

// Can proto use Go's net package on a socket it was handed? net on
// Windows wraps a foreign socket with os.NewFile + net.FilePacketConn,
// which duplicates it again (net/file_windows.go). filesock tries that on
// sockets made three ways, in one process, so the errors are clear.

import (
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/windows"
)

func cmdFileSock(args []string) error {
	fs := newFlags("filesock")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var d windows.WSAData
	windows.WSAStartup(0x202, &d)
	try := func(how string, h windows.Handle) {
		f := os.NewFile(uintptr(h), how)
		pc, err := net.FilePacketConn(f)
		if err != nil {
			logf("filesock %s: net.FilePacketConn: %v (%#v)", how, err, err)
			return
		}
		defer pc.Close()
		s, _ := net.Dial("udp4", pc.LocalAddr().String())
		s.Write([]byte("hi"))
		s.Close()
		buf := make([]byte, 16)
		n, from, err := pc.ReadFrom(buf)
		logf("filesock %s: net.FilePacketConn ok, local %v, ReadFrom n=%d from=%v err=%v", how, pc.LocalAddr(), n, from, err)
	}
	bind := func(s windows.Handle) error {
		return windows.Bind(s, &windows.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}})
	}
	// 1: WSASocket overlapped, bound: what WSADuplicateSocket's receiver makes.
	s1, err := windows.WSASocket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP, nil, 0, windows.WSA_FLAG_OVERLAPPED)
	if err != nil {
		return fmt.Errorf("WSASocket: %w", err)
	}
	logf("filesock: bind s1: %v", errOr(bind(s1)))
	try("WSASocket(OVERLAPPED)", s1)
	// 2: socket(), not overlapped.
	s2, err := windows.WSASocket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP, nil, 0, 0)
	if err != nil {
		return err
	}
	logf("filesock: bind s2: %v", errOr(bind(s2)))
	try("WSASocket(no OVERLAPPED)", s2)
	// 3: a socket Go's net made, duplicated with WSADuplicateSocket to
	// ourselves and re-made, as a handed-over socket would be.
	pc, _ := net.ListenPacket("udp4", "127.0.0.1:0")
	sc, _ := pc.(*net.UDPConn).SyscallConn()
	var h windows.Handle
	sc.Control(func(fd uintptr) { h = windows.Handle(fd) })
	var info windows.WSAProtocolInfo
	if err := windows.WSADuplicateSocket(h, uint32(os.Getpid()), &info); err != nil {
		return err
	}
	s3, err := windows.WSASocket(-1, -1, -1, &info, 0, windows.WSA_FLAG_OVERLAPPED)
	if err != nil {
		return err
	}
	pc.Close()
	try("WSADuplicateSocket+WSASocket", s3)
	return nil
}
