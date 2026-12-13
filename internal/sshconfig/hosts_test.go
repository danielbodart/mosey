package sshconfig

import (
	"slices"
	"strings"
	"testing"
)

func TestHostNamesAreTheLiteralNamesOfHostLinesInOrderEachOnce(t *testing.T) {
	files := map[string]string{
		"/home/u/.ssh/config": "Host dan-mac box\n  HostName 10.0.0.1\nHost *\n  ServerAliveInterval 5\n" +
			"Host web-? *.lan !bad gate\nInclude conf.d/*\nMatch host matched\nHost box\n",
		"/home/u/.ssh/conf.d/a": "Host included\n",
		"/etc/ssh/ssh_config":   "Host sys\nHost dan-mac\n",
	}
	got, err := HostNames(memEnv(files))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"dan-mac", "box", "gate", "included", "sys"}
	if !slices.Equal(got, want) {
		t.Fatalf("HostNames = %q, want %q", got, want)
	}
}

func TestHostNamesIgnoresWhatOnlyResolveChecks(t *testing.T) {
	// A directive outside the subset stops Resolve for the hosts that it
	// applies to, never the list of hosts.
	files := map[string]string{"/home/u/.ssh/config": "KnownHostsCommand /bin/x\nHost a\n  Port abc\n"}
	got, err := HostNames(memEnv(files))
	if err != nil || !slices.Equal(got, []string{"a"}) {
		t.Fatalf("HostNames = %q, %v; want [a]", got, err)
	}
}

func TestHostNamesGivesNoNameThatIsNotADestination(t *testing.T) {
	files := map[string]string{"/home/u/.ssh/config": "Host -oProxyCommand=x u@h a;b " + strings.Repeat("x", MaxHost+1) + " ok\n"}
	got, err := HostNames(memEnv(files))
	if err != nil || !slices.Equal(got, []string{"ok"}) {
		t.Fatalf("HostNames = %q, %v; want [ok]", got, err)
	}
}

func TestHostNamesWithNoFilesIsEmpty(t *testing.T) {
	got, err := HostNames(memEnv(nil))
	if err != nil || len(got) != 0 {
		t.Fatalf("HostNames = %q, %v", got, err)
	}
}

func TestHostNamesSaysWhenAnIncludeLoops(t *testing.T) {
	files := map[string]string{"/home/u/.ssh/config": "Include config\n"}
	if _, err := HostNames(memEnv(files)); err == nil {
		t.Fatal("a config that includes itself gave no error")
	}
}

func TestValidHostTakesOnlyAWholeDestinationHost(t *testing.T) {
	for _, s := range []string{"a", "dan-mac", "10.0.0.1", "fe80::1", "a.b.c", strings.Repeat("x", MaxHost)} {
		if !ValidHost(s) {
			t.Errorf("ValidHost(%q) = false", s)
		}
	}
	for _, s := range []string{"", "-a", "u@h", "ssh://h", "a b", "a\tb", "a;b", "a,b", "a$b", "a\x7fb", "\xff\xfe", "a\xc3", strings.Repeat("x", MaxHost+1)} {
		if ValidHost(s) {
			t.Errorf("ValidHost(%q) = true", s)
		}
	}
}

func TestDestinationHostIsTheHostOfEachForm(t *testing.T) {
	for d, want := range map[string]string{"h": "h", "u@h": "h", "ssh://u@h:22": "h", "ssh://[fe80::1]:22": "fe80::1"} {
		if got, err := DestinationHost(d); err != nil || got != want {
			t.Errorf("DestinationHost(%q) = %q, %v; want %q", d, got, err, want)
		}
	}
	if _, err := DestinationHost("-x"); err == nil {
		t.Error(`DestinationHost("-x") gave no error`)
	}
}
