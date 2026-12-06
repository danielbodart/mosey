package netsim

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/danielbodart/mosey/internal/userenv"
)

func noCacheDir() (string, error) { return "", errors.New("no cache directory") }

func TestTheMahimahiCacheIsTheDirectoryNamedElseTheUsersCache(t *testing.T) {
	c := parseMahimahiCache(userenv.New([]string{EnvMahimahiDir + "=/traces", EnvMahimahiFetch + "=0"}), noCacheDir)
	if c != (mahimahiCache{dir: "/traces"}) {
		t.Errorf("%+v", c)
	}
	c = parseMahimahiCache(userenv.Environ{}, func() (string, error) { return "/cache", nil })
	if want := filepath.Join("/cache", "mosey-netsim", "mahimahi-"+mahimahiCommit[:12]); c.dir != want || !c.fetch || c.noDir != nil {
		t.Errorf("%+v, want %s", c, want)
	}
	c = parseMahimahiCache(userenv.Environ{}, noCacheDir)
	if !errors.Is(c.noDir, ErrTraceUnavailable) {
		t.Errorf("no cache directory: %v", c.noDir)
	}
}

// FuzzParseMahimahiCache agrees with a reference reading of the two
// variables: the directory named, if any, else the user's cache; fetching
// unless the fetch variable is exactly "0".
func FuzzParseMahimahiCache(f *testing.F) {
	f.Add("/traces", "0", true)
	f.Add("", "1", false)
	f.Add("", "", true)
	f.Fuzz(func(t *testing.T, dir, fetch string, hasCache bool) {
		userCache := noCacheDir
		if hasCache {
			userCache = func() (string, error) { return "/cache", nil }
		}
		c := parseMahimahiCache(userenv.New([]string{EnvMahimahiDir + "=" + dir, EnvMahimahiFetch + "=" + fetch}), userCache)
		if c.fetch != (fetch != "0") {
			t.Fatalf("fetch %q: %v", fetch, c.fetch)
		}
		switch {
		case dir != "":
			if c.dir != dir || c.noDir != nil {
				t.Fatalf("dir %q: %+v", dir, c)
			}
		case hasCache:
			if c.dir == "" || c.noDir != nil {
				t.Fatalf("the user's cache: %+v", c)
			}
		default:
			if c.dir != "" || !errors.Is(c.noDir, ErrTraceUnavailable) {
				t.Fatalf("no directory: %+v", c)
			}
		}
	})
}
