package a2ui_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"math"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/ssp"
	"github.com/danielbodart/mosey/internal/testkit/netsim"
	"github.com/danielbodart/mosey/internal/transport"
	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// This file is an external test package, so that it may import ssp and
// netsim, which the UI packages never import (G20 (2), ui.md §4.3).

// datagrams is SSP's Datagrams over a bare netsim socket, as in ssp's own
// netsim tests: it sends to wherever the peer was last heard from, so it
// follows the client through a profile's roams. It records the largest
// fragment count of an instruction that it sends.
type datagrams struct {
	conn *netsim.Conn
	mu   sync.Mutex
	peer netip.AddrPort
	most int
	in   chan []byte
	err  chan error
	done chan struct{}
}

func newDatagrams(conn *netsim.Conn, peer netip.AddrPort) *datagrams {
	d := &datagrams{conn: conn, peer: peer, in: make(chan []byte), err: make(chan error, 1), done: make(chan struct{})}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromAddrPort(buf)
			if err != nil {
				d.err <- err
				return
			}
			d.mu.Lock()
			d.peer = from
			d.mu.Unlock()
			select {
			case d.in <- append([]byte(nil), buf[:n]...):
			case <-d.done:
				return
			}
		}
	}()
	return d
}

func (d *datagrams) Send(p []byte) error {
	d.mu.Lock()
	peer := d.peer
	if c := fragmentCount(p); c > d.most {
		d.most = c
	}
	d.mu.Unlock()
	_, err := d.conn.WriteToAddrPort(p, peer)
	return err
}

func (d *datagrams) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-d.in:
		return p, nil
	case err := <-d.err:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fragmentCount reads the count of a datagram's fragment, or 0 for an ack
// (ssp.md §3): flags, ts, echo if E, ack, then id, index and count if F.
func fragmentCount(p []byte) int {
	const flagEcho, flagFragment = 1 << 0, 1 << 1
	if len(p) < 6 || p[0]&flagFragment == 0 {
		return 0
	}
	at := 5
	if p[0]&flagEcho != 0 {
		at += 4
	}
	_, w := binary.Uvarint(p[at:])
	at += w + 4 + 2
	return int(binary.BigEndian.Uint16(p[at:]))
}

var (
	clientAddr = netip.MustParseAddrPort("10.0.0.2:40000")
	serverAddr = netip.MustParseAddrPort("10.0.0.1:60001")
)

// The LAN's path delay, each way (netsim.LAN), and the frame interval
// before any RTT sample, and on a LAN after one: SSP's 50 Hz cap (ssp.md
// §11).
const (
	lanDelay      = 250 * time.Microsecond
	frameInterval = 20 * time.Millisecond
)

// anyDiff is a client object that takes any diff, for the halving: a
// surface over MaxSurface, which the client's Surfaces refuses, still
// shows how many fragments it takes.
type anyDiff struct{ n int }

func (a *anyDiff) Clone() *anyDiff       { c := *a; return &c }
func (a *anyDiff) Equal(o *anyDiff) bool { return a.n == o.n }
func (a *anyDiff) Diff(*anyDiff) []byte  { return nil }
func (a *anyDiff) Apply(d []byte) error  { a.n++; return nil }

// sendOne sends a UI state of one surface from a server UI endpoint to a
// client one, over profile, with the jumped chunk (the smaller one,
// ssp.md §11). It gives the most fragments of an instruction that the
// server sent, and how long the client took to hold the state after Set.
func sendOne(t *testing.T, profile netsim.Profile, state *a2ui.Surfaces) (fragments int, took time.Duration) {
	return send(t, profile, state, a2ui.NewSurfaces(), func(got *a2ui.Surfaces) bool { return got.Equal(state) })
}

// send is sendOne with the client's object R, and arrived to say when
// the client holds what it should.
func send[R ssp.State[R]](t *testing.T, profile netsim.Profile, state *a2ui.Surfaces, remote R, arrived func(R) bool) (fragments int, took time.Duration) {
	n := netsim.New(1)
	defer n.Close()
	ch, sh := n.NewHost("client"), n.NewHost("server")
	cc, err := ch.Listen(clientAddr)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := sh.Listen(serverAddr)
	if err != nil {
		t.Fatal(err)
	}
	profile.Setup(n, ch, sh, cc)
	cd, sd := newDatagrams(cc, serverAddr), newDatagrams(sc, clientAddr)
	defer close(cd.done)
	defer close(sd.done)
	client := ssp.NewEndpoint(cd, ssp.Config{Role: ssp.Client, MaxPayload: transport.JumpedMaxPayload,
		FrameOverhead: transport.FrameOverhead, MaxRemoteBytes: a2ui.MaxUIDiff}, a2ui.NewEvents(), remote)
	server := ssp.NewEndpoint(sd, ssp.Config{Role: ssp.Server, MaxPayload: transport.JumpedMaxPayload,
		FrameOverhead: transport.FrameOverhead, MaxRemoteBytes: 1 << 16}, a2ui.NewSurfaces(), a2ui.NewEvents())
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 2)
	go func() { errs <- client.Run(ctx) }()
	go func() { errs <- server.Run(ctx) }()
	defer func() {
		cancel()
		for range 2 {
			if err := <-errs; !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		}
	}()

	// Both ends idle first, as a session does before a surface changes.
	time.Sleep(5 * time.Second)
	start := time.Now()
	server.Set(state)
	deadline := time.After(time.Hour)
	for {
		if got, _ := client.Remote(); arrived(got) {
			break
		}
		select {
		case <-client.RemoteChanged():
		case <-deadline:
			t.Fatal("the client never held the surface")
		}
	}
	took = time.Since(start)
	sd.mu.Lock()
	defer sd.mu.Unlock()
	return sd.most, took
}

// surfaceOfSize is one surface whose create record body is
// exactly size bytes, of data that DEFLATE compresses as little as a value
// can be made to: random float64s, 8 random bytes behind each one-byte
// tag, then a string of random printable ASCII to make up the size.
func surfaceOfSize(t *testing.T, size int) *a2ui.Surface {
	t.Helper()
	r := rand.New(rand.NewPCG(uint64(size), 7))
	var floats []a2ui.Value
	for len(floats) < size/9 {
		f := math.Float64frombits(r.Uint64())
		if math.IsNaN(f) || math.IsInf(f, 0) || f == math.Trunc(f) {
			continue
		}
		floats = append(floats, a2ui.NumberValue(f))
	}
	pad := make([]byte, 0, size)
	build := func(k, l int) *a2ui.Surface {
		var ms []a2ui.Member
		for i := 0; i*tlv.MaxItems < k; i++ {
			ms = append(ms, a2ui.M(string(rune('a'+i)), a2ui.ArrayOf(floats[i*tlv.MaxItems:min(k, (i+1)*tlv.MaxItems)]...)))
		}
		for len(pad) < l {
			pad = append(pad, byte(0x21+r.IntN(0x7e-0x21)))
		}
		for i := 0; i*tlv.MaxString < l; i++ {
			ms = append(ms, a2ui.M(string(rune('p'+i)), a2ui.StringValue(string(pad[i*tlv.MaxString:min(l, (i+1)*tlv.MaxString)]))))
		}
		return &a2ui.Surface{Seq: 1, Hops: hop.Chain{{Role: hop.Host, Name: "a"}},
			Components: map[string]*a2ui.Component{}, Data: a2ui.ObjectOf(ms...)}
	}
	k := len(floats)
	for k > 0 && build(k, 0).Size() > size-8 {
		k--
	}
	for l := 0; l <= 16; l++ {
		if s := build(k, size-build(k, 0).Size()-l); s.Size() == size {
			return s
		}
	}
	t.Fatalf("no surface of exactly %d bytes", size)
	return nil
}

// longestWrites is MaxWrites write counts in their longest form (ui.md
// §4.1, §15): each path MaxPath bytes of random text, each number the
// largest.
func longestWrites() a2ui.Writes {
	r := rand.New(rand.NewPCG(8, 9))
	var w a2ui.Writes
	for range a2ui.MaxWrites {
		b := make([]byte, a2ui.MaxPath-1)
		for i := range b {
			// Printable ASCII but "/" and "~", so that the path is one
			// token with no escape.
			for b[i] = byte(0x21 + r.IntN(0x7e-0x21)); b[i] == '/'; {
				b[i] = byte(0x21 + r.IntN(0x7e-0x21))
			}
		}
		w = append(w, a2ui.Write{Path: a2ui.Pointer{string(b)}, N: math.MaxUint64})
	}
	slices.SortFunc(w, func(a, b a2ui.Write) int { return strings.Compare(a.Path.String(), b.Path.String()) })
	return w
}

// TestASurfaceAtTheLimitGoesInOneBurst measures G20 (3) (ui.md §4.3): one
// surface of MaxSurface bytes, with MaxWrites write counts in their
// longest form, goes in one SSP burst, Burst fragments of
// the jumped chunk, on every profile; on the LAN the client holds it one
// frame interval plus one path delay after the change. It then finds, on
// the LAN, the largest surface that still goes in one burst, by halving,
// and logs it: ui.md §4.3 records it as [M].
func TestASurfaceAtTheLimitGoesInOneBurst(t *testing.T) {
	s := surfaceOfSize(t, a2ui.MaxSurface)
	s.Writes = longestWrites()
	state, err := a2ui.NewSurfaces().With(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range netsim.Profiles() {
		t.Run(profile.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fragments, took := sendOne(t, profile, state)
				if fragments > ssp.Burst {
					t.Fatalf("a surface of MaxSurface went in %d fragments, over one burst of %d", fragments, ssp.Burst)
				}
				if profile.Name == "lan" && took > frameInterval+lanDelay {
					t.Fatalf("the client held the surface %v after the change, over one frame interval and one path delay", took)
				}
				t.Logf("%d fragments; the client held it %v after the change", fragments, took)
			})
		})
	}
	t.Run("the largest that fits", func(t *testing.T) {
		fits := func(size int) bool {
			var fragments int
			synctest.Test(t, func(t *testing.T) {
				state := a2ui.NewSurfaces().WithUnchecked(surfaceOfSize(t, size))
				fragments, _ = send(t, netsim.LAN(), state, &anyDiff{}, func(a *anyDiff) bool { return a.n > 0 })
			})
			return fragments <= ssp.Burst
		}
		lo, hi := a2ui.MaxSurface, 2*a2ui.MaxSurface
		if !fits(lo) || fits(hi) {
			t.Fatalf("the halving needs %d to fit and %d not to", lo, hi)
		}
		for hi-lo > 1 {
			if mid := (lo + hi) / 2; fits(mid) {
				lo = mid
			} else {
				hi = mid
			}
		}
		t.Logf("the largest surface that goes in one burst with the jumped chunk: a create record body of %d bytes", lo)
	})
}

// pictureSurface is one surface with n PNG pictures of
// MaxSurfaceImageBytes/MaxImages bytes each. Each picture is a 1 by 1 PNG with
// random bytes after its end, which DEFLATE cannot make smaller, as a
// real picture's compressed pixels.
func pictureSurface(t *testing.T, n int) *a2ui.Surface {
	t.Helper()
	r := rand.New(rand.NewPCG(3, 4))
	var head bytes.Buffer
	if err := png.Encode(&head, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	var ids, comps []string
	for i := range n {
		b := append([]byte(nil), head.Bytes()...)
		for len(b) < a2ui.MaxSurfaceImageBytes/a2ui.MaxImages {
			b = append(b, byte(r.Uint32()))
		}
		id := string(rune('a' + i))
		ids = append(ids, `"`+id+`"`)
		comps = append(comps, `{"id":"`+id+`","component":"Image","url":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(b)+`"}`)
	}
	line := `{"version":"1.0","createSurface":{"surfaceId":"s","catalogId":"https://github.com/danielbodart/mosey/catalog/v1","components":[{"id":"root","component":"Column","children":[` +
		strings.Join(ids, ",") + `]},` + strings.Join(comps, ",") + `]}}` + "\n"
	m, err := a2ui.CheckJSONLine([]byte(line), a2ui.Remote)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a2ui.NewSurface(1, m)
	if err != nil {
		t.Fatal(err)
	}
	s.Hops = hop.Chain{{Role: hop.Host, Name: "a"}}
	if s.ImageSize() != n*(a2ui.MaxSurfaceImageBytes/a2ui.MaxImages) {
		t.Fatalf("pictures of %d bytes", s.ImageSize())
	}
	return s
}

// TestASurfaceWithPicturesArrivesWhole measures §3.5 of
// docs/plans/base-catalog-and-themes.md: a surface with
// MaxSurfaceImageBytes of pictures may take more than one burst, but the
// client still takes it whole, on every profile and on the gate
// profiles of 1 Mbit/s and 256 kbit/s. It logs the fragments and the time: ui.md §4.3 records
// them as [M].
func TestASurfaceWithPicturesArrivesWhole(t *testing.T) {
	s := pictureSurface(t, a2ui.MaxImages)
	state, err := a2ui.NewSurfaces().With(s)
	if err != nil {
		t.Fatal(err)
	}
	profiles := append(netsim.Profiles(), netsim.GateProfiles()...)
	for _, profile := range profiles {
		t.Run(profile.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fragments, took := sendOne(t, profile, state)
				t.Logf("%d fragments; the client held it %v after the change", fragments, took)
			})
		})
	}
	// On the slowest gate profile, the time for each count of pictures:
	// an instruction over its drop-tail queue loses fragments at each
	// send.
	slow := netsim.GateProfiles()
	for _, p := range slow {
		if p.Name != "train-256k" {
			continue
		}
		for n := 1; n <= a2ui.MaxImages; n++ {
			synctest.Test(t, func(t *testing.T) {
				state, err := a2ui.NewSurfaces().With(pictureSurface(t, n))
				if err != nil {
					t.Fatal(err)
				}
				fragments, took := sendOne(t, p, state)
				t.Logf("%s, %d of %d pictures: %d fragments; the client held it %v after the change", p.Name, n, a2ui.MaxImages, fragments, took)
			})
		}
	}
}
