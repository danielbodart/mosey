//go:build windows

package main

// Question 2, for comparison: AF_UNIX on Windows (afunix.sys, since
// Windows 10 1803). Which socket types it has, whether it gives the
// peer's pid (SIO_AF_UNIX_GETPEERPID), and what the socket file is.

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SIO_AF_UNIX_GETPEERPID is _WSAIOR(IOC_VENDOR, 256) [doc: afunix.h].
const sioAFUnixGetPeerPID = 0x58000100

func peerPID(c net.Conn) (uint32, error) {
	sc, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid uint32
	var ierr error
	sc.Control(func(fd uintptr) {
		var ret uint32
		ierr = windows.WSAIoctl(windows.Handle(fd), sioAFUnixGetPeerPID, nil, 0, (*byte)(unsafe.Pointer(&pid)), 4, &ret, nil, 0)
	})
	return pid, ierr
}

func cmdAFUnix(args []string) error {
	fs := newFlags("afunix")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var d windows.WSAData
	windows.WSAStartup(0x202, &d)
	for _, t := range []struct {
		name string
		typ  int
	}{{"SOCK_STREAM", windows.SOCK_STREAM}, {"SOCK_DGRAM", windows.SOCK_DGRAM}, {"SOCK_SEQPACKET", windows.SOCK_SEQPACKET}} {
		s, err := windows.Socket(windows.AF_UNIX, t.typ, 0)
		logf("afunix: socket(AF_UNIX, %s): %v", t.name, errOr(err))
		if err == nil {
			windows.Closesocket(s)
		}
	}
	_, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: filepath.Join(hbDir(), "g.sock"), Net: "unixgram"})
	logf("afunix: net.ListenUnixgram: %v", errOr(err))

	path := filepath.Join(hbDir(), "u.sock")
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer l.Close()
	if fi, err := os.Lstat(path); err == nil {
		logf("afunix: the socket file: mode=%v size=%d", fi.Mode(), fi.Size())
	}
	if s, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION); err == nil {
		logf("afunix: its security descriptor (inherited from the directory): %s", s)
	}
	self, _ := os.Executable()
	cmd := exec.Command(self, "unixdial", "-log", defaultLog(), path)
	if err := cmd.Start(); err != nil {
		return err
	}
	c, err := l.Accept()
	if err != nil {
		return err
	}
	pid, err := peerPID(c)
	sid, serr := processSID(pid)
	me, _ := userSID()
	logf("afunix: SIO_AF_UNIX_GETPEERPID=%d err=%v (the dialer is pid %d); its token user=%s err=%v same=%v", pid, errOr(err), cmd.Process.Pid, sid, serr, sid == me.String())
	buf := make([]byte, 100)
	n, _ := c.Read(buf)
	c.Write([]byte("hello back"))
	logf("afunix: stream exchange: got %q", buf[:n])
	c.Close()
	cmd.Wait()
	return nil
}

func cmdUnixDial(args []string) error {
	fs := newFlags("unixdial")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := net.Dial("unix", fs.Arg(0))
	if err != nil {
		return err
	}
	c.Write([]byte("hello"))
	buf := make([]byte, 100)
	c.Read(buf)
	c.Close()
	return nil
}

var _ = fmt.Sprint
