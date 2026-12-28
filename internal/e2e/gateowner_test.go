//go:build linux

package e2e

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/ipc"
	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/server"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The latency gate's test owner (ui.md §3.9, runs 3 and 4): a program on
// the session socket that changes surfaces while the user types. It lives
// here, not in internal/testkit/uiowner, which is step 23 (c). It writes
// A2UI JSON lines on a connection that proto serves as one of the
// session's own (ipc.OriginUser), as a tool in the session would.

// gateWork is what the test owner does in a run.
type gateWork int

const (
	// workNone: no owner (runs 1 and 2).
	workNone gateWork = iota
	// workS14: S14's surface changes, progress, list and large, each
	// on its own surface at its own pace, all at once (run 3).
	workS14
	// workHostile: one surface of MaxSurface bytes, most of which
	// changes in each message (run 4).
	workHostile
)

// S14's workloads [S14 §4.4]: progress each 200 ms, a list of 40 rows,
// all of them changing each 2 s, and a whole surface of MaxSurface bytes
// each 10 s. The hostile owner changes its surface each 10 ms, faster
// than SSP's 20 ms frame floor, as S14's did. "As fast as proto takes the
// messages" (ui.md §3.9) cannot be done in a synctest bubble: proto takes
// a line in no virtual time, so an owner that never waits stops the
// clock. At 10 ms each frame the server sends still finds a new change,
// which is the hostile case [S14 §4.4].
const (
	progressEvery = 200 * time.Millisecond
	listEvery     = 2 * time.Second
	largeEvery    = 10 * time.Second
	hostileEvery  = 10 * time.Millisecond
	listRows      = 40
	// listNameLen makes the 40 rows about S14's 4,096 bytes in the TLV:
	// 4,080 bytes [M: TestTheGateOwnersSurfacesHaveS14sSizes].
	listNameLen = 93
)

// progressValue is the progress surface's text after n changes. Its
// change is a UI diff of 33 bytes, S14's progress change [S14 §4.4, S13
// FINDINGS §5.1]: S13's record had a 12-byte surface id, and a diff here
// names the surface by its seq, so the text is longer. The surface has no
// TextField, so proto counts no write and the diff has no writes record
// (ui.md §4.1) [M: TestTheGateOwnersSurfacesHaveS14sSizes].
func progressValue(n int) string {
	return fmt.Sprintf(`"%3d%% of the task is done"`, n%101)
}

// The components of the test owner's surfaces. The large and the hostile
// surface are the same: a Text, and the data that fills the rest.
const (
	progressComponents = `[{"id":"root","component":"Text","text":{"@path":"/p"}}]`
	listComponents     = `[{"id":"root","component":"List","children":{"componentId":"row","path":"/rows"}},{"id":"row","component":"Text","text":{"@path":"name"}}]`
	hostileComponents  = `[{"id":"root","component":"Text","text":"big"}]`
)

// gateOwner is a test owner on one session-socket connection.
type gateOwner struct {
	c    net.Conn
	r    *rand.Rand
	stop chan struct{}
	done sync.WaitGroup
}

// startGateOwner connects a test owner to srv's session socket and starts
// work. stop ends it: it closes the connection, and proto deletes its
// surfaces (ui.md §5.5). proto's first line is the capabilities line
// (ui.md §5.4). Any line after it is an error line, a refused message,
// and fails the test: the owner's every message must count.
func startGateOwner(t *testing.T, srv *server.Session, work gateWork, seed uint64) (stop func()) {
	if work == workNone {
		return func() {}
	}
	mine, proto := net.Pipe()
	srv.UIConn(proto, ipc.OriginUser)
	o := &gateOwner{c: mine, r: rand.New(rand.NewPCG(seed, 0x6f776e)), stop: make(chan struct{})}
	o.done.Add(2)
	go func() {
		defer o.done.Done()
		lines := bufio.NewScanner(mine)
		lines.Buffer(nil, 1<<20)
		for first := true; lines.Scan(); first = false {
			if first && uisock.IsCapabilities([]byte(lines.Text()+"\n")) {
				continue
			}
			t.Errorf("proto refused a line of the test owner: %s", lines.Text())
		}
	}()
	go func() {
		defer o.done.Done()
		switch work {
		case workS14:
			o.s14()
		case workHostile:
			o.hostile()
		}
	}()
	return func() {
		close(o.stop)
		o.c.Close()
		o.done.Wait()
	}
}

// send writes one line; false once the connection or the run is over.
func (o *gateOwner) send(line string) bool {
	_, err := o.c.Write([]byte(line + "\n"))
	return err == nil
}

// s14 makes the three surfaces of run 3 and changes each at its pace
// until stopped.
func (o *gateOwner) s14() {
	if !o.send(createLine("progress", progressComponents, `{"p":`+progressValue(0)+`}`)) ||
		!o.send(createLine("list", listComponents, `{"rows":`+o.rows()+`}`)) ||
		!o.send(createLine("large", hostileComponents, `{"d":`+o.fill()+`}`)) {
		return
	}
	progress, list, large := time.NewTicker(progressEvery), time.NewTicker(listEvery), time.NewTicker(largeEvery)
	defer progress.Stop()
	defer list.Stop()
	defer large.Stop()
	for n := 1; ; {
		var line string
		select {
		case <-o.stop:
			return
		case <-progress.C:
			line = dataLine("progress", "/p", progressValue(n))
			n++
		case <-list.C:
			line = dataLine("list", "/rows", o.rows())
		case <-large.C:
			line = dataLine("large", "/d", o.fill())
		}
		if !o.send(line) {
			return
		}
	}
}

// hostile makes one surface of MaxSurface bytes and changes all of its
// data, most of the surface, each hostileEvery until stopped (run 4).
func (o *gateOwner) hostile() {
	if !o.send(createLine("hostile", hostileComponents, `{"d":`+o.fill()+`}`)) {
		return
	}
	tick := time.NewTicker(hostileEvery)
	defer tick.Stop()
	for {
		select {
		case <-o.stop:
			return
		case <-tick.C:
		}
		if !o.send(dataLine("hostile", "/d", o.fill())) {
			return
		}
	}
}

func createLine(id, components, data string) string {
	return `{"version":"1.0","createSurface":{"surfaceId":"` + id + `","catalogId":"` + a2ui.CatalogID +
		`","components":` + components + `,"dataModel":` + data + `}}`
}

func dataLine(id, path, value string) string {
	return `{"version":"1.0","updateDataModel":{"surfaceId":"` + id + `","path":"` + path + `","value":` + value + `}}`
}

// rows is a JSON array of listRows rows of new random names.
func (o *gateOwner) rows() string {
	var b strings.Builder
	b.WriteByte('[')
	for i := range listRows {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"name":"` + o.text(listNameLen) + `"}`)
	}
	b.WriteByte(']')
	return b.String()
}

// fill is a JSON array of new random strings of the lengths fillLens
// gives: the data that makes a surface's create record body exactly
// MaxSurface bytes.
func (o *gateOwner) fill() string {
	var b strings.Builder
	b.WriteByte('[')
	for i, n := range fillLens() {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + o.text(n) + `"`)
	}
	b.WriteByte(']')
	return b.String()
}

// text is n bytes of random printable ASCII, with no quote or backslash so
// that it goes in a JSON string as it is. Random text is what DEFLATE
// shrinks least among text, as in S14 and ui.md §4.3.
func (o *gateOwner) text(n int) string {
	const alphabet = " !#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[]^_`abcdefghijklmnopqrstuvwxyz{|}~"
	b := make([]byte, n)
	// One draw gives 8 bytes; the slight bias of the modulo does not
	// matter here, and the hostile owner draws 1.6 MB each virtual second.
	var x uint64
	for i := range b {
		if i%8 == 0 {
			x = o.r.Uint64()
		}
		b[i] = alphabet[byte(x)%byte(len(alphabet))]
		x >>= 8
	}
	return string(b)
}

var (
	fillOnce sync.Once
	fillLen  []int
)

// fillLens is the lengths of the strings in a large or hostile surface's
// data, {"d": [...]}, that make its create record body, with the hop that
// proto gives a surface of the sim's session, exactly MaxSurface bytes
// (ui.md §4.3). The size does not depend on the text, only on the
// lengths, so it is worked out once.
func fillLens() []int {
	fillOnce.Do(func() {
		size := func(lens []int) int {
			var b strings.Builder
			b.WriteByte('[')
			for i, n := range lens {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(`"` + strings.Repeat("x", n) + `"`)
			}
			b.WriteByte(']')
			return ownerSurfaceSize(hostileComponents, `{"d":`+b.String()+`}`)
		}
		// Four strings of at most MaxString bytes hold more than
		// MaxSurface; the last one shrinks until the body fits, one byte
		// at a time past a first guess.
		lens := []int{tlv.MaxString, tlv.MaxString, tlv.MaxString, tlv.MaxString}
		lens[3] -= size(lens) - a2ui.MaxSurface
		for size(lens) > a2ui.MaxSurface {
			lens[3]--
		}
		if size(lens) != a2ui.MaxSurface {
			panic(fmt.Sprintf("no lengths give a body of exactly MaxSurface: %v gives %d", lens, size(lens)))
		}
		fillLen = lens
	})
	return fillLen
}

// ownerSurfaceSize is the create record body of a surface that the test
// owner makes with components and data, with the hop that proto gives a
// surface of the sim's session (ui.md §4.2, §8).
func ownerSurfaceSize(components, data string) int {
	m, err := a2ui.CheckJSONLine([]byte(createLine("s", components, data)+"\n"), a2ui.Remote)
	if err != nil {
		panic(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		panic(err)
	}
	name, _ := screen.HostName(simHost)
	s.Hops = hop.Chain{{Role: hop.Host, Name: name}}
	return s.Size()
}

// The test owner's surfaces have S14's sizes [S14 §4.4]: the large and
// hostile ones exactly MaxSurface bytes, "16,384 B (MaxSurface, all of
// it)", the list's 40 rows about 4,096 bytes, and a progress change a
// diff of 33 bytes.
func TestTheGateOwnersSurfacesHaveS14sSizes(t *testing.T) {
	for _, n := range []int{1, 57, 100} {
		if got := progressDiffSize(t, n); got != 33 {
			t.Errorf("progress change %d is a diff of %d bytes; want 33", n, got)
		}
	}
	o := &gateOwner{r: rand.New(rand.NewPCG(1, 2))}
	if got := ownerSurfaceSize(hostileComponents, `{"d":`+o.fill()+`}`); got != a2ui.MaxSurface {
		t.Errorf("the large surface is %d bytes; want MaxSurface, %d", got, a2ui.MaxSurface)
	}
	rows := ownerSurfaceSize(listComponents, `{"rows":`+o.rows()+`}`) - ownerSurfaceSize(listComponents, `{"rows":[]}`)
	if rows < 4000 || rows > 4096 {
		t.Errorf("the list's rows are %d bytes; want about 4,096", rows)
	}
}

// progressDiffSize is the UI diff from the progress surface at its
// creation to the surface after change n, as the server would send it
// (ui.md §4.4).
func progressDiffSize(t *testing.T, n int) int {
	t.Helper()
	check := func(line string) *a2ui.Message {
		m, err := a2ui.CheckJSONLine([]byte(line+"\n"), a2ui.Remote)
		if err != nil {
			t.Fatalf("checking %s: %v", line, err)
		}
		return m
	}
	before, err := a2ui.NewSurface(1, check(createLine("progress", progressComponents, `{"p":`+progressValue(0)+`}`)))
	if err != nil {
		t.Fatalf("making the progress surface: %v", err)
	}
	name, _ := screen.HostName(simHost)
	before.Hops = hop.Chain{{Role: hop.Host, Name: name}}
	after, err := before.Apply(check(dataLine("progress", "/p", progressValue(n))))
	if err != nil {
		t.Fatalf("changing the progress surface: %v", err)
	}
	from, err := a2ui.NewSurfaces().With(before)
	if err != nil {
		t.Fatalf("adding the progress surface: %v", err)
	}
	to, err := a2ui.NewSurfaces().With(after)
	if err != nil {
		t.Fatalf("adding the changed progress surface: %v", err)
	}
	return len(to.Diff(from))
}
