package addrwatch

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// netnsChild names the role of a test binary run inside a namespace of
// its own.
const netnsChild = "MOSEY_ADDRWATCH_NETNS_CHILD"

func TestTheWatcherOpensAndClosesWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	out, err := Watch(ctx, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Skipf("no route socket here: %v", err)
	}
	cancel()
	// A report may already be waiting, from a change on this machine;
	// then the channel closes.
	for range out {
	}
}

// The real kernel's messages are parsed as the spec says: in a network
// namespace of its own, which changes nothing on this machine, a child
// brings its loopback up, and the kernel's new 127.0.0.1 and ::1 are
// reported. It runs only where an unprivileged user may make a user and
// network namespace.
func TestBringingALinkUpWithAddressesIsReported(t *testing.T) {
	if os.Getenv(netnsChild) == "1" {
		bringLoopbackUp(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBringingALinkUpWithAddressesIsReported$", "-test.v")
	cmd.Env = append(os.Environ(), netnsChild+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
	}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err != nil && !errors.As(err, &exit):
		t.Skipf("no user and network namespace here: %v", err)
	case err != nil:
		t.Fatalf("the child failed: %v\n%s", err, out)
	case strings.Contains(string(out), "--- SKIP"):
		t.Skipf("the child skipped:\n%s", out)
	case !strings.Contains(string(out), "--- PASS: TestBringingALinkUpWithAddressesIsReported"):
		t.Fatalf("the child ran no test:\n%s", out)
	}
}

// bringLoopbackUp is the child: it watches, sets lo up with an
// RTM_NEWLINK request, and waits for the report that the kernel's new
// loopback addresses make.
func bringLoopbackUp(t *testing.T) {
	out, err := Watch(t.Context(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Skipf("no route socket in the namespace: %v", err)
	}
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	// struct nlmsghdr, then struct ifinfomsg: family, pad, type, index 1
	// (a new namespace's loopback), flags and the mask of those changed.
	req := make([]byte, hdrLen+16)
	binary.NativeEndian.PutUint32(req[0:], uint32(len(req)))
	binary.NativeEndian.PutUint16(req[4:], unix.RTM_NEWLINK)
	binary.NativeEndian.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_ACK)
	binary.NativeEndian.PutUint32(req[8:], 1)
	binary.NativeEndian.PutUint32(req[hdrLen+4:], 1)
	binary.NativeEndian.PutUint32(req[hdrLen+8:], unix.IFF_UP)
	binary.NativeEndian.PutUint32(req[hdrLen+12:], unix.IFF_UP)
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		t.Fatalf("asking for lo up: %v", err)
	}
	ack := make([]byte, 4096)
	n, _, err := unix.Recvfrom(fd, ack, 0)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}
	if n < hdrLen+4 || binary.NativeEndian.Uint16(ack[4:]) != unix.NLMSG_ERROR {
		t.Fatalf("the answer is %x", ack[:n])
	}
	if code := int32(binary.NativeEndian.Uint32(ack[hdrLen:])); code != 0 {
		errno := syscall.Errno(-code)
		// Some hosts make the namespaces but give them no capabilities:
		// Ubuntu 24.04's AppArmor does so to unprivileged users, as on
		// GitHub's runners. That is a fact about the host, not about the
		// watcher, so the child skips; the parent reads "--- SKIP" only
		// when the child exits 0, so a skip is never taken for a failure.
		if errno == syscall.EPERM || errno == syscall.EACCES {
			t.Skipf("this namespace may not bring lo up: %v", errno)
		}
		t.Fatalf("lo up was refused: %v", errno)
	}
	// The kernel sent its notices before its answer, so the report comes
	// with no further change.
	if _, ok := <-out; !ok {
		t.Fatal("the watcher stopped with no report")
	}
}
