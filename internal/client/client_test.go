package client

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/danielbodart/mosey/internal/bootstrap"
	"github.com/danielbodart/mosey/internal/userenv"
)

// testEnviron is the environment of a child a test starts: the test's own
// PATH, so a stand-in script finds its tools, and extra.
func testEnviron(extra ...string) userenv.Environ {
	return userenv.New(append([]string{"PATH=" + os.Getenv("PATH")}, extra...))
}

// unixModes says whether this OS keeps Unix modes. Windows does not: Go
// reports 0666 for a file and 0777 for a directory that is not
// read-only, whatever mode made it.
const unixModes = runtime.GOOS != "windows"

// The state directory's fallbacks are userenv.ParseDirs's.
func TestTheLogLivesInTheStateDirectory(t *testing.T) {
	// The Dirs are this machine's paths, so the path is joined as this
	// OS joins one.
	got, err := LogPath(userenv.Dirs{State: "/s", Home: "/h"})
	if err != nil || got != filepath.Join("/s", "mosey", "client.log") {
		t.Errorf("%q %v", got, err)
	}
	if _, err := LogPath(userenv.Dirs{}); err == nil {
		t.Error("a path with no state directory")
	}
	if got, err := HostsPath(userenv.Dirs{State: "/s"}); err != nil || got != filepath.Join("/s", "mosey", "upload-hosts") {
		t.Errorf("%q %v", got, err)
	}
}

func TestTheLogIsPrivateAndRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "mosey", "client.log")
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dir, _ := os.Stat(filepath.Dir(path))
	file, _ := os.Stat(path)
	if unixModes && (dir.Mode().Perm() != 0o700 || file.Mode().Perm() != 0o600) {
		t.Errorf("modes %v %v", dir.Mode(), file.Mode())
	}
	record := bytes.Repeat([]byte("x"), 1000)
	record[len(record)-1] = '\n'
	for range MaxLogFile/len(record) + 10 {
		if _, err := l.Write(record); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.Stat(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := os.Stat(path)
	if old.Size() > MaxLogFile || old.Size()%int64(len(record)) != 0 || cur.Size() == 0 || cur.Size() > MaxLogFile {
		t.Errorf("sizes %d and %d", old.Size(), cur.Size())
	}
}

// Two moseys append to one client.log. Each rotates it while the other
// holds it open, so neither file grows past MaxLogFile. On Windows that
// needs the share-delete open (logfile_windows.go).
func TestTheLogRotatesWhileAnotherMoseyHoldsItOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.log")
	a, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	record := bytes.Repeat([]byte("z"), 1000)
	for range 3 * (MaxLogFile/len(record) + 10) {
		for _, l := range []*LogFile{a, b} {
			if _, err := l.Write(record); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, p := range []string{path, path + ".1"} {
		if st, err := os.Stat(p); err != nil || st.Size() > 2*MaxLogFile {
			t.Errorf("%s: %v %v", p, st, err)
		}
	}
}

func TestALogThatCannotRotateKeepsLogging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.log")
	// A non-empty directory where the old log goes: the rename fails.
	if err := os.MkdirAll(filepath.Join(path+".1", "in-the-way"), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	record := bytes.Repeat([]byte("y"), 1000)
	for range MaxLogFile/len(record) + 10 {
		if n, _ := l.Write(record); n != len(record) {
			t.Fatalf("wrote %d of %d", n, len(record))
		}
	}
	if st, err := os.Stat(path); err != nil || st.Size() <= MaxLogFile {
		t.Errorf("the records were lost: %v %v", st, err)
	}
}

func TestExitStatusesFollowTheSpec(t *testing.T) {
	for err, want := range map[error]int{
		nil:                                 StatusOK,
		&bootstrap.UsageError{Msg: "x"}:     StatusUsage,
		&TakenOverError{}:                   StatusTakenOver,
		&Failure{Msg: "x"}:                  StatusFailed,
		errors.New("anything else"):         StatusFailed,
		fail(bootstrap.ErrNoServer, "none"): StatusFailed,
		errors.Join(&TakenOverError{}, nil): StatusTakenOver,
	} {
		if got := ExitStatus(err); got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
}

// A CredentialLine round-tripped through Marshal and Parse gives the
// handshake the credential the server minted (bootstrap.md §12).
func TestTheLineCarriesTheCredentialExactly(t *testing.T) {
	line := bootstrap.CredentialLine{
		Addr:         netip.MustParseAddr("192.0.2.1"),
		Port:         60123,
		CredentialID: [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		SessionID:    [16]byte{0: 0xaa, 15: 0xbb},
		Name:         "work",
		PSK:          [32]byte{0: 1, 31: 2},
		Public:       bytes.Repeat([]byte{0x5a}, bootstrap.PublicKeySize),
	}
	parsed, err := bootstrap.ParseCredentialLine(bootstrap.MarshalCredentialLine(line))
	if err != nil {
		t.Fatal(err)
	}
	c := credentialFrom(parsed)
	if c.ID != line.CredentialID || c.SessionID != line.SessionID || c.PSK != line.PSK || !bytes.Equal(c.ServerPublic, line.Public) {
		t.Errorf("%+v", c)
	}
	parsed.Public[0] ^= 1
	if c.ServerPublic[0] != 0x5a {
		t.Error("the credential shares the line's key bytes")
	}
}
