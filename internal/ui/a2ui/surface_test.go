package a2ui

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/hop"
	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// testHops is the chain that proto writes for a surface from the session's
// own listener (ui.md §8).
var testHops = hop.Chain{{Role: hop.Host, Name: "a"}}

// surfaceOf is the surface that a createSurface line makes, with seq and
// testHops, as proto makes it.
func surfaceOf(t testing.TB, seq uint64, line string) *Surface {
	t.Helper()
	m, err := CheckJSONLine(lf([]byte(line)), Remote)
	if err != nil {
		t.Fatalf("CheckJSONLine(%s): %v", line, err)
	}
	s, err := NewSurface(seq, m)
	if err != nil {
		t.Fatalf("NewSurface(%s): %v", line, err)
	}
	s.Hops = testHops
	return s
}

// surfacesOf is a UI state of the given surfaces.
func surfacesOf(t testing.TB, ss ...*Surface) *Surfaces {
	t.Helper()
	st := NewSurfaces()
	for _, s := range ss {
		var err error
		if st, err = st.With(s); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// roundTrip applies to's diff from from to a copy of from, and holds the
// result to to.
func roundTrip(t testing.TB, from, to *Surfaces) []byte {
	t.Helper()
	d := to.Diff(from)
	got := from.Clone()
	if err := got.Apply(d); err != nil {
		t.Fatalf("Apply refused the diff %x: %v", d, err)
	}
	if !got.Equal(to) {
		t.Fatalf("the diff %x did not give the state it was made towards", d)
	}
	if len(d) > MaxUIDiff {
		t.Fatalf("a diff of %d bytes, over MaxUIDiff", len(d))
	}
	return d
}

// recordKinds is the kinds of a diff's records, in order.
func recordKinds(t testing.TB, d []byte) []byte {
	t.Helper()
	var dec decoder
	recs, err := dec.decodeDiff(d)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []byte
	for _, r := range recs {
		kinds = append(kinds, r.kind)
	}
	return kinds
}

func dataLine(data string, components ...string) string {
	return `{"version":"1.0","createSurface":{"surfaceId":"s",` + catalog + `,"components":[` +
		strings.Join(components, ",") + `],"dataModel":` + data + `}}`
}

func TestADiffThenApplyGivesTheStateItWasMadeTowards(t *testing.T) {
	base := surfaceOf(t, 1, dataLine(`{"a":{"b":1,"c":[1,2]},"d":"x"}`, column("root", "t"), text("t")))
	other := surfaceOf(t, 2, dataLine(`{}`, text("root")))
	from := surfacesOf(t, base, other)
	for name, c := range map[string]struct {
		to    *Surfaces
		kinds []byte
	}{
		"nothing changed": {from.Clone(), nil},
		"a new surface": {surfacesOf(t, base, other, surfaceOf(t, 3, dataLine(`{}`, text("root")))),
			[]byte{recCreate}},
		"a surface went": {surfacesOf(t, base), []byte{recDelete}},
		"a deep value changed": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":2,"c":[1,2]},"d":"x"}`, column("root", "t"), text("t"))), other),
			[]byte{recData}},
		"a member went": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"c":[1,2]},"d":"x"}`, column("root", "t"), text("t"))), other),
			[]byte{recData}},
		"an array grew": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":1,"c":[1,2,3]},"d":"x"}`, column("root", "t"), text("t"))), other),
			[]byte{recData}},
		"a value became null": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":null,"c":[1,null]},"d":"x"}`, column("root", "t"), text("t"))), other),
			[]byte{recData}},
		"a member with the empty key": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":1,"c":[1,2],"":3},"d":"x"}`, column("root", "t"), text("t"))), other),
			[]byte{recData}},
		"a component changed": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":1,"c":[1,2]},"d":"x"}`, column("root", "t", "u"), text("t"), text("u"))), other),
			[]byte{recUpdate}},
		"a component went": {surfacesOf(t, surfaceOf(t, 1, dataLine(`{"a":{"b":1,"c":[1,2]},"d":"x"}`, text("root"))), other),
			[]byte{recCreate}},
		"the group changed": {surfacesOf(t, surfaceOf(t, 1, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+
			`,"components":[`+column("root", "t")+`,`+text("t")+`],"dataModel":{"a":{"b":1,"c":[1,2]},"d":"x"},"metadata":{"extensions":{"mosey_group":"g"}}}}`), other),
			[]byte{recCreate}},
	} {
		t.Run(name, func(t *testing.T) {
			d := roundTrip(t, from, c.to)
			if c.kinds == nil {
				if len(d) != 0 {
					t.Errorf("the diff is %x, want empty", d)
				}
				return
			}
			if got := recordKinds(t, d); !bytes.Equal(got, c.kinds) {
				t.Errorf("the records are %v, want %v", got, c.kinds)
			}
		})
	}
}

// A data record's path is at most MaxPath bytes, which the client checks
// (readRecord), but a key may be longer: such a change goes at the deepest
// parent whose path fits (ui.md §4.4).
func TestADataChangeWhosePathIsOverMaxPathGoesAtAParentThatFits(t *testing.T) {
	long := strings.Repeat("k", 300)
	mid := strings.Repeat("m", 130)
	tildes := strings.Repeat("~", 200) // 400 bytes once escaped
	n := strings.Repeat("n", 124)
	for name, c := range map[string]struct{ from, to, want string }{
		"a long key at the root": {`{"` + long + `":1,"a":1}`, `{"` + long + `":2,"a":1}`, "/"},
		"a long key that went":   {`{"` + long + `":1,"a":1}`, `{"a":1}`, "/"},
		"two medium keys":        {`{"` + mid + `":{"` + mid + `":1},"a":1}`, `{"` + mid + `":{"` + mid + `":2},"a":1}`, "/" + mid},
		"keys that escape":       {`{"a":{"` + tildes + `":1}}`, `{"a":{"` + tildes + `":2}}`, "/a"},
		"an index under a long path": {`{"` + mid + `":{"` + n + `":[1,2,3,4,5,6,7,8,9,10,11]}}`,
			`{"` + mid + `":{"` + n + `":[1,2,3,4,5,6,7,8,9,10,12]}}`, "/" + mid + "/" + n},
	} {
		t.Run(name, func(t *testing.T) {
			from := surfacesOf(t, surfaceOf(t, 1, dataLine(c.from, text("root"))))
			to := surfacesOf(t, surfaceOf(t, 1, dataLine(c.to, text("root"))))
			d := roundTrip(t, from, to)
			var dec decoder
			recs, err := dec.decodeDiff(d)
			if err != nil {
				t.Fatal(err)
			}
			if len(recs) != 1 || recs[0].kind != recData || recs[0].path.String() != c.want {
				t.Fatalf("the records are %+v, want one data record at %.40q", recs, c.want)
			}
		})
	}
}

func TestMoreThan16DataChangesSendTheWholeDataModel(t *testing.T) {
	var a, b []string
	for i := range 17 {
		a = append(a, fmt.Sprintf(`"k%02d":%d`, i, i))
		b = append(b, fmt.Sprintf(`"k%02d":%d`, i, i+100))
	}
	from := surfacesOf(t, surfaceOf(t, 1, dataLine("{"+strings.Join(a, ",")+"}", text("root"))))
	to := surfacesOf(t, surfaceOf(t, 1, dataLine("{"+strings.Join(b, ",")+"}", text("root"))))
	d := roundTrip(t, from, to)
	var dec decoder
	recs, _ := dec.decodeDiff(d)
	if len(recs) != 1 || recs[0].kind != recData || len(recs[0].path) != 0 {
		t.Fatalf("the records are %+v, want one data record at /", recs)
	}
}

func TestASurfaceChangeIsNeverLongerThanItsCreateRecord(t *testing.T) {
	// Many small strings, each changed: the data records would be longer
	// than the surface, so the diff sends create.
	var a, b []string
	for i := range 16 {
		a = append(a, fmt.Sprintf(`"%c":"%s"`, 'a'+i, strings.Repeat("x", 40)))
		b = append(b, fmt.Sprintf(`"%c":"%s"`, 'a'+i, strings.Repeat("y", 40)))
	}
	from := surfacesOf(t, surfaceOf(t, 1, dataLine(`{"o":{`+strings.Join(a, ",")+`}}`, text("root"))))
	x := surfaceOf(t, 1, dataLine(`{"o":{`+strings.Join(b, ",")+`}}`, text("root")))
	d := roundTrip(t, from, surfacesOf(t, x))
	if len(d) > 1+1+3+x.Size() {
		t.Fatalf("a change of %d bytes, longer than its create record (%d bytes of body)", len(d), x.Size())
	}
}

// maxSurface is a surface whose create record body is exactly size bytes:
// a Text and a data model of five strings, with the given seq.
func maxSurface(t testing.TB, seq uint64, size int, fill byte) *Surface {
	t.Helper()
	return filled(t, surfaceOf(t, seq, dataLine(`{}`, text("root"))), size, fill)
}

// filled is s with a data model of five strings that makes its Size
// exactly size.
func filled(t testing.TB, s *Surface, size int, fill byte) *Surface {
	t.Helper()
	lens := []int{200, 200, 200, 200, 200}
	set := func() {
		var ms []Member
		for i, n := range lens {
			ms = append(ms, M(string(rune('a'+i)), StringValue(strings.Repeat(string(fill), n))))
		}
		s.Data = ObjectOf(ms...)
	}
	set()
	extra := size - s.Size()
	for i := range lens {
		add := min(extra, tlv.MaxString-lens[i])
		lens[i] += add
		extra -= add
	}
	set()
	if got := s.Size(); got != size {
		t.Fatalf("a surface of %d bytes, want %d", got, size)
	}
	return s
}

// The bound of ui.md §15 holds at its worst case: 64 surfaces of
// MaxSurface each go, and 64 others of MaxSurface each come, with seqs
// whose varints are the longest. The diff is within MaxUIRecords and
// MaxUIDiff, and the client applies it. Then each of the 64 changes in
// every way that an update and data records can say, and the client
// applies that too.
func TestADiffWithEverySurfaceAtItsRecordMaximumApplies(t *testing.T) {
	var olds, news []*Surface
	for i := range uint64(MaxSurfaces) {
		olds = append(olds, maxSurface(t, 1<<63+i, MaxSurface, 'o'))
		news = append(news, maxSurface(t, 1<<63+MaxSurfaces+i, MaxSurface, 'n'))
	}
	from, to := surfacesOf(t, olds...), surfacesOf(t, news...)
	d := roundTrip(t, from, to)
	if n := len(recordKinds(t, d)); n > MaxUIRecords {
		t.Fatalf("%d records, over MaxUIRecords", n)
	}
	t.Logf("the worst diff is %d bytes of MaxUIDiff = %d", len(d), MaxUIDiff)

	var changed []*Surface
	for _, s := range news {
		n := *s
		n.Components = maps.Clone(s.Components)
		n.Components["root"] = &Component{ID: "root", Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Bound: true, Path: "/a"}}}}
		var ms []Member
		for _, m := range s.Data.O {
			ms = append(ms, M(m.K, StringValue(m.V.S[:len(m.V.S)-1]+"z")))
		}
		n.Data = ObjectOf(ms...)
		changed = append(changed, &n)
	}
	d = roundTrip(t, to, surfacesOf(t, changed...))
	if n := len(recordKinds(t, d)); n > MaxUIRecords {
		t.Fatalf("%d records, over MaxUIRecords", n)
	}
}

// The bound of ui.md §15 holds with pictures too: 64 surfaces of
// MaxSurface each, each with MaxImages pictures of MaxSurfaceImageBytes
// together, go, and 64 others like them come. The diff is within
// MaxUIDiff (roundTrip), and the client applies it.
func TestADiffWithEverySurfaceAtItsPictureMaximumApplies(t *testing.T) {
	each := MaxSurfaceImageBytes / MaxImages
	var ids, comps []string
	for i := range MaxImages {
		id := string(rune('a' + i))
		ids = append(ids, id)
		b := picture(t, "image/png", 1, 1, each)
		b[len(b)-1] = byte(i) // four pictures, not one four times
		comps = append(comps, imageOf(id, dataURL("image/png", b)))
	}
	line := dataLine(`{}`, append([]string{column("root", ids...)}, comps...)...)
	var olds, news []*Surface
	for i := range uint64(MaxSurfaces) {
		olds = append(olds, filled(t, surfaceOf(t, 1<<63+i, line), MaxSurface, 'o'))
		news = append(news, filled(t, surfaceOf(t, 1<<63+MaxSurfaces+i, line), MaxSurface, 'n'))
	}
	if s := news[0]; s.Size() != MaxSurface || s.ImageSize() != MaxSurfaceImageBytes {
		t.Fatalf("a surface of Size %d and ImageSize %d", s.Size(), s.ImageSize())
	}
	d := roundTrip(t, surfacesOf(t, olds...), surfacesOf(t, news...))
	t.Logf("the worst diff with pictures is %d bytes of MaxUIDiff = %d", len(d), MaxUIDiff)
}

// encodeRecords is a diff of the given record bodies, each with its kind.
func encodeRecords(recs ...[]byte) []byte {
	b := tlv.AppendUvarint(nil, uint64(len(recs)))
	for _, r := range recs {
		b = append(b, r...)
	}
	return b
}

func createRecord(s *Surface) []byte {
	return tlv.AppendKindRecord(nil, recCreate, s.AppendCreate(nil))
}

// mustNotChange applies diff to st, wants a refusal that matches want (if
// not nil), and holds st to what it was.
func mustNotChange(t *testing.T, st *Surfaces, diff []byte, want error) {
	t.Helper()
	before := st.Clone()
	err := st.Apply(diff)
	if err == nil {
		t.Fatal("Apply took the diff")
	}
	if want != nil && !errors.Is(err, want) {
		t.Fatalf("Apply: %v, want %v", err, want)
	}
	if !reflect.DeepEqual(st, before) {
		t.Fatal("a refused diff changed the UI state")
	}
}

// No document from the far side can shape, hide or hold a frame, or show
// the terminal: a Terminal or a Surfaces component in any catalog 1 record
// from the wire refuses the diff [G20 (1)] (ui.md §4.4).
func TestATerminalOrSurfacesFromTheWireIsRefused(t *testing.T) {
	ok := surfaceOf(t, 1, dataLine(`{}`, column("root", "x"), text("x")))
	for _, local := range []*Component{
		{ID: "x", Type: 6},
		{ID: "x", Type: 7, Props: []Prop{{Index: 1, Text: ""}}},
	} {
		bad := *ok
		bad.Components = maps.Clone(ok.Components)
		bad.Components["x"] = local
		t.Run(local.Def().Name+" in a create", func(t *testing.T) {
			mustNotChange(t, surfacesOf(t, ok), encodeRecords(createRecord(&bad)), errLocalOnly)
		})
		t.Run(local.Def().Name+" in an update", func(t *testing.T) {
			rec := tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, 1, []*Component{local}))
			mustNotChange(t, surfacesOf(t, ok), encodeRecords(rec), errLocalOnly)
		})
		t.Run(local.Def().Name+" in an unreadable catalog 1 surface", func(t *testing.T) {
			// A later component type makes the surface unreadable, but
			// under catalog 1 the other components are still read, so
			// the Terminal or the Surfaces still refuses (ui.md §4.2).
			later := &Component{ID: "w", Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue("x")}}}}
			unread := bad
			unread.Components = maps.Clone(bad.Components)
			unread.Components["w"] = later
			body := unread.AppendCreate(nil)
			j := bytes.Index(body, appendComponent(nil, later))
			// The type code follows the critical length and the id "w".
			body[j+1+2] = 99
			b := tlv.AppendKindRecord(nil, recCreate, body)
			mustNotChange(t, surfacesOf(t, ok), encodeRecords(b), errLocalOnly)
		})
	}
}

func TestARefusedDiffChangesNoState(t *testing.T) {
	s := surfaceOf(t, 1, dataLine(`{"a":"x"}`, column("root", "t"), text("t")))
	st := surfacesOf(t, s)
	data := func(seq uint64, path string, v Value) []byte {
		p, err := ParsePointer(path)
		if err != nil {
			t.Fatal(err)
		}
		return tlv.AppendKindRecord(nil, recData, appendData(nil, seq, p, v))
	}
	var many [][]byte
	for i := range uint64(MaxSurfaces) {
		many = append(many, createRecord(surfaceOf(t, 100+i, dataLine(`{}`, text("root")))))
	}
	long := StringValue(strings.Repeat("y", tlv.MaxString))
	var grow [][]byte
	for i := range 5 {
		grow = append(grow, data(1, fmt.Sprintf("/g%d", i), long))
	}
	for name, diff := range map[string][]byte{
		"an update to no surface":                   encodeRecords(tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, 9, []*Component{s.Components["t"]}))),
		"data to no surface":                        encodeRecords(data(9, "/a", NullValue())),
		"a delete of no surface":                    encodeRecords(tlv.AppendKindRecord(nil, recDelete, []byte{9})),
		"more than 64 surfaces":                     encodeRecords(many...),
		"a surface over MaxSurface by data records": encodeRecords(grow...),
		"a path through a string":                   encodeRecords(data(1, "/a/b", NullValue())),
		"a component that breaks the tree":          encodeRecords(tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, 1, []*Component{{ID: "u", Type: 1, Props: []Prop{{Index: 1, Children: Children{IDs: []string{"t"}}}}}}))),
		"a good record, then a bad one":             encodeRecords(data(1, "/a", NullValue()), tlv.AppendKindRecord(nil, 0x05, nil)),
		"a count with no records":                   {0x02, recDelete, 1, 1},
		"bytes after the last record":               append(encodeRecords(data(1, "/a", NullValue())), 0),
		"an update with no components":              encodeRecords(tlv.AppendKindRecord(nil, recUpdate, []byte{1, 0})),
		"the empty path":                            encodeRecords(tlv.AppendKindRecord(nil, recData, append([]byte{1, 0}, tlv.AppendValue(nil, ObjectOf())...))),
	} {
		t.Run(name, func(t *testing.T) { mustNotChange(t, st, diff, tlv.ErrMalformed) })
	}
}

// A part that a later release adds is skipped, and changes nothing (ui.md
// §4.2): a record's tail, an optional prop or a flag bit that this build
// does not know, an unknown enum value, a key name that this build does
// not name, and a record kind with bit 7.
func TestAPartOfALaterReleaseChangesNothing(t *testing.T) {
	s := surfaceOf(t, 1, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"components":[`+
		`{"id":"root","component":"Text","text":"x","variant":"title"}],`+
		`"metadata":{"extensions":{"mosey_keys":{"Ctrl+A":{"event":{"name":"a"}}}}}}}`)
	want := surfacesOf(t, s)
	body := s.AppendCreate(nil)
	withTail := append(bytes.Clone(body), 0xde, 0xad)

	// The flags byte follows the seq, the catalog and the hop chain.
	flagsAt := 2 + len(hop.Append(nil, testHops))
	withFlag := bytes.Clone(body)
	withFlag[flagsAt] |= 0x80

	plain := *s
	plain.Components = map[string]*Component{"root": {ID: "root", Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue("x")}}}}}
	// variant (index 2) as an unknown enum value, and an unknown optional
	// prop of index 9, after the Text's critical section.
	comp := appendComponent(nil, plain.Components["root"])
	comp = append(comp, 2, 1, 7, 9, 2, 0xaa, 0xbb)
	plainBody := plain.AppendCreate(nil)
	compBody := bytes.Replace(plainBody, tlv.AppendBytes(nil, appendComponent(nil, plain.Components["root"])), tlv.AppendBytes(nil, comp), 1)

	// A key binding of a key that this build does not name, before the
	// one it knows: the binding is dropped.
	keysPlain := *s
	keysPlain.Keys = append([]KeyBinding{{Key: "Ctrl+0F13", Action: Action{Name: "b"}}}, s.Keys...)
	keysBody := keysPlain.AppendCreate(nil)

	for name, c := range map[string]struct {
		diff []byte
		want *Surfaces
	}{
		"a tail on a create":       {encodeRecords(tlv.AppendKindRecord(nil, recCreate, withTail)), want},
		"an unknown flag bit":      {encodeRecords(tlv.AppendKindRecord(nil, recCreate, withFlag)), want},
		"an ignorable record":      {encodeRecords(tlv.AppendKindRecord(nil, 0x80, []byte{1, 2}), createRecord(s)), want},
		"an unknown optional prop": {encodeRecords(tlv.AppendKindRecord(nil, recCreate, compBody)), surfacesOf(t, &plain)},
		"a key that is not named":  {encodeRecords(tlv.AppendKindRecord(nil, recCreate, keysBody)), want},
		"a tail on a delete":       {encodeRecords(createRecord(s), tlv.AppendKindRecord(nil, recDelete, []byte{1, 0xff})), NewSurfaces()},
	} {
		t.Run(name, func(t *testing.T) {
			if bytes.Equal(c.diff, encodeRecords(createRecord(s))) {
				t.Fatal("the test diff has no part of a later release")
			}
			got := NewSurfaces()
			if err := got.Apply(c.diff); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if !got.Equal(c.want) {
				t.Fatal("a part of a later release changed the state")
			}
			var dec decoder
			if _, err := dec.decodeDiff(c.diff); err != nil || !dec.lossy {
				t.Fatalf("the decoder did not see the later part: %v", err)
			}
		})
	}
}

// An unknown critical part refuses only its surface's record: the client
// holds the surface as unreadable, with its seq, the hops before the first
// one it could not read (and whether a hop stopped it), and its group,
// and the rest of the diff applies
// (ui.md §4.2, versioning.md §8.2 rule 6).
func TestAnUnknownCriticalPartMakesOnlyItsSurfaceUnreadable(t *testing.T) {
	s := surfaceOf(t, 1, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"components":[`+text("root")+`],`+
		`"metadata":{"extensions":{"mosey_group":"g"}}}}`)
	s.Hops = hop.Chain{{Role: hop.Host, Name: "a"}, {Role: hop.Container, Name: "c"}}
	other := surfaceOf(t, 2, dataLine(`{}`, text("root")))

	laterCatalog := s.AppendCreate(nil)
	laterCatalog[1] = 2

	laterRole := s.AppendCreate(nil)
	i := bytes.Index(laterRole, []byte{byte(hop.Container), 0, 1, 'c'})
	laterRole[i] = 9

	laterType := *s
	laterType.Components = map[string]*Component{"root": {ID: "root", Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue("x")}}}}}
	body := laterType.AppendCreate(nil)
	j := bytes.Index(body, appendComponent(nil, laterType.Components["root"]))
	// The type code follows the critical length and the id "root".
	body[j+1+5] = 99

	laterProp := *s
	laterProp.Components = map[string]*Component{"root": {ID: "root", Type: 5, Props: []Prop{{Index: 1, Children: Children{}}}}}
	lp := laterProp.AppendCreate(nil)
	old := appendComponent(nil, laterProp.Components["root"])
	crit := append(tlv.AppendStr(nil, "root"), 5)
	crit = append(crit, 1, 2, childrenIDs, 0) // children: no ids
	crit = append(crit, 7, 1, 0)              // a critical prop of a later release
	lp = bytes.Replace(lp, tlv.AppendBytes(nil, old), tlv.AppendBytes(nil, tlv.AppendCritical(nil, crit)), 1)

	// Another catalog's components are framed, not checked against
	// catalog 1: here a Text with no text.
	otherProps := *s
	otherProps.Components = map[string]*Component{"root": {ID: "root", Type: 3}}
	op := otherProps.AppendCreate(nil)
	op[1] = 2

	// A type code means something only inside its own catalog (ui.md
	// §4.2, Dan 2026-12-12): in another catalog, 6 and 7 are not
	// Terminal and Surfaces, and they refuse nothing.
	otherCodes := func(c *Component) []byte {
		x := *s
		x.Components = map[string]*Component{"root": c}
		b := x.AppendCreate(nil)
		b[1] = 2
		return b
	}

	for name, c := range map[string]struct {
		body       []byte
		hops       hop.Chain
		unknownHop bool
	}{
		"a later catalog":          {laterCatalog, s.Hops, false},
		"another catalog's props":  {op, s.Hops, false},
		"another catalog's code 6": {otherCodes(&Component{ID: "root", Type: 6}), s.Hops, false},
		"another catalog's code 7": {otherCodes(&Component{ID: "root", Type: 7, Props: []Prop{{Index: 1, Text: ""}}}), s.Hops, false},
		"a later hop role":         {laterRole, s.Hops[:1], true},
		"a later hop role and catalog": {func() []byte {
			b := bytes.Clone(laterRole)
			b[1] = 2
			return b
		}(), s.Hops[:1], true},
		"a later component":     {body, s.Hops, false},
		"a later critical prop": {lp, s.Hops, false},
	} {
		t.Run(name, func(t *testing.T) {
			st := NewSurfaces()
			if err := st.Apply(encodeRecords(tlv.AppendKindRecord(nil, recCreate, c.body), createRecord(other))); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			got, ok := st.Get(1)
			want := &Surface{Seq: 1, Hops: c.hops, UnknownHop: c.unknownHop, Group: "g", Unreadable: true}
			if !ok || !got.Equal(want) {
				t.Fatalf("surface 1 is %+v, want %+v", got, want)
			}
			if o, ok := st.Get(2); !ok || !o.Equal(other) {
				t.Fatal("the other surface did not apply")
			}
			// Other records for it are skipped; a delete removes it; a
			// create replaces it.
			upd := tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, 1, []*Component{other.Components["root"]}))
			if err := st.Apply(encodeRecords(upd)); err != nil {
				t.Fatalf("an update to an unreadable surface: %v", err)
			}
			if got, _ := st.Get(1); !got.Equal(want) {
				t.Fatal("an update changed an unreadable surface")
			}
			if err := st.Apply(encodeRecords(createRecord(s))); err != nil {
				t.Fatal(err)
			}
			if got, _ := st.Get(1); !got.Equal(s) {
				t.Fatal("a create did not replace the unreadable surface")
			}
		})
	}
}

// --- A seeded generator of UI states, for the round trip ---

// genKeys has keys whose paths pass MaxPath: one alone, two nested, and
// one through its escapes (ui.md §4.4).
var genKeys = []string{"a", "b", "c", "", "@x", "~/", "k1",
	strings.Repeat("L", 260), strings.Repeat("M", 130), strings.Repeat("~", 90)}

func genValue(r *rand.Rand, depth int) Value {
	switch k := r.IntN(8); {
	case k == 0:
		return NullValue()
	case k == 1:
		return BoolValue(r.IntN(2) == 0)
	case k == 2:
		return NumberValue(float64(r.IntN(2000) - 1000))
	case k == 3:
		return NumberValue(r.NormFloat64())
	case k == 4 || depth > 3:
		return StringValue(strings.Repeat("s", r.IntN(5)))
	case k == 5:
		var a []Value
		for range r.IntN(4) {
			a = append(a, genValue(r, depth+1))
		}
		return ArrayOf(a...)
	default:
		return genObject(r, depth)
	}
}

func genObject(r *rand.Rand, depth int) Value {
	o := map[string]Value{}
	for range r.IntN(5) {
		o[genKeys[r.IntN(len(genKeys))]] = genValue(r, depth+1)
	}
	var ms []Member
	for k, v := range o {
		ms = append(ms, M(k, v))
	}
	return ObjectOf(ms...)
}

func genText(r *rand.Rand, id string) *Component {
	c := &Component{ID: id, Type: 3, Props: []Prop{{Index: 1, Dyn: Dyn{Lit: StringValue(strings.Repeat("t", r.IntN(4)))}}}}
	if r.IntN(2) == 0 {
		c.Props[0].Dyn = Dyn{Bound: true, Path: "/" + genKeys[r.IntN(3)]}
	}
	if r.IntN(2) == 0 {
		c.Props = append(c.Props, Prop{Index: 2, Text: []string{"body", "caption", "title"}[r.IntN(3)]})
	}
	return c
}

func genSurface(r *rand.Rand, seq uint64) *Surface {
	s := &Surface{Seq: seq, Hops: testHops, Components: map[string]*Component{}, Data: genObject(r, 0)}
	var kids []string
	for i := range r.IntN(4) {
		id := fmt.Sprintf("t%d", i)
		kids = append(kids, id)
		s.Components[id] = genText(r, id)
	}
	if r.IntN(2) == 0 {
		kids = append(kids, "b")
		s.Components["b"] = &Component{ID: "b", Type: 4, Props: []Prop{
			{Index: 1, Text: "bl"},
			{Index: 2, Action: Action{Name: "go", Context: []ContextEntry{{Key: "id", Value: Dyn{Bound: true, Path: "id"}}}}}}}
		s.Components["bl"] = genText(r, "bl")
	}
	if r.IntN(3) == 0 {
		// A TextField (ui.md §7): its label, its bound value and a
		// variant.
		kids = append(kids, "tf")
		s.Components["tf"] = &Component{ID: "tf", Type: 8, Props: []Prop{
			{Index: 1, Dyn: Dyn{Lit: StringValue("Password")}},
			{Index: 2, Dyn: Dyn{Bound: true, Path: "/pass"}},
			{Index: 3, Text: "obscured"}}}
	}
	s.Components["root"] = &Component{ID: "root", Type: 1, Props: []Prop{{Index: 1, Children: Children{IDs: kids}}}}
	return s
}

// mutate is s with one random change, or s itself.
func mutate(r *rand.Rand, s *Surface) *Surface {
	n := *s
	switch r.IntN(9) {
	case 0, 1:
		// A change at a random path, which Set makes as A2UI does.
		p := Pointer{genKeys[r.IntN(len(genKeys))]}
		if r.IntN(2) == 0 {
			p = append(p, genKeys[r.IntN(len(genKeys))])
		}
		if p[0] == "" {
			return s
		}
		if d, err := Set(s.Data, p, genValue(r, 2)); err == nil && d.Kind == Object {
			n.Data = d
			n.Writes = countWrite(s, p)
		}
	case 2:
		n.Data = genObject(r, 0)
		n.Writes = countWrite(s, Pointer{})
	case 3:
		n.Components = maps.Clone(s.Components)
		for id, c := range n.Components {
			if c.Type == 3 {
				n.Components[id] = genText(r, id)
				break
			}
		}
	case 4:
		// A component comes, or one goes.
		g := genSurface(r, s.Seq)
		n.Components = g.Components
	case 5:
		n.Group = []string{"", "machines", "sessions"}[r.IntN(3)]
	case 6:
		n.Label = []string{"", "label"}[r.IntN(2)]
		n.FrameOff = r.IntN(2) == 0
		n.SendDataModel = r.IntN(2) == 0
	case 7:
		n.Keys = []KeyBinding{{Key: "Ctrl+Shift+N", Action: Action{Name: "n"}}}
	default:
		return s
	}
	if p, gone := n.fieldsGone(s); gone {
		n.Writes = s.Writes.With(p)
	}
	return &n
}

// countWrite is the write counts of s after a write at p, as proto counts
// them (ui.md §4.1): one more when p reaches a TextField's path.
func countWrite(s *Surface, p Pointer) Writes {
	if s.Covers(p) {
		return s.Writes.With(p)
	}
	return s.Writes
}

// genStep is a random next version of st.
func genStep(t testing.TB, r *rand.Rand, st *Surfaces, next *uint64) *Surfaces {
	t.Helper()
	out := st.Clone()
	for s := range st.All() {
		switch r.IntN(6) {
		case 0:
			out = out.Without(s.Seq)
		case 1, 2:
			var err error
			if out, err = out.With(mutate(r, s)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range r.IntN(3) {
		if out.Len() >= MaxSurfaces {
			break
		}
		*next++
		var err error
		if out, err = out.With(genSurface(r, *next)); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// Over many random versions, each diff, from any earlier version as SSP
// diffs from the acknowledged one, applies to the state that it was made
// towards (ui.md §4.4, ssp.md §1).
func TestARandomStateRoundTripsThroughItsDiff(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var next uint64
	for range 200 {
		versions := []*Surfaces{NewSurfaces()}
		for range 12 {
			versions = append(versions, genStep(t, r, versions[len(versions)-1], &next))
		}
		for i, from := range versions {
			for _, to := range versions[i:] {
				roundTrip(t, from, to)
			}
		}
	}
}

// --- Fuzz targets ---

// fuzzState is a UI state for the fuzz targets to apply diffs to.
func fuzzState(t testing.TB) *Surfaces {
	r := rand.New(rand.NewPCG(3, 4))
	var next uint64
	st := NewSurfaces()
	for range 3 {
		st = genStep(t, r, st, &next)
	}
	// A surface with a longText field, so that a data record of the
	// fuzzer can set a long value where one may stand (ui.md §7).
	st, err := st.With(surfaceOf(t, notesSeq, notes(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// notesSeq is the seq of fuzzState's surface with a longText field.
const notesSeq = 900

// longSeeds are diffs at the edges of tlv.MaxLongText and tlv.MaxString
// on fuzzState's surface with a longText field (ui.md §7, §15): a data
// record of MaxLongText and of MaxLongText+1 bytes at the field, one of
// MaxString+1 at the one-line field, and a create record of each.
func longSeeds(t testing.TB) [][]byte {
	data := func(path string, n int) []byte {
		p, err := ParsePointer(path)
		if err != nil {
			t.Fatal(err)
		}
		return encodeRecords(tlv.AppendKindRecord(nil, recData, appendData(nil, notesSeq, p, StringValue(strings.Repeat("x", n)))))
	}
	create := func(path string, n int) []byte {
		s := surfaceOf(t, notesSeq, notes(`{}`))
		s.Data = ObjectOf(M(path, StringValue(strings.Repeat("x", n))))
		return encodeRecords(createRecord(s))
	}
	return [][]byte{
		data("/notes", tlv.MaxLongText), data("/notes", tlv.MaxLongText+1), data("/name", tlv.MaxString+1),
		create("notes", tlv.MaxLongText), create("notes", tlv.MaxLongText+1), create("name", tlv.MaxString+1),
	}
}

// fuzzSeeds are diffs that the generator makes, as the fuzzer's start.
func fuzzSeeds(f *testing.F) {
	r := rand.New(rand.NewPCG(5, 6))
	var next uint64
	a := fuzzState(f)
	next = 1000
	for range 20 {
		b := genStep(f, r, a, &next)
		f.Add(b.Diff(a))
		f.Add(b.Diff(NewSurfaces()))
		a = b
	}
	f.Add([]byte{})
	f.Add([]byte{0})
	// The kinds that only the tests' Probe has yet (export_test.go).
	for _, members := range probeSeeds {
		f.Add(surfacesOf(f, surfaceOf(f, 1, probeLine(members))).Diff(NewSurfaces()))
	}
	for _, d := range longSeeds(f) {
		f.Add(d)
	}
	// B36: a TextField's placeholder, @accessibility of each member, a
	// dropped @metadata, and an event's userMessage, a literal and a call.
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"h":"hint","l":"Name","n":3}`, column("root", "f", "b"),
		`{"id":"f","component":"TextField","label":"Name","value":{"@path":"/v"},"placeholder":{"@path":"/h"},`+
			`"@accessibility":{"label":{"@path":"/l"},"description":"Your name","live":"assertive","hidden":false},"@metadata":{"extensions":{"x":1}}}`,
		`{"id":"b","component":"Button","child":"bl","action":{"event":{"name":"go","userMessage":{"@call":"formatString","args":{"value":"Sent ${/n}"}},"context":{"v":{"@path":"/v"}}}},`+
			`"@accessibility":{"hidden":{"@path":"/hidden"}}}`, text("bl")))).Diff(NewSurfaces()))
	f.Add(surfacesOf(f, surfaceOf(f, 1, create(column("root", "b"),
		`{"id":"b","component":"Button","child":"bl","action":{"event":{"name":"go","userMessage":"went"}},"@accessibility":{}}`, text("bl")))).Diff(NewSurfaces()))
	// B36: the smoke's Button, a userMessage that binds a path and no
	// context, as a create and as an update of a surface that was there.
	// The userMessage is a record of its own (UserMessageIndex); the
	// form before that fix put it after the context, as bytes that an
	// older client found malformed.
	smoke := surfaceOf(f, 1, create(column("root", "go"),
		`{"id":"go","component":"Button","child":"gol","action":{"event":{"name":"b36","userMessage":{"@path":"/said"}}}}`, text("gol")))
	f.Add(surfacesOf(f, smoke).Diff(NewSurfaces()))
	f.Add(surfacesOf(f, smoke).Diff(surfacesOf(f, surfaceOf(f, 1, create(column("root", "gol"), text("gol"))))))
	// The same create in the form of commit 3dbe647, which put the
	// userMessage in the action prop after the context. An older client
	// refused it as malformed; this build refuses it too, because the
	// action prop ends after its context.
	f.Add(fromHex(f, "010148010101050100016100000000000700031a1902676f04010403676f6c020d03623336000101052f736169640c0b03676f6c030104000501780e0d04726f6f74010105000102676f00"))
	// B36: ids of any text without a control character.
	f.Add(surfacesOf(f, surfaceOf(f, 1, create(`{"id":"root","component":"Column","children":["send.form-1","é 名前"]}`,
		`{"id":"send.form-1","component":"Button","child":"a/b \"q\"","action":{"event":{"name":"send it.now"}}}`,
		`{"id":"a/b \"q\"","component":"Text","text":"Go"}`, `{"id":"é 名前","component":"Text","text":"x"}`))).Diff(NewSurfaces()))
	// CheckBoxes with a bound value, a literal one, a call and checks
	// (stage 3 step 6).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"a":true,"rows":[{"on":false}]}`, column("root", "a", "b", "l"),
		checkBox("a", `"I agree"`, `{"@path":"/a"}`),
		`{"id":"b","component":"CheckBox","label":{"@path":"/a"},"value":false,"@checks":[{"condition":{"@path":"/a"}}]}`,
		`{"id":"l","component":"List","children":{"componentId":"r","path":"/rows"}}`, checkBox("r", `"row"`, `{"@path":"on"}`)))).Diff(NewSurfaces()))
	// DateTimeInputs: a bound date and time with a zone, bound and
	// literal bounds, a time alone and a value that is no date (stage 3
	// step 12).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"w":"2026-12-29T14:30:00Z","m":"x"}`, column("root", "a", "b", "c"),
		dateTime("a", `"label":"When","value":{"@path":"/w"},"enableDate":true,"enableTime":true,"min":"2026-01-01","max":{"@path":"/m"},"@checks":[{"condition":{"@path":"/ok"}}]`),
		dateTime("b", `"value":"09:30","enableTime":true,"min":"09:00:00+01:00"`),
		dateTime("c", `"value":"soon"`)))).Diff(NewSurfaces()))
	// ColorPickers: bound to a colour and to a value that is none, a
	// literal in upper case, and in a tab (stage 3 step 14).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"c":"#5fe3b8","x":"red"}`, column("root", "a", "b", "t"),
		colorPicker("a", `"label":"Accent","value":{"@path":"/c"}`), colorPicker("b", `"value":"#ABCDEF"`),
		`{"id":"t","component":"Tabs","tabs":[{"title":"A","child":"ta"}]}`,
		colorPicker("ta", `"value":{"@path":"/x"},"label":{"@path":"/c"}`)))).Diff(NewSurfaces()))
	// FileChoosers: bound, multiple, a bound directory in save mode, a
	// directory one, and one in a Modal (stage 3 step 15).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"f":["/home/a.txt"],"d":"/srv/"}`, column("root", "a", "b", "c", "m"),
		fileChooser("a", chooserMembers+`,"value":{"@path":"/f"},"multiple":true`),
		fileChooser("b", `"directory":{"@path":"/d"},"entries":[{"label":{"@path":"/d"},"value":"/srv/x"}],"action":{"event":{"name":"s"}},"mode":"save","value":["/srv/x"]`),
		fileChooser("c", `"directory":"/","entries":[{"label":"etc","value":"/etc/"}],"action":{"event":{"name":"d"}},"mode":"directory"`),
		`{"id":"m","component":"Modal","trigger":"mt","content":"ma"}`, `{"id":"mt","component":"Text","text":"open"}`,
		fileChooser("ma", chooserMembers+`,"value":{"@path":"/f"}`)))).Diff(NewSurfaces()))
	// ProgressBars: bound, indeterminate, a literal value outside 0 to 1
	// and one with no property (stage 3 step 13).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"p":0.4}`, column("root", "a", "b", "c", "d"),
		progressBar("a", `"value":{"@path":"/p"}`), progressBar("b", `"variant":"indeterminate"`),
		progressBar("c", `"value":-3`), progressBar("d", "")))).Diff(NewSurfaces()))
	// Sliders with a bound value, steps, a negative min, a literal value
	// outside the range and checks (stage 3 step 7).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"v":3}`, column("root", "a", "b"),
		slider("a", `"label":"Volume","value":{"@path":"/v"},"min":-1.5,"max":10,"steps":4,"@checks":[{"condition":{"@path":"/ok"}}]`),
		slider("b", `"value":20,"max":1e300`)))).Diff(NewSurfaces()))
	// ChoicePickers: bound and literal values, a bound label, each enum
	// and filterable (stage 3 step 8).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"c":["r"],"l":"Green"}`, column("root", "a", "b"),
		picker("a", `"label":"Colour","options":[{"label":"Red","value":"r"},{"label":{"@path":"/l"},"value":"g"}],`+
			`"value":{"@path":"/c"},"variant":"multipleSelection","displayStyle":"chips","filterable":true,"@checks":[{"condition":{"@path":"/ok"}}]`),
		picker("b", `"options":[{"label":"x","value":"x"}],"value":["x"]`)))).Diff(NewSurfaces()))
	// Tabs: literal, bound and called titles (stage 3 step 9).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"t":"Sound"}`,
		tabsOf("root", `"tabs":[{"title":"General","child":"a"},{"title":{"@path":"/t"},"child":"b"},`+
			`{"title":{"@call":"formatString","args":{"value":"x"}},"child":"c"}],"weight":1`),
		text("a"), column("b", "d"), text("c"), text("d")))).Diff(NewSurfaces()))
	// A number field and a longText field (stage 3 step 11).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"n":"2","t":"a\nb"}`, column("root", "n", "t"),
		variantField("n", "/n", "number"), variantField("t", "/t", "longText")))).Diff(NewSurfaces()))
	// Modals: a Button trigger, and a Modal in another's content
	// (stage 3 step 10).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{}`, column("root", "m"),
		modalOf("m", `"trigger":"b","content":"c","weight":1`), openButton("b", "bt"), text("bt"),
		column("c", "n"), modalOf("n", `"trigger":"t","content":"u"`), text("t"), text("u")))).Diff(NewSurfaces()))
	// Each form of an Icon's name (stage 3 step 4).
	f.Add(surfacesOf(f, surfaceOf(f, 1, dataLine(`{"i":"star","p":"M0 0h24v24z"}`, column("root", "a", "b", "c", "d"),
		icon("a", `"warning"`), icon("b", `{"@path":"/i"}`), icon("c", `{"svgPath":"M12 2a10 10 0 1 0 .001 0z"}`),
		icon("d", `{"svgPath":{"@path":"/p"}}`)))).Diff(NewSurfaces()))
	// Actions in the functionCall form: openUrl with a literal url, a
	// bound one and a made one, a call that gives a value, and a key
	// (stage 3 step 18).
	f.Add(surfacesOf(f, surfaceOf(f, 1, `{"version":"1.0","createSurface":{"surfaceId":"s",`+catalog+`,"components":[`+
		column("root", "a", "b", "c", "d")+`,`+callButton("a", "al", openLiteral)+`,`+text("al")+`,`+
		callButton("b", "bl", openBound)+`,`+text("bl")+`,`+callButton("c", "cl", openMade)+`,`+text("cl")+`,`+
		callButton("d", "dl", required)+`,`+text("dl")+
		`],"dataModel":{"url":"https://example.com/a","id":"p1"},"metadata":{"extensions":{"mosey_keys":{"Ctrl+O":{"functionCall":`+openBound+`}}}}}}`)).Diff(NewSurfaces()))
	// A PNG and a JPEG (stage 3 step 5).
	f.Add(surfacesOf(f, surfaceOf(f, 1, create(column("root", "a", "b"),
		imageOf("a", dataURL("image/png", picture(f, "image/png", 2, 1, 0))),
		imageOf("b", dataURL("image/jpeg", picture(f, "image/jpeg", 1, 2, 0)))))).Diff(NewSurfaces()))
}

// FuzzSurfacesApply holds the client's apply of a hostile diff (ui.md
// §4.4) to two rules: a refused diff changes no state, and an accepted one
// leaves a state within the bounds (MaxWrites write counts too), which the sender could make again,
// so that its own diff from the old state applies to give it.
func FuzzSurfacesApply(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, diff []byte) {
		st := fuzzState(t)
		before := st.Clone()
		if err := st.Apply(diff); err != nil {
			if !reflect.DeepEqual(st, before) {
				t.Fatal("a refused diff changed the UI state")
			}
			return
		}
		if st.Len() > MaxSurfaces {
			t.Fatalf("%d surfaces", st.Len())
		}
		readable := true
		for s := range st.All() {
			if s.Unreadable {
				readable = false
				continue
			}
			if err := s.checkTree(); err != nil {
				t.Fatalf("surface %d: %v", s.Seq, err)
			}
			if err := s.checkData(); err != nil {
				t.Fatalf("surface %d's data model: %v", s.Seq, err)
			}
			if err := s.Hops.Check(); err != nil {
				t.Fatalf("surface %d's hops: %v", s.Seq, err)
			}
			if len(s.Writes) > MaxWrites {
				t.Fatalf("surface %d has %d write counts", s.Seq, len(s.Writes))
			}
			if s.Size() > MaxSurface && wasChanged(before, s) {
				t.Fatalf("surface %d is %d bytes", s.Seq, s.Size())
			}
		}
		if readable {
			roundTrip(t, before, st)
		}
	})
}

// wasChanged says whether s is not in before as it is.
func wasChanged(before *Surfaces, s *Surface) bool {
	o, ok := before.Get(s.Seq)
	return !ok || !o.Equal(s)
}

// reencode is the diff of recs, without the parts that this build could
// not read: unreadable records are left out.
func reencode(recs []record) []byte {
	var out [][]byte
	for _, r := range recs {
		switch {
		case r.unreadable:
		case r.kind == recCreate:
			out = append(out, createRecord(r.surface))
		case r.kind == recUpdate:
			out = append(out, tlv.AppendKindRecord(nil, recUpdate, appendUpdate(nil, r.seq, r.components)))
		case r.kind == recData:
			out = append(out, tlv.AppendKindRecord(nil, recData, appendData(nil, r.seq, r.path, r.value)))
		case r.kind == recDelete:
			out = append(out, tlv.AppendKindRecord(nil, recDelete, tlv.AppendUvarint(nil, r.seq)))
		case r.kind == recWrites:
			out = append(out, tlv.AppendKindRecord(nil, recWrites, appendWrites(nil, r.seq, r.writes)))
		}
	}
	return encodeRecords(out...)
}

func recordsEqual(a, b []record) bool {
	a = slices.DeleteFunc(slices.Clone(a), func(r record) bool { return r.unreadable })
	return slices.EqualFunc(a, b, func(x, y record) bool {
		return x.kind == y.kind && x.seq == y.seq &&
			(x.surface == nil) == (y.surface == nil) && (x.surface == nil || x.surface.Equal(y.surface)) &&
			slices.EqualFunc(x.components, y.components, (*Component).Equal) &&
			slices.Equal(x.path, y.path) && x.value.Equal(y.value) && x.writes.Equal(y.writes)
	})
}

// FuzzDecode holds the reader of a UI diff to the element rule (ui.md
// §4.2, versioning.md §7): an accepted diff re-encodes, without its
// unknown parts, to bytes that parse back to the same records, and to the
// same bytes when it has no unknown part. Each readable surface that it
// accepts within MaxSurface agrees with the JSON checks: as a
// createSurface line, CheckJSONLine and NewSurface give the same surface
// when its data model keeps the rule of a long string (checkData), and
// refuse it when it does not, so the wire takes nothing that the socket
// could not give.
func FuzzDecode(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, diff []byte) {
		var d decoder
		recs, err := d.decodeDiff(diff)
		if err != nil {
			if !errors.Is(err, tlv.ErrMalformed) {
				t.Fatalf("a refusal %v that is not malformed", err)
			}
			return
		}
		b := reencode(recs)
		var d2 decoder
		again, err := d2.decodeDiff(b)
		if err != nil {
			t.Fatalf("the re-encoding is refused: %v\n%x\n%x", err, diff, b)
		}
		if d2.lossy || !recordsEqual(recs, again) {
			t.Fatalf("the re-encoding reads as other records\n%x\n%x", diff, b)
		}
		if !d.lossy && !bytes.Equal(b, diff) {
			t.Fatalf("a diff with no unknown part re-encodes to other bytes\n%x\n%x", diff, b)
		}
		for _, r := range recs {
			if r.kind == recCreate && !r.unreadable && r.surface.Size() <= MaxSurface {
				if r.surface.checkData() == nil {
					agreeWithJSON(t, r.surface)
				} else {
					refusedAsJSON(t, r.surface)
				}
			}
		}
	})
}

// createLine is s as a createSurface line.
func createLine(s *Surface) []byte {
	m := &Message{Kind: CreateSurface, SurfaceID: "s", SendDataModel: s.SendDataModel, Group: s.Group,
		Label: s.Label, Keys: s.Keys, FrameOff: s.FrameOff, Data: s.Data}
	for _, id := range slices.Sorted(maps.Keys(s.Components)) {
		m.Components = append(m.Components, *s.Components[id])
	}
	return m.AppendJSON(nil)
}

// refusedAsJSON holds s, read from the wire with a data model that
// breaks the rule of a long string, to a refusal of the JSON checks
// (ui.md §5.3, §7).
func refusedAsJSON(t *testing.T, s *Surface) {
	t.Helper()
	line := createLine(s)
	if m, err := CheckJSONLine(line, Remote); err == nil {
		if _, err := NewSurface(s.Seq, m); err == nil {
			t.Fatalf("the JSON checks take a long string that the wire's surface may not hold\n%s", line)
		}
	}
}

// agreeWithJSON holds s, read from the wire, to the JSON checks of a
// socket line (ui.md §5.3).
func agreeWithJSON(t *testing.T, s *Surface) {
	t.Helper()
	line := createLine(s)
	got, err := CheckJSONLine(line, Remote)
	if err != nil {
		t.Fatalf("the JSON checks refuse a surface that the wire takes: %v\n%s", err, line)
	}
	n, err := NewSurface(s.Seq, got)
	if err != nil {
		t.Fatalf("NewSurface refuses a surface that the wire takes: %v\n%s", err, line)
	}
	// The hops and the write counts are proto's, never the owner's (ui.md
	// §4.1).
	n.Hops, n.Writes = s.Hops, s.Writes
	if !n.Equal(s) {
		t.Fatalf("the JSON of a surface from the wire reads as another\n%s", line)
	}
}

// The server's UI state takes only what the client would take, so the
// server never sends a diff that ends the session (ui.md §4.4).
func TestTheSendersStateRefusesWhatTheClientWouldRefuse(t *testing.T) {
	ok := surfaceOf(t, 1, dataLine(`{}`, column("root", "x"), text("x")))
	with := func(f func(s *Surface)) *Surface {
		s := *ok
		s.Components = maps.Clone(ok.Components)
		f(&s)
		return &s
	}
	full := NewSurfaces()
	for i := range uint64(MaxSurfaces) {
		full = full.WithUnchecked(surfaceOf(t, 100+i, dataLine(`{}`, text("root"))))
	}
	for name, c := range map[string]struct {
		st *Surfaces
		s  *Surface
	}{
		"an unreadable surface": {NewSurfaces(), &Surface{Seq: 1, Hops: testHops, Unreadable: true}},
		"no hops":               {NewSurfaces(), with(func(s *Surface) { s.Hops = nil })},
		"a claim first":         {NewSurfaces(), with(func(s *Surface) { s.Hops = hop.Chain{{Role: hop.Host, Claim: true, Name: "a"}} })},
		"no data model":         {NewSurfaces(), with(func(s *Surface) { s.Data = NullValue() })},
		"a Terminal":            {NewSurfaces(), with(func(s *Surface) { s.Components["x"] = &Component{ID: "x", Type: 6} })},
		"a second parent": {NewSurfaces(), with(func(s *Surface) {
			s.Components["y"] = &Component{ID: "y", Type: 1, Props: []Prop{{Index: 1, Children: Children{IDs: []string{"x"}}}}}
		})},
		"a key outside the grammar": {NewSurfaces(), with(func(s *Surface) { s.Keys = []KeyBinding{{Key: "ctrl+a", Action: Action{Name: "a"}}} })},
		"over MaxSurface":           {NewSurfaces(), maxSurface(t, 1, MaxSurface+1, 'x')},
		"a 65th surface":            {full, ok},
	} {
		t.Run(name, func(t *testing.T) {
			before := c.st.Clone()
			if _, err := c.st.With(c.s); !errors.Is(err, errState) {
				t.Fatalf("With: %v, want a refusal", err)
			}
			if !reflect.DeepEqual(c.st, before) {
				t.Fatal("a refused With changed the state")
			}
		})
	}
	if _, err := full.With(surfaceOf(t, 100, dataLine(`{}`, text("root")))); err != nil {
		t.Fatalf("a full state refused a surface in place of one of its own: %v", err)
	}
}

// fromHex is the bytes of a seed written in hex.
func fromHex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
