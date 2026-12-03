package sshclient

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/userenv"
)

// testEnv is an sshconfig.Env with home in a temp directory and no
// system file, so no test reads ~/.ssh or /etc/ssh (ssh.md §9).
func testEnv(t *testing.T) (sshconfig.Env, string) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	return sshconfig.Env{Home: home, LocalUser: "me", ReadFile: os.ReadFile, Glob: filepath.Glob}, home
}

// Resolve writes the keywords ssh -G prints, so the client's ChooseAddr,
// AgentSocket and Pin read them with no change (ssh.md §2.4).
func TestResolveWritesTheKeywordsThatSSHGPrints(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", `Host dan-desktop
  HostName %h.LAN
  User dan
  IdentityFile ~/.ssh/a.pub
  IdentityFile ~/.ssh/b
  IdentitiesOnly yes
  ConnectTimeout 3
  StrictHostKeyChecking yes
  UserKnownHostsFile ~/.ssh/k1 ~/.ssh/k2
  GlobalKnownHostsFile none
  ProxyCommand wake %h %p
`)
	c, err := Transport{Env: env}.Resolve(context.Background(), "dan-desktop", bootstrap.SSHOptions{Agent: 'A'})
	if err != nil {
		t.Fatal(err)
	}
	s := home + "/.ssh/"
	want := bootstrap.Config{
		"host":                  {"dan-desktop"},
		"hostname":              {"dan-desktop.lan"},
		"port":                  {"22"},
		"user":                  {"dan"},
		"forwardagent":          {"yes"},
		"identityfile":          {s + "a.pub", s + "b"},
		"identitiesonly":        {"yes"},
		"connecttimeout":        {"3"},
		"stricthostkeychecking": {"true"},
		"userknownhostsfile":    {s + "k1 " + s + "k2"},
		"globalknownhostsfile":  {"none"},
		"proxycommand":          {"wake dan-desktop.lan 22"},
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got  %v\nwant %v", c, want)
	}
	// AgentSocket reads it as it reads ssh -G's output: SSH_AUTH_SOCK.
	if p, ok := bootstrap.AgentSocket(c, userenv.Agent{Socket: "/agent"}, userenv.Environ{}); !ok || p != "/agent" {
		t.Fatalf("AgentSocket = %q %v", p, ok)
	}
	got, err := fromConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	wantS := settings{
		host: "dan-desktop", hostName: "dan-desktop.lan", port: 22, user: "dan",
		identityFiles: []string{s + "a.pub", s + "b"}, identitiesOnly: true,
		connectTimeout: 3 * time.Second, knownHosts: []string{s + "k1", s + "k2"},
		proxyCommand: "wake dan-desktop.lan 22",
	}
	if !reflect.DeepEqual(got, wantS) {
		t.Fatalf("settings %+v\nwant     %+v", got, wantS)
	}
}

// A directive outside the subset is a ResolveError that names it, as a
// typo in ~/.ssh/config is with ssh -G (ssh.md §3.5).
func TestResolveRefusesADirectiveOutsideTheSubset(t *testing.T) {
	env, home := testEnv(t)
	writeFile(t, filepath.Join(home, ".ssh"), "config", "Host h\n  ProxyJump j\n")
	_, err := Transport{Env: env}.Resolve(context.Background(), "h", bootstrap.SSHOptions{})
	var re *bootstrap.ResolveError
	if !errors.As(err, &re) || !strings.Contains(string(re.Stderr), "ProxyJump") {
		t.Fatalf("Resolve = %v", err)
	}
}

func TestFromConfigRefusesAConfigItCannotUse(t *testing.T) {
	for _, c := range []bootstrap.Config{
		{},
		{"hostname": {"h"}, "user": {"u"}, "port": {"0"}},
		{"hostname": {"h"}, "user": {"u"}, "port": {"22"}, "connecttimeout": {"-1"}},
		{"hostname": {"h"}, "port": {"22"}},
	} {
		if _, err := fromConfig(c); err == nil {
			t.Errorf("%v was taken", c)
		}
	}
}
