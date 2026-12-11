package ssp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/userinput"
)

// parts is a toy Fitter: a list of parts, of which a fit takes at most
// rule.take more than latest holds. Its diff is all its parts.
type parts struct {
	list []string
	rule *fitRule
}

// fitRule is what the test lets a fit do, shared by every clone.
type fitRule struct {
	mu    sync.Mutex
	take  int
	retry time.Time
	fits  int
}

func (p *parts) Clone() *parts           { return &parts{list: append([]string(nil), p.list...), rule: p.rule} }
func (p *parts) Equal(o *parts) bool     { return strings.Join(p.list, ",") == strings.Join(o.list, ",") }
func (p *parts) Diff(from *parts) []byte { return []byte(strings.Join(p.list, ",")) }
func (p *parts) Apply(diff []byte) error {
	p.list = nil
	if len(diff) > 0 {
		p.list = strings.Split(string(diff), ",")
	}
	return nil
}

func (p *parts) Fit(acked, latest *parts, room Room) (*parts, time.Time) {
	p.rule.mu.Lock()
	defer p.rule.mu.Unlock()
	p.rule.fits++
	n := min(len(latest.list)+p.rule.take, len(p.list))
	return &parts{list: append([]string(nil), p.list[:n]...), rule: p.rule}, p.rule.retry
}

// fitPair runs a server with a parts object and a client over a 10 ms
// path each way.
func fitPair(t *testing.T, rule *fitRule) (server *Endpoint[*parts, *userinput.Stream], client *Endpoint[*userinput.Stream, *parts]) {
	c, s := symmetric(10 * time.Millisecond)
	server = NewEndpoint[*parts, *userinput.Stream](s, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: userinput.MaxDiffBytes},
		&parts{rule: rule}, userinput.NewStream())
	client = NewEndpoint[*userinput.Stream, *parts](c, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit},
		userinput.NewStream(), &parts{rule: rule})
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 2)
	go func() { errs <- server.Run(ctx) }()
	go func() { errs <- client.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		for range 2 {
			if err := <-errs; !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		}
	})
	return server, client
}

func TestAFitThatAddsNothingMintsNothingUntilItsRetryTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rule := &fitRule{}
		server, client := fitPair(t, rule)
		retry := time.Now().Add(2 * time.Second)
		rule.mu.Lock()
		rule.retry = retry
		rule.mu.Unlock()
		server.Set(&parts{list: []string{"a"}, rule: rule})
		time.Sleep(time.Second)
		if c := server.Counts(); c.Minted != 0 || c.FitIdle == 0 {
			t.Fatalf("before the retry time: %+v, want no version and an idle fit", c)
		}
		rule.mu.Lock()
		fits := rule.fits
		rule.take = 1
		rule.mu.Unlock()
		if fits > 2 {
			t.Errorf("the idle fit was tried %d times in a second, want it to wait for its retry time", fits)
		}
		synctest.Wait()
		time.Sleep(time.Until(retry) + 100*time.Millisecond)
		r, _ := client.Remote()
		if strings.Join(r.list, ",") != "a" {
			t.Errorf("after the retry time the client holds %q, want \"a\"", r.list)
		}
	})
}

func TestAFitThatLeavesPartOfPendingSendsTheRestInLaterVersions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rule := &fitRule{take: 1}
		server, client := fitPair(t, rule)
		server.Set(&parts{list: []string{"a", "b", "c"}, rule: rule})
		time.Sleep(2 * time.Second)
		r, _ := client.Remote()
		if got := strings.Join(r.list, ","); got != "a,b,c" {
			t.Fatalf("the client holds %q, want a,b,c", got)
		}
		if c := server.Counts(); c.Minted != 3 || c.FitPartial != 2 {
			t.Errorf("counts %+v, want 3 versions, 2 of them partial", c)
		}
	})
}

func TestTheRoomIsOneFragmentAndOneBurstLessTheInstructionHeader(t *testing.T) {
	e := NewEndpoint[*board, *board](&end{}, Config{Role: Server, MaxPayload: maxPayload, MaxRemoteBytes: boardLimit}, newBoard(""), newBoard(""))
	// ui.md §3.5: 1,152 and 18,747 bytes without jumped [derived].
	if r := e.Room(); r.Fragment != 1152 || r.Burst != 18747 {
		t.Errorf("room %+v, want 1152 and 18747", r)
	}
}
