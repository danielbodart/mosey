package layout

import "slices"

// NoSurface is the focus when no surface has it: in a session's window
// the terminal has it, and in a surface's own window nothing does. proto
// never gives seq 0 (ui.md §4.1), so no surface is ever it.
const NoSurface uint64 = 0

// Focus is the keyboard focus inside one native window (ui.md §12).
// Each moseygui window has its own, and only its event loop uses it.
//
// The rule: no surface gets keys without the focus. In a session's
// window, the focus goes into a surface only by a user's act: a press in
// it off its Buttons (Take), or the local actions focusNext and
// focusPrevious (Cycle). A new surface never takes it by itself [D: Dan,
// 2026-12-16, step 26 (5)]. A press on a Button does not move it: after
// the press the focus is where it was before, because catalog v1 has no
// input component. A surface's own window takes the focus when the
// window manager gives the window the focus, as any app's window does
// (the window calls Take), and the window manager's act needs no other
// guard [D: Dan, 2026-12-16, step 26 (5)].
//
// The window tells Focus which surfaces each frame drew (Show), and the
// presses of the next frame are judged against that: Gio routes a press
// by the frame that the user saw.
type Focus struct {
	at uint64
	// shown holds each surface that a frame drew: true when this frame
	// drew it, and EndFrame forgets the others.
	shown map[uint64]bool
	// drawing is the order in which this frame drew the surfaces, and
	// order the one of the last frame that ended: Cycle follows it.
	drawing, order []uint64
}

// At is the surface with the focus, or NoSurface.
func (f *Focus) At() uint64 { return f.at }

// Show records that this frame drew the surface seq.
func (f *Focus) Show(seq uint64) {
	if seq == NoSurface {
		return
	}
	if f.shown == nil {
		f.shown = map[uint64]bool{}
	}
	if !f.shown[seq] {
		f.drawing = append(f.drawing, seq)
	}
	f.shown[seq] = true
}

// EndFrame forgets each surface that this frame did not draw. When the
// surface with the focus went, the focus goes back to NoSurface: the
// terminal has it again, as it had before the user's act. It says
// whether the focus changed.
func (f *Focus) EndFrame() bool {
	for seq, drawn := range f.shown {
		if !drawn {
			delete(f.shown, seq)
			continue
		}
		f.shown[seq] = false
	}
	f.order, f.drawing = f.drawing, f.order[:0]
	if _, ok := f.shown[f.at]; !ok && f.at != NoSurface {
		f.at = NoSurface
		return true
	}
	return false
}

// Press judges a pointer press on the surface seq. It says whether the
// press counts: a press on a surface that no frame drew does not. A press
// that counts does not move the focus by itself: the window calls Take
// after it knows that the press was not on a Button. A press on
// NoSurface, the terminal, always counts, and takes the focus back at
// once.
func (f *Focus) Press(seq uint64) bool {
	if seq == NoSurface {
		f.at = NoSurface
		return true
	}
	_, ok := f.shown[seq]
	return ok
}

// Cycle is the local action focusNext, or focusPrevious when back is
// true (ui.md §12): a user's act, so it moves the focus, also into a
// surface. The cycle is NoSurface, the terminal, then each surface in
// the order that the last frame drew them, and round again [D: Claude,
// 2026-12-13, Dan's standing call: the drawing order is the order that
// the user reads, and the terminal is a stop so that the keys can come
// back to it]. It says whether the focus changed.
func (f *Focus) Cycle(back bool) bool {
	stops := append([]uint64{NoSurface}, f.order...)
	i := slices.Index(stops, f.at)
	if i < 0 {
		i = 0
	}
	if back {
		i = (i + len(stops) - 1) % len(stops)
	} else {
		i = (i + 1) % len(stops)
	}
	if stops[i] == f.at {
		return false
	}
	f.at = stops[i]
	return true
}

// Take gives the focus to the surface seq: after a press that counted
// and was not on a Button, or in a surface's own window when the window
// gets the focus. It says whether the focus changed.
func (f *Focus) Take(seq uint64) bool {
	if _, ok := f.shown[seq]; !ok && seq != NoSurface {
		return false
	}
	if f.at == seq {
		return false
	}
	f.at = seq
	return true
}

// Blur is a surface window's loss of the keyboard focus: the focus goes
// back to NoSurface, so the ring shows only on the window that has the
// keys. A session's window does not call it: there the focus stays in
// the surface that the user moved it to, and comes back with the window
// [D: Dan, 2026-12-16, step 26 (5): the window manager's act is the
// user's act]. It says whether the focus changed.
func (f *Focus) Blur() bool {
	changed := f.at != NoSurface
	f.at = NoSurface
	return changed
}
