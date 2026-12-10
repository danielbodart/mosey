//go:build linux || darwin

package server

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/handshake"
)

// A darwin server does not offer direct-tcp and direct-udp until proto's
// Seatbelt profile is measured with a forwarded socket (jump.md §6.5), so
// it refuses !attach=jump with platform and the detail attach, before it
// starts anything (server.md §2.12, bootstrap.md §6.4). On Linux the test
// gives the launcher darwin's offer. Self is empty, so a launcher that
// went on to start a spawner would fail with internal instead.
func TestADarwinServerRefusesAJumpLineWithPlatform(t *testing.T) {
	if runtime.GOOS != "darwin" {
		saved := offeredChannels
		offeredChannels = []handshake.ChannelType{handshake.ChannelTerminal, handshake.ChannelAgent}
		t.Cleanup(func() { offeredChannels = saved })
	}
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: jumpKey(t),
	})
	var stdout, stderr bytes.Buffer
	l := &Launcher{Stdin: bytes.NewReader(line), Stdout: &stdout, Stderr: &stderr,
		Env: envOf("HOME="+t.TempDir(), "XDG_RUNTIME_DIR="+runtimeDir(t))}
	if err := l.Run(t.Context()); err == nil {
		t.Fatal("the launcher accepted a jump line")
	}
	e, err := bootstrap.ParseErrorLine(stdout.Bytes())
	if err != nil || e.Code != bootstrap.CodePlatform || e.Detail != "attach" {
		t.Errorf("stdout %q (%v), not platform with the detail attach", stdout.String(), err)
	}
	if !strings.Contains(stderr.String(), "jump host") {
		t.Errorf("stderr %q does not say why", stderr.String())
	}
	// The spawner trusts no other process's parse: it refuses the line too.
	if err := checkClientLine(line); err == nil {
		t.Error("the spawner accepted a jump line on a server that does not offer forwarding")
	}
}

// A Linux server, which offers forwarding, takes a jump line straight to a
// spawner: the spawner's own check passes it, with no name of the
// client's (server.md §2.12).
func TestAServerThatOffersForwardingTakesAJumpLine(t *testing.T) {
	if !offersForwarding() {
		t.Skip("this platform does not offer forwarding")
	}
	line := bootstrap.MarshalClientLine(bootstrap.ClientLine{
		Attach: bootstrap.AttachJump, Cols: 80, Rows: 24, Public: jumpKey(t),
	})
	if err := checkClientLine(line); err != nil {
		t.Errorf("the spawner refused a jump line: %v", err)
	}
}

// jumpKey is a client's one-shot public key; attach_linux_test.go's
// oneShotKey is Linux-only, and these tests run on darwin too.
func jumpKey(t *testing.T) []byte {
	t.Helper()
	k, err := handshake.NewOneShotKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Wipe)
	return k.PublicKey()
}
