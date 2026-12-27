package tlv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
	"unsafe"
)

// The bounds of a value (ui.md §15). Each is a [choice] from spike S13,
// a bound open to discussion. They are here and not in ui/a2ui because
// this package reads the values from the wire and must check them
// before it reads, and it imports nothing.
const (
	// MaxString is the most bytes in one string of a value, an object
	// key included.
	MaxString = 4096
	// MaxLongText is the most bytes in one string that is the value of
	// a TextField with the variant longText (ui.md §7, §15) [D: Dan,
	// 2026-12-27]. Every other string, and every key, stays within
	// MaxString. A value does not say where it is bound, so LongValue
	// and CheckLong take any string up to MaxLongText, and ui/a2ui,
	// which knows the surface, holds a longer string than MaxString to
	// the path of a longText field.
	MaxLongText = 8192
	// MaxItems is the most elements in one array or members in one
	// object.
	MaxItems = 1024
	// MaxDepth is the most arrays and objects that nest one inside
	// another in a value. A scalar adds no level. This is S13's count,
	// and the JSON checks of ui.md §5.3 count the same way.
	MaxDepth = 16
)

// Ignorable is bit 7 of a record kind: a receiver that does not know a
// kind with it set skips the record; one without it refuses the message
// (ui.md §4.2, versioning.md §3).
const Ignorable = 0x80

// maxSafeInt is 2^53: within ±maxSafeInt every integer is exact in a
// float64, so the wire carries it as an int, never as a float (ui.md
// §4.2, "Values").
const maxSafeInt = 1 << 53

// The two kinds of refusal (versioning.md §8.2 rules 5 and 6).
var (
	// ErrMalformed is input that no release can send: a bound broken, a
	// varint that is not minimal, a closed value out of range. It
	// refuses the whole message.
	ErrMalformed = errors.New("tlv: malformed")
	// ErrUnknown is a critical field or a value of a critical field that
	// this build does not know: a later release's. It refuses only the
	// smallest thing that a receiver may ignore.
	ErrUnknown = errors.New("tlv: an unknown critical field or value")
)

// The value tags (ui.md §4.2). They are closed: an unknown tag is
// malformed, because a value has no critical marking and no tail.
const (
	tagNull   = 0
	tagFalse  = 1
	tagTrue   = 2
	tagInt    = 3
	tagFloat  = 4
	tagString = 5
	tagArray  = 6
	tagObject = 7
)

// AppendUvarint appends n as a minimal unsigned varint.
func AppendUvarint(b []byte, n uint64) []byte { return binary.AppendUvarint(b, n) }

// AppendStr appends a string: its length as a uvarint, then its bytes.
func AppendStr(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

// AppendBytes appends bytes with their length in front, as AppendStr.
func AppendBytes(b, p []byte) []byte {
	b = binary.AppendUvarint(b, uint64(len(p)))
	return append(b, p...)
}

// AppendRecord appends one record of a list: its length, then its body
// (versioning.md §8.2 rule 7). The list's count goes in front of its
// records, with AppendUvarint.
func AppendRecord(b, body []byte) []byte { return AppendBytes(b, body) }

// AppendKindRecord appends one record of a UI diff: a kind byte, then
// the body's length and the body (ui.md §4.2).
func AppendKindRecord(b []byte, kind byte, body []byte) []byte {
	return AppendRecord(append(b, kind), body)
}

// AppendCritical appends an element's critical section: its length c,
// then its bytes (versioning.md §8.1). The optional section follows it.
func AppendCritical(b, critical []byte) []byte { return AppendBytes(b, critical) }

// Reader reads one element, or one message, from bytes off the wire.
//
// The first error sticks: after it every read gives a zero value, and the
// reader is empty. So a decoder reads its fields in order and checks Err
// once, and no read after a failure can run past the input. The readers
// that Record and Critical give are independent of their parent: a
// failure inside a record is the record's, and the caller decides what
// it refuses (versioning.md §8.2 rule 6).
type Reader struct {
	b   []byte
	err error
	// alias says that each string read shares b (NewAliasReader).
	alias bool
}

// NewReader reads b. It keeps b and does not copy it.
func NewReader(b []byte) *Reader { return &Reader{b: b} }

// NewAliasReader reads b as NewReader does, but each string that it reads
// shares b and is not a copy. So a caller that zeroes b zeroes those
// strings too: the UI event stream reads an action event so, because
// its body may hold the value of an obscured TextField (ui.md §5.6). The
// caller does not change b while it uses a string that it read, except
// to zero b when no one reads them again.
func NewAliasReader(b []byte) *Reader { return &Reader{b: b, alias: true} }

// Err is the first error, or nil.
func (r *Reader) Err() error { return r.err }

// Len is the number of bytes left.
func (r *Reader) Len() int { return len(r.b) }

// Fail sets the error, if there is none yet, and empties the reader. A
// decoder above this package calls it for the checks that only it can
// make; err should wrap ErrMalformed or ErrUnknown.
func (r *Reader) Fail(err error) {
	if r.err == nil {
		r.err = err
	}
	r.b = nil
}

func (r *Reader) malformed(format string, a ...any) {
	r.Fail(fmt.Errorf("%w: %s", ErrMalformed, fmt.Sprintf(format, a...)))
}

// End checks that nothing is left: a body with no tail, or a whole
// message, must be read to its end.
func (r *Reader) End() {
	if r.err == nil && len(r.b) != 0 {
		r.malformed("%d bytes after the end", len(r.b))
	}
}

// Skip reads the rest unread: the tail of an element, which holds the
// fields of a later release (versioning.md §8.2 rule 4). It gives the
// number of bytes skipped.
func (r *Reader) Skip() int {
	n := len(r.b)
	r.b = nil
	return n
}

// CriticalEnd checks the end of a critical section (versioning.md §8.2
// rule 3). Bytes left mean a critical field that this build does not
// know: ErrUnknown, so the caller refuses the element.
func (r *Reader) CriticalEnd() {
	if r.err == nil && len(r.b) != 0 {
		r.Fail(fmt.Errorf("%w: %d bytes of critical fields after the known ones", ErrUnknown, len(r.b)))
	}
}

// Byte reads one byte.
func (r *Reader) Byte() byte {
	if len(r.b) == 0 {
		r.malformed("a byte past the end")
		return 0
	}
	c := r.b[0]
	r.b = r.b[1:]
	return c
}

// Uvarint reads a minimal unsigned varint no larger than max.
func (r *Reader) Uvarint(max uint64) uint64 {
	n, w := binary.Uvarint(r.b)
	if w <= 0 {
		r.malformed("a varint that is cut short or longer than 64 bits")
		return 0
	}
	if w != uvarintLen(n) {
		r.malformed("a varint that is not minimal")
		return 0
	}
	if n > max {
		r.malformed("%d is over its bound %d", n, max)
		return 0
	}
	r.b = r.b[w:]
	return n
}

// Count reads the count of a list, no larger than max. The result is
// bounded before it becomes an int, and it is also at most the bytes
// left, since every element of a list takes at least one byte.
func (r *Reader) Count(max int) int {
	n := r.Uvarint(uint64(max))
	if r.err == nil && n > uint64(len(r.b)) {
		r.malformed("a count of %d with %d bytes left", n, len(r.b))
		return 0
	}
	return int(n)
}

// size reads a length no larger than max and no larger than the bytes
// left, before it becomes an int.
func (r *Reader) size(max int, what string) int {
	n := r.Uvarint(uint64(max))
	if r.err != nil {
		return 0
	}
	if n > uint64(len(r.b)) {
		r.malformed("%s of %d bytes with %d bytes left", what, n, len(r.b))
		return 0
	}
	return int(n)
}

func (r *Reader) take(n int) []byte {
	p := r.b[:n:n]
	r.b = r.b[n:]
	return p
}

// Bytes reads bytes with their length in front, at most max of them. The
// result shares the input.
func (r *Reader) Bytes(max int) []byte {
	n := r.size(max, "bytes")
	if r.err != nil {
		return nil
	}
	return r.take(n)
}

// Str reads a string of at most max bytes of valid UTF-8 (ui.md §4.2,
// "str").
func (r *Reader) Str(max int) string {
	p := r.Bytes(max)
	if r.err != nil {
		return ""
	}
	if !utf8.Valid(p) {
		r.malformed("a string that is not UTF-8")
		return ""
	}
	if r.alias && len(p) > 0 {
		return unsafe.String(&p[0], len(p))
	}
	return string(p)
}

// Text reads a string as Str does, and refuses a C0 control other than
// TAB and LF: the rule for the strings of a value (ui.md §4.2, "Values").
func (r *Reader) Text(max int) string {
	s := r.Str(max)
	if r.err == nil && !ValidText(s) {
		r.malformed("a string with a control character")
		return ""
	}
	return s
}

// ValidText says whether s is valid UTF-8 with no C0 control other than
// TAB and LF (ui.md §4.2, "Values"): they draw nothing, and the rule
// bounds the JSON form of a string (ui.md §15, MaxUILine).
func ValidText(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 && c != '\t' && c != '\n' {
			return false
		}
	}
	return utf8.ValidString(s)
}

// Record reads one record of a list: a length bounded by the bytes left,
// then that many bytes (versioning.md §8.2 rule 7). It gives a reader of
// the body alone. After a failure it gives an empty reader that holds
// the same error.
func (r *Reader) Record() *Reader {
	n := r.size(math.MaxInt, "a record")
	if r.err != nil {
		return &Reader{err: r.err}
	}
	return &Reader{b: r.take(n), alias: r.alias}
}

// KindRecord reads one record of a UI diff: a kind byte, then a record
// (ui.md §4.2).
func (r *Reader) KindRecord() (kind byte, body *Reader) {
	kind = r.Byte()
	return kind, r.Record()
}

// Critical reads an element's critical length c and gives a reader of
// the c bytes of critical fields (versioning.md §8.1, §8.2 rule 3). c is
// compared with the bytes left before it becomes an int. The optional
// fields and the tail stay in r.
func (r *Reader) Critical() *Reader { return r.Record() }

// Kind is the type of a Value: the closed set of JSON types (ui.md
// §4.2).
type Kind uint8

// The kinds of a Value.
const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Value is one value of a surface's data model in its wire form: a JSON
// value (ui.md §4.2, "Values"). A number is a float64, as in JSON; the
// encoder writes it as an int when it is a whole number within ±2^53, so
// one number has one encoding. An object's members are sorted by key and
// unique, so one value has one form. The model in ui/a2ui builds on it.
type Value struct {
	Kind Kind
	B    bool
	N    float64
	S    string
	A    []Value
	O    []Member
}

// Member is one key and value of an object.
type Member struct {
	K string
	V Value
}

// Equal is deep equality. A number compares as a number, so -0 equals 0:
// both encode as the int 0.
func (v Value) Equal(o Value) bool {
	if v.Kind != o.Kind {
		return false
	}
	switch v.Kind {
	case Bool:
		return v.B == o.B
	case Number:
		return v.N == o.N
	case String:
		return v.S == o.S
	case Array:
		if len(v.A) != len(o.A) {
			return false
		}
		for i := range v.A {
			if !v.A[i].Equal(o.A[i]) {
				return false
			}
		}
	case Object:
		if len(v.O) != len(o.O) {
			return false
		}
		for i := range v.O {
			if v.O[i].K != o.O[i].K || !v.O[i].V.Equal(o.O[i].V) {
				return false
			}
		}
	}
	return true
}

// Check holds a value to the rules that the decoder checks (ui.md §4.2,
// §15): the bounds, finite numbers, the text rule for strings and keys,
// and object keys sorted and unique. An encoder checks a value it did
// not read from the wire with it, so that what it writes decodes.
func (v Value) Check() error { return v.check(0, MaxString) }

// CheckLong is Check with strings of up to MaxLongText bytes: the rule
// for a data model, an action's context and an edit, which may hold the
// value of a longText field. Keys stay within MaxString.
func (v Value) CheckLong() error { return v.check(0, MaxLongText) }

// check holds v to the rules, with strings of at most maxStr bytes.
// depth is the number of arrays and objects around v.
func (v Value) check(depth, maxStr int) error {
	if (v.Kind == Array || v.Kind == Object) && depth >= MaxDepth {
		return fmt.Errorf("checking a value: more than %d arrays or objects nested", MaxDepth)
	}
	switch v.Kind {
	case Null, Bool:
	case Number:
		if math.IsNaN(v.N) || math.IsInf(v.N, 0) {
			return fmt.Errorf("checking a value: the number %v is not finite", v.N)
		}
	case String:
		if len(v.S) > maxStr || !ValidText(v.S) {
			return fmt.Errorf("checking a value: a string of %d bytes over %d, not UTF-8 or with a control character", len(v.S), maxStr)
		}
	case Array:
		if len(v.A) > MaxItems {
			return fmt.Errorf("checking a value: an array of %d elements, over %d", len(v.A), MaxItems)
		}
		for _, e := range v.A {
			if err := e.check(depth+1, maxStr); err != nil {
				return err
			}
		}
	case Object:
		if len(v.O) > MaxItems {
			return fmt.Errorf("checking a value: an object of %d members, over %d", len(v.O), MaxItems)
		}
		for i, m := range v.O {
			if len(m.K) > MaxString || !ValidText(m.K) {
				return fmt.Errorf("checking a value: a key of %d bytes over %d, not UTF-8 or with a control character", len(m.K), MaxString)
			}
			if i > 0 && v.O[i-1].K >= m.K {
				return fmt.Errorf("checking a value: the key %q is not after %q", m.K, v.O[i-1].K)
			}
			if err := m.V.check(depth+1, maxStr); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("checking a value: kind %d", v.Kind)
	}
	return nil
}

// AppendValue appends v in its canonical encoding. v must pass Check;
// what it writes for a value that does not is not defined.
func AppendValue(b []byte, v Value) []byte {
	switch v.Kind {
	case Bool:
		if v.B {
			return append(b, tagTrue)
		}
		return append(b, tagFalse)
	case Number:
		if isSafeInt(v.N) {
			return binary.AppendVarint(append(b, tagInt), int64(v.N))
		}
		return binary.LittleEndian.AppendUint64(append(b, tagFloat), math.Float64bits(v.N))
	case String:
		return AppendStr(append(b, tagString), v.S)
	case Array:
		b = binary.AppendUvarint(append(b, tagArray), uint64(len(v.A)))
		for _, e := range v.A {
			b = AppendValue(b, e)
		}
		return b
	case Object:
		b = binary.AppendUvarint(append(b, tagObject), uint64(len(v.O)))
		for _, m := range v.O {
			b = AppendStr(b, m.K)
			b = AppendValue(b, m.V)
		}
		return b
	default:
		return append(b, tagNull)
	}
}

// StrLen is the length that AppendStr appends for s.
func StrLen(s string) int { return uvarintLen(uint64(len(s))) + len(s) }

// ValueLen is the length that AppendValue appends for v. A writer that
// holds a secret makes its array at this size first, so that no growth
// leaves a copy of the secret in an old array (ui.md §5.6).
func ValueLen(v Value) int {
	switch v.Kind {
	case Bool:
		return 1
	case Number:
		if isSafeInt(v.N) {
			var buf [binary.MaxVarintLen64]byte
			return 1 + binary.PutVarint(buf[:], int64(v.N))
		}
		return 9
	case String:
		return 1 + StrLen(v.S)
	case Array:
		n := 1 + uvarintLen(uint64(len(v.A)))
		for _, e := range v.A {
			n += ValueLen(e)
		}
		return n
	case Object:
		n := 1 + uvarintLen(uint64(len(v.O)))
		for _, m := range v.O {
			n += StrLen(m.K) + ValueLen(m.V)
		}
		return n
	default:
		return 1
	}
}

// startCap is the most elements that the reader reserves for an array
// or object before it reads them. The bytes left bound a count, but all
// the nested levels share those bytes. So a reservation of the whole
// count at each level could take far more memory than the input.
const startCap = 16

// isSafeInt says whether the wire carries n as an int: a whole number
// within ±2^53 (ui.md §4.2).
func isSafeInt(n float64) bool { return n == math.Trunc(n) && math.Abs(n) <= maxSafeInt }

// Value reads one value and checks it in full as it reads (ui.md §4.2):
// every count and length against its bound and the bytes left, the
// depth before each level so that no input can recurse further, and the
// canonical form, so that what is accepted re-encodes to the same bytes.
func (r *Reader) Value() Value { return r.value(0, MaxString) }

// LongValue reads one value as Value does, with strings of up to
// MaxLongText bytes: a data model, an action's context or an edit, which
// may hold the value of a longText field (ui.md §4.2, §15). Keys stay
// within MaxString. Each length is still checked before it is read.
func (r *Reader) LongValue() Value { return r.value(0, MaxLongText) }

// value reads one value, with strings of at most maxStr bytes. depth is
// the number of arrays and objects around it.
func (r *Reader) value(depth, maxStr int) Value {
	switch tag := r.Byte(); tag {
	case tagNull:
		return Value{}
	case tagFalse, tagTrue:
		return Value{Kind: Bool, B: tag == tagTrue}
	case tagInt:
		n, w := binary.Varint(r.b)
		if w <= 0 || w != len(binary.AppendVarint(nil, n)) || n > maxSafeInt || n < -maxSafeInt {
			r.malformed("an int that is not minimal or not within ±2^53")
			return Value{}
		}
		r.b = r.b[w:]
		return Value{Kind: Number, N: float64(n)}
	case tagFloat:
		if len(r.b) < 8 {
			r.malformed("a float past the end")
			return Value{}
		}
		f := math.Float64frombits(binary.LittleEndian.Uint64(r.b))
		r.b = r.b[8:]
		if math.IsNaN(f) || math.IsInf(f, 0) || isSafeInt(f) {
			r.malformed("a float that is not finite, or a whole number that goes as an int")
			return Value{}
		}
		return Value{Kind: Number, N: f}
	case tagString:
		s := r.Text(maxStr)
		if r.err != nil {
			return Value{}
		}
		return Value{Kind: String, S: s}
	case tagArray:
		if depth >= MaxDepth {
			r.malformed("more than %d arrays or objects nested", MaxDepth)
			return Value{}
		}
		n := r.Count(MaxItems)
		a := make([]Value, 0, min(n, startCap))
		for range n {
			e := r.value(depth+1, maxStr)
			if r.err != nil {
				return Value{}
			}
			a = append(a, e)
		}
		return Value{Kind: Array, A: a}
	case tagObject:
		if depth >= MaxDepth {
			r.malformed("more than %d arrays or objects nested", MaxDepth)
			return Value{}
		}
		n := r.Count(MaxItems)
		o := make([]Member, 0, min(n, startCap))
		for i := range n {
			k := r.Text(MaxString)
			if r.err == nil && i > 0 && o[i-1].K >= k {
				r.malformed("an object key that is not after the one before it")
			}
			v := r.value(depth+1, maxStr)
			if r.err != nil {
				return Value{}
			}
			o = append(o, Member{K: k, V: v})
		}
		return Value{Kind: Object, O: o}
	default:
		if r.err == nil {
			r.malformed("the value tag %d", tag)
		}
		return Value{}
	}
}

func uvarintLen(n uint64) int {
	w := 1
	for n >= 0x80 {
		n >>= 7
		w++
	}
	return w
}

// TagEditRef is the tag of a reference to an edit of the same action
// event, in place of a value (ui.md §6) [D: Dan, 2026-12-27, B28 in
// docs/plans/base-catalog-and-themes.md]. It is not a value tag: only
// the value of a member of the top level of an action event's context
// takes it. Everywhere else it is an unknown value tag, so a reader
// that does not know it refuses the event as malformed.
const TagEditRef = 8

// Ref is a member of an action event's context that came as a
// reference (TagEditRef): the place of the member in the context's
// object, and the path of the edit whose value it takes.
type Ref struct {
	Member int
	Path   string
}

// LongContext reads an action event's context (ui.md §6): an object, as
// LongValue reads it, whose members of the top level may each be a
// reference in place of a value: TagEditRef, then a path str of 1 to
// maxPath bytes. The member of a reference holds a null; the caller
// finds the edit and checks it. The refs are in the order of their
// members.
func (r *Reader) LongContext(maxPath int) (Value, []Ref) {
	if tag := r.Byte(); r.err == nil && tag != tagObject {
		r.malformed("an action's context with the tag %d, not an object", tag)
	}
	n := r.Count(MaxItems)
	o := make([]Member, 0, min(n, startCap))
	var refs []Ref
	for i := range n {
		k := r.Text(MaxString)
		if r.err == nil && i > 0 && o[i-1].K >= k {
			r.malformed("an object key that is not after the one before it")
		}
		var v Value
		if r.err == nil && len(r.b) > 0 && r.b[0] == TagEditRef {
			r.b = r.b[1:]
			// No edit has the empty path, and AppendContext writes a
			// member with an empty path as a value.
			if p := r.Str(maxPath); r.err == nil && p == "" {
				r.malformed("a reference with an empty path")
			} else if r.err == nil {
				refs = append(refs, Ref{Member: i, Path: p})
			}
		} else {
			v = r.value(1, MaxLongText)
		}
		if r.err != nil {
			return Value{}, nil
		}
		o = append(o, Member{K: k, V: v})
	}
	if r.err != nil {
		return Value{}, nil
	}
	return Value{Kind: Object, O: o}, refs
}

// AppendContext appends v, an object, as an action event's context
// (ui.md §6): as AppendValue does, except that each member i whose
// refs[i] is not empty goes as a reference to the edit at that path.
// refs is nil or has one entry for each member of v.
func AppendContext(b []byte, v Value, refs []string) []byte {
	if refs == nil || v.Kind != Object {
		return AppendValue(b, v)
	}
	b = binary.AppendUvarint(append(b, tagObject), uint64(len(v.O)))
	for i, m := range v.O {
		b = AppendStr(b, m.K)
		if refs[i] != "" {
			b = AppendStr(append(b, TagEditRef), refs[i])
		} else {
			b = AppendValue(b, m.V)
		}
	}
	return b
}

// ContextLen is the length that AppendContext appends.
func ContextLen(v Value, refs []string) int {
	if refs == nil || v.Kind != Object {
		return ValueLen(v)
	}
	n := 1 + uvarintLen(uint64(len(v.O)))
	for i, m := range v.O {
		n += StrLen(m.K)
		if refs[i] != "" {
			n += 1 + StrLen(refs[i])
		} else {
			n += ValueLen(m.V)
		}
	}
	return n
}
