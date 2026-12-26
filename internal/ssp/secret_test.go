package ssp

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// secretBoard is a toy object that can hold a secret, as the client's UI
// event stream can (Config.Secret). It keeps each diff that it gives, so
// that a test can see whether the endpoint zeroed it.
type secretBoard struct {
	text  string
	diffs *[][]byte
}

func (b *secretBoard) Clone() *secretBoard       { c := *b; return &c }
func (b *secretBoard) Equal(o *secretBoard) bool { return b.text == o.text }
func (b *secretBoard) Diff(*secretBoard) []byte {
	d := []byte(b.text)
	if b.diffs != nil {
		*b.diffs = append(*b.diffs, d)
	}
	return d
}
func (b *secretBoard) Apply(diff []byte) error { b.text = string(diff); return nil }

func zeroed(b []byte) bool { return !slices.ContainsFunc(b, func(c byte) bool { return c != 0 }) }

// Once the peer acknowledges an instruction of an endpoint with
// Config.Secret, no buffer that the endpoint holds has the secret: not
// the instruction that a retransmission would send, nor the diff that it
// was made from (ui.md §5.6 rule 2).
func TestASecretInstructionIsZeroedOnceAcknowledged(t *testing.T) {
	for name, secret := range map[string]string{
		"stored":     "pw-é3x!",
		"compressed": strings.Repeat("hunter2 ", 40),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := symmetric(30 * time.Millisecond)
				var diffs [][]byte
				sender := NewEndpoint(c, Config{Role: Client, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit, Secret: true},
					&secretBoard{diffs: &diffs}, newBoard(""))
				receiver := NewEndpoint(s, Config{Role: Server, MaxPayload: maxPayload, FrameOverhead: frameOverhead, MaxRemoteBytes: boardLimit},
					newBoard(""), &secretBoard{})
				runBoth(t, sender, receiver)
				sender.Set(&secretBoard{text: secret, diffs: &diffs})
				for {
					<-sender.AckedChanged()
					if _, v := sender.Acked(); v == 1 {
						break
					}
				}
				if got, _ := receiver.Remote(); got.text != secret {
					t.Fatalf("the receiver has %q", got.text)
				}
				sender.mu.Lock()
				defer sender.mu.Unlock()
				if in := sender.instr; in != nil && !zeroed(in.bytes) {
					t.Errorf("the acknowledged instruction is still held: %x", in.bytes)
				}
				if len(diffs) == 0 {
					t.Fatal("no diff was made")
				}
				for _, d := range diffs {
					if !zeroed(d) {
						t.Errorf("a diff holds %q", d)
					}
				}
			})
		})
	}
}

// A secret diff is compressed by a compressor of its own: a pooled one
// keeps its window, and so the secret, in the pool after Reset.
func TestASecretDiffIsNotCompressedByAPooledWriter(t *testing.T) {
	old := writers
	defer func() { writers = old }()
	made := 0
	writers = &sync.Pool{New: func() any {
		made++
		w, _ := flate.NewWriter(nil, flate.DefaultCompression)
		return w
	}}
	secret := []byte(strings.Repeat("hunter2 ", 40))
	z := compress(secret, true)
	if out, err := decompress(z, len(secret)); err != nil || !bytes.Equal(out, secret) {
		t.Fatalf("the secret does not decompress: %v", err)
	}
	// An empty pool makes a new writer; one that compress put back
	// comes out as it is.
	writers.Get()
	if made != 1 {
		t.Errorf("the secret was compressed by a pooled writer (%d made)", made)
	}
}

// runBoth runs two endpoints until the test ends.
func runBoth[A State[A], B State[B]](t *testing.T, a *Endpoint[A, B], b *Endpoint[B, A]) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 2)
	go func() { errs <- a.Run(ctx) }()
	go func() { errs <- b.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		for range 2 {
			if err := <-errs; !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		}
	})
}
