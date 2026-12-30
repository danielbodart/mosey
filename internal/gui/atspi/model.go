package atspi

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/secret"
)

// Ref names an object on the bus: the bus name of its application and
// its path. It goes on the wire as (so).
type Ref struct {
	Name string
	Path string
}

// Event is one event for the bus: a signal of Interface and Member from
// the object at Path, with the body (Detail, Detail1, Detail2, Data,
// {}). Data is a string, an int32 or a Ref.
type Event struct {
	Path      string
	Interface string
	Member    string
	Detail    string
	Detail1   int32
	Detail2   int32
	Data      any
}

// action is what an object's one action does: a driver request, which
// goes through the handler that a click reaches.
type action struct {
	name, desc string
	req        driver.Request
}

// node is one object.
type node struct {
	path string
	// parent is the parent's path, or "" for the application, whose
	// parent is the registry's root.
	parent   string
	children []string
	index    int32
	role     Role
	name     string
	desc     string
	states   States
	// rect is the extents in the window's pixels, and hasRect says that
	// the tree gave them. An object with none takes its children's, or
	// else its parent's (extents).
	rect    driver.Rect
	hasRect bool
	layer   uint32
	// text is the Text interface's text, when hasText.
	text    string
	hasText bool
	// term is the terminal's text's places and caret, for the terminal
	// only.
	term *termText
	// field marks a TextField: caret is its caret, and sel its
	// selection, from sel[0] to sel[1], when sel[0] < sel[1], all in
	// characters of text (B34).
	field bool
	caret int
	sel   [2]int
	act   *action
	// focus is GrabFocus's request, or nil when the object takes no
	// focus that way.
	focus *driver.Request
	attrs map[string]string
}

// interfaces are the interfaces that n has, in the order GetInterfaces
// gives them.
func (n *node) interfaces() []string {
	list := []string{IfaceAccessible}
	if n.path == RootPath {
		return append(list, IfaceApplication)
	}
	list = append(list, IfaceComponent)
	if n.act != nil {
		list = append(list, IfaceAction)
	}
	if n.hasText {
		list = append(list, IfaceText)
	}
	return list
}

func (n *node) has(iface string) bool {
	return iface == IfaceProperties || slices.Contains(n.interfaces(), iface)
}

// Model is the objects of one moseygui. Its methods may be called from
// any goroutine.
type Model struct {
	mu      sync.Mutex
	name    string
	version string
	// bus is the application's unique name on the bus, and parent the
	// registry's root that embeds it.
	bus    string
	parent Ref
	appID  int32
	// windows are the windows' trees, by name.
	windows map[string]driver.Window
	// ids is each object's number, by what it is (builder.key). A
	// number is never used again, so a reader's old path never names
	// another object.
	ids   map[string]uint64
	next  uint64
	nodes map[string]*node
}

// New is the model of an application with no window. name is its name,
// and version its version, as the bus shows them.
func New(name, version string) *Model {
	m := &Model{
		name: clean(name), version: clean(version), parent: Ref{Path: NullPath},
		windows: map[string]driver.Window{}, ids: map[string]uint64{},
	}
	m.nodes = m.build()
	return m
}

// SetBus sets the application's unique name on the bus, which each Ref
// holds.
func (m *Model) SetBus(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bus = name
}

// SetParent sets the object that embeds the application: the registry's
// root, as Socket.Embed gives it.
func (m *Model) SetParent(r Ref) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.parent = r
}

// SetWindow sets the tree of one window, and gives the events of the
// change.
func (m *Model) SetWindow(w driver.Window) []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.windows[w.Name] = w
	return m.rebuild()
}

// RemoveWindow takes a window away, and gives the events of the change.
func (m *Model) RemoveWindow(name string) []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.windows[name]; !ok {
		return nil
	}
	delete(m.windows, name)
	return m.rebuild()
}

// Has says whether path names an object now.
func (m *Model) Has(path string) bool {
	if path == CachePath {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.nodes[path]
	return ok
}

// HasInterface says whether the object at path has iface.
func (m *Model) HasInterface(path, iface string) bool {
	if path == CachePath {
		return iface == IfaceCache
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.nodes[path]
	return ok && n.has(iface)
}

func (m *Model) rebuild() []Event {
	old := m.nodes
	m.nodes = m.build()
	return m.diff(old, m.nodes)
}

// ref is the Ref of path.
func (m *Model) ref(path string) Ref { return Ref{Name: m.bus, Path: path} }

// The build: from the windows' trees to the objects.

// builder makes the objects of one build.
type builder struct {
	m     *Model
	nodes map[string]*node
	used  map[string]bool
	// focused says that an object of this build has the focus: only
	// the first that claims it gets it, as a screen reader follows one.
	focused bool
}

// focus gives st the focused state, if no object has it yet.
func (b *builder) focus(st States) States {
	if b.focused {
		return st
	}
	b.focused = true
	return st.With(StateFocused)
}

// scope is where a component is: its window and its surface.
type scope struct {
	window string
	// key prefixes the keys of what is in it.
	key        string
	surface    uint64
	hasSurface bool
	// focused says that the keys go here: the window has the
	// compositor's focus, and the surface has the window's.
	focused bool
	showing bool
	// win is the window's tree, for the terminal.
	win *driver.Window
	// facts is the title bar's facts in words, for its panel; and
	// termName and termDesc are the terminal's name and description,
	// from the bar's typed fields (terminalName, the program's title).
	facts              string
	termName, termDesc string
}

func (m *Model) build() map[string]*node {
	b := &builder{m: m, nodes: map[string]*node{}, used: map[string]bool{}}
	root := &node{
		path: RootPath, role: RoleApplication, name: m.name, layer: LayerWindow,
		states: States(0).With(StateEnabled, StateSensitive, StateVisible, StateShowing),
	}
	b.nodes[RootPath] = root
	names := make([]string, 0, len(m.windows))
	for name := range m.windows {
		names = append(names, name)
	}
	slices.SortFunc(names, windowOrder)
	for _, name := range names {
		w := m.windows[name]
		b.window(root, &w)
	}
	for k := range m.ids {
		if !b.used[k] {
			delete(m.ids, k)
		}
	}
	b.extents(root, nil)
	return b.nodes
}

// windowOrder puts the main window first, then the surfaces' windows in
// the order of their seqs.
func windowOrder(a, b string) int {
	if a == b {
		return 0
	}
	if a == driver.MainWindow {
		return -1
	}
	if b == driver.MainWindow {
		return 1
	}
	x, errA := strconv.ParseUint(a, 10, 64)
	y, errB := strconv.ParseUint(b, 10, 64)
	switch {
	case errA == nil && errB == nil && x != y:
		if x < y {
			return -1
		}
		return 1
	case errA != nil && errB == nil:
		return 1
	case errA == nil && errB != nil:
		return -1
	}
	return strings.Compare(a, b)
}

// add gives n the path of key, a key that says what n is, and puts it
// under parent. Two objects of one key (a tree that gives two nodes one
// key) get keys of their own.
func (b *builder) add(parent *node, key string, n *node) *node {
	for i := 2; b.used[key]; i++ {
		key = strings.TrimSuffix(key, "#"+strconv.Itoa(i-1)) + "#" + strconv.Itoa(i)
	}
	b.used[key] = true
	id, ok := b.m.ids[key]
	if !ok {
		b.m.next++
		id = b.m.next
		b.m.ids[key] = id
	}
	n.path = PathPrefix + strconv.FormatUint(id, 10)
	n.parent = parent.path
	n.index = int32(len(parent.children))
	parent.children = append(parent.children, n.path)
	b.nodes[n.path] = n
	return n
}

func (b *builder) window(root *node, w *driver.Window) {
	key := "w/" + w.Name
	st := States(0).With(StateEnabled, StateSensitive, StateVisible, StateShowing, StateResizable)
	if w.Focused {
		st = st.With(StateActive)
	}
	title := clean(w.Title)
	if title == "" {
		title = b.m.name
	}
	win := b.add(root, key, &node{
		role: RoleFrame, name: title, states: st, layer: LayerWindow,
		rect: driver.Rect{W: w.Size.W, H: w.Size.H}, hasRect: true,
	})
	sc := scope{window: w.Name, key: key, showing: true, win: w}
	if w.Bar != nil {
		sc.facts = barFacts(w.Bar)
		sc.termName, sc.termDesc = terminalName(w.Bar), clean(w.Bar.Title)
		b.bar(win, sc, w)
	}
	terminal := false
	lay := sc
	lay.key, lay.hasSurface = key+"/l", true
	lay.focused = w.Focused && w.Focus == 0
	for _, c := range w.Layout {
		terminal = b.component(win, lay, c) || terminal
	}
	if !terminal && w.Terminal != nil {
		b.component(win, lay, driver.Component{ID: "terminal", Kind: "Terminal", Enabled: true})
	}
	for _, s := range w.Surfaces {
		b.surface(win, sc, w, s)
	}
}

// barFacts is the title bar's facts in words, from its typed fields,
// never from the drawn text (ui.md §13) [D: Dan, 2026-12-28]: its trust
// kind, each hop once with its role and claim words, the directory, the
// program's title and app, and the program's mark. A user who cannot
// see the colour or the dimming gets the same facts.
func barFacts(bar *driver.Bar) string {
	words := make([]string, 0, len(bar.Hops))
	for i, h := range bar.Hops {
		w := clean(h.Name)
		switch h.Role {
		case "root":
			w += " (root)"
		case "container":
			w += " (container)"
		}
		if h.Claim {
			w += " (claim)"
		}
		if bar.RootClaim && i == len(bar.Hops)-1 {
			w += " (root) (claim)"
		}
		words = append(words, w)
	}
	s := clean(bar.Kind) + ": " + strings.Join(words, " › ")
	if bar.Dir != "" {
		s += " · " + clean(bar.Dir)
	}
	if bar.App != "" {
		s += ", " + clean(bar.App)
	}
	if bar.Title != "" {
		s += ", " + clean(bar.Title)
	}
	if bar.Mark != "" {
		s += ", " + clean(bar.Mark)
	}
	return s
}

// terminalName is the terminal's accessible name: the program, then the
// host the keys go to, as "Claude Code on server" (accessibility.md)
// [D: Dan, 2026-12-28]. The program is the program status app, or
// "Terminal" with none [D: Claude]. The host is the last hop of the
// chain, never the whole chain: the bar's panel keeps the chain. When
// the bar is red for root, measured or claimed, the name ends
// "as root" [D: Dan, 2026-12-28].
func terminalName(bar *driver.Bar) string {
	app := clean(bar.App)
	if app == "" {
		app = "Terminal"
	}
	if len(bar.Hops) == 0 {
		return app
	}
	s := app + " on " + clean(bar.Hops[len(bar.Hops)-1].Name)
	if bar.Kind == "root" {
		s += " as root"
	}
	return s
}

func (b *builder) bar(win *node, sc scope, w *driver.Window) {
	key := sc.key + "/bar"
	panel := b.add(win, key, &node{
		role: RolePanel, name: sc.facts, layer: LayerWidget,
		states: States(0).With(StateEnabled, StateSensitive, StateVisible, StateShowing),
		rect:   driver.Rect{W: w.Size.W, H: w.Bar.Height}, hasRect: true,
	})
	b.add(panel, key+"/facts", &node{
		role: RoleLabel, name: sc.facts, text: sc.facts, hasText: true, layer: LayerWidget,
		states: States(0).With(StateEnabled, StateSensitive, StateVisible, StateShowing),
	})
	bs := sc
	bs.key = key + "/b"
	for _, c := range w.Bar.Buttons {
		b.component(panel, bs, c)
	}
}

func (b *builder) surface(win *node, sc scope, w *driver.Window, s driver.Surface) {
	key := sc.key + "/s/" + strconv.FormatUint(s.ID, 10)
	spoken := clean(s.Frame.Spoken)
	st := States(0).With(StateEnabled, StateSensitive, StateVisible, StateFocusable)
	n := &node{
		role: RolePanel, name: spoken, layer: LayerWidget,
		focus: &driver.Request{Op: driver.OpFocus, Window: sc.window, Surface: s.ID, HasSurface: true},
	}
	if s.Rect != nil {
		n.rect, n.hasRect = *s.Rect, true
		st = st.With(StateShowing)
	}
	in := sc
	in.key, in.surface, in.hasSurface = key, s.ID, true
	in.focused = w.Focused && s.Focus
	in.showing = s.Rect != nil
	if in.focused && (s.Root == nil || !hasSelected(*s.Root)) {
		st = b.focus(st)
	}
	n.states = st
	panel := b.add(win, key, n)
	b.add(panel, key+"/frame", &node{
		role: RoleLabel, name: spoken, text: spoken, hasText: true, layer: LayerWidget,
		states: States(0).With(StateEnabled, StateSensitive, StateVisible).With(showing(in.showing)...),
	})
	if s.Root != nil {
		b.component(panel, in, *s.Root)
	}
}

// hasSelected says whether the keyboard selection is on c or below it.
func hasSelected(c driver.Component) bool {
	if c.Selected {
		return true
	}
	for _, ch := range c.Children {
		if hasSelected(ch) {
			return true
		}
	}
	return false
}

func showing(on bool) []State {
	if on {
		return []State{StateShowing}
	}
	return nil
}

// roles is the role of each kind of component that has one of its own.
// A kind that is not here is a panel: a screen reader goes into it and
// reads what is in it.
var roles = map[string]Role{
	"Text":          RoleLabel,
	"Button":        RoleButton,
	"WindowButton":  RoleButton,
	"List":          RoleList,
	"Terminal":      RoleTerminal,
	"Eye":           RoleToggleButton,
	"CheckBox":      RoleCheckBox,
	"Divider":       RoleSeparator,
	"Image":         RoleImage,
	"Icon":          RoleIcon,
	"Tabs":          RolePageTabList,
	"Slider":        RoleSlider,
	"ChoicePicker":  RoleListBox,
	"ColorPicker":   RoleColorChooser,
	"FileChooser":   RoleFileChooser,
	"DateTimeInput": RoleDateEditor,
	"ProgressBar":   RoleProgressBar,
	"AudioPlayer":   RoleAudio,
	"Video":         RoleVideo,
}

// takesRect says whether the tree gives the kind a rect when it shows
// (driver.Component's Rect).
func takesRect(kind string) bool {
	switch kind {
	case "Button", "TextField", "Eye", "List", "WindowButton", "CheckBox", "Slider", "ChoicePicker", "Tabs", "Modal", "DateTimeInput", "ProgressBar":
		return true
	}
	return false
}

// component adds c and what is in it under parent. It says whether c or
// a component in it is the terminal.
func (b *builder) component(parent *node, sc scope, c driver.Component) bool {
	if c.Accessibility != nil && c.Accessibility.Hidden {
		return false
	}
	var key string
	switch {
	case c.Kind == "WindowButton":
		key = sc.key + "/" + c.ID
	case c.Kind == "Eye":
		key = sc.key + "/n/" + strconv.FormatUint(c.Node, 10) + "/eye"
	default:
		key = sc.key + "/n/" + strconv.FormatUint(c.Node, 10)
	}
	role, ok := roles[c.Kind]
	if !ok {
		role = RolePanel
	}
	n := &node{role: role, name: clean(c.Text), layer: LayerWidget}
	if c.Accessibility != nil {
		if c.Accessibility.Label != "" {
			n.name = clean(c.Accessibility.Label)
		}
		n.desc = clean(c.Accessibility.Description)
		if live := c.Accessibility.Live; live == "polite" || live == "assertive" {
			n.attrs = map[string]string{"live": live, "container-live": live}
		}
	}
	if c.Placeholder != "" {
		// A TextField's placeholder goes as GTK 4 gives an entry's: the
		// attribute placeholder-text (B36). A screen reader also reads the
		// description, so it is the placeholder too while the owner gives
		// none.
		if n.attrs == nil {
			n.attrs = map[string]string{}
		}
		n.attrs["placeholder-text"] = clean(c.Placeholder)
		if n.desc == "" {
			n.desc = clean(c.Placeholder)
		}
	}
	st := States(0).With(StateVisible)
	if c.Enabled {
		st = st.With(StateEnabled, StateSensitive)
	}
	show := sc.showing
	if takesRect(c.Kind) {
		show = show && c.Rect != nil
	}
	if c.Rect != nil {
		n.rect, n.hasRect = *c.Rect, true
	}
	if show {
		st = st.With(StateShowing)
	}
	// An open Modal's selection is on its close button (modal).
	if sc.focused && c.Selected && (c.Open == nil || !*c.Open) {
		st = b.focus(st)
	}
	press := driver.Request{Op: driver.OpPress, Window: sc.window, Surface: sc.surface, HasSurface: sc.hasSurface, Node: c.Node, HasNode: true}
	terminal := false
	children := true
	switch c.Kind {
	case "Button":
		st = st.With(StateFocusable)
		n.act = &action{name: "click", desc: "Press the button", req: press}
		// A file's row of a FileChooser is checked while it is chosen.
		if c.Checked != nil {
			st = st.With(StateCheckable)
			if *c.Checked {
				st = st.With(StateChecked)
			}
		}
		// The button's label is its name: a screen reader does not read
		// the label's texts again.
		children = false
	case "WindowButton":
		n.act = &action{name: "click", desc: "Press the button", req: driver.Request{Op: driver.OpPress, Window: sc.window, ID: c.ID}}
	case "Eye":
		st = st.With(StateCheckable)
		if c.Revealed {
			st = st.With(StateChecked)
		}
		// The node names the field; the bare suffix says "its eye". So
		// the model holds no component id, which is any text (B36), and
		// a component whose id ends in ".eye" cannot take the press.
		press.ID = driver.EyeSuffix
		n.act = &action{name: "click", desc: "Show or hide the field's text", req: press}
	case "CheckBox":
		st = st.With(StateFocusable, StateCheckable)
		if c.Checked != nil && *c.Checked {
			st = st.With(StateChecked)
		}
		n.act = &action{name: "click", desc: "Check or clear the box", req: press}
	case "Slider":
		// A Slider is a stop. Its value goes to a screen reader with
		// AT-SPI's Value interface, which this bridge does not have yet
		// (stage 3 step 7 of docs/plans/base-catalog-and-themes.md).
		st = st.With(StateFocusable)
	case "ColorPicker":
		// A colour chooser, named by its label, whose children are its
		// parts: a slider each for L, C and h, and the hex entry. Its
		// colour goes to a screen reader as its description, "#rrggbb",
		// as its swatch shows it; a value that is no colour is said as it
		// is, with invalid-entry, as the error edge shows it (ui.md §7).
		// The picker itself is no stop: its parts are.
		if n.desc == "" {
			n.desc = clean(c.Value)
		}
		if c.Invalid {
			st = st.With(StateInvalidEntry)
		}
	case "FileChooser":
		// A file chooser, named by its directory, whose children are its
		// parts: the directory's label, the list of its rows, each a
		// button described as a directory or a file, the name entry and
		// the confirm button. Multiple makes it multi-selectable. It is
		// no stop itself: its list, entry and button are.
		if c.Multiple {
			st = st.With(StateMultiSelectable)
		}
	case "ProgressBar":
		// A progress bar takes no keys and no press. Its value goes to a
		// screen reader as its description, such as "25%", since this
		// bridge has no Value interface yet; an indeterminate one has no
		// value, and says so with its state, as WAI-ARIA's Core AAM maps
		// a progressbar with no aria-valuenow.
		if c.Progress != nil {
			if v := *c.Progress; n.desc == "" {
				// A value outside 0 to 1, or no number, is the
				// renderer's bug; it reads as the nearest end, or 0.
				if !(v >= 0) {
					v = 0
				}
				n.desc = strconv.Itoa(int(math.Round(min(v, 1)*100))) + "%"
			}
		} else {
			st = st.With(StateIndeterminate)
		}
	case "Tabs":
		// A page tab list whose page tabs hold the tabs' content (tabs).
		st = st.With(StateFocusable)
		children = false
	case "Modal":
		// A panel that holds the trigger, and while it is open the
		// dialog (modal). Its action opens it, as a click on the
		// trigger does.
		if c.Open == nil || !*c.Open {
			n.act = &action{name: "click", desc: "Open the dialog", req: press}
		}
		children = false
	case "ChoicePicker":
		// A list box whose options are its children (choices).
		st = st.With(StateFocusable)
		if c.Variant == "multipleSelection" {
			st = st.With(StateMultiSelectable)
		}
	case "DateTimeInput":
		// A date editor whose text is what its field shows, and whose
		// children are the days of its grid and its arrows (dates).
		st = st.With(StateFocusable, StateEditable, StateSingleLine)
		n.text, n.hasText = clean(c.Value), true
		if c.Invalid {
			// A value that the field does not write: the error edge
			// (ui.md §7).
			st = st.With(StateInvalidEntry)
		}
		n.focus = &driver.Request{Op: driver.OpFocus, Window: sc.window, Surface: sc.surface, HasSurface: sc.hasSurface, Node: c.Node, HasNode: true}
		children = false
	case "TextField":
		st = st.With(StateFocusable, StateEditable)
		n.role = RoleEntry
		if c.Variant == "longText" {
			st = st.With(StateMultiLine)
		} else {
			st = st.With(StateSingleLine)
		}
		n.text, n.hasText = clean(c.Value), true
		if c.Invalid {
			// A number field whose text is no number: the error edge
			// (ui.md §7).
			st = st.With(StateInvalidEntry)
		}
		if c.Obscured || c.Variant == "obscured" {
			// The dots again, from the value's length, whatever the
			// tree gave: the secret never reaches the bus.
			n.role = RolePasswordText
			n.text = strings.Repeat(secret.Dot, utf8.RuneCountInString(c.Value))
		}
		// The caret and the selection that the tree gives, held to the
		// text; with none, the caret is at the text's end.
		count := utf8.RuneCountInString(n.text)
		n.field, n.caret = true, count
		if c.Caret != nil {
			n.caret = min(max(*c.Caret, 0), count)
		}
		if c.Selection != nil {
			n.sel = [2]int{min(max(c.Selection.Start, 0), count), min(max(c.Selection.End, 0), count)}
		}
		n.focus = &driver.Request{Op: driver.OpFocus, Window: sc.window, Surface: sc.surface, HasSurface: sc.hasSurface, Node: c.Node, HasNode: true}
	case "Text":
		n.text, n.hasText = n.name, true
		if c.Text != "" {
			n.text = clean(c.Text)
		}
	case "Terminal":
		terminal = true
		st = st.With(StateFocusable, StateMultiLine)
		if sc.win != nil && sc.win.Terminal != nil {
			n.rect, n.hasRect = sc.win.Terminal.Rect, true
			if s := sc.win.Terminal.Screen; s != nil {
				// The rows that the frame drew: the Text interface
				// (terminal.go).
				n.text, n.term = buildTerminal(s, *sc.win.Terminal)
				n.hasText = true
			}
		}
		if sc.focused {
			st = b.focus(st)
		}
		if sc.termName != "" {
			n.name = sc.termName
		}
		if n.name == "" {
			n.name = "terminal"
		}
		if sc.termName != "" || n.desc == "" {
			// The description is the program's title (OSC 2): the
			// chain is not said again (accessibility.md).
			n.desc = sc.termDesc
		}
		n.focus = &driver.Request{Op: driver.OpFocus, Window: sc.window}
	}
	// A component with a failed check (ui.md §7, "A check"): it is an
	// invalid entry, as WAI-ARIA's Core AAM maps aria-invalid, and its
	// messages are its description, after any that it has, as a screen
	// reader reads aria-describedby. AT-SPI's error-message relation
	// needs a node that holds the message, which the tree does not have.
	if c.Invalid {
		st = st.With(StateInvalidEntry)
	}
	if len(c.Checks) > 0 {
		msgs := make([]string, 0, len(c.Checks)+1)
		if n.desc != "" {
			msgs = append(msgs, n.desc)
		}
		for _, m := range c.Checks {
			msgs = append(msgs, clean(m.Message))
		}
		n.desc = strings.Join(msgs, "; ")
	}
	n.states = st
	self := b.add(parent, key, n)
	if c.Kind == "ChoicePicker" {
		b.choices(self, sc, key, c)
	}
	if c.Kind == "DateTimeInput" {
		b.dates(self, sc, key, c)
	}
	if c.Kind == "Tabs" {
		return b.tabs(self, sc, key, c)
	}
	if c.Kind == "Modal" {
		return b.modal(self, sc, key, c, press)
	}
	if !children {
		return false
	}
	for _, ch := range c.Children {
		terminal = b.component(self, sc, ch) || terminal
	}
	return terminal
}

// choices adds the options of the ChoicePicker c under its object: a
// radio button each, or a check box each when the user can choose many,
// as A2UI's guide draws them. Each says whether it is chosen and shows
// only where the last frame drew it (its filter can hide it). Its action
// is a click at its centre, as the user's click chooses it.
func (b *builder) choices(self *node, sc scope, key string, c driver.Component) {
	role := RoleRadioButton
	if c.Variant == "multipleSelection" {
		role = RoleCheckBox
	}
	for i, o := range c.Choices {
		n := &node{role: role, name: clean(o.Label), layer: LayerWidget}
		st := States(0).With(StateVisible, StateCheckable)
		if c.Enabled {
			st = st.With(StateEnabled, StateSensitive)
		}
		if o.Chosen {
			st = st.With(StateChecked)
		}
		if o.Rect != nil {
			n.rect, n.hasRect = *o.Rect, true
			if sc.showing {
				st = st.With(StateShowing)
			}
			r := *o.Rect
			n.act = &action{name: "click", desc: "Choose the option", req: driver.Request{Op: driver.OpClick, Window: sc.window,
				X: float64(r.X) + float64(r.W)/2, Y: float64(r.Y) + float64(r.H)/2, Button: driver.Left}}
		}
		n.states = st
		b.add(self, key+"/c/"+strconv.Itoa(i), n)
	}
}

// dates adds the grid of the DateTimeInput c under its object: the
// arrows to the month before and after, then a button for each day,
// named by its date in ISO 8601 ("2026-12-29"), selected when it is the
// field's date, and sensitive only in the range. Each shows only where
// the last frame drew it, and its action is a click at its centre, as
// the user's click picks the day or moves the month.
func (b *builder) dates(self *node, sc scope, key string, c driver.Component) {
	f := c.Date
	if f == nil || f.Month == "" {
		return
	}
	add := func(k, name string, enabled, chosen bool, r *driver.Rect, desc string) {
		n := &node{role: RoleButton, name: name, layer: LayerWidget}
		st := States(0).With(StateVisible, StateSelectable)
		if c.Enabled && enabled {
			st = st.With(StateEnabled, StateSensitive)
		}
		if chosen {
			st = st.With(StateSelected)
		}
		if r != nil {
			n.rect, n.hasRect = *r, true
			if sc.showing {
				st = st.With(StateShowing)
			}
			if enabled {
				n.act = &action{name: "click", desc: desc, req: driver.Request{Op: driver.OpClick, Window: sc.window,
					X: float64(r.X) + float64(r.W)/2, Y: float64(r.Y) + float64(r.H)/2, Button: driver.Left}}
			}
		}
		n.states = st
		b.add(self, key+"/d/"+k, n)
	}
	add("prev", "the month before", true, false, f.Prev, "Show the month before")
	add("next", "the month after", true, false, f.Next, "Show the month after")
	for _, d := range f.Days {
		add(strconv.Itoa(d.Day), clean(f.Month+"-"+strconv.Itoa(100 + d.Day)[1:]), d.Enabled, d.Chosen, d.Rect, "Pick the day")
	}
}

// tabs adds the tabs of the Tabs c under its object: a page tab each,
// named by its title, selectable, and selected when it is the active
// one, with the content of its tab inside it, as a desktop's notebook
// gives its pages. A tab's title shows only where the last frame drew
// it, and the content of a tab that is not active does not show. Its
// action is a click at the title's centre, as the user's click makes the
// tab active. It says whether a tab holds the terminal.
func (b *builder) tabs(self *node, sc scope, key string, c driver.Component) bool {
	terminal := false
	for i, t := range c.Tabs {
		n := &node{role: RolePageTab, name: clean(t.Title), layer: LayerWidget}
		st := States(0).With(StateVisible, StateSelectable)
		if c.Enabled {
			st = st.With(StateEnabled, StateSensitive)
		}
		if t.Active {
			st = st.With(StateSelected)
		}
		if t.Rect != nil {
			n.rect, n.hasRect = *t.Rect, true
			if sc.showing {
				st = st.With(StateShowing)
			}
			r := *t.Rect
			n.act = &action{name: "click", desc: "Show the tab", req: driver.Request{Op: driver.OpClick, Window: sc.window,
				X: float64(r.X) + float64(r.W)/2, Y: float64(r.Y) + float64(r.H)/2, Button: driver.Left}}
		}
		n.states = st
		tk := key + "/t/" + strconv.Itoa(i)
		tab := b.add(self, tk, n)
		if i < len(c.Children) {
			in := sc
			in.showing = sc.showing && t.Active
			terminal = b.component(tab, in, c.Children[i]) || terminal
		}
	}
	return terminal
}

// modal adds the trigger of the Modal c under its object, and while it
// is open a dialog after it: modal, named as the Modal, with its close
// button first and then the content, as the dialog draws them. The close
// button's action is a press on the Modal, which closes an open one. A
// closed Modal's content is not added: no frame draws it. It says
// whether the trigger or the content holds the terminal.
func (b *builder) modal(self *node, sc scope, key string, c driver.Component, press driver.Request) bool {
	terminal := false
	if len(c.Children) > 0 {
		terminal = b.component(self, sc, c.Children[0])
	}
	if c.Open == nil || !*c.Open {
		return terminal
	}
	dialog := &node{role: RoleDialog, name: self.name, desc: self.desc, layer: LayerWidget}
	st := States(0).With(StateVisible, StateModal)
	if c.Enabled {
		st = st.With(StateEnabled, StateSensitive)
	}
	if c.Dialog != nil {
		dialog.rect, dialog.hasRect = *c.Dialog, true
		if sc.showing {
			st = st.With(StateShowing)
		}
	}
	dialog.states = st
	dk := key + "/dialog"
	d := b.add(self, dk, dialog)
	closer := &node{role: RoleButton, name: "Close", layer: LayerWidget,
		act: &action{name: "click", desc: "Close the dialog", req: press}}
	cs := States(0).With(StateVisible, StateFocusable)
	if c.Enabled {
		cs = cs.With(StateEnabled, StateSensitive)
	}
	if c.Close != nil {
		closer.rect, closer.hasRect = *c.Close, true
		if sc.showing {
			cs = cs.With(StateShowing)
		}
	}
	if sc.focused && c.Selected {
		cs = b.focus(cs)
	}
	closer.states = cs
	b.add(d, dk+"/close", closer)
	if len(c.Children) > 1 {
		terminal = b.component(d, sc, c.Children[1]) || terminal
	}
	return terminal
}

// extents fills the extents of each object that the tree gave none: the
// union of its children's, or else its parent's. A screen reader skips
// an object of no size.
func (b *builder) extents(n *node, parent *node) {
	if !n.hasRect && parent != nil {
		n.rect = parent.rect
	}
	var union driver.Rect
	have := false
	for _, p := range n.children {
		c := b.nodes[p]
		b.extents(c, n)
		if c.hasRect {
			union, have = unite(union, c.rect, have), true
		}
	}
	if !n.hasRect && have {
		n.rect, n.hasRect = union, true
	}
}

func unite(a, r driver.Rect, have bool) driver.Rect {
	if !have {
		return r
	}
	x0, y0 := min(a.X, r.X), min(a.Y, r.Y)
	x1, y1 := max(a.X+a.W, r.X+r.W), max(a.Y+a.H, r.Y+r.H)
	return driver.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// clean makes s fit a D-Bus string: valid UTF-8 with no NUL. A bus
// drops a connection that sends anything else.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	return strings.ReplaceAll(s, "\x00", "\uFFFD")
}

// The events of a change.

// diff is the events that take a reader from the objects old to the
// objects now: children removed, children added, names and
// descriptions, text, then each state that a window or an object lost,
// and last each state that it gained, so that a reader hears the focus
// leave before it hears where it went.
func (m *Model) diff(old, now map[string]*node) []Event {
	var removed, added, props, text, lost, gained []Event
	for _, p := range sortedPaths(old) {
		o := old[p]
		if _, ok := now[p]; ok {
			continue
		}
		if _, ok := now[o.parent]; ok && o.parent != "" {
			removed = append(removed, Event{Path: o.parent, Interface: EventObject, Member: "ChildrenChanged", Detail: "remove", Detail1: o.index, Data: m.ref(p)})
		}
	}
	for _, p := range sortedPaths(now) {
		n := now[p]
		o, ok := old[p]
		if !ok {
			if _, had := old[n.parent]; had && n.parent != "" {
				added = append(added, Event{Path: n.parent, Interface: EventObject, Member: "ChildrenChanged", Detail: "add", Detail1: n.index, Data: m.ref(p)})
			}
			if n.states.Has(StateFocused) {
				gained = append(gained, stateEvent(p, StateFocused, true))
			}
			continue
		}
		if o.name != n.name {
			props = append(props, Event{Path: p, Interface: EventObject, Member: "PropertyChange", Detail: "accessible-name", Data: n.name})
		}
		if o.desc != n.desc {
			props = append(props, Event{Path: p, Interface: EventObject, Member: "PropertyChange", Detail: "accessible-description", Data: n.desc})
		}
		switch {
		case n.term != nil:
			text = append(text, termEvents(p, o, n)...)
		case o.hasText && n.hasText && o.text != n.text:
			text = append(text, textEvents(p, o.text, n.text)...)
		}
		if n.field {
			text = append(text, fieldEvents(p, o, n)...)
		}
		for st := range stateNames {
			was, is := o.states.Has(st), n.states.Has(st)
			switch {
			case was && !is:
				lost = append(lost, stateEvent(p, st, false))
			case !was && is:
				gained = append(gained, stateEvent(p, st, true))
			}
		}
		if n.role == RoleFrame && o.states.Has(StateActive) != n.states.Has(StateActive) {
			e := Event{Path: p, Interface: EventWindow, Member: "Deactivate", Data: n.name}
			if n.states.Has(StateActive) {
				e.Member = "Activate"
				gained = append([]Event{e}, gained...)
			} else {
				lost = append(lost, e)
			}
		}
	}
	sortStates(lost)
	sortStates(gained)
	out := slices.Concat(removed, added, props, text, lost, gained)
	return out
}

// sortStates orders state events by path and then by state, so that the
// events of one change come in one order. A window's activation stays
// first.
func sortStates(es []Event) {
	slices.SortStableFunc(es, func(a, b Event) int {
		if (a.Interface == EventWindow) != (b.Interface == EventWindow) {
			if a.Interface == EventWindow {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Detail, b.Detail)
	})
}

func stateEvent(path string, st State, on bool) Event {
	var v int32
	if on {
		v = 1
	}
	return Event{Path: path, Interface: EventObject, Member: "StateChanged", Detail: stateNames[st], Detail1: v, Data: int32(0)}
}

// textEvents is the TextChanged events from the text old to now: what
// went between their common start and end, then what came, at offsets in
// characters.
func textEvents(path, old, now string) []Event {
	return editEvents(path, diffEdits([]rune(old), []rune(now)))
}

// fieldEvents is the events of a move of a TextField's caret or a change
// of its selection, from o to n: TextCaretMoved with the new offset, as
// GTK's entry sends it, and TextSelectionChanged.
func fieldEvents(path string, o, n *node) []Event {
	var out []Event
	if !o.field || o.caret != n.caret {
		out = append(out, Event{Path: path, Interface: EventObject, Member: "TextCaretMoved", Detail1: int32(n.caret), Data: int32(0)})
	}
	if o.field && o.selection() != n.selection() {
		out = append(out, Event{Path: path, Interface: EventObject, Member: "TextSelectionChanged", Data: int32(0)})
	}
	return out
}

// selection is n's selection, start first, or 0, 0 when it has none.
func (n *node) selection() [2]int {
	if n.sel[0] >= n.sel[1] {
		return [2]int{}
	}
	return n.sel
}

// termEvents is the events of a change of the terminal o to n: its
// TextChanged events (termEdits), then TextCaretMoved if the caret moved.
// A terminal that had no text had the empty text, with no caret.
func termEvents(path string, o, n *node) []Event {
	old, cut, caret := "", 0, -1
	if o.term != nil {
		old, caret = o.text, o.term.caret
		// The first row that stayed, when rows scrolled off the top and
		// some stayed.
		if n.term.top > o.term.top && n.term.top-o.term.top < uint64(len(o.term.rowStart)) {
			cut = o.term.rowStart[n.term.top-o.term.top]
		}
	}
	var out []Event
	if old != n.text {
		out = editEvents(path, termEdits([]rune(old), []rune(n.text), cut))
	}
	if n.term.caret != caret {
		out = append(out, Event{Path: path, Interface: EventObject, Member: "TextCaretMoved", Detail1: int32(n.term.caret), Data: int32(0)})
	}
	return out
}

// editEvents is the TextChanged event of each edit: the offset and the
// length in characters, and the text that went or came.
func editEvents(path string, es []edit) []Event {
	out := make([]Event, 0, len(es))
	for _, e := range es {
		detail := "delete"
		if e.insert {
			detail = "insert"
		}
		out = append(out, Event{Path: path, Interface: EventObject, Member: "TextChanged", Detail: detail, Detail1: int32(e.off), Detail2: int32(len(e.text)), Data: string(e.text)})
	}
	return out
}

// sortedPaths is the paths of nodes in order: the root, then by number.
func sortedPaths(nodes map[string]*node) []string {
	paths := make([]string, 0, len(nodes))
	for p := range nodes {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	return paths
}
