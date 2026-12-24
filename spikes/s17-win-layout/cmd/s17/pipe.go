//go:build windows

package main

// Question 2: a named pipe in message mode as the replacement for
// seqpacket + SCM_RIGHTS + SO_PEERCRED. pipeserver runs every check and
// starts pipeclient as a separate process, so that peer checks and
// handle passing cross a real process boundary.

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const pipeBuf = 65536

// userOnlySD allows only sid, and protects the DACL from inheritance.
func userOnlySD(sid string) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func makePipe(name string, sa *windows.SecurityAttributes, first bool, mode uint32) (windows.Handle, error) {
	n, _ := windows.UTF16PtrFromString(name)
	open := uint32(windows.PIPE_ACCESS_DUPLEX)
	if first {
		open |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	return windows.CreateNamedPipe(n, open, mode|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS, 4, pipeBuf, pipeBuf, 0, sa)
}

const msgMode = windows.PIPE_TYPE_MESSAGE | windows.PIPE_READMODE_MESSAGE

func openPipe(name string, access uint32, sqos uint32) (windows.Handle, error) {
	n, _ := windows.UTF16PtrFromString(name)
	return windows.CreateFile(n, access, 0, nil, windows.OPEN_EXISTING, sqos, 0)
}

// readMsg reads one message, whole, or reports ERROR_MORE_DATA.
func readMsg(h windows.Handle, size int) ([]byte, error) {
	buf := make([]byte, size)
	var n uint32
	err := windows.ReadFile(h, buf, &n, nil)
	return buf[:n], err
}

func writeMsg(h windows.Handle, b []byte) error {
	var n uint32
	var p *byte
	if len(b) > 0 {
		p = &b[0]
	}
	// WriteFile of zero bytes needs a non-nil buffer in Go's wrapper, so
	// call it with a one-byte slice of length zero.
	if len(b) == 0 {
		var z [1]byte
		return windows.WriteFile(h, z[:0:1], &n, nil)
	}
	_ = p
	err := windows.WriteFile(h, b, &n, nil)
	if err == nil && int(n) != len(b) {
		return fmt.Errorf("short write %d of %d", n, len(b))
	}
	return err
}

// tryOpenAs tries to open the pipe while impersonating a restricted copy
// of our own token in which the user SID is deny-only: what a process of
// another principal (or an AppContainer without an ACE) would see.
func tryOpenAs(name string, access uint32) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var t windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &t); err != nil {
		return err
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return err
	}
	dis := windows.SIDAndAttributes{Sid: u.User.Sid}
	var rt windows.Token
	r, _, e := procCreateRestrictedToken.Call(uintptr(t), 0, 1, uintptr(unsafe.Pointer(&dis)), 0, 0, 0, 0, uintptr(unsafe.Pointer(&rt)))
	if r == 0 {
		return fmt.Errorf("CreateRestrictedToken: %w", e)
	}
	defer rt.Close()
	var imp windows.Token
	if err := windows.DuplicateTokenEx(rt, windows.TOKEN_IMPERSONATE|windows.TOKEN_QUERY, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &imp); err != nil {
		return fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer imp.Close()
	if err := windows.SetThreadToken(nil, imp); err != nil {
		return fmt.Errorf("SetThreadToken: %w", err)
	}
	defer windows.RevertToSelf()
	h, err := openPipe(name, access, 0)
	if err == nil {
		windows.CloseHandle(h)
	}
	return err
}

func cmdPipeServer(args []string) error {
	fs := newFlags("pipeserver")
	if err := fs.Parse(args); err != nil {
		return err
	}
	me, err := userSID()
	if err != nil {
		return err
	}
	sid := me.String()
	name := fmt.Sprintf(`\\.\pipe\mosey-s17-%s-%d`, sid, os.Getpid())
	sa, err := userOnlySD(sid)
	if err != nil {
		return err
	}
	h, err := makePipe(name, sa, true, msgMode)
	if err != nil {
		return fmt.Errorf("CreateNamedPipe: %w", err)
	}
	logf("pipe: made %s, message mode, DACL D:P(A;;GA;;;%s), REJECT_REMOTE, FIRST_PIPE_INSTANCE", name, sid)

	// A second "first instance" of the same name: what a squatter who
	// came second would get, and what protects a server that comes first.
	if h2, err := makePipe(name, nil, true, msgMode); err != nil {
		logf("pipe: a second FIRST_PIPE_INSTANCE of the same name: %v", err)
	} else {
		logf("pipe: a second FIRST_PIPE_INSTANCE of the same name SUCCEEDED (unexpected)")
		windows.CloseHandle(h2)
	}
	// Without FIRST_PIPE_INSTANCE, a second instance (as anyone with
	// FILE_CREATE_PIPE_INSTANCE on the first could make) is allowed.
	if h2, err := makePipe(name, nil, false, msgMode); err != nil {
		logf("pipe: a second plain instance of the same name: %v", err)
	} else {
		logf("pipe: a second plain instance of the same name, made by the owner: ok")
		windows.CloseHandle(h2)
	}

	// The DACL: a token whose user SID is deny-only stands for another
	// principal.
	logf("pipe: restricted token (user SID deny-only), user-only DACL, GENERIC_READ|WRITE: %v", errOr(tryOpenAs(name, windows.GENERIC_READ|windows.GENERIC_WRITE)))
	logf("pipe: restricted token (user SID deny-only), user-only DACL, GENERIC_READ: %v", errOr(tryOpenAs(name, windows.GENERIC_READ)))
	for i, acc := range []struct {
		name string
		a    uint32
	}{{"GENERIC_READ|WRITE", windows.GENERIC_READ | windows.GENERIC_WRITE}, {"GENERIC_READ", windows.GENERIC_READ}} {
		dname := fmt.Sprintf("%s-defaultdacl-%d", name, i)
		dh, err := makePipe(dname, nil, true, msgMode)
		if err != nil {
			return fmt.Errorf("default DACL pipe: %w", err)
		}
		logf("pipe: restricted token, DEFAULT DACL, %s: %v", acc.name, errOr(tryOpenAs(dname, acc.a)))
		if i == 0 {
			if s, err := windows.GetSecurityInfo(dh, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION|windows.LABEL_SECURITY_INFORMATION); err == nil {
				logf("pipe: the default security descriptor a pipe gets here: %s", s.String())
			}
		}
		windows.CloseHandle(dh)
	}
	// The token this process runs with: elevated or not decides who owns
	// what it makes.
	if t, err := windows.OpenCurrentProcessToken(); err == nil {
		logf("pipe: this process's token is elevated=%v", t.IsElevated())
		t.Close()
	}

	// Start the client and wait for it to connect.
	self, _ := os.Executable()
	cmd := exec.Command(self, "pipeclient", "-log", defaultLog(), name)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return fmt.Errorf("ConnectNamedPipe: %w", err)
	}
	var cpid uint32
	if err := windows.GetNamedPipeClientProcessId(h, &cpid); err != nil {
		return fmt.Errorf("GetNamedPipeClientProcessId: %w", err)
	}
	csid, err := processSID(cpid)
	logf("pipe: peer pid from GetNamedPipeClientProcessId=%d (exec says %d), its token user=%s err=%v, same user=%v", cpid, cmd.Process.Pid, csid, err, csid == sid)

	// Impersonation before any read.
	logf("pipe: ImpersonateNamedPipeClient before the first read: %v", errOr(impersonateCheck(h)))
	m, err := readMsg(h, pipeBuf+1)
	logf("pipe: first message %q err=%v", m, err)
	logf("pipe: ImpersonateNamedPipeClient after it (client asked for SECURITY_IDENTIFICATION): %v", errOr(impersonateCheck(h)))

	// Message boundaries.
	var sizes []int
	for i := 0; i < 3; i++ {
		m, err := readMsg(h, pipeBuf+1)
		if err != nil {
			return fmt.Errorf("reading small message %d: %w", i, err)
		}
		sizes = append(sizes, len(m))
	}
	logf("pipe: three writes of 1, 2 and 3 bytes, read with a 65537-byte buffer, came as reads of %v", sizes)
	m, err = readMsg(h, 10)
	logf("pipe: a 100-byte message read with a 10-byte buffer: n=%d err=%v (ERROR_MORE_DATA=%v)", len(m), err, errors.Is(err, windows.ERROR_MORE_DATA))
	rest, err := readMsg(h, pipeBuf+1)
	logf("pipe: the next read gives the rest of it: n=%d err=%v", len(rest), err)
	for _, want := range []int{65536, 1 << 20} {
		m, err := readMsg(h, (1<<20)+1)
		logf("pipe: a %d-byte message (pipe buffer %d) read whole: n=%d err=%v", want, pipeBuf, len(m), err)
	}
	m, err = readMsg(h, 16)
	logf("pipe: a zero-length write arrives as a read of n=%d err=%v", len(m), err)

	// Handle passing 1: a file handle, pushed with DuplicateHandle.
	cp, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, cpid)
	if err != nil {
		return fmt.Errorf("OpenProcess(PROCESS_DUP_HANDLE) of the client: %w", err)
	}
	tmp, err := os.CreateTemp(hbDir(), "dup-*.txt")
	if err != nil {
		return err
	}
	tmp.WriteString("passed by DuplicateHandle")
	tmp.Seek(0, 0)
	var remote windows.Handle
	if err := windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(tmp.Fd()), cp, &remote, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return fmt.Errorf("DuplicateHandle(file): %w", err)
	}
	tmp.Close()
	os.Remove(tmp.Name())
	writeMsg(h, []byte(fmt.Sprintf("FILE %d", remote)))
	m, _ = readMsg(h, pipeBuf+1)
	logf("pipe: file handle pushed into the client as 0x%x, our copy closed; the client read %q", remote, m)

	// Handle passing 2: a UDP socket, by WSADuplicateSocket.
	for _, how := range []string{"WSA", "DUP", "RAWWSA"} {
		var sh windows.Handle
		var addr string
		var closeOurs func()
		if how == "RAWWSA" {
			// A socket the spawner never gave to Go's netpoller, so it
			// has no completion port yet (filesock).
			s, err := windows.WSASocket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP, nil, 0, windows.WSA_FLAG_OVERLAPPED|windows.WSA_FLAG_NO_HANDLE_INHERIT)
			if err != nil {
				return err
			}
			if err := windows.Bind(s, &windows.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
				return err
			}
			sa, _ := windows.Getsockname(s)
			addr = fmt.Sprintf("127.0.0.1:%d", sa.(*windows.SockaddrInet4).Port)
			sh = s
			closeOurs = func() { windows.Closesocket(s) }
		} else {
			pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				return err
			}
			addr = pc.LocalAddr().String()
			sc, _ := pc.(*net.UDPConn).SyscallConn()
			sc.Control(func(fd uintptr) { sh = windows.Handle(fd) })
			closeOurs = func() { pc.Close() }
		}
		switch how {
		case "WSA", "RAWWSA":
			var info windows.WSAProtocolInfo
			if err := windows.WSADuplicateSocket(sh, cpid, &info); err != nil {
				return fmt.Errorf("WSADuplicateSocket: %w", err)
			}
			raw := (*[unsafe.Sizeof(info)]byte)(unsafe.Pointer(&info))[:]
			if how == "RAWWSA" {
				writeMsg(h, append([]byte("SOCKNET "), raw...))
			} else {
				writeMsg(h, append([]byte("SOCKWSA "), raw...))
			}
		case "DUP":
			var rs windows.Handle
			if err := windows.DuplicateHandle(windows.CurrentProcess(), sh, cp, &rs, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
				return fmt.Errorf("DuplicateHandle(socket): %w", err)
			}
			writeMsg(h, []byte(fmt.Sprintf("SOCKDUP %d", rs)))
		}
		m, _ := readMsg(h, pipeBuf+1)
		if string(m) != "ready" {
			logf("pipe: socket by %s: the client said %q", how, m)
			closeOurs()
			continue
		}
		closeOurs() // the client's copy must stand alone
		s, _ := net.Dial("udp4", addr)
		s.Write([]byte("datagram via " + how))
		s.Close()
		m, _ = readMsg(h, pipeBuf+1)
		logf("pipe: UDP socket %s passed by %s, our copy closed, a datagram sent to it: the client says %q", addr, how, m)
	}

	// The client checks the server.
	writeMsg(h, []byte("SRVCHECK"))
	m, _ = readMsg(h, pipeBuf+1)
	logf("pipe: client's check of the server: %s", m)
	writeMsg(h, []byte("END"))
	windows.CloseHandle(cp)
	cmd.Wait()
	windows.CloseHandle(h)
	return nil
}

func errOr(err error) string {
	if err == nil {
		return "ok"
	}
	var en windows.Errno
	if errors.As(err, &en) {
		return fmt.Sprintf("%v (%d)", err, uint32(en))
	}
	return err.Error()
}

// impersonateCheck impersonates the pipe's client and reads the user and
// level of the thread token.
func impersonateCheck(h windows.Handle) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, e := procImpersonateNamedPipeClient.Call(uintptr(h))
	if r == 0 {
		return e
	}
	defer windows.RevertToSelf()
	var t windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &t); err != nil {
		return fmt.Errorf("impersonated, but OpenThreadToken: %w", err)
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return err
	}
	var lvl uint32
	var n uint32
	windows.GetTokenInformation(t, windows.TokenImpersonationLevel, (*byte)(unsafe.Pointer(&lvl)), 4, &n)
	return fmt.Errorf("ok: thread token user=%s impersonation level=%d (1=Identification, 2=Impersonation)", u.User.Sid, lvl)
}

func cmdPipeClient(args []string) error {
	fs := newFlags("pipeclient")
	if err := fs.Parse(args); err != nil {
		return err
	}
	name := fs.Arg(0)
	h, err := openPipe(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION)
	if err != nil {
		return fmt.Errorf("open %s: %w", name, err)
	}
	mode := uint32(windows.PIPE_READMODE_MESSAGE)
	if err := windows.SetNamedPipeHandleState(h, &mode, nil, nil); err != nil {
		return fmt.Errorf("SetNamedPipeHandleState: %w", err)
	}
	writeMsg(h, []byte("hello"))
	writeMsg(h, []byte("a"))
	writeMsg(h, []byte("bb"))
	writeMsg(h, []byte("ccc"))
	writeMsg(h, bytes.Repeat([]byte("x"), 100))
	writeMsg(h, bytes.Repeat([]byte("y"), 65536))
	if err := writeMsg(h, bytes.Repeat([]byte("z"), 1<<20)); err != nil {
		logf("pipeclient: 1 MiB write: %v", err)
	}
	if err := writeMsg(h, nil); err != nil {
		logf("pipeclient: zero-length write: %v", err)
	}
	var sock windows.Handle
	for {
		m, err := readMsg(h, pipeBuf+1)
		if err != nil {
			return fmt.Errorf("pipeclient read: %w", err)
		}
		w := strings.SplitN(string(m), " ", 2)
		switch w[0] {
		case "FILE":
			v, _ := strconv.ParseUint(w[1], 10, 64)
			buf := make([]byte, 100)
			var n uint32
			err := windows.ReadFile(windows.Handle(v), buf, &n, nil)
			reply := string(buf[:n])
			if err != nil {
				reply = "error: " + err.Error()
			}
			writeMsg(h, []byte(reply))
			windows.CloseHandle(windows.Handle(v))
		case "SOCKNET":
			// As SOCKWSA, then into Go's net package.
			var info windows.WSAProtocolInfo
			copy((*[unsafe.Sizeof(info)]byte)(unsafe.Pointer(&info))[:], m[len("SOCKNET "):])
			var d windows.WSAData
			windows.WSAStartup(0x202, &d)
			s, err := windows.WSASocket(-1, -1, -1, &info, 0, windows.WSA_FLAG_OVERLAPPED|windows.WSA_FLAG_NO_HANDLE_INHERIT)
			if err != nil {
				writeMsg(h, []byte("WSASocket: "+err.Error()))
				continue
			}
			pc, err := net.FilePacketConn(os.NewFile(uintptr(s), "udp"))
			if err != nil {
				writeMsg(h, []byte("FilePacketConn: "+err.Error()))
				continue
			}
			writeMsg(h, []byte("ready"))
			pc.SetReadDeadline(time.Now().Add(3 * time.Second))
			buf := make([]byte, 64)
			n, from, err := pc.ReadFrom(buf)
			writeMsg(h, []byte(fmt.Sprintf("net.FilePacketConn ok; ReadFrom n=%d from=%v data=%q err=%v", n, from, buf[:n], err)))
			pc.Close()
		case "SOCKWSA":
			var info windows.WSAProtocolInfo
			raw := m[len("SOCKWSA "):]
			if len(raw) != int(unsafe.Sizeof(info)) {
				writeMsg(h, []byte("bad size"))
				continue
			}
			copy((*[unsafe.Sizeof(info)]byte)(unsafe.Pointer(&info))[:], raw)
			var d windows.WSAData
			windows.WSAStartup(0x202, &d)
			s, err := windows.WSASocket(-1, -1, -1, &info, 0, windows.WSA_FLAG_OVERLAPPED)
			if err != nil {
				writeMsg(h, []byte("WSASocket: "+err.Error()))
				continue
			}
			sock = s
			writeMsg(h, []byte("ready"))
			writeMsg(h, []byte(recvOne(sock)))
		case "SOCKDUP":
			v, _ := strconv.ParseUint(w[1], 10, 64)
			sock = windows.Handle(v)
			writeMsg(h, []byte("ready"))
			writeMsg(h, []byte(recvOne(sock)))
		case "SRVCHECK":
			var spid uint32
			err := windows.GetNamedPipeServerProcessId(h, &spid)
			ssid, serr := processSID(spid)
			me, _ := userSID()
			owner := "?"
			if sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION); err == nil {
				if o, _, err := sd.Owner(); err == nil {
					owner = o.String()
				}
			}
			writeMsg(h, []byte(fmt.Sprintf("GetNamedPipeServerProcessId=%d (parent %d) err=%v; server token user=%s err=%v; same as mine=%v; the pipe's owner SID=%s",
				spid, os.Getppid(), err, ssid, serr, ssid == me.String(), owner)))
		case "END":
			windows.CloseHandle(h)
			return nil
		}
	}
}

// recvOne reads one datagram from a raw socket handle, and also says
// whether net.FilePacketConn could have wrapped it.
func recvOne(s windows.Handle) string {
	f := os.NewFile(uintptr(s), "udp")
	_, ferr := net.FilePacketConn(f)
	buf := make([]byte, 200)
	tv := uint32(3000)
	windows.Setsockopt(s, windows.SOL_SOCKET, windows.SO_RCVTIMEO, (*byte)(unsafe.Pointer(&tv)), 4)
	n, from, err := windows.Recvfrom(s, buf, 0)
	var fa string
	if in, ok := from.(*windows.SockaddrInet4); ok {
		fa = fmt.Sprintf("%v:%d", net.IP(in.Addr[:]), in.Port)
	}
	runtime.KeepAlive(f)
	return fmt.Sprintf("recvfrom n=%d from=%s data=%q err=%v; net.FilePacketConn: %v", n, fa, buf[:n], err, ferr)
}

var _ = time.Second
