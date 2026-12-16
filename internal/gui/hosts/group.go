package hosts

import (
	"strings"

	"github.com/danielbodart/mosey/internal/hostlist"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// Destination is where a name of the hosts list leads, after mosey's own
// ssh_config resolution with no options, as a press starts it
// (sshconfig.Resolve). Two names with the same Destination are one host,
// and share one row (ui.md §7.1) [D: Dan, 2026-12-16: "collapse host
// entries so all aliases for the same host are on one line"].
//
// The user, the host name and the port say which account on which
// machine, as the copy consent's remembered host does (client.hostKey).
// The jump hosts and the proxy command are in it too [D: Claude,
// 2026-12-16, Dan's standing call: through another path the same private
// address can be another machine, and a press goes by the row's first
// name only].
type Destination struct {
	User, HostName string
	Port           int
	ProxyJump      string
	ProxyCommand   string
}

// Resolver gives the Destination of a name, as a start from the hosts
// list resolves it: the default config of e, no options. It reads each
// file once for all the names it resolves, so a list of n names costs
// one read of the config, not n.
func Resolver(e sshconfig.Env) func(name string) (Destination, error) {
	type file struct {
		b   []byte
		err error
	}
	read, files := e.ReadFile, map[string]file{}
	e.ReadFile = func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			f.b, f.err = read(name)
			files[name] = f
		}
		return f.b, f.err
	}
	return func(name string) (Destination, error) {
		r, err := sshconfig.Resolve(sshconfig.Request{Destination: name}, e)
		if err != nil {
			return Destination{}, err
		}
		return Destination{User: r.User, HostName: r.HostName, Port: r.Port,
			ProxyJump: r.ProxyJumpText, ProxyCommand: r.ProxyCommand}, nil
	}
}

// Row is one row of the hosts list: the names that lead to one
// Destination, in the list's order. A press uses Names[0].
type Row struct{ Names []string }

// Rows puts the names that lead to the same Destination in one row, in
// the order of each row's first name. localhost is this machine with no
// ssh (bootstrap.md §2.2), so no ssh_config applies to it: it is never
// resolved and stays a row of its own. A name that resolve refuses stays
// a row of its own too: nothing says where it leads. Only the first
// tlv.MaxItems names count, the most rows that a list shows, so the work
// is bounded however long the sources are.
func Rows(names []string, resolve func(string) (Destination, error)) []Row {
	names = names[:min(len(names), tlv.MaxItems)]
	var rows []Row
	at := map[Destination]int{}
	for _, n := range names {
		if strings.EqualFold(n, hostlist.Localhost) {
			rows = append(rows, Row{Names: []string{n}})
			continue
		}
		d, err := resolve(n)
		if err != nil {
			rows = append(rows, Row{Names: []string{n}})
			continue
		}
		if i, ok := at[d]; ok {
			rows[i].Names = append(rows[i].Names, n)
			continue
		}
		at[d] = len(rows)
		rows = append(rows, Row{Names: []string{n}})
	}
	return rows
}

// others is the text after a row's first name: its other names, after a
// middle dot, or "" for none. It shows dimmer (ui.md §7.1).
func (r Row) others() string {
	if len(r.Names) < 2 {
		return ""
	}
	return " · " + strings.Join(r.Names[1:], ", ")
}
