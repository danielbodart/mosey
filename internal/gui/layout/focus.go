package layout

import (
	"image"
	"slices"
	"time"
)

// ClickDelay is UIClickDelay (ui.md §11, §15): for this long after a
// surface appears, or its position or size changes, a pointer press on
// it does nothing and gives it no focus [choice: as browsers do for
// permission prompts]. Surfaces of different owners stack in one place,
// so an owner can move another owner's button under the pointer by a
// create or a delete; the delay keeps that press from landing.
const ClickDelay = 500 * time.Millisecond

// NoSurface is the focus when no surface has it: in a session's window
// the terminal has it, and in a surface's own window nothing does. proto
// never gives seq 0 (ui.md §4.1), so no surface is ever it.
const NoSurface uint64 = 0

// Focus is the keyboard focus inside one native window, and the guard
// against a click on a moving target (ui.md §11, §12). Each moseygui
// window has its own, and only its event loop uses it.
//
// The rule: no surface gets keys without the focus, and the focus goes
// into a surface only by a user's act, a press in it after its
// ClickDelay. A new surface never takes it. A press on a Button does not
// move it: after the press the focus is where it was before, because
// catalog v1 has no input component (ui.md §12). The local actions
// focusNext and focusPrevious are the other user's act (Cycle).
//
// The window tells Focus where each surface was drawn (Show) at the end
// of each frame (EndFrame), and the presses of the next frame are judged
// against that: Gio routes a press by the frame that the user saw.
type Focus struct {
	at    uint64
	shown map[uint64]*shown
	// drawing is the order in which this frame drew the surfaces, and
	// order the one of the last frame that ended: Cycle follows it.
	drawing, order []uint64
}

// shown is one surface as the frames so far drew it.
type shown struct {
	// rect is where the last frame drew it, and since when it has been
	// there.
	rect  image.Rectangle
	since time.Time
	// drawn says that this frame drew it; EndFrame forgets the others.
	drawn bool
	// ignored says that its last press came in the delay, so the click
	// that the press starts does not count either (Clicked).
	ignored bool
}

// At is the surface with the focus, or NoSurface.
func (f *Focus) At() uint64 { return f.at }

// Show records that this frame drew the surface seq at r, at time now.
// A surface that is new, or that is not where it was, starts its
// ClickDelay again.
func (f *Focus) Show(seq uint64, r image.Rectangle, now time.Time) {
	if seq == NoSurface {
		return
	}
	if f.shown == nil {
		f.shown = map[uint64]*shown{}
	}
	s, ok := f.shown[seq]
	if !ok || !s.drawn {
		f.drawing = append(f.drawing, seq)
	}
	if !ok {
		f.shown[seq] = &shown{rect: r, since: now, drawn: true}
		return
	}
	if s.rect != r {
		s.rect, s.since = r, now
	}
	s.drawn = true
}

// Restart starts the ClickDelay of the surface seq again at time now,
// though it did not move. A surface's own window calls it when the
// pointer enters the window: the window manager can uncover a window
// under the pointer, when another owner's window above it goes, and the
// window's rect does not change (ui.md §11).
func (f *Focus) Restart(seq uint64, now time.Time) {
	if s, ok := f.shown[seq]; ok {
		s.since = now
	}
}

// EndFrame forgets each surface that this frame did not draw. When the
// surface with the focus went, the focus goes back to NoSurface: the
// terminal has it again, as it had before the user's act. It says
// whether the focus changed.
func (f *Focus) EndFrame() bool {
	for seq, s := range f.shown {
		if !s.drawn {
			delete(f.shown, seq)
			continue
		}
		s.drawn = false
	}
	f.order, f.drawing = f.drawing, f.order[:0]
	if _, ok := f.shown[f.at]; !ok && f.at != NoSurface {
		f.at = NoSurface
		return true
	}
	return false
}

// Press judges a pointer press on the surface seq at time now. It says
// whether the press counts: a press on a surface that no frame drew, or
// in its ClickDelay, does not. A press that counts does not move the
// focus by itself: the window calls Take after it knows that the press
// was not on a Button. A press on NoSurface, the terminal, always
// counts, and takes the focus back at once.
func (f *Focus) Press(seq uint64, now time.Time) bool {
	if seq == NoSurface {
		f.at = NoSurface
		return true
	}
	s, ok := f.shown[seq]
	if !ok {
		return false
	}
	s.ignored = now.Sub(s.since) < ClickDelay
	return !s.ignored
}

// Clicked says whether a Button's click in the surface seq counts: not
// when the press that started it came in the ClickDelay (Press).
func (f *Focus) Clicked(seq uint64) bool {
	s, ok := f.shown[seq]
	return ok && !s.ignored
}

// Cycle is the local action focusNext, or focusPrevious when back is
// true (ui.md §12): a user's act, so it moves the focus, also into a
// surface. The cycle is NoSurface, the terminal, then each surface in
// the order that the last frame drew them, and round again [D: Claude,
// 2026-12-13, Dan's standing call: the drawing order is the order that
// the user reads, and the terminal is a stop so that the keys can come
// back to it]. It has no click delay: the delay guards the pointer
// against a target that moves under it, and a key has no target. It
// says whether the focus changed.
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

// Take gives the focus to the surface seq after a press that counted and
// was not on a Button. It says whether the focus changed.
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

// Blur is the window's loss of the keyboard focus: the focus goes back to
// NoSurface. So when the compositor activates the window again, no
// surface has the keys until a new press [D: Claude, 2026-12-13, Dan's
// standing call: the compositor's act is not the user's act of ui.md
// §12, and one rule for every window is the simplest]. It says whether
// the focus changed.
func (f *Focus) Blur() bool {
	changed := f.at != NoSurface
	f.at = NoSurface
	return changed
}
