package render

import (
	"strconv"
	"strings"

	"github.com/danielbodart/mosey/internal/userenv"
)

// UTF8Locale says whether the locale's codeset is UTF-8, as a libc would
// read it: the first of LC_ALL, LC_CTYPE and LANG that is set and not
// empty, with a codeset (after the ".", before any "@") of UTF-8 or utf8
// in any case. An unset locale, C and POSIX are not UTF-8: the cautious
// reading (docs/spec/screen.md §8.3).
func UTF8Locale(e userenv.Environ) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		v := e.Get(name)
		if v == "" {
			continue
		}
		_, codeset, ok := strings.Cut(v, ".")
		if !ok {
			return false
		}
		codeset, _, _ = strings.Cut(codeset, "@")
		return strings.EqualFold(codeset, "UTF-8") || strings.EqualFold(codeset, "utf8")
	}
	return false
}

// ConsoleTERM is the TERM of a Windows console, which sets none. The
// console takes 256 and 24-bit colour in its virtual terminal mode
// [Microsoft: "Console Virtual Terminal Sequences", Extended Colors],
// and the client turns that mode on. app sends it on the line when TERM
// is not set, so that the server's shell draws in colour
// [D: Dan, 2026-12-24].
const ConsoleTERM = "xterm-256color"

// ParseCapabilities is a terminal's capabilities as far as its
// environment tells: TERM and COLORTERM for colours, the locale for UTF-8,
// and short lists of terminals known to take OSC 8 and styled underlines
// (styledUnderlines). Clipboard writes and
// synchronised updates are on: a terminal that lacks them ignores them, as
// it ignores any OSC or private mode it does not know. app parses them
// once, from the environment main read, and the client takes the result.
//
// A Windows console (e.OS()) sets no TERM, COLORTERM or locale, so its
// facts are here, not read: TERM is ConsoleTERM when not set, and it has
// 24-bit colour. UTF-8 is on, because the client sets the console's code
// page to 65001 (UTF-8) for the session. Windows Terminal sets
// WT_SESSION and draws OSC 8 hyperlinks [Microsoft: Windows Terminal
// 1.4 release notes]; the older console host does not, so it gets none
// [D: Dan, 2026-12-24]. No variable is added to e, so no COLORTERM
// goes on the line and no LANG goes to the server.
func ParseCapabilities(e userenv.Environ) Capabilities {
	console := e.OS() == "windows"
	term := e.Get("TERM")
	if console && term == "" {
		term = ConsoleTERM
	}
	colorterm := strings.ToLower(e.Get("COLORTERM"))
	truecolor := console || colorterm == "truecolor" || colorterm == "24bit"
	caps := Capabilities{
		TrueColor:   truecolor,
		Colors256:   truecolor || strings.Contains(term, "256color") || strings.Contains(term, "direct"),
		Clipboard:   true,
		SyncUpdates: true,
		UTF8:        console || UTF8Locale(e),
		Hyperlinks:  console && e.Get("WT_SESSION") != "",
	}
	for _, known := range []string{"kitty", "ghostty", "foot", "wezterm", "alacritty", "contour"} {
		if strings.Contains(term, known) {
			caps.Hyperlinks = true
		}
	}
	switch e.Get("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "vscode", "ghostty":
		caps.Hyperlinks = true
	}
	if e.Get("VTE_VERSION") != "" {
		caps.Hyperlinks = true
	}
	caps.StyledUnderlines = styledUnderlines(e, term)
	return caps
}

// styledUnderlines says whether the terminal is one whose own docs or
// source say it draws SGR 4:2, 4:3 and 58 [D: Dan, 2026-12-13]. Each is
// checked there; a terminal that is not sure stays out, and gets plain
// SGR 4:
//   - kitty: sw.kovidgoyal.net/kitty/underlines (it defined 4:n and 58).
//   - WezTerm: wezterm.org/escape-sequences (4:2, 4:3, 58:2::r:g:b).
//   - alacritty: CHANGELOG, 4:2 since 0.6.0, 4:3 and 58 since 0.11.0.
//   - foot: foot-ctlseqs(7), "styled underlines" and 58.
//   - Ghostty: src/terminal/sgr.zig parses 4:n and 58.
//   - VTE 0.52 and later (VTE_VERSION 5200): Neovim's tui.c turns
//     styled underlines and 58 on from 5102, and every VTE release from
//     0.52 is above that.
//
// iTerm2 stays out: its escape-code docs give 4:3 but not 4:2.
func styledUnderlines(e userenv.Environ, term string) bool {
	for _, known := range []string{"kitty", "ghostty", "foot", "wezterm", "alacritty"} {
		if strings.Contains(term, known) {
			return true
		}
	}
	// Inside tmux or screen, TERM_PROGRAM and VTE_VERSION still name the
	// outer terminal, but the multiplexer draws the cells.
	if strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux") {
		return false
	}
	switch e.Get("TERM_PROGRAM") {
	case "WezTerm", "ghostty":
		return true
	}
	v, err := strconv.Atoi(e.Get("VTE_VERSION"))
	return err == nil && v >= 5200
}
