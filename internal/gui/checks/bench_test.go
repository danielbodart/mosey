package checks

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
	"github.com/danielbodart/mosey/internal/userenv"
)

// BenchmarkTheWorstWork is one Env's worst case: regex matches of a
// pattern near a2regex.MaxSize against a value of 4096 code points, as
// many as MaxWork allows. MaxWork is set from it (eval.go).
func BenchmarkTheWorstWork(b *testing.B) {
	items := make([]a2ui.Value, 4)
	for i := range items {
		items[i] = a2ui.StringValue(strings.Repeat("a", 1023))
	}
	data := a2ui.ObjectOf(a2ui.M("v", a2ui.ArrayOf(items...)))
	c := &a2ui.Call{Fn: 2, Args: []a2ui.Arg{
		{Index: 1, Value: a2ui.Dyn{Bound: true, Path: "/v"}},
		{Index: 2, Value: a2ui.Dyn{Lit: a2ui.StringValue("(?:a|b){300}c")}},
	}}
	cache := NewCache()
	for b.Loop() {
		e := NewEnv(data, cache, userenv.Locale{})
		for {
			if _, err := e.Call(c, Root); err != nil {
				break
			}
		}
	}
}
