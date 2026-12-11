package sim

import (
	"slices"
	"time"
)

// summary is the percentiles of a pool of latencies, by nearest rank, as
// S5 pooled its seeds (S5 FINDINGS §3).
type summary struct {
	n                  int
	p50, p95, p99, max time.Duration
}

func percentiles(ds []time.Duration) summary {
	if len(ds) == 0 {
		return summary{}
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	rank := func(p float64) time.Duration {
		i := int(p*float64(len(s))+0.5) - 1
		return s[min(max(i, 0), len(s)-1)]
	}
	return summary{n: len(s), p50: rank(0.50), p95: rank(0.95), p99: rank(0.99), max: s[len(s)-1]}
}

// summarise is the percentiles of the latencies of the keys that keep
// holds, lost keys left out.
func summarise(keys []Key, keep func(Key) bool) summary {
	var ds []time.Duration
	for _, k := range keys {
		if !k.Lost && keep(k) {
			ds = append(ds, k.Latency)
		}
	}
	return percentiles(ds)
}
