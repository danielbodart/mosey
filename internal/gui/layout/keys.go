package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The local actions (ui.md §12): the fixed set that the local layout's
// keys and buttons may name. moseygui acts on each itself; none goes to
// an owner. They are today's window keys, so the keys live in the layout
// and the actions in the window.
const (
	ActNewWindow     = "newWindow"
	ActZoomIn        = "zoomIn"
	ActZoomOut       = "zoomOut"
	ActZoomReset     = "zoomReset"
	ActCopy          = "copy"
	ActPaste         = "paste"
	ActFind          = "find"
	ActPageUp        = "pageUp"
	ActPageDown      = "pageDown"
	ActFocusNext     = "focusNext"
	ActFocusPrevious = "focusPrevious"
)

var localActions = map[string]bool{
	ActNewWindow: true, ActZoomIn: true, ActZoomOut: true, ActZoomReset: true,
	ActCopy: true, ActPaste: true, ActFind: true, ActPageUp: true, ActPageDown: true,
	ActFocusNext: true, ActFocusPrevious: true,
}

// IsLocalAction says whether name is one of the local actions.
func IsLocalAction(name string) bool { return localActions[name] }

// checkLocalActions refuses a layout that names an action outside the
// fixed set, in mosey_keys or in a Button. An action in the local layout
// is a local action (ui.md §12), so an unknown name is an error in the
// file, not a press that does nothing [D: Claude, 2026-12-13, Dan's
// standing call: a mistake shows at load, in the white bar, not at the
// first press]. Every Button counts, not only the ones that root
// reaches: the check is cheap, and a later update can make root reach
// one. A key that no press gives (Reachable) is refused for the same
// reason: the binding would never act.
func checkLocalActions(s *a2ui.Surface) error {
	for _, k := range s.Keys {
		if !Reachable(k.Key) {
			return fmt.Errorf("%w: mosey_keys binds %s, which no press gives: the character already holds its Shift", errLayout, k.Key)
		}
		if !IsLocalAction(k.Action.Name) {
			return fmt.Errorf("%w: mosey_keys binds %s to %q, which is not a local action", errLayout, k.Key, k.Action.Name)
		}
	}
	for _, c := range s.Components {
		for _, p := range c.Props {
			if pd, _ := c.Def().PropByIndex(p.Index); pd.Kind == a2ui.KAction && !IsLocalAction(p.Action.Name) {
				return fmt.Errorf("%w: Button %q has the action %q, which is not a local action", errLayout, c.ID, p.Action.Name)
			}
		}
	}
	return nil
}

// Mods are the modifiers of a key press, as the key grammar names them
// (ui.md §12). Caps Lock and Num Lock are states, not held keys, so they
// are not here.
type Mods uint8

const (
	Ctrl Mods = 1 << iota
	Shift
	Alt
	Super
)

// KeyName is the wire name of a press of the key name with the modifiers
// m (ui.md §12), or false when name is not in the key grammar. name is
// the grammar's own name of the key, which moseygui gives from Gio's
// key.Name in one table.
//
// A single character that is not a letter already holds the Shift
// state: on a US keyboard Shift+= gives "+", and the toolkit names the
// key "+". So for such a name Shift is left out, and Ctrl+Shift+= is
// "Ctrl++". A letter is named by its capital whatever the Shift state,
// so for a letter, and for a named key, Shift stays [D: Claude,
// 2026-12-13, Dan's standing call: it keeps today's zoom keys, which
// take Ctrl+plus with Shift down, and gives each press one name]. So a
// binding of Shift with such a character never matches.
func KeyName(m Mods, name string) (string, bool) {
	if len(name) == 1 && (name[0] < 'A' || name[0] > 'Z') {
		m &^= Shift
	}
	var b strings.Builder
	for i, mod := range []string{"Ctrl", "Shift", "Alt", "Super"} {
		if m&(1<<i) != 0 {
			b.WriteString(mod)
			b.WriteByte('+')
		}
	}
	b.WriteString(name)
	k := b.String()
	// name is one key, not a whole key with its modifiers: only "+"
	// itself may hold a "+".
	if !a2ui.ValidKey(k) || name != "+" && strings.Contains(name, "+") {
		return "", false
	}
	return k, true
}

// Reachable says whether some press gives the wire name k (KeyName):
// not Shift with a single character that is not a letter, because such a
// character already holds its Shift (ui.md §12).
func Reachable(k string) bool {
	name := k
	if strings.HasSuffix(k, "++") || k == "+" {
		name = "+"
	} else if i := strings.LastIndexByte(k, '+'); i >= 0 {
		name = k[i+1:]
	}
	shift := strings.HasPrefix(k, "Shift+") || strings.Contains(k, "+Shift+")
	return !shift || len(name) != 1 || name[0] >= 'A' && name[0] <= 'Z'
}

// LocalKey is the local action that the layout binds to the key k, a
// wire name from KeyName. The layout's keys are checked first (ui.md
// §12).
func (l *Layout) LocalKey(k string) (string, bool) {
	if b, ok := binding(l.Surface.Keys, k); ok {
		return b.Action.Name, true
	}
	return "", false
}

// SurfaceKeys are the bindings of s that act while the focus is in it:
// its mosey_keys less each key that the layout uses, which dropped
// names. A surface cannot bind a key that the layout uses (ui.md §12).
// The check is at draw time, not when the surface comes, because the
// layout can change.
func (l *Layout) SurfaceKeys(s *a2ui.Surface) (keep []a2ui.KeyBinding, dropped []string) {
	for _, k := range s.Keys {
		if _, ok := l.LocalKey(k.Key); ok {
			dropped = append(dropped, k.Key)
			continue
		}
		keep = append(keep, k)
	}
	return keep, dropped
}

// Dest is where a key press goes (Route).
type Dest uint8

const (
	// ToTerminal: the key goes to the session, as it did before the UI.
	ToTerminal Dest = iota
	// ToLocal: the layout binds the key to a local action.
	ToLocal
	// ToWidget: the focused surface's selection takes the key (ui.md
	// §12): it moves the selection or presses the selected Button.
	ToWidget
	// ToSurface: the focused surface binds the key to an A2UI action,
	// which goes to its owner (ui.md §6).
	ToSurface
	// ToNothing: a surface has the focus and does not bind the key, or a
	// surface's own window has no focus in it. The key is dropped and
	// logged without its name, which may be a password (ui.md §12).
	ToNothing
)

// Route says where the press of the key k goes (ui.md §12), and the
// action that it gives for ToLocal and ToSurface. k is a wire name from
// KeyName, or "" for a key outside the grammar, which no binding takes.
// focused is the surface with the focus in this window, or nil. terminal
// says that the window is a session's, with the layout and its Terminal;
// a surface's own window has neither. widget says that the focused
// surface's selection takes the key (view.Select).
//
// The order: the layout's keys first, in every window: a surface's own
// window acts on them too [D: Dan, 2026-12-16, step 26 (5)]. Then, while
// a surface has the focus, the selection's keys, then its own bindings
// less the layout's keys (SurfaceKeys) [D: Dan, 2026-12-16, step 26
// (8)], and nothing else: the terminal gets no key while a
// surface has the focus. No surface gets keys without the focus.
func (l *Layout) Route(k string, focused *a2ui.Surface, terminal, widget bool) (Dest, a2ui.Action) {
	name, local := l.LocalKey(k)
	switch {
	case local:
		return ToLocal, a2ui.Action{Name: name}
	case focused != nil && widget:
		return ToWidget, a2ui.Action{}
	case focused != nil:
		if b, ok := binding(focused.Keys, k); ok && !local {
			return ToSurface, b.Action
		}
		return ToNothing, a2ui.Action{}
	case terminal:
		return ToTerminal, a2ui.Action{}
	}
	return ToNothing, a2ui.Action{}
}

// binding is the binding of the key k in keys, which is sorted by key, as
// mosey_keys are (a2ui.Surface.Keys).
func binding(keys []a2ui.KeyBinding, k string) (a2ui.KeyBinding, bool) {
	i, ok := slices.BinarySearchFunc(keys, k, func(b a2ui.KeyBinding, k string) int { return strings.Compare(b.Key, k) })
	if !ok {
		return a2ui.KeyBinding{}, false
	}
	return keys[i], true
}
