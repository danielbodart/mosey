package tlv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

func obj(ms ...Member) Value { return Value{Kind: Object, O: ms} }
func arr(vs ...Value) Value  { return Value{Kind: Array, A: vs} }
func num(n float64) Value    { return Value{Kind: Number, N: n} }
func str(s string) Value     { return Value{Kind: String, S: s} }

// sampleValues has one of each tag and the edges of each bound.
func sampleValues() []Value {
	nested := num(1)
	for range MaxDepth {
		nested = arr(nested)
	}
	items := make([]Value, MaxItems)
	for i := range items {
		items[i] = Value{Kind: Bool, B: i%2 == 0}
	}
	return []Value{
		{},
		{Kind: Bool},
		{Kind: Bool, B: true},
		num(0), num(-1), num(42), num(maxSafeInt), num(-maxSafeInt),
		num(0.5), num(-1e300), num(maxSafeInt * 2), num(math.SmallestNonzeroFloat64),
		str(""), str("a\tb\nc"), str("ünïcode ›"), str(strings.Repeat("x", MaxString)),
		arr(), arr(num(1), str("two"), Value{}),
		obj(), obj(Member{"a", num(1)}, Member{"b", obj(Member{"", str("empty key")})}),
		nested,
		arr(items...),
	}
}

func TestEveryValueRoundTripsToTheSameBytes(t *testing.T) {
	for _, v := range sampleValues() {
		if err := v.Check(); err != nil {
			t.Fatalf("a sample does not pass Check: %v", err)
		}
		b := AppendValue(nil, v)
		r := NewReader(b)
		got := r.Value()
		r.End()
		if err := r.Err(); err != nil {
			t.Fatalf("decoding %x: %v", b, err)
		}
		if !got.Equal(v) {
			t.Fatalf("decoding %x gave %+v, want %+v", b, got, v)
		}
		if again := AppendValue(nil, got); !bytes.Equal(again, b) {
			t.Fatalf("re-encoding gave %x, want %x", again, b)
		}
	}
}

func refused(t *testing.T, b []byte, want error) {
	t.Helper()
	r := NewReader(b)
	r.Value()
	r.End()
	if err := r.Err(); !errors.Is(err, want) {
		t.Fatalf("decoding %x: got %v, want %v", b, err, want)
	}
	if r.Len() != 0 {
		t.Fatal("a failed reader is not empty")
	}
}

func TestAWholeNumberGoesAsAnIntAndNeverAsAFloat(t *testing.T) {
	if b := AppendValue(nil, num(-0.0)); !bytes.Equal(b, []byte{tagInt, 0}) {
		t.Fatalf("-0 encodes as %x, want the int 0", b)
	}
	if b := AppendValue(nil, num(3)); b[0] != tagInt {
		t.Fatalf("3 encodes with tag %d", b[0])
	}
	for _, f := range []float64{0, math.Copysign(0, -1), 3, maxSafeInt, -maxSafeInt} {
		b := append([]byte{tagFloat}, make([]byte, 8)...)
		putF64(b[1:], f)
		refused(t, b, ErrMalformed)
	}
}

func putF64(b []byte, f float64) {
	u := math.Float64bits(f)
	for i := range 8 {
		b[i] = byte(u >> (8 * i))
	}
}

func TestNaNAndInfinityAreRefused(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		b := append([]byte{tagFloat}, make([]byte, 8)...)
		putF64(b[1:], f)
		refused(t, b, ErrMalformed)
		if num(f).Check() == nil {
			t.Fatalf("Check took %v", f)
		}
	}
}

func TestAnIntBeyond2To53IsRefused(t *testing.T) {
	for _, n := range []int64{maxSafeInt + 1, -maxSafeInt - 1} {
		refused(t, binary.AppendVarint([]byte{tagInt}, n), ErrMalformed)
	}
}

func TestANonMinimalVarintIsRefused(t *testing.T) {
	refused(t, []byte{tagString, 0x80, 0x00}, ErrMalformed)   // the length 0 in two bytes
	refused(t, []byte{tagInt, 0x82, 0x00}, ErrMalformed)      // the int 1 in two bytes
	refused(t, []byte{tagArray, 0x80, 0x80, 0}, ErrMalformed) // the count 0 in three bytes
}

func TestAnUnknownValueTagIsMalformed(t *testing.T) {
	for tag := byte(tagObject + 1); tag != 0; tag++ {
		refused(t, []byte{tag}, ErrMalformed)
	}
}

func TestObjectKeysOutOfOrderOrRepeatedAreRefused(t *testing.T) {
	for _, keys := range [][2]string{{"b", "a"}, {"a", "a"}} {
		b := []byte{tagObject, 2}
		for _, k := range keys {
			b = AppendStr(b, k)
			b = append(b, tagNull)
		}
		refused(t, b, ErrMalformed)
		v := obj(Member{keys[0], Value{}}, Member{keys[1], Value{}})
		if v.Check() == nil {
			t.Fatalf("Check took the keys %q", keys)
		}
	}
}

func TestAControlCharacterInAStringIsRefusedButTabAndLFAreNot(t *testing.T) {
	for c := range byte(0x20) {
		b := AppendStr([]byte{tagString}, "a"+string(rune(c)))
		r := NewReader(b)
		r.Value()
		ok := r.Err() == nil
		if want := c == '\t' || c == '\n'; ok != want {
			t.Fatalf("the control %#x: accepted %v, want %v", c, ok, want)
		}
		if (str("a"+string(rune(c))).Check() == nil) != ok {
			t.Fatalf("Check disagrees with the reader on %#x", c)
		}
	}
	// A key is a string too.
	refused(t, append(AppendStr([]byte{tagObject, 1}, "\x1b"), tagNull), ErrMalformed)
	// And not UTF-8 is refused.
	refused(t, AppendStr([]byte{tagString}, "\xff"), ErrMalformed)
}

func TestAStringOverMaxStringIsRefusedBeforeItIsRead(t *testing.T) {
	// The length alone, with no bytes after it: the bound refuses it
	// first.
	refused(t, AppendUvarint([]byte{tagString}, MaxString+1), ErrMalformed)
}

func TestALongValueTakesAStringOfMaxLongTextAndNoMore(t *testing.T) {
	at := AppendValue(nil, arr(str(strings.Repeat("x", MaxLongText))))
	r := NewReader(at)
	v := r.LongValue()
	r.End()
	if err := r.Err(); err != nil || len(v.A[0].S) != MaxLongText {
		t.Fatalf("a string of MaxLongText bytes: %v", err)
	}
	if err := v.CheckLong(); err != nil {
		t.Fatalf("CheckLong refuses a string of MaxLongText bytes: %v", err)
	}
	if err := v.Check(); err == nil {
		t.Fatal("Check takes a string over MaxString")
	}
	// The length alone, with no bytes after it: the bound refuses it
	// before it reads.
	r = NewReader(AppendUvarint([]byte{tagString}, MaxLongText+1))
	r.LongValue()
	if err := r.Err(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("a string of MaxLongText+1 bytes: got %v, want ErrMalformed", err)
	}
	if err := str(strings.Repeat("x", MaxLongText+1)).CheckLong(); err == nil {
		t.Fatal("CheckLong takes a string over MaxLongText")
	}
}

func TestALongValueKeepsItsKeysWithinMaxString(t *testing.T) {
	long := obj(Member{strings.Repeat("k", MaxString+1), Value{}})
	if err := long.CheckLong(); err == nil {
		t.Fatal("CheckLong takes a key over MaxString")
	}
	r := NewReader(AppendValue(nil, long))
	r.LongValue()
	if err := r.Err(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("a key over MaxString: got %v, want ErrMalformed", err)
	}
}

func TestAValueStillRefusesAStringOverMaxString(t *testing.T) {
	refused(t, AppendValue(nil, str(strings.Repeat("x", MaxString+1))), ErrMalformed)
}

func TestAValueDeeperThanMaxDepthIsRefused(t *testing.T) {
	// MaxDepth arrays around a scalar, and MaxDepth arrays with an
	// empty one innermost, are the most that nest.
	for _, ok := range [][]byte{
		append(bytes.Repeat([]byte{tagArray, 1}, MaxDepth), tagNull),
		append(bytes.Repeat([]byte{tagArray, 1}, MaxDepth-1), tagArray, 0),
	} {
		r := NewReader(ok)
		r.Value()
		r.End()
		if err := r.Err(); err != nil {
			t.Fatalf("%d nested arrays: %v", MaxDepth, err)
		}
	}
	refused(t, append(bytes.Repeat([]byte{tagArray, 1}, MaxDepth), tagArray, 0), ErrMalformed)
	refused(t, append(bytes.Repeat([]byte{tagArray, 1}, MaxDepth), tagObject, 0), ErrMalformed)
	v := Value{}
	for range MaxDepth {
		v = arr(v)
	}
	if err := v.Check(); err != nil {
		t.Fatalf("Check refused %d nested arrays around a scalar: %v", MaxDepth, err)
	}
	if arr(v).Check() == nil {
		t.Fatalf("Check took %d nested arrays", MaxDepth+1)
	}
}

func TestACountOverTheBytesLeftIsRefusedBeforeAnyAllocation(t *testing.T) {
	refused(t, AppendUvarint([]byte{tagArray}, MaxItems), ErrMalformed)
	refused(t, AppendUvarint([]byte{tagArray}, MaxItems+1), ErrMalformed)
	if arr(make([]Value, MaxItems+1)...).Check() == nil {
		t.Fatal("Check took an array over MaxItems")
	}
}

func TestARecordLongerThanTheBytesLeftIsRefused(t *testing.T) {
	r := NewReader([]byte{5, 1, 2, 3})
	rec := r.Record()
	if !errors.Is(r.Err(), ErrMalformed) || !errors.Is(rec.Err(), ErrMalformed) || rec.Len() != 0 {
		t.Fatalf("a record of 5 bytes in 3: %v, %v", r.Err(), rec.Err())
	}
	r = NewReader([]byte{2, 1})
	if r.KindRecord(); !errors.Is(r.Err(), ErrMalformed) {
		t.Fatalf("a kind record of 1 byte in 0: %v", r.Err())
	}
}

func TestAFailureSticksAndEmptiesTheReader(t *testing.T) {
	r := NewReader([]byte{0x80, 0x00, 1, 2, 3})
	r.Uvarint(10)
	first := r.Err()
	if !errors.Is(first, ErrMalformed) || r.Len() != 0 {
		t.Fatalf("a non-minimal varint: %v, %d left", first, r.Len())
	}
	if r.Byte() != 0 || r.Str(5) != "" || r.Err() != first {
		t.Fatal("a read after a failure gave a value or a new error")
	}
}

func TestAnUnboundedVarintIsRefused(t *testing.T) {
	r := NewReader(bytes.Repeat([]byte{0xff}, 11))
	r.Uvarint(math.MaxUint64)
	if !errors.Is(r.Err(), ErrMalformed) {
		t.Fatalf("an 11-byte varint: %v", r.Err())
	}
	r = NewReader(AppendUvarint(nil, 11))
	if r.Uvarint(10); !errors.Is(r.Err(), ErrMalformed) {
		t.Fatalf("11 with a bound of 10: %v", r.Err())
	}
}

func TestATailIsSkippedAndCriticalBytesLeftAreUnknown(t *testing.T) {
	var crit []byte
	crit = AppendStr(crit, "id")
	b := AppendCritical(nil, crit)
	b = AppendUvarint(b, 7)
	plain := len(b)
	b = append(b, "a later release's fields"...)

	r := NewReader(b)
	c := r.Critical()
	if c.Str(8) != "id" {
		t.Fatal("the critical field")
	}
	c.CriticalEnd()
	if n := r.Uvarint(10); n != 7 || c.Err() != nil {
		t.Fatalf("the optional field: %d, %v", n, c.Err())
	}
	if n := r.Skip(); n != len(b)-plain || r.Err() != nil {
		t.Fatalf("skipped %d bytes, %v", n, r.Err())
	}

	// One more critical byte than this build knows: unknown, not
	// malformed (versioning.md §8.2 rule 3).
	r = NewReader(AppendCritical(nil, append(AppendStr(nil, "id"), 0)))
	c = r.Critical()
	c.Str(8)
	c.CriticalEnd()
	if !errors.Is(c.Err(), ErrUnknown) || errors.Is(c.Err(), ErrMalformed) || r.Err() != nil {
		t.Fatalf("a longer c: %v, parent %v", c.Err(), r.Err())
	}
}

func TestEndRefusesBytesLeft(t *testing.T) {
	r := NewReader([]byte{tagNull, 0})
	r.Value()
	r.End()
	if !errors.Is(r.Err(), ErrMalformed) {
		t.Fatalf("a byte after the value: %v", r.Err())
	}
}

// ui.md §6, B28: a context with a reference reads with LongContext, and
// a reader that knows no reference refuses it as malformed: the tag is
// not a value tag.
func TestAReferenceIsMalformedToAReaderThatKnowsOnlyValues(t *testing.T) {
	b := AppendContext(nil, obj(Member{"a", Value{}}, Member{"b", str("y")}), []string{"/a", ""})
	r := NewReader(b)
	v, refs := r.LongContext(256)
	r.End()
	if r.Err() != nil || len(refs) != 1 || refs[0] != (Ref{Member: 0, Path: "/a"}) || !v.O[1].V.Equal(str("y")) {
		t.Fatalf("LongContext = %v, %v, %v", v, refs, r.Err())
	}
	old := NewReader(b)
	old.LongValue()
	if !errors.Is(old.Err(), ErrMalformed) {
		t.Errorf("LongValue: %v, want ErrMalformed", old.Err())
	}
}
