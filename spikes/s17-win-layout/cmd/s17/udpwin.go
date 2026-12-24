//go:build windows

package main

// Question 6: binding UDP, on loopback or the wildcard, and whether the
// Windows Defender Firewall asks the user. And a small window tool for
// the tests on the desktop: list top-level windows, or close (WM_CLOSE)
// those whose title holds a string.

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func cmdUDPBind(args []string) error {
	fs := newFlags("udpbind")
	addr := fs.String("addr", "127.0.0.1:60017", "address to bind")
	life := fs.Duration("for", 20*time.Second, "how long to hold it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	self, _ := os.Executable()
	c, err := net.ListenPacket("udp", *addr)
	if err != nil {
		logf("udpbind %s as %s: %v", *addr, filepath.Base(self), err)
		return nil
	}
	logf("udpbind %s as %s: bound %s; %s", *addr, filepath.Base(self), c.LocalAddr(), describe())
	// A datagram from loopback, so a receive path that a firewall rule
	// could block is used too.
	port := c.LocalAddr().(*net.UDPAddr).Port
	s, _ := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	s.Write([]byte("loop"))
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 64)
	n, from, err := c.ReadFrom(buf)
	logf("udpbind %s: loopback datagram n=%d from=%v err=%v", *addr, n, from, err)
	time.Sleep(*life)
	c.Close()
	logf("udpbind %s: released", *addr)
	return nil
}

func cmdWindows(args []string) error {
	fs := newFlags("windows")
	closeT := fs.String("close", "", "post WM_CLOSE to windows whose title holds this")
	match := fs.String("match", "", "list only windows whose title holds this")
	how := fs.String("how", "close", "close (WM_CLOSE), syscmd (WM_SYSCOMMAND SC_CLOSE) or esc (WM_KEYDOWN/UP VK_ESCAPE)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cb := syscall.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		if !windows.IsWindowVisible(hwnd) {
			return 1
		}
		buf := make([]uint16, 256)
		procGetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), 256)
		title := windows.UTF16ToString(buf)
		cls := make([]uint16, 256)
		procGetClassNameW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&cls[0])), 256)
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		if title == "" {
			return 1
		}
		if *match != "" && !strings.Contains(title, *match) {
			return 1
		}
		if *closeT != "" {
			if strings.Contains(title, *closeT) {
				var r uintptr
				var e error
				switch *how {
				case "syscmd":
					r, _, e = procPostMessageW.Call(uintptr(hwnd), 0x0112, 0xF060, 0)
				case "esc":
					procPostMessageW.Call(uintptr(hwnd), 0x0100, 0x1B, 0x00010001)
					r, _, e = procPostMessageW.Call(uintptr(hwnd), 0x0101, 0x1B, 0xC0010001)
				default:
					r, _, e = procPostMessageW.Call(uintptr(hwnd), 0x0010, 0, 0)
				}
				logf("windows: %s to hwnd=0x%x title=%q class=%q pid=%d: %v %v", *how, hwnd, title, windows.UTF16ToString(cls), pid, r, e)
			}
			return 1
		}
		logf("windows: hwnd=0x%x title=%q class=%q pid=%d", hwnd, title, windows.UTF16ToString(cls), pid)
		return 1
	})
	return windows.EnumWindows(cb, nil)
}
