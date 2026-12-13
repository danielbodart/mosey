package userenv

import "testing"

func TestUTF8CodesetIsTheCodesetPartInAnySpelling(t *testing.T) {
	for name, want := range map[string]bool{
		"en_US.UTF-8": true, "C.utf8": true, "de_DE.UTF-8@euro": true, "UTF-8": true, "utf8": true,
		"": false, "C": false, "POSIX": false, "en_US": false, "de_DE.ISO-8859-1": false,
		"de_DE@euro": false, "en_US.UTF-16": false,
	} {
		if got := UTF8Codeset(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}

func TestPickUTF8LocalePrefersCThenBareThenEnUS(t *testing.T) {
	for list, want := range map[string]string{
		// Debian, Fedora and NixOS: glibc lists C.utf8.
		"C\nC.utf8\nen_GB.utf8\nen_US.utf8\nPOSIX\n": "C.utf8",
		// A glibc host without C.UTF-8 installed.
		"C\nde_DE.utf8\nen_US.utf8\nPOSIX\n": "en_US.utf8",
		"C\nde_DE.utf8\nPOSIX\n":             "de_DE.utf8",
		// A list with the bare codeset, as macOS names LC_CTYPE=UTF-8.
		"C\nPOSIX\nUTF-8\nen_US.UTF-8\nde_DE.ISO8859-1\n": "UTF-8",
		"C\nPOSIX\n": "",
		"":           "",
	} {
		if got := PickUTF8Locale(list); got != want {
			t.Errorf("%q: %q, want %q", list, got, want)
		}
	}
}
