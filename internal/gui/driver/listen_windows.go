package driver

import (
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/danielbodart/mosey/internal/userenv"
)

// On Windows the driver is a named pipe, not a Unix socket: Windows
// gives a Unix socket no peer credentials, so a socket would let any
// local process in (driver.md §3) [D: Claude, 2026-12-24]. The pipe's
// security descriptor lets only this user's SID open it, and moseygui
// also checks the user of the client at the other end, as the peer uid
// check does on Unix. The client checks that this user owns the pipe,
// because a pipe's name is global: another user could make one first.
//
// Neither side opens the other's process. A process of an SSH session
// (Bitvise) has a DACL that lets only its own logon session open it,
// so the desktop's moseygui could not open the client's process to read
// its token [M: Windows 11 build 26300, Bitvise SSH Server 9.69,
// 2026-12-24: OpenProcess gave ERROR_ACCESS_DENIED]. The server reads
// the client's token by impersonation instead, at the identification
// level that the client allows, and the client reads the pipe's owner.

// pipePrefix starts the name of each driver's pipe. The pid follows.
// Pipe names are global, so a test gives its own (testPipes).
var pipePrefix = `\\.\pipe\moseygui-driver-`

// pipeBuf is the pipe's buffer size each way: a hint to the system,
// which grows it as needed. One request line is at most MaxLine.
const pipeBuf = 64 << 10

// SocketPath is the pipe of the moseygui with process id pid. Pipe names
// are not files, so d is not used.
func SocketPath(_ userenv.Dirs, pid int) string {
	return pipePrefix + strconv.Itoa(pid)
}

// Listen makes the driver's pipe for the moseygui with process id pid.
func Listen(d userenv.Dirs, pid int) (*Server, error) {
	me, err := userSID(windows.CurrentProcess())
	if err != nil {
		return nil, fmt.Errorf("starting the driver: %w", err)
	}
	ln, err := listenPipe(SocketPath(d, pid), me)
	if err != nil {
		return nil, fmt.Errorf("starting the driver: %w", err)
	}
	s := newServer()
	s.ln, s.path = ln, ln.name
	return s, nil
}

// pipeSDDL is the security descriptor of a pipe that only sid may
// open: a protected DACL (P, so nothing is inherited) with one entry
// that gives sid all access (GA). An object with no integrity label is
// medium, so a low-integrity process of the same user, such as a
// browser's sandbox, cannot write to it either.
// The owner is sid too, set here: an elevated administrator's objects
// are owned by Administrators by default, and the client checks the
// owner. Only a process of sid, or one with the restore privilege, can
// make an object that sid owns.
func pipeSDDL(sid string) string { return "O:" + sid + "D:P(A;;GA;;;" + sid + ")" }

// pipeListener is a net.Listener on a named pipe. One instance waits for
// a client at any time, so a client never finds no pipe between two
// accepts.
type pipeListener struct {
	name string
	path *uint16
	sa   *windows.SecurityAttributes
	me   *windows.SID
	// stop wakes an Accept that waits, when Close is called.
	stop windows.Handle

	mu     sync.Mutex
	next   windows.Handle // the instance that waits, or InvalidHandle
	closed bool
}

var _ net.Listener = (*pipeListener)(nil)

func listenPipe(name string, me *windows.SID) (*pipeListener, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString(pipeSDDL(me.String()))
	if err != nil {
		return nil, fmt.Errorf("making the pipe's security descriptor: %w", err)
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	l := &pipeListener{name: name, path: path, sa: sa, me: me, stop: stop}
	// FIRST_PIPE_INSTANCE: if another process made a pipe of this name
	// first, Listen fails, and moseygui never serves on its pipe.
	if l.next, err = l.instance(true); err != nil {
		windows.CloseHandle(stop)
		return nil, fmt.Errorf("making the pipe %s: %w", name, err)
	}
	return l, nil
}

// instance makes one more instance of the pipe. Byte mode, so the pipe
// is a stream as a socket is; remote clients are refused, so only this
// machine reaches it.
func (l *pipeListener) instance(first bool) (windows.Handle, error) {
	flags := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if first {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	return windows.CreateNamedPipe(l.path, flags,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		windows.PIPE_UNLIMITED_INSTANCES, pipeBuf, pipeBuf, 0, l.sa)
}

// Accept waits for a client on the waiting instance, makes the next
// instance, and gives the connected one as a net.Conn.
func (l *pipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	h := l.next
	l.next = windows.InvalidHandle
	l.mu.Unlock()
	if h == windows.InvalidHandle {
		var err error
		if h, err = l.instance(false); err != nil {
			return nil, fmt.Errorf("making an instance of %s: %w", l.name, err)
		}
	}
	if err := l.connect(h); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	next, err := l.instance(false)
	l.mu.Lock()
	if err == nil {
		if l.closed {
			windows.CloseHandle(next)
		} else {
			l.next = next
		}
	}
	l.mu.Unlock()
	return newPipeConn(h, l.name), nil
}

// connect waits for a client to open h, or for Close.
func (l *pipeListener) connect(h windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	ov := windows.Overlapped{HEvent: ev}
	switch err := windows.ConnectNamedPipe(h, &ov); {
	case err == nil, errors.Is(err, windows.ERROR_PIPE_CONNECTED):
		// A client came between the pipe's making and this call.
		return nil
	case !errors.Is(err, windows.ERROR_IO_PENDING):
		return fmt.Errorf("waiting for a client on %s: %w", l.name, err)
	}
	r, err := windows.WaitForMultipleObjects([]windows.Handle{ev, l.stop}, false, windows.INFINITE)
	if err != nil || r != windows.WAIT_OBJECT_0 {
		// Close, or a wait that failed: the connect is cancelled and
		// waited for, so the system writes no more into ov.
		windows.CancelIoEx(h, &ov)
		var n uint32
		windows.GetOverlappedResult(h, &ov, &n, true)
		return net.ErrClosed
	}
	var n uint32
	if err := windows.GetOverlappedResult(h, &ov, &n, false); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return fmt.Errorf("waiting for a client on %s: %w", l.name, err)
	}
	return nil
}

// Close stops Accept. Connections that were accepted stay open.
func (l *pipeListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	windows.SetEvent(l.stop)
	if l.next != windows.InvalidHandle {
		windows.CloseHandle(l.next)
		l.next = windows.InvalidHandle
	}
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr(l.name) }

// pipeAddr is a pipe's name as a net.Addr.
type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

// pipeConn is one connected pipe end as a net.Conn. os.File reads and
// writes it through the runtime's poller, since the handle is
// overlapped, so Close wakes a blocked read and deadlines work.
type pipeConn struct {
	*os.File
	h    windows.Handle
	name string
}

func newPipeConn(h windows.Handle, name string) *pipeConn {
	return &pipeConn{File: os.NewFile(uintptr(h), name), h: h, name: name}
}

func (c *pipeConn) LocalAddr() net.Addr  { return pipeAddr(c.name) }
func (c *pipeConn) RemoteAddr() net.Addr { return pipeAddr(c.name) }

// samePeer says whether the client at the other end of c runs as this
// user: the user SID of its token, which the server reads by
// impersonation, is this process's.
func samePeer(conn net.Conn) bool {
	c, ok := conn.(*pipeConn)
	if !ok {
		return false
	}
	them, err := clientSID(c.h)
	if err != nil {
		return false
	}
	me, err := userSID(windows.CurrentProcess())
	return err == nil && windows.EqualSid(them, me)
}

var impersonateNamedPipeClient = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

// clientSID is the user SID of the client of the pipe h. The thread
// takes the client's token for the read, and gives it back with
// RevertToSelf. The work runs on a goroutine of its own whose thread is
// locked: if RevertToSelf fails, the goroutine ends with the thread
// still locked, so Go ends the thread and no other code runs as the
// client.
func clientSID(h windows.Handle) (*windows.SID, error) {
	type result struct {
		sid *windows.SID
		err error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		if r, _, err := impersonateNamedPipeClient.Call(uintptr(h)); r == 0 {
			runtime.UnlockOSThread()
			ch <- result{nil, fmt.Errorf("reading the driver client's user: %w", err)}
			return
		}
		var t windows.Token
		// openAsSelf: the thread's own token is asked, not the
		// client's, to open the thread: an identification token
		// cannot open objects.
		err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &t)
		if rerr := windows.RevertToSelf(); rerr != nil {
			if err == nil {
				t.Close()
			}
			ch <- result{nil, fmt.Errorf("reverting from the driver client's user: %w", rerr)}
			return // the thread stays locked, so it ends
		}
		runtime.UnlockOSThread()
		if err != nil {
			ch <- result{nil, fmt.Errorf("opening the driver client's token: %w", err)}
			return
		}
		defer t.Close()
		u, err := t.GetTokenUser()
		if err != nil {
			ch <- result{nil, fmt.Errorf("reading the driver client's user: %w", err)}
			return
		}
		sid, err := u.User.Sid.Copy()
		ch <- result{sid, err}
	}()
	r := <-ch
	return r.sid, r.err
}

// ownedByMe says whether this user owns the object h.
func ownedByMe(h windows.Handle) bool {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	me, err := userSID(windows.CurrentProcess())
	return err == nil && windows.EqualSid(owner, me)
}

// userSID is the user SID in the token of process p.
func userSID(p windows.Handle) (*windows.SID, error) {
	var t windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t); err != nil {
		return nil, fmt.Errorf("opening a process token: %w", err)
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("reading a token's user: %w", err)
	}
	// A copy, so the SID does not point into the token's buffer.
	return u.User.Sid.Copy()
}

// sockets is the name and the pid of each driver pipe on this machine,
// for the client to try. A pipe of another user's moseygui is listed
// too, but its DACL refuses the open, and dialPath checks the server.
func sockets(userenv.Dirs) (paths, pids []string) {
	pattern, _ := windows.UTF16PtrFromString(`\\.\pipe\*`)
	var fd windows.Win32finddata
	h, err := windows.FindFirstFile(pattern, &fd)
	if err != nil {
		return nil, nil
	}
	defer windows.FindClose(h)
	base := strings.TrimPrefix(pipePrefix, `\\.\pipe\`)
	for {
		name := windows.UTF16ToString(fd.FileName[:])
		if pid, ok := strings.CutPrefix(name, base); ok {
			if _, err := strconv.ParseUint(pid, 10, 32); err == nil {
				paths = append(paths, pipePrefix+pid)
				pids = append(pids, pid)
			}
		}
		if windows.FindNextFile(h, &fd) != nil {
			return paths, pids
		}
	}
}

// busyWait bounds the wait for a free instance of a pipe: moseygui makes
// the next one as soon as it accepts, so this is short.
const busyWait = 2 * time.Second

// dialPath opens the pipe at path, and checks that this user owns it.
// SECURITY_IDENTIFICATION lets the server learn who the client is, but
// never act as the client.
func dialPath(path string) (net.Conn, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(busyWait)
	for {
		h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if errors.Is(err, windows.ERROR_PIPE_BUSY) && time.Now().Before(deadline) {
			time.Sleep(dialRetry)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", path, err)
		}
		if !ownedByMe(h) {
			windows.CloseHandle(h)
			return nil, fmt.Errorf("%s is not a pipe of this user's moseygui", path)
		}
		return newPipeConn(h, path), nil
	}
}

// alive says whether the process pid runs.
func alive(pid int) bool {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return false
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var code uint32
	return windows.GetExitCodeProcess(p, &code) == nil && code == 259 // STILL_ACTIVE
}
