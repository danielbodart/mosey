package keys

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestTheQueueKeepsEveryKeyInOrderWhileNothingReads(t *testing.T) {
	q := NewQueue()
	var want []byte
	// Far more than any channel the S8 spike had: no key may be dropped.
	for i := range 10_000 {
		b := []byte{byte('a' + i%26)}
		q.Push(b)
		want = append(want, b...)
	}
	q.Close()
	got, err := io.ReadAll(q)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("read %d bytes, want the %d pushed, in order", len(got), len(want))
	}
}

func TestReadGivesNoMoreThanFits(t *testing.T) {
	q := NewQueue()
	q.Push([]byte("hello"))
	p := make([]byte, 2)
	n, err := q.Read(p)
	if err != nil || string(p[:n]) != "he" {
		t.Fatalf("first read %q, %v; want \"he\"", p[:n], err)
	}
	n, err = q.Read(make([]byte, 10))
	if err != nil || n != 3 {
		t.Fatalf("second read %d bytes, %v; want 3", n, err)
	}
}

func TestReadWaitsForAPush(t *testing.T) {
	q := NewQueue()
	got := make(chan string)
	go func() {
		p := make([]byte, 8)
		n, _ := q.Read(p)
		got <- string(p[:n])
	}()
	q.Push([]byte("x"))
	if s := <-got; s != "x" {
		t.Errorf("read %q, want \"x\"", s)
	}
}

func TestCloseEndsAWaitingReadWithEOF(t *testing.T) {
	q := NewQueue()
	done := make(chan error)
	go func() {
		_, err := q.Read(make([]byte, 1))
		done <- err
	}()
	q.Close()
	if err := <-done; !errors.Is(err, io.EOF) {
		t.Errorf("read after close: %v, want EOF", err)
	}
}

func TestKeysQueuedBeforeCloseAreStillRead(t *testing.T) {
	q := NewQueue()
	q.Push([]byte("ab"))
	q.Close()
	q.Push([]byte("c"))
	got, _ := io.ReadAll(q)
	if string(got) != "ab" {
		t.Errorf("read %q after close, want \"ab\"", got)
	}
}
