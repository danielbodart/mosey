package hosts

import (
	"fmt"
	"math"
	"sort"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/markdown"
	"github.com/danielbodart/mosey/internal/hostlist"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

const (
	// Seq is the hosts list's key in moseygui's UI state. proto gives
	// seqs from 1 up, one for each create (ui.md §4.1), so it never
	// reaches this one; and 0 is the local layout's (cmd/moseygui) [D:
	// Claude, 2026-12-13, Dan's standing call: the far end of the seqs
	// keeps the local surface apart with no new field].
	Seq = math.MaxUint64
	// Group is the hosts list's group (ui.md §7.1).
	Group = "machines"
	// Open is the action of a press on a host. Its context holds the
	// host's name as "host".
	Open = "open"
)

// line is the hosts list's createSurface with no data: a List over
// /hosts, each row a Button whose action context is the row's first
// name (ui.md §10: a row binds its value, never its position). Its label
// is a Row of that name and, dimmer, the row's other names. A Text reads
// Markdown (B12), so the label binds "label", the name escaped, and the
// action binds "name", the name as it is: each name shows exactly.
// The default of align is stretch (B32), so the List sets start and the
// Row center: the alignments of before B32, which keep the look.
const line = `{"version":"1.0","createSurface":{"surfaceId":"hosts",` +
	`"catalogId":"https://github.com/danielbodart/mosey/catalog/v1",` +
	`"metadata":{"extensions":{"mosey_group":"machines","mosey_label":"hosts"}},` +
	`"components":[` +
	`{"id":"root","component":"List","children":{"componentId":"row","path":"/hosts"},"weight":1,"align":"start"},` +
	`{"id":"row","component":"Button","child":"label","variant":"borderless",` +
	`"action":{"event":{"name":"open","context":{"host":{"@path":"name"}}}}},` +
	`{"id":"label","component":"Row","children":["name","others"],"align":"center"},` +
	`{"id":"name","component":"Text","text":{"@path":"label"}},` +
	`{"id":"others","component":"Text","text":{"@path":"others"},"variant":"caption"}` +
	`],"dataModel":{"hosts":[]}}}` + "\n"

// Names is the hosts of the list (ui.md §7.1, hostlist.List): the
// literal Host names of the ssh config that e reads, and the names in
// the hosts file under stateDir. A source that fails gives no names and
// its error, and the other still counts: a mistake in one file must not
// hide the hosts of the other.
func Names(e sshconfig.Env, stateDir string) ([]string, []error) {
	var errs []error
	config, err := sshconfig.HostNames(e)
	if err != nil {
		errs = append(errs, err)
	}
	file, err := hostlist.Load(stateDir)
	if err != nil {
		errs = append(errs, err)
	}
	return hostlist.List(config, file), errs
}

// Surface is the hosts list of rows (Rows), in their order, from the
// machine here (its host name, for the hop chain), and how many rows it
// shows. The rows past tlv.MaxItems, or past what fits in
// a2ui.MaxSurface, do not show: a list pages large data (G20 (3)), and
// the list is built from local files, which the user can make as long
// as they like.
func Surface(rows []Row, here string) (*a2ui.Surface, int, error) {
	for _, r := range rows {
		if len(r.Names) == 0 {
			return nil, 0, fmt.Errorf("the hosts list has a row with no name")
		}
	}
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		return nil, 0, fmt.Errorf("the hosts list breaks the catalog: %w", err)
	}
	base, err := a2ui.NewSurface(Seq, m)
	if err != nil {
		return nil, 0, fmt.Errorf("the hosts list breaks the catalog: %w", err)
	}
	// The one hop is this machine, measured: the frame gives it the
	// local colour (gui/frame). An unknown host name is frame.Unnamed,
	// as in every other frame, not a name that nothing measured.
	if here == "" {
		here = frame.Unnamed
	}
	base.Hops = hop.Chain{{Role: hop.Host, Name: here}}
	if err := base.Hops.Check(); err != nil {
		return nil, 0, fmt.Errorf("the hosts list's hop: %w", err)
	}
	with := func(n int) *a2ui.Surface {
		data := make([]a2ui.Value, n)
		for i, r := range rows[:n] {
			data[i] = a2ui.ObjectOf(a2ui.M("name", a2ui.StringValue(r.Names[0])),
				a2ui.M("label", a2ui.StringValue(markdown.Escape(r.Names[0]))),
				a2ui.M("others", a2ui.StringValue(markdown.Escape(r.others()))))
		}
		s := *base
		s.Data = a2ui.ObjectOf(a2ui.M("hosts", a2ui.ArrayOf(data...)))
		return &s
	}
	most := min(len(rows), tlv.MaxItems)
	// The largest count that fits: the size grows with the count.
	n := sort.Search(most+1, func(n int) bool { return n > 0 && with(n).Size() > a2ui.MaxSurface }) - 1
	s := with(n)
	// The data rows are added after the JSON check, so the whole surface
	// goes through the client's checks too: the list holds nothing that
	// the socket would refuse (ui.md §7.1).
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		return nil, 0, fmt.Errorf("the hosts list breaks the client's checks: %w", err)
	}
	return s, n, nil
}

// Host is the host that a press on the hosts list asks for: the "host"
// of the event's context, when the event is the list's Open.
func Host(ev a2ui.ActionEvent) (string, bool) {
	if ev.Name != Open || ev.Context.Kind != a2ui.Object {
		return "", false
	}
	for _, m := range ev.Context.O {
		if m.K == "host" && m.V.Kind == a2ui.String {
			return m.V.S, true
		}
	}
	return "", false
}
