package layout

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/uisock"
)

// FileName is the layout file in the user's config directory, under
// mosey/ (ui.md §11).
const FileName = "layout.jsonl"

// Path is the layout file's path, from userenv.Dirs.Config, or "" when
// there is no config directory. Only main reads the environment, so the
// caller passes the directory down (AGENTS.md, internal/userenv).
func Path(configDir string) string {
	if configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "mosey", FileName)
}

// Mode is how moseygui puts surfaces in native windows [G11, G20 (8)]
// (ui.md §11).
type Mode uint8

const (
	// Separate gives each surface its own native window. It is the
	// default on the desktop, where the window manager does the layout
	// [G11].
	Separate Mode = iota
	// Combined puts all surfaces in one window.
	Combined
)

func (m Mode) String() string {
	if m == Combined {
		return a2ui.ModeCombined
	}
	return a2ui.ModeSeparate
}

// Layout is one checked local layout. It is never changed in place: a
// new file gives a new Layout.
type Layout struct {
	// Mode is the layout's mosey_mode, Separate when it has none.
	Mode Mode
	// SurfaceID is the id that the layout's lines name.
	SurfaceID string
	// Surface is the layout as a surface: seq 0 and no hops, since it is
	// never in the UI state and never on the wire (ui.md §7).
	Surface *a2ui.Surface
	// places maps a group to the id of the Surfaces component that shows
	// it.
	places map[string]string
	// terminal is the id of the one Terminal component.
	terminal string
}

// errLayout is every refusal of a layout that each line of which passes
// the socket's checks, but that breaks a rule of the local layout
// (newLayout).
var errLayout = errors.New("layout: a layout that moseygui cannot place surfaces with")

// PlaceOf is the id of the Surfaces component that shows group, if the
// layout has one.
func (l *Layout) PlaceOf(group string) (string, bool) {
	id, ok := l.places[group]
	return id, ok
}

// Terminal is the id of the layout's one Terminal component. Each
// checked layout has one (newLayout). On a connection with no terminal
// (ui.md §3.7), it draws empty.
func (l *Layout) Terminal() string {
	return l.terminal
}

// Load reads the layout file under configDir (Path). With no config
// directory, or no file, the layout is the built-in one for the desktop,
// Builtin(Separate) (ui.md §11). A refused file gives an error and no
// layout: the caller keeps the layout that it shows, and shows the error
// (ui.md §11; at start that is the built-in one).
func Load(configDir string) (*Layout, error) {
	p := Path(configDir)
	if p == "" {
		return Builtin(Separate), nil
	}
	// A FIFO or a device in the file's place would block the open or
	// never end, so only a regular file is read. O_NONBLOCK keeps the
	// open of a FIFO from waiting for a writer, and the stat is of the
	// file that is open, so the file cannot change between the two. The
	// watch (ui.md §11) loads again on each change, so a block would stop
	// every later layout.
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return Builtin(Separate), nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the layout file: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading the layout file: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("reading the layout file: %s is not a regular file", p)
	}
	l, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("reading the layout file %s: %w", p, err)
	}
	return l, nil
}

// Parse reads a layout file: A2UI JSON lines about one surface, each
// checked in full as the session socket checks a line (ui.md §5.3), with
// the local-only components allowed. The first line creates the surface;
// each later line is an updateComponents or an updateDataModel of it
// [D: Claude, 2026-12-13, Dan's standing call: one file is one surface,
// and a deleteSurface or a second createSurface in it would mean no
// layout]. Each line is at most MaxUILine, as on the socket, so memory
// stays bounded whatever the file holds. Parse holds nothing between
// calls, so a refused file changes no state.
func Parse(r io.Reader) (*Layout, error) {
	lr := uisock.NewLineReader(r)
	var (
		s    *a2ui.Surface
		id   string
		mode Mode
	)
	for n := 1; ; n++ {
		line, err := lr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		m, err := a2ui.CheckJSONLine(line, a2ui.Local)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if s == nil {
			if m.Kind != a2ui.CreateSurface {
				return nil, fmt.Errorf("line %d: %w: the first line is not a createSurface", n, errLayout)
			}
			if s, err = a2ui.NewSurface(0, m); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			id = m.SurfaceID
			if m.Mode == a2ui.ModeCombined {
				mode = Combined
			}
		} else {
			if m.Kind != a2ui.UpdateComponents && m.Kind != a2ui.UpdateDataModel {
				return nil, fmt.Errorf("line %d: %w: a later line is not an update", n, errLayout)
			}
			if m.SurfaceID != id {
				return nil, fmt.Errorf("line %d: %w: surface %q, not %q", n, errLayout, m.SurfaceID, id)
			}
			if s, err = s.Apply(m); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
		}
		// The socket's step 5 (ui.md §5.3): the layout is a surface, so
		// it keeps a surface's size.
		if size := s.Size(); size > a2ui.MaxSurface {
			return nil, fmt.Errorf("line %d: %w: the layout is %d bytes, over %d", n, errLayout, size, a2ui.MaxSurface)
		}
	}
	if s == nil {
		return nil, fmt.Errorf("%w: no createSurface", errLayout)
	}
	// The write counts carry an owner's writes past the user's edits
	// (ui.md §7). A layout file has no owner and no field, so its lines
	// are one surface, as its JSON writes it again.
	s.Writes = nil
	return newLayout(id, mode, s)
}

// newLayout holds a surface to the rules of a local layout, on top of the
// socket's checks, and finds its places. Only what root reaches is drawn,
// so only that counts. The rules [D: Claude, 2026-12-13, Dan's standing
// call: each is the simplest one that leaves no surface without a known
// place]:
//
//   - A Terminal or a Surfaces has only Rows and Columns above it. Inside
//     a List template it would be drawn once for each row, and inside a
//     Button it would be a label.
//   - Exactly one Terminal: Terminal shows the connection's one terminal
//     channel [G20 (2)], and a session's window shows it (ui.md §11).
//     Without one, the keys of §12 would go to a terminal that the user
//     cannot see.
//   - At most one Surfaces for each group, so that a surface has one place.
//   - In combined, a Surfaces of group "": it is the default place, where
//     a group with no place goes (ui.md §11).
//   - Each action, in mosey_keys or in a Button, is a local action
//     (checkLocalActions, ui.md §12).
func newLayout(id string, mode Mode, s *a2ui.Surface) (*Layout, error) {
	if err := checkLocalActions(s); err != nil {
		return nil, err
	}
	l := &Layout{Mode: mode, SurfaceID: id, Surface: s, places: map[string]string{}}
	if root, ok := s.Components["root"]; ok {
		if err := l.walk(root, true); err != nil {
			return nil, err
		}
	}
	if l.terminal == "" {
		return nil, fmt.Errorf("%w: no Terminal that root reaches", errLayout)
	}
	if _, ok := l.places[""]; mode == Combined && !ok {
		return nil, fmt.Errorf(`%w: combined has no Surfaces of group "", the default place`, errLayout)
	}
	return l, nil
}

// walk visits c and what it reaches. boxed says that only Rows and
// Columns are above c. checkTree has bounded the depth to MaxDepth and
// made the components a strict tree, so the recursion ends.
func (l *Layout) walk(c *a2ui.Component, boxed bool) error {
	def := c.Def()
	if def.LocalOnly && !boxed {
		return fmt.Errorf("%w: %s %q is inside a component that is not a Row or a Column", errLayout, def.Name, c.ID)
	}
	switch def.Name {
	case "Terminal":
		if l.terminal != "" {
			return fmt.Errorf("%w: a second Terminal %q", errLayout, c.ID)
		}
		l.terminal = c.ID
	case "Surfaces":
		g := groupOf(c)
		if other, ok := l.places[g]; ok {
			return fmt.Errorf("%w: Surfaces %q and %q both show group %q", errLayout, other, c.ID, g)
		}
		l.places[g] = c.ID
	}
	boxed = boxed && (def.Name == "Row" || def.Name == "Column")
	for _, id := range childIDs(c) {
		if err := l.walk(l.Surface.Components[id], boxed); err != nil {
			return err
		}
	}
	return nil
}

// groupOf is a Surfaces component's group. It is critical, so a
// checked component has it (ui.md §7).
func groupOf(c *a2ui.Component) string {
	p, _ := c.Prop(propIndex(c.Def(), "group"))
	if p == nil {
		return ""
	}
	return p.Text
}

func propIndex(def *a2ui.ComponentDef, name string) uint8 {
	pd, ok := def.Prop(name)
	if !ok {
		panic("layout: catalog v1 has no " + def.Name + "." + name)
	}
	return pd.Index
}

// childIDs are the ids that c names as its children: a Button's child,
// the ids of a ChildList, or a template's component. They are present:
// the socket's checks hold each child id to that.
func childIDs(c *a2ui.Component) []string {
	var ids []string
	for _, p := range c.Props {
		pd, _ := c.Def().PropByIndex(p.Index)
		switch pd.Kind {
		case a2ui.KChild:
			ids = append(ids, p.Text)
		case a2ui.KChildren:
			if p.Children.Template != nil {
				ids = append(ids, p.Children.Template.Component)
			} else {
				ids = append(ids, p.Children.IDs...)
			}
		}
	}
	return ids
}

// AppendJSON appends the layout as one createSurface line, in the form of
// a2ui.Message.AppendJSON: its components in id order. Parse reads it
// back to an equal layout. It is how a built-in layout is shown as a
// file, and the fuzz target's round trip.
func (l *Layout) AppendJSON(b []byte) []byte {
	m := a2ui.Message{
		Kind:          a2ui.CreateSurface,
		SurfaceID:     l.SurfaceID,
		SendDataModel: l.Surface.SendDataModel,
		Group:         l.Surface.Group,
		Label:         l.Surface.Label,
		Keys:          l.Surface.Keys,
		FrameOff:      l.Surface.FrameOff,
		Data:          l.Surface.Data,
	}
	if l.Mode == Combined {
		m.Mode = a2ui.ModeCombined
	}
	ids := make([]string, 0, len(l.Surface.Components))
	for id := range l.Surface.Components {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, strings.Compare)
	for _, id := range ids {
		m.Components = append(m.Components, *l.Surface.Components[id])
	}
	return m.AppendJSON(b)
}
