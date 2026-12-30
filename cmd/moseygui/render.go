package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/danielbodart/mosey/internal/gui/caret"
	"github.com/danielbodart/mosey/internal/gui/driver"
	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/hosts"
	"github.com/danielbodart/mosey/internal/gui/icons"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/gui/secret"
	"github.com/danielbodart/mosey/internal/gui/theme"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/svgpath"
)

// The renderer of catalog v1 (docs/spec/ui.md §7): it walks the tree
// that internal/gui/view makes of a surface and draws it with Gio. It
// reads nothing from the surface itself, so all that a hostile surface
// can reach is in view, with its tests and fuzz target.

// renderer draws the nodes of one frame.
type renderer struct {
	// wd is the widget state of the window that draws: each window has
	// its own event loop, and its own shaper, because a text.Shaper is
	// for one goroutine.
	wd     *uiWidgets
	shaper *text.Shaper
	f      *uiFrame
	// terminal draws the session's terminal; nil in a surface's own
	// window, whose tree has no Terminal.
	terminal layout.Widget
	// press sends a press of a Button (window.pressed).
	press func(d *uiWidgets, seq uint64, n *uiview.Node)
	// titleBar says that a surface's frame is its window's title bar
	// (ui.md §13, separate): a drag on it moves the window.
	titleBar bool
	// placed is where each Button and each surface of a surface was
	// drawn, from the top left of the area that the renderer drew in
	// (logSurfaceButtons, uilayout.Focus). Each node adds its own from its
	// own top left, and the node that placed it moves them (moved),
	// because Gio gives a widget no way to learn where it is.
	placed []placedAt
	// on is the look of the Button that is being drawn, from the
	// button's variant (theme.Button); nil outside a Button. Its text
	// takes its colours from it (theme.TextColour, ui.md §7.2).
	on *theme.ButtonStyle
	// hit says that a Button of the surface that is being drawn took a
	// press or a click in this frame, so the press does not move the
	// focus (ui.md §12). Surfaces do not nest, so one flag is enough.
	hit bool
	// inRow says that the node being drawn is a child of a Row, on its
	// main axis (flex).
	inRow bool
	// ground is the opaque colour under the node being drawn: a Card's
	// fill inside a Card, or A = 0 for the surface's panel (flat). So a
	// Card in a Card, and a chip or a Button on a Card, stays distinct
	// from what it is on, as A2UI's guide asks [A2UI
	// basic_catalog_implementation_guide.md, "Nesting Containers"].
	ground color.NRGBA
	// modals are the open Modals that the surface being drawn has drawn
	// the trigger of, whose dialogs draw after its tree (modal.go).
	modals []*uiview.Node
	// measuring says that a List lays out its rows to find where the
	// focus is (revealFocus): the selected node places its focus
	// (placedFocus, placedNodeFocus, focusPart).
	measuring bool
	// leasts is the least length of each List that this frame measured
	// (leastList).
	leasts map[nodeKey]int
}

// face is the font of role in the frame's theme.
func (r *renderer) face(role fontRole) font.Font { return face(r.f.th, role) }

// placedAt is one thing that takes presses that a frame drew, and where:
// a Button, a TextField, its eye, a List, a surface or the terminal. The
// focus, the key log and the driver find them by it.
type placedAt struct {
	kind placedKind
	// key is the node; a surface's is its seq and 0.
	key    nodeKey
	source string
	// context is the Button's action context as JSON, when it has one,
	// so that the harness clicks the row of a given session, not only a
	// row (scripts/gui-smoke.sh).
	context string
	rect    image.Rectangle
	// ends is, for a Slider, how far in from each side of rect its
	// thumb's centre stops: the driver's click finds the value there.
	ends int
	// slides says, for a ProgressBar (placedProgress), that it is
	// indeterminate: its fill slides while it shows (askSlides).
	slides bool
	// item is, for an option of a ChoicePicker (placedChoice), its index,
	// for a title of a Tabs (placedTab), its tab's, and for a day or an
	// arrow of a DateTimeInput's grid, the day or the arrow.
	item int
}

// placedKind is what a placedAt is.
type placedKind uint8

const (
	placedButton placedKind = iota
	placedEye
	placedField
	placedCheck
	placedSlider
	placedChoice
	placedPicker
	placedTab
	placedTabs
	// A day of a DateTimeInput's grid (item: the day) and an arrow of
	// its month's row (item: datePrev or dateNext) (datetime.go).
	placedDay
	placedMonth
	// A part of a DateTimeInput's field (item: its index in
	// view.Segments).
	placedSegment
	// A Modal's trigger, and its open dialog's scrim, the dialog itself
	// and its close button (modal.go).
	placedTrigger
	placedScrim
	placedDialog
	placedClose
	// A ProgressBar's track; it takes no press (progress.go).
	placedProgress
	placedList
	placedSurface
	placedTerminal
	// The focus of the selected node, which only a List's layout that
	// looks for it draws (renderer.measuring, revealFocus): a part of the
	// node, such as a ChoicePicker's focused option, or the whole node.
	// Nothing else sees them: that layout drops what it placed.
	placedFocus
	placedNodeFocus
)

// moved moves the placed rectangles from index start by off: the node
// that drew them is at off in its parent.
func (r *renderer) moved(start int, off image.Point) {
	for i := start; i < len(r.placed); i++ {
		r.placed[i].rect = r.placed[i].rect.Add(off)
	}
}

// node draws n, a node of the surface seq (0 for the local layout). A
// node with no room is not drawn, so the work of a frame follows what
// shows, not how many nodes a surface has. Its size never passes its
// constraints, also where an inset adds its padding, so no node can push
// the next one out of its place (ui.md §11, §13).
func (r *renderer) node(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	// The Terminal draws in every frame: it asks for the keyboard focus
	// there (input.go).
	if (gtx.Constraints.Max.X <= 0 || gtx.Constraints.Max.Y <= 0) && n.Type != "Terminal" {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	from := len(r.placed)
	d := r.kind(gtx, seq, n)
	d.Size = gtx.Constraints.Constrain(d.Size)
	// The selected node that placed no part as its focus is its focus
	// itself (revealFocus).
	if r.measuring && seq != 0 && r.wd.selected(seq, n.Key) && !slices.ContainsFunc(r.placed[from:], func(p placedAt) bool { return p.kind == placedFocus }) {
		r.placed = append(r.placed, placedAt{kind: placedNodeFocus, key: nodeKey{seq, n.Key}, rect: image.Rectangle{Max: d.Size}})
	}
	return d
}

// focusPart places at as the focus of the selected node n, when a List
// looks for it (revealFocus): a part of n, from n's top left as the
// caller draws it.
func (r *renderer) focusPart(seq uint64, n *uiview.Node, at image.Rectangle) {
	if r.measuring && seq != 0 {
		r.placed = append(r.placed, placedAt{kind: placedFocus, key: nodeKey{seq, n.Key}, rect: at})
	}
}

// kind draws n by its type.
func (r *renderer) kind(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	switch n.Type {
	case "Column":
		return r.flex(gtx, seq, layout.Vertical, n.Justify, n.Align, n.Children)
	case "Row":
		return r.flex(gtx, seq, layout.Horizontal, n.Justify, n.Align, n.Children)
	case "Text":
		return r.text(gtx, n.Runs, n.Variant, r.f.th.TextColour(n.Variant, r.on))
	case "Button":
		return r.button(gtx, seq, n)
	case "TextField":
		if n.Variant == "longText" {
			return r.checked(gtx, n, true, func(gtx layout.Context) layout.Dimensions {
				return r.fieldLabel(gtx, n, func(gtx layout.Context) layout.Dimensions { return r.longTextField(gtx, seq, n) })
			})
		}
		return r.checked(gtx, n, false, func(gtx layout.Context) layout.Dimensions {
			return r.fieldLabel(gtx, n, func(gtx layout.Context) layout.Dimensions { return r.textField(gtx, seq, n) })
		})
	case "CheckBox":
		return r.checked(gtx, n, true, func(gtx layout.Context) layout.Dimensions { return r.checkBox(gtx, seq, n) })
	case "Slider":
		return r.checked(gtx, n, true, func(gtx layout.Context) layout.Dimensions { return r.slider(gtx, seq, n) })
	case "ChoicePicker":
		return r.checked(gtx, n, true, func(gtx layout.Context) layout.Dimensions { return r.choicePicker(gtx, seq, n) })
	case "ColorPicker":
		return r.colorPicker(gtx, seq, n)
	case "FileChooser":
		return r.fileChooser(gtx, seq, n)
	case "DateTimeInput":
		return r.checked(gtx, n, false, func(gtx layout.Context) layout.Dimensions { return r.dateTime(gtx, seq, n) })
	case "List":
		return r.list(gtx, seq, n)
	case "Card":
		return r.card(gtx, seq, n)
	case "Tabs":
		return r.tabsNode(gtx, seq, n)
	case "Modal":
		return r.modal(gtx, seq, n)
	case "ProgressBar":
		return r.progressBar(gtx, seq, n)
	case "Divider":
		return r.divider(gtx, n.Axis)
	case "Icon":
		return r.icon(gtx, n)
	case "Image":
		return r.picture(gtx, n)
	case "Terminal":
		d := r.terminal(gtx)
		r.placed = append(r.placed, placedAt{kind: placedTerminal, rect: image.Rectangle{Max: d.Size}})
		return d
	case "Surfaces":
		return r.place(gtx, n)
	}
	return layout.Dimensions{}
}

// flex lays out a Row or a Column as Gio's layout.Flex does: the
// children with no weight first, each at its own size, then those with
// a weight share what is left by weight. justify shares the space up to
// the minimum size, as Flex's Spacing does [S13]. A Row that is not
// itself in a Row fills the width that it has, as A2UI's basic catalog
// says of a Row, so its justify has space to share; a Row in a Row takes
// its own size, so that it leaves room for the ones after it [D: Claude,
// 2026-12-20]. align places the children across, as CSS's align-items,
// which A2UI's guide maps it to (B32): stretch makes each child as wide
// across as the flex, which is its least size across or its widest
// child, whichever is more; start, center and end keep each child's own
// size. A Button's label and a Card's child are one child in a stretch
// flex, which gives it the least size of its place, as before B32. It is
// written here, not taken from Flex, so that the renderer knows where
// each child lands (renderer.placed).
func (r *renderer) flex(gtx layout.Context, seq uint64, axis layout.Axis, justify, align string, kids []*uiview.Node) layout.Dimensions {
	main := func(p image.Point) int { return axis.Convert(p).X }
	cross := func(p image.Point) int { return axis.Convert(p).Y }
	at := func(m, c int) image.Point { return axis.Convert(image.Pt(m, c)) }
	maxMain, maxCross := main(gtx.Constraints.Max), cross(gtx.Constraints.Max)
	minMain, minCross := main(gtx.Constraints.Min), cross(gtx.Constraints.Min)
	if axis == layout.Horizontal && !r.inRow {
		// A2UI: "Ensure it fills the available width" (Row).
		minMain = maxMain
	}
	inRow := r.inRow
	r.inRow = axis == layout.Horizontal
	defer func() { r.inRow = inRow }()

	// Each child's placed rectangles are kept with it, from its own top
	// left, and added in the children's order once each child's place is
	// known: a child can be drawn more than once (stretch, spans).
	type laid struct {
		call   op.CallOp
		size   image.Point
		placed []placedAt
	}
	out := make([]laid, len(kids))
	draw := func(i int, cs layout.Constraints) {
		g := gtx
		g.Constraints = cs
		from := len(r.placed)
		m := op.Record(gtx.Ops)
		d := r.node(g, seq, kids[i])
		out[i] = laid{call: m.Stop(), size: d.Size, placed: slices.Clone(r.placed[from:])}
		r.placed = r.placed[:from]
	}
	// A Divider whose line runs across the flex, a vertical one in a
	// Row or a horizontal one in a Column, is as long as the flex is
	// across. That length is known only once the others are drawn, so it
	// is drawn last (spans).
	spans := func(k *uiview.Node) bool {
		return k.Type == "Divider" && k.Weight <= 0 && (k.Axis == "vertical") == (axis == layout.Horizontal)
	}
	// leastCross is a child's least size across on its first draw: the
	// flex's own least size when it stretches, so that a child that is
	// alone needs no second draw, and none for the others.
	leastCross := 0
	if align == "stretch" {
		leastCross = minCross
	}
	// least is each child's least length along the flex: what the Lists
	// in it keep (renderer.least). A child with no weight gets its room
	// less what the children still to draw keep (view.Room), and those
	// with a weight share what is left, each at least its least
	// (view.Shares). So a List never gets no room after its siblings,
	// and what does not fit is cut where the surface ends (ui.md §7,
	// §11). A flex with no bound along its axis, as in a List's row,
	// has room for all.
	least := make([]int, len(kids))
	reserve := 0
	if maxMain < unbounded {
		for i, k := range kids {
			least[i] = r.least(gtx, seq, k, axis)
			reserve += least[i]
		}
	}
	used := 0
	var weights []float32
	var weighted []int
	for i, k := range kids {
		if k.Weight > 0 {
			weights = append(weights, k.Weight)
			weighted = append(weighted, least[i])
			continue
		}
		reserve -= least[i]
		if spans(k) {
			// Its thickness, which does not depend on its length; the
			// length that this draw gives is not used.
			draw(i, layout.Constraints{Max: at(max(maxMain-used, 0), maxCross)})
			used += main(out[i].size)
			continue
		}
		draw(i, layout.Constraints{Min: at(0, leastCross), Max: at(uiview.Room(maxMain-used, reserve, least[i]), maxCross)})
		used += main(out[i].size)
	}
	if len(weights) > 0 {
		shares := uiview.Shares(maxMain-used, weights, weighted)
		j := 0
		for i, k := range kids {
			if k.Weight <= 0 {
				continue
			}
			size := shares[j]
			j++
			draw(i, layout.Constraints{Min: at(size, leastCross), Max: at(size, maxCross)})
			used += main(out[i].size)
		}
	}
	// justify follows CSS's justify-content, which A2UI's guide maps it
	// to [A2UI basic_catalog_implementation_guide.md, Row]: stretch is
	// start in a flex box, as CSS says, since a child grows by its weight.
	space := max(minMain-used, 0)
	before, between := 0, 0
	switch n := len(kids); justify {
	case "end":
		before = space
	case "center":
		before = space / 2
	case "spaceBetween":
		if n > 1 {
			between = space / (n - 1)
		}
	case "spaceAround":
		if n > 0 {
			between = space / n
			before = between / 2
		}
	case "spaceEvenly":
		between = space / (n + 1)
		before = between
	}
	size := minCross
	for i, l := range out {
		if !spans(kids[i]) {
			size = max(size, cross(l.size))
		}
	}
	for i, k := range kids {
		// A spanning Divider, and with stretch a child that is narrower
		// across than the flex, is drawn again at the flex's size across,
		// with its size along kept. A child that already had the flex's
		// size as its least size and is narrower, such as a Text, which
		// takes its own size, would come out the same: it is not drawn
		// again.
		if spans(k) || align == "stretch" && cross(out[i].size) < size && leastCross < size {
			m := main(out[i].size)
			draw(i, layout.Constraints{Min: at(m, size), Max: at(m, size)})
		}
	}
	pos := before
	for i, l := range out {
		if i > 0 {
			pos += between
		}
		across := 0
		switch align {
		case "center":
			across = (size - cross(l.size)) / 2
		case "end":
			across = size - cross(l.size)
		}
		off := at(pos, across)
		for _, p := range l.placed {
			p.rect = p.rect.Add(off)
			r.placed = append(r.placed, p)
		}
		t := op.Offset(off).Push(gtx.Ops)
		l.call.Add(gtx.Ops)
		t.Pop()
		pos += main(l.size)
	}
	return layout.Dimensions{Size: at(max(pos, minMain), size)}
}

// text draws the runs of a Text in colour c, in the size and weight of
// the theme's tokens for the variant (theme.Text, ui.md §7.2), wrapped to
// the width. A text with no marks is one label, as before B12; one with
// marks is one label for each run on each line (marked). A chip is on a
// small rounded fill of its own.
func (r *renderer) text(gtx layout.Context, runs []markdown.Run, variant string, c color.NRGBA) layout.Dimensions {
	th := r.f.th
	ts := th.Text(variant)
	size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
	label := func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: c}.Add(gtx.Ops)
		material := m.Stop()
		gtx.Constraints.Min = image.Point{}
		if len(runs) > 1 || len(runs) == 1 && runs[0].Style != 0 {
			return r.marked(gtx, runs, ts, size, material)
		}
		s := markdown.Plain(runs)
		return widget.Label{}.Layout(gtx, r.shaper, r.runFace(ts, 0), size, s, material)
	}
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		if variant != "chip" {
			return label(gtx)
		}
		gtx.Constraints.Min = image.Point{}
		x, y := padding(th.Pad, th.ChipPad)
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: y, Bottom: y, Left: x, Right: x}.Layout(gtx, label)
		call := m.Stop()
		rr := gtx.Dp(unit.Dp(float32(th.ChipRadius)))
		paint.FillShape(gtx.Ops, r.flat(th.SurfaceContainerHigh), clip.UniformRRect(image.Rectangle{Max: dims.Size}, rr).Op(gtx.Ops))
		call.Add(gtx.Ops)
		return dims
	})
}

// runFace is the face of a run of style st in a Text of the style ts,
// from the theme (B12): the UI's font, or the terminal's for code; the
// Text's weight, or typography.strong.weight for bold (theme.Strong);
// and the italic style for italic. Gio's weights are CSS's less 400:
// font.Normal is 0.
func (r *renderer) runFace(ts theme.TextStyle, st markdown.Style) font.Font {
	role, w := roleUI, ts.Weight
	if st&markdown.Code != 0 {
		role = roleTerminal
	}
	if st&markdown.Bold != 0 {
		w = r.f.th.Strong(w)
	}
	f := r.face(role)
	f.Weight = font.Weight(w - 400)
	if st&markdown.Italic != 0 {
		f.Style = font.Italic
	}
	return f
}

// marked draws the runs of a Text with marks, one label for each run on
// each line (B12, §4.1 of docs/plans/base-catalog-and-themes.md). The
// runs flow as words do: a line breaks after a space, at a line feed,
// or inside a word that is wider than the line, where the label wraps
// it. The labels of a line sit on one baseline. A code run is on
// code.fill with the corner radius.code and code.padding at its sides
// (theme.Code).
func (r *renderer) marked(gtx layout.Context, runs []markdown.Run, ts theme.TextStyle, size unit.Sp, material op.CallOp) layout.Dimensions {
	maxW := gtx.Constraints.Max.X
	code := r.f.th.Code()
	padX, padY := padding(r.f.th.Pad, code.Pad)
	px, py := gtx.Dp(padX), gtx.Dp(padY)
	// lay is a label of s in face f no wider than w, recorded: its size
	// and its ops, which draw it where they are added. Its height is not
	// bounded, so a measure near the end of the place is still true; the
	// node's constraints cut the whole text (renderer.node).
	lay := func(f font.Font, s string, w int) (layout.Dimensions, op.CallOp) {
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(max(w, 0), unbounded)}
		m := op.Record(gtx.Ops)
		d := widget.Label{}.Layout(g, r.shaper, f, size, s, material)
		return d, m.Stop()
	}
	type seg struct {
		run  int
		text strings.Builder
		x    int
	}
	var lines [][]*seg
	line, x := []*seg{}, 0
	newLine := func() {
		lines = append(lines, line)
		line, x = []*seg{}, 0
	}
	// The pieces of all runs, in order, each measured once: its advance,
	// and its width without the spaces after it, which may hang past the
	// line's end. A line breaks only before a piece that follows a space
	// or a line feed, so a word whose runs differ, such as "**a**b",
	// stays whole.
	type piece struct {
		run       int
		text      string
		adv, fit  int
		newLine   bool
		breakable bool
	}
	var pieces []piece
	after := true
	for i, run := range runs {
		f := r.runFace(ts, run.Style)
		for _, w := range words(run.Text) {
			if w == "\n" {
				pieces = append(pieces, piece{run: i, newLine: true})
				after = true
				continue
			}
			fit, _ := lay(f, strings.TrimRight(w, " "), unbounded)
			adv, _ := lay(f, w, unbounded)
			pieces = append(pieces, piece{run: i, text: w, adv: adv.Size.X, fit: fit.Size.X, breakable: after})
			after = strings.HasSuffix(w, " ")
		}
	}
	// side is the space that a piece of run i adds when it starts a
	// label on its line: the sides of a code run's fill.
	side := func(i int) int {
		if runs[i].Style&markdown.Code != 0 {
			return 2 * px
		}
		return 0
	}
	for k := 0; k < len(pieces); {
		if pieces[k].newLine {
			newLine()
			k++
			continue
		}
		// The word: this piece and the ones that follow it with no space
		// between. It goes on a new line when it does not fit on this one.
		end, width, prev := k+1, 0, -1
		if len(line) > 0 {
			prev = line[len(line)-1].run
		}
		for end < len(pieces) && !pieces[end].newLine && !pieces[end].breakable {
			end++
		}
		for j := k; j < end; j++ {
			if pieces[j].run != prev {
				width += side(pieces[j].run)
			}
			prev = pieces[j].run
			if j == end-1 {
				width += pieces[j].fit
			} else {
				width += pieces[j].adv
			}
		}
		if x > 0 && x+width > maxW {
			newLine()
		}
		for j := k; j < end; j++ {
			p := pieces[j]
			if len(line) == 0 || line[len(line)-1].run != p.run {
				x += side(p.run)
				line = append(line, &seg{run: p.run, x: x - side(p.run)})
			}
			line[len(line)-1].text.WriteString(p.text)
			x += p.adv
		}
		k = end
	}
	lines = append(lines, line)
	// An empty line is as high as a space of the Text.
	// A line after another is as far below it as the lines of one
	// label are (pitch), so a text with marks has the line spacing of
	// one without; a line that is higher, such as a long word that
	// wraps, adds what it has over one line.
	blank, _ := lay(r.runFace(ts, 0), "x", unbounded)
	two, _ := lay(r.runFace(ts, 0), "x\nx", unbounded)
	pitch := two.Size.Y - blank.Size.Y
	y, width := 0, 0
	for li, l := range lines {
		type drawn struct {
			d    layout.Dimensions
			call op.CallOp
			s    *seg
		}
		var ds []drawn
		ascent, descent := 0, 0
		if len(l) == 0 {
			ascent, descent = blank.Size.Y-blank.Baseline, blank.Baseline
		}
		for _, s := range l {
			st := runs[s.run].Style
			left := 0
			if st&markdown.Code != 0 {
				left = px
			}
			d, call := lay(r.runFace(ts, st), s.text.String(), maxW-s.x-2*left)
			ds = append(ds, drawn{d, call, s})
			ascent, descent = max(ascent, d.Size.Y-d.Baseline+py), max(descent, d.Baseline+py)
		}
		for _, dr := range ds {
			top := y + ascent - (dr.d.Size.Y - dr.d.Baseline)
			left := 0
			if runs[dr.s.run].Style&markdown.Code != 0 {
				left = px
				rect := image.Rect(dr.s.x, top-py, dr.s.x+dr.d.Size.X+2*px, top+dr.d.Size.Y+py)
				rr := gtx.Dp(unit.Dp(float32(code.Radius)))
				paint.FillShape(gtx.Ops, r.flat(code.Fill), clip.UniformRRect(rect, rr).Op(gtx.Ops))
			}
			t := op.Offset(image.Pt(dr.s.x+left, top)).Push(gtx.Ops)
			dr.call.Add(gtx.Ops)
			t.Pop()
			width = max(width, dr.s.x+dr.d.Size.X+2*left)
		}
		if li == len(lines)-1 {
			y += ascent + descent
		} else {
			y += ascent + descent - blank.Size.Y + pitch
		}
	}
	return layout.Dimensions{Size: image.Pt(min(width, maxW), y)}
}

// words cuts s into the pieces that a line can break after: each word
// with the spaces after it, and "\n" alone for each line feed.
func words(s string) []string {
	var out []string
	for s != "" {
		if s[0] == '\n' {
			out = append(out, "\n")
			s = s[1:]
			continue
		}
		end := strings.IndexAny(s, " \n")
		if end < 0 {
			end = len(s)
		}
		for end < len(s) && s[end] == ' ' {
			end++
		}
		out = append(out, s[:end])
		s = s[end:]
	}
	return out
}

// card draws a Card: its one child with card.padding round it, on a fill
// or inside an edge, as card.shape says, with the corner radius.card
// (theme.Card, ui.md §7, §7.2). No shadow in v1 (§4.1 of
// docs/plans/base-catalog-and-themes.md).
func (r *renderer) card(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	th := r.f.th
	st := th.Card()
	side, top := padding(th.Pad, st.Pad)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		sx, ty := gtx.Dp(side), gtx.Dp(top)
		g := gtx
		g.Constraints.Max = image.Pt(max(gtx.Constraints.Max.X-2*sx, 0), max(gtx.Constraints.Max.Y-2*ty, 0))
		g.Constraints.Min = image.Pt(max(gtx.Constraints.Min.X-2*sx, 0), max(gtx.Constraints.Min.Y-2*ty, 0))
		fill := color.NRGBA{}
		if st.Fill.A != 0 {
			fill = r.flat(st.Fill)
		}
		ground := r.ground
		if fill.A != 0 {
			r.ground = fill
		}
		from := len(r.placed)
		m := op.Record(gtx.Ops)
		d := r.flex(g, seq, layout.Vertical, "start", "stretch", n.Children)
		call := m.Stop()
		r.ground = ground
		r.moved(from, image.Pt(sx, ty))
		size := gtx.Constraints.Constrain(image.Pt(d.Size.X+2*sx, d.Size.Y+2*ty))
		rect := image.Rectangle{Max: size}
		rr := gtx.Dp(unit.Dp(float32(st.Radius)))
		if fill.A != 0 {
			paint.FillShape(gtx.Ops, fill, clip.UniformRRect(rect, rr).Op(gtx.Ops))
		}
		if st.Edge.A != 0 {
			edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(st.Width))), r.flat(st.Edge))
		}
		t := op.Offset(image.Pt(sx, ty)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
		return layout.Dimensions{Size: size}
	})
}

// divider draws a Divider: a line of divider.thickness in the colour of
// a hairline edge, across its place on its axis, with spacing.pad round
// it (ui.md §7, §7.2). It is as long as its place lets it be: the
// constraint's maximum, or its minimum where the maximum is unbounded,
// as in a List's main axis. A flex gives a Divider that runs across it
// the flex's own size (flex).
func (r *renderer) divider(gtx layout.Context, axis string) layout.Dimensions {
	th := r.f.th
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		w := max(gtx.Dp(unit.Dp(float32(th.DividerThickness))), 1)
		long := func(lo, hi int) int {
			if hi >= unbounded {
				return lo
			}
			return hi
		}
		size := image.Pt(long(gtx.Constraints.Min.X, gtx.Constraints.Max.X), w)
		if axis == "vertical" {
			size = image.Pt(w, long(gtx.Constraints.Min.Y, gtx.Constraints.Max.Y))
		}
		size = gtx.Constraints.Constrain(size)
		paint.FillShape(gtx.Ops, r.flat(th.DividerColour()), clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	})
}

// unbounded is the size from which a constraint has no bound: Gio's
// List gives its children an infinite main axis as a very large int.
const unbounded = 1 << 24

// outline draws the edge of a surface's panel rect, with the corner rr,
// inside it: the focus ring (border.focus in color.focus) when the
// surface has the focus, else the hairline edge (border.edge in
// color.outline-variant) (ui.md §7.2, §12). The frame keeps its trust
// colour inside the ring.
func (r *renderer) outline(gtx layout.Context, rect image.Rectangle, rr int, focus bool) {
	th := r.f.th
	if focus {
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Ring))), th.Focus)
		r.wd.ringNow = r.wd.focus.At()
		return
	}
	edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(th.OutlineVariant))
}

// padding is the space p, multiples of pad, in dp: at each side, and
// above and below.
func padding(pad float64, p theme.Padding) (x, y unit.Dp) {
	return unit.Dp(float32(p.X) * float32(pad)), unit.Dp(float32(p.Y) * float32(pad))
}

// glow draws a soft glow of the focus colour round rect, out to room
// pixels from it, over the place's color.surface: effect.glow.steps
// rings, the first at effect.glow.alpha, that fade out.
func (r *renderer) glow(gtx layout.Context, rect image.Rectangle, rr, room int) {
	th := r.f.th
	if room <= 0 {
		return
	}
	steps := int(th.GlowSteps)
	step := max(room/steps, 1)
	for i := steps; i >= 1; i-- {
		out := i * step
		if out > room {
			continue
		}
		a := th.GlowAlpha * float64(steps-i+1) / float64(steps)
		c := mix(th.Focus, th.Surface, a)
		shape := clip.UniformRRect(rect.Inset(-out), rr+out)
		paint.FillShape(gtx.Ops, c, shape.Op(gtx.Ops))
	}
}

// edgeLine draws a line of width w just inside the rounded rectangle
// rect with corner rr: a stroke of twice the width on its outline, cut
// to the rectangle, so that nothing draws outside it.
func edgeLine(gtx layout.Context, rect image.Rectangle, rr, w int, c color.NRGBA) {
	if w <= 0 {
		return
	}
	shape := clip.UniformRRect(rect, rr)
	defer shape.Push(gtx.Ops).Pop()
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(2 * w)}.Op())
}

// panel is the colour of a surface's panel as it shows: the translucent
// color.surface-container over the opaque color.surface (ui.md §7.2).
func (r *renderer) panel() color.NRGBA {
	return over(r.f.th.SurfaceContainer, r.f.th.Surface)
}

// flat is c over the panel, opaque. Gio blends a translucent colour in
// linear light, which makes a faint white much brighter than the
// mockup's (whiteOver), so the renderer mixes in sRGB itself.
func (r *renderer) flat(c color.NRGBA) color.NRGBA {
	if r.ground.A != 0 {
		return over(c, r.ground)
	}
	return over(c, r.panel())
}

// over is c over the opaque b, mixed in sRGB, opaque.
func over(c, b color.NRGBA) color.NRGBA {
	return mix(color.NRGBA{R: c.R, G: c.G, B: c.B, A: 0xff}, b, float64(c.A)/0xff)
}

// inset draws w with the theme's pad (spacing.pad) on each side, and
// moves its buttons with it.
func (r *renderer) inset(gtx layout.Context, w layout.Widget) layout.Dimensions {
	start := len(r.placed)
	pad := unit.Dp(float32(r.f.th.Pad))
	d := layout.UniformInset(pad).Layout(gtx, w)
	p := gtx.Dp(pad)
	r.moved(start, image.Pt(p, p))
	return d
}

// button draws a Button and sends its action when it is clicked. Its
// Clickable takes no keyboard focus: the terminal asks for the focus in
// every frame (input.go), so after a press the keys still go where they
// went before it (ui.md §12).
func (r *renderer) button(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	c, ok := d.clicks[k]
	if !ok {
		c = new(widget.Clickable)
		d.clicks[k] = c
	}
	for c.Clicked(gtx) {
		r.hit = true
		r.press(r.wd, seq, n)
	}
	if c.Pressed() {
		r.hit = true
	}
	// The variant's tokens (theme.Button, ui.md §7.2): a fill, or none,
	// an edge, or none, the colours of the text in it, its corner and
	// its least height. A row that the keyboard selects takes the tint of
	// the focus colour, and a row under the pointer or pressed a lighter
	// one; a filled button gets lighter under the pointer (ui.md §12)
	// [D: Dan, 2026-12-16, step 26 (8)]. A selected Button that is not a
	// row gets the focus ring's line on its edge, because a tint does not
	// show on a fill [D: Claude].
	th := r.f.th
	if n.Invalid {
		// A Button whose checks fail is disabled: it draws at
		// state.disabled.alpha, and takes no press (pressButton)
		// [A2UI web_core's Button].
		defer paint.PushOpacity(gtx.Ops, float32(th.DisabledAlpha)).Pop()
	}
	st := th.Button(n.Variant)
	bg := color.NRGBA{}
	if st.Fill.A != 0 {
		bg = r.flat(st.Fill)
	}
	selected := seq != 0 && d.selected(seq, n.Key)
	switch {
	case selected && st.Row:
		bg = r.flat(th.Tint())
	case c.Hovered() || c.Pressed():
		switch {
		case st.Row:
			bg = r.flat(th.HoverTint())
		case bg.A != 0:
			bg = whiteOver(bg, th.ButtonHover)
		}
	}
	// The space round the label: a row's or a button's
	// (control.padding.*).
	side, top := padding(th.Pad, th.RowPad)
	if !st.Row {
		side, top = padding(th.Pad, th.ButtonPad)
	}
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		if st.Row {
			// A row takes the width, so its tint does and a spaceBetween
			// in its label spreads.
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		start := len(r.placed)
		dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			m := op.Record(gtx.Ops)
			on := r.on
			r.on = &st
			minH := min(gtx.Dp(unit.Dp(float32(st.Height))), gtx.Constraints.Max.Y)
			sx, ty := gtx.Dp(side), gtx.Dp(top)
			g := gtx
			g.Constraints.Max = image.Pt(max(gtx.Constraints.Max.X-2*sx, 0), max(gtx.Constraints.Max.Y-2*ty, 0))
			g.Constraints.Min = image.Pt(max(gtx.Constraints.Min.X-2*sx, 0), 0)
			from := len(r.placed)
			inner := op.Record(gtx.Ops)
			d := r.flex(g, seq, layout.Vertical, "start", "stretch", n.Children)
			innerCall := inner.Stop()
			size := gtx.Constraints.Constrain(image.Pt(d.Size.X+2*sx, max(d.Size.Y+2*ty, minH)))
			// The label is centred in the least height.
			off := image.Pt(sx, (size.Y-d.Size.Y)/2)
			t := op.Offset(off).Push(gtx.Ops)
			innerCall.Add(gtx.Ops)
			t.Pop()
			r.moved(from, off)
			r.on = on
			call := m.Stop()
			rect := image.Rectangle{Max: size}
			rr := gtx.Dp(unit.Dp(float32(st.Radius)))
			if bg.A != 0 {
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, rr).Op(gtx.Ops))
			}
			if st.Edge.A != 0 {
				edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(st.Edge))
			}
			if selected && !st.Row {
				edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Ring))), th.Focus)
			}
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: size}
		})
		// A button inside a button's label is not one the harness
		// clicks: the outer one takes the press.
		r.placed = r.placed[:start]
		p := placedAt{kind: placedButton, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}}
		// Only the harness reads it, so it is made only with the
		// driver on. A surface with an obscured TextField logs no
		// context: it can hold the field's text (ui.md §5.6).
		if ctx := n.Action.Context; seq != 0 && drv.On() && !d.drawn[seq].obscured && ctx.Kind == a2ui.Object && len(ctx.O) > 0 {
			p.context = string(a2ui.AppendValueJSON(nil, ctx))
		}
		r.placed = append(r.placed, p)
		return dims
	})
}

// logSurfaceButtons writes to the key log where each surface's Button is
// when it moves: in a session's window from the top left of the layout's
// area below the bar, in a surface's own window from its top left. The
// harness clicks it there (scripts/gui-smoke.sh).
func (d *uiWidgets) logSurfaceButtons(bs []placedAt) {
	seen := map[nodeKey]bool{}
	for _, b := range bs {
		// The layout's own Buttons, seq 0, are not surfaces' (ui.md
		// §12): only the driver finds them.
		if b.kind != placedButton && b.kind != placedEye && b.kind != placedCheck && b.kind != placedSlider || b.key.seq == 0 {
			continue
		}
		seen[b.key] = true
		at := fmt.Sprintf("rect=%d,%d-%d,%d", b.rect.Min.X, b.rect.Min.Y, b.rect.Max.X, b.rect.Max.Y)
		if d.buttons[b.key] != b.context+at {
			d.buttons[b.key] = b.context + at
			keylogf("surface button id=%d source=%s %s", b.key.seq, a2ui.LogID(b.source), at)
			if b.context != "" {
				keylogf("surface row id=%d source=%s context=%s %s", b.key.seq, a2ui.LogID(b.source), b.context, at)
			}
		}
	}
	for k := range d.buttons {
		if !seen[k] {
			delete(d.buttons, k)
		}
	}
}

// pressed sends a press of n's action to the client (ui.md §6), or logs
// why not; a FileChooser's row chooses (pressButton). A press on a Button of the local layout, seq 0, does its
// local action instead (ui.md §12); only the session's window draws the
// layout, so only its event loop gets here with seq 0. The surfaces' own
// windows call it too, with their own widget state d: for them it uses
// only the channel and the log.
func (w *window) pressed(d *uiWidgets, seq uint64, n *uiview.Node) {
	if seq == 0 {
		keylogf("layout press id=%s", a2ui.LogID(n.ID))
		w.localAction(n.Action.Name, true)
		return
	}
	w.pressButton(d, seq, n, "press")
}

// textField draws a TextField: a box the width of its place with its
// text, or its label while it is empty (ui.md §7). An obscured one shows
// a dot for each character, and an eye at its end that shows the text or
// hides it again (ui.md §5.6). The eye is the renderer's own: it is no
// node of the surface, no action goes to the owner for it, and the
// owner can neither press it nor hide it. A click on the field selects
// it, so that the keys type into it, and puts its caret there; the click
// also gives its surface the focus. The text is on one line that
// scrolls to keep the caret in view (B34, caret.go).
func (r *renderer) textField(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	fc := d.caretOf(k)
	obscure := n.Variant == "obscured"
	var eye *widget.Clickable
	if obscure {
		var ok bool
		if eye, ok = d.eyes[k]; !ok {
			eye = new(widget.Clickable)
			d.eyes[k] = eye
		}
		for eye.Clicked(gtx) {
			// A press on the eye is no press on a Button of the
			// surface, but it keeps the focus where it is.
			r.hit = true
			d.toggleEye(seq, n)
		}
	}
	th := r.f.th
	value, invalid := d.fieldShown(seq, n)
	// A failed check has the error edge too (checked).
	invalid = invalid || n.Invalid
	shown, colour := value, th.TextColour("body", nil)
	switch {
	case value == "":
		shown, colour = emptyText(n), th.FieldPlaceholder
	case obscure && !d.revealed[k]:
		shown = strings.Repeat(secret.Dot, utf8.RuneCountInString(value))
	}
	// selected says that the field has the keys: its ring and its
	// caret show. onRow says that it is selected on its List's row only,
	// so it takes the row's tint (B35).
	selected := seq != 0 && d.typing(seq, n.Key)
	onRow := seq != 0 && d.selected(seq, n.Key) && !selected
	side, top := padding(th.Pad, th.FieldPad)
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		// The field takes the width of its place, as a row does.
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		sx, ty := gtx.Dp(side), gtx.Dp(top)
		ts := th.Text("body")
		f := r.face(roleUI)
		f.Weight = font.Weight(ts.Weight - 400)
		size := unit.Sp(ts.SizeSp(gtx.Metric.PxPerSp))
		// The eye is a square of the line's height at the field's end.
		line := int(float64(gtx.Sp(size)) * th.LineHeight)
		eyeW := 0
		if obscure {
			eyeW = line + sx
		}
		room := max(gtx.Constraints.Max.X-2*sx-eyeW, 0)
		cm := op.Record(gtx.Ops)
		paint.ColorOp{Color: colour}.Add(gtx.Ops)
		material := cm.Stop()
		// The value on one line that scrolls to the caret (B34); the
		// label, while the field is empty, cut to the room as before.
		var t shaped
		runes := 0
		if value == "" {
			t = r.shapeText(gtx, f, size, "", room, material)
			g := gtx
			g.Constraints = layout.Constraints{Max: image.Pt(room, max(gtx.Constraints.Max.Y-2*ty, 0))}
			m := op.Record(gtx.Ops)
			ld := widget.Label{MaxLines: 1}.Layout(g, r.shaper, f, size, shown, material)
			t.paint, t.size = m.Stop(), ld.Size
		} else {
			t = r.shapeText(gtx, f, size, shown, unbounded, material)
			runes = utf8.RuneCountInString(value)
		}
		textH := max(t.size.Y, line)
		sz := gtx.Constraints.Constrain(image.Pt(gtx.Constraints.Max.X, textH+2*ty))
		rect := image.Rectangle{Max: sz}
		rr := gtx.Dp(unit.Dp(float32(th.ButtonRadius)))
		if onRow {
			paint.FillShape(gtx.Ops, r.flat(th.Tint()), clip.UniformRRect(rect, rr).Op(gtx.Ops))
		}
		edgeLine(gtx, rect, rr, gtx.Dp(unit.Dp(float32(th.Edge))), r.flat(th.Outline))
		ring := 0
		if selected {
			ring = gtx.Dp(unit.Dp(float32(th.Ring)))
			edgeLine(gtx, rect, rr, ring, th.Focus)
		}
		if invalid {
			// A number field whose text is no number, or a field
			// with a failed check: an edge of the error colour,
			// inside the focus ring when the field is selected, so
			// that both show (ui.md §7.2).
			edgeLine(gtx, rect.Inset(ring), max(rr-ring, 0), gtx.Dp(unit.Dp(float32(th.FieldErrorEdge))), th.Error)
		}
		anchor, at := d.caretAt(seq, n, runes)
		cw := r.caretWidth(line)
		if selected {
			// The least scroll that shows the caret.
			cx, _ := t.ix.Pos(at)
			x := int(math.Round(float64(cx)))
			fc.scroll = min(fc.scroll, x)
			fc.scroll = max(fc.scroll, x+cw-room)
		}
		fc.scroll = min(max(fc.scroll, 0), max(t.size.X+cw-room, 0))
		fc.reveal = false
		origin := image.Pt(sx-fc.scroll, (sz.Y-t.size.Y)/2)
		fc.ix, fc.shown, fc.runes, fc.relayout, fc.origin = t.ix, caret.Shown{}, runes, nil, layout.FPt(origin)
		area := clip.Rect{Min: image.Pt(sx, 0), Max: image.Pt(sx+room, sz.Y)}.Push(gtx.Ops)
		o := op.Offset(origin).Push(gtx.Ops)
		if selected {
			r.drawSelection(gtx, t.ix, anchor, at)
		}
		t.paint.Add(gtx.Ops)
		if selected {
			r.drawCaret(gtx, t.ix, at, cw)
		}
		o.Pop()
		area.Pop()
		r.fieldPointer(gtx, seq, n, fc, sz)
		dims := layout.Dimensions{Size: sz}
		if seq != 0 {
			r.placed = append(r.placed, placedAt{kind: placedField, key: k, source: n.ID, rect: image.Rectangle{Max: dims.Size}})
		}
		if obscure {
			at := image.Pt(max(dims.Size.X-sx-line, 0), (dims.Size.Y-line)/2)
			t := op.Offset(at).Push(gtx.Ops)
			g := gtx
			g.Constraints = layout.Exact(image.Pt(line, line))
			eye.Layout(g, func(gtx layout.Context) layout.Dimensions {
				if path, box, ok := r.iconPath(eyeIcon(d.revealed[k]), nil); ok {
					drawIcon(gtx, path, box, line, th.TextColour("caption", nil))
				}
				return layout.Dimensions{Size: image.Pt(line, line)}
			})
			t.Pop()
			p := placedAt{kind: placedEye, key: nodeKey{seq, n.Key}, source: n.ID + driver.EyeSuffix, rect: image.Rectangle{Min: at, Max: at.Add(image.Pt(line, line))}}
			if seq != 0 {
				r.placed = append(r.placed, p)
			}
		}
		return dims
	})
}

// fieldLabel draws the TextField n with draw. A field with a placeholder
// shows its label above it, as a Text of the body variant, because the
// placeholder takes the label's place in the empty field (B36). A field
// with none draws as before: its label is the text in the empty field.
func (r *renderer) fieldLabel(gtx layout.Context, n *uiview.Node, draw layout.Widget) layout.Dimensions {
	if n.Placeholder == "" || n.Text == "" {
		return draw(gtx)
	}
	g := gtx
	g.Constraints.Min = image.Point{}
	ld := r.inset(g, func(gtx layout.Context) layout.Dimensions {
		return r.plainLabel(gtx, n.Text, "body", r.f.th.TextColour("body", r.on))
	})
	y := ld.Size.Y
	g = gtx
	g.Constraints.Max.Y = max(gtx.Constraints.Max.Y-y, 0)
	g.Constraints.Min.Y = 0
	start := len(r.placed)
	t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	fd := draw(g)
	t.Pop()
	r.moved(start, image.Pt(0, y))
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(max(ld.Size.X, fd.Size.X), y+fd.Size.Y))}
}

// emptyText is the text that the empty TextField n shows: its
// placeholder, or its label when it has none (B36).
func emptyText(n *uiview.Node) string {
	if n.Placeholder != "" {
		return n.Placeholder
	}
	return n.Text
}

// toggleEye shows the text of the obscured TextField n of the surface
// seq, or hides it again: a press on its eye.
func (d *uiWidgets) toggleEye(seq uint64, n *uiview.Node) {
	k := nodeKey{seq, n.Key}
	d.revealed[k] = !d.revealed[k]
	keylogf("surface field id=%d source=%s shown=%t", seq, a2ui.LogID(n.ID), d.revealed[k])
}

// selectField puts the selection on the TextField n of the surface seq,
// so that the keys type into it: a press on it. In a List's row, the
// press goes into the field (view.Into, B35).
func (d *uiWidgets) selectField(seq uint64, n *uiview.Node) {
	sel := uiview.Into(n, 0)
	if n.Type == "ChoicePicker" {
		sel = uiview.On(n)
	}
	d.setSelection(seq, d.parts(seq), sel)
}

// eyeIcon is the icon of an obscured TextField's eye: visibility, the
// press that shows the text, while the text is hidden, and
// visibilityOff, the press that hides it, while it shows (§4.1 of
// docs/plans/base-catalog-and-themes.md) [D: Claude, 2026-12-20: the icon
// of the desktops' own password fields].
func eyeIcon(revealed bool) string {
	if revealed {
		return "visibilityOff"
	}
	return "visibility"
}

// icon draws an Icon: its path in a square of icon.size, in the colour
// of the text round it, as A2UI's guide asks [A2UI
// basic_catalog_implementation_guide.md, Icon and "Text and Icon
// Contrast"]. A name comes from the theme's icon.set (internal/gui/icons),
// an svgPath from the surface, in its 24 by 24 box. An Icon whose bound
// value is neither a name nor a path keeps its square and draws nothing
// (internal/gui/view). It takes no input and is no stop (ui.md §12).
func (r *renderer) icon(gtx layout.Context, n *uiview.Node) layout.Dimensions {
	th := r.f.th
	return r.inset(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Dp(unit.Dp(float32(th.IconSize)))
		sq := gtx.Constraints.Constrain(image.Pt(size, size))
		side := min(sq.X, sq.Y)
		if path, box, ok := r.iconPath(n.Icon, n.Shape); ok {
			drawIcon(gtx, path, box, side, th.TextColour("body", r.on))
		}
		return layout.Dimensions{Size: sq}
	})
}

// iconPath is the path that draws the name, from the theme's set, or
// the surface's own shape, with its box.
func (r *renderer) iconPath(name string, shape svgpath.Path) (svgpath.Path, icons.Box, bool) {
	if shape != nil {
		return shape, icons.SVGPathBox, true
	}
	set, ok := icons.Lookup(r.f.th.IconSet)
	if !ok || name == "" {
		return nil, icons.Box{}, false
	}
	p, ok := set.Icon(name)
	return p, set.Box, ok
}

// drawIcon fills path, whose coordinates are in box, scaled to a square
// of side size from the top left, with c, by the non-zero rule, as SVG
// fills a path [SVG 1.1 §11.3]. It draws only inside the square, so a
// surface's path never draws over what is round it.
func drawIcon(gtx layout.Context, path svgpath.Path, box icons.Box, size int, c color.NRGBA) {
	if size <= 0 || box.W <= 0 || box.H <= 0 {
		return
	}
	defer clip.Rect{Max: image.Pt(size, size)}.Push(gtx.Ops).Pop()
	sx, sy := float64(size)/box.W, float64(size)/box.H
	at := func(p svgpath.Point) f32.Point {
		return f32.Pt(float32((p.X-box.X)*sx), float32((p.Y-box.Y)*sy))
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	for _, s := range path {
		switch s.Op {
		case svgpath.MoveTo:
			p.MoveTo(at(s.P[0]))
		case svgpath.LineTo:
			p.LineTo(at(s.P[0]))
		case svgpath.QuadTo:
			p.QuadTo(at(s.P[0]), at(s.P[1]))
		case svgpath.CubeTo:
			p.CubeTo(at(s.P[0]), at(s.P[1]), at(s.P[2]))
		case svgpath.Close:
			p.Close()
		}
	}
	paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
}

// act sends the action ev of the surface seq, from a press on its
// component source or from a key ("key", source root), to where it
// goes: a local surface acts on it here, and a remote one's goes to its
// owner (ui.md §6, §7.1, §7.4, §12). A key's action goes where a press
// goes, so a local surface's keys answer it as its buttons do.
//
// d is the widget state of the window of the press: its copy of the data
// model gives the press its mark and its edits (pressOf).
func (w *window) act(d *uiWidgets, seq uint64, ev a2ui.ActionEvent, source, how string) {
	ev = d.pressOf(seq, ev)
	// A press of a surface with an obscured TextField goes only to the
	// client's channel, whose pump zeroes it; on every other way it is
	// zeroed here, after a local surface took what it needs (ui.md
	// §5.6).
	sent := false
	defer func() {
		if !sent {
			ev.Wipe()
		}
	}()
	// The renderer sends no action that breaks a bound of ui.md §6, and
	// says so here, where the press is logged. The hosts list's press is
	// held to it too: a host that it gives is one that the UI takes.
	if err := ev.Check(); err != nil {
		uilogf("surface %s id=%d source=%s action=%s not sent: %v", how, seq, a2ui.LogID(source), a2ui.LogID(ev.Name), err)
		return
	}
	if seq == hosts.Seq {
		// A press on a host of the hosts list stays here: it is a local
		// surface, with no owner on a socket (ui.md §7.1). It opens that
		// host's sessions list.
		h, ok := hosts.Host(ev)
		keylogf("hosts %s host=%s", how, h)
		if ok {
			w.openSessions(h)
		}
		return
	}
	if w.pressPassphrase(seq, ev) {
		// A press on the passphrase question acts on it, here: moseygui
		// made it, and no owner gets it (ui.md §7.5).
		keylogf("passphrase %s id=%d source=%s action=%s", how, seq, a2ui.LogID(source), a2ui.LogID(ev.Name))
		return
	}
	if w.pressConsent(seq, ev) {
		// A press on the copy question answers it, here: moseygui made
		// it, and no owner gets it (ui.md §7.4).
		keylogf("consent %s id=%d source=%s action=%s", how, seq, a2ui.LogID(source), a2ui.LogID(ev.Name))
		return
	}
	if w.pressList(seq, ev, source) {
		// A press on a sessions list goes to that list's connection, not
		// the session's (ui.md §7.1).
		return
	}
	select {
	case w.uiDraw.presses <- ev:
		sent = true
		keylogf("surface %s id=%d source=%s action=%s", how, seq, a2ui.LogID(source), a2ui.LogID(ev.Name))
	default:
		uilogf("surface %s id=%d source=%s action=%s dropped: %d presses wait", how, seq, a2ui.LogID(source), a2ui.LogID(ev.Name), maxPresses)
	}
}

// list draws a List: its children from the top, or from the left when
// its direction is horizontal, scrolled. Its rows' Buttons are placed
// where this frame drew them, from the list's scroll position, so the
// focus and the key log know them as any other Button
// (logSurfaceButtons logs one again when the scroll moves it). A row
// that the list did not show this frame places nothing. A row of a
// horizontal list is at most as wide as the list, as A2UI's guide asks
// [A2UI basic_catalog_implementation_guide.md, List].
func (r *renderer) list(gtx layout.Context, seq uint64, n *uiview.Node) layout.Dimensions {
	k := nodeKey{seq, n.Key}
	d := r.wd
	d.used[k] = true
	axis := layout.Vertical
	if n.Axis == "horizontal" {
		axis = layout.Horizontal
	}
	l, ok := d.lists[k]
	if !ok || l.List.Axis != axis {
		l = &widget.List{List: layout.List{Axis: axis}}
		d.lists[k] = l
	}
	// align places the rows across, as in a flex (B32). stretch makes
	// each row as wide across as the list: its least size across, or its
	// widest shown row, if that is more, which a first layout with no
	// input measures; start, center and end keep each row's own size.
	l.List.Alignment = layout.Start
	switch n.Align {
	case "center":
		l.List.Alignment = layout.Middle
	case "end":
		l.List.Alignment = layout.End
	}
	stretch := 0
	if n.Align == "stretch" {
		stretch = r.widestRow(gtx, seq, n, l)
	}
	width := gtx.Constraints.Max.X
	// layRow draws the row i and keeps its placed rectangles in rows.
	// Gio lays out the rows in no fixed order (a scroll back lays out
	// the rows before First last), so each row's placed rectangles are
	// kept by its index, from its own top left, and moved once the list
	// says where each shown row is.
	layRow := func(gtx layout.Context, i int, rows map[int]listRow) layout.Dimensions {
		from := len(r.placed)
		if axis == layout.Horizontal {
			gtx.Constraints.Max.X = width
		}
		// A stretched row's size across is fixed, least and most, as in
		// a flex: Gio's Inset keeps the least size, so a least size alone
		// would make a padded row grow by its pad.
		if stretch > 0 {
			if axis == layout.Vertical {
				c := min(max(stretch, gtx.Constraints.Min.X), gtx.Constraints.Max.X)
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = c, c
			} else {
				c := min(max(stretch, gtx.Constraints.Min.Y), gtx.Constraints.Max.Y)
				gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = c, c
			}
		}
		d := r.node(gtx, seq, n.Children[i])
		rows[i] = listRow{placed: slices.Clone(r.placed[from:]), size: axis.Convert(d.Size).X}
		r.placed = r.placed[:from]
		return d
	}
	if row, ok := d.movedRow(seq, n); ok {
		// A key moved the selection, maybe out of view (ui.md §12).
		r.revealFocus(gtx, n, l, row, layRow)
	}
	start := len(r.placed)
	rows := map[int]listRow{}
	dims := l.List.Layout(gtx, len(n.Children), func(gtx layout.Context, i int) layout.Dimensions {
		return layRow(gtx, i, rows)
	})
	r.placed = r.placed[:start]
	pos := l.List.Position
	area := image.Rectangle{Max: dims.Size}
	at := -pos.Offset
	for i := pos.First; i < pos.First+pos.Count; i++ {
		rw, ok := rows[i]
		if !ok {
			break
		}
		for _, p := range rw.placed {
			p.rect = p.rect.Add(axis.Convert(image.Pt(at, 0))).Intersect(area)
			if !p.rect.Empty() {
				r.placed = append(r.placed, p)
			}
		}
		at += rw.size
	}
	r.placed = append(r.placed, placedAt{kind: placedList, key: k, source: n.ID, rect: area})
	return dims
}

// least is the least length of the node n of the surface seq along
// axis, drawn in gtx: what the Lists in it keep (leastList), with the
// padding of a Card round them. A Column and a FileChooser add their
// children's along their axis, and a Row along its own; across, the
// most of them counts. A FileChooser keeps at most its height
// (control.file.height). Any other node keeps none: its Lists still keep
// their least inside it.
func (r *renderer) least(gtx layout.Context, seq uint64, n *uiview.Node, axis layout.Axis) int {
	kids := func(along layout.Axis) int {
		l := 0
		for _, k := range n.Children {
			if kl := r.least(gtx, seq, k, axis); along == axis {
				l += kl
			} else {
				l = max(l, kl)
			}
		}
		return l
	}
	th := r.f.th
	switch n.Type {
	case "List":
		return r.leastList(gtx, seq, n, axis)
	case "Column":
		return kids(layout.Vertical)
	case "Row":
		return kids(layout.Horizontal)
	case "FileChooser":
		l := kids(layout.Vertical)
		if axis == layout.Vertical {
			l = min(l, gtx.Dp(unit.Dp(float32(th.File().Height))))
		}
		return l
	case "Card":
		l := kids(layout.Vertical)
		if l == 0 {
			return 0
		}
		side, top := padding(th.Pad, th.Card().Pad)
		pad := gtx.Dp(unit.Dp(float32(th.Pad)))
		if axis == layout.Vertical {
			return l + 2*pad + 2*gtx.Dp(top)
		}
		return l + 2*pad + 2*gtx.Dp(side)
	}
	return 0
}

// leastList is the least length of the List n of the surface seq along
// axis: its first rows' (control.list.min-rows), when axis is its own
// and it has rows (view.LeastRows), measured as the List lays out a row,
// in a layout with no input whose ops and placed rectangles are
// dropped, as widestRow measures. A frame measures each List once.
func (r *renderer) leastList(gtx layout.Context, seq uint64, n *uiview.Node, axis layout.Axis) int {
	own := layout.Vertical
	if n.Axis == "horizontal" {
		own = layout.Horizontal
	}
	if own != axis || len(n.Children) == 0 {
		return 0
	}
	k := nodeKey{seq, n.Key}
	if l, ok := r.leasts[k]; ok {
		return l
	}
	rows := min(len(n.Children), int(r.f.th.ListMinRows))
	g := gtx
	g.Source = input.Source{}
	// A row has no bound along the List's axis, and a row of a
	// horizontal List is at most as wide as the list (list).
	g.Constraints = layout.Constraints{Max: image.Pt(gtx.Constraints.Max.X, unbounded)}
	if axis == layout.Horizontal {
		g.Constraints.Max.Y = gtx.Constraints.Max.Y
	}
	from, modals := len(r.placed), len(r.modals)
	m := op.Record(gtx.Ops)
	sizes := make([]int, rows)
	for i := range rows {
		sizes[i] = axis.Convert(r.node(g, seq, n.Children[i]).Size).X
	}
	m.Stop()
	r.placed, r.modals = r.placed[:from], r.modals[:modals]
	l := uiview.LeastRows(sizes, rows)
	if r.leasts == nil {
		r.leasts = map[nodeKey]int{}
	}
	r.leasts[k] = l
	return l
}

// listRow is a row of a List as a layout of it drew it: what it placed,
// from its own top left, and its size along the List's axis.
type listRow struct {
	placed []placedAt
	size   int
}

// revealFocus scrolls the List n, whose scroll is l, so that the focus
// in the stop row shows, after a key moved the selection to it (B33 of
// docs/plans/base-catalog-and-themes.md). layRow draws a row, as the
// List draws it.
//
// The focus is a part of the row that the selected node says where it
// is (placedFocus): the focused option of a ChoicePicker, the line of
// the caret of a longText field, the part of a DateTimeInput under its
// cursor, or the active title of a Tabs. Else it is the selected node,
// which can be a stop inside the row, such as a CheckBox in a Column
// (placedNodeFocus). A layout of the List with no input, whose ops and
// placed rectangles are dropped, finds it, and where the row is (as
// widestRow measures): the List then scrolls the least that brings the
// focus into view (view.Reveal), with room for the focus ring, as the
// ChoicePicker's own scroll leaves (choiceOptions). A focus that is the
// whole row (view.FocusIsRow) scrolls as before B33 (view.RowInView),
// with no layout.
//
// A scroller inside the row, such as a ChoicePicker's options that its
// place bounds, scrolls to its focus in that layout first, and reports
// the part of it that shows; the List then scrolls to that.
func (r *renderer) revealFocus(gtx layout.Context, n *uiview.Node, l *widget.List, row uiview.Row,
	layRow func(layout.Context, int, map[int]listRow) layout.Dimensions) {
	pos := l.List.Position
	i := row.Child
	if uiview.FocusIsRow(n, row) {
		if to, ok := uiview.RowInView(i, pos.First, pos.Offset, pos.Count); ok {
			l.List.Position.First, l.List.Position.Offset = to, 0
		}
		return
	}
	axis := l.List.Axis
	g := gtx
	g.Source = input.Source{}
	from := len(r.placed)
	m := op.Record(gtx.Ops)
	measuring := r.measuring
	r.measuring = true
	rows := map[int]listRow{}
	l.List.Layout(g, len(n.Children), func(g layout.Context, j int) layout.Dimensions {
		return layRow(g, j, rows)
	})
	shown := l.List.Position
	if _, ok := rows[i]; !ok {
		// The row is far from the view, so the List did not lay it out:
		// it draws alone, with the constraints that the List gives a row.
		cg := g
		if axis == layout.Vertical {
			cg.Constraints = layout.Constraints{Min: image.Pt(gtx.Constraints.Min.X, 0), Max: image.Pt(gtx.Constraints.Max.X, unbounded)}
		} else {
			cg.Constraints = layout.Constraints{Min: image.Pt(0, gtx.Constraints.Min.Y), Max: image.Pt(unbounded, gtx.Constraints.Max.Y)}
		}
		layRow(cg, i, rows)
	}
	r.measuring = measuring
	m.Stop()
	r.placed = r.placed[:from]
	l.List.Position = pos
	focus, ok := focusIn(rows[i].placed)
	if !ok {
		// The row drew no focus: it scrolls as before B33.
		if to, ok := uiview.RowInView(i, pos.First, pos.Offset, pos.Count); ok {
			l.List.Position.First, l.List.Position.Offset = to, 0
		}
		return
	}
	along := func(p image.Point) int { return axis.Convert(p).X }
	ring := 3 * gtx.Dp(unit.Dp(float32(r.f.th.Ring)))
	span := uiview.Span{Min: along(focus.Min) - ring, Max: along(focus.Max) + ring}
	view := along(gtx.Constraints.Max)
	var top int
	switch {
	case i < shown.First:
		top = -span.Max
	case i >= shown.First+shown.Count:
		top = view
	default:
		top = -shown.Offset
		for j := shown.First; j < i; j++ {
			top += rows[j].size
		}
	}
	if to := uiview.Reveal(top, span, view); to != top {
		// Gio's List lays out the rows before First when Offset is
		// less than 0, so the row's top can be anywhere in the view.
		l.List.Position.First, l.List.Position.Offset = i, -to
	}
}

// focusIn is the focus that a row drew (placedFocus, else
// placedNodeFocus), from the row's top left.
func focusIn(placed []placedAt) (image.Rectangle, bool) {
	node, found := image.Rectangle{}, false
	for _, p := range placed {
		switch p.kind {
		case placedFocus:
			return p.rect, true
		case placedNodeFocus:
			node, found = p.rect, true
		}
	}
	return node, found
}

// widestRow is the size across of the widest row that the List n shows
// now, from a layout of l whose ops and placed rectangles are dropped,
// with no input, so that it takes no scroll and leaves l's place as it
// was.
func (r *renderer) widestRow(gtx layout.Context, seq uint64, n *uiview.Node, l *widget.List) int {
	pos := l.List.Position
	g := gtx
	g.Source = input.Source{}
	from := len(r.placed)
	m := op.Record(gtx.Ops)
	widest := 0
	width := gtx.Constraints.Max.X
	l.List.Layout(g, len(n.Children), func(g layout.Context, i int) layout.Dimensions {
		if l.List.Axis == layout.Horizontal {
			g.Constraints.Max.X = width
		}
		d := r.node(g, seq, n.Children[i])
		widest = max(widest, l.List.Axis.Convert(d.Size).Y)
		return d
	})
	m.Stop()
	r.placed = r.placed[:from]
	l.List.Position = pos
	return widest
}

// place draws the surfaces that the layout puts in the Surfaces n, each
// in its frame, stacked in the order that they were created (ui.md
// §11). It takes all of its space. The surfaces have the theme's gap
// (spacing.gap) round each of them, and the corner of a window
// (radius.window), so each reads as a window of its own (ui.md §7.2).
// Each of the n surfaces gets at most one n-th of the height that the
// gaps leave, its frame at the top of it, and is cut to it. So no
// surface can push another one, or its frame, out of sight [D: Claude,
// 2026-12-13, Dan's standing call, ui.md §11].
func (r *renderer) place(gtx layout.Context, n *uiview.Node) layout.Dimensions {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	th := r.f.th
	// The panels are a little translucent (ui.md §7.2), so the place is
	// the theme's surface under them.
	paint.FillShape(gtx.Ops, th.Surface, clip.Rect{Max: gtx.Constraints.Max}.Op())
	ss := r.f.placement.Places[n.ID]
	gap := gtx.Dp(unit.Dp(float32(th.Gap)))
	// A place too small for its gaps has none.
	if 2*gap >= gtx.Constraints.Max.X || (len(ss)+1)*gap >= gtx.Constraints.Max.Y {
		gap = 0
	}
	width := gtx.Constraints.Max.X - 2*gap
	height := gtx.Constraints.Max.Y - (len(ss)+1)*gap
	rr := gtx.Dp(unit.Dp(float32(th.WindowRadius)))
	y := gap
	for i, s := range ss {
		// Each share ends where the shares so far end, so they add up to
		// the height, with no pixel lost.
		share := height*(i+1)/len(ss) - height*i/len(ss)
		g := gtx
		// The surface's panel fills its share, as a window does, so the
		// corners are those of the share, and a press below what it
		// holds is its own (ui.md §12).
		g.Constraints = layout.Constraints{Min: image.Pt(width, share), Max: image.Pt(width, share)}
		start := len(r.placed)
		at := image.Pt(gap, y)
		t := op.Offset(at).Push(gtx.Ops)
		shown := image.Rectangle{Max: image.Pt(width, share)}
		corner := min(rr, shown.Dy()/2, shown.Dx()/2)
		focus := r.wd.focus.At() == s.Seq
		if focus {
			// The glow is in the gap, outside the panel.
			r.glow(gtx, shown, corner, gap)
			// The panel is translucent: under it is the surface, not
			// the glow.
			paint.FillShape(gtx.Ops, r.f.th.Surface, clip.UniformRRect(shown, corner).Op(gtx.Ops))
		}
		shape := clip.UniformRRect(shown, corner).Push(gtx.Ops)
		r.surface(g, s, n.Frame)
		shape.Pop()
		r.outline(gtx, shown, corner, focus)
		t.Pop()
		r.moved(start, at)
		y += share + gap
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// surface draws s with its frame, in the shape that its place gives,
// above its content. An unreadable surface has no content: its frame
// says why (ui.md §4.2).
func (r *renderer) surface(gtx layout.Context, s *a2ui.Surface, shape string) layout.Dimensions {
	d := r.wd
	// The presses on the surface are judged before its buttons draw: a
	// press that counted and was on no Button takes the focus, at the end
	// (ui.md §12).
	tag := d.tag(s.Seq)
	counted := false
	for {
		// The filter takes the release too, so that the surface's handler
		// follows each press to its end as Gio's own widgets do.
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); !ok || e.Kind != pointer.Press {
			continue
		}
		if d.focus.Press(s.Seq) {
			counted = true
		}
	}
	// The surface takes the presses in all of its space. Its buttons'
	// areas are inside this one, so Gio gives a press on a button to both
	// (Gio routes a press to the area under it and to the areas that hold
	// that one).
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, tag)
	r.hit = false
	defer func() {
		// A press that counted and was on no Button gives the surface the
		// focus; after a press on a Button the focus stays where it was
		// (ui.md §12).
		if counted && !r.hit && d.focus.Take(s.Seq) {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()

	facts := factsOf(r.f.pathOf(s), s, r.f.local(s), d.focus.At() == s.Seq)
	root := d.tree(s, r.f.lay)
	if d.focus.At() == s.Seq {
		d.keepSelection(s.Seq, root)
	}
	var parts []layout.Widget
	if !facts.Off {
		parts = append(parts, func(gtx layout.Context) layout.Dimensions { return r.frame(gtx, facts, shape) })
	}
	if root != nil {
		parts = append(parts, func(gtx layout.Context) layout.Dimensions { return r.node(gtx, s.Seq, root) })
	}
	m := op.Record(gtx.Ops)
	// top is the frame's bottom: an open Modal's scrim starts there, so
	// the frame stays readable above it (B6).
	y, top := 0, 0
	r.modals = nil
	for i, part := range parts {
		g := gtx
		g.Constraints.Min.Y = 0
		g.Constraints.Max.Y = max(gtx.Constraints.Max.Y-y, 0)
		start := len(r.placed)
		t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		d := part(g)
		t.Pop()
		r.moved(start, image.Pt(0, y))
		y += d.Size.Y
		if i == 0 && !facts.Off {
			top = y
		}
	}
	call := m.Stop()
	size := image.Pt(gtx.Constraints.Max.X, max(min(y, gtx.Constraints.Max.Y), gtx.Constraints.Min.Y))
	if len(r.modals) > 0 && gtx.Constraints.Max.Y < unbounded {
		// An open dialog has all of the surface's space below the frame.
		size.Y = gtx.Constraints.Max.Y
	}
	paint.FillShape(gtx.Ops, r.f.th.SurfaceContainer, clip.Rect{Max: size}.Op())
	call.Add(gtx.Ops)
	r.dialogs(gtx, s.Seq, image.Rect(0, min(top, size.Y), size.X, size.Y))
	// The focus learns from it that this frame drew the surface
	// (uiDraw.endFrame).
	r.placed = append(r.placed, placedAt{kind: placedSurface, key: nodeKey{seq: s.Seq}, rect: image.Rectangle{Max: size}})
	return layout.Dimensions{Size: size}
}

// frame draws a surface's frame (ui.md §13): the hops joined by
// frame.Separator, a claim dimmed, the mark "unknown hop", then the
// label, on the trust colour; `bar` puts the label, or NeedsNewer, on a
// second line. The frame of the surface with the focus draws at full
// strength; the others draw dimmed, the trust colour mixed with the
// frame's panel. Its colours and sizes are the theme's frame.* and
// trust.* tokens (B15, B16). As a window's title bar (titleBar), a drag
// on it moves the window.
func (r *renderer) frame(gtx layout.Context, f frame.Facts, shape string) layout.Dimensions {
	st := r.f.th.Frame
	trust := f.Colour(r.f.th)
	bg := trust
	if !f.Focus {
		bg = mix(bg, st.Panel, st.DimMix)
	}
	// The status dot leads the line: the trust colour, lighter, so the
	// kind shows also where the bar is dimmed (ui.md §13) [D: Claude,
	// 2026-12-16, from the mockup of direction B].
	dot := mix(trust, st.Text, st.DotMix)
	top := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		d := gtx.Dp(unit.Dp(float32(st.DotSize)))
		paint.FillShape(gtx.Ops, dot, clip.Ellipse{Max: image.Pt(d, d)}.Op(gtx.Ops))
		return layout.Dimensions{Size: image.Pt(d+gtx.Dp(unit.Dp(float32(st.DotGap))), d)}
	})}
	piece := func(s string, c color.NRGBA) {
		top = append(top, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return r.frameText(gtx, s, c)
		}))
	}
	for i, h := range f.Hops {
		if i > 0 {
			piece(frame.Separator, st.Dim)
		}
		c := st.Text
		if h.Claim {
			c = st.Dim
		}
		piece(h.Name, c)
	}
	if f.Unknown {
		if len(f.Hops) > 0 {
			piece(frame.Separator, st.Dim)
		}
		piece(frame.UnknownMark, st.Text)
	}
	second := f.Label
	if f.Unreadable {
		second = frame.NeedsNewer
		if f.Label != "" {
			second = f.Label + frame.LabelSeparator + frame.NeedsNewer
		}
	}
	if shape == "line" && second != "" {
		piece(frame.LabelSeparator+second, st.Dim)
	}
	m := op.Record(gtx.Ops)
	px, py := unit.Dp(float32(st.PadX)), unit.Dp(float32(st.PadY))
	pad := layout.Inset{Top: py, Bottom: py, Left: px, Right: px}
	dims := pad.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		lines := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, top...)
		})}
		if shape != "line" {
			lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return r.frameText(gtx, second, st.Dim)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
	})
	call := m.Stop()
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: dims.Size}.Op())
	call.Add(gtx.Ops)
	if r.titleBar {
		area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
		system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
		area.Pop()
	}
	return dims
}

// frameText draws one piece of a frame on one line, cut with an ellipsis
// if it does not fit. An empty piece still takes its line's height, so a
// `bar` frame is always two lines: it is drawn as a space, which has the
// line's height and shows nothing.
func (r *renderer) frameText(gtx layout.Context, s string, c color.NRGBA) layout.Dimensions {
	if s == "" {
		s = " "
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	material := m.Stop()
	gtx.Constraints.Min = image.Point{}
	size := unit.Sp(theme.TextStyle{Size: r.f.th.Frame.TextSize}.SizeSp(gtx.Metric.PxPerSp))
	return widget.Label{MaxLines: 1}.Layout(gtx, r.shaper, r.face(roleUI), size, s, material)
}

// mix is a at strength t over b, in sRGB, opaque.
func mix(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*t + float64(y)*(1-t) + 0.5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}
