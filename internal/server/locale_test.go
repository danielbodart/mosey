package server

import (
	"maps"
	"strings"
	"testing"
)

// The emulator is always UTF-8, so the shell's character set is too,
// whatever locale the first client had (server.md §2.5)
// [D: Dan, 2026-12-13]. The language and formats stay the client's.
func TestTheShellsCharacterSetIsUTF8WhateverTheClientsLocale(t *testing.T) {
	for _, c := range []struct {
		name       string
		from, want map[string]string
	}{
		{"no locale", nil, map[string]string{"LC_CTYPE": "C.utf8"}},
		{"LANG=C", map[string]string{"LANG": "C", "LC_TIME": "en_GB"},
			map[string]string{"LANG": "C", "LC_TIME": "en_GB", "LC_CTYPE": "C.utf8"}},
		{"Latin-1 LANG", map[string]string{"LANG": "de_DE.ISO-8859-1", "LANGUAGE": "de"},
			map[string]string{"LANG": "de_DE.ISO-8859-1", "LANGUAGE": "de", "LC_CTYPE": "C.utf8"}},
		{"UTF-8 LANG", map[string]string{"LANG": "en_GB.UTF-8", "LC_MESSAGES": "C"},
			map[string]string{"LANG": "en_GB.UTF-8", "LC_MESSAGES": "C"}},
		{"LC_CTYPE=C under a UTF-8 LANG", map[string]string{"LANG": "en_GB.UTF-8", "LC_CTYPE": "C"},
			map[string]string{"LANG": "en_GB.UTF-8", "LC_CTYPE": "C.utf8"}},
		{"UTF-8 LC_CTYPE under LANG=C", map[string]string{"LANG": "C", "LC_CTYPE": "en_US.utf8"},
			map[string]string{"LANG": "C", "LC_CTYPE": "en_US.utf8"}},
		{"macOS's bare UTF-8", map[string]string{"LC_CTYPE": "UTF-8"}, map[string]string{"LC_CTYPE": "UTF-8"}},
		{"UTF-8 LC_ALL", map[string]string{"LC_ALL": "en_GB.UTF-8", "LC_CTYPE": "C"},
			map[string]string{"LC_ALL": "en_GB.UTF-8", "LC_CTYPE": "C"}},
		{"LC_ALL=C is spread out", map[string]string{"LC_ALL": "C", "LANG": "en_GB.UTF-8", "LC_TIME": "de_DE.UTF-8", "LANGUAGE": "en"},
			map[string]string{"LANG": "C", "LANGUAGE": "en", "LC_CTYPE": "C.utf8"}},
	} {
		if got := shellLocale(c.from, "C.utf8"); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// With no UTF-8 locale on the host, no name is safe to guess (glibc 2.35
// NEWS: C.UTF-8 must be installed), so the client's locale stays.
func TestWithNoUTF8LocaleOnTheHostTheClientsLocaleStays(t *testing.T) {
	if got, want := shellLocale(map[string]string{"LANG": "C"}, ""), map[string]string{"LANG": "C"}; !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// shellLocale is the locale variables of the shell's environment, from
// sshd's (which has its own, dropped) and the client's from.
func shellLocale(from map[string]string, utf8 string) map[string]string {
	got := map[string]string{}
	for _, kv := range shellEnv([]string{"HOME=/home/u", "LC_ALL=de_DE"}, from, utf8, "", "", "", discardLog()) {
		k, v, _ := strings.Cut(kv, "=")
		if k == "LANG" || k == "LANGUAGE" || strings.HasPrefix(k, "LC_") {
			got[k] = v
		}
	}
	return got
}
