//go:build linux || darwin

package server

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/startup"
)

// The forward tests run the spawner's side in process and the role as a
// copy of this test binary, `--serve=forward` (fakeServe), on fakeNet: the
// host's own network, and a few names that make the role hang or send the
// wrong fd, as a role that a DNS answer had subverted might.

// The test names and the addresses they resolve to, which fakeNet.dial
// answers with the wrong fd (TEST-NET-1, RFC 5737: never a real host).
const (
	hangHost        = "hang.invalid"
	wrongKindHost   = "wrong-kind.invalid"
	pipeHost        = "pipe.invalid"
	wrongFamilyHost = "wrong-family.invalid"
)

var (
	wrongKindAddr   = netip.MustParseAddr("192.0.2.10")
	pipeAddr        = netip.MustParseAddr("192.0.2.11")
	wrongFamilyAddr = netip.MustParseAddr("192.0.2.12")
)

type fakeNet struct{ systemNet }

func (n fakeNet) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	switch host {
	case hangHost:
		// Longer than any test's ForwardTimeout: the spawner kills it.
		time.Sleep(time.Hour)
	case wrongKindHost:
		return []netip.Addr{wrongKindAddr}, nil
	case pipeHost:
		return []netip.Addr{pipeAddr}, nil
	case wrongFamilyHost:
		return []netip.Addr{wrongFamilyAddr}, nil
	}
	return n.systemNet.lookup(ctx, host)
}

func (n fakeNet) dial(ctx context.Context, kind ipc.ForwardKind, to netip.AddrPort) (*os.File, error) {
	other := unix.SOCK_DGRAM
	if kind == ipc.ForwardUDP {
		other = unix.SOCK_STREAM
	}
	switch to.Addr() {
	case wrongKindAddr:
		return rawSocket(unix.AF_INET, other)
	case wrongFamilyAddr:
		return rawSocket(unix.AF_UNIX, unix.SOCK_STREAM)
	case pipeAddr:
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		w.Close()
		return r, nil
	}
	return n.systemNet.dial(ctx, kind, to)
}

func rawSocket(family, typ int) (*os.File, error) {
	fd, err := unix.Socket(family, typ, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "socket"), nil
}

// forwardSpawner is a spawner with nothing but what forwards need, whose
// Self is this test binary.
func forwardSpawner(t *testing.T) *spawner {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &spawner{
		cfg:      SpawnerConfig{Self: startup.Process{Path: self}},
		start:    newStarter(),
		log:      discardLog(),
		forwards: newForwardState(),
	}
	t.Cleanup(func() {
		// Every role is reaped before the test ends, so none outlives it.
		s.killForwards()
		for len(s.forwards.roles) > 0 {
			ev := nextForwardEvent(t, s)
			if ev.answer == nil {
				s.forwardEvent(ev)
			} else if ev.answer.Conn != nil {
				ev.answer.Conn.Close()
			}
		}
	})
	return s
}

func nextForwardEvent(t *testing.T, s *spawner) forwardEvent {
	t.Helper()
	select {
	case ev := <-s.forwards.events:
		return ev
	case <-time.After(time.Minute):
		t.Fatal("no news of a forward")
	}
	return forwardEvent{}
}

// forward asks the spawner for m and returns proto's answer and how the
// role ended.
func forward(t *testing.T, s *spawner, m ipc.Forward) (ipc.ForwardConn, *os.ProcessState) {
	t.Helper()
	now, err := s.startForward(m)
	if err != nil {
		t.Fatal(err)
	}
	if now != nil {
		t.Fatalf("an answer at once: %+v", *now)
	}
	ev := nextForwardEvent(t, s)
	if ev.answer == nil || ev.id != m.ID {
		t.Fatalf("the first event is %+v", ev)
	}
	end := nextForwardEvent(t, s)
	if end.answer != nil || end.id != m.ID {
		t.Fatalf("the second event is %+v", end)
	}
	s.forwardEvent(end)
	if ev.answer.Conn != nil {
		t.Cleanup(func() { ev.answer.Conn.Close() })
	}
	return *ev.answer, end.ended
}

func TestTheForwardRoleConnectsOnlyToItsDestination(t *testing.T) {
	s := forwardSpawner(t)
	dest, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	bystander, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer bystander.Close()
	port := uint16(dest.Addr().(*net.TCPAddr).Port)

	ans, st := forward(t, s, ipc.Forward{ID: 1, Kind: ipc.ForwardTCP, Port: port, Host: "127.0.0.1"})
	if ans.Status != ipc.ForwardOK || ans.Addr != netip.MustParseAddr("127.0.0.1") || ans.Conn == nil {
		t.Fatalf("got %+v", ans)
	}
	if st == nil || !st.Success() {
		t.Errorf("the role ended %s", describe(st))
	}
	dest.(*net.TCPListener).SetDeadline(time.Now().Add(time.Minute))
	c, err := dest.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := ans.Conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(time.Minute))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("the destination read %q, %v", buf, err)
	}
	// The role has exited, so every connection it made is in a listener's
	// queue by now, on loopback: the bystander has none.
	bystander.(*net.TCPListener).SetDeadline(time.Now())
	if c, err := bystander.Accept(); err == nil {
		c.Close()
		t.Error("the role connected to another port too")
	}

	// A UDP flow's socket is connected: it takes datagrams from the
	// destination alone (jump.md §4.5).
	udest, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer udest.Close()
	uport := uint16(udest.LocalAddr().(*net.UDPAddr).Port)
	uans, _ := forward(t, s, ipc.Forward{ID: 2, Kind: ipc.ForwardUDP, Port: uport, Host: "127.0.0.1"})
	if uans.Status != ipc.ForwardOK || uans.Conn == nil {
		t.Fatalf("got %+v", uans)
	}
	if _, err := uans.Conn.Write([]byte("u1")); err != nil {
		t.Fatal(err)
	}
	udest.SetDeadline(time.Now().Add(time.Minute))
	n, from, err := udest.ReadFromUDPAddrPort(buf)
	if err != nil || string(buf[:n]) != "u1" {
		t.Fatalf("the destination read %q, %v", buf[:n], err)
	}
	stranger, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	if _, err := stranger.WriteToUDPAddrPort([]byte("x"), from); err != nil {
		t.Fatal(err)
	}
	if _, err := udest.WriteToUDPAddrPort([]byte("u2"), from); err != nil {
		t.Fatal(err)
	}
	uans.Conn.SetReadDeadline(time.Now().Add(time.Minute))
	if n, err := uans.Conn.Read(buf); err != nil || string(buf[:n]) != "u2" {
		t.Fatalf("the flow read %q, %v", buf[:n], err)
	}
}

func TestTheSpawnerRefusesAForwardedFdOfTheWrongKind(t *testing.T) {
	s := forwardSpawner(t)
	id := uint32(0)
	for _, host := range []string{wrongKindHost, pipeHost, wrongFamilyHost} {
		for _, kind := range []ipc.ForwardKind{ipc.ForwardTCP, ipc.ForwardUDP} {
			id++
			ans, st := forward(t, s, ipc.Forward{ID: id, Kind: kind, Port: 22, Host: host})
			if ans.Status != ipc.ForwardUnavailable || ans.Conn != nil {
				t.Errorf("%s %s: got %+v", kind, host, ans)
			}
			// The role answered status 0 with its fd and exited, or was
			// killed after it: the refusal is the spawner's own check.
			if st == nil || !st.Success() && !killed(st) {
				t.Errorf("%s %s: the role ended %s", kind, host, describe(st))
			}
		}
	}
}

func killed(st *os.ProcessState) bool {
	ws, ok := st.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGKILL
}

func TestTheForwardRolesArgvHasNoDestination(t *testing.T) {
	s := forwardSpawner(t)
	if now, err := s.startForward(ipc.Forward{ID: 1, Kind: ipc.ForwardTCP, Port: 2222, Host: hangHost}); err != nil || now != nil {
		t.Fatal(now, err)
	}
	c := s.forwards.roles[1]
	if len(c.cmd.Args) != 2 || c.cmd.Args[1] != "--serve=forward" {
		t.Errorf("argv %q", c.cmd.Args)
	}
	if len(c.cmd.Env) != 0 && !soakBuild {
		t.Errorf("environment %q", c.cmd.Env)
	}
	// What other users would read, where there is a /proc.
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(c.cmd.Process.Pid) + "/cmdline"); err == nil {
		if bytes.Contains(b, []byte(hangHost)) || bytes.Contains(b, []byte("2222")) {
			t.Errorf("cmdline %q", b)
		}
	}
}

func TestTheSpawnerKillsAForwardRoleThatHangsAtForwardTimeout(t *testing.T) {
	s := forwardSpawner(t)
	// Short, so the test is quick; nothing here measures it.
	s.forwards.timeout = 500 * time.Millisecond
	ans, st := forward(t, s, ipc.Forward{ID: 7, Kind: ipc.ForwardTCP, Port: 22, Host: hangHost})
	if ans.Status != ipc.ForwardUnreachable || ans.Conn != nil {
		t.Errorf("got %+v", ans)
	}
	if !killed(st) {
		t.Errorf("the role ended %s, not by SIGKILL", describe(st))
	}
	if len(s.forwards.roles) != 0 {
		t.Errorf("%d roles still counted", len(s.forwards.roles))
	}
}

func TestAForwardBeyondMaxForwardsGetsLimitAtOnce(t *testing.T) {
	s := forwardSpawner(t)
	s.forwards.timeout = time.Hour
	for id := uint32(1); id <= MaxForwards; id++ {
		if now, err := s.startForward(ipc.Forward{ID: id, Kind: ipc.ForwardTCP, Port: 22, Host: hangHost}); err != nil || now != nil {
			t.Fatal(now, err)
		}
	}
	now, err := s.startForward(ipc.Forward{ID: MaxForwards + 1, Kind: ipc.ForwardTCP, Port: 22, Host: hangHost})
	if err != nil || now == nil || now.Status != ipc.ForwardLimit || now.ID != MaxForwards+1 {
		t.Fatalf("got %+v, %v", now, err)
	}
	if len(s.forwards.roles) != MaxForwards {
		t.Errorf("%d roles running", len(s.forwards.roles))
	}
}

// Each Forward's id is larger than the one before (server.md §3.4); any
// other is proto breaking the protocol, and starts nothing.
func TestTheSpawnerRefusesAForwardIdThatIsNotLarger(t *testing.T) {
	s := forwardSpawner(t)
	s.forwards.timeout = time.Hour
	if _, err := s.startForward(ipc.Forward{ID: 5, Kind: ipc.ForwardTCP, Port: 22, Host: hangHost}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint32{5, 4, 0} {
		if _, err := s.startForward(ipc.Forward{ID: id, Kind: ipc.ForwardTCP, Port: 22, Host: hangHost}); err == nil {
			t.Errorf("id %d after 5 accepted", id)
		}
	}
	if len(s.forwards.roles) != 1 {
		t.Errorf("%d roles running", len(s.forwards.roles))
	}
}

// A role that cannot parse its request exits with status 6, and the
// spawner's answer is unavailable (server.md §2.14 step 3).
func TestTheForwardRoleExitsSixOnAMalformedRequest(t *testing.T) {
	l, r, err := ipc.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := ipc.WriteRecord(l, []byte{9, 0, 22, 1, 'b'}); err != nil {
		t.Fatal(err)
	}
	if got := runForward(context.Background(), r, discardLog(), fakeNet{}); got != forwardMalformed {
		t.Errorf("exit %d, want %d", got, forwardMalformed)
	}
	if forwardMalformed != 6 {
		t.Errorf("forwardMalformed is %d", forwardMalformed)
	}
}
