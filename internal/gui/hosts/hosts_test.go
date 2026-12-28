package hosts

import (
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/frame"
	"github.com/danielbodart/mosey/internal/gui/titlebar"
	uiview "github.com/danielbodart/mosey/internal/gui/view"
	"github.com/danielbodart/mosey/internal/hostlist"
	"github.com/danielbodart/mosey/internal/sshconfig"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// rows is each Button of the tree that view builds, as the renderer
// draws it: its label, the name and then the other names, and the host
// that its press asks for.
func rows(t *testing.T, s *a2ui.Surface) (labels, hosts []string) {
	t.Helper()
	root, full := uiview.Build(s, false)
	if root == nil || !full {
		t.Fatalf("the hosts list builds no full tree")
	}
	for _, b := range root.Children {
		if b.Type != "Button" || len(b.Children) != 1 || b.Children[0].Type != "Row" || len(b.Children[0].Children) != 2 {
			t.Fatalf("a row is %s, not a Button with a Row of two texts", b.Type)
		}
		name, others := b.Children[0].Children[0], b.Children[0].Children[1]
		if others.Variant != "caption" {
			t.Fatalf("the other names of %q are %q, not dimmer", name.Text, others.Variant)
		}
		h, ok := Host(b.Action)
		if !ok {
			t.Fatalf("row %q's press is %+v, not an open of a host", name.Text, b.Action)
		}
		labels = append(labels, name.Text+others.Text)
		hosts = append(hosts, h)
	}
	return labels, hosts
}

// alone is a row for each name.
func alone(names ...string) []Row {
	var rs []Row
	for _, n := range names {
		rs = append(rs, Row{Names: []string{n}})
	}
	return rs
}

func TestEachHostIsAButtonWhosePressOpensItInTheListsOrder(t *testing.T) {
	names := hostlist.List([]string{"dan-mac"}, []string{"box"})
	s, n, err := Surface(alone(names...), "here")
	if err != nil || n != 3 {
		t.Fatalf("Surface = %d names, %v", n, err)
	}
	labels, hosts := rows(t, s)
	want := []string{"localhost", "dan-mac", "box"}
	if !slices.Equal(labels, want) || !slices.Equal(hosts, want) {
		t.Fatalf("rows %q open %q; want %q", labels, hosts, want)
	}
	if s.Seq != Seq || s.Group != Group {
		t.Fatalf("seq %d group %q", s.Seq, s.Group)
	}
}

func TestTheHostsListIsASurfaceTheClientWouldTake(t *testing.T) {
	s, _, err := Surface(alone("localhost", "box"), "here")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		t.Fatalf("the client's checks refuse the hosts list: %v", err)
	}
}

func TestANameTheClientWouldRefuseGivesNoSurface(t *testing.T) {
	if s, _, err := Surface(alone("localhost", "\xff\xfe"), "here"); err == nil || s != nil {
		t.Fatalf("Surface took a name that is not UTF-8: %v", err)
	}
}

func TestAnUnknownHostNameIsUnnamedNotAMadeUpName(t *testing.T) {
	s, _, err := Surface(alone("localhost"), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hops) != 1 || s.Hops[0].Name != frame.Unnamed {
		t.Fatalf("the hop is %+v; want %q", s.Hops, frame.Unnamed)
	}
}

func TestTheHostsListsFrameIsThisMachineInTheLocalColour(t *testing.T) {
	s, _, err := Surface(alone("localhost"), "dan-desktop")
	if err != nil {
		t.Fatal(err)
	}
	f := frame.FactsOf(frame.Path{Here: "dan-desktop"}, frame.Surface{Hops: s.Hops, Label: s.Label})
	if f.Kind != titlebar.Local || f.Chain() != "dan-desktop" {
		t.Fatalf("the frame is %v %q; want local dan-desktop", f.Kind, f.Chain())
	}
}

func TestALongListShowsTheNamesThatFitInOneSurface(t *testing.T) {
	var names []string
	for i := range 2000 {
		names = append(names, strings.Repeat("x", 240)+strconv.Itoa(i))
	}
	s, n, err := Surface(alone(names...), "here")
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 || n >= len(names) || s.Size() > a2ui.MaxSurface {
		t.Fatalf("shows %d names in %d bytes", n, s.Size())
	}
	// One name more does not fit: the list of n+1 names shows n too.
	if _, m, _ := Surface(alone(names[:n+1]...), "here"); m != n {
		t.Fatalf("%d names show, but %d fit", n, m)
	}
	if _, hosts := rows(t, s); !slices.Equal(hosts, names[:n]) {
		t.Fatal("the names that show are not the first ones")
	}
}

func TestNamesTakesBothSourcesAndKeepsOneWhenTheOtherFails(t *testing.T) {
	state := t.TempDir()
	if err := hostlist.Add(state, "box"); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"/home/u/.ssh/config": "Host dan-mac\n"}
	e := sshconfig.Env{Home: "/home/u", ReadFile: func(name string) ([]byte, error) {
		if s, ok := files[name]; ok {
			return []byte(s), nil
		}
		return nil, fs.ErrNotExist
	}}
	got, errs := Names(e, state)
	if len(errs) != 0 || !slices.Equal(got, []string{"localhost", "dan-mac", "box"}) {
		t.Fatalf("Names = %q, %v", got, errs)
	}
	files["/home/u/.ssh/config"] = "Include config\n"
	got, errs = Names(e, state)
	if len(errs) != 1 || !slices.Equal(got, []string{"localhost", "box"}) {
		t.Fatalf("with a config that fails, Names = %q, %v", got, errs)
	}
}

func TestHostIsOnlyTheListsOpen(t *testing.T) {
	ctx := a2ui.ObjectOf(a2ui.M("host", a2ui.StringValue("box")))
	if h, ok := Host(a2ui.ActionEvent{Name: Open, Context: ctx}); !ok || h != "box" {
		t.Fatalf("Host = %q, %v", h, ok)
	}
	if _, ok := Host(a2ui.ActionEvent{Name: "other", Context: ctx}); ok {
		t.Fatal("Host took another action")
	}
	if _, ok := Host(a2ui.ActionEvent{Name: Open, Context: a2ui.ObjectOf(a2ui.M("host", a2ui.NumberValue(1)))}); ok {
		t.Fatal("Host took a host that is not a string")
	}
}

// config is a resolver over one ~/.ssh/config of text, as a start reads
// it.
func config(t *testing.T, text string) func(string) (Destination, error) {
	t.Helper()
	return Resolver(sshconfig.Env{Home: "/home/u", LocalUser: "u", ReadFile: func(name string) ([]byte, error) {
		if name == "/home/u/.ssh/config" {
			return []byte(text), nil
		}
		return nil, fs.ErrNotExist
	}})
}

func TestTheNamesOfOneHostShareARowThatOpensTheFirstName(t *testing.T) {
	resolve := config(t, "Host blade b\n  HostName blade.lan\nHost other\n  HostName other.lan\n")
	got := Rows([]string{"localhost", "blade", "other", "blade.lan", "b"}, resolve)
	want := [][]string{{"localhost"}, {"blade", "blade.lan", "b"}, {"other"}}
	if len(got) != len(want) {
		t.Fatalf("rows %v; want %v", got, want)
	}
	for i := range want {
		if !slices.Equal(got[i].Names, want[i]) {
			t.Fatalf("rows %v; want %v", got, want)
		}
	}
	s, n, err := Surface(got, "here")
	if err != nil || n != 3 {
		t.Fatalf("Surface = %d rows, %v", n, err)
	}
	labels, hosts := rows(t, s)
	if !slices.Equal(labels, []string{"localhost", "blade · blade.lan, b", "other"}) || !slices.Equal(hosts, []string{"localhost", "blade", "other"}) {
		t.Fatalf("rows %q open %q", labels, hosts)
	}
}

func TestAnotherUserPortOrPathIsAnotherRow(t *testing.T) {
	resolve := config(t, "Host a\n  HostName box.lan\n"+
		"Host root\n  HostName box.lan\n  User root\n"+
		"Host alt\n  HostName box.lan\n  Port 2222\n"+
		"Host via\n  HostName box.lan\n  ProxyJump gate\n"+
		"Host cmd\n  HostName box.lan\n  ProxyCommand nc %h %p\n")
	got := Rows([]string{"a", "root", "alt", "via", "cmd", "box.lan"}, resolve)
	if len(got) != 5 || !slices.Equal(got[0].Names, []string{"a", "box.lan"}) {
		t.Fatalf("rows %v; want five, the first a and box.lan", got)
	}
}

func TestLocalhostAndANameThatDoesNotResolveStayAlone(t *testing.T) {
	// localhost is this machine with no ssh, so a name that leads to
	// it over ssh is another row. A config that refuses a name says
	// nothing of where it leads.
	resolve := config(t, "Host me\n  HostName localhost\nHost bad\n  HostName box.lan\n  CanonicalizeHostname yes\nHost box\n  HostName box.lan\n")
	got := Rows([]string{"localhost", "me", "bad", "box"}, resolve)
	if len(got) != 4 {
		t.Fatalf("rows %v; want four rows", got)
	}
}

func TestRowsReadsTheConfigOnceAndAtMostMaxItemsNames(t *testing.T) {
	reads := 0
	resolve := Resolver(sshconfig.Env{Home: "/home/u", LocalUser: "u", ReadFile: func(name string) ([]byte, error) {
		reads++
		if name == "/home/u/.ssh/config" {
			return []byte("Host *\n  User u\n"), nil
		}
		return nil, fs.ErrNotExist
	}})
	var names []string
	for i := range tlv.MaxItems + 10 {
		names = append(names, "h"+strconv.Itoa(i))
	}
	got := Rows(names, resolve)
	if len(got) != tlv.MaxItems {
		t.Fatalf("%d rows; want %d", len(got), tlv.MaxItems)
	}
	if reads > 2 {
		t.Fatalf("the config files were read %d times", reads)
	}
}

func TestARowWithNoNameGivesNoSurface(t *testing.T) {
	if s, _, err := Surface([]Row{{}}, "here"); err == nil || s != nil {
		t.Fatal("Surface took a row with no name")
	}
}

// A Text reads Markdown (B12), but a host's names are facts: each shows
// exactly, marks and all, and a press asks for the name as it is.
func TestAHostNameWithMarksShowsExactly(t *testing.T) {
	s, _, err := Surface([]Row{{Names: []string{"_build_", "a*b*c"}}}, "here")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := uiview.Build(s, false)
	label := root.Children[0].Children[0]
	name, others := label.Children[0], label.Children[1]
	if name.Text != "_build_" || len(name.Runs) != 1 || name.Runs[0].Style != 0 || !strings.Contains(others.Text, "a*b*c") || len(others.Runs) != 1 {
		t.Errorf("the row shows %q %q, %q %q", name.Text, name.Runs, others.Text, others.Runs)
	}
	if h, ok := Host(root.Children[0].Action); !ok || h != "_build_" {
		t.Errorf("the press asks for %q", h)
	}
}
