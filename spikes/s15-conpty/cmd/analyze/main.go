// Command analyze is S15's Linux side. It replays a capture of probe run
// (<prefix>.bin, the bytes ConPTY wrote, and <prefix>.log, the events with
// their output offsets) into tuios.dev/vt, the emulator mosey pins (D23),
// and prints the screen at each MARK, at each resize and at the end. With
// -cells it prints the style and link of the first cell of each token, so
// a test can check that colours and attributes survive ConPTY.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"tuios.dev/vt"
)

var evRE = regexp.MustCompile(`off=(\d+) (.*)$`)
var resizeRE = regexp.MustCompile(`^resize (\d+)x(\d+)`)

type event struct {
	off  int
	text string
}

func main() {
	cols := flag.Int("cols", 80, "")
	rows := flag.Int("rows", 25, "")
	cells := flag.String("cells", "", "comma-separated tokens whose first cell's style to print")
	all := flag.Bool("all", false, "print the screen at every MARK and resize, not only the end")
	flag.Parse()
	prefix := flag.Arg(0)
	data, err := os.ReadFile(prefix + ".bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var evs []event
	if f, err := os.Open(prefix + ".log"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			m := evRE.FindStringSubmatch(sc.Text())
			if m == nil {
				continue
			}
			off, _ := strconv.Atoi(m[1])
			if strings.HasPrefix(m[2], "MARK") || resizeRE.MatchString(m[2]) {
				evs = append(evs, event{off, m[2]})
			}
		}
		f.Close()
	}

	e := vt.NewEmulator(*cols, *rows)
	var titles []string
	alt := []bool{}
	e.SetCallbacks(vt.Callbacks{
		Title:     func(s string) { titles = append(titles, s) },
		AltScreen: func(on bool) { alt = append(alt, on) },
	})
	pos := 0
	feed := func(to int) {
		if to > len(data) {
			to = len(data)
		}
		if to > pos {
			e.Write(data[pos:to])
			e.TakeResponses()
			pos = to
		}
	}
	for _, ev := range evs {
		feed(ev.off)
		if m := resizeRE.FindStringSubmatch(ev.text); m != nil {
			c, _ := strconv.Atoi(m[1])
			r, _ := strconv.Atoi(m[2])
			e.Resize(c, r)
		}
		if *all {
			dump(e, "at "+ev.text+" (offset "+strconv.Itoa(ev.off)+")")
		}
	}
	feed(len(data))
	dump(e, "end")
	fmt.Printf("titles set: %q\nalt-screen changes: %v\n", titles, alt)
	if *cells != "" {
		for _, tok := range strings.Split(*cells, ",") {
			cellReport(e, tok)
		}
	}
}

func dump(e *vt.Emulator, what string) {
	fmt.Printf("=== screen %s: %dx%d cursor %v alt=%v\n", what, e.Width(), e.Height(), e.CursorPosition(), e.IsAltScreen())
	lines := strings.Split(e.String(), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		fmt.Printf("%2d|%s\n", i, strings.TrimRight(l, " "))
	}
}

// cellReport finds tok on the screen and prints its first cell.
func cellReport(e *vt.Emulator, tok string) {
	for y := 0; y < e.Height(); y++ {
		var row strings.Builder
		var xs []int
		for x := 0; x < e.Width(); x++ {
			c := e.CellAt(x, y)
			if c == nil || c.Content == "" {
				continue
			}
			xs = append(xs, x)
			row.WriteString(c.Content)
		}
		s := row.String()
		if i := strings.Index(s, tok); i >= 0 {
			// The index is in bytes; count the cells before it.
			n := len([]rune(s[:i]))
			if n < len(xs) {
				c := e.CellAt(xs[n], y)
				fmt.Printf("cell %-14q at %d,%d width=%d style=%+v link=%+v\n", tok, xs[n], y, c.Width, c.Style, c.Link)
				return
			}
		}
	}
	fmt.Printf("cell %-14q not found\n", tok)
}
