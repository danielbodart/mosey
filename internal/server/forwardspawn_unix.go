//go:build linux || darwin

package server

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
)

// The spawner's side of forwarding (server.md §2.14, §3.4): it checks
// proto's Forward, starts a forward role for it, writes the role the
// request, checks the role's answer and the fd that comes with it, and
// hands proto a ForwardConn. It does not resolve or connect: the role
// parses DNS answers, which are network input, and the spawner keeps
// network input out of itself (§1.2). So it trusts nothing the role
// sends.

// forwardEvent is a forward's news for the supervision loop: the answer
// for proto, and later the role's end.
type forwardEvent struct {
	id uint32
	// answer is proto's ForwardConn, or nil for the role's end.
	answer *ipc.ForwardConn
	// ended is how the role ended, with answer nil.
	ended *os.ProcessState
}

// forwardState is what the spawner keeps of the forwards: the last id, so
// each must be larger, and the roles still running, at most MaxForwards
// (§3.4).
type forwardState struct {
	last    uint32
	hasLast bool
	roles   map[uint32]*child
	// events carries the forwards' news to the supervision loop. Each
	// running role sends at most two, and at most MaxForwards run, so it
	// never blocks a sender.
	events chan forwardEvent
	// timeout is how long a role has to answer; zero is ForwardTimeout.
	// Tests shorten it.
	timeout time.Duration
}

func newForwardState() forwardState {
	return forwardState{roles: map[uint32]*child{}, events: make(chan forwardEvent, 2*MaxForwards)}
}

// startForward acts on proto's Forward. An error is a violation of §3.4,
// an id that is not larger than the one before. Otherwise it returns the
// answer to send proto at once, when no role can start, or nil when a
// role is on its way: its answer comes as a forwardEvent.
func (s *spawner) startForward(m ipc.Forward) (*ipc.ForwardConn, error) {
	f := &s.forwards
	if f.hasLast && m.ID <= f.last {
		return nil, fmt.Errorf("Forward id %d is not larger than %d", m.ID, f.last)
	}
	f.last, f.hasLast = m.ID, true
	if len(f.roles) >= MaxForwards {
		s.log.Warn("too many forwards in progress", "id", m.ID, "max", MaxForwards)
		return &ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardLimit}, nil
	}
	unavailable := &ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardUnavailable}
	local, remote, err := ipc.Pair()
	if err != nil {
		s.log.Warn("making the forward role's socket", "err", err)
		return unavailable, nil
	}
	// No argument but the role: the destination goes on fd 3, since on a
	// shared host other users can read argv in /proc/PID/cmdline (§2.14).
	c, err := s.startRole("forward", remote, 0)
	remote.Close()
	if err != nil {
		local.Close()
		s.log.Warn("starting the forward role", "err", err)
		return unavailable, nil
	}
	conn, err := ipc.NewConn(local, ipc.Spawner, ipc.ForwardRole)
	if err != nil {
		local.Close()
		conn = nil
	}
	f.roles[m.ID] = c
	s.log.Info("forward", "id", m.ID, "kind", m.Kind, "host", m.Host, "port", m.Port, "pid", c.cmd.Process.Pid)
	timeout := f.timeout
	if timeout == 0 {
		timeout = ForwardTimeout
	}
	go s.superviseForward(m, c, conn, c.born.Add(timeout))
	return nil, nil
}

// superviseForward waits for one role's answer until deadline, reaps the
// role, which exits once the spawner closes its end of fd 3, and only then
// sends the answer on. A role that has not answered, or not exited, by the
// deadline is killed.
//
// The answer waits for the role's exit because of darwin: the role's exit
// closes a Unix socket, and on darwin that close can start the kernel's
// collector of in-flight descriptors. If the socket is then in flight to
// proto, the collector can flush it, and proto reads 0 bytes from it
// forever ([M] 2026-12-10, dan-mac, macOS 15.7.4: 26 of 30 runs of
// TestAJumpSessionServesDirectTCPAndUDPInProtosSandbox, with the answer sent
// as the role exited, also with proto's sandbox off). The role's own side
// has the same rule (waitForSpawnerClose). The wait costs a process exit,
// a few milliseconds, once for each forward.
func (s *spawner) superviseForward(m ipc.Forward, c *child, conn *ipc.Conn, deadline time.Time) {
	ans := s.askForward(m, c, conn, deadline)
	if conn != nil {
		conn.Close()
	}
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	var st *os.ProcessState
	select {
	case st = <-c.done:
	case <-t.C:
		c.cmd.Process.Kill()
		st = <-c.done
	}
	events := s.forwards.events
	events <- forwardEvent{id: m.ID, answer: &ans}
	events <- forwardEvent{id: m.ID, ended: st}
}

// askForward writes the role its request and reads its answer, checked
// (§2.14 steps 2 to 4). A role that gives no answer by the deadline is
// killed, and the status is unreachable; a role that gives a bad one is
// killed too, and the status is unavailable.
func (s *spawner) askForward(m ipc.Forward, c *child, conn *ipc.Conn, deadline time.Time) ipc.ForwardConn {
	fail := func(status ipc.ForwardStatus, why string, err error) ipc.ForwardConn {
		c.cmd.Process.Kill()
		s.log.Warn(why, "id", m.ID, "err", err)
		return ipc.ForwardConn{ID: m.ID, Status: status}
	}
	if conn == nil {
		return fail(ipc.ForwardUnavailable, "the forward role has no socket", nil)
	}
	if err := conn.SendForwardRequest(ipc.ForwardRequest{Kind: m.Kind, Port: m.Port, Host: m.Host}); err != nil {
		return fail(ipc.ForwardUnavailable, "writing the forward request", err)
	}
	conn.File().SetReadDeadline(deadline)
	a, err := conn.RecvForwardAnswer()
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fail(ipc.ForwardUnreachable, "the forward role did not answer in time; killing it", err)
	}
	if err != nil {
		return fail(ipc.ForwardUnavailable, "the forward role's answer", err)
	}
	if a.Status != ipc.ForwardOK {
		s.log.Info("forward refused", "id", m.ID, "status", a.Status)
		return ipc.ForwardConn{ID: m.ID, Status: a.Status}
	}
	if err := checkForwardSocket(a.Conn, m.Kind, a.Addr); err != nil {
		a.Conn.Close()
		return fail(ipc.ForwardUnavailable, "the forward role sent the wrong fd", err)
	}
	s.log.Info("forward connected", "id", m.ID, "addr", a.Addr)
	return ipc.ForwardConn{ID: m.ID, Status: ipc.ForwardOK, Addr: a.Addr, Conn: a.Conn}
}

// checkForwardSocket says whether f is a socket of the kind asked for and
// of the address's family (§2.14 step 4): SO_TYPE SOCK_STREAM for tcp,
// SOCK_DGRAM for udp, and AF_INET or AF_INET6. proto cannot check it:
// its policy has no getsockopt (§6.3).
func checkForwardSocket(f *os.File, kind ipc.ForwardKind, addr netip.Addr) error {
	wantType := unix.SOCK_STREAM
	if kind == ipc.ForwardUDP {
		wantType = unix.SOCK_DGRAM
	}
	wantFamily := unix.AF_INET6
	if addr.Is4() {
		wantFamily = unix.AF_INET
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var typ, family int
	var serr error
	if err := raw.Control(func(fd uintptr) { typ, family, serr = socketKind(int(fd)) }); err != nil {
		return err
	}
	if serr != nil {
		return fmt.Errorf("not a socket: %w", serr)
	}
	if typ != wantType || family != wantFamily {
		return fmt.Errorf("a socket of type %d and family %d, not %d and %d", typ, family, wantType, wantFamily)
	}
	return nil
}

// forwardEvent acts on a forward's news in the supervision loop.
func (s *spawner) forwardEvent(ev forwardEvent) {
	if ev.answer != nil {
		s.answerForward(*ev.answer)
		return
	}
	delete(s.forwards.roles, ev.id)
	s.log.Info("the forward role ended", "id", ev.id, "status", describe(ev.ended))
}

// answerForward sends proto its ForwardConn. The spawner keeps its copy
// of the fd until proto's Received for it (passed.go). If proto is gone,
// its exit follows, and the session ends on that.
func (s *spawner) answerForward(a ipc.ForwardConn) {
	if err := s.ctl.Send(a); err != nil {
		if a.Conn != nil {
			a.Conn.Close()
		}
		s.log.Warn("sending proto a forward's answer", "id", a.ID, "err", err)
		return
	}
	if a.Conn != nil {
		s.passed.hold(a, a.Conn)
	}
}

// killForwards kills every forward role still running, at teardown. Their
// goroutines reap them.
func (s *spawner) killForwards() {
	for _, c := range s.forwards.roles {
		c.cmd.Process.Kill()
	}
}
