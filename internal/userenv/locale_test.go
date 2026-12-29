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

// A POSIX locale name gives its language and territory as a BCP 47 tag;
// the codeset and the modifier do not change it, and C, POSIX and a
// name of another form give none.
func TestLocaleTagIsTheLanguageAndTheTerritory(t *testing.T) {
	for name, want := range map[string]string{
		"en_GB.UTF-8": "en-GB", "de_DE@euro": "de-DE", "fr": "fr", "ast_ES.utf8": "ast-ES",
		"es_419.UTF-8": "es-419", "EN_gb": "en-GB", "C": "", "POSIX": "", "C.UTF-8": "",
		"": "", "UTF-8": "", "english": "", "en_G": "", "en_GBR": "", "e1_GB": "", "en-GB": "",
	} {
		if got := LocaleTag(name); got != want {
			t.Errorf("LocaleTag(%q) = %q, want %q", name, got, want)
		}
	}
}

// Each category comes from LC_ALL, then its own variable, then LANG, the
// first that is set and not empty, as POSIX reads them.
func TestParseLocaleReadsEachCategoryAsPOSIXDoes(t *testing.T) {
	got := ParseLocale(New([]string{"LANG=en_GB.UTF-8", "LC_TIME=de_DE.UTF-8", "LC_NUMERIC="}))
	want := Locale{Numeric: "en-GB", Monetary: "en-GB", Time: "de-DE", Messages: "en-GB"}
	if got != want {
		t.Errorf("without LC_ALL: %+v, want %+v", got, want)
	}
	got = ParseLocale(New([]string{"LANG=en_GB.UTF-8", "LC_TIME=de_DE.UTF-8", "LC_ALL=fr_FR.UTF-8"}))
	if want := (Locale{"fr-FR", "fr-FR", "fr-FR", "fr-FR"}); got != want {
		t.Errorf("with LC_ALL: %+v, want %+v", got, want)
	}
	if got := ParseLocale(New(nil)); got != (Locale{}) {
		t.Errorf("an empty environment: %+v", got)
	}
}
