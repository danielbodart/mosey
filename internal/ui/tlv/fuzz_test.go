package tlv

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// FuzzDecode holds the value decoder to its invariants (ui.md §4.2,
// versioning.md §7): a value has no unknown part, so what is accepted
// passes Check and re-encodes to exactly the same bytes, and those parse
// back to the same value. Every refusal is ErrMalformed, because the
// value tags are closed. LongValue holds the same invariants with
// CheckLong, and it takes every value that Value takes: it differs only
// in the bound of a string, so Value takes what LongValue takes exactly
// when that passes Check.
func FuzzDecode(f *testing.F) {
	for _, v := range sampleValues() {
		f.Add(AppendValue(nil, v))
	}
	f.Add([]byte{tagFloat, 0, 0, 0, 0, 0, 0, 0xf8, 0x7f})
	f.Add([]byte{tagObject, 2, 1, 'b', tagNull, 1, 'a', tagNull})
	// A string at MaxLongText, and one byte over it.
	f.Add(AppendValue(nil, str(strings.Repeat("x", MaxLongText))))
	f.Add(AppendValue(nil, str(strings.Repeat("x", MaxLongText+1))))
	f.Add(AppendValue(nil, arr(str(strings.Repeat("y", MaxLongText)), num(1))))
	f.Fuzz(func(t *testing.T, b []byte) {
		lr := NewReader(b)
		lv := lr.LongValue()
		lr.End()
		r := NewReader(b)
		v := r.Value()
		r.End()
		if lr.Err() != nil {
			if err := lr.Err(); !errors.Is(err, ErrMalformed) || errors.Is(err, ErrUnknown) {
				t.Fatalf("a long value refused with %v, not ErrMalformed alone", err)
			}
			if r.Err() == nil {
				t.Fatalf("Value takes what LongValue refuses: %v", lr.Err())
			}
		} else {
			if err := lv.CheckLong(); err != nil {
				t.Fatalf("an accepted long value fails CheckLong: %v", err)
			}
			if again := AppendValue(nil, lv); !bytes.Equal(again, b) {
				t.Fatalf("a long value is not canonical:\n in %x\nout %x", b, again)
			}
			if (r.Err() == nil) != (lv.Check() == nil) {
				t.Fatalf("Value's verdict %v is not Check's of the long value %v", r.Err(), lv.Check())
			}
		}
		if err := r.Err(); err != nil {
			if !errors.Is(err, ErrMalformed) || errors.Is(err, ErrUnknown) {
				t.Fatalf("a value refused with %v, not ErrMalformed alone", err)
			}
			return
		}
		if err := v.Check(); err != nil {
			t.Fatalf("an accepted value fails Check: %v", err)
		}
		again := AppendValue(nil, v)
		if !bytes.Equal(again, b) {
			t.Fatalf("not canonical:\n in %x\nout %x", b, again)
		}
		if n := ValueLen(v); n != len(again) {
			t.Fatalf("ValueLen is %d, the encoding %d bytes", n, len(again))
		}
		r = NewReader(again)
		if w := r.Value(); r.Err() != nil || !w.Equal(v) {
			t.Fatalf("the re-encoding does not parse back the same: %v", r.Err())
		}
	})
}

// elem is an element of the shape that the UI diff uses (versioning.md
// §8.1), to hold the Reader's element rule to its invariants: a critical
// section with a string and a value, an optional uvarint, then a tail.
type elem struct {
	name string
	v    Value
	opt  uint64
}

const maxElems = 8

func appendElems(b []byte, es []elem, tail, critExtra []byte) []byte {
	b = AppendUvarint(b, uint64(len(es)))
	for _, e := range es {
		crit := AppendStr(nil, e.name)
		crit = AppendValue(crit, e.v)
		crit = append(crit, critExtra...)
		body := AppendCritical(nil, crit)
		body = AppendUvarint(body, e.opt)
		body = append(body, tail...)
		b = AppendRecord(b, body)
	}
	return b
}

// readElems reads a list of elems. A record with a critical field that
// this build does not know is refused alone (versioning.md §8.2 rule 6),
// and counted; anything malformed refuses the list. tails says whether
// any record had a tail.
func readElems(b []byte) (es []elem, unknown int, tails bool, err error) {
	r := NewReader(b)
	n := r.Count(maxElems)
	for range n {
		rec := r.Record()
		c := rec.Critical()
		e := elem{name: c.Text(64), v: c.Value()}
		c.CriticalEnd()
		e.opt = rec.Uvarint(1 << 20)
		if rec.Skip() > 0 {
			tails = true
		}
		switch {
		case r.Err() != nil:
		case errors.Is(c.Err(), ErrUnknown):
			unknown++
			continue
		case c.Err() != nil:
			r.Fail(c.Err())
		case rec.Err() != nil:
			r.Fail(rec.Err())
		}
		if r.Err() != nil {
			break
		}
		es = append(es, e)
	}
	r.End()
	if err := r.Err(); err != nil {
		return nil, 0, false, err
	}
	return es, unknown, tails, nil
}

func elemsEqual(a, b []elem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].name != b[i].name || !a[i].v.Equal(b[i].v) || a[i].opt != b[i].opt {
			return false
		}
	}
	return true
}

// FuzzElement holds the element reader to versioning.md §7 item 4: the
// known part round-trips; a tail of any bytes changes nothing; a longer
// critical length refuses the record alone, with nothing else changed;
// and what is accepted re-encodes, without its tails, to bytes that
// parse back the same, and to the same bytes when it had none.
func FuzzElement(f *testing.F) {
	es := []elem{{"a", num(1), 0}, {"b", obj(Member{"k", str("v")}), 99}}
	f.Add(appendElems(nil, es, nil, nil))
	f.Add(appendElems(nil, es, []byte{1, 2, 3}, nil))
	f.Add(appendElems(nil, es, nil, []byte{0}))
	f.Add([]byte{1, 3, 0x80, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		got, unknown, tails, err := readElems(b)
		if err != nil {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("a list refused with %v, not ErrMalformed", err)
			}
			return
		}
		plain := appendElems(nil, got, nil, nil)
		again, u2, t2, err := readElems(plain)
		if err != nil || u2 != 0 || t2 || !elemsEqual(again, got) {
			t.Fatalf("the re-encoding does not parse back the same: %v", err)
		}
		if unknown == 0 && !tails && !bytes.Equal(plain, b) {
			t.Fatalf("not canonical:\n in %x\nout %x", b, plain)
		}
		if len(got) == 0 {
			return
		}
		withTail, _, _, err := readElems(appendElems(nil, got, b[:min(len(b), 9)], nil))
		if err != nil || !elemsEqual(withTail, got) {
			t.Fatalf("a tail changed the result: %v", err)
		}
		longer, u3, _, err := readElems(appendElems(nil, got, nil, []byte{0}))
		if err != nil || len(longer) != 0 || u3 != len(got) {
			t.Fatalf("a longer critical length: %d read, %d refused, %v", len(longer), u3, err)
		}
	})
}

// FuzzContext holds LongContext, the reader of an action event's context
// (ui.md §6, B28), to its invariants: what is accepted re-encodes with
// AppendContext to the same bytes; every refusal is ErrMalformed; a
// context with no reference is read as LongValue reads the object; and a
// context with a reference is malformed to LongValue, the reader that
// knows no reference.
func FuzzContext(f *testing.F) {
	f.Add(AppendValue(nil, obj(Member{"a", str("x")}, Member{"b", num(1)})))
	f.Add(AppendContext(nil, obj(Member{"a", Value{}}, Member{"b", str("y")}), []string{"/a", ""}))
	f.Add(AppendContext(nil, obj(Member{"a", Value{}}), []string{strings.Repeat("p", 300)}))
	f.Add([]byte{tagObject, 1, 1, 'a', tagArray, 1, TagEditRef, 2, '/', 'a'})
	f.Add([]byte{tagArray, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		r := NewReader(b)
		v, refs := r.LongContext(256)
		r.End()
		lr := NewReader(b)
		lv := lr.LongValue()
		lr.End()
		if err := r.Err(); err != nil {
			if !errors.Is(err, ErrMalformed) || errors.Is(err, ErrUnknown) {
				t.Fatalf("a context refused with %v, not ErrMalformed alone", err)
			}
			if lr.Err() == nil && lv.Kind == Object {
				t.Fatalf("LongContext refuses an object that LongValue takes: %v", err)
			}
			return
		}
		if len(refs) == 0 {
			if lr.Err() != nil || !lv.Equal(v) {
				t.Fatalf("a context with no reference is not LongValue's object: %v", lr.Err())
			}
		} else if !errors.Is(lr.Err(), ErrMalformed) {
			t.Fatalf("LongValue takes a context with a reference: %v", lr.Err())
		}
		var paths []string
		if len(refs) > 0 {
			paths = make([]string, len(v.O))
			for i, ref := range refs {
				if i > 0 && refs[i-1].Member >= ref.Member {
					t.Fatalf("the refs are not in the order of their members: %v", refs)
				}
				if v.O[ref.Member].V.Kind != Null || ref.Path == "" {
					t.Fatalf("the member of a reference holds %v, its path %q", v.O[ref.Member].V, ref.Path)
				}
				paths[ref.Member] = ref.Path
			}
		}
		again := AppendContext(nil, v, paths)
		if !bytes.Equal(again, b) {
			t.Fatalf("a context is not canonical:\n in %x\nout %x", b, again)
		}
		if n := ContextLen(v, paths); n != len(again) {
			t.Fatalf("ContextLen is %d, the encoding %d bytes", n, len(again))
		}
	})
}
