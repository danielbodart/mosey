package a2ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// Dyn is a dynamic property: a literal, a binding {"@path": p} to the
// data model, or a call {"@call": name, "args": {...}} to a function of
// the set beside the catalog [A2UI common_types.json, DynamicString and
// its kin] (functions.go, B8 of docs/plans/base-catalog-and-themes.md).
// An action's context takes a call too, which the renderer resolves at
// the press (B24, ui.md §7).
type Dyn struct {
	// Bound says that Path, not Lit, is the value.
	Bound bool
	// Path is absolute, or relative to a template's row [A2UI].
	Path string
	Lit  Value
	// Call, when it is not nil, is the value: Bound is false and Lit is
	// the zero Value.
	Call *Call
}

func (d Dyn) equal(o Dyn) bool {
	return d.Bound == o.Bound && d.Path == o.Path && d.Lit.Equal(o.Lit) && d.Call.equal(o.Call)
}

// Template is the template form of a ChildList: one component for each
// item of a list in the data model [A2UI]. It binds each row's value,
// never its position (ui.md §10).
type Template struct {
	Component string
	Path      string
}

// Children is A2UI's ChildList: a list of ids, or a template.
type Children struct {
	IDs      []string
	Template *Template
}

func (c Children) equal(o Children) bool {
	if (c.Template == nil) != (o.Template == nil) {
		return false
	}
	if c.Template != nil {
		return *c.Template == *o.Template
	}
	return slices.Equal(c.IDs, o.IDs)
}

// ContextEntry is one member of an action's context: a literal, or a
// binding that the renderer resolves at the press [A2UI].
type ContextEntry struct {
	Key   string
	Value Dyn
}

// Action is A2UI's Action in one of its two forms [A2UI common_types.json,
// Action]. The event form has a name for the owner and a context sorted
// by key. The functionCall form has Call, a call that the client runs at
// the press, such as openUrl, and no event goes to the owner [A2UI
// a2ui_protocol.md, "Local actions"]. Name and Context are then empty.
type Action struct {
	Name    string
	Context []ContextEntry
	// UserMessage is the event's userMessage, a DynamicString that the
	// renderer resolves at the press and sends to the owner, or nil when
	// the event has none [A2UI common_types.json, Action.event.userMessage]
	// [D: Dan, 2026-12-30, B36 of docs/plans/base-catalog-and-themes.md].
	UserMessage *Dyn
	Call        *Call
}

// calls is the number of calls in a, nested calls included.
func (a Action) calls() int {
	n := 0
	if a.Call != nil {
		n += a.Call.count()
	}
	for _, e := range a.Context {
		n += e.Value.calls()
	}
	if a.UserMessage != nil {
		n += a.UserMessage.calls()
	}
	return n
}

func (a Action) equal(o Action) bool {
	return a.Name == o.Name && a.Call.equal(o.Call) && dynPtrEqual(a.UserMessage, o.UserMessage) && slices.EqualFunc(a.Context, o.Context, func(x, y ContextEntry) bool {
		return x.Key == y.Key && x.Value.equal(y.Value)
	})
}

// dynPtrEqual is the equality of two optional dynamic values.
func dynPtrEqual(a, b *Dyn) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.equal(*b)
}

// Access is A2UI's @accessibility of one component (KAccess) [A2UI
// common_types.json, AccessibilityAttributes]. Each member is optional:
// a nil Dyn, or a Live of "", is one that the component does not have.
type Access struct {
	Label, Description *Dyn
	// Live is one of AccessLive, or "".
	Live   string
	Hidden *Dyn
}

func (a *Access) equal(o *Access) bool {
	if a == nil || o == nil {
		return a == o
	}
	return dynPtrEqual(a.Label, o.Label) && dynPtrEqual(a.Description, o.Description) && a.Live == o.Live && dynPtrEqual(a.Hidden, o.Hidden)
}

// calls is the number of calls in a's members.
func (a *Access) calls() int {
	if a == nil {
		return 0
	}
	n := 0
	for _, d := range []*Dyn{a.Label, a.Description, a.Hidden} {
		if d != nil {
			n += d.calls()
		}
	}
	return n
}

// Pair is one entry of a list property: an option {label, value} of a
// KOptions, a tab {title, child} of a KTabs, or a check {condition,
// message} of a KChecks. Label is the dynamic half, and Text the literal
// one: an option's value, a tab's child id or a check's message. One
// type for all three keeps a Prop small, which the model's memory factor
// counts (ui.md §15).
type Pair struct {
	Label Dyn
	Text  string
}

func (p Pair) equal(o Pair) bool { return p.Label.equal(o.Label) && p.Text == o.Text }

// Prop is one property of a component. Which field holds the value
// follows the kind of the catalog's PropDef with this Index.
type Prop struct {
	Index uint8
	// Dyn holds a KString, KNumber, KBool or KStringList, a KLitNumber
	// or KLitBool as a literal, and a KIcon's name, binding or svgPath.
	// Image is a KImage's picture; a pointer, so that a Prop of another
	// kind stays small (ui.md §15).
	Dyn      Dyn
	Text     string   // KEnum, KChild, KGroup; a KIcon's form (KIcon)
	Children Children // KChildren
	Action   Action   // KAction
	Pairs    []Pair   // KOptions, KTabs, KChecks
	Image    *Image   // KImage
	Access   *Access  // KAccess
}

func (p Prop) equal(o Prop) bool {
	return p.Index == o.Index && p.Dyn.equal(o.Dyn) && p.Text == o.Text &&
		p.Children.equal(o.Children) && p.Action.equal(o.Action) &&
		slices.EqualFunc(p.Pairs, o.Pairs, Pair.equal) && p.Image.equal(o.Image) && p.Access.equal(o.Access)
}

// Component is one entry of A2UI's flat list of components [A2UI].
type Component struct {
	ID string
	// Type is the catalog code (ComponentDef.Code).
	Type uint8
	// Props are sorted by Index.
	Props []Prop
}

// Equal is deep equality of two components.
func (c *Component) Equal(o *Component) bool {
	return c.ID == o.ID && c.Type == o.Type && slices.EqualFunc(c.Props, o.Props, Prop.equal)
}

// Def is the component's catalog entry. A Component that this package
// made always has one.
func (c *Component) Def() *ComponentDef {
	d, _ := LookupCode(c.Type)
	return d
}

// Prop is the property with the given index.
func (c *Component) Prop(index uint8) (*Prop, bool) {
	for i := range c.Props {
		if c.Props[i].Index == index {
			return &c.Props[i], true
		}
	}
	return nil, false
}

// calls is the number of calls in c's properties, nested calls and
// those of an action's context included, which MaxCalls bounds for a
// whole surface.
func (c *Component) calls() int {
	n := 0
	for _, p := range c.Props {
		n += p.Dyn.calls() + p.Action.calls() + p.Access.calls()
		for _, x := range p.Pairs {
			n += x.Label.calls()
		}
	}
	return n
}

// childIDs are the ids that c names as its children, in the order of
// its properties: a Button's child, the ids of a ChildList, a
// template's component, and the child of each tab of a KTabs. Every
// kind that names a component is here, so the strict tree of checkTree
// holds for each.
func (c *Component) childIDs() []string {
	var ids []string
	for _, p := range c.Props {
		pd, _ := c.Def().PropByIndex(p.Index)
		switch pd.Kind {
		case KChild:
			ids = append(ids, p.Text)
		case KChildren:
			if p.Children.Template != nil {
				ids = append(ids, p.Children.Template.Component)
			} else {
				ids = append(ids, p.Children.IDs...)
			}
		case KTabs:
			for _, t := range p.Pairs {
				ids = append(ids, t.Text)
			}
		}
	}
	return ids
}

// The values of mosey_mode, which only the local layout sends (ui.md
// §11): how moseygui places its surfaces in native windows [G11].
const (
	// ModeSeparate gives each surface its own window: the desktop
	// default.
	ModeSeparate = "separate"
	// ModeCombined puts all surfaces in one window.
	ModeCombined = "combined"
)

// KeyBinding is one member of mosey_keys: a key, and the action that it
// gives while the focus is in the surface (ui.md §12).
type KeyBinding struct {
	Key    string
	Action Action
}

// MessageKind is one of the A2UI messages that an owner sends about a
// surface (ui.md §5.2).
type MessageKind uint8

const (
	CreateSurface MessageKind = iota + 1
	UpdateComponents
	UpdateDataModel
	DeleteSurface
)

// CatalogNeeds is what the components and calls of one message need of
// their surface's default catalog: the items that name no catalog id of
// their own take the default (§3.7 rule 3 of
// docs/plans/base-catalog-and-themes.md). An item that names its own id
// needs nothing, as the checker resolved it already.
type CatalogNeeds uint8

const (
	// NeedsDefault is an item with no id: the surface must have a
	// default. There is no fallback.
	NeedsDefault CatalogNeeds = 1 << iota
	// NeedsMosey is a component of mosey's own with no id: the default
	// must be mosey's catalog, as the basic one does not have it.
	NeedsMosey
)

// resolve holds what m's items need to def, the default catalog of their
// surface (§3.7 rules 3 and 4).
func (m *Message) resolve(def CatalogRef) error {
	switch {
	case m.Needs&NeedsDefault != 0 && def == NoCatalog:
		return fmt.Errorf("%w: a component or a call names no catalog, and its surface has no default", errModel)
	case m.Needs&NeedsMosey != 0 && def == BasicCatalog:
		return fmt.Errorf("%w: a component of mosey's own under the basic catalog", errModel)
	}
	return nil
}

// Message is one checked A2UI message from an owner (ui.md §5.2). Which
// fields are set follows Kind.
type Message struct {
	Kind MessageKind
	// SurfaceID is the owner's own name for the surface. Only proto holds
	// it; the UI state does not (ui.md §4.1, §5.5).
	SurfaceID string
	// Needs is what the message's items need of the surface's default
	// catalog (CreateSurface and UpdateComponents).
	Needs CatalogNeeds

	// CreateSurface. Catalog is the surface's default catalog, or
	// NoCatalog (§3.7 of docs/plans/base-catalog-and-themes.md).
	Catalog       CatalogRef
	SendDataModel bool
	Group         string       // mosey_group, or ""
	Label         string       // mosey_label, or ""
	Keys          []KeyBinding // mosey_keys, sorted by key
	FrameOff      bool         // mosey_frame = "off"
	Mode          string       // mosey_mode, local layout only, or ""
	Data          Value        // dataModel; {} when absent

	// CreateSurface and UpdateComponents, in the order of the line.
	Components []Component

	// UpdateDataModel. A null Value deletes what is at Path [A2UI].
	Path  Pointer
	Value Value
}

// Surface is one surface of the UI state (ui.md §4.1). A Surface is never
// changed in place: Apply makes a new one, which shares the components
// that did not change (ui.md §4.4, copy on write).
type Surface struct {
	// Seq is the order of creation in the session; proto gives it, and it
	// is the surface's key in the UI state (ui.md §4.1).
	Seq uint64
	// Hops is the hop chain: proto writes it when the surface is made,
	// from the owner's connection, and never the owner (ui.md §8).
	Hops hop.Chain
	// Unreadable marks a surface that the client got from a later release
	// and could not read: it holds only Seq, the hops before the first one
	// that it could not read, and Group. Its frame shows "This surface
	// needs a newer moseygui" (ui.md §4.2). Only the client holds one.
	Unreadable bool
	// UnknownHop marks an unreadable surface whose hop chain stopped at a
	// hop of a role that this build does not know: Hops holds the hops
	// before it. Its frame then shows the mark "unknown hop" and the root
	// colour (ui.md §8, §13, gui/frame). Only the client holds one.
	UnknownHop bool
	// Catalog is the surface's default catalog, for the components and
	// calls of a later updateComponents that name none (§3.7 of
	// docs/plans/base-catalog-and-themes.md). Only proto and the local
	// layout hold it: the wire carries the codes only, so a client's
	// surface has NoCatalog, and Equal leaves it out.
	Catalog       CatalogRef
	SendDataModel bool
	Group         string
	Label         string
	Keys          []KeyBinding
	FrameOff      bool
	// Components maps a component id to its component. A component is
	// never changed in place.
	Components map[string]*Component
	// Data is the data model: always an object.
	Data Value
	// Writes are the counts of the owner's writes that reach a
	// TextField's path, which proto keeps (ui.md §4.1, §7).
	Writes Writes
}

// Equal is deep equality of two surfaces, as the wire carries them: it
// leaves Catalog out.
func (s *Surface) Equal(o *Surface) bool {
	return s.Seq == o.Seq && s.Hops.Equal(o.Hops) && s.Unreadable == o.Unreadable &&
		s.UnknownHop == o.UnknownHop &&
		s.SendDataModel == o.SendDataModel && s.Group == o.Group &&
		s.Label == o.Label && s.FrameOff == o.FrameOff &&
		slices.EqualFunc(s.Keys, o.Keys, func(a, b KeyBinding) bool { return a.Key == b.Key && a.Action.equal(b.Action) }) &&
		maps.EqualFunc(s.Components, o.Components, (*Component).Equal) &&
		s.Data.Equal(o.Data) && s.Writes.Equal(o.Writes)
}

// errModel is every refusal of a message that is valid alone but not
// against its surface (ui.md §5.3 step 3). It wraps uisock.ErrInvalid,
// so its error line has the code "invalid".
var errModel = fmt.Errorf("%w: a surface outside the catalog's rules", uisock.ErrInvalid)

// errNotTree is a surface whose components are not a strict tree (ui.md
// §5.3 step 3): an id named as a child twice, or root named as a child.
// It is apart from errModel's other refusals so that the fuzz target can
// hold it to a reference.
var errNotTree = fmt.Errorf("%w: not a strict tree", errModel)

// NewSurface is the surface that a createSurface message makes, with the
// seq that proto gives it. The surface shares m's components, so m is not
// changed after. It refuses a message of another kind, and a
// surface whose component tree breaks the catalog's rules (checkTree).
func NewSurface(seq uint64, m *Message) (*Surface, error) {
	if m.Kind != CreateSurface {
		return nil, fmt.Errorf("%w: a surface comes from createSurface", errModel)
	}
	s := &Surface{
		Seq:           seq,
		Catalog:       m.Catalog,
		SendDataModel: m.SendDataModel,
		Group:         m.Group,
		Label:         m.Label,
		Keys:          m.Keys,
		FrameOff:      m.FrameOff,
		Components:    make(map[string]*Component, len(m.Components)),
		Data:          m.Data,
	}
	for i := range m.Components {
		s.Components[m.Components[i].ID] = &m.Components[i]
	}
	if err := s.checkTree(); err != nil {
		return nil, err
	}
	if err := s.checkData(); err != nil {
		return nil, err
	}
	return s, nil
}

// Apply is the surface after an updateComponents or an updateDataModel
// message. It never changes s: the result is a new surface, or an error
// and nothing (ui.md §5.3: a refused message changes nothing). A
// component with an id that exists replaces it, as A2UI says [A2UI]; a
// data change follows Set, and the data model that results is held to
// the value rules. An updateDataModel that reaches the value path of a
// TextField counts as a write at its path (Covers, Writes.With), also
// when it changes no value. An updateComponents that takes a TextField's
// path away counts as a write there (fieldsGone) (ui.md §4.1, §7).
// createSurface and deleteSurface are proto's, against its store (ui.md
// §5.2).
func (s *Surface) Apply(m *Message) (*Surface, error) {
	n := *s
	switch m.Kind {
	case UpdateComponents:
		if err := m.resolve(s.Catalog); err != nil {
			return nil, err
		}
		n.Components = maps.Clone(s.Components)
		for i := range m.Components {
			n.Components[m.Components[i].ID] = &m.Components[i]
		}
		if err := n.checkTree(); err != nil {
			return nil, err
		}
		// A longText field that goes takes the right to a long string
		// at its path with it (checkData).
		if err := n.checkData(); err != nil {
			return nil, err
		}
		if p, gone := n.fieldsGone(s); gone {
			n.Writes = s.Writes.With(p)
		}
	case UpdateDataModel:
		d, err := Set(s.Data, m.Path, m.Value)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errModel, err)
		}
		n.Data = d
		if err := n.checkData(); err != nil {
			return nil, err
		}
		if s.Covers(m.Path) {
			n.Writes = s.Writes.With(m.Path)
		}
	default:
		return nil, fmt.Errorf("%w: Apply takes updateComponents and updateDataModel", errModel)
	}
	return &n, nil
}

// checkTree holds the components of s to the catalog's rules for a whole
// surface (ui.md §5.3 step 3): at most MaxComponents; a surface with any
// component has exactly one root (the map's key makes it unique); each
// child id is present; the components form a strict tree, so each id is
// named as a child at most once in all the children lists and child
// properties, and has at most one parent, and root has none; there is no
// cycle; no chain from a component to a child is longer than
// tlv.MaxDepth levels; the components and mosey_keys hold at most
// MaxCalls calls
// (§3.4 of docs/plans/base-catalog-and-themes.md); and at most MaxImages
// pictures of MaxSurfaceImageBytes together (§3.5 of the same plan). A surface with no component is valid: A2UI lets an owner send them
// later [A2UI], and it draws nothing until then.
//
// The strict tree is Dan's decision of 2026-12-12 (ui.md §5.3 step 3):
// A2UI calls an id one component instance, but does not check it. A
// template is the only reuse, and it names its component once, so it
// counts as that component's one parent. So MaxComponents also bounds
// the nodes drawn outside templates.
func (s *Surface) checkTree() error {
	if len(s.Components) > MaxComponents {
		return fmt.Errorf("%w: %d components", errModel, len(s.Components))
	}
	if err := s.checkImages(); err != nil {
		return err
	}
	if len(s.Components) == 0 {
		return nil
	}
	if _, ok := s.Components["root"]; !ok {
		return fmt.Errorf("%w: no root component", errModel)
	}
	// The ids in order, so that the error for a bad surface is the same on
	// every run.
	ids := slices.Sorted(maps.Keys(s.Components))
	parent := make(map[string]string, len(s.Components))
	for _, id := range ids {
		for _, child := range s.Components[id].childIDs() {
			if p, named := parent[child]; named {
				return fmt.Errorf("%w: %q is a child of %q and of %q", errNotTree, child, p, id)
			}
			parent[child] = id
		}
	}
	// root is the top of the tree, which the depth counts from (ui.md
	// §5.3 step 3), so nothing names it as a child.
	if p, named := parent["root"]; named {
		return fmt.Errorf("%w: root is a child of %q", errNotTree, p)
	}
	// levels[id] is the number of levels from id down, itself included,
	// once known; 0 marks an id on the walk's path, which finds a cycle.
	levels := make(map[string]int, len(s.Components))
	var walk func(id string) (int, error)
	walk = func(id string) (int, error) {
		if l, seen := levels[id]; seen {
			if l == 0 {
				return 0, fmt.Errorf("%w: a cycle through %q", errModel, id)
			}
			return l, nil
		}
		c, ok := s.Components[id]
		if !ok {
			return 0, fmt.Errorf("%w: a child %q that is not there", errModel, id)
		}
		levels[id] = 0
		most := 0
		for _, child := range c.childIDs() {
			l, err := walk(child)
			if err != nil {
				return 0, err
			}
			most = max(most, l)
		}
		if most+1 > tlv.MaxDepth {
			return 0, fmt.Errorf("%w: a component tree deeper than %d", errModel, tlv.MaxDepth)
		}
		levels[id] = most + 1
		return most + 1, nil
	}
	// The walk recurses at most MaxComponents deep, as each level is
	// another component.
	for _, id := range ids {
		if _, err := walk(id); err != nil {
			return err
		}
	}
	// The calls come last, so that a surface that is no strict tree is
	// refused as one (errNotTree), whatever its calls.
	calls := 0
	for _, c := range s.Components {
		calls += c.calls()
	}
	for _, k := range s.Keys {
		calls += k.Action.calls()
	}
	if calls > MaxCalls {
		return fmt.Errorf("%w: %d calls, over %d", errModel, calls, MaxCalls)
	}
	return nil
}

// validID is the grammar of an A2UI id: a surface id, a component id,
// an action's name, a child's id and a template's component. A2UI gives
// each the type string and no pattern [A2UI common_types.json,
// ComponentId; agent_to_renderer.json, surfaceId]. mosey takes any valid
// UTF-8 of 1..MaxID bytes with no control character: no C0, no DEL and
// no C1 [D: Dan, 2026-12-30, B36 of docs/plans/base-catalog-and-themes.md].
// The bound and the controls are mosey's: an id is a key, never text to
// draw, and every place that logs or shows one escapes it (LogID).
func validID(s string) bool {
	if s == "" || len(s) > MaxID || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r >= 0x7f && r <= 0x9f {
			return false
		}
	}
	return true
}

// ValidID is validID for the driver's requests (internal/gui/driver).
func ValidID(s string) bool { return validID(s) }

// LogID is s as it goes into a log line, an error or other text that a
// person reads: as it is when it has only ASCII letters, digits and
// "_", "-", ".", ":", "/", "#", "@" and "+", which no reader takes for
// a separator or a quote, else quoted in Go's syntax with every byte
// outside printable ASCII escaped. So an id cannot add a line to a log,
// fake a field such as "source=x", or turn text with a bidi or a
// zero-width character (B36).
func LogID(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_-.:/#@+", c) >= 0) {
			return strconv.QuoteToASCII(s)
		}
	}
	if s == "" {
		return `""`
	}
	return s
}

// validExtensionKey is the grammar of a key of metadata.extensions, of
// createSurface and of a component's @metadata: a UAX #31 identifier, as
// A2UI asks [A2UI common_types.json, Extensions]. Go has no XID
// properties, so the rule is UAX #31's by general category: a letter, a
// letter number or "_" first, then letters, letter numbers, marks (Mn,
// Mc), decimal digits and connector punctuation (Pc). It leaves out the
// few Other_ID_Start and Other_ID_Continue characters, so it is no
// looser than A2UI's.
func validExtensionKey(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for i, r := range s {
		start := r == '_' || unicode.IsLetter(r) || unicode.Is(unicode.Nl, r)
		if i == 0 && !start {
			return false
		}
		if !start && !unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc) {
			return false
		}
	}
	return true
}

// validGroup is the grammar of mosey_group and of a Surfaces group:
// 1..MaxGroup bytes of a-z, 0-9 and "-" (ui.md §11) [choice].
func validGroup(s string) bool {
	if s == "" || len(s) > MaxGroup {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c == '-' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// The modifiers of a key, in the one order that the grammar takes (ui.md
// §12).
var keyMods = []string{"Ctrl", "Shift", "Alt", "Super"}

// keyNames is the fixed table of key names (ui.md §12). A named key is a
// W3C KeyboardEvent.key name, and the space bar is "Space", from W3C's
// code property, since key's " " is invisible. A single character is an
// upper-case letter, a digit or printable ASCII punctuation, so each key
// has one name [D: Dan, 2026-12-12: it reads as people expect, as GNOME
// shows shortcuts (Ctrl+Shift+N); the wire does not depend on one
// toolkit]. moseygui maps each name to Gio's key.Name in one table.
var keyNames = func() map[string]bool {
	t := map[string]bool{}
	for _, n := range []string{"Enter", "Tab", "Escape", "Backspace", "Delete",
		"ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "PageUp", "PageDown", "Home", "End",
		"Space"} {
		t[n] = true
	}
	for i := 1; i <= 12; i++ {
		t[fmt.Sprintf("F%d", i)] = true
	}
	for c := byte('!'); c <= '~'; c++ {
		if c < 'a' || c > 'z' {
			t[string(c)] = true
		}
	}
	return t
}()

// ValidKey is the key grammar of mosey_keys (ui.md §12): *(mod "+")
// name, with each modifier at most once and in the order Ctrl, Shift,
// Alt, Super, and the name a lookup in keyNames. A modifier is not a
// name.
func ValidKey(k string) bool {
	for _, m := range keyMods {
		k, _ = strings.CutPrefix(k, m+"+")
	}
	return keyNames[k]
}
