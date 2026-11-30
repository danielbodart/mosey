// Command moseygui is S8's GUI build of mosey: internal/app, the very code
// of the mosey command, with a Gio window as its frontend. The command
// line, the bootstrap and the session are mosey's own; this file only
// opens the window, draws the screen.Grid the session gives it, and turns
// keys into the bytes a terminal would send.
//
// It is the shape Dan chose on 2026-11-30: on Linux, moseygui is a
// separate binary from the static mosey, with everything in it.
//
// S8_STATS=1 logs, to stderr, the time from each key to the first screen
// after it, and from that screen to the end of its frame.
package main

import (
	"image"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strings"
	"io"
	"log"
	"os"
	"sync"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/image/math/fixed"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/terminal"
)

const fontSize = unit.Sp(14)

// keylog, with S8_KEYLOG=1, logs every focus change and every key and text
// event the window gets, to find where keys stop when they do.
var keylog = os.Getenv("S8_KEYLOG") == "1"

func main() {
	w := &window{
		keys:    make(chan []byte, 64),
		resized: make(chan struct{}, 1),
		sized:   make(chan struct{}),
		stats:   os.Getenv("S8_STATS") == "1",
	}
	go func() {
		os.Exit(app.Main(os.Args, app.Options{Version: "s8", Frontend: w}))
	}()
	if w.stats {
		go memStats()
	}
	// Gio's loop must own the main goroutine. A server role never opens
	// the window, and exits by itself.
	gioapp.Main()
}

// window is the frontend: the session's terminal (keys and size) and its
// painter (screens), both backed by one Gio window.
type window struct {
	w *gioapp.Window

	mu   sync.Mutex
	grid *screen.Grid
	// cols and rows are the window's size in cells, from the font.
	cols, rows int
	// cellW is one cell's width, the font's advance, which is a fraction
	// of a pixel: a run of text is drawn at that advance, so every cell
	// must be placed at it too, or runs drift apart. cellH is whole
	// pixels.
	cellW float32
	cellH int
	title        string

	keys    chan []byte
	pending []byte
	resized chan struct{}
	// sized is closed once the first frame has measured the window, so
	// that the session starts at the window's real size.
	sized     chan struct{}
	sizedOnce sync.Once

	shaper *text.Shaper
	mono   font.Font

	stats    bool
	keyAt    time.Time
	screenAt time.Time
}

var (
	_ app.Frontend      = (*window)(nil)
	_ terminal.Terminal = (*window)(nil)
	_ client.Painter    = (*window)(nil)
)

// Open opens the window and waits for its first frame.
func (w *window) Open() (terminal.Terminal, client.Painter, error) {
	faces, err := fonts()
	if err != nil {
		return nil, nil, err
	}
	w.shaper = text.NewShaper(text.WithCollection(faces))
	w.mono = font.Font{Typeface: typeface}
	w.w = new(gioapp.Window)
	w.w.Option(gioapp.Title("moseygui"), gioapp.Size(unit.Dp(800), unit.Dp(480)))
	go w.loop()
	<-w.sized
	return w, w, nil
}

// The terminal half: what the session reads the keys and the size from.

func (w *window) Read(p []byte) (int, error) {
	if len(w.pending) == 0 {
		b, ok := <-w.keys
		if !ok {
			// The window closed: a terminal's EOF, so the client detaches
			// and the session waits for a resume (D8).
			return 0, io.EOF
		}
		w.pending = b
	}
	n := copy(p, w.pending)
	w.pending = w.pending[n:]
	return n, nil
}

// Write gets nothing while the session has a painter (client.Painter).
func (w *window) Write(p []byte) (int, error) { return len(p), nil }

func (w *window) Size() (int, int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cols, w.rows, nil
}

func (w *window) Resized() <-chan struct{} { return w.resized }
func (w *window) Raw() error               { return nil }
func (w *window) Restore() error           { return nil }

// The painter half: what the session draws with.

func (w *window) Render(g *screen.Grid) error {
	w.mu.Lock()
	w.grid = g.Clone()
	if w.stats && !w.keyAt.IsZero() && w.screenAt.IsZero() {
		w.screenAt = time.Now()
	}
	title := g.Title
	if os.Getenv("S8_DUMP") == "1" {
		// The cursor's row as text, to tell what the session drew from
		// what the window shows.
		var b strings.Builder
		for _, c := range g.Row(g.Cursor.Y) {
			if c.Width > 0 {
				b.WriteString(c.Text)
				if c.Text == "" {
					b.WriteByte(' ')
				}
			}
		}
		cols, rows := g.Size()
		log.Printf("screen %dx%d cursor %d,%d visible=%v row: %q", cols, rows, g.Cursor.X, g.Cursor.Y, g.Cursor.Visible, strings.TrimRight(b.String(), " "))
	}
	w.mu.Unlock()
	if title != w.title {
		w.title = title
		w.w.Option(gioapp.Title(title + " — moseygui"))
	}
	w.w.Invalidate()
	return nil
}

func (w *window) Invalidate()     {} // every frame draws everything
func (w *window) Enter() error    { return nil }
func (w *window) Leave() error    { return nil }
func (w *window) Resize(int, int) {}

// loop is the window's event loop.
func (w *window) loop() {
	var tag int
	var ops op.Ops
	for {
		switch e := w.w.Event().(type) {
		case gioapp.DestroyEvent:
			if e.Err != nil {
				log.Print(e.Err)
			}
			close(w.keys)
			return
		case gioapp.ConfigEvent:
			if keylog {
				log.Printf("keylog: window focused=%v", e.Config.Focused)
			}
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
			w.input(gtx, &tag)
			w.layout(gtx)
			event.Op(gtx.Ops, &tag)
			key.InputHintOp{Tag: &tag, Hint: key.HintAny}.Add(gtx.Ops)
			e.Frame(gtx.Ops)
			w.frameStats()
		}
	}
}

// metrics measures one cell of the font: the advance of "M", exactly, and
// the line height, rounded up to whole pixels.
func (w *window) metrics(gtx layout.Context) {
	if w.cellW > 0 {
		return
	}
	w.shaper.LayoutString(text.Parameters{
		Font:     w.mono,
		PxPerEm:  fixed.I(gtx.Sp(fontSize)),
		MaxLines: 1,
		MaxWidth: 1 << 20,
	}, "M")
	for g, ok := w.shaper.NextGlyph(); ok; g, ok = w.shaper.NextGlyph() {
		w.cellW = float32(g.Advance) / 64
		w.cellH = (g.Ascent + g.Descent).Ceil()
	}
}

func (w *window) layout(gtx layout.Context) {
	w.metrics(gtx)
	cols := max(int(float32(gtx.Constraints.Max.X)/w.cellW), 2)
	rows := max(gtx.Constraints.Max.Y/w.cellH, 1)

	w.mu.Lock()
	if cols != w.cols || rows != w.rows {
		w.cols, w.rows = cols, rows
		select {
		case w.resized <- struct{}{}:
		default:
		}
	}
	g := w.grid
	w.mu.Unlock()
	w.sizedOnce.Do(func() {
		close(w.sized)
		// Starting peaks: Gio parses the fonts and scans the system's
		// for fallback, and the garbage of that would otherwise stay in
		// the process for minutes. Give it back once (S8 finding).
		go debug.FreeOSMemory()
	})

	paint.Fill(gtx.Ops, defaultBg)
	if g == nil {
		return
	}
	w.drawCells(gtx, g)
	w.drawCursor(gtx, g)
}

// run is a stretch of one row with one style, drawn as one string.
type run struct {
	x, w  int // first column, columns
	style cellStyle
	text  []byte
}

// drawCells draws each row as runs of one style. Backgrounds go first, as
// rectangles. A cell wider than one column, or one that is not ASCII, is a
// run of its own placed at its column, so that a fallback font whose
// advance differs from the main font's cannot shift the cells after it.
func (w *window) drawCells(gtx layout.Context, g *screen.Grid) {
	gc, gr := g.Size()
	var runs []run
	for y := 0; y < gr; y++ {
		runs = runs[:0]
		row := g.Row(y)
		for x := 0; x < gc; x++ {
			c := row[x]
			if c.Width == 0 {
				continue // the second column of a wide character
			}
			st := styleOf(c.Style)
			s := c.Text
			if s == "" {
				s = " "
			}
			simple := c.Width == 1 && len(s) == 1
			if n := len(runs); simple && n > 0 && runs[n-1].style == st && runs[n-1].x+runs[n-1].w == x && runs[n-1].simple() {
				runs[n-1].w++
				runs[n-1].text = append(runs[n-1].text, s...)
				continue
			}
			runs = append(runs, run{x: x, w: max(int(c.Width), 1), style: st, text: []byte(s)})
		}
		for _, r := range runs {
			if r.style.bg != defaultBg {
				paint.FillShape(gtx.Ops, r.style.bg, clip.Rect(w.cells(r.x, y, r.w, w.cellH)).Op())
			}
			if r.style.underline {
				rect := w.cells(r.x, y, r.w, w.cellH)
				rect.Min.Y = rect.Max.Y - 2
				rect.Max.Y--
				paint.FillShape(gtx.Ops, r.style.fg, clip.Rect(rect).Op())
			}
		}
		for _, r := range runs {
			if !isBlank(r.text) {
				w.drawText(gtx, r, y)
			}
		}
	}
}

// cells is the pixel rectangle of n cells from column x of row y, h high,
// with its edges rounded to the nearest pixel, so that neighbours meet.
func (w *window) cells(x, y, n, h int) image.Rectangle {
	return image.Rect(
		int(math.Round(float64(float32(x)*w.cellW))), y*w.cellH,
		int(math.Round(float64(float32(x+n)*w.cellW))), y*w.cellH+h)
}

func (r run) simple() bool { return len(r.text) == r.w }

func isBlank(b []byte) bool {
	for _, c := range b {
		if c != ' ' {
			return false
		}
	}
	return true
}

func (w *window) drawText(gtx layout.Context, r run, y int) {
	defer op.Affine(f32.AffineId().Offset(f32.Pt(float32(r.x)*w.cellW, float32(y*w.cellH)))).Push(gtx.Ops).Pop()
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: r.style.fg}.Add(gtx.Ops)
	material := m.Stop()
	f := w.mono
	if r.style.bold {
		f.Weight = font.Bold
	}
	if r.style.italic {
		f.Style = font.Italic
	}
	c := gtx
	c.Constraints = layout.Exact(image.Pt(int(float32(r.w)*w.cellW*2)+1, w.cellH))
	widget.Label{MaxLines: 1}.Layout(c, w.shaper, f, fontSize, string(r.text), material)
}

// drawCursor draws a block cursor as a translucent rectangle over its cell.
func (w *window) drawCursor(gtx layout.Context, g *screen.Grid) {
	if !g.Cursor.Visible {
		return
	}
	x, y := g.Cursor.X, g.Cursor.Y
	paint.FillShape(gtx.Ops, cursorColor, clip.Rect(w.cells(x, y, 1, w.cellH)).Op())
}

// input reads this frame's key events and gives their bytes to the
// session, as a terminal would.
func (w *window) input(gtx layout.Context, tag *int) {
	gtx.Execute(key.FocusCmd{Tag: tag})
	w.mu.Lock()
	appCursor := w.grid != nil && w.grid.Modes.AppCursorKeys
	w.mu.Unlock()
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: tag},
			// Name "" is every key no other filter takes. Tab is named
			// so that Gio does not use it to move the focus.
			key.Filter{Focus: tag, Optional: key.ModCtrl | key.ModAlt | key.ModShift},
			key.Filter{Focus: tag, Name: key.NameTab, Optional: key.ModShift},
		)
		if !ok {
			return
		}
		if keylog {
			log.Printf("keylog: %T %+v", ev, ev)
		}
		var b []byte
		switch e := ev.(type) {
		case key.EditEvent:
			b = []byte(e.Text)
		case key.Event:
			if e.State == key.Press {
				b = keyBytes(e, appCursor)
			}
		}
		if len(b) == 0 {
			continue
		}
		if w.stats {
			w.mu.Lock()
			w.keyAt, w.screenAt = time.Now(), time.Time{}
			w.mu.Unlock()
		}
		select {
		case w.keys <- b:
		default:
			// The session is not reading: flow control has paused it.
			// A terminal would block; a window drops, and says so.
			log.Print("moseygui: a key was dropped; the session is not reading")
		}
	}
}

// memStats logs, every 10 s, Go's own memory beside the process's
// anonymous memory, so that the rest (C libraries and the GPU driver) can
// be told apart.
func memStats() {
	for range time.Tick(10 * time.Second) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		status, _ := os.ReadFile("/proc/self/status")
		var anon, file string
		for _, l := range strings.Split(string(status), "\n") {
			if f := strings.Fields(l); len(f) >= 2 {
				switch f[0] {
				case "RssAnon:":
					anon = f[1] + " kB"
				case "RssFile:":
					file = f[1] + " kB"
				}
			}
		}
		if path := os.Getenv("S8_HEAPPROFILE"); path != "" {
			if f, err := os.Create(path); err == nil {
				pprof.WriteHeapProfile(f)
				f.Close()
			}
		}
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		log.Printf("memory: go sys %d MB (heap in use %d MB, %d MB after a GC; heap released to the OS %d MB, stacks %d MB); process anon %s, file %s",
			m.Sys>>20, m.HeapInuse>>20, after.HeapInuse>>20, after.HeapReleased>>20, m.StackInuse>>20, anon, file)
	}
}

func (w *window) frameStats() {
	if !w.stats {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.keyAt.IsZero() && !w.screenAt.IsZero() {
		now := time.Now()
		log.Printf("key to screen %v, screen to frame %v, total %v",
			w.screenAt.Sub(w.keyAt), now.Sub(w.screenAt), now.Sub(w.keyAt))
		w.keyAt = time.Time{}
	}
}

// keyBytes is what xterm sends for a named key or a key with Ctrl or Alt.
// A printable key with no Ctrl or Alt comes as an EditEvent too, so it is
// skipped here.
func keyBytes(e key.Event, appCursor bool) []byte {
	ctrl := e.Modifiers.Contain(key.ModCtrl)
	alt := e.Modifiers.Contain(key.ModAlt)
	csi := func(final string) []byte {
		if appCursor && !ctrl && !alt {
			return []byte("\x1bO" + final)
		}
		return []byte("\x1b[" + final)
	}
	var b []byte
	switch e.Name {
	case key.NameReturn, key.NameEnter:
		b = []byte{'\r'}
	case key.NameDeleteBackward:
		b = []byte{0x7f}
	case key.NameTab:
		if e.Modifiers.Contain(key.ModShift) {
			return []byte("\x1b[Z")
		}
		b = []byte{'\t'}
	case key.NameEscape:
		b = []byte{0x1b}
	case key.NameUpArrow:
		return csi("A")
	case key.NameDownArrow:
		return csi("B")
	case key.NameRightArrow:
		return csi("C")
	case key.NameLeftArrow:
		return csi("D")
	case key.NameHome:
		return csi("H")
	case key.NameEnd:
		return csi("F")
	case key.NamePageUp:
		return []byte("\x1b[5~")
	case key.NamePageDown:
		return []byte("\x1b[6~")
	case key.NameDeleteForward:
		return []byte("\x1b[3~")
	case key.NameSpace:
		if ctrl {
			return []byte{0}
		}
		if !alt {
			return nil // an EditEvent brings it
		}
		b = []byte{' '}
	default:
		name := string(e.Name)
		if len(name) != 1 || (!ctrl && !alt) {
			return nil
		}
		c := name[0]
		switch {
		case ctrl && c >= 'A' && c <= 'Z':
			b = []byte{c - 'A' + 1}
		case ctrl && c == '[':
			b = []byte{0x1b}
		case ctrl && c == '\\':
			b = []byte{0x1c}
		case ctrl && c == ']':
			b = []byte{0x1d}
		case ctrl:
			return nil
		default:
			if !e.Modifiers.Contain(key.ModShift) && c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			b = []byte{c}
		}
	}
	if alt {
		b = append([]byte{0x1b}, b...)
	}
	return b
}
