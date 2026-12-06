package addrwatch

import (
	"encoding/binary"
	"testing"
)

// msg is one netlink message of type typ with body, padded to alignTo.
func msg(typ uint16, body []byte) []byte {
	n := hdrLen + len(body)
	b := make([]byte, (n+alignTo-1)&^(alignTo-1))
	binary.NativeEndian.PutUint32(b[0:4], uint32(n))
	binary.NativeEndian.PutUint16(b[4:6], typ)
	copy(b[hdrLen:], body)
	return b
}

// route is an rtmsg for a route to a prefix of dstLen bits.
func route(typ uint16, dstLen byte) []byte {
	body := make([]byte, rtmsgLen+8) // and an attribute's worth
	body[0] = 2                      // AF_INET
	body[1] = dstLen
	return msg(typ, body)
}

func addr(typ uint16) []byte { return msg(typ, make([]byte, 8+8)) }

func cat(bs ...[]byte) []byte {
	var out []byte
	for _, b := range bs {
		out = append(out, b...)
	}
	return out
}

func TestAnAddressThatComesOrGoesIsAChange(t *testing.T) {
	for _, typ := range []uint16{rtmNewAddr, rtmDelAddr} {
		if !changed(addr(typ)) {
			t.Errorf("message type %d is not a change", typ)
		}
	}
}

func TestOnlyADefaultRouteIsAChange(t *testing.T) {
	for _, c := range []struct {
		typ    uint16
		dstLen byte
		want   bool
	}{
		{rtmNewRoute, 0, true},
		{rtmDelRoute, 0, true},
		{rtmNewRoute, 24, false},
		{rtmDelRoute, 128, false},
	} {
		if got := changed(route(c.typ, c.dstLen)); got != c.want {
			t.Errorf("type %d, dst_len %d: %v, want %v", c.typ, c.dstLen, got, c.want)
		}
	}
}

func TestAChangeAfterQuietMessagesIsFound(t *testing.T) {
	b := cat(msg(rtmNewLink, make([]byte, 16)), route(rtmNewRoute, 8), addr(rtmNewAddr))
	if !changed(b) {
		t.Error("the address after two quiet messages was missed")
	}
	if changed(b[:len(b)-len(addr(rtmNewAddr))]) {
		t.Error("two quiet messages are a change")
	}
}

func TestADatagramThatDoesNotParseIsAChange(t *testing.T) {
	quiet := msg(rtmNewLink, make([]byte, 16))
	long := cat(quiet)
	binary.NativeEndian.PutUint32(long[0:4], uint32(len(quiet)+1))
	short := cat(quiet)
	binary.NativeEndian.PutUint32(short[0:4], hdrLen-1)
	for name, b := range map[string][]byte{
		"a header cut short":            quiet[:hdrLen-1],
		"a length past the datagram":    long,
		"a length under the header":     short,
		"a message cut short":           quiet[:hdrLen+4],
		"a route with no rtmsg":         msg(rtmNewRoute, make([]byte, rtmsgLen-1)),
		"the kernel's overrun":          msg(nlOverrun, nil),
		"bytes after the last message":  cat(quiet, []byte{1, 2, 3}),
		"a quiet message, then garbage": cat(quiet, make([]byte, hdrLen)),
	} {
		if !changed(b) {
			t.Errorf("%s is not a change", name)
		}
	}
}

func TestTheLastMessageNeedsNoPadding(t *testing.T) {
	b := msg(rtmNewLink, make([]byte, 3)) // 19 bytes, padded to 20
	if changed(b[:hdrLen+3]) {
		t.Error("a last message without its padding does not parse")
	}
	if changed(nil) {
		t.Error("an empty datagram is a change")
	}
}

// FuzzChanged checks that changed never panics, and builds from the
// input a datagram of quiet messages (links, and routes that are not a
// default) to check three things: it is not a change, it is one with an
// address message after it, and it is one when cut inside a message.
func FuzzChanged(f *testing.F) {
	f.Add([]byte{})
	f.Add(addr(rtmNewAddr))
	f.Add(cat(route(rtmNewRoute, 0), route(rtmDelRoute, 64)))
	f.Add(cat(msg(rtmNewLink, []byte("eth0")), msg(nlOverrun, nil)))
	f.Fuzz(func(t *testing.T, data []byte) {
		changed(data)

		var quiet []byte
		// Where each quiet message ends, without and with its padding.
		var ends [][2]int
		rest := data
		for len(rest) > 0 && len(ends) < 64 {
			n := min(int(rest[0]), len(rest)-1)
			body := rest[1 : 1+n]
			rest = rest[1+n:]
			var m []byte
			if n%2 == 0 {
				m = msg(rtmNewLink, body)
			} else {
				r := make([]byte, rtmsgLen+n)
				copy(r, body)
				r[1] = 1 + r[1]%128 // never a default route
				m = msg(rtmNewRoute+uint16(n%4/2), r)
			}
			unpadded := len(quiet) + int(binary.NativeEndian.Uint32(m))
			quiet = append(quiet, m...)
			ends = append(ends, [2]int{unpadded, len(quiet)})
		}
		if changed(quiet) {
			t.Fatalf("quiet messages %x are a change", quiet)
		}
		if !changed(cat(quiet, addr(rtmNewAddr))) {
			t.Fatalf("an address after quiet messages %x was missed", quiet)
		}
		if len(data) > 0 && len(quiet) > 0 {
			cut := int(data[0]) % len(quiet)
			onEdge := cut == 0
			for _, e := range ends {
				// A cut at a message's end or in its padding leaves
				// whole messages.
				if e[0] <= cut && cut <= e[1] {
					onEdge = true
				}
			}
			if !onEdge && !changed(quiet[:cut]) {
				t.Fatalf("quiet messages %x cut at %d are not a change", quiet, cut)
			}
		}
	})
}
