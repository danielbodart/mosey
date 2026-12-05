package terminal

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/danielbodart/mosey/internal/screen"
)

// openPTY is a pty pair for the test, from /dev/ptmx, so the real TTY is
// tested on a real terminal that is not the one running the tests.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	s, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); m.Close() })
	return m, s
}

func TestOpenRefusesWhatIsNotATerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f, f); !errors.Is(err, ErrNotATerminal) {
		t.Errorf("%v", err)
	}
}

func TestRawModeIsEnteredOnlyWhenAskedAndRestored(t *testing.T) {
	master, slave := openPTY(t)
	_ = master
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	lflag := func() uint32 {
		tio, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		return tio.Lflag
	}
	if lflag()&unix.ECHO == 0 {
		t.Fatal("Open changed the mode: the terminal must stay cooked until the handshake is done")
	}
	if err := tty.Raw(); err != nil {
		t.Fatal(err)
	}
	if lflag()&(unix.ECHO|unix.ICANON|unix.ISIG) != 0 {
		t.Error("raw mode still echoes, edits lines or makes signals")
	}
	if err := tty.Raw(); err != nil { // twice is harmless
		t.Fatal(err)
	}
	if err := tty.Restore(); err != nil {
		t.Fatal(err)
	}
	if lflag()&(unix.ECHO|unix.ICANON) != unix.ECHO|unix.ICANON {
		t.Error("Restore did not bring the cooked mode back")
	}
	if err := tty.Restore(); err != nil {
		t.Error(err)
	}
}

func TestSizeAndResizeComeFromTheTerminal(t *testing.T) {
	master, slave := openPTY(t)
	if err := unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 132, Row: 43}); err != nil {
		t.Fatal(err)
	}
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	if c, r, err := tty.Size(); err != nil || c != 132 || r != 43 {
		t.Errorf("size %dx%d %v", c, r, err)
	}
	// SIGWINCH goes to the terminal's foreground process group, which the
	// test is not; send it to the process, as the kernel would.
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatal(err)
	}
	select {
	case <-tty.Resized():
	case <-time.After(10 * time.Second):
		t.Error("no Resized after SIGWINCH")
	}
}

// answerAsATerminal reads the query from master and answers it: with
// reply, after the user typed before on the keyboard.
func answerAsATerminal(t *testing.T, master *os.File, before, reply string) {
	t.Helper()
	go func() {
		got := make([]byte, 0, 1024)
		buf := make([]byte, 1024)
		for !bytes.HasSuffix(got, []byte("\x1b[c")) {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			got = append(got, buf[:n]...)
		}
		master.Write([]byte(before + reply))
	}()
}

// The real TTY asks its terminal, takes the answers in raw mode, puts the
// mode back, and gives the keys typed meanwhile to the first Read
// (bootstrap.md §6.2.1).
func TestColorsAsksTheTerminalAndKeepsTheKeysTypedMeanwhile(t *testing.T) {
	master, slave := openPTY(t)
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	before, _ := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	answerAsATerminal(t, master, "ab", "\x1b]11;rgb:fafa/fafa/fafa\x1b\\\x1b]4;1;rgb:cdcd/0000/0000\x07\x1b[?62;22c")
	c := tty.Colors()
	want := screen.Colors{Background: screen.RGB(0xfa, 0xfa, 0xfa)}
	want.Palette[1] = screen.RGB(0xcd, 0, 0)
	if c != want {
		t.Errorf("colours %+v, want %+v", c, want)
	}
	after, _ := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag {
		t.Error("the mode was not put back")
	}
	buf := make([]byte, 16)
	if n, err := tty.Read(buf); err != nil || string(buf[:n]) != "ab" {
		t.Errorf("first read %q, %v", buf[:n], err)
	}
	if tty.KittyKeys() {
		t.Error("a terminal that answered only DA1 has kitty keys")
	}
}

// A terminal that answers the kitty query has kitty keys, and the one
// query gives both answers: KittyKeys does not ask again (G17).
func TestKittyKeysComesFromTheSameQueryAsTheColours(t *testing.T) {
	master, slave := openPTY(t)
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	answerAsATerminal(t, master, "", "\x1b]10;rgb:0/0/0\x1b\\\x1b[?0u\x1b[?62;22c")
	if c := tty.Colors(); c.Foreground != screen.RGB(0, 0, 0) {
		t.Errorf("colours %+v", c)
	}
	if !tty.KittyKeys() {
		t.Error("a terminal that answered CSI ? 0 u has no kitty keys")
	}
	if tty.ProgramStatus() {
		t.Error("a terminal that did not answer the probe takes program status")
	}
}

// A terminal that answers the program-status probe takes program status,
// from the same query as the colours (bootstrap.md §6.2.1).
func TestProgramStatusComesFromTheSameQueryAsTheColours(t *testing.T) {
	master, slave := openPTY(t)
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	answerAsATerminal(t, master, "", "\x1b]7501;?\x1b\\\x1b[?62;22c")
	if !tty.ProgramStatus() {
		t.Error("a terminal that answered OSC 7501 ; ? does not take program status")
	}
	if tty.KittyKeys() || tty.Colors().Known() {
		t.Error("the probe's answer was read as another")
	}
}

// A terminal that answers nothing at all costs ColorWait, no more, and
// gives no colour.
func TestColorsGivesUpOnASilentTerminal(t *testing.T) {
	_, slave := openPTY(t)
	tty, err := Open(slave, slave)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	if c := tty.Colors(); c.Known() {
		t.Errorf("colours %+v from a silent terminal", c)
	}
}
