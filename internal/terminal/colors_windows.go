package terminal

import "time"

// readSome reads the stage, which the pump fills while the terminal is
// raw.
func (t *TTY) readSome(p []byte) (int, error) { return t.stage.read(p) }

// readable waits up to d for the stage to have bytes. The terminal's
// answers to the colour probe come as key records under VT input, in
// order, with DA1 last [M: Windows Terminal 1.25.3521 on Windows 11
// build 26300, 2026-12-24]. A bare ConPTY answers only DA1, so the probe
// ends at once with no colours [M: same day, ConPTY under an SSH
// server].
func (t *TTY) readable(d time.Duration) bool { return t.stage.readable(d) }
