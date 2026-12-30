package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/frame"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/gui/statusmark"
	"github.com/danielbodart/mosey/internal/gui/theme"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/datetime"
)

// The driver's side in the window (docs/spec/driver.md,
// internal/gui/driver): the window is the driver's Target. Each read and
// each act runs on the event loop of the window that it names, as a job
// of that loop's next frame: an act at the frame's start, after Gio's own
// events, and a read at its end, after the frame drew. An act goes
// through the handler that a real key or click reaches (keyEvent,
// terminalPointer, pressed, the eye's and the field's press), so the
// driver can do nothing that the user cannot [D: Dan, 2026-12-20]. Gio
// gives no way to put an event into a window's own queue, so a click
// finds what it hits from what the last frame placed, as Gio routes a
// press by the frame that the user saw [D: Claude, 2026-12-23: no patch
// to the Gio fork].

var _ driver.Target = (*window)(nil)

// jobWait is how long a read or an act waits for its window's frame. A
// window that is minimised or on another workspace may draw no frame;
// its tree is then its last one, marked stale [D: Claude].
const jobWait = 5 * time.Second

// jobs is the driver's work for one event loop.
type jobs struct {
	mu   sync.Mutex
	list []*job
	// last is the tree that the loop built last, for a read that gets no
	// frame in time.
	last *driver.Window
}

// job is one piece of the driver's work: start runs at a frame's start,
// end after the frame drew. Either may be nil.
type job struct {
	start func(gtx layout.Context)
	end   func(f frameEnd)
}

// frameEnd is what a frame drew: its ops, while Gio no longer reads them,
// and its size.
type frameEnd struct {
	gtx  layout.Context
	ops  *op.Ops
	size image.Point
}

// started is the jobs of one frame, which start ran.
type started []*job

// start takes the jobs that wait and runs their starts. Only the loop's
// goroutine calls it.
func (j *jobs) start(gtx layout.Context) started {
	j.mu.Lock()
	list := j.list
	j.list = nil
	j.mu.Unlock()
	for _, jb := range list {
		if jb.start != nil {
			jb.start(gtx)
		}
	}
	return list
}

// end runs the ends of the frame's jobs.
func (s started) end(f frameEnd) {
	for _, jb := range s {
		if jb.end != nil {
			jb.end(f)
		}
	}
}

// runJob gives the loop of j the job, wakes it with invalidate, and waits
// until the job ran, for at most jobWait. done is closed by the job.
func runJob(j *jobs, invalidate func(), jb *job, done <-chan struct{}) bool {
	j.mu.Lock()
	j.list = append(j.list, jb)
	j.mu.Unlock()
	invalidate()
	select {
	case <-done:
		return true
	case <-time.After(jobWait):
		return false
	}
}

// pane is one window as the driver sees it: its widget state, its name in
// the key log, where its surfaces start under its bar, and the press of
// a Button there.
type pane struct {
	d    *uiWidgets
	name string
	// top is the bar's height: the layout's area starts under it.
	top     int
	pressed func(d *uiWidgets, seq uint64, n *uiview.Node)
	// layoutRoot is the local layout's tree, in a session's window.
	layoutRoot *uiview.Node
	// take gives the surface seq the focus after a press that counted
	// and was on no Button.
	take func(seq uint64)
}

// loop names one event loop: the session's window, or a surface's own.
type loop struct {
	jobs       *jobs
	invalidate func()
	main       *window
	sw         *surfaceWin
}

// loopOf is the loop of the window name: "" or "main" for the session's
// window, else a surface's seq.
func (w *window) loopOf(name string) (loop, error) {
	if name == "" || name == driver.MainWindow {
		w.mu.Lock()
		open, gw := w.loopOn, w.w
		w.mu.Unlock()
		if !open {
			return loop{}, errors.New("this moseygui has no session window: name a surface's window")
		}
		return loop{jobs: &w.jobs, invalidate: gw.Invalidate, main: w}, nil
	}
	seq, err := strconv.ParseUint(name, 10, 64)
	if err != nil {
		return loop{}, fmt.Errorf("no window %q", name)
	}
	w.mu.Lock()
	sw := w.ui.wins[seq]
	w.mu.Unlock()
	if sw == nil {
		return loop{}, fmt.Errorf("surface %d has no window of its own", seq)
	}
	return loop{jobs: &sw.jobs, invalidate: sw.w.Invalidate, sw: sw}, nil
}

// Tree is the tree of the window name, or of every window for "".
func (w *window) Tree(name string) (driver.Tree, error) {
	var loops []loop
	if name == "" {
		w.mu.Lock()
		open := w.loopOn
		seqs := make([]uint64, 0, len(w.ui.wins))
		for seq := range w.ui.wins {
			seqs = append(seqs, seq)
		}
		w.mu.Unlock()
		if open {
			l, _ := w.loopOf(driver.MainWindow)
			loops = append(loops, l)
		}
		slices.Sort(seqs)
		for _, seq := range seqs {
			if l, err := w.loopOf(strconv.FormatUint(seq, 10)); err == nil {
				loops = append(loops, l)
			}
		}
	} else {
		l, err := w.loopOf(name)
		if err != nil {
			return driver.Tree{}, err
		}
		loops = []loop{l}
	}
	out := make([]driver.Window, len(loops))
	var wg sync.WaitGroup
	for i, l := range loops {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = l.tree()
		}()
	}
	wg.Wait()
	return driver.Tree{Windows: out}, nil
}

// tree is the loop's window as its next frame draws it, or its last tree,
// marked stale, when it draws none in time.
func (l loop) tree() driver.Window {
	got := make(chan driver.Window, 1)
	done := make(chan struct{})
	jb := &job{end: func(f frameEnd) {
		var t driver.Window
		if l.main != nil {
			t = l.main.treeOf(f)
		} else {
			t = l.sw.treeOf(f)
		}
		l.jobs.mu.Lock()
		l.jobs.last = &t
		l.jobs.mu.Unlock()
		got <- t
		close(done)
	}}
	if runJob(l.jobs, l.invalidate, jb, done) {
		return <-got
	}
	l.jobs.mu.Lock()
	defer l.jobs.mu.Unlock()
	t := driver.Window{Name: driver.MainWindow, Kind: "session"}
	if l.sw != nil {
		t = driver.Window{Name: l.sw.name(), Kind: "surface"}
	}
	if l.jobs.last != nil {
		t = *l.jobs.last
	}
	t.Stale = true
	return t
}

// Act does one act on the window that it names, at the start of that
// window's next frame.
func (w *window) Act(r driver.Request) error {
	if r.Op == driver.OpButtons {
		w.driverButtons(r.Layout)
		return nil
	}
	l, err := w.loopOf(r.Window)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	done := make(chan struct{})
	jb := &job{start: func(gtx layout.Context) {
		if l.main != nil {
			errc <- l.main.driverAct(gtx, r)
		} else {
			errc <- l.sw.driverAct(gtx, r)
		}
		close(done)
	}}
	if !runJob(l.jobs, l.invalidate, jb, done) {
		return fmt.Errorf("the window drew no frame in %v: it may be minimised", jobWait)
	}
	l.invalidate()
	return <-errc
}

// Screenshot is a PNG of the window name, drawn from its next frame's ops
// in a GPU context of its own (gioui.org/gpu/headless). It is refused
// while an obscured TextField shows its text: the driver never reads a
// field's value (docs/spec/driver.md §6).
func (w *window) Screenshot(name string) ([]byte, error) {
	l, err := w.loopOf(name)
	if err != nil {
		return nil, err
	}
	type result struct {
		png []byte
		err error
	}
	got := make(chan result, 1)
	done := make(chan struct{})
	jb := &job{end: func(f frameEnd) {
		defer close(done)
		// No guard for an open eye [D: Dan, 2026-12-23]: the driver can
		// do what the user can, and any program of the user's can read
		// the screen without the driver (driver.md §6).
		b, err := screenshot(f)
		got <- result{b, err}
	}}
	if !runJob(l.jobs, l.invalidate, jb, done) {
		return nil, fmt.Errorf("the window drew no frame in %v: it may be minimised", jobWait)
	}
	r := <-got
	return r.png, r.err
}

// screenshot draws f's ops in a headless window of f's size and encodes
// the picture as a PNG.
func screenshot(f frameEnd) ([]byte, error) {
	if f.size.X <= 0 || f.size.Y <= 0 {
		return nil, errors.New("the window has no size")
	}
	hw, err := headless.NewWindow(f.size.X, f.size.Y)
	if err != nil {
		return nil, fmt.Errorf("making a GPU context for the screenshot: %w", err)
	}
	defer hw.Release()
	if err := hw.Frame(f.ops); err != nil {
		return nil, fmt.Errorf("drawing the screenshot: %w", err)
	}
	img := image.NewRGBA(image.Rectangle{Max: f.size})
	if err := hw.Screenshot(img); err != nil {
		return nil, fmt.Errorf("reading the screenshot: %w", err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// driverButtons sets the window buttons' layout, in GNOME's form, as the
// desktop's settings portal does, and keeps it over the portal's
// (setDesktop). The harness's headless sway has no portal.
func (w *window) driverButtons(layout string) {
	w.mu.Lock()
	ok := w.desk.Set(desktopWM, buttonLayout, layout)
	w.buttonsForced = true
	gw := w.w
	wins := make([]*surfaceWin, 0, len(w.ui.wins))
	for _, sw := range w.ui.wins {
		wins = append(wins, sw)
	}
	w.mu.Unlock()
	if ok {
		keylogf("desktop %s %s=%v", desktopWM, buttonLayout, layout)
	}
	if gw != nil {
		gw.Invalidate()
	}
	for _, sw := range wins {
		sw.w.Invalidate()
	}
}

// The acts.

// driverAct does one act in the session's window. Only its event loop
// calls it.
func (w *window) driverAct(gtx layout.Context, r driver.Request) error {
	p := w.pane()
	modes, optional := w.keyModes()
	switch r.Op {
	case driver.OpType:
		w.keyEvent(key.EditEvent{Text: r.Text}, modes)
		return nil
	case driver.OpKey:
		ev, text, err := gioKey(r.Key)
		if err != nil {
			return err
		}
		if ev.Modifiers&^optional&^key.ModShift != 0 {
			// The window takes no Super key while the program does not
			// ask for kitty codes: the desktop has it (keyModes).
			return fmt.Errorf("%s goes to the desktop: the window takes Super only while the program asks for kitty codes", r.Key)
		}
		keyPress(ev, text, func(e event.Event) { w.keyEvent(e, modes) })
		return nil
	case driver.OpFocus:
		if !r.HasSurface || r.Surface == uilayout.NoSurface {
			// A press in the terminal gives it the keys (terminalPointer).
			if w.uiDraw.focus.Press(uilayout.NoSurface) {
				w.uiDraw.logFocus(p.name)
			}
			return nil
		}
		return p.focus(r)
	case driver.OpPress:
		if !r.HasSurface {
			return w.pressBarButton(r.ID)
		}
		return p.press(r)
	case driver.OpClick:
		return w.driverClick(p, r)
	case driver.OpScroll:
		return w.driverScroll(p, r)
	case driver.OpDrag:
		return p.drag(r.X, r.Y, r.ToX, r.ToY)
	}
	return fmt.Errorf("%s is not an act", r.Op)
}

// pane is the session's window as the driver sees it.
func (w *window) pane() pane {
	d := &w.uiDraw.uiWidgets
	return pane{
		d: d, name: driver.MainWindow, top: w.bar.height, pressed: w.pressed, layoutRoot: d.layoutRoot,
		take: func(seq uint64) {
			if d.focus.Take(seq) {
				d.logFocus(driver.MainWindow)
			}
		},
	}
}

// driverAct does one act in a surface's own window. Only its event loop
// calls it.
func (sw *surfaceWin) driverAct(gtx layout.Context, r driver.Request) error {
	p := sw.pane()
	sw.parent.mu.Lock()
	lay := sw.parent.ui.lay
	sw.parent.mu.Unlock()
	switch r.Op {
	case driver.OpType:
		sw.keyEvent(key.EditEvent{Text: r.Text}, lay)
		return nil
	case driver.OpKey:
		ev, text, err := gioKey(r.Key)
		if err != nil {
			return err
		}
		keyPress(ev, text, func(e event.Event) { sw.keyEvent(e, lay) })
		return nil
	case driver.OpFocus:
		// The window manager's act gives a surface's window the keys
		// (ui.md §12); the driver asks for it, and gives the surface the
		// focus as that act does (frame).
		sw.w.Perform(system.ActionRaise)
		if r.HasSurface && r.Surface != sw.seq {
			return fmt.Errorf("window %s shows surface %d, not %d", sw.name(), sw.seq, r.Surface)
		}
		r.Surface, r.HasSurface = sw.seq, true
		return p.focus(r)
	case driver.OpPress:
		if !r.HasSurface {
			r.Surface = sw.seq
		}
		return p.press(r)
	case driver.OpClick:
		_, _, err := p.click(r.X, r.Y, r.Button, r.Clicks)
		return err
	case driver.OpScroll:
		p.scroll(r.X, r.Y, r.Steps)
		return nil
	case driver.OpDrag:
		return p.drag(r.X, r.Y, r.ToX, r.ToY)
	}
	return fmt.Errorf("%s is not an act", r.Op)
}

func (sw *surfaceWin) pane() pane {
	return pane{
		d: &sw.wd, name: sw.name(), pressed: sw.parent.pressed,
		take: func(seq uint64) {
			if sw.wd.focus.Take(seq) {
				sw.wd.logFocus(sw.name())
			}
		},
	}
}

// keyPress gives to with a key's press, the text that it types, and its
// release, as Gio gives them from the keyboard: the text after the press,
// and only with no Ctrl, Alt or Super (app/internal/xkb).
func keyPress(ev key.Event, text string, to func(event.Event)) {
	ev.State = key.Press
	to(ev)
	if text != "" {
		to(key.EditEvent{Text: text})
	}
	ev.State = key.Release
	to(ev)
}

// gioNames is Gio's key name for each named key of the key grammar: the
// inverse of wireNames, with Enter as Return.
var gioNames = func() map[string]key.Name {
	m := map[string]key.Name{}
	for g, w := range wireNames {
		if g != key.NameEnter {
			m[w] = g
		}
	}
	return m
}()

// gioKey is the Gio key event for k in the key grammar of ui.md §12, and
// the text that the key types. A letter is its capital, as Gio names it;
// it types the small letter unless Shift is held. The key's unshifted
// character is the US layout's, as the window guesses it without the
// Gio fork's (keys.CharFromKey).
func gioKey(k string) (key.Event, string, error) {
	var ev key.Event
	rest := k
	for _, m := range []struct {
		name string
		mod  key.Modifiers
	}{{"Ctrl", key.ModCtrl}, {"Shift", key.ModShift}, {"Alt", key.ModAlt}, {"Super", key.ModSuper}} {
		if after, ok := strings.CutPrefix(rest, m.name+"+"); ok && after != "" {
			rest, ev.Modifiers = after, ev.Modifiers|m.mod
		}
	}
	typing := ev.Modifiers&(key.ModCtrl|key.ModAlt|key.ModSuper) == 0
	if n, ok := gioNames[rest]; ok {
		ev.Name = n
		text := ""
		if n == key.NameSpace {
			ev.Unshifted = ' '
			if typing {
				text = " "
			}
		}
		return ev, text, nil
	}
	if utf8.RuneCountInString(rest) != 1 {
		return ev, "", fmt.Errorf("no key %q", k)
	}
	c := rest[0]
	ev.Name = key.Name(rest)
	text := rest
	if c >= 'A' && c <= 'Z' {
		ev.Unshifted = rune(c - 'A' + 'a')
		if ev.Modifiers&key.ModShift == 0 {
			text = string(rune(ev.Unshifted))
		}
	} else {
		ev.Unshifted = rune(c)
	}
	if !typing {
		text = ""
	}
	return ev, text, nil
}

// pressBarButton presses a window button of the bar: minimize, maximize
// or close, as a click on it does (barActions).
func (w *window) pressBarButton(id string) error {
	for _, p := range w.bar.placed {
		if p.Button.String() == id {
			w.barPerform(w.bar.button(p.Button).action)
			return nil
		}
	}
	return fmt.Errorf("the bar shows no button %q", id)
}

// driverClick is a click at a pixel of the session's window: on the bar,
// on a surface, or on the terminal.
func (w *window) driverClick(p pane, r driver.Request) error {
	x, y := r.X, r.Y
	if y < float64(p.top) {
		// A click on a window button does its action; the rest of the
		// bar moves the window, which a click alone does not do.
		for _, b := range w.bar.placed {
			if rectOf(b.Rect).Contains(x, y) && r.Button == driver.Left {
				w.barPerform(w.bar.button(b.Button).action)
			}
		}
		return nil
	}
	handled, term, err := p.click(x, y, r.Button, r.Clicks)
	if err != nil || handled || term == nil {
		return err
	}
	// The terminal: a press and its release, at the cell under the point
	// (pointerEvent), with a move there first, as a pointer comes.
	pos := w.terminalPos(p, term, x, y)
	button := map[string]pointer.Buttons{driver.Left: pointer.ButtonPrimary, driver.Middle: pointer.ButtonTertiary, driver.Right: pointer.ButtonSecondary}[r.Button]
	m := w.modes()
	at := time.Since(driverStart)
	w.terminalPointer(m, pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pos, Time: at})
	w.terminalPointer(m, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: pos, Buttons: button, Time: at})
	w.terminalPointer(m, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos, Time: at})
	return nil
}

// driverStart is the time from which the driver's pointer events count,
// as a compositor's count from its own start.
var driverStart = time.Now()

// terminalPos is the point (x, y) of the window in the terminal's own
// coordinates: from the cells' top left (drawTerminal).
func (w *window) terminalPos(p pane, term *placedAt, x, y float64) f32.Point {
	return f32.Pt(float32(x)-float32(term.rect.Min.X)-float32(w.sidePx), float32(y)-float32(p.top)-float32(term.rect.Min.Y))
}

// driverScroll turns the wheel at a pixel of the session's window: a
// List of a surface scrolls, and on the terminal the wheel's notches go
// where a wheel's go (wheel).
func (w *window) driverScroll(p pane, r driver.Request) error {
	if r.Y < float64(p.top) {
		return nil
	}
	term := p.scroll(r.X, r.Y, r.Steps)
	if term == nil {
		return nil
	}
	pos := w.terminalPos(p, term, r.X, r.Y)
	// sway gives 15 a notch [M: the harness's key log].
	steps := float32(r.Steps)
	w.terminalPointer(w.modes(), pointer.Event{
		Kind: pointer.Scroll, Source: pointer.Mouse, Position: pos, Time: time.Since(driverStart),
		Scroll: f32.Pt(0, 15*steps), ScrollSource: pointer.ScrollSourceWheel, ScrollSteps: f32.Pt(0, steps),
	})
	return nil
}

// hits is what the last frame placed under a point.
type hits struct {
	// top is the eye, Button or TextField under the point, in that
	// order, as Gio gives a press to the widget on top.
	top                     *placedAt
	list, surface, terminal *placedAt
	// trigger is the innermost trigger of a Modal under the point, and
	// scrim the scrim of an open Modal when the point is on it, off its
	// dialog.
	trigger, scrim *placedAt
}

// hitAt is what the last frame of p placed under the point (x, y) of the
// window.
func (p pane) hitAt(x, y float64) hits {
	var h hits
	rank := map[placedKind]int{placedEye: 3, placedButton: 2, placedCheck: 2, placedSlider: 2, placedChoice: 2, placedTab: 2, placedClose: 2, placedDay: 2, placedMonth: 2, placedSegment: 2, placedField: 1}
	for i := range p.d.lastPlaced {
		at := &p.d.lastPlaced[i]
		r := rectOf(at.rect.Add(image.Pt(0, p.top)))
		if !r.Contains(x, y) {
			continue
		}
		switch at.kind {
		case placedSurface:
			h.surface = at
		case placedList:
			h.list = at
		case placedTerminal:
			h.terminal = at
		case placedTrigger:
			// A trigger is placed after what it holds, so the first
			// one is the innermost.
			if h.trigger == nil {
				h.trigger = at
			}
		case placedScrim:
			// An open Modal's scrim draws after its surface's tree, over
			// it: what was placed before it is under it, and takes no
			// click, as Gio gives a press only to the area on top.
			h.top, h.list, h.trigger, h.scrim = nil, nil, nil, at
		case placedDialog:
			// The dialog is on the scrim: a click on it is not the
			// scrim's.
			h.scrim = nil
		case placedProgress:
			// A ProgressBar takes no press: a click on it is its
			// surface's, as Gio gives it, since the bar adds no area.
		default:
			if h.top == nil || rank[at.kind] > rank[h.top.kind] {
				h.top = at
			}
		}
	}
	return h
}

// click is a click at (x, y) on what p's last frame placed: on a surface
// it goes where a press there goes (renderer.surface): an eye shows or
// hides its field's text, a Button presses, a CheckBox toggles, a
// Slider takes the value at the point, an option of a ChoicePicker is
// chosen, a title of a Tabs makes its tab active, a TextField or a picker's filter takes the selection,
// a click on a Modal's trigger opens it too, a click on its scrim or its close button closes it, and a
// press on no Button, CheckBox, Slider or option
// gives the surface the focus. Only
// the left button presses a component, as Gio's Clickable takes only
// it. It says whether a surface or the layout took the click, else gives
// the terminal under the point, if any.
func (p pane) click(x, y float64, button string, clicks int) (bool, *placedAt, error) {
	h := p.hitAt(x, y)
	if h.top != nil && h.top.key.seq == uilayout.NoSurface && button == driver.Left {
		// A Button of the local layout does its local action.
		if n := nodeByKey(p.layoutRoot, h.top.key.key); n != nil {
			p.pressed(p.d, 0, n)
		}
		return true, nil, nil
	}
	if h.surface == nil {
		return false, h.terminal, nil
	}
	seq := h.surface.key.seq
	counted := p.d.focus.Press(seq)
	hit := false
	if h.top != nil && h.top.key.seq == seq && button == driver.Left {
		n := nodeByKey(p.d.drawn[seq].root, h.top.key.key)
		if n != nil {
			switch h.top.kind {
			case placedEye:
				p.d.toggleEye(seq, n)
				hit = true
			case placedButton:
				p.pressed(p.d, seq, n)
				hit = true
			case placedCheck:
				p.d.toggle(seq, n)
				hit = true
			case placedSlider:
				// A click is a press and a release in one place, so it
				// counts at once (ui.md §7).
				at := h.top.rect.Add(image.Pt(0, p.top))
				p.d.setNumber(seq, n, uiview.SliderAt(n, slideFrac(float32(x)-float32(at.Min.X), at.Dx(), h.top.ends)))
				hit = true
			case placedChoice:
				p.d.choose(seq, n, h.top.item)
				hit = true
			case placedTab:
				p.d.setTab(seq, n, h.top.item)
				hit = true
			case placedDay:
				p.d.pickDay(seq, n, h.top.item)
				hit = true
			case placedMonth:
				p.d.shiftMonth(seq, n, monthStep(h.top.item))
				hit = true
			case placedSegment:
				// A click on a part selects the field with the cursor
				// there, as the user's click does (datetime.go).
				p.d.setSelection(seq, p.d.parts(seq), uiview.Into(n, h.top.item))
			case placedClose:
				p.d.closeModal(seq, n)
				hit = true
			case placedField:
				// The press of the field's pointer handler: the caret
				// goes to the point, or a word or all is selected
				// (fieldPress).
				p.d.fieldPress(seq, n, p.inBox(h.top, x, y), clicks, false)
				// A click releases at once.
				if fc, ok := p.d.carets[h.top.key]; ok {
					fc.dragging = false
				}
			}
		}
	}
	if button == driver.Left {
		for _, at := range []*placedAt{h.scrim, h.trigger} {
			if at == nil || at.key.seq != seq {
				continue
			}
			if n := nodeByKey(p.d.drawn[seq].root, at.key.key); n != nil {
				if at.kind == placedScrim {
					p.d.closeModal(seq, n)
				} else {
					// After the press of a Button in the trigger, as
					// renderer.modal opens it.
					p.d.openModal(seq, n)
				}
				hit = true
			}
		}
	}
	if counted && !hit {
		p.take(seq)
	}
	return true, nil, nil
}

// inBox is the point (x, y) of the window in the box that at placed.
func (p pane) inBox(at *placedAt, x, y float64) f32.Point {
	o := at.rect.Min.Add(image.Pt(0, p.top))
	return f32.Pt(float32(x)-float32(o.X), float32(y)-float32(o.Y))
}

// drag presses at (x, y), moves to (toX, toY) and releases there, as a
// pointer drags: on a TextField, the press puts the caret and the drag
// selects the text to the end point (fieldPress, fieldDrag). A drag
// that starts on anything else is refused: only a field takes one yet.
func (p pane) drag(x, y, toX, toY float64) error {
	h := p.hitAt(x, y)
	if h.surface == nil || h.top == nil || h.top.kind != placedField || h.top.key.seq != h.surface.key.seq {
		return fmt.Errorf("no TextField at %v, %v: a drag starts on a TextField", x, y)
	}
	field := *h.top
	if _, _, err := p.click(x, y, driver.Left, 1); err != nil {
		return err
	}
	n := nodeByKey(p.d.drawn[field.key.seq].root, field.key.key)
	fc, ok := p.d.carets[field.key]
	if n == nil || !ok {
		return fmt.Errorf("the TextField at %v, %v went", x, y)
	}
	// The press is held, unlike a click's.
	fc.dragging = true
	p.d.fieldDrag(field.key.seq, n, p.inBox(&field, toX, toY), true)
	return nil
}

// scroll turns the wheel steps notches at (x, y): a List of a surface
// scrolls a row for each notch [D: Claude], the options of a
// ChoicePicker an option for each notch, and the text of a longText
// TextField a line for each notch. It gives the terminal under the point
// when no surface is there.
func (p pane) scroll(x, y float64, steps int) *placedAt {
	// A ChoicePicker's options and a longText field's text scroll before
	// the List that holds them, as the wheel scrolls the innermost place
	// that scrolls.
	for _, at := range p.d.lastPlaced {
		if !rectOf(at.rect.Add(image.Pt(0, p.top))).Contains(x, y) {
			continue
		}
		if at.kind == placedPicker && p.d.scrollChoices(at.key, steps) || at.kind == placedField && p.d.scrollLong(at.key, steps) {
			return nil
		}
	}
	h := p.hitAt(x, y)
	if h.list != nil {
		if l, ok := p.d.lists[h.list.key]; ok {
			l.List.ScrollBy(float32(steps))
		}
		return nil
	}
	if h.surface != nil {
		return nil
	}
	return h.terminal
}

// focus gives the surface r.Surface the keys, as a press on it off its
// Buttons does, and with an id or a node, puts the selection on that
// TextField, as a press on the field does.
func (p pane) focus(r driver.Request) error {
	seq := r.Surface
	if !p.d.focus.Press(seq) {
		return fmt.Errorf("surface %d does not show in window %s", seq, p.name)
	}
	if r.ID != "" || r.HasNode {
		n, eye, err := findNode(p.d.drawn[seq].root, r)
		if err != nil {
			return err
		}
		if n.Type != "TextField" && n.Type != "ChoicePicker" && n.Type != "DateTimeInput" || eye {
			return fmt.Errorf("%s is a %s: only a TextField, a ChoicePicker or a DateTimeInput takes the keys", a2ui.LogID(n.ID), n.Type)
		}
		if err := p.reachable(seq, p.d.drawn[seq].root, n); err != nil {
			return err
		}
		p.d.selectField(seq, n)
	}
	p.take(seq)
	return nil
}

// press presses the component that r names, as a click on it does
// (click). The component must have shown in the last frame: a user
// cannot press a row that its List scrolled out of view.
func (p pane) press(r driver.Request) error {
	seq := r.Surface
	root := p.layoutRoot
	if seq != uilayout.NoSurface {
		root = p.d.drawn[seq].root
	}
	if root == nil {
		return fmt.Errorf("surface %d does not show in window %s", seq, p.name)
	}
	n, eye, err := findNode(root, r)
	if err != nil {
		return err
	}
	if seq != uilayout.NoSurface {
		if err := p.reachable(seq, root, n); err != nil {
			return err
		}
	}
	kind := placedButton
	switch {
	case eye:
		kind = placedEye
	case n.Type == "TextField":
		kind = placedField
	case n.Type == "CheckBox":
		kind = placedCheck
	case n.Type == "Modal" && p.d.modalOpen(seq, n):
		// A press on an open Modal is a press on its close button.
		kind = placedClose
	case n.Type == "Modal":
		// A press on a closed Modal is a click on its trigger.
		kind = placedTrigger
	case n.Type != "Button":
		return fmt.Errorf("%s is a %s, which takes no press", a2ui.LogID(n.ID), n.Type)
	}
	if !slices.ContainsFunc(p.d.lastPlaced, func(at placedAt) bool {
		return at.kind == kind && at.key == nodeKey{seq, n.Key}
	}) {
		return fmt.Errorf("%s did not show in the last frame", a2ui.LogID(r.ID+strconv.FormatUint(r.Node, 10)))
	}
	switch kind {
	case placedEye:
		p.d.toggleEye(seq, n)
	case placedField:
		p.d.focus.Press(seq)
		p.d.selectField(seq, n)
		p.take(seq)
	case placedCheck:
		p.d.toggle(seq, n)
	case placedClose:
		p.d.closeModal(seq, n)
	case placedTrigger:
		p.d.openModal(seq, n)
	default:
		p.pressed(p.d, seq, n)
		// A Button in a Modal's trigger opens it too, as a click does.
		if seq != uilayout.NoSurface {
			if m := triggerOf(root, n); m != nil {
				p.d.openModal(seq, m)
			}
		}
	}
	return nil
}

// reachable says why the node n of the surface seq, whose tree is root,
// is under the scrim of an open Modal, where no user's press reaches it,
// or nil: n is the open Modal itself (its close button) or in its
// content, or no Modal is open.
func (p pane) reachable(seq uint64, root, n *uiview.Node) error {
	m := uiview.OpenModal(root, shownIn{p.d, seq})
	if m == nil || n == m || nodeByKey(m.Children[1], n.Key) == n {
		return nil
	}
	return fmt.Errorf("%s is under the scrim of the open Modal %s", a2ui.LogID(n.ID), a2ui.LogID(m.ID))
}

// triggerOf is the innermost Modal of root whose trigger holds n, or nil.
func triggerOf(root, n *uiview.Node) *uiview.Node {
	var found *uiview.Node
	var in func(x, m *uiview.Node)
	in = func(x, m *uiview.Node) {
		if x == n {
			found = m
			return
		}
		for i, c := range x.Children {
			switch {
			case x.Type == "Modal" && i == 0:
				in(c, x)
			default:
				in(c, m)
			}
		}
	}
	if root != nil {
		in(root, nil)
	}
	return found
}

// findNode is the node of root that r names: by its key, or by its id,
// which must name one node. An eye is named by its field's id and
// driver.EyeSuffix, and gives its field, which must be obscured, with
// eye true. An id may end in driver.EyeSuffix itself (B36): a component
// whose whole id is r.ID comes first, so such an id names that
// component, never an eye.
func findNode(root *uiview.Node, r driver.Request) (n *uiview.Node, eye bool, err error) {
	if r.HasNode {
		// AT-SPI names an eye by its field's node and driver.EyeSuffix
		// alone (internal/gui/atspi), so no id is in its model.
		if n := nodeByKey(root, r.Node); n != nil {
			return n, r.ID == driver.EyeSuffix, nil
		}
		return nil, false, fmt.Errorf("no node %d", r.Node)
	}
	byID := func(id string) []*uiview.Node {
		var found []*uiview.Node
		walk(root, func(n *uiview.Node) {
			if n.ID == id {
				found = append(found, n)
			}
		})
		return found
	}
	id := r.ID
	found := byID(id)
	if base, ok := strings.CutSuffix(r.ID, driver.EyeSuffix); ok && len(found) == 0 {
		id, eye, found = base, true, byID(base)
	}
	switch {
	case len(found) == 0:
		return nil, false, fmt.Errorf("no component %q", r.ID)
	case len(found) > 1:
		return nil, false, fmt.Errorf("%q names %d components: give its node", r.ID, len(found))
	case eye && (found[0].Type != "TextField" || found[0].Variant != "obscured"):
		return nil, false, fmt.Errorf("%s is not an obscured TextField: it has no eye", a2ui.LogID(id))
	}
	return found[0], eye, nil
}

// walk calls f with each node from n down, in order.
func walk(n *uiview.Node, f func(*uiview.Node)) {
	if n == nil {
		return
	}
	f(n)
	for _, c := range n.Children {
		walk(c, f)
	}
}

// nodeByKey is the node of root with the key, or nil.
func nodeByKey(root *uiview.Node, k uint64) *uiview.Node {
	var found *uiview.Node
	walk(root, func(n *uiview.Node) {
		if found == nil && n.Key == k {
			found = n
		}
	})
	return found
}

// The tree.

// treeOf is the session's window as the frame f drew it. Only its event
// loop calls it.
func (w *window) treeOf(f frameEnd) driver.Window {
	d := &w.uiDraw.uiWidgets
	p := w.pane()
	hd, facts, mark := w.header()
	w.mu.Lock()
	title, cols, rows, scrolled := w.named, w.cols, w.rows, w.history.Offset()
	app, program := w.status.mark.App, ""
	if w.grid != nil {
		program = w.grid.Title
	}
	w.mu.Unlock()
	if title == "" {
		title = "mosey"
	}
	t := driver.Window{
		Name: driver.MainWindow, Kind: "session", Title: title, Focused: w.focused,
		Focus: d.focus.At(), Size: driver.Size{W: f.size.X, H: f.size.Y},
	}
	bar := &driver.Bar{
		Hops: []driver.Hop{}, RootClaim: facts.RootClaim, Kind: hd.Kind.String(), Colour: hex(hd.Colour),
		Title: titlebar.Text(program), Dir: facts.Dir, Line: hd.Title, Subtitle: hd.Subtitle,
		Focus: d.focus.At() == uilayout.NoSurface, Height: w.bar.height,
	}
	if statusmark.IsApp(app) {
		bar.App = app
	}
	for _, h := range facts.Hops {
		bar.Hops = append(bar.Hops, hopOf(h))
	}
	if mark.Shows() {
		bar.Mark = mark.State.String()
	}
	for _, b := range w.bar.placed {
		r := rectOf(b.Rect)
		name := b.Button.String()
		bar.Buttons = append(bar.Buttons, driver.Component{
			ID: name, Kind: "WindowButton", Enabled: true, Rect: &r,
			Accessibility: &driver.Accessibility{Label: name},
		})
	}
	t.Bar = bar
	uf := w.uiSnapshot()
	for _, at := range d.lastPlaced {
		switch at.kind {
		case placedTerminal:
			term := &driver.Terminal{Rect: rectOf(at.rect.Add(image.Pt(0, p.top))), Cols: cols, Rows: rows, Side: w.sidePx, Scrolled: scrolled}
			term.Cell.W, term.Cell.H = w.cellW, w.cellH
			term.Screen = w.drawn.terminalScreen()
			t.Terminal = term
		case placedSurface:
			seq := at.key.seq
			s := d.drawn[seq].s
			if s == nil {
				continue
			}
			place := ""
			for name, ss := range uf.placement.Places {
				for _, x := range ss {
					if x.Seq == seq {
						place = name
					}
				}
			}
			r := rectOf(at.rect.Add(image.Pt(0, p.top)))
			facts := factsOf(uf.pathOf(s), s, uf.local(s), d.focus.At() == seq)
			t.Surfaces = append(t.Surfaces, p.surfaceOf(seq, s.Group, place, &r, facts, uf.th))
		}
	}
	if p.layoutRoot != nil {
		c := p.component(uilayout.NoSurface, p.layoutRoot)
		t.Layout = []driver.Component{c}
	}
	return t
}

// treeOf is a surface's own window as the frame f drew it. Only its event
// loop calls it.
func (sw *surfaceWin) treeOf(f frameEnd) driver.Window {
	p := sw.pane()
	t := driver.Window{
		Name: sw.name(), Kind: "surface", Title: sw.title, Focused: sw.focused,
		Focus: sw.wd.focus.At(), Size: driver.Size{W: f.size.X, H: f.size.Y},
	}
	if s := sw.wd.drawn[sw.seq].s; s != nil {
		r := driver.Rect{W: f.size.X, H: f.size.Y}
		t.Surfaces = []driver.Surface{p.surfaceOf(sw.seq, s.Group, "window", &r, sw.facts, sw.th)}
	}
	return t
}

// hopOf is a frame's hop for the driver's tree.
func hopOf(h frame.Hop) driver.Hop {
	return driver.Hop{Name: h.Name, Role: h.Role.String(), Claim: h.Claim}
}

// surfaceOf is the surface seq as the last frame of p drew it, with the
// theme th.
func (p pane) surfaceOf(seq uint64, group, place string, r *driver.Rect, facts frame.Facts, th *theme.Theme) driver.Surface {
	s := driver.Surface{
		ID: seq, Group: group, Place: place, Rect: r, Focus: p.d.focus.At() == seq,
		Frame: driver.Frame{
			Unknown: facts.Unknown, Label: facts.Label, Kind: facts.Kind.String(), Colour: hex(facts.Colour(th)),
			Off: facts.Off, Unreadable: facts.Unreadable, Spoken: facts.Spoken(),
		},
	}
	s.Frame.Hops = []driver.Hop{}
	for _, h := range facts.Hops {
		s.Frame.Hops = append(s.Frame.Hops, hopOf(h))
	}
	if root := p.d.drawn[seq].root; root != nil {
		c := p.component(seq, root)
		s.Root = &c
	}
	return s
}

// component is the node n of the surface seq as the driver shows it. An
// obscured TextField's value is its dots, also while its eye shows the
// text: the driver can type into it but never reads it back
// (docs/spec/driver.md §6).
func (p pane) component(seq uint64, n *uiview.Node) driver.Component {
	k := nodeKey{seq, n.Key}
	c := driver.Component{
		ID: n.ID, Node: n.Key, Kind: n.Type, Variant: n.Variant, Axis: n.Axis, Align: n.Align, Enabled: true,
		Selected: seq != uilayout.NoSurface && p.d.selected(seq, n.Key),
		Editing:  seq != uilayout.NoSurface && uiview.IsField(n) && p.d.typing(seq, n.Key),
	}
	label := ""
	switch n.Type {
	case "Text":
		c.Text, label = n.Text, n.Text
		c.Runs = driverRuns(n.Runs)
	case "Button":
		c.Text = labelText(n)
		c.Action, label = n.Action.Name, c.Text
		if n.File == uiview.FileEntry {
			// A file's row of a FileChooser is chosen or not.
			on := n.Checked
			c.Checked = &on
		}
	case "FileChooser":
		// Its directory, its mode and multiple, and its entries, each
		// with its path and whether it is chosen. Its parts are its
		// children: the directory's Text, the List of rows, the name
		// field and the confirm Button.
		c.Text, label = n.Directory, n.Directory
		c.Variant, c.Multiple = n.Variant, n.Multiple
		for _, o := range n.Options {
			c.Choices = append(c.Choices, driver.Choice{Label: o.Label, Value: o.Value, Chosen: o.Chosen})
		}
	case "Icon":
		c.Icon = n.Icon
		if n.Shape != nil {
			c.Icon = a2ui.IconSVGPath
		}
	case "Image":
		c.Text, label = n.Text, n.Text
		c.Fit = n.Fit
		if m := n.Image; m != nil {
			c.Image = &driver.Picture{Type: m.Type, Width: m.Width, Height: m.Height}
		}
	case "CheckBox":
		c.Text, label = n.Text, n.Text
		c.Checked = &n.Checked
	case "Slider":
		c.Text, label = n.Text, n.Text
		c.Slider = &driver.Range{Value: n.Number, Min: n.Min, Max: n.Max, Steps: n.Steps}
	case "ColorPicker":
		// Its value as it is, and whether it is no colour: the swatch
		// then has the error edge. Its parts are its children.
		c.Text, label = n.Text, n.Text
		_, ok := oklch.ParseHex(n.Value)
		c.Value, c.Invalid = n.Value, n.Value != "" && !ok
	case "ProgressBar":
		if n.Variant != "indeterminate" {
			v := n.Number
			c.Progress = &v
		}
	case "ChoicePicker":
		c.Text, label = n.Text, n.Text
		c.Variant, c.Style, c.Filter = n.Variant, n.Style, p.d.filters[k]
		for i, o := range n.Options {
			c.Choices = append(c.Choices, driver.Choice{Label: o.Label, Value: o.Value, Chosen: o.Chosen, Rect: p.choiceRect(k, i)})
		}
	case "Tabs":
		active := p.d.activeTab(seq, n)
		for i, t := range n.Titles {
			c.Tabs = append(c.Tabs, driver.Tab{Title: t, Active: i == active, Rect: p.itemRect(k, placedTab, i)})
		}
	case "Modal":
		open := seq != uilayout.NoSurface && p.d.modalOpen(seq, n)
		c.Open = &open
		if open {
			c.Dialog, c.Close = p.rectOf(k, placedDialog), p.rectOf(k, placedClose)
		}
	case "DateTimeInput":
		c.Text, label = n.Text, n.Text
		c.Value, c.Invalid = p.d.dateShown(seq, n)
		c.Date = p.dateField(seq, n)
	case "TextField":
		c.Text, label = n.Text, n.Text
		c.Placeholder = n.Placeholder
		c.Value, c.Invalid = p.d.fieldShown(seq, n)
		if n.Variant == "obscured" {
			c.Obscured, c.Revealed = true, p.d.revealed[k]
			c.Value = strings.Repeat(secret.Dot, utf8.RuneCountInString(n.Value))
		}
		anchor, at := p.d.caretAt(seq, n, utf8.RuneCountInString(c.Value))
		c.Caret = &at
		if anchor != at {
			c.Selection = &driver.Span{Start: min(anchor, at), End: max(anchor, at)}
		}
	}
	if label != "" {
		c.Accessibility = &driver.Accessibility{Label: label}
	}
	// The failed checks (ui.md §7): an input with one of severity error
	// is invalid, and a Button with one is disabled.
	for _, m := range n.Messages {
		c.Checks = append(c.Checks, driver.Check{Message: m.Text, Severity: m.Severity})
	}
	if n.Invalid {
		c.Invalid = true
		if n.Type == "Button" {
			c.Enabled = false
		}
	}
	if kind := fileRowKind(n); kind != "" {
		// A screen reader says what a row of a FileChooser is: its label
		// is the owner's, which need not say it.
		if c.Accessibility == nil {
			c.Accessibility = &driver.Accessibility{}
		}
		c.Accessibility.Description = kind
	}
	if a := n.Access; a != nil {
		// The owner's @accessibility (B36): its label replaces the name
		// that moseygui derives, and its description the one that
		// moseygui gives, as A2UI's label "conveys the purpose" of the
		// component. Empty ones leave moseygui's in place.
		if c.Accessibility == nil {
			c.Accessibility = &driver.Accessibility{}
		}
		if a.Label != "" {
			c.Accessibility.Label = a.Label
		}
		if a.Description != "" {
			c.Accessibility.Description = a.Description
		}
		if a.Live != "off" {
			c.Accessibility.Live = a.Live
		}
		c.Accessibility.Hidden = a.Hidden
	}
	c.Rect = p.rectOf(k, placedKindOf(n))
	for _, ch := range n.Children {
		c.Children = append(c.Children, p.component(seq, ch))
	}
	if c.Obscured {
		eye := driver.Component{
			ID: n.ID + driver.EyeSuffix, Node: n.Key, Kind: "Eye", Enabled: true, Revealed: c.Revealed,
			Icon: eyeIcon(false), Rect: p.rectOf(k, placedEye), Accessibility: &driver.Accessibility{Label: "show the text"},
		}
		if c.Revealed {
			eye.Icon, eye.Accessibility.Label = eyeIcon(true), "hide the text"
		}
		c.Children = append(c.Children, eye)
	}
	return c
}

// fileRowKind is what the row n of a FileChooser holds, "directory" or
// "file", or "" for every other node.
func fileRowKind(n *uiview.Node) string {
	switch n.File {
	case uiview.FileDir:
		return "directory"
	case uiview.FileEntry:
		return "file"
	}
	return ""
}

// dateField is the DateTimeInput n of the surface seq as the driver
// shows it: its segments, the cursor, its bounds, and the month that its
// grid shows, with each day and where the last frame drew it.
func (p pane) dateField(seq uint64, n *uiview.Node) *driver.DateField {
	k := nodeKey{seq, n.Key}
	f := &driver.DateField{Parts: []string{}, Min: n.Earliest, Max: n.Latest}
	for _, s := range uiview.Segments(n) {
		f.Parts = append(f.Parts, s.Name())
	}
	if segs := uiview.Segments(n); len(segs) > 0 {
		f.Part = segs[p.d.cursor(seq, n)].Name()
	}
	if !n.HasDate {
		return f
	}
	dr, _ := p.d.dateDraft(seq, n)
	today := p.d.today()
	y, m := uiview.DateMonth(dr, today)
	f.Month = fmt.Sprintf("%04d-%02d", y, m)
	for day := 1; day <= datetime.DaysIn(y, m); day++ {
		f.Days = append(f.Days, driver.Day{Day: day, Chosen: uiview.DateChosen(dr, y, m, day),
			Today:   today.Year == y && today.Month == m && today.Day == day,
			Enabled: uiview.DateAllowed(n, y, m, day), Rect: p.itemRect(k, placedDay, day)})
	}
	f.Prev, f.Next = p.itemRect(k, placedMonth, datePrev), p.itemRect(k, placedMonth, dateNext)
	return f
}

// placedKindOf is the kind of placedAt that a node of n's type has, or
// placedSurface for a type that places none.
func placedKindOf(n *uiview.Node) placedKind {
	switch n.Type {
	case "Button":
		return placedButton
	case "TextField":
		return placedField
	case "CheckBox":
		return placedCheck
	case "Slider":
		return placedSlider
	case "ChoicePicker":
		return placedPicker
	case "DateTimeInput":
		return placedField
	case "Tabs":
		return placedTabs
	case "Modal":
		return placedTrigger
	case "ProgressBar":
		return placedProgress
	case "List":
		return placedList
	case "Terminal":
		return placedTerminal
	}
	return placedSurface
}

// rectOf is where the last frame of p placed the node k as kind, in the
// window's pixels, or nil.
// choiceRect is where the last frame drew the option i of the
// ChoicePicker k, or nil.
func (p pane) choiceRect(k nodeKey, i int) *driver.Rect {
	return p.itemRect(k, placedChoice, i)
}

// itemRect is where the last frame drew the item i of the node k as
// kind, an option of a ChoicePicker or a title of a Tabs, or nil.
func (p pane) itemRect(k nodeKey, kind placedKind, i int) *driver.Rect {
	for _, at := range p.d.lastPlaced {
		if at.kind == kind && at.key == k && at.item == i {
			r := rectOf(at.rect.Add(image.Pt(0, p.top)))
			return &r
		}
	}
	return nil
}

func (p pane) rectOf(k nodeKey, kind placedKind) *driver.Rect {
	if kind == placedSurface || kind == placedTerminal {
		return nil
	}
	for _, at := range p.d.lastPlaced {
		if at.kind == kind && at.key == k {
			r := rectOf(at.rect.Add(image.Pt(0, p.top)))
			return &r
		}
	}
	return nil
}

// labelText is the text of a Button's label: its Texts, in order.
func labelText(n *uiview.Node) string {
	var parts []string
	walk(n, func(x *uiview.Node) {
		if x != n && x.Type == "Text" && x.Text != "" {
			parts = append(parts, x.Text)
		}
	})
	return strings.Join(parts, " ")
}

func rectOf(r image.Rectangle) driver.Rect {
	return driver.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}
}

// driverRuns is a Text's runs as the driver shows them, or nil when no
// run has a mark: then the Text's text says all (driver.md §5).
func driverRuns(runs []markdown.Run) []driver.Run {
	if !slices.ContainsFunc(runs, func(r markdown.Run) bool { return r.Style != 0 }) {
		return nil
	}
	out := make([]driver.Run, len(runs))
	for i, r := range runs {
		out[i] = driver.Run{Text: r.Text, Bold: r.Style&markdown.Bold != 0, Italic: r.Style&markdown.Italic != 0, Code: r.Style&markdown.Code != 0}
	}
	return out
}
