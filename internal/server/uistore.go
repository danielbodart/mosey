package server

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The limits of the session socket (ui.md §5.1, §15). Each is a bound
// open to discussion, not a hard limit (ui.md §15): an agent that hits
// one stops and tells Dan.
const (
	// MaxUIConns is how many session-socket connections proto serves at
	// once [choice, ui.md §5.1: more than a person answers at once; in
	// stage two each galley question is a connection of its own]. It
	// closes any more at once, with no answer.
	MaxUIConns = 32
	// MaxConnSurfaces is how many surfaces one connection may own
	// [choice, ui.md §15].
	MaxConnSurfaces = 16
	// MaxOriginConns is how many connections one origin's listener may
	// have at once [choice, ui.md §5.1].
	MaxOriginConns = 4
	// MaxOriginSurfaces is how many surfaces one origin's connections may
	// own together [choice, ui.md §5.1].
	MaxOriginSurfaces = 16
	// maxOriginsConns and maxOriginsSurfaces are the shares of all the
	// origins together: half of the session's [choice, ui.md §5.1]. An
	// origin is less trusted than the session, so the session's own
	// listener always keeps 16 connections and 32 surfaces, for the
	// session's own tools and hand-up.
	maxOriginsConns    = MaxUIConns / 2
	maxOriginsSurfaces = a2ui.MaxSurfaces / 2
)

// The refusals of a message against the store, with the codes of their
// error lines (ui.md §5.3). The others are uisock's: ErrInvalid for a
// grammar, the catalog or an unknown surface, uisock.ErrorFor's mapping.
var (
	// errUILimit is a limit of ui.md §15 on the connection, the origin or
	// the session: the code "limit".
	errUILimit = errors.New("a limit of the session socket")
	// errUITooLarge is a surface whose create record would be over
	// MaxSurface (ui.md §5.3 step 5): the code "too-large".
	errUITooLarge = errors.New("a surface over its bound")
	// errUINotAllowed is a message that this listener may not send (ui.md
	// §5.2): the code "not-allowed".
	errUINotAllowed = errors.New("a message that this listener may not send")
)

// uiErrorFor is the code and the text of the error line that answers
// err, a refusal of a line (ui.md §5.3).
func uiErrorFor(err error) (uisock.Code, string) {
	switch {
	case errors.Is(err, errUILimit):
		return uisock.CodeLimit, "limit reached"
	case errors.Is(err, errUITooLarge):
		return uisock.CodeTooLarge, "surface too large"
	case errors.Is(err, errUINotAllowed):
		return uisock.CodeNotAllowed, "not allowed on this listener"
	}
	return uisock.ErrorFor(err)
}

// uiListener is the listener that a session-socket connection came on,
// which gives its origin (ui.md §5.1, §14): the session's own listener
// (id 0), whose kind is user or root by the peer's uid, or an origin's
// listener (id 1..MaxOrigins, slice D), which the spawner names.
type uiListener struct {
	kind ipc.Origin
	id   uint8
}

// origin says whether the listener is an origin's, not the session's own.
// Only an origin's listener counts against the origins' shares.
func (l uiListener) origin() bool { return l.id != 0 }

// uiStore is proto's store of the session's surfaces (ui.md §4.1, §5.5):
// the UI state that the UI channel syncs, keyed by seq, and beside it
// what the UI state does not hold: each surface's owner, and each owner's
// own names for its surfaces. Only proto knows those, so the ids of two
// owners never collide, and an origin cannot take an id that the
// session's own tools use (ui.md §4.1).
//
// The store outlives every attachment: the surfaces stay while no client
// is attached, or one without ui, and a ui client that attaches gets
// them all in its first diff (ui.md §5.5, G20 (10)).
type uiStore struct {
	mu sync.Mutex
	// state is the UI state; a new value on each change (copy on write,
	// ui.md §4.4), so SSP's versions share it.
	state *a2ui.Surfaces
	// seq is the last seq given: a counter that only goes up (ui.md §4.1).
	seq uint64
	// owner is each surface's owner, by seq (ui.md §5.5).
	owner map[uint64]*uiOwner
	// ep is the attached client's UI endpoint, or nil while none is.
	ep *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events]
	// conns is how many connections are served; originConns and
	// originSurfaces count each origin's, by its listener's id (ui.md
	// §5.1's shares).
	conns          int
	originConns    map[uint8]int
	originSurfaces map[uint8]int
}

func (st *uiStore) init() {
	st.state = a2ui.NewSurfaces()
	st.owner = map[uint64]*uiOwner{}
	st.originConns = map[uint8]int{}
	st.originSurfaces = map[uint8]int{}
}

// admit counts one more connection on l, or says no when that would pass
// MaxUIConns or an origin's share (ui.md §5.1).
func (st *uiStore) admit(l uiListener) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.conns >= MaxUIConns {
		return false
	}
	if l.origin() && (st.originConns[l.id] >= MaxOriginConns || sum(st.originConns) >= maxOriginsConns) {
		return false
	}
	st.conns++
	if l.origin() {
		st.originConns[l.id]++
	}
	return true
}

func sum(m map[uint8]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// attach makes ep the endpoint that the store's changes go to, and gives
// it the whole UI state, so a ui client that attaches gets every surface
// in its first diff (ui.md §5.5). ep is nil for a client without ui.
func (st *uiStore) attach(ep *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events]) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.ep = ep
	if ep != nil {
		ep.Set(st.state)
	}
}

// detach stops sending changes to ep, if it is still the endpoint.
func (st *uiStore) detach(ep *ssp.Endpoint[*a2ui.Surfaces, *a2ui.Events]) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ep == ep {
		st.ep = nil
	}
}

// publish gives the UI state to the attached client's UI endpoint: the
// Set on the server's UI endpoint of ui.md §5.3. The caller holds mu, so
// the endpoint gets the versions in the order of the changes.
func (st *uiStore) publish() {
	if st.ep != nil {
		st.ep.Set(st.state)
	}
}

// apply checks m, one checked A2UI message from u, against the store and
// the limits, and commits it, or refuses it and changes nothing (ui.md
// §5.3 steps 3 to 5). A message names a surface by its id in its own
// connection, so a connection cannot name a surface of another one
// (ui.md §5.2).
func (st *uiStore) apply(u *uiOwner, m *a2ui.Message) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if m.Kind == a2ui.CreateSurface {
		return st.create(u, m)
	}
	seq, ok := u.ids[m.SurfaceID]
	if !ok {
		return fmt.Errorf("%w: no surface %q on this connection", uisock.ErrInvalid, m.SurfaceID)
	}
	if m.Kind == a2ui.DeleteSurface {
		st.state = st.state.Without(seq)
		st.forget(u, m.SurfaceID, seq)
		st.publish()
		return nil
	}
	old, _ := st.state.Get(seq)
	x, err := old.Apply(m)
	if err != nil {
		return err
	}
	n, err := st.with(x)
	if err != nil {
		return err
	}
	st.state = n
	st.publish()
	return nil
}

// create makes the surface of a createSurface message: the connection
// becomes its owner, and proto gives it the next seq and its hops (ui.md
// §4.1, §5.5, §8). The seq is taken only when the surface is made, so a
// refused message changes nothing.
func (st *uiStore) create(u *uiOwner, m *a2ui.Message) error {
	if _, ok := u.ids[m.SurfaceID]; ok {
		// As A2UI says [A2UI]: an id that exists in the connection.
		return fmt.Errorf("%w: surface %q exists on this connection", uisock.ErrInvalid, m.SurfaceID)
	}
	// ui.md §5.3 orders the checks: the catalog and the tree (step 3,
	// NewSurface) before the limits (step 4). NewSurface changes nothing.
	seq := st.seq + 1
	x, err := a2ui.NewSurface(seq, m)
	if err != nil {
		return err
	}
	switch {
	case len(u.ids) >= MaxConnSurfaces:
		return fmt.Errorf("%w: %d surfaces on one connection", errUILimit, MaxConnSurfaces)
	case u.from.origin() && st.originSurfaces[u.from.id] >= MaxOriginSurfaces:
		return fmt.Errorf("%w: %d surfaces from one origin", errUILimit, MaxOriginSurfaces)
	case u.from.origin() && sum(st.originSurfaces) >= maxOriginsSurfaces:
		return fmt.Errorf("%w: %d surfaces from all origins", errUILimit, maxOriginsSurfaces)
	case st.state.Len() >= a2ui.MaxSurfaces:
		return fmt.Errorf("%w: %d surfaces in the session", errUILimit, a2ui.MaxSurfaces)
	}
	x.Hops = u.hops
	n, err := st.with(x)
	if err != nil {
		return err
	}
	st.state, st.seq = n, seq
	u.ids[m.SurfaceID] = seq
	st.owner[seq] = u
	if u.from.origin() {
		st.originSurfaces[u.from.id]++
	}
	st.publish()
	return nil
}

// with is the UI state with x, after ui.md §5.3 step 5: x's create record
// is at most MaxSurface, and the client would take it (Surfaces.With).
func (st *uiStore) with(x *a2ui.Surface) (*a2ui.Surfaces, error) {
	if n := x.Size(); n > a2ui.MaxSurface {
		return nil, fmt.Errorf("%w: %d bytes, over %d", errUITooLarge, n, a2ui.MaxSurface)
	}
	n, err := st.state.With(x)
	if err != nil {
		// The checks of CheckJSONLine and NewSurface come first, so this
		// is a surface that they let through and the client would refuse:
		// still a message that breaks the catalog's rules.
		return nil, fmt.Errorf("%w: %w", uisock.ErrInvalid, err)
	}
	return n, nil
}

// forget drops the surface id with seq from u's books. The caller holds
// mu and has taken it out of the state.
func (st *uiStore) forget(u *uiOwner, id string, seq uint64) {
	delete(u.ids, id)
	delete(st.owner, seq)
	if u.from.origin() {
		st.originSurfaces[u.from.id]--
	}
}

// drop deletes each surface that u owns, in one Set, when its connection
// closes (ui.md §5.5). An action for one of them that comes later finds
// no owner and is dropped.
func (st *uiStore) drop(u *uiOwner) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(u.ids) > 0 {
		n := st.state
		for id, seq := range u.ids {
			n = n.Without(seq)
			st.forget(u, id, seq)
		}
		st.state = n
		st.publish()
	}
}

// release ends u's count against the limits of ui.md §5.1, once its
// writer has stopped.
func (st *uiStore) release(u *uiOwner) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.conns--
	if u.from.origin() {
		st.originConns[u.from.id]--
	}
}

// action gives a, one action event from the attached client, to the
// owner of its surface, as an action line in the owner's out queue (ui.md
// §5.4, §6). proto finds the surface by seq and writes the owner's own
// surfaceId into the line. When the surface was created with
// sendDataModel true, the line carries its data model as proto holds it,
// with the event's edits written: the data model as the renderer holds
// it [A2UI].
// at is when proto read the event. It says why the action was dropped,
// or nil: a surface that has gone, or an owner that has gone or whose
// queue is full (ui.md §5.5).
func (st *uiStore) action(a a2ui.ActionEvent, at time.Time) error {
	st.mu.Lock()
	u, ok := st.owner[a.Seq]
	var x *a2ui.Surface
	if ok {
		x, ok = st.state.Get(a.Seq)
	}
	if !ok {
		st.mu.Unlock()
		return fmt.Errorf("no surface has seq %d", a.Seq)
	}
	var id string
	for name, seq := range u.ids {
		if seq == a.Seq {
			id = name
			break
		}
	}
	st.mu.Unlock()
	// A surface does not change once it is in a state (copy on write,
	// ui.md §4.4), so it may be read after the lock.
	if err := x.CheckAction(a); err != nil {
		return fmt.Errorf("the action on surface %q: %w", id, err)
	}
	var data *a2ui.Value
	if x.SendDataModel {
		m := a.DataModel(x)
		data = &m
	}
	if err := u.out.send(a2ui.AppendActionLine(nil, id, a, at, data)); err != nil {
		return fmt.Errorf("the owner of surface %q: %w", id, err)
	}
	return nil
}

// hopsFor is the hop chain of a surface from a connection on l (ui.md
// §8): on the session's own listener, one measured hop with the server's
// host name, role host for the user and root for root. An origin's
// listener adds its own hop in slice D (ui.md §14.3).
//
// host is HOST's form (screen.HostFact). The hop takes the plain name,
// never the %XX form (ui.md §8, Dan 2026-12-12): the client cleans every
// hop name with titlebar.HopName before it draws it. proto made host with
// HostFact, so it always decodes; a host that did not would give an empty
// name, which Check refuses, so no surface would carry a wrong name.
// A host name may hold any bytes (server.md §2.11), but a hop name is
// UTF-8 (ui.md §2), so each run of invalid bytes becomes one U+FFFD (ui.md §8):
// otherwise Check would refuse every surface on that host.
func hopsFor(l uiListener, host string) hop.Chain {
	role := hop.Host
	if l.kind == ipc.OriginRoot {
		role = hop.Root
	}
	name, _ := screen.HostName(host)
	name = strings.ToValidUTF8(name, "\uFFFD")
	return hop.Chain{{Role: role, Name: name}}
}
