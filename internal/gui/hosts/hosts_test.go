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
)

// rows is each Button of the tree that view builds, as the renderer
// draws it: its label and the host that its press asks for.
func rows(t *testing.T, s *a2ui.Surface) (labels, hosts []string) {
	t.Helper()
	root, full := uiview.Build(s, false)
	if root == nil || !full {
		t.Fatalf("the hosts list builds no full tree")
	}
	for _, b := range root.Children {
		if b.Type != "Button" || len(b.Children) != 1 {
			t.Fatalf("a row is %s, not a Button with a label", b.Type)
		}
		h, ok := Host(b.Action)
		if !ok {
			t.Fatalf("row %q's press is %+v, not an open of a host", b.Children[0].Text, b.Action)
		}
		labels = append(labels, b.Children[0].Text)
		hosts = append(hosts, h)
	}
	return labels, hosts
}

func TestEachHostIsAButtonWhosePressOpensItInTheListsOrder(t *testing.T) {
	names := hostlist.List([]string{"dan-mac"}, []string{"box"})
	s, n, err := Surface(names, "here")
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
	s, _, err := Surface([]string{"localhost", "box"}, "here")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a2ui.NewSurfaces().With(s); err != nil {
		t.Fatalf("the client's checks refuse the hosts list: %v", err)
	}
}

func TestANameTheClientWouldRefuseGivesNoSurface(t *testing.T) {
	if s, _, err := Surface([]string{"localhost", "\xff\xfe"}, "here"); err == nil || s != nil {
		t.Fatalf("Surface took a name that is not UTF-8: %v", err)
	}
}

func TestAnUnknownHostNameIsUnnamedNotAMadeUpName(t *testing.T) {
	s, _, err := Surface([]string{"localhost"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hops) != 1 || s.Hops[0].Name != frame.Unnamed {
		t.Fatalf("the hop is %+v; want %q", s.Hops, frame.Unnamed)
	}
}

func TestTheHostsListsFrameIsThisMachineInTheLocalColour(t *testing.T) {
	s, _, err := Surface([]string{"localhost"}, "dan-desktop")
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
	s, n, err := Surface(names, "here")
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 || n >= len(names) || s.Size() > a2ui.MaxSurface {
		t.Fatalf("shows %d names in %d bytes", n, s.Size())
	}
	// One name more does not fit: the list of n+1 names shows n too.
	if _, m, _ := Surface(names[:n+1], "here"); m != n {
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
