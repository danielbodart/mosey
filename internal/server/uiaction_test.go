package server

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/handshake"
	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// actionLine is an action line as an owner reads it (ui.md §5.4).
type actionLine struct {
	Version string `json:"version"`
	Action  struct {
		Name      string          `json:"name"`
		SurfaceID string          `json:"surfaceId"`
		Source    string          `json:"sourceComponentId"`
		Timestamp string          `json:"timestamp"`
		Context   json.RawMessage `json:"context"`
		Metadata  *struct {
			Extensions map[string]json.RawMessage `json:"extensions"`
		} `json:"metadata"`
	} `json:"action"`
}

func readAction(t *testing.T, line string) actionLine {
	t.Helper()
	var a actionLine
	if err := json.Unmarshal([]byte(line), &a); err != nil || a.Version != "1.0" || a.Action.Name == "" {
		t.Fatalf("%q is not an action line: %v", line, err)
	}
	return a
}

// presser is the client side of the UI event stream: it appends actions
// and gives the stream to the client's UI endpoint, as the client's pump
// does (ui.md §3.8, §6).
type presser struct {
	ep     *ssp.Endpoint[*a2ui.Events, *a2ui.Surfaces]
	events *a2ui.Events
}

func (p *presser) press(t *testing.T, seq uint64, name string, ctx a2ui.Value) {
	t.Helper()
	if err := p.events.Act(a2ui.ActionEvent{Seq: seq, Name: name, Source: "root", Context: ctx}); err != nil {
		t.Fatal(err)
	}
	p.ep.Set(p.events)
}

// attachUI attaches a client that offers ui, and waits until it holds the
// store's surfaces.
func attachUI(t *testing.T, r *uiRig) *presser {
	t.Helper()
	_, ui := r.dial(handshake.ChannelTerminal, handshake.ChannelUI)
	holds(t, r.s, ui)
	return &presser{ep: ui, events: a2ui.NewEvents()}
}

var rfc3339Millis = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`)

// ui.md §5.4, §5.5, §6: an action goes only to the connection that owns
// its surface, named by that connection's own surfaceId, with the
// context that the client resolved and the time at which proto read it;
// actions come in the order of the stream, and a surface without
// sendDataModel sends no data model.
func TestAnActionGoesOnlyToItsOwner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		a, b := connect(t, r.s, ownListener), connect(t, r.s, ownListener)
		a.send(create("one"))
		a.served()
		b.send(create("one"))
		b.served()
		p := attachUI(t, r)

		p.press(t, 1, "first", a2ui.ObjectOf(a2ui.M("plan", a2ui.StringValue("p1"))))
		p.press(t, 1, "second", a2ui.ObjectOf())
		for _, want := range []struct{ name, ctx string }{{"first", `{"plan":"p1"}`}, {"second", `{}`}} {
			got := readAction(t, a.next()).Action
			if got.Name != want.name || got.SurfaceID != "one" || got.Source != "root" || string(got.Context) != want.ctx || got.Metadata != nil {
				t.Errorf("the owner got %+v; want %s with %s", got, want.name, want.ctx)
			}
			if !rfc3339Millis.MatchString(got.Timestamp) {
				t.Errorf("the timestamp %q is not RFC 3339 with milliseconds", got.Timestamp)
			}
			if at, err := time.Parse(time.RFC3339, got.Timestamp); err != nil || !at.Equal(time.Now().Truncate(time.Millisecond)) {
				t.Errorf("the timestamp %q is not when proto read the event (%v): %v", got.Timestamp, time.Now(), err)
			}
		}
		p.press(t, 2, "theirs", a2ui.ObjectOf())
		if got := readAction(t, b.next()).Action; got.Name != "theirs" || got.SurfaceID != "one" {
			t.Errorf("the other owner got %+v", got)
		}
		// b's action went before a's probe is answered: a got no line of it.
		a.served()
	})
}

// ui.md §5.4: a surface created with sendDataModel true sends its data
// model, as proto holds it, in action.metadata.extensions.mosey_dataModel.
func TestAnActionCarriesTheDataModelWhenItsSurfaceAsks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o := connect(t, r.s, ownListener)
		o.send(strings.Replace(create("s"), `"surfaceId":"s",`, `"surfaceId":"s","sendDataModel":true,`, 1))
		o.send(`{"version":"1.0","updateDataModel":{"surfaceId":"s","path":"/n","value":7}}`)
		o.served()
		p := attachUI(t, r)
		p.press(t, 1, "go", a2ui.ObjectOf())
		got := readAction(t, o.next()).Action
		if got.Metadata == nil || len(got.Metadata.Extensions) != 1 || string(got.Metadata.Extensions[a2ui.ExtDataModel]) != `{"n":7}` {
			t.Errorf("the action's metadata is %+v; want the data model {\"n\":7}", got.Metadata)
		}
	})
}

// ui.md §5.5: an action for a surface that has gone is dropped, and the
// actions after it still go.
func TestAnActionForASurfaceThatHasGoneIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o := connect(t, r.s, ownListener)
		o.send(create("one"))
		o.send(create("two"))
		o.send(`{"version":"1.0","deleteSurface":{"surfaceId":"one"}}`)
		o.served()
		p := attachUI(t, r)
		p.press(t, 1, "lost", a2ui.ObjectOf())
		p.press(t, 99, "nowhere", a2ui.ObjectOf())
		p.press(t, 2, "kept", a2ui.ObjectOf())
		if got := readAction(t, o.next()).Action; got.Name != "kept" || got.SurfaceID != "two" {
			t.Errorf("the owner got %+v; want only the action on two", got)
		}
	})
}

// ui.md §5.4, §5.5: an owner that does not read fills its out queue;
// proto then closes the connection, and its surfaces go.
func TestAFullOutQueueClosesTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o := connect(t, r.s, ownListener)
		// Each action line carries a data model of about 12 KB, so a few
		// dozen fill MaxOutQueue.
		big := strings.Repeat("x", 4000)
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"` + a2ui.CatalogID + `","sendDataModel":true,` +
			`"components":[{"id":"root","component":"Text","text":"hello"}],"dataModel":{"a":"` + big + `","b":"` + big + `","c":"` + big + `"}}}`)
		o.served()
		p := attachUI(t, r)
		for range MaxOutQueue/12000 + 2 {
			p.press(t, 1, "go", a2ui.ObjectOf())
		}
		// The owner reads nothing until its surface has gone from the
		// client too.
		deadline := time.After(10 * time.Second)
		for {
			if got, _ := p.ep.Remote(); got.Len() == 0 {
				break
			}
			select {
			case <-p.ep.RemoteChanged():
			case <-deadline:
				t.Fatal("the surface of an owner that does not read stayed")
			}
		}
		if _, err := io.ReadAll(o.c); err != nil {
			t.Errorf("reading what proto wrote before the close: %v", err)
		}
		synctest.Wait()
		r.s.ui.mu.Lock()
		conns := r.s.ui.conns
		r.s.ui.mu.Unlock()
		if conns != 0 {
			t.Errorf("%d connections still count after the close", conns)
		}
	})
}

// recorder is a connection whose writes are kept.
type recorder struct {
	strings.Builder
	closed bool
}

func (r *recorder) Close() error { r.closed = true; return nil }

// ui.md §5.1, §5.3: the writer writes the lines in the order sent, and
// finish writes the lines that wait before it closes the connection; then
// no more lines are taken.
func TestTheOutQueueWritesItsLinesBeforeItCloses(t *testing.T) {
	c := &recorder{}
	q := newUIOut(c)
	for _, l := range []string{"a\n", "b\n", "c\n"} {
		if err := q.send([]byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	q.finish()
	if err := q.send([]byte("late\n")); err == nil {
		t.Error("a line after finish was taken")
	}
	q.run()
	if c.String() != "a\nb\nc\n" || !c.closed {
		t.Errorf("wrote %q, closed %v", c.String(), c.closed)
	}
}

// ui.md §5.4: a line that would take the queue past MaxOutQueue closes
// the connection at once, and the lines that wait are dropped.
func TestALineOverMaxOutQueueClosesAtOnce(t *testing.T) {
	c := &recorder{}
	q := newUIOut(c)
	if err := q.send(make([]byte, MaxOutQueue)); err != nil {
		t.Fatalf("a queue of exactly MaxOutQueue: %v", err)
	}
	if err := q.send([]byte("\n")); err == nil || !c.closed {
		t.Fatalf("one byte past MaxOutQueue: %v, closed %v", err, c.closed)
	}
	q.run()
	if c.Len() != 0 {
		t.Errorf("wrote %d bytes after a full queue", c.Len())
	}
}

// ignorableDiff is a client's UI event diff that appends to stream n
// events of a later release's kind that its sender marks as one to
// ignore, each with a body of size bytes (ui.md §6).
func ignorableDiff(stream *a2ui.Events, n, size int) []byte {
	b := tlv.AppendUvarint(nil, stream.Len())
	b = tlv.AppendUvarint(b, uint64(n))
	for range n {
		b = tlv.AppendKindRecord(b, tlv.Ignorable|0x01, make([]byte, size))
	}
	return b
}

// ui.md §6: an ignorable event keeps its index in the stream and does
// nothing; the actions around it go in stream order.
func TestAnIgnorableEventDoesNothing(t *testing.T) {
	stream := a2ui.NewEvents()
	if err := stream.Act(a2ui.ActionEvent{Seq: 1, Name: "before", Source: "root", Context: a2ui.ObjectOf()}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Apply(ignorableDiff(stream, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := stream.Act(a2ui.ActionEvent{Seq: 1, Name: "after", Source: "root", Context: a2ui.ObjectOf()}); err != nil {
		t.Fatal(err)
	}
	var got []string
	read, err := readActions(stream, 0, func(a a2ui.ActionEvent) { got = append(got, a.Name) })
	if err != nil || read != 3 || strings.Join(got, ",") != "before,after" {
		t.Errorf("read to %d with %v and gave %q; want 3, nil and before,after", read, err, got)
	}
}

// ssp.md §10.1: a stream that forgot events proto has not read is a
// client that ignored flow control. Nothing is skipped silently, so proto
// reads none of it, and the error ends the attachment.
func TestAStreamThatForgotUnreadEventsIsAnError(t *testing.T) {
	stream := a2ui.NewEvents()
	// Three diffs of 6 events of MaxKeyEvent, about 96 KiB each, so each
	// is within MaxDiffBytes: more than RetainBytes keeps.
	for range 3 {
		if err := stream.Apply(ignorableDiff(stream, 6, a2ui.MaxKeyEvent)); err != nil {
			t.Fatal(err)
		}
	}
	if kept := stream.Since(0); uint64(len(kept)) == stream.Len() {
		t.Fatalf("the stream still keeps all %d events", len(kept))
	}
	if err := stream.Act(a2ui.ActionEvent{Seq: 1, Name: "late", Source: "root", Context: a2ui.ObjectOf()}); err != nil {
		t.Fatal(err)
	}
	called := false
	read, err := readActions(stream, 0, func(a2ui.ActionEvent) { called = true })
	if err == nil || read != 0 || called {
		t.Errorf("read to %d with %v, an action given: %v; want an error, 0 and none", read, err, called)
	}
	// From an event that the stream still keeps, the read goes on.
	read, err = readActions(stream, stream.Len()-1, func(a2ui.ActionEvent) { called = true })
	if err != nil || read != stream.Len() || !called {
		t.Errorf("from a kept event: read to %d with %v, an action given: %v", read, err, called)
	}
}

// ui.md §5.4, §5.6: the value of an obscured TextField goes to the owner
// of its surface in the context, and with sendDataModel in the data
// model, with the renderer's edits written; proto's own data model, which
// the UI state holds, does not take them.
func TestTheTypedValueGoesToItsOwnerInTheContextAndTheDataModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o, other := connect(t, r.s, ownListener), connect(t, r.s, ownListener)
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"pass","catalogId":"` + a2ui.CatalogID + `","sendDataModel":true,` +
			`"components":[{"id":"root","component":"TextField","label":"Password","value":{"@path":"/pass"},"variant":"obscured"}],"dataModel":{"n":1,"pass":""}}}`)
		o.served()
		other.send(create("one"))
		other.served()
		p := attachUI(t, r)
		if err := p.events.Act(a2ui.ActionEvent{Seq: 1, Name: "ok", Source: "root", Secret: true,
			Context: a2ui.ObjectOf(a2ui.M("pass", a2ui.StringValue("hunter2"))),
			Edits:   []a2ui.Edit{{Path: "/pass", Value: a2ui.StringValue("hunter2")}}}); err != nil {
			t.Fatal(err)
		}
		p.ep.Set(p.events)
		got := readAction(t, o.next()).Action
		if string(got.Context) != `{"pass":"hunter2"}` || got.Metadata == nil || string(got.Metadata.Extensions[a2ui.ExtDataModel]) != `{"n":1,"pass":"hunter2"}` {
			t.Errorf("the owner got %s and %+v", got.Context, got.Metadata)
		}
		if s, ok := state(r.s).Get(1); !ok || strings.Contains(string(a2ui.AppendValueJSON(nil, s.Data)), "hunter2") {
			t.Errorf("proto's data model took the edit, or the surface has gone: %v", ok)
		}
		other.served()
	})
}

// ui.md §6, §7: a longText field's value of MaxLongText bytes goes to the
// owner in the context and in the data model; proto drops an action
// whose long string is at a path that no longText field binds.
func TestALongTextValueGoesToItsOwnerAndALongStringElsewhereIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, stop := newUIRig(t)
		defer stop()
		o := connect(t, r.s, ownListener)
		o.send(`{"version":"1.0","createSurface":{"surfaceId":"notes","catalogId":"` + a2ui.CatalogID + `","sendDataModel":true,` +
			`"components":[{"id":"root","component":"Column","children":["notes","name"]},` +
			`{"id":"notes","component":"TextField","label":"Notes","value":{"@path":"/notes"},"variant":"longText"},` +
			`{"id":"name","component":"TextField","label":"Name","value":{"@path":"/name"}}],"dataModel":{}}}`)
		o.served()
		p := attachUI(t, r)
		long := strings.Repeat("x", tlv.MaxLongText)
		for _, a := range []a2ui.ActionEvent{
			{Seq: 1, Name: "wrong", Source: "root", Context: a2ui.ObjectOf(),
				Edits: []a2ui.Edit{{Path: "/name", Value: a2ui.StringValue(long)}}},
			{Seq: 1, Name: "save", Source: "root", Context: a2ui.ObjectOf(a2ui.M("notes", a2ui.StringValue(long)))},
			{Seq: 1, Name: "edit", Source: "root", Context: a2ui.ObjectOf(),
				Edits: []a2ui.Edit{{Path: "/notes", Value: a2ui.StringValue(long)}}},
		} {
			if err := p.events.Act(a); err != nil {
				t.Fatal(err)
			}
		}
		p.ep.Set(p.events)
		got := readAction(t, o.next()).Action
		if got.Name != "save" || string(got.Context) != `{"notes":"`+long+`"}` {
			t.Errorf("the owner's first action is %q, with a context of %d bytes", got.Name, len(got.Context))
		}
		got = readAction(t, o.next()).Action
		if got.Name != "edit" || got.Metadata == nil || string(got.Metadata.Extensions[a2ui.ExtDataModel]) != `{"notes":"`+long+`"}` {
			t.Errorf("the owner's second action is %q, with %+v", got.Name, got.Metadata)
		}
	})
}

// ui.md §5.6: proto zeroes each marked event once it has read it, in
// every state of the stream, and with it the strings of the event that
// act saw; an event with no mark stays.
func TestProtoZeroesAMarkedEventOnceItReadsIt(t *testing.T) {
	stream := a2ui.NewEvents()
	if err := stream.Act(a2ui.ActionEvent{Seq: 1, Name: "ok", Source: "root", Secret: true, Context: a2ui.ObjectOf(a2ui.M("p", a2ui.StringValue("hunter2")))}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Act(a2ui.ActionEvent{Seq: 1, Name: "plain", Source: "root", Context: a2ui.ObjectOf(a2ui.M("p", a2ui.StringValue("open text")))}); err != nil {
		t.Fatal(err)
	}
	old := stream.Clone()
	var seen []a2ui.ActionEvent
	var values []string
	if _, err := readActions(stream, 0, func(a a2ui.ActionEvent) {
		seen = append(seen, a)
		values = append(values, strings.Clone(a.Context.O[0].V.S))
	}); err != nil {
		t.Fatal(err)
	}
	if len(values) != 2 || values[0] != "hunter2" {
		t.Fatalf("act saw %q", values)
	}
	for _, s := range []*a2ui.Events{stream, old} {
		if d := s.Diff(a2ui.NewEvents()); strings.Contains(string(d), "hunter2") || !strings.Contains(string(d), "open text") {
			t.Errorf("a state keeps the value, or lost the plain event: %q", d)
		}
	}
	if v := seen[0].Context.O[0].V.S; v != string(make([]byte, 7)) {
		t.Errorf("the event that act saw keeps %q", v)
	}
}

// ui.md §5.6: the out queue zeroes each line once it writes it,
// and each line that it drops.
func TestTheOutQueueZeroesEachLine(t *testing.T) {
	c := &recorder{}
	q := newUIOut(c)
	written := []byte("secret line\n")
	if err := q.send(written); err != nil {
		t.Fatal(err)
	}
	q.finish()
	late := []byte("late secret\n")
	q.send(late)
	q.run()
	if c.String() != "secret line\n" {
		t.Errorf("wrote %q", c.String())
	}
	for _, l := range [][]byte{written, late} {
		if strings.Trim(string(l), "\x00") != "" {
			t.Errorf("a line keeps %q", l)
		}
	}
	full := newUIOut(&recorder{})
	waiting := []byte("waiting secret\n")
	full.send(waiting)
	full.send(make([]byte, MaxOutQueue))
	if strings.Trim(string(waiting), "\x00") != "" {
		t.Errorf("a dropped line keeps %q", waiting)
	}
}
