# S14 follow-up: the picture cliff

<!-- This file is in Simplified Technical English (ASD-STE100): short
sentences, active voice, one meaning for each word. -->

An investigation. It changed no production code. §12 adds the fix
that Dan approved after it, in `internal/ssp`, and its measurements. The tests are in
`internal/ssp/cliff_netsim_test.go` and
`internal/e2e/picturecliff_test.go`. They skip unless
`MOSEY_MEASURE_CLIFF=1` is set. Every time is **virtual time** from
`netsim` in `testing/synctest` (D18). Marks: **[M]** is a measurement
here, with the test that made it; **[D]** is a decision; **[derived]**
is arithmetic from cited values; **[P §x]** is the Mosh paper
(Winstein and Balakrishnan, USENIX ATC 2012), as `ssp.md` cites it. No
Mosh source was read.

## 1. The question

Commit 40d20dc measured one surface with 4 pictures of 16 KiB of random
data (`TestASurfaceWithPicturesArrivesWhole`). It goes in 58 fragments.
On `train-256k` it took 116 s; by the count of pictures, 0.57 s, 1.49 s,
51.8 s and 116 s. `ui.md` §4.3 gives a cause: "SSP sends all its
fragments at once, the queue drops some at each send, and SSP sends the
whole instruction again." Nobody confirmed it. The same queue carries
the terminal's datagrams, so the UI channel (G20 (i)) may not protect
the terminal on a slow link.

This file answers six questions: the cost to the terminal (§3), the
mechanism (§4), the boundary (§5), the realism of the netsim profile
(§6), the terminal channel alone (§7) and the design space (§8).

## 2. Answer first

1. **The terminal does not stop, but it is about 1 s slower for all of
   the transfer.** On `train-256k`, key echo p50 is 0.85 to 1.06 s more
   than the control, on each of 8 seeds. The program's ticks are 0.83 to
   1.13 s later. The transfer lasts 23 s to 8 min 23 s. 1 s is the time
   to drain the full 32 KiB queue [derived: 32,768 B at 32,000 B/s]. The
   largest echo is not worse than in the control, where outages give
   the largest values (§3).
2. **The stated cause is half right.** The queue does drop fragments at
   each send, and each retransmission sends all the fragments again.
   But the real cause of the long times is a **livelock of order**: each
   retransmission starts at fragment 0, so the queue fills with
   fragments that the client has already. The queue then drops the same
   tail positions as before. On a link with no random loss, a 44 or
   58-fragment instruction **never** arrives (10 min, 3 seeds). On
   `train-256k`, a burst-loss fade or an outage breaks the livelock by
   luck. The spread is large: 31 s to 4 min 44 s for 4 pictures over 10
   seeds (§4).
3. **The cliff is at 29 fragments, not at 3 pictures.** On a link with
   no loss, one transmission arrives whole if
   `total ≤ Q + R × F × (⌈n/16⌉ − 1)`, with `Q` the queue, `R` the rate,
   `F` the frame interval and `n` the fragments. This formula gives the
   one-round result of every lossless cell measured. At 256 kbit/s with
   the normal fragment size, an instruction that misses it never
   arrives. Two pictures are 29 fragments, the largest that fits a
   32 KiB queue. That is why 3 pictures look like the cliff (§5).
4. **The profile is plausible, but it is one case of three.** Measured
   cellular buffers are often much deeper: seconds of delay, hundreds
   of kB. A data-cap limit can be a policer with almost no queue. No
   source measures a throttled 256 kbit/s plan directly. A deeper queue
   moves the cliff up; a policer moves it down to less than one burst
   (§6).
5. **The terminal channel alone has the same cliff, and it is worse
   there.** A full redraw of a 300 × 90 terminal (74 KB after DEFLATE)
   on `train-256k` took 54 s to 4 min 6 s. Key echo stopped for all of
   that time (p50 27 s to 177 s), because a multi-fragment instruction
   holds every new version (`ssp.md` §6.3). 1,000 lines of scrollback
   at 200 columns took 3 min 35 s to 7 min 15 s (§7).
6. **The cheapest fix that fits SSP is in the order of retransmission,
   not in the rate.** A retransmission that starts at a different
   fragment each time breaks the livelock with no change to the wire.
   A pacer removes the standing queue, which is what costs the terminal
   1 s. Fragment acknowledgements make the receiver speak during a
   transfer. Each one is in §8, with its cost and its source.

**Recommendation** (§9): first, change the order of each
retransmission, sender only, and measure it with these tests. Second,
treat pictures as content-addressed blobs outside the UI state. A
pacer waits for Dan, as G20 (j) says.

**Done, 2026-12-28** (§12): the first step is built. Each transmission
now starts at a new fragment. The lossless "never" cells arrive in 1.3
to 18 s, 4 pictures on `train-256k` take 6.1 to 7.8 s over 10 seeds, and
no cell of the sweep got worse.

## 3. The terminal while 4 pictures cross

`TestTheTerminalWhileAPictureSurfaceCrossesASlowLink` [M] runs a real
client and server (proto, emulator, transport) in synctest. The user
types S14's log-normal keys (1,200 keys). The program prints a tick
each 250 ms, which the user does not cause. 10 s into the typing, a
test owner makes the surface of 4 pictures. The control is the same
seed with no surface: the same keys at the same times. The window is
from the owner's line to the time the client holds the surface. Values
are in ms, p50 in the window.

| profile | seed | surface took | key echo | control | tick delay | control | queue drops (control 0) |
|---|---|---|---|---|---|---|---|
| train-256k | 1 | 1 min 31 s | 1,856 | 793 | 1,416 | 283 | 2,502 |
| train-256k | 2 | 1 min 28 s | 2,013 | 1,019 | 1,376 | 288 | 2,002 |
| train-256k | 3 | 4 min 47 s | 1,933 | 968 | 1,307 | 257 | 7,736 |
| train-256k | 4 | 22.8 s | 2,048 | 1,203 | 1,367 | 533 | 502 |
| train-256k | 5 | 5 min 5 s | 1,972 | 1,035 | 1,348 | 339 | 7,744 |
| train-256k | 6 | 53.5 s | 2,633 | 1,591 | 1,945 | 889 | 883 |
| train-256k | 7 | 4 min 29 s | 1,970 | 1,024 | 1,410 | 401 | 7,006 |
| train-256k | 8 | 8 min 23 s | 2,006 | 1,058 | 1,184 | 306 | 13,033 |

- **Key echo** p50 is 845 to 1,063 ms more than the control on every
  seed. **Ticks** are 834 to 1,133 ms later. Key echo p95 is 0.4 to
  1.1 s more, except on seed 2, where an outage gives the control the
  larger p95.
- **No stall past the control.** The largest echo in the window is
  3.4 to 18.6 s with the surface and 2.4 to 18.9 s without it. Outages
  in the profile give the largest values in both runs.
- **After the surface** arrives, the next 60 s of keys are the same as
  the control.
- The terminal's datagrams wait behind the UI's in one drop-tail queue.
  The queue is full for all of the transfer (§4), so each terminal
  datagram waits about 1 s [derived: 32,768 B at 32,000 B/s]. The queue
  also drops some terminal datagrams; the terminal channel's own
  retransmission recovers them.
- On `train-1mbit` the surface took 0.65 to 3.67 s, and on `train` 0.25
  to 3.85 s. Only a few keys fall in these short windows. Tick delay p50
  was up to 0.93 s more on `train-1mbit` (seed 2: 1,068 against 137 ms)
  and up to 0.45 s more on `train`.

So G20 (i) does what it says: the UI's multi-fragment hold does not hold
the terminal. It does not protect the terminal from the UI's queue.
S14 §7.1 saw the same effect for a 16 KiB surface (lan at 256 kbit/s,
key p95 47 → 445 ms). Pictures make it last minutes instead of a
second.

## 4. The mechanism

`TestTraceThePictureCliff` [M] traces one instruction from server to
client at the SSP level. A board of random bytes stands in for the
surface. Its sizes give the same fragment counts as the surfaces (15,
29, 44 and 58 with the jumped chunk), and on `train-256k` seed 1 it
gives the same times as commit 40d20dc: 0.568 s, 1.494 s, 51.8 s and
1 min 56 s. The trace records, for each transmission ("round"): the
fragments sent, the queue's drops, other drops, the fragments the
client did not hold yet ("fresh"), and what the sender knew.

### 4.1 What happens in each round

1. **The first round is a burst train.** SSP sends 16 fragments each
   frame interval (`ssp.md` §5). After 5 s of idle the server has no RTT
   sample, since the two heartbeats cross, so the frame interval is
   20 ms (§6.2). 16 fragments of 1,170 B each 20 ms is 7.5 Mbit/s
   [derived], 29 times the link. The queue takes the first 28 or 29
   fragments and drops the rest. Only the first fragment of each later
   burst gets in, as the link drains one datagram in 20 ms [derived:
   640 B in 20 ms at 32,000 B/s].
2. **The client says nothing.** A fragment of a partial instruction
   owes no ack (`ssp.md` §6.4). The client sends only its 3 s
   heartbeat. In 10 min it sent 200 datagrams [M: the clean rows].
3. **The server takes the silence for an outage.** The time since the
   last heartbeat was 1.97 s when the transfer began [M], over the
   300 ms of `silentAfter`. So the outage probe rule replaces the RTO
   from the first round: a round goes each
   `clamp(silence / 8, frame interval, 1 s)` after the last (`ssp.md`
   §6.2). The gaps were mostly 250 to 370 ms, and at most about 650 ms [M]. The RTO and its backoff have
   no effect.
4. **Each heartbeat gives an RTT sample with the queue in it.** SRTT
   goes to about 1 s, so the frame interval goes to its cap, 250 ms
   [M]. 16 fragments each 250 ms is still 600 kbit/s [derived], 2.3
   times the link.
5. **Each retransmission is the same bytes in the same order** (§5).
   It starts at fragment 0. The queue is still almost full from the
   last round, because a round goes each 250 ms to 1 s and the queue
   takes 1.02 s to drain [derived]. Even the longest gap, 1 s
   (`maxRetransmit`), is shorter than the drain time.
6. **The queue takes the head of each burst.** The client holds the
   head of each burst already. The tails are missing, and the queue
   drops the tails again.
7. **The receiver keeps the partial** (`ssp.md` §5). The reassembly
   works as the spec says. It gets no new fragment to put in it.

One trace, `train-256k` seed 2, 58 fragments [M]:

| rounds | fresh in each round | missing after |
|---|---|---|
| 1 | 30 (0-28 and 48) | 28 |
| 2-4 | 1, 1, 11 (the frame interval goes from 20 to 250 ms) | 15 |
| 5-7 | 1, 0, 1 | 13 |
| 8-31 (24 rounds, about 24 s) | 0 each | 13 |
| 32-35 (a fade: 22 to 31 other drops in each round) | 5, 4, 3, 1 | 0 |

On the clean bottleneck (no loss), the same 58 fragments stop at 13
missing after round 7 and stay there for 575 more rounds, to the end of
10 min [M].

### 4.2 Is it a livelock?

Yes. On a link with no random loss and a fixed frame interval, each
round admits a prefix of each burst. A later round starts with less
room in the queue than the first, so its prefixes are no longer. The
client already has the longest prefixes. So no later round brings a
fresh fragment, and the instruction never completes [M: the clean rows
of `TestTraceThePictureCliff` and `TestSweepThePictureCliff`].

Three things break it:

- **The frame interval grows.** More of each burst drains between
  bursts, so later rounds admit longer prefixes. This made rounds 2 to
  4 above bring 13 fragments. At 256 kbit/s it stops at the cap of
  250 ms. On faster links it is enough (§5.2).
- **Loss before the queue.** A lost head fragment leaves room for one
  more of the burst. The position at the end of a burst needs many
  losses in one round, so its chance falls fast. With 10% independent
  loss on the clean link, 58 fragments did not arrive in 5 min on any
  of 8 seeds. With 20% loss they arrived in 11 s to 4 min (§5.3).
- **A fade or an outage.** In the train profile's bad state, half the
  datagrams are lost and the queue stays short. Then the tails get in.
  This is how `train-256k` completes: after 31 s to 4 min 44 s [M].

### 4.3 The stated cause, part by part

| Claim in `ui.md` §4.3 | Verdict |
|---|---|
| "Over about 32 KiB, the instruction is larger than the profile's drop-tail queue" | True. The boundary is 29 fragments, about 33 KB on the wire (§5) |
| "SSP sends all its fragments at once" | Nearly. It sends 16 each frame interval, 2.3 to 29 times the link rate |
| "the queue drops some at each send" | True. It drops the same positions in each round |
| "and SSP sends the whole instruction again" | True. The receiver keeps the partial, but each round starts at fragment 0, so the fresh fragments never reach the queue |

## 5. The boundary

### 5.1 The formula

For one transmission over a link with no random loss, an empty
drop-tail queue of `Q` bytes, a rate of `R` bytes a second, and a frame
interval `F`, the `n` datagrams of `total` bytes all go in if

```
total ≤ Q + R × F × (⌈n / 16⌉ − 1)
```

or if the link drains one burst in one frame interval
(`R × F ≥ 16 × s`, with `s` the size of a full datagram) and one burst
fits the queue [derived: §5's pacing and the drop-tail rule]. Code:
`cliffFits` in `cliff_netsim_test.go`.

At 256 kbit/s and `F` = 20 ms, `R × F` is 640 B, so the boundary is
about `total ≈ Q`: **an instruction a little smaller than the queue
fits, and any larger one does not**. The RTT does not count: after
idle, `F` is 20 ms whatever the RTT (§4.1 step 1). The fragment count
counts only through the bursts.

### 5.2 Checked against measurement

`TestSweepThePictureCliff` [M], seed 1, one instruction on a clean
bottleneck (no loss, no jitter, 35 ms each way). "never" is not within
5 min. [yes] or [no] is the formula's answer for the first
transmission.

By queue, at 256 kbit/s:

| queue | 16 | 24 | 28 | 29 | 30 | 32 | 40 | 48 | 59 fragments |
|---|---|---|---|---|---|---|---|---|---|
| 16 KiB | never [no] | never [no] | never [no] | never [no] | never [no] | never [no] | never [no] | never [no] | never [no] |
| 32 KiB | 0.61 s [yes] | 0.89 s [yes] | 1.04 s [yes] | 1.08 s [yes] | never [no] | never [no] | never [no] | never [no] | never [no] |
| 48 KiB | 0.61 s [yes] | 0.89 s [yes] | 1.04 s [yes] | 1.08 s [yes] | 1.13 s [yes] | 1.18 s [yes] | 1.46 s [yes] | never [no] | never [no] |
| 64 KiB | 0.61 s [yes] | 0.89 s [yes] | 1.04 s [yes] | 1.08 s [yes] | 1.13 s [yes] | 1.18 s [yes] | 1.46 s [yes] | 1.79 s [yes] | never [no] |
| 128 KiB | 0.61 s [yes] | 0.89 s [yes] | 1.04 s [yes] | 1.08 s [yes] | 1.13 s [yes] | 1.18 s [yes] | 1.46 s [yes] | 1.79 s [yes] | 2.16 s [yes] |

- At 256 kbit/s the formula agrees with every cell: an instruction
  arrives in one round, or never.
- A 16 KiB queue cannot take one burst of 16 fragments (18.7 KB), so
  even 16 fragments never arrive.
- The delay does not move the boundary: 29 fragments arrive and 30
  never do, at 5, 35, 100 and 300 ms each way.
- The fragment size counts only through the burst. With `MaxPayload`
  600, 33,000 B (58 fragments) arrived in 1.13 s [yes], where the
  jumped chunk (29 fragments) arrived in 1.08 s. Over the boundary,
  smaller fragments do not livelock: 40,000 B arrived in 3.2 s and
  66,000 B in 12.6 s [no], because 16 fragments of 600 B each 250 ms
  is 307 kbit/s, near the link's rate [derived].

By rate, with a 32 KiB queue:

| rate | 16 | 24 | 28 | 29 | 32 | 40 | 59 | 100 fragments |
|---|---|---|---|---|---|---|---|---|
| 128 kbit/s | 1.22 s [yes] | 1.79 s [yes] | 2.07 s [yes] | never [no] | never [no] | never [no] | never [no] | never [no] |
| 256 kbit/s | 0.61 s [yes] | 0.89 s [yes] | 1.04 s [yes] | 1.08 s [yes] | never [no] | never [no] | never [no] | never [no] |
| 384 kbit/s | 0.44 s [yes] | 0.63 s [yes] | 0.72 s [yes] | 2.07 s [yes] | 2.13 s [no] | 2.41 s [no] | never [no] | never [no] |
| 512 kbit/s | 0.33 s [yes] | 0.47 s [yes] | 0.54 s [yes] | 0.57 s [yes] | 1.95 s [no] | 2.09 s [no] | never [no] | never [no] |
| 768 kbit/s | 0.24 s [yes] | 0.33 s [yes] | 0.38 s [yes] | 0.39 s [yes] | 1.75 s [no] | 1.85 s [no] | 2.08 s [no] | never [no] |
| 1 Mbit/s | 0.20 s [yes] | 0.27 s [yes] | 0.30 s [yes] | 0.32 s [yes] | 1.68 s [no] | 1.74 s [no] | 1.91 s [no] | never [no] |
| 2 Mbit/s | 0.12 s [yes] | 0.15 s [yes] | 0.17 s [yes] | 0.18 s [yes] | 0.19 s [yes] | 1.61 s [no] | 1.72 s [no] | 1.82 s [no] |

- The formula is the boundary of **one round**, at every rate.
- Above 256 kbit/s, an instruction over the boundary often arrives in
  1.6 to 2.4 s: the frame interval grows with SRTT, and a later round
  admits more of each burst. It does not always: 59 fragments never
  arrive at 384 or 512 kbit/s, nor 100 at 1 Mbit/s.
- There is no closed formula for the later rounds. They depend on the
  probe gap, which follows the time since the last heartbeat, and on
  SRTT, which moves by 1/8 of each 3 s heartbeat's sample. For the
  livelock to hold, the frame interval at its cap must not drain a
  burst: `R × 250 ms < 16 × s`, which is below about 600 kbit/s
  [derived: 16 × 1,170 B each 250 ms]. The 512 kbit/s row shows that
  this is not enough to predict the result.

### 5.3 Random loss

`TestSweepThePictureCliff` [M], 256 kbit/s, 32 KiB queue, 58
fragments, independent loss each way before the queue, seeds 1 to 8:

| loss | arrived within 5 min | time, min / median / max |
|---|---|---|
| 0, 0.5%, 2%, 5%, 10% | 0 of 8 | — |
| 20% | 8 of 8 | 10.7 s / 43.7 s / 3 min 58 s |

### 5.4 On the gate profiles

`TestThePictureCliffOnTheGateProfiles` [M], seeds 1 to 10, at the SSP
level with the jumped chunk:

| profile | pictures | fragments | min | median | max |
|---|---|---|---|---|---|
| train | 4 | 58 | 0.15 s | 1.07 s | 1.43 s |
| train-1mbit | 3 | 44 | 1.79 s | 2.55 s | 3.66 s |
| train-1mbit | 4 | 58 | 1.96 s | 2.91 s | 8.09 s |
| train-256k | 1 | 15 | 0.57 s | 0.60 s | 0.95 s |
| train-256k | 2 | 29 | 1.08 s | 1.53 s | 2.27 s |
| train-256k | 3 | 44 | 6.57 s | 37.0 s | 3 min 35 s |
| train-256k | 4 | 58 | 30.8 s | 1 min 56 s | 4 min 44 s |

Commit 40d20dc's 116 s for 4 pictures is seed 1. It is the median of
10 seeds by chance. One seed does not show the spread.

## 6. Is the profile realistic?

`train-256k` has a constant 256 kbit/s and a 32 KiB drop-tail queue
each way: 1.02 s when full [derived]. Its source is "[D: as S14 §4.2]".
A web search for this file found the sources below. Most PDFs were read
through a text converter: check a number against its source before it
goes in a spec.

### 6.1 Measured cellular buffers

| Source | What it measured |
|---|---|
| Jiang et al., "Tackling Bufferbloat in 3G/4G Networks", IMC 2012, §2.2, §3 | RTT up to 10 s; Sprint EVDO held more than 800 KB in flight; average RTT under load 151 ms (Verizon LTE) to 702 ms (Verizon EVDO) |
| Jiang et al., "Understanding Bufferbloat in Cellular Networks", CellNet 2012, §2 | Sprint EVDO: more than 1,000 KB |
| Huang et al., "An In-depth Study of LTE", SIGCOMM 2013, §4.3, §5 | bytes in flight can be over 1,200 KB; queues "up to a few megabytes" |
| Winstein et al., Sprout, NSDI 2013, §2.1 | carriers keep a separate queue for each user; Cubic's self-inflicted delay averaged 25 s |
| Chakravorty et al., "Practical Experience with TCP over GPRS", GLOBECOM 2002, §IV-B | over 120 KB of downlink buffer at GPRS rates (about 5 KB/s) |
| RFC 3481 §2.1, §2.2 | 2.5G/3G: RTT a few hundred ms to 1 s; BDP 1 to 5 KB (2.5G), 8 to 50 KB (3G) |

So a per-user cellular queue at a low rate is often **deeper** than
32 KiB: 128 KiB or more, 4 s or more at 256 kbit/s [derived]. These
numbers are from other rates and generations. None is from a 256 kbit/s
link.

### 6.2 Policers

- Flach et al., "An Internet-Wide Analysis of Traffic Policing",
  SIGCOMM 2016: policed connections lose over 20% on average (§1,
  Table 2). Lab buckets were 8 kB to 2 MB (§3.1). A US mobile carrier
  polices some users to enforce a data cap (§4.5, Table 4). The paper
  gives no bucket size for a real ISP.
- A vendor guide for the LTE packet gateway (Cisco ASR 5000, ECS
  admin guide) recommends an APN-AMBR burst of AMBR/8 bytes, 1 s of the
  rate, with "drop" as the violate action: 32,000 B at 256 kbit/s, as a
  bucket, not a queue. Seen through a search snippet only.
- One paper ("On Rate-Limiting in Mobile Data Networks") seems to
  report a shaper at 128 kbit/s after a quota and a bucket of 733 KB.
  Only search snippets were read; it is not confirmed.

A policer with an 8 kB bucket passes about 6 of 16 back-to-back
datagrams [derived]. By §5.1, then no instruction of more than about 6
fragments arrives on a lossless path.

### 6.3 AQM

- RFC 8289 (CoDel: target 5 ms, interval 100 ms), RFC 8290 (fq_codel),
  RFC 8033 (PIE: target 15 ms) and RFC 8034 (DOCSIS-PIE, mandatory in
  DOCSIS 3.1). RFC 7567 §4: devices SHOULD use AQM.
- Linux Wi-Fi (mac80211) runs fq_codel on its own queues (Høiland-
  Jørgensen et al., "Ending the Anomaly", USENIX ATC 2017; target 20 ms,
  interval 100 ms in `net/mac80211/tx.c`).
- No source was found that says a cellular base station runs AQM on a
  user's bearer.

An AQM drops at the head after a standing delay, not at the tail on
arrival. netsim does not model it. With fq_codel, the terminal's flow
would also be queued apart from the UI's, but inside WireGuard both are
one flow (S14 §9).

### 6.4 Train Wi-Fi

Transport Focus, "Keeping connected" (2020, Great Britain), §3.2.5 and
§3.2.6: on-board Wi-Fi averaged 1.4 Mbit/s and 220 ms latency. A 2026
Ofcom study, seen only through press summaries, found some routes
capped at about 1 Mbit/s. No source gave the loss or the queue.

### 6.5 What follows

- A 32 KiB drop-tail queue at 256 kbit/s is **plausible**. It is about
  one bandwidth-delay product at a 1 s RTT (Appenzeller et al.,
  "Sizing Router Buffers", SIGCOMM 2004, gives `RTT × C` for few flows).
- It is **not the worst case**. A deep queue (128 KiB or more) lets
  more instructions fit in one round (§5.2), but it makes the standing
  queue, and so the terminal's extra delay (§3), 4 s or more
  [derived]. A policer makes the cliff much lower.
- The netsim gate profiles have one queue model. A policer profile and
  a deep-queue profile would cover the range. That is a testkit change
  for later, not made here.

## 7. The terminal channel alone

`TestTheTerminalAloneWithALargeScreenDiff` [M] runs a real session with
no UI channel. The client's terminal has the burst's size. 10 s into
the typing (600 keys), the program prints one burst. The window is
from the burst to the time the client shows its last line. The control
is the same seed with no burst. The size is one diff from the screen
before, as the emulator makes it, then DEFLATE (`burstDiffSize`).

| burst | diff | after DEFLATE |
|---|---|---|
| redraw 80 × 24, a random colour in each cell | 11,476 B | 5,400 B |
| redraw 200 × 60 | 71,757 B | 33,164 B |
| redraw 300 × 90 | 161,442 B | 74,141 B |
| 1,000 lines of 120 random characters | 124,047 B | 102,418 B |
| 1,000 lines of 200 random characters | 206,008 B | 171,308 B |

On `train-256k`, 4 seeds; key echo p50 in the window, against the
control:

| burst | took | key echo p50 | control |
|---|---|---|---|
| redraw 80 × 24 | 0.25 to 3.7 s | 0.56 to 2.7 s (2 of 4 seeds have keys) | 0.49 to 0.80 s |
| redraw 200 × 60 | 1.2 to 5.0 s | 0.19 to 5.5 s | 0.16 to 1.4 s |
| redraw 300 × 90 | 54 s to 4 min 6 s | 27 to 177 s | 0.86 to 2.9 s |
| 1,000 lines at 120 columns | 20 to 22 s | 5.1 to 13.6 s | 0.32 to 1.1 s |
| 1,000 lines at 200 columns | 3 min 35 s to 7 min 15 s | 147 to 358 s | 0.88 to 1.3 s |

- **The same cliff.** SSP does not know which channel it carries. An
  instruction over the queue livelocks in the same way.
- **The terminal stops.** While a multi-fragment instruction is
  unacknowledged, SSP mints no new version on its channel (`ssp.md`
  §6.3). So no key echo goes until the large instruction completes. The
  UI channel does not have this cost for the terminal (§3).
- **The scrollback hold splits a log** into parts of a quarter of the
  window (`screen.md` §2.5, `holdLines` in `internal/server/proto.go`:
  250 lines at 120 and at 200 columns). At 120 columns a part
  is about 26 KB after DEFLATE [derived: a quarter of 102,418 B], under
  the boundary, so the log arrives in about 20 s. At 200 columns a
  part is about 43 KB [derived], over the boundary, so each part
  livelocks.
- On `train-1mbit` and `train`, every burst arrived in 0.13 to 12.4 s.
  Key echo p50 in the window was up to 7 s. The log goes in four parts,
  each waits for its ack, and a part over the boundary takes some
  rounds (§5.2).
- The test that holds `ssp.md` §12's "a full redraw at the D23 clamp,
  under continuous output, completes",
  `TestAFullRedrawCompletesOnLTEAndTrainUnderContinuousOutput`, runs
  only on `train` and `lte-driving`. Neither has a queue that the
  redraw fills faster than it drains for long.

## 8. The design space

Nothing here is built. Each idea has its source and its cost. "Fits
SSP" means that it keeps SSP's model: the sender sends an idempotent
diff from the acknowledged state, and the newest state wins (`ssp.md`
§1, [P §2]).

### 8.1 Smaller surface bounds

Make `MaxSurfaceImageBytes` and the rest of a surface fit the boundary,
for example 24 KiB in all.

- Fits SSP: yes. It changes no protocol.
- Cost: fewer and smaller pictures. It holds only for a queue of at
  least 32 KiB. A 16 KiB queue livelocks on one burst (§5.2).
- It does not help the terminal channel (§7), and it does not remove
  the 1 s of queue that the terminal pays for a 16 KiB surface (S14
  §7.1).

### 8.2 Change the order of each retransmission

Start each retransmission at a different fragment: for example, at the
first fragment that the last round sent after its first frame interval,
or at a rotating offset, or in reverse order on each second round. The
receiver fills its partial from any order already (`ssp.md` §5).

- Fits SSP: yes. The sender sends the same id and the same bytes. The
  wire does not change. The receiver does not change.
- Cost: a few lines in `burst`. The sender still does not know which
  fragments arrived, so each round still sends fragments the client has.
- Effect [derived, not measured]: a round from a full queue admits
  about 7 fragments in each frame interval at 256 kbit/s. If each round
  starts where the last round's drops began, the client gets about 7 to
  29 fresh fragments each round instead of 0, so 58 fragments arrive in
  about 3 to 8 rounds, that is 2 to 8 s.
- It does not remove the standing queue, so the terminal still pays
  about 1 s for the transfer (§3), but for seconds, not minutes.
- Source: our own analysis (§4.2) [D-candidate]. Data carousels send
  blocks in a cycle for the same reason (RFC 3926 §2, FLUTE).

### 8.3 Pace the sender to an estimated rate

Send fragments at about the path's delivery rate instead of 16 each
frame interval.

- The Mosh paper picks the frame interval so that about one instruction
  is in flight: SRTT/2, at most 50 Hz [P §2.3], and at most 250 ms
  [P §4, Fig. 3] (`ssp.md` §6.2). That is a rate of **instructions**,
  not of bytes. It assumes that an instruction is small. `Burst` 16 is
  ours and provisional: "16 is a guess with no measurement behind it"
  (`ssp.md` §5).
- Sources for a byte rate: QUIC's pacing (RFC 9002 §7.7), BBR's
  delivery-rate estimate (Cardwell et al., ACM Queue 2016), LEDBAT
  (RFC 6817) for a lower-priority sender. S14 tried a fixed pace and
  LEDBAT on the UI channel (S14 §7).
- Fits SSP: yes, as a change of timing only.
- Cost: an estimator needs feedback. SSP gets none during a partial
  instruction (§4.1 step 2). S14 found a fixed pace wrong for some link
  (S14 §7.2) and LEDBAT complex and weak on jitter and after a roam
  (S14 §7.3). G20 (j) defers it to real data from a real UI on a train.
- Effect: with no standing queue, the terminal does not pay the 1 s
  (§3), and the first round fits. It does not by itself fix the
  livelock after a random loss, because the round order stays the same.

### 8.4 Acknowledge fragments, resend only what is missing

The receiver says which fragments of a partial it holds, as TCP SACK
(RFC 2018) and QUIC ACK ranges (RFC 9000 §19.3) do. The sender sends
only the missing ones.

- Fits SSP: partly. The instruction stays an idempotent diff. The
  fragment acknowledgement is a transport fact inside one instruction.
  It also makes the receiver speak during a transfer, so the sender gets
  RTT samples and does not take a busy link for an outage (§4.1 step 3).
- Cost: a new wire element on the datagram and a new rule on when the
  receiver acks. That is a protocol change for Dan to approve. More
  datagrams go from the client. A forged or stale range must change no
  state (fuzz target).
- Effect: each round sends only the tails, so the queue holds no
  copies. With pacing (§8.3), a lost fragment costs one fragment.

### 8.5 Send the instruction in rounds no larger than a window

Send at most `W` bytes, then wait for acks before the next `W`. `W`
comes from an estimate of the queue and the bandwidth-delay product.

- Source: TCP's window and its slow start (RFC 5681), QUIC's congestion
  window (RFC 9002 §7).
- Fits SSP: only with §8.4. Without fragment acks, the sender cannot
  know when a window arrived. Then it is pacing by another name.
- Cost: as §8.4, plus a window estimate. `cliffFits` shows how large a
  window could be at a known `Q` and `R`. Neither is known on a real
  path.

### 8.6 Give the terminal channel priority at the sender

- At the sender this does little. The terminal's datagrams wait in the
  network's queue, not in mosey's. Once the UI's fragments are in the
  bottleneck queue, the sender cannot move the terminal ahead.
- What works is to keep the bottleneck queue short while the terminal
  is active: that is §8.3, with the UI as the lower-priority sender
  (LEDBAT, RFC 6817; S14's `separate-ledbat`).
- A separate UDP port helps only where the bottleneck queues each flow
  apart (fq_codel, RFC 8290). Inside WireGuard all channels are one flow
  (S14 §9).

### 8.7 Pictures as a separate, lower-priority transfer

Take the picture bytes out of the UI state. A surface names each
picture by its SHA-256, which the client's `images.Cache` uses as its
key already. The bytes go once, on their own stream, and the client
keeps them.

- Fits SSP: yes, better than today. SSP's model is "the newest state
  wins"; a picture is immutable bulk data, where every byte must arrive
  once. A surface that changes text near a picture then sends a small
  diff. Today, any change while the pictures are unacknowledged waits
  behind them (`mayMint`).
- Source: content addressing as in Git; a bulk stream as QUIC streams
  (RFC 9000 §2).
- Cost: a new delivery mode on a D15 channel, an addition for Dan to
  approve, with its bounds, its fuzz target and its own pacing. It is
  the largest change here.
- It does not help the terminal channel's own large diffs (§7).

### 8.8 Summary

| Idea | Wire change | Fixes the livelock | Removes the 1 s for the terminal | Helps the terminal channel alone |
|---|---|---|---|---|
| 8.1 smaller bounds | no | only for queues of 32 KiB or more | no | no |
| 8.2 change the order | no | yes [derived] | no | yes |
| 8.3 pacing | no | not alone | yes | yes |
| 8.4 fragment acks | yes | yes | not alone | yes |
| 8.5 windowed rounds | with 8.4 | yes | yes | yes |
| 8.6 priority at the sender | no | no | no | — |
| 8.7 pictures as blobs | yes, a new mode | for the UI only | not alone | no |

## 9. Recommendation

This is a recommendation, not a decision.

1. **Change the order of each retransmission (§8.2) first.** It is
   sender-only, it changes no wire, and it fixes the livelock on both
   channels. Measure it with `TestSweepThePictureCliff` and
   `TestThePictureCliffOnTheGateProfiles`: on the clean rows, "never"
   must become seconds. Then run the latency gate.
2. **Add a gate-profile run to `ssp.md` §12's redraw test.** A full
   redraw at a large size on `train-256k` livelocks today (§7), and no
   test sees it.
3. **Then decide on pictures (§8.7).** The pictures are the only
   surface content that is large by nature. Out of the UI state, they
   stop holding the surface's small changes.
4. **Keep the pacer deferred, as G20 (j) says.** These numbers are from
   netsim, not from a real train. They show what a standing queue costs
   the terminal (§3), so they are an input to that decision. They are
   not the real data that G20 (j) asks for.

Do not tune `Burst`, the frame interval or the probe rule to make these
tests pass. The livelock is in the order, and a new constant only moves
the boundary (§5).

## 10. Findings that contradict the spec

1. `ssp.md` §5 says that pacing and the rule against superseding "keeps
   a large instruction from livelocking: every retransmission fills
   holes in the same partial". Over a drop-tail bottleneck slower than
   16 datagrams each frame interval, a retransmission fills no holes,
   and the instruction never completes on a lossless link (§4.2).
2. `ssp.md` §5 says that 16 datagrams each frame interval is sent
   "instead of thousands of datagrams at once into a queue that would
   drop most of them". At the 250 ms cap that is 600 kbit/s [derived],
   so on slower links the queue still drops most of them.
3. `ssp.md` §6.2 gives the outage probe rule for silence. During a
   transfer the client is silent by design (§6.4), so the probe rule,
   not the RTO, times every retransmission of a large instruction on a
   healthy path (§4.1 step 3).
4. `ui.md` §4.3 gives a cause that is half right (§4.3) and reads the
   cliff as "3 pictures". The boundary is 29 fragments: 2 pictures fit
   by one fragment.
5. G20 (3) says "One encoded surface has a fixed maximum, 16 KiB, so
   that it fits in one SSP burst." With pictures, a surface is up to
   80 KiB, 58 fragments, and over the boundary on `train-256k`.

## 11. Open items

| Item | State |
|---|---|
| §8.2 measured | Done: built and measured in §12 |
| A real train path | Not measured. G20 (j) waits for it |
| netsim's other queue models (policer, CoDel) | netsim has only drop-tail. §6 says what the evidence shows |
| A closed formula for later rounds | Not found (§5.2) |

## 12. The fix: a new start for each transmission

Dan approved §8.2 on 2026-12-28: "do the reorder fix". It is in
`internal/ssp` (`roundStart` in `timing.go`, `transmit` and `burst` in
`endpoint.go`) and in `ssp.md` §5. Only the sender changes. The wire,
the receiver, `Burst`, the frame interval and the probe rule do not
change.

### 12.1 The order

Transmission `r` of an instruction (0 for the first) starts at fragment
`bitreverse₄(r mod 16) mod count`. It sends in index order from there,
around to the fragment before it. The starts are 0, 8, 4, 12, 2, 10, 6,
14, 1, 9, 5, 13, 3, 11, 7, 15.

Why this order:

- The queue keeps the first `k` datagrams of each burst (§4.1). The
  sender does not know `k`. The bit-reversed start puts every fragment
  among the first `k` of its burst within `16 / m` transmissions, with
  `m` the largest power of two at most `k` [derived;
  `TestEveryFragmentIsAtTheHeadOfABurstWithinBurstRounds`].
- Reverse order on each second round does not have this property. It
  has a period of 2, so it brings fresh fragments in two rounds and then
  none [derived: §4.2's argument with two orders].
- A start that moves by one burst (16) keeps each fragment at the same
  place in its burst when `count` is a multiple of 16 [derived].
- The first transmission starts at fragment 0, so an instruction that
  the path does not drop goes as before. Every lossless cell that
  arrived in one round before arrives in the same time now (§12.4).

A seeded random order for each transmission was the other candidate. It
was measured, in a copy that was not committed: the order was
`rand.Perm(count)` from a PCG seeded with the id and the round, from the
second round.

| case | moving start | random order |
|---|---|---|
| clean 256 kbit/s, 32 KiB queue, 44 fragments | 5.07 s | 4.04 s |
| clean 256 kbit/s, 32 KiB queue, 58 fragments | 6.05 s | 16.6 s |
| `train-256k`, 3 pictures, 10 seeds | 5.09 / 5.51 / 7.15 s | 3.57 / 4.07 / 5.89 s |
| `train-256k`, 4 pictures, 10 seeds | 6.06 / 6.11 / 7.75 s | 6.52 / 16.6 / 17.2 s |

Values for 10 seeds are min / median / max [M:
`TestTraceThePictureCliff`, `TestThePictureCliffOnTheGateProfiles`]. A
random order is a little faster at 44 fragments and much slower, with a
large spread, at 58. It has no bound on the rounds that a fragment can
wait. So the moving start is the choice.

### 12.2 The clean lossless rows

`TestTraceThePictureCliff` [M], 256 kbit/s, 32 KiB queue, no loss,
35 ms each way, seeds 1 to 3. Each seed gives the same time, because
the path has no random element.

| fragments | before | after | rounds after |
|---|---|---|---|
| 15 | 0.57 s | 0.57 s | 2 |
| 29 | 1.08 s | 1.08 s | 3 |
| 44 | never (10 min) | 5.07 s | 8 |
| 58 | never (10 min) | 6.05 s | 8 |

In the 58-fragment trace, rounds 2 and 3 bring 1 and 2 fresh fragments,
because the frame interval is still 20 ms. From round 4, at 250 ms, each
round brings 2 to 11 until none is missing.
`TestAnInstructionLargerThanTheQueueArrivesOnALosslessLink` holds this
in every `mise run check`, not behind the measure flag.

### 12.3 The gate profiles

`TestThePictureCliffOnTheGateProfiles` [M], seeds 1 to 10, min /
median / max:

| profile | pictures | fragments | before | after |
|---|---|---|---|---|
| train | 4 | 58 | 0.15 / 1.07 / 1.43 s | 0.15 / 1.07 / 1.43 s |
| train-1mbit | 3 | 44 | 1.79 / 2.55 / 3.66 s | 1.68 / 1.83 / 3.06 s |
| train-1mbit | 4 | 58 | 1.96 / 2.91 / 8.09 s | 1.83 / 2.59 / 3.26 s |
| train-256k | 1 | 15 | 0.57 / 0.60 / 0.95 s | 0.57 / 0.60 / 0.92 s |
| train-256k | 2 | 29 | 1.08 / 1.53 / 2.27 s | 1.08 / 1.49 / 2.27 s |
| train-256k | 3 | 44 | 6.57 s / 37.0 s / 3 min 35 s | 5.09 / 5.51 / 7.15 s |
| train-256k | 4 | 58 | 30.8 s / 1 min 56 s / 4 min 44 s | 6.06 / 6.11 / 7.75 s |

`TestASurfaceWithPicturesArrivesWhole` (a2ui) now gives 6.12 s on
`train-256k` (116 s before) and 2.03 s on `train-1mbit` (2.28 s
before). `ui.md` §4.3 has the new table.

### 12.4 The sweep

`TestSweepThePictureCliff` [M], seed 1, before and after the fix. **No
cell got worse.** Every cell that arrived in one round has the same
time. Every "never" cell arrives:

| sweep | cells that were "never" | after |
|---|---|---|
| 16 KiB queue, 256 kbit/s, 16 to 59 fragments | all 12 | 1.27 s to 5.86 s |
| 32 KiB queue, 256 kbit/s, 30 to 59 fragments | 5 | 2.39 s to 6.05 s |
| 48 KiB queue, 48 and 59 fragments | 2 | 4.69 s, 6.57 s |
| 64 KiB queue, 59 fragments | 1 | 5.96 s |
| 128 kbit/s, 29 to 100 fragments | 5 | 3.38 s to 18.0 s |
| 256 kbit/s, 32 to 100 fragments | 4 | 2.44 s to 8.63 s |
| 384 and 512 kbit/s, 59 and 100 fragments | 4 | 3.24 s to 5.04 s |
| 768 kbit/s and 1 Mbit/s, 100 fragments | 2 | 4.13 s, 3.52 s |
| delay 5 to 300 ms, 32 and 59 fragments | 8 | 2.41 s to 6.36 s |
| `MaxPayload` 1,170, 40,000 and 66,000 B | 2 | 3.43 s, 6.05 s |

Cells that arrived in more than one round before are faster or the
same: for example 384 kbit/s, 29 fragments, 2.07 → 1.75 s; 768 kbit/s,
32 fragments, 1.75 s → 0.68 s; 2 Mbit/s, 40 fragments, 1.61 → 0.90 s;
`MaxPayload` 600, 66,000 B, 12.6 → 6.14 s.

Random loss, 59 fragments, 8 seeds:

| loss | before: arrived, min / median / max | after: arrived, min / median / max |
|---|---|---|
| 0 | 0 of 8 | 8 of 8, 6.05 / 6.05 / 6.05 s |
| 0.5% | 0 of 8 | 8 of 8, 6.05 / 6.05 / 6.05 s |
| 2% | 0 of 8 | 8 of 8, 6.05 / 6.05 / 6.61 s |
| 5% | 0 of 8 | 8 of 8, 5.72 / 6.10 / 7.36 s |
| 10% | 0 of 8 | 8 of 8, 6.00 / 7.64 / 10.2 s |
| 20% | 8 of 8, 10.7 s / 43.7 s / 3 min 58 s | 8 of 8, 5.82 / 7.41 / 10.2 s |

### 12.5 The terminal while 4 pictures cross

`TestTheTerminalWhileAPictureSurfaceCrossesASlowLink` [M], 8 seeds on
`train-256k`, as §3:

| | before | after |
|---|---|---|
| surface took | 22.8 s to 8 min 23 s | 3.91 / 5.8 / 6.96 s |
| key echo p50, more than the control | 845 to 1,063 ms | 540 / 888 / 1,493 ms |
| ticks p50, later than the control | 834 to 1,133 ms | 856 / 1,094 / 1,628 ms |
| queue drops | 502 to 13,033 | 135 to 375 |

- The extra delay in the window is about the same, about 1 s. The fix
  does not remove the standing queue (§8.2). But the window is now
  seconds, not minutes.
- The window now has 9 to 43 keys and 16 to 28 ticks on each seed, so
  its p50 is less certain than before, when the window was long.
- The 60 s after the surface are the same as the control, as before.
- On `train` and `train-1mbit` the surface took 0.83 to 3.87 s (0.25 to
  3.85 s and 0.65 to 3.67 s before).

### 12.6 The terminal channel alone

`TestTheTerminalAloneWithALargeScreenDiff` [M], 4 seeds on
`train-256k`, as §7:

| burst | took, before | took, after | key echo p50, before | key echo p50, after | control |
|---|---|---|---|---|---|
| redraw 80 × 24 | 0.25 to 3.7 s | 0.22 to 3.74 s | 0.56 to 2.7 s | 0.72 to 3.1 s | 0.81 to 1.3 s |
| redraw 200 × 60 | 1.2 to 5.0 s | 1.22 to 3.63 s | 0.19 to 5.5 s | 1.7 to 2.7 s | 0.23 to 0.79 s |
| redraw 300 × 90 | 54 s to 4 min 6 s | 6.0 to 8.3 s | 27 to 177 s | 2.7 to 7.2 s | 0.38 to 1.1 s |
| 1,000 lines at 120 columns | 20 to 22 s | 10.8 to 14.0 s | 5.1 to 13.6 s | 5.0 to 8.8 s | 0.52 to 1.0 s |
| 1,000 lines at 200 columns | 3 min 35 s to 7 min 15 s | 19.1 to 22.4 s | 147 to 358 s | 4.7 to 13.4 s | 0.39 to 1.1 s |

- Key echo still stops while a multi-fragment instruction is
  unacknowledged (`ssp.md` §6.3), so it waits for the burst. That wait
  is now seconds.
- On `train` and `train-1mbit`, every burst took 0.09 to 10.8 s (0.13 to
  12.4 s before).
- `TestALargeRedrawCompletesOnTheGateProfilesUnderContinuousOutput`, in
  `internal/ssp`, holds the 300 × 90 redraw and the 1 MiB stand-in for
  the D23 clamp on both gate profiles in every `mise run check`. On
  `train-256k`: 74,141 B took 3 min 52 s to 8 min 4 s before and 7.2 to
  11.2 s after; 1 MiB never arrived in 10 min before and took 2 min 38 s
  to 3 min 6 s after [M, 3 seeds].

### 12.7 The latency gate and the other tests

`go test -v` of `internal/ssp`, `internal/ui/...`, `internal/testkit/...`
and `internal/e2e` before and after, and `mise run check` [M]:

- Every test passes. Apart from the noise below, the only numbers in
  the logs that changed are the picture times of §12.3 (a2ui).
- `TestTheUIChannelKeepsKeyEchoLatency`: every run is "within the
  noise". The worst ratio is 0.85 (1.26 before, two `lan` runs
  "close"). The gate's runs differ by small amounts from run to run,
  before and after, for example `lte-driving` run 2 at 94.3 and 93.5 ms
  p50 against its record of 93.5 ms. No change is larger than that
  noise.
- `TestLostServerDatagramsNeverWedgeContinuousTyping` logs 0 to 21 ms
  for 2 lost datagrams, before and after: it varies between runs of the
  same code.

### 12.8 What the fix does not do

- It does not remove the standing queue. While a large instruction
  crosses `train-256k`, the terminal still pays about 1 s (§12.5).
  That is the pacer's question, which waits for real train data
  (G20 (j)).
- It does not stop a retransmission from sending fragments that the
  receiver has. On `train-256k` about half of each transmission still
  drops in the queue. A 1 MiB redraw takes about 3 min at 256 kbit/s,
  where the link's rate alone gives about 33 s [derived: 1,048,576 B at
  32,000 B/s].
- It makes no new rule beyond the order. `Burst`, the frame interval
  and the probe rule are as they were (§9).
