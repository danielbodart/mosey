package keys

// Focus is what the window sends to the program when it gains (in) or
// loses the keyboard focus: CSI I or CSI O while the program has set
// mode 1004, and nothing otherwise (xterm ctlseqs, "FocusIn/FocusOut").
//
// Under a terminal, the mosey client mirrors mode 1004 to the terminal,
// which sends these bytes itself (internal/render). In moseygui the
// window is the terminal, so it sends them: the emulator advertises the
// mode, and a full client handles what is advertised [D: Dan,
// 2026-12-13]. Only a change of focus sends a report; setting the mode
// sends none [D].
func Focus(in, mode bool) []byte {
	switch {
	case !mode:
		return nil
	case in:
		return []byte("\x1b[I")
	}
	return []byte("\x1b[O")
}
