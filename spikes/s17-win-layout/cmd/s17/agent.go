//go:build windows

package main

// Question 3: what an ssh inside a session needs to find an agent. A
// fake agent answers SSH_AGENTC_REQUEST_IDENTITIES (11) with an empty
// SSH_AGENT_IDENTITIES_ANSWER (12) [doc: draft-miller-ssh-agent §4.4],
// and logs every connection. It listens on a named pipe, a native
// AF_UNIX socket, or a Cygwin/MSYS "socket file" (a file that names a
// loopback TCP port and a 16-byte secret), so `ssh-add -l` of each ssh
// on the machine can be pointed at each through SSH_AUTH_SOCK.

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// serveAgent speaks the agent protocol on rw until EOF.
func serveAgent(rw io.ReadWriter, who string) {
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(rw, hdr[:]); err != nil {
			logf("fakeagent %s: closed: %v", who, err)
			return
		}
		n := binary.BigEndian.Uint32(hdr[:])
		if n == 0 || n > 1<<18 {
			logf("fakeagent %s: bad length %d", who, n)
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(rw, body); err != nil {
			return
		}
		logf("fakeagent %s: request type %d (%d bytes)", who, body[0], n)
		if body[0] == 11 {
			rw.Write([]byte{0, 0, 0, 5, 12, 0, 0, 0, 0})
		} else {
			rw.Write([]byte{0, 0, 0, 1, 5})
		}
	}
}

type pipeRW struct{ h windows.Handle }

func (p pipeRW) Read(b []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(p.h, b, &n, nil)
	if err == nil && n == 0 {
		return 0, io.EOF
	}
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) {
		return int(n), io.EOF
	}
	return int(n), err
}

func (p pipeRW) Write(b []byte) (int, error) {
	var n uint32
	err := windows.WriteFile(p.h, b, &n, nil)
	return int(n), err
}

func cmdFakeAgent(args []string) error {
	fs := newFlags("fakeagent")
	pipe := fs.String("pipe", "", `named pipe, \\.\pipe\NAME`)
	unix := fs.String("unix", "", "AF_UNIX path")
	cyg := fs.String("cyg", "", "Cygwin socket file path")
	life := fs.Duration("for", 60*time.Second, "how long to serve")
	if err := fs.Parse(args); err != nil {
		return err
	}
	go func() { time.Sleep(*life); logf("fakeagent: done"); os.Exit(0) }()
	errc := make(chan error, 3)
	if *pipe != "" {
		go func() { errc <- agentPipe(*pipe) }()
	}
	if *unix != "" {
		os.Remove(*unix)
		l, err := net.Listen("unix", *unix)
		if err != nil {
			return err
		}
		logf("fakeagent: AF_UNIX %s", *unix)
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					errc <- err
					return
				}
				pid, _ := peerPID(c)
				go serveAgent(c, fmt.Sprintf("unix(peer pid %d)", pid))
			}
		}()
	}
	if *cyg != "" {
		go func() { errc <- agentCygwin(*cyg) }()
	}
	return <-errc
}

func agentPipe(name string) error {
	me, _ := userSID()
	sa, err := userOnlySD(me.String())
	if err != nil {
		return err
	}
	logf("fakeagent: named pipe %s (byte mode)", name)
	for {
		h, err := makePipe(name, sa, false, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE)
		if err != nil {
			return fmt.Errorf("CreateNamedPipe: %w", err)
		}
		if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			return err
		}
		var pid uint32
		windows.GetNamedPipeClientProcessId(h, &pid)
		go func() {
			serveAgent(pipeRW{h}, fmt.Sprintf("pipe(peer pid %d)", pid))
			windows.DisconnectNamedPipe(h)
			windows.CloseHandle(h)
		}()
	}
}

// agentCygwin serves a Cygwin AF_LOCAL emulation socket: the file holds
// "!<socket >PORT s GUID" and has the SYSTEM attribute; a client connects
// to 127.0.0.1:PORT, and the two sides exchange the 16-byte secret and
// then their (pid, uid, gid) before the stream is the agent's.
func agentCygwin(path string) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	var secret [16]byte
	rand.Read(secret[:])
	w := func(i int) uint32 { return binary.LittleEndian.Uint32(secret[i*4:]) }
	content := fmt.Sprintf("!<socket >%d s %08X-%08X-%08X-%08X", l.Addr().(*net.TCPAddr).Port, w(0), w(1), w(2), w(3))
	os.Remove(path)
	if err := os.WriteFile(path, []byte(content+"\x00"), 0o600); err != nil {
		return err
	}
	p, _ := windows.UTF16PtrFromString(path)
	windows.SetFileAttributes(p, windows.FILE_ATTRIBUTE_SYSTEM)
	logf("fakeagent: Cygwin socket file %s: %q", path, content)
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			var got [16]byte
			if _, err := io.ReadFull(c, got[:]); err != nil {
				logf("fakeagent cyg: reading the secret: %v", err)
				return
			}
			if got != secret {
				logf("fakeagent cyg: wrong secret %x", got)
				return
			}
			c.Write(secret[:])
			var cred [12]byte
			if _, err := io.ReadFull(c, cred[:]); err != nil {
				logf("fakeagent cyg: reading the peer's credentials: %v", err)
				return
			}
			logf("fakeagent cyg: secret ok; peer pid=%d uid=%d gid=%d", binary.LittleEndian.Uint32(cred[0:]), binary.LittleEndian.Uint32(cred[4:]), binary.LittleEndian.Uint32(cred[8:]))
			var mine [12]byte
			binary.LittleEndian.PutUint32(mine[0:], uint32(os.Getpid()))
			copy(mine[4:], cred[4:]) // the same uid and gid back
			c.Write(mine[:])
			serveAgent(c, "cygwin")
		}()
	}
}
