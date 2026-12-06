//go:build unix

package sshclient

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/danielbodart/mosey/internal/userenv"
)

// proxyKillDelay is how long a ProxyCommand has to exit after SIGTERM
// before SIGKILL (ssh.md §7) [choice].
const proxyKillDelay = time.Second

// startProxy runs a ProxyCommand and returns its stdin and stdout as the
// connection (plan §5, ssh.md §7). It runs as /bin/sh -c 'exec COMMAND':
// /bin/sh is on Linux, macOS and Android 10 and later (a link to
// /system/bin, measured on dan-phone), and does not depend on $SHELL,
// and exec leaves no shell behind, as ssh does [ssh: ssh_config(5)]. Its
// stderr goes to stderr, so a message such as the wake-on-LAN gateway's
// reaches the user. With batch (R3's reconnect) it runs in a session of
// its own with SSH_ASKPASS_REQUIRE=never, as OpenSSH's ssh runs it, so
// nothing it starts can open /dev/tty or ask (bootstrap.md §9.2.2).
func startProxy(command string, environ userenv.Environ, batch bool, stderr io.Writer) (net.Conn, error) {
	toChild, ours, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	theirs, fromChild, err := os.Pipe()
	if err != nil {
		toChild.Close()
		ours.Close()
		return nil, err
	}
	cmd := exec.Command("/bin/sh", "-c", "exec "+command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = toChild, fromChild, stderr
	cmd.WaitDelay = proxyKillDelay
	cmd.Env = environ.List()
	if batch {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=never")
	}
	err = cmd.Start()
	// The child has its own copies of its ends now.
	toChild.Close()
	fromChild.Close()
	if err != nil {
		ours.Close()
		theirs.Close()
		return nil, err
	}
	return &proxyConn{r: theirs, w: ours, cmd: cmd, command: command}, nil
}

// proxyConn is a ProxyCommand's two pipes as a net.Conn. *os.File pipes
// take deadlines, so ConnectTimeout works on them as on TCP.
type proxyConn struct {
	r, w    *os.File
	cmd     *exec.Cmd
	command string
	once    sync.Once
}

func (p *proxyConn) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *proxyConn) Write(b []byte) (int, error) { return p.w.Write(b) }

// Close closes both pipes, sends SIGTERM, and waits for the command.
// After proxyKillDelay it sends SIGKILL (ssh.md §7).
func (p *proxyConn) Close() error {
	p.once.Do(func() {
		p.w.Close()
		p.r.Close()
		p.cmd.Process.Signal(syscall.SIGTERM)
		kill := time.AfterFunc(proxyKillDelay, func() { p.cmd.Process.Kill() })
		p.cmd.Wait()
		kill.Stop()
	})
	return nil
}

func (p *proxyConn) LocalAddr() net.Addr  { return proxyAddr("mosey") }
func (p *proxyConn) RemoteAddr() net.Addr { return proxyAddr(p.command) }

func (p *proxyConn) SetDeadline(t time.Time) error {
	return errors.Join(p.r.SetReadDeadline(t), p.w.SetWriteDeadline(t))
}
func (p *proxyConn) SetReadDeadline(t time.Time) error  { return p.r.SetReadDeadline(t) }
func (p *proxyConn) SetWriteDeadline(t time.Time) error { return p.w.SetWriteDeadline(t) }

// proxyAddr names the command, for messages only.
type proxyAddr string

func (a proxyAddr) Network() string { return "proxycommand" }
func (a proxyAddr) String() string  { return string(a) }
