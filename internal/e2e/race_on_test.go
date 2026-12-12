//go:build race

package e2e

// raceEnabled leaves run 4 out of the latency gate. Under the race
// detector the hostile owner makes the gate take about 300 s on 4 CPUs,
// near go test's 10-minute limit for the package in CI's race job
// [M: step 22 (i) review]. The gate's times are virtual, so the race
// detector does not change them, and run 3 still runs the owner and its
// connection under it.
const raceEnabled = true
