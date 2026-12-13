package userenv

import "strings"

// UTF8Codeset says whether the locale name names the UTF-8 character
// set: its codeset, after the first "." and before any "@", is "UTF-8"
// in any case, with or without the "-" ("en_US.UTF-8", "C.utf8"). A
// name with no "." counts if it is the codeset alone, as macOS's
// LC_CTYPE=UTF-8 is. "", "C" and "POSIX" do not count.
func UTF8Codeset(name string) bool {
	if _, codeset, ok := strings.Cut(name, "."); ok {
		name = codeset
	}
	name, _, _ = strings.Cut(name, "@")
	return strings.EqualFold(strings.ReplaceAll(name, "-", ""), "utf8")
}

// PickUTF8Locale chooses a UTF-8 locale from list, the output of
// `locale -a` (one name a line), or "" if none is listed. It prefers a
// UTF-8 C locale, which changes only the character set and leaves the
// other categories neutral, then macOS's bare "UTF-8", then en_US, then
// the first UTF-8 locale listed. The name is returned as listed, so it
// is one the host's C library accepts.
func PickUTF8Locale(list string) string {
	var bare, enUS, first string
	for _, name := range strings.Fields(list) {
		if !UTF8Codeset(name) {
			continue
		}
		lang, _, _ := strings.Cut(name, ".")
		switch {
		case lang == "C" && strings.Contains(name, "."):
			return name
		case !strings.Contains(name, ".") && bare == "":
			bare = name
		case lang == "en_US" && enUS == "":
			enUS = name
		case first == "":
			first = name
		}
	}
	for _, name := range []string{bare, enUS, first} {
		if name != "" {
			return name
		}
	}
	return ""
}
