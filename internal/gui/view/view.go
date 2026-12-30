package view

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"

	"github.com/danielbodart/mosey/internal/gui/checks"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/gui/oklch"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/svgpath"
	"github.com/danielbodart/mosey/internal/userenv"
)

// MaxNodes is the most nodes that Build makes for one surface [choice: a
// list of a few hundred rows of a few components each; a hosts list or a
// sessions list is far below it]. Templates multiply, so the bound is on
// the result, not on the surface (doc.go). The rows past it do not show,
// and Build says so, so moseygui can log it.
const MaxNodes = 4096

// MaxWeight is the largest flex weight that a node keeps. A weight is a
// share of the space, so a larger one only crowds the others out; the
// bound keeps the sum of a Row's weights finite in a float32 [choice].
const MaxWeight = 1000

// Node is one component as moseygui draws it.
type Node struct {
	// Type is the component's name in catalog v1, for example "Text".
	Type string
	// ID is the component's id in its surface.
	ID string
	// Key tells this node from every other node of its tree, and stays
	// the same from one Build to the next while the node keeps its place:
	// the renderer keeps a widget's state, such as a Button's press, by
	// it. A template makes one node for each row from one component, so
	// the key holds the row's index on each level, not only the id.
	Key uint64
	// Text is a Text's text, or a TextField's label, resolved. A Text's
	// is its plain text: what a reader sees, without its marks.
	Text string
	// Runs is a Text's text with its marks (B12, internal/gui/markdown):
	// one run for each style. A text with no marks is one plain run.
	Runs []markdown.Run
	// Placeholder is a TextField's placeholder, resolved: the text in the
	// empty field, or "" for none (B36).
	Placeholder string
	// Access is the component's @accessibility, resolved, or nil when it
	// has none (B36).
	Access *Access
	// Value is a TextField's value, resolved from the data model that
	// this tree was built from: the renderer's copy, with what the user
	// typed (A2UI's two-way binding, ui.md §7).
	Value string
	// Path is where an input writes what the user enters: a TextField's
	// text, a CheckBox's state, a Slider's number, a DateTimeInput's
	// date and time, a ColorPicker's colour or a FileChooser's paths. It is the absolute pointer that its
	// value binds, or nil when the value is a literal, a call or binds the
	// whole data model, which the user cannot edit.
	Path a2ui.Pointer
	// Checked is a CheckBox's state, resolved as Value is and coerced as
	// A2UI coerces a DynamicBoolean (checks.Bool) [A2UI CheckBox.value].
	Checked bool
	// Invalid says that a check of the component's @checks failed with
	// severity error (internal/gui/checks): an input then has the error
	// edge, and a Button is disabled [A2UI "Component Validation & Check
	// Rules"]. Messages are what the failed checks say, in the surface's
	// order, warnings too: an input shows them under it.
	Invalid  bool
	Messages []checks.Message
	// Number is a Slider's value, resolved and held to its range
	// (SliderRange): a value that is not a finite number is its min. Min
	// and Max are its min, 0 when absent, and its max; Steps its steps,
	// or 0 when it has none [A2UI Slider]. A ProgressBar's Number is its
	// value held to 0 to 1, and 0 when it is not a finite number
	// (progress.go); its Variant says whether it is determinate.
	Number, Min, Max, Steps float64
	// Options are a ChoicePicker's options, with their labels resolved,
	// in the surface's order. Style is its displayStyle and Filterable
	// its filterable; its Variant is its variant [A2UI ChoicePicker].
	Options    []Option
	Style      string
	Filterable bool
	// HasDate and HasTime are a DateTimeInput's parts: its enableDate
	// and its enableTime, with the date alone when neither is set, as
	// A2UI's web and Flutter renderers draw it. Earliest and Latest are
	// its min and max, resolved, as text; its Value is its value
	// (datetime.go).
	HasDate, HasTime bool
	Earliest, Latest string
	// Part is, for a node that is a part of a ColorPicker, which part it
	// is, and Picker the picker's Key; a part has the picker's ID and
	// Path (colour.go). Colour is a ColorPicker's colour in OKLCH, on the
	// picker and on each of its parts: what its sliders show. A
	// ColorPicker's Value is its value as text, and its Children its
	// parts.
	Part   ColourPart
	Picker uint64
	Colour oklch.OKLCH
	// File is, for a node that is a part of a FileChooser, which part it
	// is, and its Picker is the chooser's Key (files.go). A FileChooser's
	// Directory is its directory, resolved; its Variant is its mode;
	// Multiple is its multiple, in mode open only; its Options are its
	// entries, with those that its value holds chosen; and its Children
	// are its parts. A row of its List has its entry's path as its Value,
	// the chooser's Path, and a chosen file's row is Checked.
	File      FilePart
	Directory string
	Multiple  bool
	// Titles are a Tabs's tab titles, resolved, one for each of its
	// Children, in the surface's order [A2UI Tabs].
	Titles []string
	// Variant is a Text's, a Button's or a TextField's variant; Justify is
	// a Row's or a Column's; Align is a Row's, a Column's or a List's
	// (B32); Frame is a Surfaces's; Axis is a Divider's axis or a List's
	// direction. Each is the catalog's default when the component has
	// none.
	Variant, Justify, Align, Frame, Axis string
	// Group is a Surfaces's group: "" is the default place.
	Group string
	// Icon is an Icon's name, resolved, when it is one of
	// a2ui.IconNames; Shape is its svgPath, parsed, in a 24 by 24 box
	// (icons.SVGPathBox). An Icon has at most one of them: a bound value
	// that is neither a name nor a path that parses has neither, and
	// draws nothing.
	Icon  string
	Shape svgpath.Path
	// Image is an Image's picture, checked to its header (a2ui.Image):
	// the renderer decodes its pixels. Fit is how it fits its box. An
	// Image's Text is its description, and its Variant its variant.
	Image *a2ui.Image
	Fit   string
	// Weight is the flex weight inside a Row or a Column, in (0,
	// MaxWeight]; 0 is no weight, so the node takes its own size.
	Weight float32
	// Children are a Row's, a Column's or a List's children in order, a
	// Button's one label, a Card's one child, the child of each tab of a
	// Tabs, a Modal's trigger and then its content (Build leaves the
	// content out when it gives no node, and both when the trigger gives
	// none), and a ColorPicker's or a FileChooser's parts, fewer when
	// MaxNodes cut them.
	Children []*Node
	// Action is a Button's press, resolved against the data model that
	// this tree was built from: the data that the user sees (ui.md §6).
	// The tree is built again after each edit, so a call in the context
	// gives what it gives at the press (B24). ActionErr says why a call
	// of the context failed: the press then sends nothing [A2UI: a
	// failed step of an action stops it].
	Action    a2ui.ActionEvent
	ActionErr error
	// Local says that the press runs a call on the client: an action in
	// A2UI's functionCall form, which sends no event to the owner [A2UI
	// a2ui_protocol.md, "Local actions"; an action message is sent for
	// "an agent action"]. OpenURL is the URL that its openUrl call gives,
	// resolved as Action is (checks.Env.Act), or "" for a call to another
	// function, which opens nothing. ActionErr says why the call failed.
	// moseygui opens the URL by the link policy of a terminal link
	// (internal/gui/links); the view does no I/O.
	Local   bool
	OpenURL string
}

// Access is A2UI's @accessibility of a node, resolved against the data
// model as the node's properties are [A2UI common_types.json,
// AccessibilityAttributes] (B36). An empty Label or Description is none:
// the renderer's own name stays.
type Access struct {
	Label, Description string
	// Live is "off", "polite" or "assertive"; "" when the component does
	// not say, which is A2UI's default, off.
	Live string
	// Hidden hides the node and its children from a screen reader. It is
	// coerced as A2UI coerces a DynamicBoolean (checks.Bool).
	Hidden bool
}

// Build is the tree of surface s from its root, or nil when s has no
// root or is unreadable (ui.md §4.2: its frame then says why). full is
// false when the tree stopped at MaxNodes.
//
// local says that s is the local layout, the one surface that may hold
// Terminal and Surfaces (ui.md §7, §11). From any other surface Build
// leaves them out, although a2ui refuses them already (§4.4): a slip
// there must not give a remote program the terminal or a place.
func Build(s *a2ui.Surface, local bool) (root *Node, full bool) {
	root, full, _ = BuildCached(s, local, nil, userenv.Locale{})
	return root, full
}

// BuildCached is Build in the user's locale, from main, with cache, the
// surface's checks.Cache, which keeps its compiled patterns and
// templates from one Build to the next (internal/gui/checks). spent says that a call failed because the tree
// reached the bounds of its work (checks.Env.Spent), so moseygui can log
// it.
func BuildCached(s *a2ui.Surface, local bool, cache *checks.Cache, locale userenv.Locale) (root *Node, full, spent bool) {
	if s == nil || s.Unreadable {
		return nil, true, false
	}
	b := builder{s: s, local: local, left: MaxNodes, env: checks.NewEnv(s.Data, cache, locale)}
	root = b.node("root", checks.Root, 0)
	return root, !b.cut, b.env.Spent()
}

type builder struct {
	s     *a2ui.Surface
	local bool
	// env evaluates the surface's calls against its data model: one Env
	// for one tree, so its bounds hold for the whole tree.
	env *checks.Env
	// left is how many more nodes the tree may have; cut says that a node
	// was left out for that.
	left int
	cut  bool
}

// node is the node of component id in the row scope, or nil when there is
// no such component, it is local-only in a remote surface, or the tree is
// full. parent is the key of the node above.
func (b *builder) node(id string, scope checks.Scope, parent uint64) *Node {
	c, ok := b.s.Components[id]
	if !ok {
		return nil // A2UI: a reference that names no component is skipped
	}
	def := c.Def()
	if def == nil || def.LocalOnly && !b.local {
		return nil
	}
	if b.left == 0 {
		b.cut = true
		return nil
	}
	b.left--
	n := &Node{Type: def.Name, ID: id, Key: key(parent, id, -1)}
	if w, ok := b.number(c, "weight", scope); ok && w > 0 {
		n.Weight = float32(min(w, MaxWeight))
	}
	switch def.Name {
	case "Column", "Row":
		n.Justify = b.enum(c, "justify")
		n.Align = b.enum(c, "align")
		n.Children = b.children(c, scope, n.Key)
	case "List":
		n.Axis = b.enum(c, "direction")
		n.Align = b.enum(c, "align")
		n.Children = b.children(c, scope, n.Key)
	case "Text":
		n.Runs = markdown.Parse(b.text(c, "text", scope))
		n.Text = markdown.Plain(n.Runs)
		n.Variant = b.enum(c, "variant")
	case "Button":
		n.Variant = b.enum(c, "variant")
		n.Children = b.child(c, scope, n.Key)
		if p, ok := prop(c, "action"); ok {
			b.press(n, id, p.Action, scope)
		}
	case "Card":
		n.Children = b.child(c, scope, n.Key)
	case "Tabs":
		n.Titles, n.Children = b.tabs(c, scope, n.Key)
	case "Modal":
		n.Children = b.modal(c, scope, n.Key)
	case "TextField":
		n.Text = b.text(c, "label", scope)
		n.Placeholder = b.text(c, "placeholder", scope)
		n.Value = b.text(c, "value", scope)
		n.Variant = b.enum(c, "variant")
		n.Path = b.path(c, scope)
	case "CheckBox":
		n.Text = b.text(c, "label", scope)
		if p, ok := prop(c, "value"); ok {
			// A2UI's coercion of a DynamicBoolean (checks.Bool).
			v, _ := b.dyn(p.Dyn, scope)
			n.Checked = checks.Bool(v)
		}
		n.Path = b.path(c, scope)
	case "Slider":
		n.Text = b.text(c, "label", scope)
		n.Min, _ = b.number(c, "min", scope)
		n.Max, _ = b.number(c, "max", scope)
		n.Steps, _ = b.number(c, "steps", scope)
		v, ok := b.number(c, "value", scope)
		lo, hi := SliderRange(n)
		if !ok {
			v = lo
		}
		n.Number = min(max(v, lo), hi)
		n.Path = b.path(c, scope)
	case "DateTimeInput":
		n.Text = b.text(c, "label", scope)
		n.Value = b.text(c, "value", scope)
		n.HasTime = b.flag(c, "enableTime")
		n.HasDate = b.flag(c, "enableDate") || !n.HasTime
		n.Earliest = b.text(c, "min", scope)
		n.Latest = b.text(c, "max", scope)
		n.Path = b.path(c, scope)
	case "ChoicePicker":
		n.Text = b.text(c, "label", scope)
		n.Variant = b.enum(c, "variant")
		n.Style = b.enum(c, "displayStyle")
		n.Filterable = b.flag(c, "filterable")
		n.Options = b.options(c, scope)
		n.Path = b.path(c, scope)
	case "ColorPicker":
		n.Text = b.text(c, "label", scope)
		n.Value = b.text(c, "value", scope)
		n.Path = b.path(c, scope)
		n.Children = b.parts(colourParts(n))
	case "FileChooser":
		b.fileChooser(n, c, scope)
	case "ProgressBar":
		n.Variant = b.enum(c, "variant")
		v, _ := b.number(c, "value", scope)
		n.Number = min(max(v, 0), 1)
	case "Divider":
		n.Axis = b.enum(c, "axis")
	case "Icon":
		n.Icon, n.Shape = b.icon(c, scope)
	case "Image":
		if p, ok := prop(c, "url"); ok {
			n.Image = p.Image
		}
		n.Text = b.text(c, "description", scope)
		n.Variant = b.enum(c, "variant")
		n.Fit = b.enum(c, "fit")
		// A2UI's guide draws a header to cover its box. A fit that the
		// owner gives still holds.
		if _, ok := prop(c, "fit"); !ok && n.Variant == "header" {
			n.Fit = "cover"
		}
	case "Surfaces":
		if p, ok := prop(c, "group"); ok {
			n.Group = p.Text
		}
		n.Frame = b.enum(c, "frame")
	}
	// A2UI's Checkable: Button, TextField, CheckBox, Slider, ChoicePicker
	// and DateTimeInput. The checks read the data that this tree is built
	// from, the window's copy with what the user typed, so they follow
	// each edit.
	if p, ok := prop(c, "@checks"); ok {
		r := b.env.Checks(p.Pairs, scope)
		n.Invalid, n.Messages = !r.Valid, r.Messages
	}
	if p, ok := prop(c, "@accessibility"); ok && p.Access != nil {
		n.Access = b.access(p.Access, scope)
	}
	return n
}

// access resolves a component's @accessibility (B36).
func (b *builder) access(a *a2ui.Access, scope checks.Scope) *Access {
	out := &Access{Live: a.Live}
	if a.Label != nil {
		out.Label = b.dynText(*a.Label, scope)
	}
	if a.Description != nil {
		out.Description = b.dynText(*a.Description, scope)
	}
	if a.Hidden != nil {
		v, _ := b.dyn(*a.Hidden, scope)
		out.Hidden = checks.Bool(v)
	}
	return out
}

// parts are the parts that a component's node is built from, such as a
// ColorPicker's, as many as MaxNodes leaves room for: each is a node of
// the tree, so each counts.
func (b *builder) parts(ps []*Node) []*Node {
	if len(ps) > b.left {
		ps, b.cut = ps[:b.left], true
	}
	b.left -= len(ps)
	return ps
}

// Option is one option of a ChoicePicker: its label, resolved, its
// value, and whether the picker's value holds the value (Chosen).
type Option struct {
	Label, Value string
	Chosen       bool
}

// options are the options of the ChoicePicker c. An option is chosen
// when the picker's value, resolved, is a list that holds its value: a
// value that is not a list of strings chooses none [A2UI
// ChoicePicker.value, a DynamicStringList].
func (b *builder) options(c *a2ui.Component, scope checks.Scope) []Option {
	p, ok := prop(c, "options")
	if !ok {
		return nil
	}
	chosen := map[string]bool{}
	if vp, ok := prop(c, "value"); ok {
		if v, ok := b.dyn(vp.Dyn, scope); ok && v.Kind == a2ui.Array {
			for _, e := range v.A {
				if e.Kind == a2ui.String {
					chosen[e.S] = true
				}
			}
		}
	}
	out := make([]Option, len(p.Pairs))
	for i, o := range p.Pairs {
		out[i] = Option{Label: b.dynText(o.Label, scope), Value: o.Text, Chosen: chosen[o.Text]}
	}
	return out
}

// children are a container's children: the ids in order, or one node for
// each row of a template's list, in the row's scope [A2UI].
func (b *builder) children(c *a2ui.Component, scope checks.Scope, parent uint64) []*Node {
	p, ok := prop(c, "children")
	if !ok {
		return nil
	}
	var out []*Node
	if t := p.Children.Template; t != nil {
		list, ok := b.lookup(t.Path, scope)
		if !ok || list.Kind != a2ui.Array {
			return nil
		}
		base, _ := a2ui.ResolvePath(scope.Row, t.Path)
		for i := range list.A {
			// The row's scope: its pointer, and its index, which @index
			// gives (B27).
			row := checks.Scope{Row: append(base[:len(base):len(base)], strconv.Itoa(i)), Index: i}
			if n := b.node(t.Component, row, key(parent, "", i)); n != nil {
				out = append(out, n)
			} else if b.cut {
				break
			}
		}
		return out
	}
	for _, id := range p.Children.IDs {
		if n := b.node(id, scope, parent); n != nil {
			out = append(out, n)
		} else if b.cut {
			break
		}
	}
	return out
}

// tabs are the titles and the children of the Tabs c, one of each for
// each tab, in order. a2ui's strict tree gives each tab its child, so a
// tab whose child gives no node is one that MaxNodes cut, or a
// local-only one in a remote surface: it is left out with its title,
// so that the titles and the children stay one for one.
func (b *builder) tabs(c *a2ui.Component, scope checks.Scope, parent uint64) ([]string, []*Node) {
	p, ok := prop(c, "tabs")
	if !ok {
		return nil, nil
	}
	var titles []string
	var kids []*Node
	for _, t := range p.Pairs {
		n := b.node(t.Text, scope, parent)
		if n == nil {
			if b.cut {
				break
			}
			continue
		}
		titles = append(titles, b.dynText(t.Label, scope))
		kids = append(kids, n)
	}
	return titles, kids
}

// modal is the trigger and the content of the Modal c, in that order
// [A2UI Modal]: none when the trigger gives no node, so that there is
// nothing to open, and the trigger alone when the content gives none, so
// that the trigger draws but opens nothing. a2ui's strict tree gives the
// Modal both, so a node that is missing is one that MaxNodes cut, or a
// local-only one in a remote surface.
func (b *builder) modal(c *a2ui.Component, scope checks.Scope, parent uint64) []*Node {
	p, ok := prop(c, "trigger")
	if !ok {
		return nil
	}
	trigger := b.node(p.Text, scope, parent)
	if trigger == nil {
		return nil
	}
	if p, ok := prop(c, "content"); ok {
		if content := b.node(p.Text, scope, parent); content != nil {
			return []*Node{trigger, content}
		}
	}
	return []*Node{trigger}
}

// path is where an input writes: the absolute pointer that its value
// binds, or nil for a literal, a call, or a binding of the whole data
// model, which the user cannot edit (a2ui's fieldPaths).
func (b *builder) path(c *a2ui.Component, scope checks.Scope) a2ui.Pointer {
	p, ok := prop(c, "value")
	if !ok || !p.Dyn.Bound {
		return nil
	}
	if path, err := a2ui.ResolvePath(scope.Row, p.Dyn.Path); err == nil && len(path) > 0 {
		return path
	}
	return nil
}

// child is the node of a Button's or a Card's one child, or nil.
func (b *builder) child(c *a2ui.Component, scope checks.Scope, parent uint64) []*Node {
	if p, ok := prop(c, "child"); ok {
		if n := b.node(p.Text, scope, parent); n != nil {
			return []*Node{n}
		}
	}
	return nil
}

// icon is an Icon's name, resolved: the name when it is one of
// a2ui.IconNames, or the svgPath, parsed, when it parses within
// svgpath's bounds (ui.md §7). a2ui checks a literal one already; a
// bound one is the data model's, so it is checked here. A value that is
// neither gives nothing, so the Icon draws nothing [A2UI basic catalog
// guide: a medium that a renderer does not take renders nothing].
func (b *builder) icon(c *a2ui.Component, scope checks.Scope) (string, svgpath.Path) {
	p, ok := prop(c, "name")
	if !ok {
		return "", nil
	}
	v, ok := b.dyn(p.Dyn, scope)
	if !ok || v.Kind != a2ui.String {
		return "", nil
	}
	if p.Text == a2ui.IconSVGPath {
		if path, err := svgpath.Parse(v.S); err == nil {
			return "", path
		}
		return "", nil
	}
	if slices.Contains(a2ui.IconNames, v.S) {
		return v.S, nil
	}
	return "", nil
}

// KeySource is the source component of an action that a key gives
// (mosey_keys, ui.md §12): A2UI's action names the component that the
// user acted on, and a key acts on the whole surface, which is its root
// [D: Claude, 2026-12-13, Dan's standing call: the id grammar and A2UI's
// schema hold, and the owner needs no new field].
const KeySource = "root"

// KeyAction is a press of the key binding a of surface s, with its
// context resolved now, from the data that the user sees, in the scope of
// the root (ui.md §6, §12), with its calls in the user's locale. The
// error says why a call of the context failed: the press then sends
// nothing (B24).
func KeyAction(s *a2ui.Surface, a a2ui.Action, locale userenv.Locale) (a2ui.ActionEvent, error) {
	if a.Call != nil {
		return a2ui.ActionEvent{Seq: s.Seq, Source: KeySource}, errKeyCall
	}
	b := builder{s: s, env: checks.NewEnv(s.Data, nil, locale)}
	return b.action(KeySource, a, checks.Root)
}

// errKeyCall is KeyAction of a key whose action is a call: it gives no
// event, and KeyCall runs it.
var errKeyCall = errors.New("the key's action is a call, which sends no event")

// KeyCall is a press of the key binding a of surface s whose action is in
// A2UI's functionCall form (a.Call is not nil): the URL that its openUrl
// call gives, resolved now in the scope of the root, as KeyAction
// resolves a context, or "" for a call that opens nothing (Node.Local).
func KeyCall(s *a2ui.Surface, a a2ui.Action, locale userenv.Locale) (open string, err error) {
	if a.Call == nil {
		return "", errors.New("the key's action is an event: KeyAction")
	}
	return checks.NewEnv(s.Data, nil, locale).Act(a.Call, checks.Root)
}

// press resolves the action a into the node n that a press acts on: the
// event that it sends (action), or in the functionCall form the call
// that it runs on the client (Node.Local).
func (b *builder) press(n *Node, source string, a a2ui.Action, scope checks.Scope) {
	if a.Call != nil {
		n.Local = true
		n.OpenURL, n.ActionErr = b.env.Act(a.Call, scope)
		return
	}
	n.Action, n.ActionErr = b.action(source, a, scope)
}

// action is a press of a Button's action, with its context resolved now
// (ui.md §6). A binding that finds nothing gives null. A call gives its
// value, with the bounds of every call (B24). A call that fails stops
// the action, as A2UI stops an action at a failed step, so the error
// goes back and the caller sends nothing: an owner never gets a context
// with a null in the place of a value that it asked for.
func (b *builder) action(source string, a a2ui.Action, scope checks.Scope) (a2ui.ActionEvent, error) {
	ms := make([]a2ui.Member, 0, len(a.Context))
	var bound []a2ui.Binding
	var failed error
	for _, e := range a.Context {
		var v a2ui.Value
		if e.Value.Call != nil {
			var err error
			if v, err = b.env.Call(e.Value.Call, scope); err != nil && failed == nil {
				failed = fmt.Errorf("the context value %.64q: %w", e.Key, err)
			}
		} else {
			v, _ = b.dyn(e.Value, scope)
		}
		ms = append(ms, a2ui.M(e.Key, v))
		// The path of a binding goes with the press, so that the event
		// can send a value equal to an edit at that path as a reference
		// to the edit (ui.md §6, B28).
		if e.Value.Bound && e.Value.Call == nil {
			if p, err := a2ui.ResolvePath(scope.Row, e.Value.Path); err == nil {
				bound = append(bound, a2ui.Binding{Key: e.Key, Path: p.String()})
			}
		}
	}
	ev := a2ui.ActionEvent{Seq: b.s.Seq, Name: a.Name, Source: source}
	if a.UserMessage != nil {
		// A2UI's userMessage, resolved now as a context value is (B36):
		// a call that fails stops the action too.
		if a.UserMessage.Call != nil {
			v, err := b.env.Call(a.UserMessage.Call, scope)
			if err != nil && failed == nil {
				failed = fmt.Errorf("the userMessage: %w", err)
			}
			ev.UserMessage = valueText(v)
		} else {
			ev.UserMessage = b.dynText(*a.UserMessage, scope)
		}
		ev.HasUserMessage = true
	}
	if failed != nil {
		return a2ui.ActionEvent{Seq: b.s.Seq, Name: a.Name, Source: source}, failed
	}
	ev.Context, ev.Bindings = a2ui.ObjectOf(ms...), bound
	return ev, nil
}

// dyn is a dynamic value: its literal, what its binding finds, or what
// its call gives (internal/gui/checks). A binding that finds nothing, or
// a call that fails, gives nothing, which A2UI resolves to null.
func (b *builder) dyn(d a2ui.Dyn, scope checks.Scope) (a2ui.Value, bool) {
	return b.env.Resolve(d, scope)
}

func (b *builder) lookup(path string, scope checks.Scope) (a2ui.Value, bool) {
	p, err := a2ui.ResolvePath(scope.Row, path)
	if err != nil {
		return a2ui.Value{}, false
	}
	return a2ui.Lookup(b.s.Data, p)
}

// text is a string property as text: a string as it is, a number or a
// boolean in its JSON form, and anything else, or nothing, as "" (a list
// or an object has no one text; the surface binds the member it means).
func (b *builder) text(c *a2ui.Component, name string, scope checks.Scope) string {
	p, ok := prop(c, name)
	if !ok {
		return ""
	}
	return b.dynText(p.Dyn, scope)
}

// dynText is the text of a dynamic string, as text gives a property's.
func (b *builder) dynText(d a2ui.Dyn, scope checks.Scope) string {
	v, ok := b.dyn(d, scope)
	if !ok {
		return ""
	}
	return valueText(v)
}

// valueText is v as text: a string as it is, a number or a boolean in
// its JSON form, and anything else as "".
func valueText(v a2ui.Value) string {
	switch v.Kind {
	case a2ui.String:
		return v.S
	case a2ui.Number, a2ui.Bool:
		return string(a2ui.AppendValueJSON(nil, v))
	}
	return ""
}

// number is a number property, if it resolves to a finite number.
func (b *builder) number(c *a2ui.Component, name string, scope checks.Scope) (float64, bool) {
	p, ok := prop(c, name)
	if !ok {
		return 0, false
	}
	v, ok := b.dyn(p.Dyn, scope)
	if !ok || v.Kind != a2ui.Number || math.IsNaN(v.N) || math.IsInf(v.N, 0) {
		return 0, false
	}
	return v.N, true
}

// flag is a literal boolean property (KLitBool): false when it is
// absent.
func (b *builder) flag(c *a2ui.Component, name string) bool {
	p, ok := prop(c, name)
	return ok && p.Dyn.Lit.Kind == a2ui.Bool && p.Dyn.Lit.B
}

// enum is an enum property, or the catalog's default, its first value,
// when it is absent (versioning.md §8.2 rule 5).
func (b *builder) enum(c *a2ui.Component, name string) string {
	pd, ok := c.Def().Prop(name)
	if !ok || len(pd.Enum) == 0 {
		return ""
	}
	if p, ok := c.Prop(pd.Index); ok {
		for _, e := range pd.Enum {
			if e == p.Text {
				return e
			}
		}
	}
	return pd.Enum[0]
}

// prop is c's property of that name, if c has it.
func prop(c *a2ui.Component, name string) (*a2ui.Prop, bool) {
	pd, ok := c.Def().Prop(name)
	if !ok {
		return nil, false
	}
	return c.Prop(pd.Index)
}

// key is a node's key: a hash of its parent's key, its id, and its row's
// index in a template, or -1. FNV-1a is enough: a clash only shares one
// widget's press state between two nodes, and the input is the user's
// own view, not a secret.
func key(parent uint64, id string, row int) uint64 {
	h := fnv.New64a()
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:8], parent)
	binary.LittleEndian.PutUint64(b[8:], uint64(int64(row)))
	h.Write(b[:])
	h.Write([]byte(id))
	return h.Sum64()
}
