package terminal

import (
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/mosey/internal/winconsole"
)

// fakeConsole is a console queue for the pump: the test pushes records,
// and it counts what the pump reads.
type fakeConsole struct {
	mu      sync.Mutex
	queue   []winconsole.Record
	read    int
	stopped bool
	err     error // given by Wait, once the queue is empty
	wake    chan struct{}
}

func newFakeConsole() *fakeConsole { return &fakeConsole{wake: make(chan struct{})} }

func (f *fakeConsole) changedLocked() {
	close(f.wake)
	f.wake = make(chan struct{})
}

func (f *fakeConsole) push(recs ...winconsole.Record) {
	f.mu.Lock()
	f.queue = append(f.queue, recs...)
	f.changedLocked()
	f.mu.Unlock()
}

func (f *fakeConsole) hangUp(err error) {
	f.mu.Lock()
	f.err = err
	f.changedLocked()
	f.mu.Unlock()
}

func (f *fakeConsole) Wait() error {
	for {
		f.mu.Lock()
		switch {
		case f.stopped:
			f.mu.Unlock()
			return winconsole.ErrStopped
		case len(f.queue) > 0:
			f.mu.Unlock()
			return nil
		case f.err != nil:
			f.mu.Unlock()
			return f.err
		}
		wake := f.wake
		f.mu.Unlock()
		<-wake
	}
}

func (f *fakeConsole) Read(recs []winconsole.Record) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := copy(recs, f.queue)
	f.queue = f.queue[n:]
	f.read += n
	return n, nil
}

func (f *fakeConsole) Stop() error {
	f.mu.Lock()
	f.stopped = true
	f.changedLocked()
	f.mu.Unlock()
	return nil
}

func (f *fakeConsole) resume() {
	f.mu.Lock()
	f.stopped = false
	f.mu.Unlock()
}

func (f *fakeConsole) counts() (read, queued int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.read, len(f.queue)
}

func keyRec(c byte) winconsole.Record {
	r := winconsole.Record{Type: winconsole.KeyEvent}
	binary.LittleEndian.PutUint32(r.Data[0:], 1) // bKeyDown
	binary.LittleEndian.PutUint16(r.Data[4:], 1) // wRepeatCount
	binary.LittleEndian.PutUint16(r.Data[10:], uint16(c))
	return r
}

func keyRecs(s string) []winconsole.Record {
	var recs []winconsole.Record
	for i := range len(s) {
		recs = append(recs, keyRec(s[i]))
	}
	return recs
}

var sizeRec = winconsole.Record{Type: winconsole.WindowSizeEvent}

var errHungUp = errors.New("the pipe is broken")

// rig is a pump on a fake console, with a window size the test sets.
type rig struct {
	con     *fakeConsole
	stage   *stage
	pump    *pump
	resized chan struct{}

	mu         sync.Mutex
	cols, rows int
}

func newRig(limit int) *rig {
	r := &rig{con: newFakeConsole(), stage: newStage(limit), resized: make(chan struct{}, 1), cols: 80, rows: 24}
	r.pump = &pump{
		src:     r.con,
		stopSrc: r.con.Stop,
		hangup:  func(err error) bool { return errors.Is(err, errHungUp) },
		stage:   r.stage,
		dec:     &winconsole.Decoder{},
		sizes: &sizeWatch{
			size: func() (int, int, error) {
				r.mu.Lock()
				defer r.mu.Unlock()
				return r.cols, r.rows, nil
			},
			signal: func() {
				select {
				case r.resized <- struct{}{}:
				default:
				}
			},
			cols: 80, rows: 24,
		},
	}
	r.pump.start()
	return r
}

func (r *rig) setSize(cols, rows int) {
	r.mu.Lock()
	r.cols, r.rows = cols, rows
	r.mu.Unlock()
}

func (r *rig) wasResized() bool {
	select {
	case <-r.resized:
		return true
	default:
		return false
	}
}

func readAll(t *testing.T, s *stage, n int) string {
	t.Helper()
	var got []byte
	buf := make([]byte, 64)
	for len(got) < n {
		k, err := s.read(buf[:min(len(buf), n-len(got))])
		if err != nil {
			t.Fatalf("after %q: %v", got, err)
		}
		got = append(got, buf[:k]...)
	}
	return string(got)
}

func TestAResizeIsSignalledWithNoReadPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		defer r.pump.halt()
		r.setSize(100, 30)
		r.con.push(sizeRec)
		synctest.Wait()
		if !r.wasResized() {
			t.Fatal("a new size was not signalled")
		}
	})
}

func TestAResizeRecordForTheSameSizeIsNotSignalled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		defer r.pump.halt()
		r.con.push(sizeRec, sizeRec)
		synctest.Wait()
		if r.wasResized() {
			t.Fatal("the same size was signalled")
		}
	})
}

func TestASizeChangedWhileNotRawIsSignalledWhenThePumpStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		r.pump.halt()
		r.setSize(120, 40)
		r.con.resume()
		r.pump.start()
		defer r.pump.halt()
		synctest.Wait()
		if !r.wasResized() {
			t.Fatal("the change was lost")
		}
	})
}

func TestKeysStayInTheConsoleWhileTheStageIsFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(2 * winconsole.MaxBytesPerRecord)
		defer r.pump.halt()
		// A held key: '€' 32 times is 96 bytes, so two fill the stage
		// to under one record's worst case of room.
		held := keyRec(0)
		binary.LittleEndian.PutUint16(held.Data[4:], winconsole.MaxRepeat)
		binary.LittleEndian.PutUint16(held.Data[10:], '€')
		for range 8 {
			r.con.push(held)
		}
		synctest.Wait()
		if read, queued := r.con.counts(); read != 2 || queued != 6 {
			t.Fatalf("the pump read %d records and left %d", read, queued)
		}
		if got := readAll(t, r.stage, 96); got != strings.Repeat("€", 32) {
			t.Fatalf("%q", got)
		}
		synctest.Wait()
		if read, _ := r.con.counts(); read != 3 {
			t.Fatalf("after a read the pump read %d records in all", read)
		}
	})
}

func TestKeysComeInOrderAcrossReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		defer r.pump.halt()
		want := ""
		for i := range 20 {
			s := string(rune('a'+i)) + "xyz"
			want += s
			r.con.push(keyRecs(s)...)
			synctest.Wait()
		}
		if got := readAll(t, r.stage, len(want)); got != want {
			t.Fatalf("%q", got)
		}
	})
}

func TestAHangupReachesReadAsTheEndOfInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		defer r.pump.halt()
		r.con.push(keyRecs("ok")...)
		r.con.hangUp(errHungUp)
		if got := readAll(t, r.stage, 2); got != "ok" {
			t.Fatalf("%q", got)
		}
		if _, err := r.stage.read(make([]byte, 8)); err != io.EOF {
			t.Fatalf("%v", err)
		}
	})
}

func TestAnotherConsoleErrorReachesReadAsItIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		defer r.pump.halt()
		other := errors.New("access denied")
		r.con.hangUp(other)
		if _, err := r.stage.read(make([]byte, 8)); !errors.Is(err, other) {
			t.Fatalf("%v", err)
		}
	})
}

// Restore halts the pump; the keys it staged are Read's after it, first.
func TestKeysStagedBeforeAHaltAreReadAfterIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		r.con.push(keyRecs("kept")...)
		synctest.Wait()
		r.pump.halt()
		if got := readAll(t, r.stage, 4); got != "kept" {
			t.Fatalf("%q", got)
		}
	})
}

func TestAHaltEndsThePumpWhileItWaitsForKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(stageLimit)
		synctest.Wait()
		r.pump.halt() // returns only once the goroutine ended
	})
}

func TestAHaltEndsThePumpWhileItWaitsForRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(winconsole.MaxBytesPerRecord)
		r.con.push(keyRecs("ab")...)
		synctest.Wait()
		r.pump.halt()
		if read, _ := r.con.counts(); read != 1 {
			t.Fatalf("read %d", read)
		}
	})
}

func TestClosingTheStageEndsAPendingRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage(stageLimit)
		got := make(chan error, 1)
		go func() {
			_, err := s.read(make([]byte, 8))
			got <- err
		}()
		synctest.Wait()
		s.close()
		if err := <-got; err != io.EOF {
			t.Fatalf("%v", err)
		}
	})
}

func TestReadableTimesOutWithNoBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStage(stageLimit)
		start := time.Now()
		if s.readable(time.Second) {
			t.Fatal("readable with nothing staged")
		}
		if waited := time.Since(start); waited != time.Second {
			t.Fatalf("waited %v", waited)
		}
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.put([]byte("x"))
		}()
		if !s.readable(time.Second) || time.Since(start) != time.Second+100*time.Millisecond {
			t.Fatal("readable did not wake for the byte")
		}
	})
}

// After a read, the stage's array holds no byte that the read took:
// keys can be a password. A put up to the limit keeps the same array,
// so no old copy of the keys is left for the collector.
func TestTheStageKeepsNoCopyOfTheBytesThatAReadTook(t *testing.T) {
	s := newStage(16)
	array := &s.buf[:1][0]
	s.waitRoom(10, nil)
	s.put([]byte("hunter2abc"))
	p := make([]byte, 7)
	if n, err := s.read(p); n != 7 || err != nil || string(p) != "hunter2" {
		t.Fatalf("%q %d %v", p, n, err)
	}
	if string(s.buf) != "abc" {
		t.Fatalf("left %q", s.buf)
	}
	for i, b := range s.buf[len(s.buf):cap(s.buf)] {
		if b != 0 {
			t.Fatalf("byte %d after the staged ones is %q", i, b)
		}
	}
	s.put([]byte("0123456789abc"))
	if &s.buf[0] != array || len(s.buf) != 16 {
		t.Fatal("a put within the limit moved the stage to a new array")
	}
}
