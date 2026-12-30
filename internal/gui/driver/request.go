package driver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The bounds of a request (docs/spec/driver.md §4) [D: Claude, 2026-12-23:
// far above what a person or an agent sends, and small enough that one
// line costs nothing to check].
const (
	// MaxLine bounds one request line, its LF included.
	MaxLine = 16384
	// MaxText bounds the text of one type request, in bytes: a
	// TextField takes at most secret.MaxFieldText, and a longText field
	// secret.MaxLongText, so a long text or a long command goes in
	// more than one request.
	MaxText = 4096
	// MaxMatch bounds a wait's pattern, in bytes.
	MaxMatch = 1024
	// MaxLayout bounds a button layout, in bytes. GNOME's longest is
	// far shorter.
	MaxLayout = 256
	// MaxCoord bounds a click's or a scroll's position, in pixels.
	MaxCoord = 100000
	// MaxSteps bounds a scroll's steps, either way.
	MaxSteps = 100
	// MaxClicks bounds a click's count: a triple click is the most
	// that a text field reads (B34).
	MaxClicks = 3
	// MaxWait is the longest wait, and DefaultWait the wait when the
	// request gives none.
	MaxWait     = 10 * time.Minute
	DefaultWait = time.Minute
	// maxWindowName bounds a window's name: "main", or the decimal seq
	// of a surface, at most 20 digits.
	maxWindowName = 20
)

// Op is what a request asks for.
type Op string

// The ops (docs/spec/driver.md §4).
const (
	OpTree       Op = "tree"
	OpScreen     Op = "screen"
	OpEvents     Op = "events"
	OpWait       Op = "wait"
	OpFocus      Op = "focus"
	OpType       Op = "type"
	OpKey        Op = "key"
	OpPress      Op = "press"
	OpClick      Op = "click"
	OpScroll     Op = "scroll"
	OpDrag       Op = "drag"
	OpButtons    Op = "buttons"
	OpScreenshot Op = "screenshot"
)

// MainWindow is the name of the session's window. A surface's own
// window is named by the surface's seq.
const MainWindow = "main"

// The buttons of a click.
const (
	Left   = "left"
	Middle = "middle"
	Right  = "right"
)

// fields are the members that each op takes besides "op". Every other
// member is refused, so a typo is an error, not a request that does
// something else.
var fields = map[Op][]string{
	OpTree:       {"window"},
	OpScreen:     {},
	OpEvents:     {"from", "screens"},
	OpWait:       {"from", "match", "timeout_ms"},
	OpFocus:      {"window", "surface", "id", "node"},
	OpType:       {"window", "text"},
	OpKey:        {"window", "key"},
	OpPress:      {"window", "surface", "id", "node"},
	OpClick:      {"window", "x", "y", "button", "clicks"},
	OpScroll:     {"window", "x", "y", "steps"},
	OpDrag:       {"window", "x", "y", "to_x", "to_y"},
	OpButtons:    {"layout"},
	OpScreenshot: {"window"},
}

// Request is one checked request line.
type Request struct {
	Op Op
	// Window is the window it acts on or reads: MainWindow, or a
	// surface's seq in decimal. It is "" when the request gives none:
	// for tree that is every window, else the main window.
	Window string
	// Surface is the surface it names, when HasSurface: 0 is the local
	// layout.
	Surface    uint64
	HasSurface bool
	// ID is a component's id, and Node a node's key in the tree, when
	// HasNode. A template gives many nodes one id; the key tells them
	// apart.
	ID      string
	Node    uint64
	HasNode bool
	// Text is what a type request types.
	Text string
	// Key is a key in the key grammar of ui.md §12.
	Key string
	// X and Y are a click's, a scroll's or a drag's position in the
	// window's pixels, from its top left; ToX and ToY are where a drag
	// ends.
	X, Y     float64
	ToX, ToY float64
	// Clicks is a click's count in a quick run: 1, or 2 for a double
	// click, 3 for a triple click.
	Clicks int
	// Button is a click's button: Left, Middle or Right.
	Button string
	// Steps is a scroll's steps: wheel notches, positive down.
	Steps int
	// From is the first event seq that events and wait give: 0 is the
	// oldest that the log still holds.
	From uint64
	// Screens says that events also gives each new screen.
	Screens bool
	// Match is a wait's pattern, and Timeout how long it waits.
	Match   *regexp.Regexp
	Timeout time.Duration
	// Layout is a button layout in GNOME's form.
	Layout string
}

// ErrRequest is a request line outside the grammar. Its message says
// why.
var ErrRequest = errors.New("driver: invalid request")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRequest, fmt.Sprintf(format, args...))
}

// Parse checks one request line in full: one JSON object of string,
// number and boolean members, no member twice, an op that exists, only
// the members that the op takes, each within its bounds. A line that it
// refuses gives an error and no request, so it changes no state.
func Parse(line []byte) (Request, error) {
	line = bytes.TrimSuffix(line, []byte("\n"))
	if len(line)+1 > MaxLine {
		return Request{}, refuse("a line over %d bytes", MaxLine)
	}
	if !utf8.Valid(line) {
		return Request{}, refuse("not UTF-8")
	}
	members, err := object(line)
	if err != nil {
		return Request{}, err
	}
	op, ok := members["op"].(string)
	if !ok {
		return Request{}, refuse(`no "op" string`)
	}
	allowed, ok := fields[Op(op)]
	if !ok {
		return Request{}, refuse("no op %q", op)
	}
	for name := range members {
		if name != "op" && !contains(allowed, name) {
			return Request{}, refuse("%s takes no %q", op, name)
		}
	}
	r := Request{Op: Op(op), Timeout: DefaultWait, Button: Left, Clicks: 1}
	m := reader{members: members}
	r.Window = m.window()
	r.Surface, r.HasSurface = m.uint("surface")
	r.ID = m.id()
	r.Node, r.HasNode = m.uint("node")
	r.Text = m.text()
	r.Key = m.key()
	r.X, r.Y = m.coord("x"), m.coord("y")
	r.ToX, r.ToY = m.coord("to_x"), m.coord("to_y")
	if n, ok := m.uint("clicks"); ok {
		if n < 1 || n > MaxClicks {
			m.fail(`"clicks" is %d, not 1 to %d`, n, MaxClicks)
		}
		r.Clicks = int(n)
	}
	if b, ok := m.str("button"); ok {
		r.Button = b
		if b != Left && b != Middle && b != Right {
			m.fail(`"button" is %q, not left, middle or right`, b)
		}
	}
	r.Steps = m.steps()
	r.From, _ = m.uint("from")
	r.Screens = m.bool("screens")
	r.Match = m.match()
	if ms, ok := m.uint("timeout_ms"); ok {
		if ms == 0 || ms > uint64(MaxWait/time.Millisecond) {
			m.fail(`"timeout_ms" is %d, not 1 to %d`, ms, MaxWait/time.Millisecond)
		}
		r.Timeout = time.Duration(ms) * time.Millisecond
	}
	r.Layout = m.layout()
	if m.err != nil {
		return Request{}, m.err
	}
	return r, need(r, members)
}

// need checks the members that an op cannot do without.
func need(r Request, members map[string]any) error {
	has := func(name string) bool { _, ok := members[name]; return ok }
	switch r.Op {
	case OpWait:
		if r.Match == nil {
			return refuse(`wait needs "match"`)
		}
	case OpType:
		if r.Text == "" {
			return refuse(`type needs "text"`)
		}
	case OpKey:
		if r.Key == "" {
			return refuse(`key needs "key"`)
		}
	case OpPress:
		if r.ID == "" && !r.HasNode {
			return refuse(`press needs "id" or "node"`)
		}
	case OpClick:
		if !has("x") || !has("y") {
			return refuse(`click needs "x" and "y"`)
		}
	case OpDrag:
		if !has("x") || !has("y") || !has("to_x") || !has("to_y") {
			return refuse(`drag needs "x", "y", "to_x" and "to_y"`)
		}
	case OpScroll:
		if !has("x") || !has("y") || r.Steps == 0 {
			return refuse(`scroll needs "x", "y" and "steps"`)
		}
	case OpButtons:
		if !has("layout") {
			return refuse(`buttons needs "layout"`)
		}
	}
	if r.ID != "" && r.HasNode {
		return refuse(`"id" and "node" both name a component: give one`)
	}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// object reads line as one flat JSON object: each member's value is a
// string, a json.Number or a bool. It refuses a duplicate member, a
// nested value, null, and anything after the object.
func object(line []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, refuse("not one JSON object")
	}
	members := map[string]any{}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil, refuse("not one JSON object")
		}
		name := t.(string) // the decoder gives only a string for a member's name
		v, err := d.Token()
		if err != nil {
			return nil, refuse("not one JSON object")
		}
		switch v.(type) {
		case string, json.Number, bool:
		default:
			return nil, refuse("%q is not a string, a number or a boolean", name)
		}
		if _, dup := members[name]; dup {
			return nil, refuse("%q twice", name)
		}
		members[name] = v
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return nil, refuse("not one JSON object")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, refuse("more after the object")
	}
	return members, nil
}

// reader takes the members of one request, and keeps the first error.
type reader struct {
	members map[string]any
	err     error
}

func (m *reader) fail(format string, args ...any) {
	if m.err == nil {
		m.err = refuse(format, args...)
	}
}

func (m *reader) str(name string) (string, bool) {
	v, ok := m.members[name]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		m.fail("%q is not a string", name)
	}
	return s, ok
}

func (m *reader) bool(name string) bool {
	v, ok := m.members[name]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		m.fail("%q is not a boolean", name)
	}
	return b
}

// uint is a whole number from 0 to 2^64-1. A surface's seq and a node's
// key use the whole range: moseygui's own surfaces count down from the
// top (ui.md §7.4), and a key is a hash.
func (m *reader) uint(name string) (uint64, bool) {
	v, ok := m.members[name]
	if !ok {
		return 0, false
	}
	n, isNum := v.(json.Number)
	u, err := strconv.ParseUint(string(n), 10, 64)
	if !isNum || err != nil {
		m.fail("%q is not a whole number from 0 to 2^64-1", name)
		return 0, false
	}
	return u, true
}

func (m *reader) window() string {
	s, ok := m.str("window")
	if !ok {
		return ""
	}
	if s == MainWindow {
		return s
	}
	if s == "" || len(s) > maxWindowName || strings.Trim(s, "0123456789") != "" || s[0] == '0' {
		m.fail(`"window" is %q, not "main" or a surface's seq`, s)
		return ""
	}
	return s
}

// id is a component's id in A2UI's grammar, or a window button's name.
// An obscured TextField's eye is its id with ".eye".
func (m *reader) id() string {
	s, ok := m.str("id")
	if !ok {
		return ""
	}
	base := strings.TrimSuffix(s, EyeSuffix)
	if !validID(base) {
		m.fail(`"id" is not a component's id`)
		return ""
	}
	return s
}

// EyeSuffix names an obscured TextField's eye: the field's id, then it.
const EyeSuffix = ".eye"

// validID is A2UI's id grammar (ui.md §4.1): a letter or _, then
// letters, digits and _, at most a2ui.MaxID bytes.
func validID(s string) bool {
	if s == "" || len(s) > a2ui.MaxID || s[0] >= '0' && s[0] <= '9' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// text is a type request's text: no control character, so a key that
// the program reads as a command comes only from a key request.
func (m *reader) text() string {
	s, ok := m.str("text")
	if !ok {
		return ""
	}
	if len(s) > MaxText {
		m.fail(`"text" is over %d bytes`, MaxText)
		return ""
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 {
			m.fail(`"text" holds a control character: send it with key`)
			return ""
		}
	}
	return s
}

func (m *reader) key() string {
	s, ok := m.str("key")
	if !ok {
		return ""
	}
	if !a2ui.ValidKey(s) {
		m.fail(`"key" is not in the key grammar of ui.md §12`)
		return ""
	}
	return s
}

func (m *reader) coord(name string) float64 {
	v, ok := m.members[name]
	if !ok {
		return 0
	}
	n, isNum := v.(json.Number)
	f, err := strconv.ParseFloat(string(n), 64)
	if !isNum || err != nil || math.IsNaN(f) || f < 0 || f > MaxCoord {
		m.fail("%q is not a number from 0 to %d", name, MaxCoord)
		return 0
	}
	return f
}

func (m *reader) steps() int {
	v, ok := m.members["steps"]
	if !ok {
		return 0
	}
	n, isNum := v.(json.Number)
	i, err := strconv.Atoi(string(n))
	if !isNum || err != nil || i == 0 || i < -MaxSteps || i > MaxSteps {
		m.fail(`"steps" is not a whole number from -%d to %d, and not 0`, MaxSteps, MaxSteps)
		return 0
	}
	return i
}

func (m *reader) match() *regexp.Regexp {
	s, ok := m.str("match")
	if !ok {
		return nil
	}
	if s == "" || len(s) > MaxMatch {
		m.fail(`"match" is empty or over %d bytes`, MaxMatch)
		return nil
	}
	// Go's regexp runs in time linear in the input, so a pattern
	// cannot stall the log.
	re, err := regexp.Compile(s)
	if err != nil {
		m.fail(`"match" is not a pattern: %v`, err)
		return nil
	}
	return re
}

func (m *reader) layout() string {
	s, ok := m.str("layout")
	if !ok {
		return ""
	}
	if len(s) > MaxLayout {
		m.fail(`"layout" is over %d bytes`, MaxLayout)
		return ""
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c > 0x7e {
			m.fail(`"layout" is not printable ASCII`)
			return ""
		}
	}
	return s
}
