package main

import (
	"fmt"
	"image/color"
	"log"
	"slices"
	"sync/atomic"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/app"
	"github.com/danielbodart/mosey/internal/client"
	"github.com/danielbodart/mosey/internal/gui/checks"
	"github.com/danielbodart/mosey/internal/gui/consent"
	"github.com/danielbodart/mosey/internal/gui/fieldedit"
	"github.com/danielbodart/mosey/internal/gui/filewatch"
	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/guienv"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	"github.com/danielbodart/mosey/internal/gui/images"
	uilayout "github.com/danielbodart/mosey/internal/gui/layout"
	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/gui/passphrase"
	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// The window draws the local layout and the surfaces of the session's UI
// state in it (docs/spec/ui.md §7, §11, §13). This file is the window's
// side: the client.SurfacePainter, the layout, where each surface goes
// and the key log of it. render.go draws, and swindow.go is a surface's
// own window in separate mode.

var (
	_ app.SurfaceFrontend   = (*window)(nil)
	_ client.SurfacePainter = (*window)(nil)
)

// maxPresses is how many presses wait for the client in the window's
// channel [choice: far more than a user clicks while the server
// acknowledges]. The event loop never waits on the client, so a press
// past it is dropped and logged (pressed).
const maxPresses = 64

// uiShared is the UI's part of the window that the session's goroutine,
// the event loop and the surfaces' windows share, under w.mu.
type uiShared struct {
	// lay is the local layout (ui.md §11): the file's, or the built-in
	// one for the mode.
	lay *uilayout.Layout
	// layoutErr is why the layout file was refused, or "": the white bar
	// shows it until the file is good again (ui.md §11).
	layoutErr string
	// barLogged is the white bar's text that the key log showed last.
	barLogged string
	// theme is the theme that shows (ui.md §7.2): the file's, or the
	// built-in one. A Theme never changes in place, and a frame reads it
	// with no lock (window.th).
	theme atomic.Pointer[theme.Theme]
	// themeErr is why the theme file was refused, or "": the white bar
	// shows it until the file is good again (ui.md §7.2).
	themeErr string
	// surfaces is the newest UI state that the client gave (Surfaces).
	surfaces *a2ui.Surfaces
	// hostsList is the hosts list, a local surface that -list shows
	// (window.ShowHosts, loadHosts), or nil. listOnly says that the
	// process shows it with no session, and hostsClosed closes when the
	// user closes its window (surfaceWin.ended).
	hostsList   *a2ui.Surface
	listOnly    bool
	hostsClosed chan struct{}
	// consent is the copy question that shows, or nil, questions how
	// many were asked, which gives each its seq, and asksEnded that no
	// question shows again (consent.go, ui.md §7.4).
	consent   *consent.Question
	questions int
	asksEnded bool
	// pass is the passphrase question that shows, or nil, and passes how
	// many were asked, which gives each its seq (passphrase.go, ui.md
	// §7.5). It shares askMu with consent, so one of them shows at most.
	pass   *passphrase.Question
	passes int
	// lists is each sessions list that is open or opening, in the order
	// that they were opened, and listsOpened how many were ever opened,
	// which gives each its seq (sessions.go, ui.md §7.1).
	lists       []*sessionsList
	listsOpened int
	// base is the layer of the session that the user started: its
	// connection is the one whose UI state shows, so its path names the
	// server in every frame (ui.md §8).
	base *layer
	// faces is the font, for the surfaces' windows: each window has its
	// own text.Shaper, because a Shaper is for one goroutine.
	faces []font.FontFace
	// wins is each surface's own window in separate mode, by seq
	// (swindow.go). hidden is each surface whose window the user closed:
	// it stays hidden until its owner deletes it, or creates it again,
	// which gives a new seq (ui.md §11).
	wins   map[uint64]*surfaceWin
	hidden map[uint64]bool
}

// uiWidgets is the widget state of the surfaces that one native window
// draws. Each window's event loop has its own, and only it uses it.
type uiWidgets struct {
	// clicks and lists are each Button's and List's widget state, by
	// surface and node key. used marks those this frame drew, so the
	// state of a node that went is dropped at the end of the frame.
	clicks map[nodeKey]*widget.Clickable
	lists  map[nodeKey]*widget.List
	used   map[nodeKey]bool
	// edits is this window's copy of the data model of each surface in
	// which the user typed, by seq, while it shows (fields.go, ui.md
	// §7). revealed marks each obscured TextField whose eye shows its
	// text, and eyes is each eye's widget state (render.go, ui.md §5.6).
	edits map[uint64]*surfaceEdits
	// slides is each Slider's drag (controls.go), and trackWidth the
	// width of its track in the last frame, in pixels.
	slides     map[nodeKey]*slideState
	trackWidth map[nodeKey]int
	// sliding is how many indeterminate ProgressBars the last frame
	// showed, as the key log said it last (progress.go).
	sliding int
	// filters is the text of each filterable ChoicePicker's filter, and
	// choiceClicks the widget state of each of its options
	// (controls.go). The filter is the renderer's own state: it goes to
	// no one (§4.1 of docs/plans/base-catalog-and-themes.md).
	filters      map[nodeKey]string
	choiceClicks map[choiceKey]*widget.Clickable
	// colours is the OKLCH value that the user made last on each
	// ColorPicker (colour.go), and drafts the text of each ColorPicker's
	// hex field and each FileChooser's name field while the user types
	// it (drafts.go). Both are the renderer's own state: they go to no
	// one.
	colours map[nodeKey]oklch.OKLCH
	drafts  fieldedit.Drafts[nodeKey]
	// choiceScrolls is the scroll of each ChoicePicker's options
	// (controls.go).
	choiceScrolls map[nodeKey]*choiceScroll
	// longScrolls is the scroll of each longText TextField's text
	// (longtext.go).
	longScrolls map[nodeKey]*longScroll
	// carets is each TextField's caret state (caret.go), and fieldClip
	// the clipboard work that a field's keys left for the frame.
	carets    map[nodeKey]*fieldCaret
	fieldClip fieldClip
	// tabs is the active tab of each Tabs that the user changed, and
	// tabClicks the widget state of each of its titles (tabs.go). The
	// active tab is the renderer's own state: it goes to no one (§4.1 of
	// docs/plans/base-catalog-and-themes.md).
	tabs      map[nodeKey]int
	tabClicks map[choiceKey]*widget.Clickable
	// modals holds each open Modal, with the selection that its surface
	// had before it opened, and modalClicks the widget state of each
	// part of a Modal (modal.go). Whether a Modal is open is the
	// renderer's own state: it goes to no one (B6).
	modals      map[nodeKey]uiview.Selection
	modalClicks map[choiceKey]*widget.Clickable
	revealed    map[nodeKey]bool
	eyes        map[nodeKey]*widget.Clickable
	// tags is each surface's press tag: the surface takes the presses in
	// all of its area, for the focus (render.go).
	// tagged marks those this frame drew.
	tags   map[uint64]*int
	tagged map[uint64]bool
	// buttons is where the key log said each Button is, so it logs each
	// move once.
	buttons map[nodeKey]string
	// trees is each shown surface's tree (tree), by the window's copy of
	// the surface (localOf). A surface is never changed in place
	// (client.SurfacePainter), so its tree is built once, and again only
	// after the user types, not in every frame: a surface near
	// view.MaxNodes takes milliseconds to build. builtNow marks those
	// this frame drew; the others go at the end of the frame.
	trees    map[*a2ui.Surface]*uiview.Node
	builtNow map[*a2ui.Surface]bool
	// calls is each shown surface's cache of what its calls compile, by
	// seq (internal/gui/checks): a regex pattern compiles once for the
	// surface, not once for each tree. It goes with the surface.
	calls map[uint64]*checks.Cache
	// pictures is each Image's picture as Gio draws it, decoded once
	// (picture.go). Its own bounds hold it, so it needs no sweep.
	pictures images.Cache[paint.ImageOp]
	// drawn is each shown surface as the last frame drew it, by seq, and
	// what tree logged of its bindings. A key resolves its action from
	// it, so from the data that the user sees (routeKey). It is keyed by
	// seq, not by the surface, because each update gives a new surface:
	// a dropped binding is logged once for each surface and layout
	// (ui.md §12), not again at each update of the surface's data.
	// drawnNow marks those this frame drew.
	drawn    map[uint64]drawnSurface
	drawnNow map[uint64]bool
	// focus is the keyboard focus in the window (ui.md §12). logged is
	// the focus that the key log showed last.
	focus  uilayout.Focus
	logged uint64
	// sel is each shown surface's keyboard selection (selection.go), by
	// seq, and selMoved marks the surfaces whose selection a key moved,
	// so that their List scrolls to it in the next frame.
	sel      map[uint64]uiview.Selection
	selMoved map[uint64]bool
	// typingKey is, by seq, the key of the node that the keys type into
	// (view.Typing), or 0, as of the selection and the parts that set it
	// last: a field in a List's row takes the keys only after Enter or
	// Tab (B35), so its mark and its caret follow this, not sel alone.
	typingKey map[uint64]uint64
	// ringNow is the surface that this frame drew the focus ring on, or
	// 0, and ringLogged the one that the key log showed last, so the
	// harness takes its screenshot once the ring shows.
	ringNow, ringLogged uint64
	// lastPlaced is what the last frame placed (endFrame), and
	// layoutRoot the local layout's tree that it drew: the driver's
	// presses and tree read them (driver.go).
	lastPlaced []placedAt
	layoutRoot *uiview.Node
	// zone is the local time zone that main read (userenv.Host.Zone):
	// a DateTimeInput's today is in it (datetime.go). dateClicks is the
	// widget state of each day and arrow of a DateTimeInput's grid.
	zone       *time.Location
	dateClicks map[choiceKey]*widget.Clickable
	// locale is the user's locale that main read (guienv.Env.Locale):
	// the surfaces' calls evaluate in it (internal/gui/checks).
	locale userenv.Locale
}

func newUIWidgets(zone *time.Location, locale userenv.Locale) uiWidgets {
	return uiWidgets{
		zone:          zone,
		locale:        locale,
		dateClicks:    map[choiceKey]*widget.Clickable{},
		clicks:        map[nodeKey]*widget.Clickable{},
		slides:        map[nodeKey]*slideState{},
		filters:       map[nodeKey]string{},
		colours:       map[nodeKey]oklch.OKLCH{},
		choiceClicks:  map[choiceKey]*widget.Clickable{},
		choiceScrolls: map[nodeKey]*choiceScroll{},
		longScrolls:   map[nodeKey]*longScroll{},
		carets:        map[nodeKey]*fieldCaret{},
		tabs:          map[nodeKey]int{},
		tabClicks:     map[choiceKey]*widget.Clickable{},
		modals:        map[nodeKey]uiview.Selection{},
		modalClicks:   map[choiceKey]*widget.Clickable{},
		trackWidth:    map[nodeKey]int{},
		lists:         map[nodeKey]*widget.List{},
		edits:         map[uint64]*surfaceEdits{},
		revealed:      map[nodeKey]bool{},
		eyes:          map[nodeKey]*widget.Clickable{},
		used:          map[nodeKey]bool{},
		tags:          map[uint64]*int{},
		tagged:        map[uint64]bool{},
		buttons:       map[nodeKey]string{},
		trees:         map[*a2ui.Surface]*uiview.Node{},
		builtNow:      map[*a2ui.Surface]bool{},
		calls:         map[uint64]*checks.Cache{},
		drawn:         map[uint64]drawnSurface{},
		drawnNow:      map[uint64]bool{},
		sel:           map[uint64]uiview.Selection{},
		selMoved:      map[uint64]bool{},
		typingKey:     map[uint64]uint64{},
	}
}

// drawnSurface is one surface as the last frame drew it (uiWidgets.drawn).
type drawnSurface struct {
	// s is the owner's surface, and root the tree that the frame drew
	// from the window's copy of it (localOf). obscured says that the tree
	// has an obscured TextField, so each press of it is marked (pressOf).
	s        *a2ui.Surface
	root     *uiview.Node
	obscured bool
	// lay is the layout that the bindings of s were checked against
	// last, and keyLog is what that check logged.
	lay    *uilayout.Layout
	keyLog []string
}

// drawnSurface is the surface seq that the last frame drew, as the
// window's copy holds it now, with what the user typed since (localOf),
// or nil. A key resolves its action from it, so from what the user sees.
func (d *uiWidgets) drawnSurface(seq uint64) *a2ui.Surface {
	s := d.drawn[seq].s
	if s == nil {
		return nil
	}
	return d.localOf(s)
}

// uiDraw is the UI's part of the session's window that only its event
// loop uses, but for its channel of presses.
type uiDraw struct {
	uiWidgets
	// shown is each surface that the key log said shows in a place, with
	// what it said of its frame, so it logs each change once.
	shown map[uint64]string
	// presses is the channel that Actions gives the client. The surfaces'
	// own windows send on it too.
	presses chan a2ui.ActionEvent
}

// nodeKey is one node of one surface: the local layout is seq 0, which
// proto never gives (ui.md §4.1).
type nodeKey struct{ seq, key uint64 }

func newUIDraw(zone *time.Location, locale userenv.Locale) uiDraw {
	return uiDraw{
		uiWidgets: newUIWidgets(zone, locale),
		shown:     map[uint64]string{},
		presses:   make(chan a2ui.ActionEvent, maxPresses),
	}
}

// tree is s's tree, built when s first shows. The rows past
// view.MaxNodes do not show, and the log says so once (ui.md §7.3). It
// also logs each binding of s that lay uses, which s cannot have: the
// keys drop it (uilayout.Route), and each binding that no press gives.
// The check is when the surface is drawn, because the layout can change
// (ui.md §12). It logs once for each surface and layout: again when the
// layout or the logged bindings change, not at each update of the data.
func (d *uiWidgets) tree(s *a2ui.Surface, lay *uilayout.Layout) *uiview.Node {
	d.drawnNow[s.Seq] = true
	prev := d.drawn[s.Seq]
	cur := drawnSurface{s: s, lay: lay, keyLog: prev.keyLog}
	if lay != nil && (prev.s != s || prev.lay != lay) {
		cur.keyLog = keyLog(s, lay)
		if prev.lay != lay || !slices.Equal(cur.keyLog, prev.keyLog) {
			for _, line := range cur.keyLog {
				uilogf("%s", line)
			}
		}
	}
	// The tree is built from the window's copy of the data model, with
	// what the user typed (fields.go): a new copy after each edit.
	local := d.localOf(s)
	d.builtNow[local] = true
	root, ok := d.trees[local]
	if !ok {
		cache := d.calls[s.Seq]
		if cache == nil {
			cache = checks.NewCache()
			d.calls[s.Seq] = cache
		}
		var full, spent bool
		root, full, spent = uiview.BuildCached(local, false, cache, d.locale)
		if !full {
			uilogf("surface id=%d cut at %d nodes", s.Seq, uiview.MaxNodes)
		}
		if spent {
			uilogf("surface id=%d calls past their bounds: those values are null", s.Seq)
		}
		d.trees[local] = root
	}
	d.keepColours(s.Seq, root)
	cur.root, cur.obscured = root, obscured(root)
	d.drawn[s.Seq] = cur
	return root
}

// keyLog is what the log says of the bindings of s under lay, a line
// for each: a binding of a key that the layout uses, which the keys
// drop, and a binding that no press gives (uilayout.Reachable).
func keyLog(s *a2ui.Surface, lay *uilayout.Layout) []string {
	var lines []string
	_, dropped := lay.SurfaceKeys(s)
	for _, k := range dropped {
		lines = append(lines, fmt.Sprintf("surface key binding id=%d key=%s dropped: the layout uses it", s.Seq, k))
	}
	for _, k := range s.Keys {
		if !uilayout.Reachable(k.Key) {
			lines = append(lines, fmt.Sprintf("surface key binding id=%d key=%s never acts: no press gives it", s.Seq, k.Key))
		}
	}
	return lines
}

// tag is the surface seq's press tag.
func (d *uiWidgets) tag(seq uint64) *int {
	d.tagged[seq] = true
	t, ok := d.tags[seq]
	if !ok {
		t = new(int)
		d.tags[seq] = t
	}
	return t
}

// endFrame ends a frame that drew placed: it tells the focus which
// surfaces were drawn, so that the presses of the next frame are judged
// by what the user saw (uilayout.Focus), logs the focus and the buttons,
// and drops the widget state of what went. window names the window in
// the key log: "main", or the seq of a surface's own window.
func (d *uiWidgets) endFrame(gtx layout.Context, placed []placedAt, window string) {
	for _, p := range placed {
		if p.kind == placedSurface {
			d.focus.Show(p.key.seq)
		}
	}
	// The driver finds what a click hits by where this frame drew it,
	// as Gio routes a press by the frame that the user saw (driver.go).
	d.lastPlaced = placed
	if d.focus.EndFrame() {
		// The surface with the focus went: the next frame draws the
		// terminal's frame at full strength again (drawBar).
		gtx.Execute(op.InvalidateCmd{})
	}
	d.logFocus(window)
	if d.ringNow != d.ringLogged {
		d.ringLogged = d.ringNow
		keylogf("surface ring id=%d window=%s", d.ringNow, window)
	}
	d.ringNow = 0
	d.logSurfaceButtons(placed)
	dropUnused(d.clicks, d.used)
	dropUnused(d.slides, d.used)
	dropUnused(d.trackWidth, d.used)
	dropUnused(d.filters, d.used)
	dropUnused(d.colours, d.used)
	d.drafts.Keep(func(k nodeKey) bool { return d.used[k] })
	dropUnused(d.choiceScrolls, d.used)
	dropUnused(d.longScrolls, d.used)
	dropUnused(d.carets, d.used)
	for k := range d.choiceClicks {
		if !d.used[k.node] {
			delete(d.choiceClicks, k)
		}
	}
	dropUnused(d.tabs, d.used)
	for k := range d.tabClicks {
		if !d.used[k.node] {
			delete(d.tabClicks, k)
		}
	}
	for k := range d.dateClicks {
		if !d.used[k.node] {
			delete(d.dateClicks, k)
		}
	}
	dropUnused(d.modals, d.used)
	for k := range d.modalClicks {
		if !d.used[k.node] {
			delete(d.modalClicks, k)
		}
	}
	dropUnused(d.lists, d.used)
	dropUnused(d.eyes, d.used)
	dropUnused(d.revealed, d.used)
	d.wipeEdits(false)
	clear(d.used)
	dropUnused(d.tags, d.tagged)
	clear(d.tagged)
	dropUnused(d.trees, d.builtNow)
	dropUnused(d.drawn, d.drawnNow)
	dropUnused(d.calls, d.drawnNow)
	dropUnused(d.sel, d.drawnNow)
	dropUnused(d.selMoved, d.drawnNow)
	dropUnused(d.typingKey, d.drawnNow)
	clear(d.drawnNow)
	clear(d.builtNow)
}

// dropUnused deletes each entry of m that used does not mark.
func dropUnused[K comparable, V any](m map[K]V, used map[K]bool) {
	for k := range m {
		if !used[k] {
			delete(m, k)
		}
	}
}

// logFocus writes the focus to the key log when it changed: the seq of
// the surface with the keys, or 0 for none (the terminal, in a session's
// window). The harness reads it (scripts/gui-smoke.sh, ui.md §16).
func (d *uiWidgets) logFocus(window string) {
	if at := d.focus.At(); at != d.logged {
		d.logged = at
		keylogf("surface focus id=%d window=%s", at, window)
	}
}

// uilogf logs what ui.md says is logged: a refused or ignored press, a
// cut surface, an ignored frame off, a dropped key. It is a key log line
// too, which the harness reads.
func uilogf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	keylogf("%s", line)
	log.Printf("moseygui: %s", line)
}

// loadLayout is the local layout from the layout file under configDir,
// or the built-in one when there is no file (ui.md §11). A refused file
// gives keep, the layout that shows (at start, the built-in one), and
// the error, which the white bar shows and the log has.
func loadLayout(configDir string, keep *uilayout.Layout) (*uilayout.Layout, string) {
	l, err := uilayout.Load(configDir)
	if err != nil {
		uilogf("layout refused: %v", err)
		return keep, err.Error()
	}
	keylogf("layout mode=%s", l.Mode)
	return l, ""
}

// watchFiles watches the layout file and the theme file, and applies
// each change at once (ui.md §11, §7.2). It reads the files once after
// the watch starts, so a change since newWindow's read is not lost. With
// no watch (another platform, or no config directory) the files are read
// only at start.
func (w *window) watchFiles() {
	p := uilayout.Path(w.env.Dirs.Config)
	if p == "" {
		return
	}
	fw, err := filewatch.Watch(p, theme.Path(w.env.Dirs.Config))
	if err != nil {
		log.Printf("moseygui: %v; the layout and theme files are read only at start", err)
		return
	}
	go func() {
		w.reloadLayout()
		w.reloadTheme()
		// After the first read, so the harness's count of layout lines
		// from here on counts only the files' changes (gui-smoke.sh).
		keylogf("layout watched")
		for range fw.C {
			// The watch does not say which file changed. A theme that
			// is the same draws nothing new (reloadTheme).
			w.reloadLayout()
			w.reloadTheme()
		}
		// Nothing closes the watch while the window lives, so C closed
		// because the kernel's watch failed (filewatch.Watcher.C).
		log.Printf("moseygui: the watch of %s ended; the layout and theme files are read again only at the next start", p)
	}()
}

// loadTheme is the theme from the theme file under configDir, or the
// built-in one when there is no file (ui.md §7.2). A refused file gives
// keep, the theme that shows (at start, the built-in one), and the error,
// which the white bar shows and the log has.
func loadTheme(configDir string, keep *theme.Theme) (*theme.Theme, string) {
	t, err := theme.Load(configDir)
	if err != nil {
		uilogf("theme refused: %v", err)
		return keep, err.Error()
	}
	return t, ""
}

// reloadTheme reads the theme file again, and shows what it gives: a new
// theme in each window, or the theme that shows with the error in the
// white bar. Only the watch's goroutine calls it, so two reads never
// race. The colours that the client reported to the server (Colors) stay
// those of the start (ui.md §7.2).
func (w *window) reloadTheme() {
	keep := w.th()
	w.mu.Lock()
	was := w.ui.themeErr
	w.mu.Unlock()
	t, refused := loadTheme(w.env.Dirs.Config, keep)
	// Each read of a good file gives a new Theme; one equal to the one
	// that shows draws nothing new.
	same := *t == *keep
	if same && refused == was {
		return
	}
	w.mu.Lock()
	if !same {
		w.ui.theme.Store(t)
	}
	w.ui.themeErr = refused
	wins := make([]*surfaceWin, 0, len(w.ui.wins))
	for _, sw := range w.ui.wins {
		wins = append(wins, sw)
	}
	w.mu.Unlock()
	if !same {
		// The harness waits for this line (gui-smoke.sh).
		keylogf("theme primary=%s", hex(t.Primary))
	}
	if w.w != nil {
		w.w.Invalidate()
	}
	for _, sw := range wins {
		sw.w.Invalidate()
	}
}

// th is the theme that shows (ui.md §7.2). A frame takes it once, so it
// draws with one theme.
func (w *window) th() *theme.Theme { return w.ui.theme.Load() }

// reloadLayout reads the layout file again, and shows what it gives: a
// new layout, with the surfaces' windows that it asks for (a new mode or
// new places), or the layout that shows with the error in the white bar.
// Only the watch's goroutine calls it, so two reads never race.
func (w *window) reloadLayout() {
	w.mu.Lock()
	keep, was := w.ui.lay, w.ui.layoutErr
	w.mu.Unlock()
	l, refused := loadLayout(w.env.Dirs.Config, keep)
	w.mu.Lock()
	w.ui.lay, w.ui.layoutErr = l, refused
	var wins []*surfaceWin
	if l != keep {
		wins = w.syncWindows()
	}
	w.mu.Unlock()
	if l == keep && refused == was {
		return
	}
	if w.w != nil {
		w.w.Invalidate()
	}
	for _, sw := range wins {
		sw.w.Invalidate()
	}
}

// SurfacePainter is the window: it draws the surfaces, so the client
// offers the channel type ui (ui.md §9, G20 (10)).
func (w *window) SurfacePainter() client.SurfacePainter { return w }

// Surfaces takes the newest UI state (client.SurfacePainter). s is never
// changed in place, so the window keeps it. The surfaces' own windows
// open and close here, not in a frame of the session's window: a hidden
// window may get no frames.
func (w *window) Surfaces(s *a2ui.Surfaces) {
	w.mu.Lock()
	w.ui.surfaces = s
	wins := w.syncWindows()
	w.mu.Unlock()
	if w.w != nil {
		w.w.Invalidate()
	}
	for _, sw := range wins {
		sw.w.Invalidate()
	}
}

// Actions is the presses (client.SurfacePainter).
func (w *window) Actions() <-chan a2ui.ActionEvent { return w.uiDraw.presses }

// uiFrame is what one frame draws the layout from, taken under w.mu once.
type uiFrame struct {
	// th is the theme of the frame (ui.md §7.2).
	th        *theme.Theme
	lay       *uilayout.Layout
	placement uilayout.Placement
	path      frame.Path
	// hosts is the hosts list (uiShared.hostsList), and consent the copy
	// question, so that factsOf knows them by their pointers: a seq can
	// come from the wire.
	hosts, consent *a2ui.Surface
	// lists is the path of each sessions list, by its pointer: its frame
	// takes its own connection's path, not the session's (ui.md §3.7).
	lists map[*a2ui.Surface]frame.Path
}

// local says whether s is a surface that moseygui made itself: the
// hosts list or the copy question. Its frame is this machine's.
func (f *uiFrame) local(s *a2ui.Surface) bool {
	return s != nil && (s == f.hosts || s == f.consent)
}

// pathOf is the path of the connection that s came on.
func (f *uiFrame) pathOf(s *a2ui.Surface) frame.Path {
	if p, ok := f.lists[s]; ok {
		return p
	}
	return f.path
}

// uiSnapshot is the layout, where each surface goes, and the client's
// path to the server, for this frame.
func (w *window) uiSnapshot() uiFrame {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := uiFrame{lay: w.ui.lay, placement: w.placement(), path: w.uiPath(), th: w.th(), hosts: w.ui.hostsList,
		consent: w.consentSurface(), lists: map[*a2ui.Surface]frame.Path{}}
	for _, l := range w.ui.lists {
		if l.surface != nil {
			f.lists[l.surface] = l.path
		}
	}
	return f
}

// placement is where each surface of the newest UI state goes. The
// caller holds w.mu.
func (w *window) placement() uilayout.Placement {
	if w.ui.listOnly {
		// -list has no session window to place a surface in, so each
		// surface gets a window of its own, as in separate mode [D:
		// Claude, 2026-12-16, Dan's standing call: the one place that
		// exists with no session window].
		return separateLayout.Place(w.shownSurfaces)
	}
	return w.ui.lay.Place(w.shownSurfaces)
}

// separateLayout is the built-in layout of separate mode, which places
// the surfaces of -list.
var separateLayout = uilayout.Builtin(uilayout.Separate)

// shownSurfaces gives the surfaces of the newest UI state in the order
// of seq, then the hosts list (ui.md §7.1). The hosts list is placed as
// any group is: where the layout places `machines`, else in the default
// place, which in separate mode is a window of its own. A moseygui
// process has one session window, so it has at most one hosts window.
// The caller holds w.mu.
func (w *window) shownSurfaces(yield func(*a2ui.Surface) bool) {
	if s := w.ui.surfaces; s != nil {
		for x := range s.All() {
			// proto never gives the hosts list's seq (hosts.Seq), a
			// sessions list's, a copy question's or a passphrase
			// question's, so a surface with one is not shown: the local
			// one has the key.
			if x.Seq >= passSeqBottom {
				continue
			}
			if !yield(x) {
				return
			}
		}
	}
	if h := w.ui.hostsList; h != nil {
		if !yield(h) {
			return
		}
	}
	// The copy question, placed as any group is (ui.md §7.4).
	if c := w.consentSurface(); c != nil {
		if !yield(c) {
			return
		}
	}
	// Each open sessions list, in the order that they were opened
	// (ui.md §7.1).
	for _, l := range w.ui.lists {
		if l.surface != nil && !yield(l.surface) {
			return
		}
	}
}

// maxResolveLogs is how many names that do not resolve the log names
// at each start of -list [choice: enough to see why, and a config that
// every name fails on does not fill the log].
const maxResolveLogs = 8

// loadHosts is the hosts list (ui.md §7.1): localhost, the literal Host
// names of ssh_config and the names in the hosts file, from this machine
// here. It is read once, when -list starts: a host that mosey adds later
// shows in the next list [D: Claude, 2026-12-13, Dan's standing call: the
// list changes only when mosey connects somewhere new]. A source that
// fails is logged, and the list shows what the other gives.
//
// The names of one host share a row: each name is resolved as a press
// starts it, with the ssh_config of a start (app.SSHEnv), and the names
// with one destination are one row [D: Dan, 2026-12-16].
func loadHosts(g guienv.Env, h userenv.Host) *a2ui.Surface {
	e := app.SSHEnv(g.Environ, h)
	names, errs := hosts.Names(e, g.Dirs.State)
	for _, err := range errs {
		uilogf("hosts list: %v", err)
	}
	// A name that does not resolve has a row of its own, and the log
	// says why, for the first few: a start to it fails the same way.
	resolve, failed := hosts.Resolver(e), 0
	rows := hosts.Rows(names, func(name string) (hosts.Destination, error) {
		d, err := resolve(name)
		if err != nil {
			if failed++; failed <= maxResolveLogs {
				uilogf("hosts list: %s has a row of its own: %v", name, err)
			}
		}
		return d, err
	})
	if failed > maxResolveLogs {
		uilogf("hosts list: %d more names have a row of their own", failed-maxResolveLogs)
	}
	s, n, err := hosts.Surface(rows, h.Name)
	if err != nil {
		uilogf("hosts list: %v", err)
		return nil
	}
	shown := 0
	for _, r := range rows[:n] {
		shown += len(r.Names)
	}
	if shown < len(names) {
		uilogf("hosts list cut at %d of %d hosts", shown, len(names))
	}
	keylogf("hosts list hosts=%d rows=%d", shown, n)
	return s
}

// uiPath is the client's path to the server whose UI state shows. The
// caller holds w.mu.
func (w *window) uiPath() frame.Path {
	var p frame.Path
	if b := w.ui.base; b != nil {
		v := b.view()
		p = frame.Path{Here: v.here, Remote: v.remote, Jump: v.jump.Mark}
		if v.grid != nil {
			p.Server = v.grid.Host
		}
	}
	return p
}

// drawLayout draws the local layout in gtx, with the terminal where its
// Terminal is (terminal), and logs what shows.
func (w *window) drawLayout(gtx layout.Context, terminal layout.Widget) {
	f := w.uiSnapshot()
	w.logSurfaces(f)
	root, _ := uiview.Build(f.lay.Surface, true)
	w.uiDraw.layoutRoot = root
	r := &renderer{wd: &w.uiDraw.uiWidgets, shaper: w.shaper, f: &f, terminal: terminal, press: w.pressed}
	if root == nil {
		// Each checked layout has a root with the Terminal under it
		// (layout.newLayout); this is only a guard.
		terminal(gtx)
	} else {
		r.node(gtx, 0, root)
	}
	w.uiDraw.endFrame(gtx, r.placed, "main")
	w.uiDraw.askSlides(gtx, r.placed, f.th.Progress(), "main", w.bar.mode == gioapp.Minimized)
}

// logSurfaces writes to the key log each surface that comes to a place
// of the layout, goes or changes its frame. A surface's own window logs
// its own (swindow.go). The harness reads these lines
// (scripts/gui-smoke.sh, ui.md §16).
func (w *window) logSurfaces(f uiFrame) {
	d := &w.uiDraw
	seen := map[uint64]bool{}
	for place, ss := range f.placement.Places {
		for _, s := range ss {
			seen[s.Seq] = true
			old, ok := d.shown[s.Seq]
			if !ok {
				keylogf("surface shown id=%d group=%s place=%s mode=%s", s.Seq, s.Group, place, f.lay.Mode)
			}
			d.shown[s.Seq] = logFrame(f.th, s.Seq, factsOf(f.pathOf(s), s, f.local(s), false), old)
		}
	}
	for seq := range d.shown {
		if !seen[seq] {
			delete(d.shown, seq)
			keylogf("surface gone id=%d", seq)
		}
	}
}

// logFrame writes the frame of the surface seq, in the theme th, to the
// key log when it is not old, the line that the key log showed last, and
// gives the line.
// The focus is not in it: logFocus logs that.
func logFrame(th *theme.Theme, seq uint64, facts frame.Facts, old string) string {
	line := fmt.Sprintf("frame id=%d hops=%d claims=%d kind=%s colour=%s off=%v",
		seq, len(facts.Hops), facts.Claims(), facts.Kind, hex(facts.Colour(th)), facts.Off)
	if line != old {
		keylogf("%s", line)
		keylogf("frame id=%d spoken=%q", seq, facts.Spoken())
		if facts.OffIgnored {
			uilogf("frame id=%d off ignored: not a local surface", seq)
		}
	}
	return line
}

// factsOf is the frame of s on the connection with path p, or on this
// machine when s is the hosts list (local). The caller gives local from
// the pointer of the hosts list, not from its seq, because a seq can
// come from the wire. focus says whether s has the keyboard focus: its
// frame then draws at full strength, and the others dimmed (ui.md §13).
func factsOf(p frame.Path, s *a2ui.Surface, local, focus bool) frame.Facts {
	if local && len(s.Hops) == 1 {
		// The hosts list comes from this machine, not from the session's
		// far side (ui.md §7.1): its frame is this machine's, which its
		// one hop names (hosts.Surface: the host fact, or frame.Unnamed).
		// The session's path may not exist yet, so it is not used.
		p = frame.Path{Here: s.Hops[0].Name}
	}
	return frame.FactsOf(p, frame.Surface{
		Hops: s.Hops, UnknownHop: s.UnknownHop, Label: s.Label,
		FrameOff: s.FrameOff, Unreadable: s.Unreadable, Focus: focus,
	})
}

func hex(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
