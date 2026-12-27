package a2ui

import (
	"fmt"
	"strconv"

	"github.com/danielbodart/mosey/internal/ui/tlv"
)

// The value of a longText TextField may be longer than any other string
// (ui.md §7, §15): up to tlv.MaxLongText bytes, where every other string
// stays within tlv.MaxString [D: Dan, 2026-12-27]. A value does not say
// where it is bound, so the readers of a value (tlv.Reader.LongValue,
// the JSON checks) take a string of up to MaxLongText in a data model,
// and the surface holds each string that is longer than MaxString to the
// path of a longText field.

// checkData holds the data model of s to the value rules of ui.md §4.2:
// an object within the bounds, and a string over tlv.MaxString only at
// the path that the value of a longText TextField binds, as the
// renderer resolves it (fields). In a template the field's row step
// stands for each row, so the field of every row may hold one. A field
// that the tree does not show from its root is not one: a long string
// needs a field that the user sees.
//
// So an owner sends the longText field before the long value, and takes
// the long value away before the field. proto and the client check every
// surface that changes with it (NewSurface, Surface.Apply,
// Surfaces.With, Surfaces.Apply), so a long string never stands at
// another path.
func (s *Surface) checkData() error {
	if s.Data.Kind != Object {
		return fmt.Errorf("%w: the data model is not an object", errModel)
	}
	if s.Data.Check() == nil {
		return nil
	}
	if err := s.Data.CheckLong(); err != nil {
		return fmt.Errorf("%w: the data model: %w", errModel, err)
	}
	if err := checkLongIn(nil, s.Data, s.longPaths()); err != nil {
		return fmt.Errorf("%w: the data model: %w", errModel, err)
	}
	return nil
}

// longPaths are the fieldPaths of the longText fields of s.
func (s *Surface) longPaths() []fieldPath {
	var out []fieldPath
	for _, f := range s.fields() {
		if f.long {
			out = append(out, f.path)
		}
	}
	return out
}

// HasLongText says whether the tree of s shows a longText TextField.
func (s *Surface) HasLongText() bool { return len(s.longPaths()) > 0 }

// checkLongIn refuses a string over tlv.MaxString in v, the value at
// base, unless its path is one of long exactly. v has passed CheckLong.
func checkLongIn(base Pointer, v Value, long []fieldPath) error {
	path := append(Pointer(nil), base...)
	var walk func(v Value) error
	walk = func(v Value) error {
		switch v.Kind {
		case String:
			if len(v.S) > tlv.MaxString && !longAt(long, path) {
				return fmt.Errorf("%w: a string of %d bytes, over %d, at %s, which no longText field binds",
					errValue, len(v.S), tlv.MaxString, Pointer(path).String())
			}
		case Array:
			for i, e := range v.A {
				path = append(path, strconv.Itoa(i))
				if err := walk(e); err != nil {
					return err
				}
				path = path[:len(path)-1]
			}
		case Object:
			for _, m := range v.O {
				path = append(path, m.K)
				if err := walk(m.V); err != nil {
					return err
				}
				path = path[:len(path)-1]
			}
		}
		return nil
	}
	return walk(v)
}

// longAt says whether p is the path of one of long: the same length, and
// each step the same token, or a row step, which stands for any row.
func longAt(long []fieldPath, p Pointer) bool {
	for _, f := range long {
		if len(f) == len(p) && f.covers(p) {
			return true
		}
	}
	return false
}
