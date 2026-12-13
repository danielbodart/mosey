package layout

import (
	"cmp"
	"iter"
	"slices"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// Placement says where each surface of the UI state shows (ui.md §11).
// Every surface is in exactly one place or one window.
type Placement struct {
	// Places maps the id of each Surfaces component of the layout to the
	// surfaces that it shows, in the order of seq: surfaces in one place
	// stack in the order that they were created [G20 (8)].
	Places map[string][]*a2ui.Surface
	// Windows are the surfaces that get a native window of their own, in
	// the order of seq. Only Separate has any: there a group with no
	// place gets a window for each of its surfaces.
	Windows []*a2ui.Surface
}

// Place puts each surface where the layout says (ui.md §11). A surface
// goes to the Surfaces of its group (mosey_group; "" when it has none).
// A group with no place goes to the default place: the Surfaces of group
// "" in Combined, which newLayout makes sure of, or a window of its own
// in Separate. An unreadable surface keeps its group (ui.md §4.2), so it
// is placed as the others are. The far side gives the group a meaning;
// only the layout gives it a presentation [G20 (8)].
//
// surfaces is usually a2ui.Surfaces.All; Place sorts by seq whatever the
// order it gets.
func (l *Layout) Place(surfaces iter.Seq[*a2ui.Surface]) Placement {
	all := slices.SortedFunc(surfaces, func(a, b *a2ui.Surface) int { return cmp.Compare(a.Seq, b.Seq) })
	p := Placement{Places: map[string][]*a2ui.Surface{}}
	for _, s := range all {
		id, ok := l.places[s.Group]
		if !ok && l.Mode == Combined {
			id, ok = l.places[""]
		}
		if ok {
			p.Places[id] = append(p.Places[id], s)
		} else {
			p.Windows = append(p.Windows, s)
		}
	}
	return p
}

// AppID is the Wayland app_id of the native window of a surface of group
// g in Separate (ui.md §11): "mosey." and the group, such as
// "mosey.machines" for the hosts list. An application cannot ask a
// Wayland compositor for a place, so the user's window manager rules
// (sway's for_window, PaperWM's winprops) place the windows, and those
// rules match the app_id. The group comes from a remote owner, so AppID
// keeps only the bytes a-z, 0-9, '.', '_' and '-', at most
// a2ui.MaxGroup of them, and drops the others. A group that gives no
// byte is "surface" [D: Claude, 2026-12-13, Dan's standing call: the
// simplest rule that keeps the app_id readable and safe in a rule's
// pattern]. No group gives the terminal's app_id, which has no dot.
func AppID(g string) string {
	b := make([]byte, 0, min(len(g), a2ui.MaxGroup))
	for i := 0; i < len(g) && len(b) < a2ui.MaxGroup; i++ {
		switch c := g[i]; {
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '.', c == '_', c == '-':
			b = append(b, c)
		}
	}
	if len(b) == 0 {
		return "mosey.surface"
	}
	return "mosey." + string(b)
}
