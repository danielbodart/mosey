package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// split reads requests back: object, opcode and arguments as words.
func split(t *testing.T, b []byte) [][]uint32 {
	t.Helper()
	var out [][]uint32
	for len(b) > 0 {
		obj, op, body, rest, ok, err := splitEvent(b)
		if err != nil || !ok {
			t.Fatalf("a bad request in % x: %v", b, err)
		}
		words := []uint32{obj, uint32(op)}
		for i := 0; i < len(body); i += 4 {
			words = append(words, binary.LittleEndian.Uint32(body[i:]))
		}
		out = append(out, words)
		b = rest
	}
	return out
}

func TestTheDragStartsWithThePressSerialOnTheWindow(t *testing.T) {
	reqs := split(t, startDrag(42))
	want := []uint32{device, 0, source, surface, 0, 42}
	if !slices.Equal(reqs[0], want) {
		t.Errorf("start_drag is %v, want %v", reqs[0], want)
	}
	if want := []uint32{display, 0, syncDrag}; !slices.Equal(reqs[1], want) {
		t.Errorf("after start_drag comes %v, want the sync %v", reqs[1], want)
	}
}

func TestOnlyAPressGivesASerial(t *testing.T) {
	body := func(state uint32) []byte {
		var b []byte
		for _, v := range []uint32{7, 100, 0x110, state} {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
		return b
	}
	if s, ok := pressSerial(body(1)); !ok || s != 7 {
		t.Errorf("a press gives %d, %v; want 7, true", s, ok)
	}
	if _, ok := pressSerial(body(0)); ok {
		t.Error("a release gave a serial")
	}
	if _, ok := pressSerial(body(1)[:12]); ok {
		t.Error("a short event gave a serial")
	}
}

func TestTheSetupOffersTheURIListAndAsksForCopyOnly(t *testing.T) {
	names := map[string]uint32{}
	for i, g := range globals {
		names[g.iface] = uint32(20 + i)
	}
	b, err := setup(names, map[string]string{uriListType: "x", textType: "y"})
	if err != nil {
		t.Fatal(err)
	}
	reqs := split(t, b)
	var offers []string
	var actions []uint32
	for _, r := range reqs {
		switch {
		case r[0] == source && r[1] == 0:
			var w []byte
			for _, v := range r[2:] {
				w = binary.LittleEndian.AppendUint32(w, v)
			}
			s, _, ok := parseString(w)
			if !ok {
				t.Fatalf("a bad offer %v", r)
			}
			offers = append(offers, s)
		case r[0] == source && r[1] == 2:
			actions = append(actions, r[2])
		}
	}
	if want := []string{uriListType, textType}; !slices.Equal(offers, want) {
		t.Errorf("the offers are %q, want %q", offers, want)
	}
	if want := []uint32{actionCopy}; !slices.Equal(actions, want) {
		t.Errorf("the actions are %v, want %v", actions, want)
	}
	if last := reqs[len(reqs)-1]; last[0] != surface || last[1] != 6 {
		t.Errorf("the setup ends with %v, want the surface's first commit", last)
	}
}

func TestTheSetupNeedsEachGlobal(t *testing.T) {
	if _, err := setup(map[string]uint32{"wl_compositor": 1}, nil); err == nil {
		t.Error("a compositor with no wl_shm passed")
	}
}

func TestTheBufferIsTheWholeWindowInXRGB(t *testing.T) {
	reqs := split(t, show())
	if want := []uint32{shm, 0, pool, stride * height}; !slices.Equal(reqs[0], want) {
		t.Errorf("create_pool is %v, want %v", reqs[0], want)
	}
	if want := []uint32{pool, 0, buffer, 0, width, height, stride, formatXRGB8888}; !slices.Equal(reqs[1], want) {
		t.Errorf("create_buffer is %v, want %v", reqs[1], want)
	}
	if last := reqs[len(reqs)-1]; last[0] != display || last[2] != syncReady {
		t.Errorf("show ends with %v, want the sync that says ready", last)
	}
}

func TestTheURIListGivesBackEachPath(t *testing.T) {
	paths := []string{"/tmp/it's a file.txt", "/tmp/plain", "/tmp/100%/#x?"}
	list := uriList(paths)
	if !strings.HasSuffix(list, "\r\n") || strings.Count(list, "\r\n") != len(paths) {
		t.Fatalf("the list %q does not end each line with CR LF", list)
	}
	if want := "file:///tmp/it%27s%20a%20file.txt\r\n"; !strings.HasPrefix(list, want) {
		t.Errorf("the list starts %q, want %q", list, want)
	}
	for i, line := range strings.Split(strings.TrimSuffix(list, "\r\n"), "\r\n") {
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || u.Path != paths[i] || u.RawQuery != "" || u.Fragment != "" {
			t.Errorf("line %q reads back as %+v, %v; want the path %q", line, u, err, paths[i])
		}
	}
}

func TestAnEventComesOnlyWhenAllOfItIsRead(t *testing.T) {
	ev := request(9, 3, uintArg(1), uintArg(2))
	if _, _, _, _, ok, err := splitEvent(ev[:len(ev)-1]); ok || err != nil {
		t.Errorf("a part of an event gave ok=%v, err=%v", ok, err)
	}
	obj, op, body, rest, ok, err := splitEvent(append(ev, 1, 2))
	if !ok || err != nil || obj != 9 || op != 3 || !bytes.Equal(body, ev[8:]) || !bytes.Equal(rest, []byte{1, 2}) {
		t.Errorf("splitEvent = %d, %d, % x, % x, %v, %v", obj, op, body, rest, ok, err)
	}
}

func TestAnEventOfABadSizeIsRefused(t *testing.T) {
	for _, size := range []uint32{0, 4, 10} {
		b := binary.LittleEndian.AppendUint32(nil, 1)
		b = binary.LittleEndian.AppendUint32(b, size<<16)
		b = append(b, make([]byte, 16)...)
		if _, _, _, _, _, err := splitEvent(b); err == nil {
			t.Errorf("an event of size %d passed", size)
		}
	}
}

func TestANullStringReadsAsEmpty(t *testing.T) {
	s, rest, ok := parseString([]byte{0, 0, 0, 0, 9, 0, 0, 0})
	if !ok || s != "" || !bytes.Equal(rest, []byte{9, 0, 0, 0}) {
		t.Errorf("parseString(null) = %q, % x, %v", s, rest, ok)
	}
	if _, _, ok := parseString([]byte{200, 0, 0, 0, 'a', 0, 0, 0}); ok {
		t.Error("a string past the end of its event was read")
	}
}

// TestASendWritesTheDataToTheDescriptorThatCameWithIt passes a pipe
// over a real socket pair, as the compositor does, and checks that the
// send event writes the offered data into it.
func TestASendWritesTheDataToTheDescriptorThatCameWithIt(t *testing.T) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conns := make([]*net.UnixConn, 2)
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "socket")
		nc, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		conns[i] = nc.(*net.UnixConn)
		defer nc.Close()
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	compositor := &conn{c: conns[0]}
	send := request(source, 1, stringArg(uriListType))
	if err := compositor.send(send, int(w.Fd())); err != nil {
		t.Fatal(err)
	}
	w.Close()

	client := &conn{c: conns[1]}
	obj, op, body, err := client.event()
	if err != nil || obj != source || op != 1 {
		t.Fatalf("event = %d, %d, %v", obj, op, err)
	}
	data := map[string]string{uriListType: "file:///a\r\n"}
	if done, _, _, err := client.sourceEvent(op, body, data); done || err != nil {
		t.Fatalf("the send gave done=%v, err=%v", done, err)
	}
	got := make([]byte, 64)
	n, _ := r.Read(got)
	if string(got[:n]) != data[uriListType] {
		t.Errorf("the pipe got %q, want %q", got[:n], data[uriListType])
	}
}

func TestASendWithNoDescriptorFails(t *testing.T) {
	c := &conn{}
	if _, _, _, err := c.sourceEvent(1, stringArg(uriListType), nil); err == nil {
		t.Error("a send with no descriptor passed")
	}
}

func TestTheDragEndsOnFinishedOrCancelled(t *testing.T) {
	c := &conn{}
	if done, status, _, _ := c.sourceEvent(4, nil, nil); !done || status != 0 {
		t.Errorf("dnd_finished gives done=%v, status=%d; want true, 0", done, status)
	}
	if done, status, _, _ := c.sourceEvent(2, nil, nil); !done || status != 1 {
		t.Errorf("cancelled gives done=%v, status=%d; want true, 1", done, status)
	}
}
