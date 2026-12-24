package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// pipeBusyWait is the pause before the next try when every instance of
// the agent's pipe is in use (ERROR_PIPE_BUSY) [choice]: the agent makes
// a new instance as soon as it accepts a client, so a short wait is
// enough, and ctx bounds the whole dial.
const pipeBusyWait = 20 * time.Millisecond

// dialPipe opens the named pipe at path as the agent connection.
//
// It calls CreateFile itself, not os.OpenFile, for two flags:
//   - FILE_FLAG_OVERLAPPED, so that os.NewFile gives the handle to Go's
//     poller, and deadlines and Close end a blocked Read
//     (os/file_windows.go: newFile asks IsNonblock of a new handle).
//   - SECURITY_SQOS_PRESENT with SECURITY_IDENTIFICATION, so that the
//     process at the far end of the pipe can identify the user but not
//     impersonate the user. Another process can make a pipe of this
//     name while the ssh-agent service is stopped [Microsoft:
//     CreateFileW, dwFlagsAndAttributes; "Impersonation Levels"].
//     os.OpenFile refuses these flags.
func dialPipe(ctx context.Context, path string) (net.Conn, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("the agent pipe %q: %w", path, err)
	}
	for {
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err == nil {
			f := os.NewFile(uintptr(h), path)
			if f == nil {
				windows.CloseHandle(h)
				return nil, fmt.Errorf("opening the agent pipe %s: no file", path)
			}
			return &pipeConn{f: f, addr: pipeAddr(path)}, nil
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			// A missing pipe is ERROR_FILE_NOT_FOUND, which is
			// fs.ErrNotExist: no agent.
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("opening the agent pipe %s: every instance is busy: %w", path, ctx.Err())
		case <-time.After(pipeBusyWait):
		}
	}
}

// pipeConn is a named pipe as a net.Conn, for the code that takes an
// agent connection.
type pipeConn struct {
	f    *os.File
	addr pipeAddr
}

func (c *pipeConn) Read(p []byte) (int, error)         { return c.f.Read(p) }
func (c *pipeConn) Write(p []byte) (int, error)        { return c.f.Write(p) }
func (c *pipeConn) Close() error                       { return c.f.Close() }
func (c *pipeConn) LocalAddr() net.Addr                { return c.addr }
func (c *pipeConn) RemoteAddr() net.Addr               { return c.addr }
func (c *pipeConn) SetDeadline(t time.Time) error      { return c.f.SetDeadline(t) }
func (c *pipeConn) SetReadDeadline(t time.Time) error  { return c.f.SetReadDeadline(t) }
func (c *pipeConn) SetWriteDeadline(t time.Time) error { return c.f.SetWriteDeadline(t) }

// pipeAddr is a pipe's path as a net.Addr.
type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }
