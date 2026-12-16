package server

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/userinput"
)

// The sessions list of a host (ui.md §7.1, server.md §2.16) [D: Dan,
// 2026-12-13]: proto builds it itself, as a Go value, from the records
// that the spawner sends in Sessions messages. It is the only surface of
// a sessions session, so it has the first seq, 1, on every connection.
const (
	// SessionsGroup is the sessions list's group (ui.md §7.1, §11).
	SessionsGroup = "sessions"
	// SessionsAttach is the action of a press on a session. Its context
	// holds the session's name as "session" (ui.md §10: a row binds its
	// value, never its position). The client acts on it: it opens a new
	// window that attaches to that session (ui.md §7.1) [D: Dan,
	// 2026-12-16]. proto only logs it.
	SessionsAttach = "attach"
	// SessionsNew is the action of the list's fixed "New session" row,
	// with no context. The client opens a new window with a new session
	// on this host (ui.md §7.1) [D: Dan, 2026-12-16]. proto only logs it.
	SessionsNew = "new"
	// sessionsNewLabel is the text of the fixed row.
	sessionsNewLabel = "New session"
	// sessionsSeq is the list's seq: the first that proto gives (ui.md
	// §4.1).
	sessionsSeq = 1
)

// SessionsList is a sessions session's UI state: the sessions list, made
// again from each Sessions message, and the UI endpoint of the client
// that is attached, if any. The zero value is an empty list.
type SessionsList struct {
	// Host is this host's name, the host fact (screen.HostFact): the one
	// hop of the list, which proto writes and the spawner never does
	// (ui.md §8).
	Host string
	Log  *slog.Logger

	mu    sync.Mutex
	state *a2ui.Surfaces
	ep    *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events]
}

// Set makes the list again from records, the spawner's newest Sessions,
// and gives it to the attached client's endpoint. The records passed
// ipc's checks; a list that the client's checks would refuse is a bug,
// which is logged, and the list then stays as it was.
func (l *SessionsList) Set(records []ipc.SessionRecord) {
	s, n, err := sessionsSurface(records, l.Host)
	if err != nil {
		l.log().Error("the sessions list breaks the catalog", "err", err)
		return
	}
	if n < len(records) {
		l.log().Info("the sessions list is cut", "shows", n, "of", len(records))
	}
	state, err := a2ui.NewSurfaces().With(s)
	if err != nil {
		l.log().Error("the sessions list breaks the client's checks", "err", err)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state = state
	if l.ep != nil {
		l.ep.Set(state)
	}
}

func (l *SessionsList) log() *slog.Logger {
	if l.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return l.Log
}

// current is the newest list, or an empty UI state before the first
// Sessions message.
func (l *SessionsList) current() *a2ui.Surfaces {
	if l.state == nil {
		return a2ui.NewSurfaces()
	}
	return l.state
}

// serve runs the UI channel of c, a sessions connection, until ctx is
// done or the endpoint fails, and gives why it ended. Its SSP endpoint
// starts from version 0, so the first diff holds the whole list (ui.md
// §3.2), and each later Set reaches it. The connection has no terminal,
// so the UI's endpoint is the only one on the chaff grid (ui.md §3.3).
func (l *SessionsList) serve(ctx context.Context, c *transport.Conn) error {
	local := !c.Jumped() && c.Peer().Addr().Unmap().IsLoopback()
	grid := ssp.NewGrid(c, ssp.Server, local)
	ep := ssp.NewEndpoint(c.UI(), ssp.Config{
		Role:           ssp.Server,
		MaxPayload:     c.MaxPayload(),
		FrameOverhead:  transport.FrameOverhead,
		MaxRemoteBytes: userinput.MaxDiffBytes,
		Local:          local,
		Grid:           grid,
		Channel:        ssp.UI,
	}, a2ui.NewSurfaces(), a2ui.NewEvents())
	l.mu.Lock()
	l.ep = ep
	ep.Set(l.current())
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		if l.ep == ep {
			l.ep = nil
		}
		l.mu.Unlock()
	}()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go l.readPresses(ctx, ep, cancel)
	go func() {
		for {
			select {
			case ev := <-c.Events():
				if e, ok := ev.(transport.Ended); ok {
					cancel(fmt.Errorf("%w: %s", transport.ErrEnded, e.Reason))
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	err := ep.Run(ctx)
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return fmt.Errorf("ssp on the UI channel: %w", err)
}

// readPresses reads the client's UI event stream in order, as a terminal
// session's proto does (readActions), and logs each press. proto does
// nothing else with a press: the client opens the new window, with its
// own login (ui.md §7.1) [D: Dan, 2026-12-16]. A stream that forgot events
// before proto read them ends the connection, as there.
func (l *SessionsList) readPresses(ctx context.Context, ep *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events], cancel context.CancelCauseFunc) {
	var read uint64
	for {
		stream, _ := ep.Remote()
		var err error
		read, err = readActions(stream, read, func(a a2ui.ActionEvent) {
			name, _ := SessionOf(a)
			l.log().Info("a press on the sessions list", "action", a.Name, "session", name)
		})
		if err != nil {
			cancel(err)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ep.RemoteChanged():
		}
	}
}

// SessionOf is the session that a press on the sessions list names: the
// "session" of the event's context, when the event is SessionsAttach.
func SessionOf(ev a2ui.ActionEvent) (string, bool) {
	if ev.Name != SessionsAttach || ev.Context.Kind != a2ui.Object {
		return "", false
	}
	for _, m := range ev.Context.O {
		if m.K == "session" && m.V.Kind == a2ui.String {
			return m.V.S, true
		}
	}
	return "", false
}

// sessionsSurface is the sessions list of records, from host, and how
// many records it shows: a Column of the fixed "New session" row, whose
// action is SessionsNew, over a List over /sessions, each row a Button
// whose label is the session's name and state, and whose action is
// SessionsAttach with the row's name (ui.md §7.1, §10). The fixed row
// shows with no sessions too, so a host with none can start one. The rows past
// tlv.MaxItems, or past what fits in a2ui.MaxSurface, do not show: a list
// pages large data (G20 (3)).
func sessionsSurface(records []ipc.SessionRecord, host string) (*a2ui.Surface, int, error) {
	base, err := a2ui.NewSurface(sessionsSeq, sessionsMessage())
	if err != nil {
		return nil, 0, err
	}
	name, _ := screen.HostName(host)
	base.Hops = hop.Chain{{Role: hop.Host, Name: strings.ToValidUTF8(name, "�")}}
	if err := base.Hops.Check(); err != nil {
		return nil, 0, fmt.Errorf("the sessions list's hop: %w", err)
	}
	with := func(n int) *a2ui.Surface {
		rows := make([]a2ui.Value, n)
		for i, r := range records[:n] {
			rows[i] = a2ui.ObjectOf(a2ui.M("name", a2ui.StringValue(r.Name)), a2ui.M("state", a2ui.StringValue(r.State.String())))
		}
		s := *base
		s.Data = a2ui.ObjectOf(a2ui.M("sessions", a2ui.ArrayOf(rows...)))
		return &s
	}
	most := min(len(records), tlv.MaxItems)
	// The largest count that fits: the size grows with the count.
	n := sort.Search(most+1, func(n int) bool { return n > 0 && with(n).Size() > a2ui.MaxSurface }) - 1
	return with(n), n, nil
}

// sessionsMessage is the sessions list's createSurface with no rows, as
// a Go value [D: Dan, 2026-12-13: no JSON in proto for its own surface].
// NewSurface holds it to the catalog's tree rules, and Set holds the
// whole surface to the client's checks.
func sessionsMessage() *a2ui.Message {
	bound := func(path string) a2ui.Dyn { return a2ui.Dyn{Bound: true, Path: path} }
	comp := func(id, typ string, props ...a2ui.Prop) a2ui.Component {
		def, _ := a2ui.LookupComponent(typ)
		return a2ui.Component{ID: id, Type: def.Code, Props: props}
	}
	idx := func(typ, prop string) uint8 {
		def, _ := a2ui.LookupComponent(typ)
		p, _ := def.Prop(prop)
		return p.Index
	}
	return &a2ui.Message{
		Kind:  a2ui.CreateSurface,
		Group: SessionsGroup,
		Label: "sessions",
		Data:  a2ui.ObjectOf(a2ui.M("sessions", a2ui.ArrayOf())),
		Components: []a2ui.Component{
			comp("root", "Column",
				a2ui.Prop{Index: idx("Column", "children"), Children: a2ui.Children{IDs: []string{"new", "list"}}}),
			comp("new", "Button",
				a2ui.Prop{Index: idx("Button", "child"), Text: "newLabel"},
				a2ui.Prop{Index: idx("Button", "action"), Action: a2ui.Action{Name: SessionsNew}},
				a2ui.Prop{Index: idx("Button", "variant"), Text: "borderless"}),
			comp("newLabel", "Text", a2ui.Prop{Index: idx("Text", "text"), Dyn: a2ui.Dyn{Lit: a2ui.StringValue(sessionsNewLabel)}}),
			// The list takes what the fixed row leaves, and scrolls.
			comp("list", "List",
				a2ui.Prop{Index: idx("List", "children"), Children: a2ui.Children{Template: &a2ui.Template{Component: "row", Path: "/sessions"}}},
				a2ui.Prop{Index: idx("List", "weight"), Dyn: a2ui.Dyn{Lit: a2ui.NumberValue(1)}}),
			comp("row", "Button",
				a2ui.Prop{Index: idx("Button", "child"), Text: "label"},
				a2ui.Prop{Index: idx("Button", "action"), Action: a2ui.Action{Name: SessionsAttach,
					Context: []a2ui.ContextEntry{{Key: "session", Value: bound("name")}}}},
				a2ui.Prop{Index: idx("Button", "variant"), Text: "borderless"}),
			comp("label", "Row",
				a2ui.Prop{Index: idx("Row", "children"), Children: a2ui.Children{IDs: []string{"name", "state"}}},
				a2ui.Prop{Index: idx("Row", "justify"), Text: "spaceBetween"}),
			comp("name", "Text", a2ui.Prop{Index: idx("Text", "text"), Dyn: bound("name")}),
			comp("state", "Text",
				a2ui.Prop{Index: idx("Text", "text"), Dyn: bound("state")},
				a2ui.Prop{Index: idx("Text", "variant"), Text: "caption"}),
		},
	}
}
