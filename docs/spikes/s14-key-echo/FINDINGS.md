# S14: key-echo latency with a GUI surface

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

Code in `spikes/s14-key-echo/` (its own module). Raw results in
`spikes/s14-key-echo/results/`: `sweep.md` and `sweep.csv` (round 2),
`round3.md` and `round3.csv` (round 3). Round 1's results are in the
history at commit 9d012b1. Every latency is **virtual time** from
`netsim` in `testing/synctest` (D18). Each fact has a mark: **[M]** is
our measurement in this spike, **[D]** is a decision, **[derived]** is
arithmetic from other cited values. No Mosh source was read.

## 1. Question

Plan step 20a (`gui-and-platforms.md`) asks:

> On each netsim profile in `synctest`, a person types while a surface
> changes (a small progress value, a list refresh, a large surface
> refresh). It measures key-echo p50, p95 and p99, and the keys that
> overlap a large UI change, for three designs: the terminal alone; one
> shared SSP channel (the `layers` container); the UI on its own SSP
> instance on its own D15 channel. It also gives `UIHold` and
> `UIStarve`. It measures; it does not pass or fail.

The known coupling is `ssp.md` §6.3: a multi-fragment instruction holds
new versions until it is acked (`ui.md` §3.9). So a key echo can wait
behind a large UI version on a shared channel.

## 2. Answer first

1. **The shared channel is not a candidate.** Without the fit, a key
   waits behind each large UI version. With the fit and the hold
   (`ui.md` §3.5), keys are safe, but the UI waits 0.9 to 5.6 s at p50
   and 4.3 s or more at p95, on every decision row [M] (§6).
2. **Separate channels cost key echo nothing for progress and list
   surfaces** at 1 Mbit/s and with no rate limit, on every decision
   profile and for every typist [M] (§6, §7).
3. **A whole 16 KiB surface in one burst costs on slow links.** On lan
   at 1 Mbit/s, key p99 goes from 44 ms (terminal) to 217 ms
   (separate) [M]. At 256 kbit/s a 4 KiB list costs too (§7).
4. **A fixed pace of one fragment each 20 ms fixes 1 Mbit/s** (lan
   large p99 45 ms) **but fails at 256 kbit/s** (p99 537 ms) [M].
5. **A delay-based pacer (LEDBAT) wins at 256 kbit/s** (lan large p99
   255 ms). But it is weak on `lte-driving`, it starves a hostile owner
   on jitter paths, and it takes about 30 s to recover after a roam [M]
   (§7.3).
6. **Dan decided** (G20 (i), (j)): separate channels stay, and the UI
   channel gets no pacer until there is real data from a real UI (§9).

## 3. How the question changed

| Date | Event | Effect on S14 |
|---|---|---|
| 2026-12-11 | Step 20a, G20 (2): one shared channel | Round 1: four designs, the `UIHold` and `UIStarve` sweeps |
| 2026-12-11 | Round 1 and its review; G20 (i) | The UI goes on its own SSP instance, on its own D15 channel. The fit, the hold, `UIHold` and `UIStarve` go. S14 continues with separate channels and adds a paced design |
| 2026-12-12 | Round 2 | Calm profiles, in-flight keys, Dan's recorded typists, `separate-paced` |
| 2026-12-12 | Round 3 | 256 kbit/s, `separate-ledbat`, the pacer's recovery |
| 2026-12-12 | G20 (j) | Separate channels stay. No pacer for now |

G20 (i) gives the reason: "with one shared channel, SSP's
multi-fragment rule (`ssp.md` §6.3) makes a key wait behind a large UI
version. The fit and the hold (`ui.md` §3.5) avoid most collisions,
but a collision still costs as much, and the hold depends on the
typist."

## 4. Method

### 4.1 The runs

All runs use S5's method (S5 FINDINGS §3): 10 seeds × 20 virtual
minutes for each cell, pooled. Every design of one seed gets the same
keys at the same times.

| Round | Commit | Wall time (24 CPUs) | Profiles | Rates | Typists | Designs |
|---|---|---|---|---|---|---|
| 1 | a7e9b33 | 1h3m35s | the five of `netsim.Profiles()` | as is, 1 Mbit/s | log-normal | terminal, shared-nofit, shared-fit, separate |
| 2 | b87522b | 3h26m0s | the five, and three calm variants | as is, 1 Mbit/s | log-normal, two recorded | round 1's, and separate-paced |
| 3 | 131cd8d | 2h3m36s | lan, lte-driving, the three calm variants | as is, 1 Mbit/s, 256 kbit/s | log-normal, two recorded | terminal, separate, separate-paced, separate-ledbat |

### 4.2 The path

- **Profiles:** `lan`, `hotel-wifi`, `train`, `hsr` and `lte-driving`
  (a Mahimahi trace) from `netsim` (S5 §2).
- **Calm variants** (review F1): `hotel-wifi-calm`, `train-calm` and
  `hsr-calm` drop netsim's per-packet delay spikes (`sim.Calm`). netsim
  draws a spike for each packet, so a design that sends more packets
  meets more spikes. This is the same artefact as `ssp.md` §9.1.5.
- **Decision rows** are lan, lte-driving and the calm variants.
  **Stress rows** are hotel-wifi, train and hsr as netsim has them.
- **Rate limit:** none, 1 Mbit/s or 256 kbit/s each way, in the
  spike's own datagram adapter (`sim/path.go`). It counts the IPv4 and
  UDP headers (RFC 791, RFC 768) and the transport's 29 bytes
  (`transport.md` §4.1). Its drop-tail queue is 32 KiB [D]: room for
  one full SSP burst and the other channel beside it. That is 262 ms of
  queue at 1 Mbit/s [derived].
- In the separate designs, both channels share one path, its rate and
  its queue, as two D15 channels on one UDP path do.

### 4.3 The designs

| Design | What it is |
|---|---|
| terminal | Design 1: the terminal alone, as today |
| shared-nofit | Design 2: one SSP channel, the container numbered whole |
| shared-fit | Design 2 with the fit and the hold of `ui.md` §3.5 (`UIHold` 500 ms in round 1, 1 s in round 2; `UIStarve` 5 s) |
| separate | Design 3: the UI on its own SSP instance, not paced |
| separate-paced | Design 3. The UI channel sends one fragment each 20 ms [D] |
| separate-ledbat | Design 3. Package `ledbat` sets the UI channel's gap from the round trips of both channels |

**separate-paced** (`sim.UIFragmentGap`): one datagram of at most
1,260 bytes on the wire each 20 ms is at most 504 kbit/s [derived],
half of the 1 Mbit/s limit. 20 ms is also the chaff tick and the 50 Hz
floor of the frame interval (`ssp.md` §6.2, §11), so it adds no new
timer rate [D]. A 16 KiB surface (15 fragments) takes 280 ms more than
in one burst [derived].

**separate-ledbat** follows RFC 6817 and the LEDBAT++ draft. All its
constants are [D]. `ledbat/ledbat.go` gives the reason for each:

| Constant | Value |
|---|---|
| Target | 20 ms above the base, plus 2 × the jitter measured while the UI is idle |
| Base delay | the lowest sample of the last 6 buckets of 5 s |
| Interval | 100 ms: the rate doubles at no queue and halves at 2 × Target |
| Gap | from 1 ms (`MinGap`) to 250 ms (`MaxGap`, D11's longest frame interval). It starts at 20 ms |
| Slowdown | two round trips, after 1 s of sending, then once each nine slowdowns' length (LEDBAT++) |

### 4.4 The workloads

Each workload runs alone, so that its cost shows.

| Workload | Change | Source |
|---|---|---|
| progress | 33 B each 200 ms | S13 FINDINGS §5.1 [M] |
| list | 4,096 B (40 rows, all of them) each 2 s | [D] |
| large | 16,384 B (`MaxSurface`, all of it) each 10 s | [D] |
| hostile | 16,384 B each 10 ms, faster than the 20 ms frame floor | [D] |
| flood | large, while the terminal prints without a stop (rounds 1 and 2, log-normal typist) | [D] |

### 4.5 The typists

| Typist | Model | Source |
|---|---|---|
| log-normal | gaps of median 140 ms, σ 0.6, at least 30 ms. One key in 40 is Enter, then a pause of 0.3 to 6 s | S5's typist (`padding.md` §4) |
| recorded-typing | Dan's recording, replayed by blocks | [M] |
| recorded-dictation | Dan's recording of voice dictation, replayed by blocks | [M] |

`keygaps` records the time, the byte count and the class counts of each
read of the keyboard. It never records a key: a line holds only digits
and tabs. The recordings stay out of the repository (`recordings/` is
ignored). Only these aggregate values go in this file [M]:

| Recording | Reads | Gap p50 | Gap p95 | Gap p99 | Reads with more than one rune |
|---|---|---|---|---|---|
| typing | 207 | 151 ms | 783 ms | 2,400 ms | 0% |
| dictation | 1,327 | 13.7 ms | 481 ms | 1,602 ms | 0.3% |

Dictation sends one rune in each read, about 14 ms apart, in phrases.
It does not send whole words in one read. The replay cuts a recording
into runs at gaps of 1 s or more. It draws the pauses between runs from
the recording, up to 30 s [D]. So a dictated phrase stays whole.

### 4.6 The measures

- **Key latency:** from the read at the client until the client holds
  a screen that counts the key.
- **In-flight keys** (review F2): keys whose echo the server made
  between the first send of a multi-fragment UI change and its ack.
  **Collisions:** the large changes with at least one in-flight key.
- **UI delay:** from a surface change at the server until the client
  holds it or a later change.
- **Outage keys** (reviews F3, F4): every key typed from 2 s before an
  outage of at least 1 s until its end. Gaps in the Mahimahi trace
  count as outages. The filter reads the time of typing only, so every
  design leaves out the same keys (`TestEveryDesignLeavesOutTheSameKeys`).
  The tables leave outage keys out.

## 5. Round 1 [M]

Round 1 swept `UIHold` for shared-fit (log-normal typist, lan, large
workload, `UIStarve` 5 s). A longer hold protects keys, but the UI
waits longer. Values in ms:

| Rate | UIHold | Key p99 | UI delay p50 | UI delay p95 |
|---|---|---|---|---|
| as is | 0 | 42 | 15 | 27 |
| as is | 500 ms | 42 | 1,498 | 10,049 |
| as is | 1 s | 40 | 3,788 | 19,842 |
| 1 Mbit/s | 0 | 157 | 156 | 168 |
| 1 Mbit/s | 250 ms | 142 | 364 | 1,804 |
| 1 Mbit/s | 500 ms | 102 | 1,632 | 10,191 |
| 1 Mbit/s | 1 s | 43 | 3,930 | 19,984 |

`UIStarve` from 1 s to 10 s changed key p99 by at most 4 ms. Dan's
recordings came after round 1. Their gaps fit no single `UIHold`
(§4.5). This round and its review led to G20 (i).

## 6. Round 2 [M]

Log-normal typist, lan. Values in ms.

| Rate | Workload | Design | p50 | p95 | p99 | UI delay p50 | UI delay p95 |
|---|---|---|---|---|---|---|---|
| as is | none | terminal | 30 | 40 | 42 | - | - |
| as is | large | separate | 30 | 40 | 42 | 8 | 8 |
| as is | large | shared-nofit | 30 | 40 | 43 | 15 | 27 |
| as is | large | shared-fit | 29 | 39 | 40 | 3,788 | 19,842 |
| 1 Mbit/s | none | terminal | 32 | 42 | 44 | - | - |
| 1 Mbit/s | list | separate | 32 | 42 | 49 | 44 | 44 |
| 1 Mbit/s | list | shared-nofit | 32 | 42 | 69 | 51 | 62 |
| 1 Mbit/s | large | separate | 32 | 45 | 217 | 149 | 149 |
| 1 Mbit/s | large | separate-paced | 32 | 42 | 45 | 278 | 278 |
| 1 Mbit/s | large | shared-nofit | 32 | 42 | 157 | 156 | 168 |
| 1 Mbit/s | large | shared-fit | 31 | 42 | 42 | 3,930 | 19,984 |
| 1 Mbit/s | hostile | separate | 57 | 160 | 173 | 263 | 372 |
| 1 Mbit/s | hostile | separate-paced | 34 | 45 | 49 | 461 | 633 |
| 1 Mbit/s | hostile | shared-nofit | 248 | 331 | 340 | 233 | 320 |
| 1 Mbit/s | flood | terminal | 25 | 35 | 36 | - | - |
| 1 Mbit/s | flood | separate | 34 | 60 | 249 | 149 | 154 |
| 1 Mbit/s | flood | separate-paced | 28 | 43 | 47 | 278 | 283 |

Findings:

- **shared-fit:** on every decision row with a multi-fragment workload,
  for every typist, UI delay p50 is 865 to 5,632 ms. p95 is at least
  4,278 ms. It depends on the typist: dictation gives about 1 s at p50,
  recorded typing about 3 s.
- **separate, no limit:** on lan and the calm profiles, key p95 is
  within 13 ms of the terminal's, and p99 within 29 ms, for every
  workload and typist (rounds 2 and 3). The p99 spread is noise:
  progress shows it too.
- **separate on lte-driving, no limit:** the trace has its own
  capacity. There, large adds up to 46 ms at p99, and hostile up to
  72 ms at p95 (round 3).
- **separate, 1 Mbit/s:** progress and list equal the terminal. Large,
  hostile and flood raise the key tail. The cause is the 16 KiB burst
  in the shared drop-tail queue. The queue also drops datagrams (931
  for lan large).
- **separate-paced, 1 Mbit/s:** equals the terminal on every workload.
  The cost is UI delay: +129 ms for one large surface on lan.
- **Stress rows:** the same order of designs. The spikes make every
  design that sends more look worse, so these rows decide nothing.
- The recorded typists give the same picture as the log-normal one.

## 7. Round 3 [M]

### 7.1 Large surface, by profile

Log-normal typist. Key p95 / p99 in ms. UI delay p50 in ms in
brackets.

| Profile | Rate | terminal | separate | separate-paced | separate-ledbat |
|---|---|---|---|---|---|
| lan | 1 Mbit/s | 42 / 44 | 45 / 217 (149) | 42 / 45 (278) | 42 / 69 (153) |
| lan | 256 kbit/s | 47 / 50 | 445 / 628 (560) | 302 / 537 (609) | 74 / 255 (927) |
| lte-driving | 1 Mbit/s | 160 / 403 | 253 / 457 (181) | 163 / 441 (310) | 178 / 435 (199) |
| lte-driving | 256 kbit/s | 168 / 411 | 824 / 1,082 (592) | 412 / 674 (640) | 287 / 597 (967) |
| hotel-wifi-calm | 1 Mbit/s | 114 / 241 | 195 / 317 (174) | 114 / 237 (301) | 122 / 241 (189) |
| hotel-wifi-calm | 256 kbit/s | 119 / 235 | 779 / 1,033 (582) | 377 / 634 (630) | 208 / 421 (1,013) |
| train-calm | 1 Mbit/s | 221 / 477 | 310 / 502 (207) | 223 / 476 (333) | 228 / 470 (390) |
| train-calm | 256 kbit/s | 229 / 482 | 1,013 / 1,310 (611) | 492 / 801 (657) | 336 / 609 (1,218) |
| hsr-calm | 1 Mbit/s | 250 / 385 | 309 / 435 (218) | 252 / 395 (345) | 256 / 396 (386) |
| hsr-calm | 256 kbit/s | 260 / 389 | 988 / 1,212 (623) | 477 / 698 (669) | 340 / 568 (1,466) |

### 7.2 Other workloads at 256 kbit/s, lan

Key p95 / p99 in ms, except where the row says otherwise.

| Workload | terminal | separate | separate-paced | separate-ledbat |
|---|---|---|---|---|
| progress | 47 / 50 | 47 / 50 | 47 / 49 | 47 / 50 |
| list | 47 / 50 | 135 / 168 | 78 / 116 | 63 / 105 |
| hostile, p50 / p99 | 37 / 50 | 990 / 1,430 | 866 / 1,256 | 81 / 760 |

Findings:

- **Progress costs nothing** at every rate, on every profile.
- **List costs nothing** at 1 Mbit/s and with no limit. At 256 kbit/s
  it raises the key tail on every profile (lan p95 47 → 135 ms).
- **The fixed pace** equals the terminal at 1 Mbit/s. At 256 kbit/s
  its 504 kbit/s is above the link rate [derived], so it fails.
- **LEDBAT** has the lowest key tail of the paced designs at
  256 kbit/s. It pays with UI delay: about 0.9 to 1.5 s at p50 for a
  large surface, against about 0.6 s for the others.

### 7.3 Where LEDBAT is weak

- **lte-driving:** at 1 Mbit/s, the fixed pace has a lower key p95
  (163 against 178 ms), and LEDBAT's UI delay p95 is 1,825 ms against
  347 ms. At 256 kbit/s, its UI delay p99 is 8,721 ms.
- **A hostile owner on a jitter path:** LEDBAT reads jitter as queue
  and starves the UI. UI delay p50 / p95 in ms, no limit:

  | Profile | separate | separate-ledbat |
  |---|---|---|
  | lan | 51 / 96 | 85 / 201 |
  | hotel-wifi-calm | 156 / 431 | 225 / 573 |
  | train-calm | 246 / 2,087 | 2,752 / 9,473 |
  | hsr-calm | 273 / 866 | 690 / 7,044 |

- **After a roam:** the path is 20 ms each way at 1 Mbit/s, with the
  hostile workload. At 2 min it grows to 60 ms. In each of 10 seeds,
  the gap takes 26.5 to 35.2 s to settle, and it reaches `MaxGap`
  (250 ms). After a 5 s outage it settles in 0 to 4.2 s. After the
  return to 20 ms it settles at once.
- **Its law is not stable:** the first law needed four changes in the
  spike (commit 7fa13d6) to give these results. Each constant is [D],
  tuned on netsim alone.

## 8. Workload realism

| Workload | Realistic? | What it shows |
|---|---|---|
| progress | Yes: S13's measured update [M] | Costs nothing |
| list | Yes: a full refresh of a list panel | Costs nothing above 256 kbit/s |
| large | A realistic worst case: the whole surface changes at once | Real diffs are often smaller. We did not measure them |
| hostile | No: a broken or abusive owner | A bound, not normal use |

## 9. Decisions (Dan)

**G20 (i), 2026-12-11.** "The UI goes on its own SSP instance, on its
own D15 channel. It is not a sub-state of a container on the terminal's
channel. [...] So the fit, the hold, `UIHold` and `UIStarve` go."

**G20 (j), 2026-12-12.** "Separate channels stay. No pacer for the UI
channel for now. [...] A pacer waits for real sample data from a real
UI that Dan uses on a train. A separate UDP port for each channel is
not pursued: inside WireGuard, mosey's usual path, all channels are
one flow."

**Separate UDP ports.** A port for each channel helps only where the
bottleneck queues each flow apart: fq_codel (RFC 8290), CAKE, and the
Linux Wi-Fi stack. It does not help on a FIFO path, in most cellular
radio queues, or inside WireGuard. WireGuard also does not copy DSCP
to the outer header. It copies only the ECN bits. So a DSCP mark on
the terminal channel does not reach the bottleneck either.

## 10. Open items

| Item | State |
|---|---|
| The UI pacer | Deferred to real data from a real UI on a train (G20 (j)). One simple candidate to try then: a fixed pace whose rate follows the rate at which the UI's acks return |
| How SSP runs on a D15 channel | Open (G20 (i)). `ui.md` §3, steps 21 and 22, `ssp.md` §6.3's fit, `versioning.md` and `architecture.md` get a rewrite |
| A rate limit and an fq bottleneck in netsim | Not done. The rate limit is the spike's own adapter |
| The gate's thresholds | Dan sets them. The gate compares the terminal alone with the terminal and the UI channel |
| netsim's per-packet spike model | Open, as in `ssp.md` §9.1.5. It punishes any design that sends more packets |
| Real surface diff sizes | Not measured. "large" sends the whole surface |

## 11. What production may port

Production code never imports `spikes/`. These ideas may be rewritten
cleanly:

- **keygaps' classifier idea:** count the classes of each read
  (printable, enter, backspace, escape, paste) and record only counts
  and times, never keys.
- **The sim's measures:** in-flight keys and collisions against a
  multi-fragment change, and outage keys chosen by the time of typing
  alone, so every design leaves out the same keys.

## 12. Review response

| Finding | What changed |
|---|---|
| F1 | Calm variants without per-packet spikes. The decision rows use them |
| F2 | In-flight keys and collisions, in place of overlap alone |
| F3 | Outage keys by the time of typing alone. A test holds it |
| F4 | Gaps in the Mahimahi trace count as outages |
| F5, F6 | Skipped (Dan, 2026-12-11) |
