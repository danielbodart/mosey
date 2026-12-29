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

// Locale is the user's locale for the formats of A2UI's functions, from
// the POSIX environment (stage 3 step 16 of
// docs/plans/base-catalog-and-themes.md). Each member is a BCP 47 tag
// (RFC 5646) of a language and an optional region, such as "en-GB", or
// "" when the environment names none, or names "C" or "POSIX". Each
// category is read as POSIX reads it: LC_ALL, then the category's own
// variable, then LANG, the first that is set and not empty [POSIX.1-2017
// §8.2, "Internationalization Variables"].
type Locale struct {
	// Numeric is LC_NUMERIC's: formatNumber's decimal and group marks.
	Numeric string
	// Monetary is LC_MONETARY's: formatCurrency's.
	Monetary string
	// Time is LC_TIME's: formatDate's names and order.
	Time string
	// Messages is LC_MESSAGES's: pluralize's plural rules, which follow
	// the language of the text.
	Messages string
}

// ParseLocale is the Locale that e gives.
func ParseLocale(e Environ) Locale {
	category := func(name string) string {
		for _, v := range []string{"LC_ALL", name, "LANG"} {
			if s := e.Get(v); s != "" {
				return LocaleTag(s)
			}
		}
		return ""
	}
	return Locale{
		Numeric:  category("LC_NUMERIC"),
		Monetary: category("LC_MONETARY"),
		Time:     category("LC_TIME"),
		Messages: category("LC_MESSAGES"),
	}
}

// LocaleTag is the BCP 47 tag of the POSIX locale name posix, of the
// form language[_territory][.codeset][@modifier]: "en_GB.UTF-8" gives
// "en-GB", and "de" gives "de". The codeset and the modifier do not
// change a tag. A name that is not of that form, "C" and "POSIX" give
// "": a language is two or three ASCII letters and a territory two
// letters or three digits [RFC 5646 §2.1; ISO 639, ISO 3166-1, UN M.49].
func LocaleTag(posix string) string {
	name, _, _ := strings.Cut(posix, "@")
	name, _, _ = strings.Cut(name, ".")
	lang, region, hasRegion := strings.Cut(name, "_")
	if !asciiRun(lang, 2, 3, isLetter) {
		return ""
	}
	tag := strings.ToLower(lang)
	if !hasRegion {
		return tag
	}
	if !asciiRun(region, 2, 2, isLetter) && !asciiRun(region, 3, 3, isDigit) {
		return ""
	}
	return tag + "-" + strings.ToUpper(region)
}

func asciiRun(s string, least, most int, ok func(byte) bool) bool {
	if len(s) < least || len(s) > most {
		return false
	}
	for i := range len(s) {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
func isDigit(c byte) bool  { return '0' <= c && c <= '9' }
