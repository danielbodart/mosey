package main

import (
	"errors"
	"image"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/bell"
	"github.com/danielbodart/mosey/internal/gui/desktop"
	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/gui/keys"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/scrollback"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/terminal"
	"github.com/danielbodart/mosey/internal/userenv"
)

// window is the frontend: one Gio window that is both the session's
// terminal (its keys and size) and its painter (its screens).
type window struct {
	w *gioapp.Window

	keys *keys.Queue
	// tracker is the key state from one key event to the next. Only the
	// event loop's goroutine uses it.
	tracker keys.Tracker
	// pointer is the mouse state (mouse.go). Only the event loop's
	// goroutine uses it.
	pointer pointerState
	// selecting is the text selection (select.go). Only the event
	// loop's goroutine uses it.
	selecting selectState
	// pasting is the paste work for the frame (paste.go). Only the event
	// loop's goroutine uses it.
	pasting pasteState
	// linking is the right-click menu and the link work (links.go).
	// winSize is the window's size in pixels, for the menu. Only the
	// event loop's goroutine uses them.
	linking linkState
	winSize image.Point
	// sidePx is the side margin in pixels that the key log showed last
	// (side). Only the event loop's goroutine uses it.
	sidePx int
	// eaten is the keys whose press the window took for itself, so that
	// their release does not go to the program either (history.go).
	// lastView is the view that the key log showed last. Only the event
	// loop's goroutine uses them.
	eaten    map[key.Name]bool
	lastView string
	// drawn is the view that the last frame drew, for the accessibility
	// bridge's text of the terminal (treeOf). Only the event loop's
	// goroutine uses it.
	drawn view
	// bar is the title bar (bar.go). Only the event loop's goroutine
	// uses it.
	bar barState
	// focused is whether the window has the keyboard focus, blink the
	// cursor's blink state that the key log showed last, and shapeLog its
	// shape and place (draw.go). Only the event loop's goroutine uses
	// them.
	focused  bool
	blink    blinkLog
	shapeLog string
	// resized gets a value when the size in cells changes; sized is
	// closed once the first frame has measured the window, so that the
	// session starts at the window's real size.
	resized   chan struct{}
	sized     chan struct{}
	sizedOnce sync.Once

	shaper *text.Shaper
	// cellFont and barFont are the fonts that the cell's and the bar's
	// sizes were measured in (metrics).
	cellFont, barFont font.Font
	// cellW is one cell's width, the font's advance, which is a fraction
	// of a pixel: a run of text is drawn at that advance, so every cell
	// is placed at it too, or runs drift apart. cellH is whole pixels.
	cellW float32
	cellH int
	// ascent is the font's baseline below a cell's top, for the
	// strikethrough (internal/gui/decor).
	ascent int
	// cellPx is the text size in pixels that cellW and cellH were
	// measured at. A zoom or a new display scale changes it.
	cellPx int
	// zoom is the font zoom (terminal.md §8.1). Only the window's goroutine
	// uses it.
	zoom theme.Zoom
	// barCellH is cellH at the normal size: the title bar does not zoom.
	// barPx is the pixel size it was measured at.
	barCellH, barPx int
	// scale is the display's pixels per point, from the frame's metric:
	// a touchpad's distance is in points (terminal.md §2).
	scale float32
	// flick measures the fingers' speed for a glide, and glideCost the
	// frames of a glide (history.go). The window's goroutine uses them,
	// under mu.
	flick     scrollback.Flick
	glideCost glideCost
	// view is the native window's handle, for the request for attention
	// (attention_windows.go): an HWND on Windows, 0 elsewhere and while
	// there is no native window.
	view atomic.Uintptr
	// attention is set when the status asks for attention (status.go),
	// until the event loop asks the desktop.
	attention atomic.Bool

	mu sync.Mutex
	// sessionView is the view of the session that shows: the top of the
	// stack (layer.go). Its grid is the newest screen, and its history
	// the session's own scrollback (terminal.md §2): the session's
	// goroutine adds to it on each Render, and the window's scrolls it. The
	// window's goroutine uses its find, the search, under mu, because a
	// search reads the history.
	sessionView
	// cols and rows are the window's size in cells, shared between the
	// sessions' goroutines and the window's.
	cols, rows int
	// shown is the layer that shows, and shownSeq counts its changes
	// (followShown). named is the program's title that the window was
	// last named with.
	shown    *layer
	shownSeq uint64
	named    string
	// layers is the number of the newest layer (layer.go).
	layers int
	// loopOn says that Open made the window and started its event loop,
	// so the driver can give it jobs (driver.go).
	loopOn bool
	// followed is the shownSeq that the event loop has followed. Only
	// the event loop's goroutine uses it.
	followed uint64
	// desk is the desktop's settings (desktop.Default until the settings
	// portal gives them, settings_linux.go). buttonsForced says that the
	// driver set the buttons (driver.go), so the portal's layout does not
	// change them.
	desk          desktop.Settings
	buttonsForced bool
	// env is what moseygui took from the environment its main read.
	env guienv.Env
	// host is what main read about this machine and this process: the
	// name that SetRemote makes here, and the file a new window runs.
	host userenv.Host
	// stdinTerminal says that stdin is a terminal, so the copy question
	// is put there (consent.go, ui.md §7.4).
	stdinTerminal bool
	// active is the time of the last key, paste, new output or focus:
	// the cursor's blink starts again from it (internal/gui/blink).
	active time.Time
	// progClip is a program's clipboard write (OSC 52) for the next
	// frame to make, when progClipWant (layer.go, paste.go).
	progClip     string
	progClipWant bool
	// flash is the title bar's flash for a bell (layer.go, bar.go).
	flash bell.Flash
	// ui is the local layout and the UI state (surfaces.go), under mu.
	ui uiShared
	// uiDraw is the surfaces' widget state (surfaces.go). Only the event
	// loop's goroutine uses it, but for its channel of presses.
	uiDraw uiDraw
	// jobs is the driver's work for the event loop (driver.go).
	jobs jobs
	// a11y gives the accessibility bridge each window's tree (a11y.go).
	a11y a11yFeed
}

var (
	_ app.Frontend      = (*window)(nil)
	_ terminal.Terminal = (*window)(nil)
	_ terminal.Colorer  = (*window)(nil)
)

// Colors is the theme's colours, which the client sends to the server on
// each attach, so that emu answers OSC 10, 11 and 4 with what the window
// draws (G7). The window knows them, so it needs no query.
func (w *window) Colors() screen.Colors { return w.th().Reported() }

// newWindow is the window, with what moseygui took from the environment
// its main read, whether its stdin is a terminal, and the driver: main
// gives driver.Off unless the user turned the driver on. The driver is
// package-wide (drv), set here once, before anything logs or draws.
func newWindow(g guienv.Env, h userenv.Host, stdinTerminal bool, d driver.Sink) *window {
	drv = d
	w := &window{
		env:  g,
		host: h,
		// stdinTerminal is a fact that main read: the copy question
		// goes to the terminal only when there is one (consent.go).
		stdinTerminal: stdinTerminal,
		keys:          keys.NewQueue(),
		resized:       make(chan struct{}, 1),
		sized:         make(chan struct{}),
		bar:           newBarState(),
		desk:          desktop.Default(),
		uiDraw:        newUIDraw(h.Zone, g.Locale),
	}
	w.ui.lay, w.ui.layoutErr = loadLayout(g.Dirs.Config, uilayout.Builtin(uilayout.Separate))
	// Before the client asks for Colors: the colours that it reports are
	// those of the theme at start (ui.md §7.2).
	th, themeErr := loadTheme(g.Dirs.Config, theme.Builtin())
	w.ui.theme.Store(th)
	w.ui.themeErr = themeErr
	w.ui.wins, w.ui.hidden = map[uint64]*surfaceWin{}, map[uint64]bool{}
	return w
}

// GNOME's button layout setting.
const (
	desktopWM    = "org.gnome.desktop.wm.preferences"
	buttonLayout = "button-layout"
)

// setDesktop takes one desktop setting from the settings portal and asks
// for a frame when it changes what the window shows.
func (w *window) setDesktop(namespace, name string, value any) {
	w.mu.Lock()
	if w.buttonsForced && namespace == desktopWM && name == buttonLayout {
		w.mu.Unlock()
		return
	}
	ok := w.desk.Set(namespace, name, value)
	w.mu.Unlock()
	if ok {
		keylogf("desktop %s %s=%v", namespace, name, value)
		w.w.Invalidate()
	}
}

// desktop is the desktop's settings now.
func (w *window) desktop() desktop.Settings {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.desk
}

// activity starts the cursor's blink again: a key, a paste, new output
// or the focus.
func (w *window) activity() {
	w.mu.Lock()
	w.active = time.Now()
	w.mu.Unlock()
}

// barSize is the title bar's text size (bar.text-size), which does not
// zoom, held under Gio's limit (theme.MaxTextPx). The terminal's text is
// textSize.
func barSize(gtx layout.Context, th *theme.Theme) unit.Sp {
	return unit.Sp(theme.TextStyle{Size: th.Bar.TextSize}.SizeSp(gtx.Metric.PxPerSp))
}

// textSize is the terminal's text size at the current zoom (terminal.md §8.1).
func (w *window) textSize() unit.Sp { return unit.Sp(w.zoom.Size()) }

// Open opens the window and waits for its first frame. app.Main calls it
// only for a session, after -h, -version and the other commands that
// print and end, so those never open a window; -list calls ShowHosts in
// its place. The painter is the layer of the
// session that the user started, the bottom of the window's stack
// (layer.go), and shows from the start.
func (w *window) Open() (terminal.Terminal, client.Painter, error) {
	faces, err := fonts()
	if err != nil {
		return nil, nil, err
	}
	w.shaper = text.NewShaper(text.WithCollection(faces))
	// From here the window shows what goes wrong (console_windows.go).
	releaseConsole()
	w.w = new(gioapp.Window)
	// Decorated(false): moseygui draws its own title bar (terminal.md §1),
	// and the Gio fork asks the compositor for client-side decorations
	// (G14).
	w.w.Option(gioapp.Title("Mosey Terminal"), gioapp.Size(unit.Dp(800), unit.Dp(480)), gioapp.Decorated(false))
	go w.loop()
	w.startA11y()
	if err := watchDesktop(w.env, w.setDesktop); err != nil {
		keylogf("desktop settings: %v", err)
	}
	base := &layer{w: w, n: 1}
	w.mu.Lock()
	w.shown, w.layers, w.ui.base, w.ui.faces = base, 1, base, faces
	w.loopOn = true
	w.mu.Unlock()
	// After faces: a new layout may open surfaces' windows.
	w.watchFiles()
	<-w.sized
	return w, base, nil
}

// ShowHosts shows the hosts list alone, for -list (app.HostsFrontend,
// ui.md §7.1) [D: Dan, 2026-12-16: the hosts list starts only on
// request]. There is no session and no session window: the hosts list
// and each sessions list that it opens get a native window of their own,
// as in separate mode, whatever the layout says (placement). It returns
// when the user closes the hosts window; main then ends each sessions
// list (closeLists).
func (w *window) ShowHosts() error {
	releaseConsole()
	faces, err := fonts()
	if err != nil {
		return err
	}
	s := loadHosts(w.env, w.host)
	if s == nil {
		return errors.New("the hosts list cannot show: the log says why")
	}
	w.mu.Lock()
	w.ui.listOnly, w.ui.hostsList, w.ui.faces = true, s, faces
	w.ui.hostsClosed = make(chan struct{})
	closed := w.ui.hostsClosed
	w.mu.Unlock()
	// The theme file applies to the windows, and the layout's keys too.
	w.watchFiles()
	w.startA11y()
	w.mu.Lock()
	wins := w.syncWindows()
	w.mu.Unlock()
	w.invalidateAll(wins)
	<-closed
	return nil
}

// The terminal half: what the session reads the keys and the size from.

// Read gives the keys. When the window closes it gives io.EOF, a
// terminal's end, so the client detaches (G8).
func (w *window) Read(p []byte) (int, error) { return w.keys.Read(p) }

// Write gets nothing: a session with a painter draws through it.
func (w *window) Write(p []byte) (int, error) { return len(p), nil }

func (w *window) Size() (int, int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cols, w.rows, nil
}

func (w *window) Resized() <-chan struct{} { return w.resized }
func (w *window) Raw() error               { return nil }
func (w *window) Restore() error           { return nil }

// loop is the window's event loop.
func (w *window) loop() {
	var tag int
	var ops op.Ops
	// focused is whether the window has the keyboard focus; ready is
	// whether it has, and Gio's router sends the keys to tag. Only the
	// key log uses them (keysReady).
	var ready bool
	for {
		switch e := w.w.Event().(type) {
		case gioapp.DestroyEvent:
			if e.Err != nil {
				log.Print("moseygui: ", e.Err)
			}
			// Each sessions list sends END before the process exits,
			// so its sessions session ends at once (ui.md §3.7).
			w.closeLists()
			w.keys.Close()
			return
		case gioapp.ViewEvent:
			w.view.Store(viewHandle(e))
		case gioapp.ConfigEvent:
			if w.focused && !e.Config.Focused {
				// No release comes for a key that goes up from now on.
				w.tracker.Reset()
				clear(w.eaten)
				// The focus inside the window stays where it is: when
				// the window manager gives the window back, the keys go
				// where they went before [D: Dan, 2026-12-16, step 26
				// (5)].
			}
			if e.Config.Focused && !w.focused {
				w.activity()
			}
			changed := w.focused != e.Config.Focused
			w.focused = e.Config.Focused
			w.barConfig(e.Config)
			keylogf("window focused=%v", w.focused)
			if changed {
				w.reportFocus()
				// The focus makes a done mark seen (status.go).
				w.mu.Lock()
				w.status.focus = w.focused
				w.mu.Unlock()
				w.statusUpdate()
			}
		case gioapp.FrameEvent:
			start := time.Now()
			gtx := gioapp.NewContext(&ops, e)
			w.scale = gtx.Metric.PxPerDp
			w.followShown()
			// The driver's acts come after Gio's events of the frame
			// before, and go through the same handlers (driver.go).
			frameJobs := w.jobs.start(gtx)
			w.input(gtx, &tag)
			w.pointerInput(gtx, &tag)
			w.clipboardWork(gtx, &tag)
			w.barActions(gtx)
			if r := w.focused && gtx.Focused(&tag); r != ready {
				ready = r
				keylogf("keys ready=%v", ready)
			}
			// The title bar is on top (bar.go). The local layout is below
			// it (surfaces.go), with the terminal where its Terminal is,
			// in its own coordinates: its pointer events come with
			// positions from its own top left.
			w.metrics(gtx)
			h := w.barHeight(gtx)
			w.drawBar(gtx, h)
			below := op.Offset(image.Pt(0, h)).Push(gtx.Ops)
			gtx.Constraints.Max.Y = max(gtx.Constraints.Max.Y-h, 0)
			gtx.Constraints.Min = image.Point{}
			paint.FillShape(gtx.Ops, w.th().Background, clip.Rect{Max: gtx.Constraints.Max}.Op())
			w.drawLayout(gtx, func(gtx layout.Context) layout.Dimensions { return w.drawTerminal(gtx, &tag) })
			below.Pop()
			laid := time.Since(start)
			e.Frame(gtx.Ops)
			w.countGlideFrame(laid, time.Since(start))
			// The driver's reads see what this frame drew, and so does
			// the accessibility bridge.
			fe := frameEnd{gtx: gtx, ops: &ops, size: e.Size}
			frameJobs.end(fe)
			w.a11y.frame(driver.MainWindow, func() driver.Window { return w.treeOf(fe) }, w.w.Invalidate)
		}
		// Gio takes a window's actions only on the goroutine of its
		// events, and statusUpdate also runs on the session's.
		if w.attention.Swap(false) {
			w.askAttention()
		}
	}
}

// reportFocus sends the program CSI I or CSI O for the window's new
// focus, if the program set mode 1004 (internal/gui/keys). It does not
// scroll the view to the bottom, as a key does: the user typed nothing.
// The harness waits for the log line (scripts/gui-smoke.sh).
func (w *window) reportFocus() {
	if b := keys.Focus(w.focused, w.modes().FocusEvents); b != nil {
		keylogf("focus report in=%v", w.focused)
		w.keys.Push(b)
	}
}

// drawTerminal draws the terminal in all of gtx's space: the cells
// between the side margins, and the area that takes the pointer events.
func (w *window) drawTerminal(gtx layout.Context, tag *int) layout.Dimensions {
	full := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, w.th().Background, clip.Rect{Max: full}.Op())
	// The cells sit between the side margins, in their own coordinates
	// again.
	side := w.side(gtx)
	term := op.Offset(image.Pt(side, 0)).Push(gtx.Ops)
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = max(full.X-2*side, 0)
	v := w.layout(gtx)
	// The pointer events come for the whole terminal, the margins too:
	// Gio sends them to a tag only inside the clip area of its event.Op.
	// A point in a margin is on the nearest cell.
	area := clip.Rect{Min: image.Pt(-side, 0), Max: image.Pt(full.X-side, full.Y)}.Push(gtx.Ops)
	event.Op(gtx.Ops, tag)
	pointerCursor(w.modes(), v.linked && !w.linking.open).Add(gtx.Ops)
	area.Pop()
	key.InputHintOp{Tag: tag, Hint: key.HintAny}.Add(gtx.Ops)
	term.Pop()
	return layout.Dimensions{Size: full}
}

// side is the side margin in pixels: the theme's terminal.side-pad, the
// margin left and right of the cells. It writes it to the key log when
// it changes: the harness adds it to find a cell under a pixel
// (scripts/gui-smoke.sh).
func (w *window) side(gtx layout.Context) int {
	px := gtx.Dp(unit.Dp(float32(w.th().SidePad)))
	if px != w.sidePx {
		w.sidePx = px
		keylogf("side margin=%d", px)
	}
	return px
}

// layout measures the window in cells, tells the session of a new size,
// and draws the newest screen. It gives the view that it drew.
func (w *window) layout(gtx layout.Context) view {
	w.metrics(gtx)
	w.winSize = gtx.Constraints.Max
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
	w.mu.Unlock()
	w.sizedOnce.Do(func() {
		close(w.sized)
		// At start Gio parses the fonts and scans the system's fonts for
		// fallback, and that garbage otherwise stays in the process for
		// minutes (S8 §4). Give it back once.
		go debug.FreeOSMemory()
	})
	w.tickGlide(gtx)
	v := w.snapshot()
	w.drawn = v
	w.logView(v)
	w.logLink(v)
	w.draw(gtx, v)
	return v
}
