package main

import (
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The keyboard selection (docs/spec/ui.md §12) [D: Dan, 2026-12-16, step
// 26 (8)]: which Button of the focused surface the keys act on.
// internal/gui/view holds its rules (Parts, Select); this file keeps the
// selection of each surface, by window, and acts on what Select says.

// parts are the stops of the surface seq as the last frame drew it.
func (d *uiWidgets) parts(seq uint64) []uiview.Part {
	return uiview.Parts(d.drawn[seq].root, shownIn{d, seq})
}

// keepSelection gives the focused surface seq, whose tree this frame
// draws, its first selection when it has none, or when its Button went:
// the first row of its first List (view.Initial). A surface without the
// focus keeps the selection that it had, for when the focus comes back.
func (d *uiWidgets) keepSelection(seq uint64, root *uiview.Node) {
	parts := uiview.Parts(root, shownIn{d, seq})
	if _, _, ok := uiview.Find(parts, d.sel[seq]); ok {
		return
	}
	d.setSelection(seq, parts, uiview.Initial(parts))
}

// setSelection makes sel the selection of the surface seq, and logs it
// when it changed: the Button's id and its row in its part. The harness
// reads the line (scripts/gui-smoke.sh).
func (d *uiWidgets) setSelection(seq uint64, parts []uiview.Part, sel uiview.Selection) {
	if d.sel[seq] == sel {
		return
	}
	d.sel[seq] = sel
	d.selMoved[seq] = true
	if pi, ri, ok := uiview.Find(parts, sel); ok {
		keylogf("surface select id=%d source=%s row=%d item=%d", seq, parts[pi].Rows[ri].Node.ID, ri, sel.Item)
		return
	}
	keylogf("surface select id=%d none", seq)
}

// selected says whether the Button key of the surface seq draws as the
// selection: only while the surface has the focus, so that the mark
// shows where the keys go.
func (d *uiWidgets) selected(seq, key uint64) bool {
	s := d.sel[seq]
	return d.focus.At() == seq && s.Set && s.Key == key
}

// selectKey is what the key k does to the selection of the focused
// surface s (view.Select). A page is the rows of the selected List that
// the last frame showed.
func (d *uiWidgets) selectKey(s *a2ui.Surface, k string) (uiview.Step, []uiview.Part) {
	parts := d.parts(s.Seq)
	sel := d.sel[s.Seq]
	page := 1
	if pi, _, ok := uiview.Find(parts, sel); ok && parts[pi].List != nil {
		if l, ok := d.lists[nodeKey{s.Seq, parts[pi].List.Key}]; ok {
			page = l.List.Position.Count
		}
	}
	return uiview.Select(parts, sel, k, page), parts
}

// takeStep does what Select said on the surface seq: it moves the
// selection, and presses the selected Button, or toggles the selected
// CheckBox, once for each press, not for each repeat (first is false for
// a held key's repeat), as a held key's binding acts once (keymap.go).
// It moves the selected Slider at each repeat too, as a held arrow moves
// a slider in other toolkits [D: Claude, 2026-12-28].
func (w *window) takeStep(d *uiWidgets, seq uint64, st uiview.Step, parts []uiview.Part, first bool) {
	d.setSelection(seq, parts, st.Sel)
	if st.Set != nil {
		d.setNumber(seq, st.Set, st.To)
	}
	if st.Choose != nil && first {
		d.choose(seq, st.Choose, st.Sel.Item)
	}
	// A held arrow goes on through a DateTimeInput's numbers and through
	// the tabs, as it moves a Slider.
	if st.Spin != nil {
		d.spinDate(seq, st.Spin, st.Sel.Item, st.By)
	}
	if st.Tab != nil {
		d.setTab(seq, st.Tab, st.TabTo)
	}
	if !first {
		return
	}
	if st.Close != nil {
		d.closeModal(seq, st.Close)
	}
	if st.Press != nil {
		switch st.Press.Type {
		case "CheckBox":
			d.toggle(seq, st.Press)
		default:
			w.act(d, seq, st.Press.Action, st.Press.ID, "key")
		}
	}
	// A press in a Modal's trigger opens it after the press's own
	// action, as a tap that the trigger's Button takes does.
	if st.Open != nil {
		d.openModal(seq, st.Open)
	}
}

// scrollTo moves the List l of the surface seq so that its selected row
// shows, after a key moved the selection (selMoved). n is the List's
// node, and first, offset and count are its scroll position (Gio's
// layout.Position). A row above the shown ones, or the top one when it
// shows only in part, comes to the top, and one below to the bottom.
func (d *uiWidgets) scrollTo(seq uint64, n *uiview.Node, first, offset, count int) (int, bool) {
	if !d.selMoved[seq] || d.focus.At() != seq {
		return 0, false
	}
	parts := uiview.Parts(n, shownIn{d, seq})
	if len(parts) != 1 {
		return 0, false
	}
	_, ri, ok := uiview.Find(parts, d.sel[seq])
	if !ok {
		return 0, false
	}
	delete(d.selMoved, seq)
	i := parts[0].Rows[ri].Child
	switch {
	case i < first, i == first && offset > 0:
		return i, true
	case count <= 1:
		return i, i != first
	case i >= first+count-1:
		// The last row that shows can show only in part, so the row
		// comes to the one before it.
		return i - count + 2, true
	}
	return 0, false
}
