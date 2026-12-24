package agent

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOnlyAWindowsPipePrefixIsAPipe(t *testing.T) {
	for _, c := range []struct {
		path string
		want bool
	}{
		{`\\.\pipe\openssh-ssh-agent`, true},
		{`//./pipe/openssh-ssh-agent`, true},
		{`\\.\PIPE\a`, true},
		{`\\.\pipe\`, false},
		{`/run/user/1000/ssh-agent.sock`, false},
		{`//run/agent`, false},
		{`\\server\pipe\a`, false},
		{`C:\agent`, false},
		{``, false},
	} {
		if got := isPipePath(c.path); got != c.want {
			t.Errorf("isPipePath(%q) = %v", c.path, got)
		}
	}
}

func TestDialPathConnectsToAUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows agent is a pipe (pipe_windows_test.go)")
	}
	path := filepath.Join(t.TempDir(), "a.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Write([]byte("hi"))
			c.Close()
		}
	}()
	c, err := DialPath(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	buf := make([]byte, 2)
	if _, err := c.Read(buf); err != nil || string(buf) != "hi" {
		t.Fatalf("read %q, %v", buf, err)
	}
}

func TestOffWindowsAPipePathIsUnsupported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has pipes")
	}
	if _, err := DialPath(context.Background(), `\\.\pipe\openssh-ssh-agent`); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}
