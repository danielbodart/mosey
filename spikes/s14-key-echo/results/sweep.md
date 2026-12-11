# Spike S14: key-echo latency with a GUI surface, results

Made by `S14_FULL=1 go test ./sim -run TestSweep -timeout 0` at commit a7e9b33 on 2026-12-11, in 1h3m35s of wall time on 24 CPUs.
It measures; it does not pass or fail (docs/spec/ui.md §3.9).

- Method: S5's (S5 FINDINGS §3): 10 seeds × 20 virtual minutes for each cell, pooled; the same seeds for every design.
- Profiles: lan, hotel-wifi, train, hsr, lte-driving, each as it is and with a 1 Mbit/s limit each way in the spike's own datagram adapter (drop-tail queue of 32768 bytes [D]).
- Typists: lognormal. No recordings were present in `recordings/`, so the run used S5's log-normal typist only (`typistGaps` of internal/ssp, rewritten).
- Designs: terminal (design 1), shared-nofit (design 2, numbered whole), shared-fit (design 2 with the fit and the hold of ui.md §3.5), separate (design 3, the UI on its own SSP instance on the same UDP path).
- Workloads: none; progress (33 B each 200 ms); list (4,096 B each 2 s); large (16,384 B each 10 s); hostile (16,384 B each 10 ms); flood (the terminal prints without a stop, flow-controlled as screen.md §2.5, and the large surface).
- Keys: one read of the keyboard is one key; its latency is from the read at the client until the client holds a screen that counts it.
- Outage keys are every key typed in an outage window of either link, or whose echo spans one, of any length: hsr's 30–100 ms handover gaps count.

## Key echo by design

shared-fit at UIHold 500ms, UIStarve 5s. Latencies in ms, pooled over the seeds; "overlap" is the keys whose echo the server made while a UI change of more than room.Fragment bytes was not acked; "outage" is the keys typed in an outage or whose echo spans one, left out of the other columns. UI delay is from a surface change at the server until the client holds it or a later change.

| typist | profile | rate | workload | design | keys | p50 | p95 | p99 | overlap keys | overlap p50 | overlap p95 | overlap p99 | outage keys | outage p50 | lost | UI held | UI delay p50 | UI delay p95 | UI delay p99 | down kB/min | up kB/min | dropped |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| lognormal | lan | as is | none | terminal | 49826 | 30 | 40 | 42 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | as is | none | shared-nofit | 49826 | 30 | 40 | 43 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | as is | none | shared-fit | 49826 | 30 | 40 | 42 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | as is | none | separate | 49826 | 30 | 40 | 43 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 252 | 233 | 0 |
| lognormal | lan | as is | progress | shared-nofit | 49826 | 30 | 40 | 43 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 15 | 27 | 28 | 256 | 235 | 0 |
| lognormal | lan | as is | progress | shared-fit | 49826 | 30 | 40 | 41 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 15 | 27 | 28 | 256 | 235 | 0 |
| lognormal | lan | as is | progress | separate | 49826 | 30 | 40 | 42 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 8 | 8 | 8 | 280 | 252 | 0 |
| lognormal | lan | as is | list | shared-nofit | 49826 | 30 | 40 | 44 | 593 | 45 | 59 | 60 | 0 | - | 0 | 5990/5990 | 15 | 27 | 28 | 377 | 232 | 0 |
| lognormal | lan | as is | list | shared-fit | 49826 | 29 | 39 | 40 | 38380 | 29 | 39 | 40 | 0 | - | 0 | 5977/5990 | 1499 | 9591 | 15230 | 322 | 232 | 0 |
| lognormal | lan | as is | list | separate | 49826 | 30 | 40 | 42 | 2661 | 30 | 40 | 41 | 0 | - | 0 | 5990/5990 | 8 | 8 | 8 | 381 | 234 | 0 |
| lognormal | lan | as is | large | shared-nofit | 49826 | 30 | 40 | 42 | 123 | 44 | 58 | 60 | 0 | - | 0 | 1190/1190 | 15 | 26 | 28 | 355 | 232 | 0 |
| lognormal | lan | as is | large | shared-fit | 49826 | 29 | 40 | 42 | 17065 | 28 | 39 | 40 | 0 | - | 0 | 1190/1190 | 1498 | 10049 | 14649 | 350 | 232 | 0 |
| lognormal | lan | as is | large | separate | 49826 | 30 | 40 | 43 | 545 | 30 | 40 | 44 | 0 | - | 0 | 1190/1190 | 8 | 8 | 8 | 355 | 234 | 0 |
| lognormal | lan | as is | hostile | shared-nofit | 49826 | 29 | 39 | 40 | 47035 | 29 | 39 | 40 | 0 | - | 0 | 1199976/1199990 | 12 | 71 | 95 | 44695 | 239 | 0 |
| lognormal | lan | as is | hostile | shared-fit | 49826 | 29 | 39 | 40 | 49812 | 29 | 39 | 40 | 0 | - | 0 | 1196537/1199990 | 1620 | 9862 | 15530 | 1276 | 233 | 0 |
| lognormal | lan | as is | hostile | separate | 49826 | 30 | 40 | 41 | 49826 | 30 | 40 | 41 | 0 | - | 0 | 1199983/1199990 | 50 | 96 | 100 | 10548 | 273 | 0 |
| lognormal | lan | as is | flood | terminal | 49826 | 19 | 28 | 32 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 1811 | 238 | 0 |
| lognormal | lan | as is | flood | shared-nofit | 49826 | 19 | 28 | 34 | 64 | 18 | 28 | 28 | 0 | - | 0 | 1190/1190 | 9 | 19 | 20 | 1925 | 238 | 0 |
| lognormal | lan | as is | flood | shared-fit | 49826 | 19 | 28 | 34 | 26167 | 19 | 28 | 34 | 0 | - | 0 | 1188/1190 | 4397 | 13412 | 20399 | 1911 | 238 | 0 |
| lognormal | lan | as is | flood | separate | 49826 | 19 | 28 | 34 | 541 | 19 | 28 | 34 | 0 | - | 0 | 1190/1190 | 8 | 8 | 8 | 1915 | 239 | 0 |
| lognormal | lan | 1 Mbit/s | none | terminal | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | 1 Mbit/s | none | shared-nofit | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | 1 Mbit/s | none | shared-fit | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | lan | 1 Mbit/s | none | separate | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 252 | 233 | 0 |
| lognormal | lan | 1 Mbit/s | progress | shared-nofit | 49826 | 32 | 42 | 43 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 16 | 28 | 29 | 256 | 235 | 0 |
| lognormal | lan | 1 Mbit/s | progress | shared-fit | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 16 | 28 | 29 | 256 | 235 | 0 |
| lognormal | lan | 1 Mbit/s | progress | separate | 49826 | 32 | 42 | 44 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 9 | 9 | 10 | 280 | 253 | 0 |
| lognormal | lan | 1 Mbit/s | list | shared-nofit | 49826 | 32 | 42 | 69 | 1187 | 62 | 79 | 81 | 0 | - | 0 | 5990/5990 | 51 | 63 | 64 | 379 | 232 | 0 |
| lognormal | lan | 1 Mbit/s | list | shared-fit | 49826 | 31 | 41 | 42 | 38485 | 31 | 41 | 42 | 0 | - | 0 | 5979/5990 | 1528 | 9605 | 15269 | 322 | 232 | 0 |
| lognormal | lan | 1 Mbit/s | list | separate | 49826 | 32 | 42 | 48 | 3569 | 33 | 48 | 58 | 0 | - | 0 | 5990/5990 | 44 | 44 | 45 | 381 | 234 | 0 |
| lognormal | lan | 1 Mbit/s | large | shared-nofit | 49826 | 32 | 42 | 155 | 812 | 135 | 303 | 320 | 0 | - | 0 | 1190/1190 | 156 | 168 | 169 | 410 | 232 | 622 |
| lognormal | lan | 1 Mbit/s | large | shared-fit | 49826 | 32 | 42 | 102 | 17337 | 31 | 42 | 198 | 0 | - | 0 | 1190/1190 | 1632 | 10191 | 14791 | 459 | 232 | 1635 |
| lognormal | lan | 1 Mbit/s | large | separate | 49826 | 32 | 44 | 217 | 1271 | 205 | 272 | 287 | 0 | - | 0 | 1190/1190 | 149 | 149 | 150 | 553 | 234 | 929 |
| lognormal | lan | 1 Mbit/s | hostile | shared-nofit | 49826 | 249 | 331 | 340 | 49826 | 249 | 331 | 340 | 0 | - | 0 | 1199882/1199990 | 233 | 320 | 375 | 5821 | 234 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | shared-fit | 49826 | 32 | 65 | 203 | 49826 | 32 | 65 | 203 | 0 | - | 0 | 1196954/1199990 | 1760 | 9977 | 15643 | 1634 | 235 | 9693 |
| lognormal | lan | 1 Mbit/s | hostile | separate | 49826 | 57 | 161 | 173 | 49826 | 57 | 161 | 173 | 0 | - | 0 | 1199787/1199990 | 263 | 372 | 381 | 4519 | 249 | 0 |
| lognormal | lan | 1 Mbit/s | flood | terminal | 49826 | 25 | 35 | 36 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 1801 | 237 | 0 |
| lognormal | lan | 1 Mbit/s | flood | shared-nofit | 49826 | 33 | 47 | 153 | 784 | 128 | 311 | 327 | 0 | - | 0 | 1190/1190 | 160 | 173 | 177 | 1556 | 238 | 0 |
| lognormal | lan | 1 Mbit/s | flood | shared-fit | 49826 | 28 | 44 | 47 | 27315 | 28 | 43 | 47 | 0 | - | 0 | 1187/1190 | 5150 | 14015 | 20550 | 1799 | 237 | 0 |
| lognormal | lan | 1 Mbit/s | flood | separate | 49826 | 34 | 60 | 249 | 1268 | 236 | 286 | 298 | 0 | - | 0 | 1190/1190 | 149 | 154 | 155 | 1684 | 240 | 10329 |
| lognormal | hotel-wifi | as is | none | terminal | 49329 | 230 | 700 | 925 | 0 | - | - | - | 497 | 4704 | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | hotel-wifi | as is | none | shared-nofit | 49333 | 232 | 707 | 933 | 0 | - | - | - | 493 | 4768 | 0 | 0/0 | - | - | - | 249 | 232 | 0 |
| lognormal | hotel-wifi | as is | none | shared-fit | 49333 | 234 | 705 | 937 | 0 | - | - | - | 493 | 4900 | 0 | 0/0 | - | - | - | 249 | 232 | 0 |
| lognormal | hotel-wifi | as is | none | separate | 49333 | 237 | 708 | 937 | 0 | - | - | - | 493 | 4826 | 0 | 0/0 | - | - | - | 251 | 233 | 0 |
| lognormal | hotel-wifi | as is | progress | shared-nofit | 49328 | 239 | 718 | 953 | 0 | - | - | - | 498 | 5308 | 0 | 59990/59990 | 68 | 496 | 788 | 259 | 234 | 0 |
| lognormal | hotel-wifi | as is | progress | shared-fit | 49328 | 239 | 718 | 956 | 0 | - | - | - | 498 | 5080 | 0 | 59990/59990 | 68 | 495 | 731 | 259 | 234 | 0 |
| lognormal | hotel-wifi | as is | progress | separate | 49327 | 269 | 750 | 975 | 0 | - | - | - | 499 | 5072 | 0 | 59990/59990 | 60 | 495 | 742 | 295 | 249 | 0 |
| lognormal | hotel-wifi | as is | list | shared-nofit | 49335 | 253 | 799 | 1091 | 5703 | 493 | 1150 | 1455 | 491 | 4985 | 0 | 5990/5990 | 89 | 578 | 1412 | 517 | 232 | 0 |
| lognormal | hotel-wifi | as is | list | shared-fit | 49331 | 243 | 848 | 1207 | 29129 | 254 | 936 | 1314 | 495 | 5020 | 0 | 5986/5990 | 800 | 4360 | 7034 | 496 | 232 | 0 |
| lognormal | hotel-wifi | as is | list | separate | 49329 | 248 | 727 | 949 | 7731 | 304 | 775 | 986 | 497 | 4714 | 0 | 5990/5990 | 55 | 546 | 1113 | 527 | 235 | 0 |
| lognormal | hotel-wifi | as is | large | shared-nofit | 49326 | 244 | 761 | 1067 | 1763 | 620 | 1509 | 2129 | 500 | 5286 | 0 | 1190/1190 | 237 | 760 | 1984 | 519 | 232 | 0 |
| lognormal | hotel-wifi | as is | large | shared-fit | 49334 | 242 | 786 | 1150 | 7833 | 283 | 1197 | 1688 | 492 | 5275 | 0 | 1190/1190 | 914 | 4097 | 6958 | 556 | 232 | 0 |
| lognormal | hotel-wifi | as is | large | separate | 49329 | 248 | 725 | 948 | 2107 | 399 | 851 | 1037 | 497 | 5001 | 0 | 1190/1190 | 221 | 633 | 1561 | 629 | 234 | 0 |
| lognormal | hotel-wifi | as is | hostile | shared-nofit | 49308 | 694 | 1548 | 2005 | 49308 | 694 | 1548 | 2005 | 518 | 5382 | 0 | 1199844/1199990 | 608 | 1445 | 2337 | 5239 | 234 | 0 |
| lognormal | hotel-wifi | as is | hostile | shared-fit | 49321 | 291 | 1077 | 1605 | 49321 | 291 | 1077 | 1605 | 505 | 4997 | 0 | 1198870/1199990 | 1109 | 4621 | 7287 | 2598 | 234 | 0 |
| lognormal | hotel-wifi | as is | hostile | separate | 49321 | 428 | 901 | 1098 | 49321 | 428 | 901 | 1098 | 505 | 4874 | 0 | 1199603/1199990 | 630 | 1301 | 1934 | 6286 | 245 | 0 |
| lognormal | hotel-wifi | as is | flood | terminal | 49330 | 236 | 712 | 942 | 0 | - | - | - | 496 | 4785 | 0 | 0/0 | - | - | - | 611 | 235 | 0 |
| lognormal | hotel-wifi | as is | flood | shared-nofit | 49327 | 247 | 763 | 1044 | 1779 | 603 | 1370 | 2066 | 499 | 5137 | 0 | 1190/1190 | 264 | 810 | 2212 | 911 | 235 | 0 |
| lognormal | hotel-wifi | as is | flood | shared-fit | 49338 | 241 | 767 | 1067 | 25466 | 253 | 810 | 1198 | 488 | 5106 | 0 | 1190/1190 | 5337 | 8631 | 11097 | 898 | 235 | 0 |
| lognormal | hotel-wifi | as is | flood | separate | 49324 | 252 | 728 | 953 | 2072 | 400 | 848 | 1020 | 502 | 4804 | 0 | 1190/1190 | 212 | 634 | 2071 | 978 | 237 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | none | terminal | 49327 | 234 | 702 | 934 | 0 | - | - | - | 499 | 4846 | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | none | shared-nofit | 49329 | 237 | 707 | 937 | 0 | - | - | - | 497 | 4954 | 0 | 0/0 | - | - | - | 249 | 232 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | none | shared-fit | 49322 | 234 | 712 | 949 | 0 | - | - | - | 504 | 4811 | 0 | 0/0 | - | - | - | 250 | 232 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | none | separate | 49328 | 240 | 720 | 955 | 0 | - | - | - | 498 | 4666 | 0 | 0/0 | - | - | - | 252 | 233 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | shared-nofit | 49336 | 241 | 724 | 957 | 0 | - | - | - | 490 | 4883 | 0 | 59989/59990 | 71 | 494 | 702 | 259 | 235 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | shared-fit | 49329 | 240 | 719 | 935 | 0 | - | - | - | 497 | 4834 | 0 | 59990/59990 | 70 | 496 | 713 | 259 | 235 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | separate | 49329 | 271 | 751 | 981 | 0 | - | - | - | 497 | 5041 | 0 | 59990/59990 | 61 | 497 | 771 | 295 | 248 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | shared-nofit | 49317 | 266 | 829 | 1160 | 6219 | 505 | 1237 | 1567 | 509 | 4921 | 0 | 5990/5990 | 114 | 606 | 1486 | 525 | 232 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | shared-fit | 49329 | 251 | 868 | 1266 | 29882 | 262 | 965 | 1402 | 497 | 5001 | 0 | 5988/5990 | 828 | 4384 | 7286 | 502 | 232 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | separate | 49324 | 254 | 738 | 968 | 8098 | 318 | 792 | 985 | 502 | 4617 | 0 | 5990/5990 | 80 | 568 | 1045 | 543 | 236 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | shared-nofit | 49318 | 260 | 798 | 1120 | 2107 | 667 | 1472 | 1957 | 508 | 5231 | 0 | 1190/1190 | 278 | 802 | 2130 | 533 | 232 | 2947 |
| lognormal | hotel-wifi | 1 Mbit/s | large | shared-fit | 49328 | 256 | 827 | 1263 | 8951 | 316 | 1274 | 1759 | 498 | 5318 | 0 | 1190/1190 | 1019 | 4486 | 7661 | 560 | 232 | 3781 |
| lognormal | hotel-wifi | 1 Mbit/s | large | separate | 49337 | 256 | 751 | 980 | 2461 | 442 | 924 | 1125 | 489 | 5025 | 0 | 1190/1190 | 283 | 742 | 1340 | 604 | 234 | 1253 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | shared-nofit | 49307 | 837 | 1729 | 2211 | 49307 | 837 | 1729 | 2211 | 519 | 5898 | 0 | 1199819/1199990 | 749 | 1645 | 2516 | 4204 | 234 | 6983 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | shared-fit | 49323 | 329 | 1229 | 1754 | 49322 | 329 | 1229 | 1754 | 503 | 5714 | 0 | 1199180/1199990 | 1300 | 4840 | 7578 | 2277 | 234 | 14008 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | separate | 49313 | 523 | 1029 | 1245 | 49313 | 523 | 1029 | 1245 | 513 | 5324 | 0 | 1199569/1199990 | 765 | 1524 | 2213 | 5041 | 246 | 4089 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | terminal | 49319 | 243 | 722 | 946 | 0 | - | - | - | 507 | 4789 | 0 | 0/0 | - | - | - | 599 | 235 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | shared-nofit | 49334 | 269 | 811 | 1155 | 2264 | 688 | 1545 | 2020 | 492 | 5399 | 0 | 1190/1190 | 307 | 944 | 2022 | 870 | 235 | 5093 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | shared-fit | 49331 | 257 | 800 | 1192 | 25666 | 264 | 863 | 1409 | 495 | 5247 | 0 | 1190/1190 | 5390 | 9132 | 11957 | 877 | 235 | 6801 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | separate | 49330 | 265 | 752 | 992 | 2494 | 458 | 939 | 1162 | 496 | 4814 | 0 | 1190/1190 | 282 | 730 | 2164 | 941 | 237 | 1374 |
| lognormal | train | as is | none | terminal | 46484 | 876 | 2011 | 2530 | 0 | - | - | - | 3342 | 6694 | 0 | 0/0 | - | - | - | 232 | 233 | 0 |
| lognormal | train | as is | none | shared-nofit | 46532 | 871 | 1990 | 2496 | 0 | - | - | - | 3294 | 6450 | 0 | 0/0 | - | - | - | 232 | 232 | 0 |
| lognormal | train | as is | none | shared-fit | 46551 | 879 | 1989 | 2492 | 0 | - | - | - | 3275 | 6632 | 0 | 0/0 | - | - | - | 232 | 232 | 0 |
| lognormal | train | as is | none | separate | 46559 | 875 | 1985 | 2498 | 0 | - | - | - | 3267 | 6407 | 0 | 0/0 | - | - | - | 233 | 234 | 0 |
| lognormal | train | as is | progress | shared-nofit | 46582 | 875 | 2003 | 2532 | 0 | - | - | - | 3244 | 6757 | 0 | 59984/59990 | 299 | 2367 | 16457 | 239 | 234 | 0 |
| lognormal | train | as is | progress | shared-fit | 46508 | 870 | 1985 | 2483 | 0 | - | - | - | 3318 | 6408 | 0 | 59987/59990 | 300 | 2215 | 16459 | 240 | 234 | 0 |
| lognormal | train | as is | progress | separate | 46517 | 935 | 2078 | 2544 | 0 | - | - | - | 3309 | 6709 | 0 | 59874/59990 | 344 | 2337 | 17006 | 260 | 243 | 0 |
| lognormal | train | as is | list | shared-nofit | 46477 | 1033 | 2685 | 3664 | 16486 | 1513 | 3294 | 4326 | 3349 | 7346 | 0 | 5990/5990 | 444 | 3371 | 17351 | 675 | 233 | 0 |
| lognormal | train | as is | list | shared-fit | 46450 | 984 | 2614 | 3422 | 29078 | 1064 | 2843 | 3595 | 3376 | 7453 | 0 | 5990/5990 | 1161 | 5323 | 19776 | 667 | 233 | 0 |
| lognormal | train | as is | list | separate | 46503 | 954 | 2082 | 2560 | 17090 | 1084 | 2185 | 2628 | 3323 | 6539 | 0 | 5984/5990 | 367 | 3024 | 16388 | 725 | 237 | 0 |
| lognormal | train | as is | large | shared-nofit | 46546 | 945 | 2263 | 2990 | 3754 | 1773 | 3394 | 3981 | 3280 | 7001 | 0 | 1190/1190 | 618 | 2797 | 14261 | 677 | 232 | 0 |
| lognormal | train | as is | large | shared-fit | 46501 | 922 | 2241 | 2980 | 6186 | 1213 | 3124 | 3862 | 3325 | 7457 | 0 | 1190/1190 | 1049 | 4342 | 19022 | 739 | 233 | 0 |
| lognormal | train | as is | large | separate | 46544 | 921 | 2066 | 2572 | 4190 | 1123 | 2287 | 2708 | 3282 | 6606 | 0 | 1189/1190 | 558 | 2391 | 14069 | 686 | 235 | 0 |
| lognormal | train | as is | hostile | shared-nofit | 46332 | 1648 | 3278 | 4196 | 46332 | 1648 | 3278 | 4196 | 3494 | 7321 | 0 | 1199659/1199990 | 1424 | 4246 | 17741 | 3589 | 233 | 0 |
| lognormal | train | as is | hostile | shared-fit | 46395 | 1161 | 2903 | 3764 | 46395 | 1161 | 2903 | 3764 | 3431 | 6933 | 0 | 1197523/1199990 | 1765 | 6170 | 21352 | 2538 | 233 | 0 |
| lognormal | train | as is | hostile | separate | 46466 | 1205 | 2317 | 2752 | 46466 | 1205 | 2317 | 2752 | 3360 | 6791 | 0 | 1198373/1199990 | 1468 | 4212 | 19292 | 4171 | 240 | 0 |
| lognormal | train | as is | flood | terminal | 46478 | 877 | 1994 | 2522 | 0 | - | - | - | 3348 | 6512 | 0 | 0/0 | - | - | - | 422 | 234 | 0 |
| lognormal | train | as is | flood | shared-nofit | 46481 | 950 | 2262 | 3002 | 3857 | 1701 | 3383 | 4268 | 3345 | 7118 | 0 | 1190/1190 | 662 | 2971 | 14176 | 889 | 234 | 0 |
| lognormal | train | as is | flood | shared-fit | 46469 | 922 | 2286 | 3101 | 23162 | 975 | 2548 | 3496 | 3357 | 6967 | 0 | 1190/1190 | 5500 | 9320 | 25825 | 890 | 234 | 0 |
| lognormal | train | as is | flood | separate | 46497 | 921 | 2070 | 2577 | 4173 | 1168 | 2316 | 2786 | 3329 | 6900 | 0 | 1189/1190 | 592 | 2447 | 13369 | 876 | 236 | 0 |
| lognormal | train | 1 Mbit/s | none | terminal | 46556 | 881 | 1998 | 2484 | 0 | - | - | - | 3270 | 6587 | 0 | 0/0 | - | - | - | 232 | 232 | 0 |
| lognormal | train | 1 Mbit/s | none | shared-nofit | 46542 | 873 | 1997 | 2492 | 0 | - | - | - | 3284 | 6469 | 0 | 0/0 | - | - | - | 232 | 232 | 0 |
| lognormal | train | 1 Mbit/s | none | shared-fit | 46561 | 884 | 2008 | 2489 | 0 | - | - | - | 3265 | 6541 | 0 | 0/0 | - | - | - | 232 | 232 | 0 |
| lognormal | train | 1 Mbit/s | none | separate | 46560 | 876 | 2015 | 2496 | 0 | - | - | - | 3266 | 6420 | 0 | 0/0 | - | - | - | 234 | 234 | 0 |
| lognormal | train | 1 Mbit/s | progress | shared-nofit | 46508 | 884 | 2024 | 2535 | 0 | - | - | - | 3318 | 6659 | 0 | 59988/59990 | 304 | 2423 | 16577 | 239 | 234 | 0 |
| lognormal | train | 1 Mbit/s | progress | shared-fit | 46525 | 878 | 2015 | 2520 | 0 | - | - | - | 3301 | 6534 | 0 | 59990/59990 | 302 | 2338 | 16550 | 239 | 234 | 0 |
| lognormal | train | 1 Mbit/s | progress | separate | 46526 | 940 | 2050 | 2535 | 0 | - | - | - | 3300 | 6779 | 0 | 59919/59990 | 343 | 2465 | 16457 | 260 | 243 | 0 |
| lognormal | train | 1 Mbit/s | list | shared-nofit | 46470 | 1052 | 2666 | 3493 | 16531 | 1555 | 3190 | 4013 | 3356 | 7469 | 0 | 5990/5990 | 452 | 3277 | 18197 | 682 | 233 | 0 |
| lognormal | train | 1 Mbit/s | list | shared-fit | 46438 | 1004 | 2648 | 3429 | 30481 | 1086 | 2863 | 3603 | 3388 | 6788 | 0 | 5983/5990 | 1225 | 5567 | 20455 | 674 | 233 | 0 |
| lognormal | train | 1 Mbit/s | list | separate | 46509 | 957 | 2107 | 2564 | 17291 | 1086 | 2197 | 2677 | 3317 | 6843 | 0 | 5984/5990 | 382 | 3250 | 16839 | 735 | 237 | 0 |
| lognormal | train | 1 Mbit/s | large | shared-nofit | 46501 | 949 | 2302 | 3090 | 4178 | 1803 | 3451 | 4187 | 3325 | 7199 | 0 | 1190/1190 | 670 | 3036 | 17910 | 688 | 232 | 531 |
| lognormal | train | 1 Mbit/s | large | shared-fit | 46486 | 948 | 2363 | 3221 | 6879 | 1330 | 3347 | 4133 | 3340 | 7356 | 0 | 1190/1190 | 1134 | 4495 | 17685 | 744 | 233 | 1026 |
| lognormal | train | 1 Mbit/s | large | separate | 46491 | 933 | 2066 | 2532 | 4505 | 1210 | 2292 | 2685 | 3335 | 6929 | 0 | 1189/1190 | 528 | 2600 | 14415 | 705 | 235 | 43 |
| lognormal | train | 1 Mbit/s | hostile | shared-nofit | 46244 | 1741 | 3372 | 4225 | 46244 | 1741 | 3372 | 4225 | 3582 | 7039 | 0 | 1199636/1199990 | 1516 | 4378 | 18023 | 3478 | 234 | 397 |
| lognormal | train | 1 Mbit/s | hostile | shared-fit | 46391 | 1207 | 3017 | 3871 | 46391 | 1207 | 3017 | 3871 | 3435 | 7133 | 0 | 1197060/1199990 | 1847 | 6386 | 20842 | 2529 | 234 | 1670 |
| lognormal | train | 1 Mbit/s | hostile | separate | 46457 | 1268 | 2361 | 2794 | 46457 | 1268 | 2361 | 2794 | 3369 | 6666 | 0 | 1197805/1199990 | 1556 | 4343 | 17927 | 4020 | 241 | 30 |
| lognormal | train | 1 Mbit/s | flood | terminal | 46545 | 884 | 2022 | 2536 | 0 | - | - | - | 3281 | 6604 | 0 | 0/0 | - | - | - | 420 | 234 | 0 |
| lognormal | train | 1 Mbit/s | flood | shared-nofit | 46539 | 962 | 2334 | 3128 | 4324 | 1851 | 3569 | 4660 | 3287 | 8051 | 0 | 1190/1190 | 696 | 3303 | 19142 | 906 | 234 | 1634 |
| lognormal | train | 1 Mbit/s | flood | shared-fit | 46469 | 938 | 2269 | 3111 | 23102 | 994 | 2528 | 3478 | 3357 | 7155 | 0 | 1190/1190 | 5557 | 9383 | 22202 | 908 | 234 | 1444 |
| lognormal | train | 1 Mbit/s | flood | separate | 46498 | 946 | 2087 | 2593 | 4385 | 1243 | 2314 | 2772 | 3328 | 6550 | 0 | 1189/1190 | 602 | 2709 | 14320 | 888 | 236 | 0 |
| lognormal | hsr | as is | none | terminal | 43248 | 637 | 918 | 1042 | 0 | - | - | - | 6578 | 799 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | as is | none | shared-nofit | 43264 | 635 | 915 | 1044 | 0 | - | - | - | 6562 | 810 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | as is | none | shared-fit | 43295 | 635 | 917 | 1046 | 0 | - | - | - | 6531 | 809 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | as is | none | separate | 43329 | 635 | 915 | 1041 | 0 | - | - | - | 6497 | 806 | 0 | 0/0 | - | - | - | 247 | 233 | 0 |
| lognormal | hsr | as is | progress | shared-nofit | 43245 | 639 | 922 | 1047 | 0 | - | - | - | 6581 | 805 | 0 | 59988/59990 | 322 | 590 | 5634 | 252 | 234 | 0 |
| lognormal | hsr | as is | progress | shared-fit | 43344 | 637 | 922 | 1054 | 0 | - | - | - | 6482 | 798 | 0 | 59987/59990 | 323 | 589 | 5664 | 252 | 234 | 0 |
| lognormal | hsr | as is | progress | separate | 43152 | 656 | 933 | 1062 | 0 | - | - | - | 6674 | 823 | 0 | 59988/59990 | 326 | 597 | 5793 | 273 | 247 | 0 |
| lognormal | hsr | as is | list | shared-nofit | 42727 | 676 | 1151 | 1579 | 11564 | 862 | 1458 | 1984 | 7099 | 914 | 0 | 5990/5990 | 365 | 1183 | 6112 | 493 | 232 | 0 |
| lognormal | hsr | as is | list | shared-fit | 43205 | 644 | 976 | 1295 | 35409 | 655 | 996 | 1335 | 6621 | 835 | 0 | 5972/5990 | 1866 | 9914 | 15115 | 416 | 233 | 0 |
| lognormal | hsr | as is | list | separate | 43167 | 652 | 929 | 1064 | 12061 | 679 | 952 | 1092 | 6659 | 815 | 0 | 5990/5990 | 302 | 644 | 5927 | 662 | 238 | 0 |
| lognormal | hsr | as is | large | shared-nofit | 43151 | 649 | 986 | 1364 | 2850 | 922 | 1697 | 2095 | 6675 | 830 | 0 | 1190/1190 | 437 | 1423 | 5146 | 481 | 232 | 0 |
| lognormal | hsr | as is | large | shared-fit | 43220 | 641 | 951 | 1245 | 15109 | 659 | 1051 | 1503 | 6606 | 827 | 0 | 1190/1190 | 2023 | 10243 | 14415 | 513 | 232 | 0 |
| lognormal | hsr | as is | large | separate | 43286 | 639 | 922 | 1053 | 2997 | 681 | 963 | 1151 | 6540 | 815 | 0 | 1190/1190 | 371 | 975 | 5129 | 549 | 235 | 0 |
| lognormal | hsr | as is | hostile | shared-nofit | 40355 | 961 | 1788 | 2239 | 40355 | 961 | 1788 | 2239 | 9471 | 1319 | 0 | 1199831/1199990 | 744 | 1895 | 6414 | 3023 | 234 | 0 |
| lognormal | hsr | as is | hostile | shared-fit | 42980 | 655 | 1060 | 1609 | 42980 | 655 | 1060 | 1609 | 6846 | 848 | 0 | 1195265/1199990 | 2249 | 10770 | 16846 | 1422 | 234 | 0 |
| lognormal | hsr | as is | hostile | separate | 42915 | 702 | 976 | 1104 | 42915 | 702 | 976 | 1104 | 6911 | 857 | 0 | 1199494/1199990 | 788 | 1750 | 6707 | 3513 | 246 | 0 |
| lognormal | hsr | as is | flood | terminal | 43280 | 634 | 918 | 1043 | 0 | - | - | - | 6546 | 801 | 0 | 0/0 | - | - | - | 409 | 234 | 0 |
| lognormal | hsr | as is | flood | shared-nofit | 43190 | 646 | 986 | 1391 | 2876 | 932 | 1755 | 2255 | 6636 | 843 | 0 | 1190/1190 | 455 | 1509 | 5085 | 640 | 234 | 0 |
| lognormal | hsr | as is | flood | shared-fit | 43202 | 639 | 945 | 1197 | 26074 | 652 | 972 | 1319 | 6624 | 814 | 0 | 1187/1190 | 5525 | 14086 | 19947 | 660 | 234 | 0 |
| lognormal | hsr | as is | flood | separate | 43273 | 641 | 921 | 1058 | 2992 | 678 | 967 | 1177 | 6553 | 805 | 0 | 1190/1190 | 372 | 943 | 5216 | 709 | 236 | 0 |
| lognormal | hsr | 1 Mbit/s | none | terminal | 43270 | 640 | 924 | 1058 | 0 | - | - | - | 6556 | 808 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | 1 Mbit/s | none | shared-nofit | 43303 | 640 | 920 | 1050 | 0 | - | - | - | 6523 | 813 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | 1 Mbit/s | none | shared-fit | 43318 | 637 | 920 | 1041 | 0 | - | - | - | 6508 | 811 | 0 | 0/0 | - | - | - | 245 | 232 | 0 |
| lognormal | hsr | 1 Mbit/s | none | separate | 43280 | 638 | 921 | 1051 | 0 | - | - | - | 6546 | 814 | 0 | 0/0 | - | - | - | 247 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | shared-nofit | 43256 | 639 | 924 | 1061 | 0 | - | - | - | 6570 | 804 | 0 | 59987/59990 | 326 | 591 | 5631 | 252 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | shared-fit | 43261 | 640 | 926 | 1060 | 0 | - | - | - | 6565 | 804 | 0 | 59987/59990 | 324 | 591 | 5719 | 252 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | separate | 43179 | 659 | 942 | 1079 | 0 | - | - | - | 6647 | 825 | 0 | 59987/59990 | 328 | 604 | 5847 | 274 | 247 | 0 |
| lognormal | hsr | 1 Mbit/s | list | shared-nofit | 42742 | 686 | 1184 | 1601 | 12077 | 877 | 1481 | 1942 | 7084 | 940 | 0 | 5990/5990 | 382 | 1268 | 5965 | 498 | 233 | 0 |
| lognormal | hsr | 1 Mbit/s | list | shared-fit | 43184 | 650 | 984 | 1317 | 35539 | 660 | 1002 | 1359 | 6642 | 844 | 0 | 5985/5990 | 1956 | 10386 | 15812 | 420 | 233 | 0 |
| lognormal | hsr | 1 Mbit/s | list | separate | 43134 | 662 | 941 | 1076 | 12403 | 686 | 965 | 1116 | 6692 | 820 | 0 | 5990/5990 | 314 | 676 | 6034 | 667 | 238 | 0 |
| lognormal | hsr | 1 Mbit/s | large | shared-nofit | 43039 | 656 | 1029 | 1473 | 3291 | 996 | 1758 | 2291 | 6787 | 855 | 0 | 1190/1190 | 521 | 1555 | 5695 | 505 | 232 | 0 |
| lognormal | hsr | 1 Mbit/s | large | shared-fit | 43155 | 648 | 975 | 1384 | 15711 | 666 | 1147 | 1652 | 6671 | 835 | 0 | 1189/1190 | 2148 | 10729 | 15952 | 534 | 232 | 0 |
| lognormal | hsr | 1 Mbit/s | large | separate | 43158 | 653 | 941 | 1080 | 3353 | 736 | 1036 | 1224 | 6668 | 820 | 0 | 1190/1190 | 448 | 1066 | 5262 | 557 | 235 | 2 |
| lognormal | hsr | 1 Mbit/s | hostile | shared-nofit | 39398 | 1105 | 1971 | 2423 | 39398 | 1105 | 1971 | 2423 | 10428 | 1556 | 0 | 1199690/1199990 | 885 | 2098 | 6962 | 2826 | 234 | 14 |
| lognormal | hsr | 1 Mbit/s | hostile | shared-fit | 42792 | 673 | 1148 | 1727 | 42792 | 673 | 1148 | 1727 | 7034 | 883 | 0 | 1195711/1199990 | 2345 | 10687 | 17454 | 1392 | 234 | 13 |
| lognormal | hsr | 1 Mbit/s | hostile | separate | 42358 | 771 | 1063 | 1203 | 42358 | 771 | 1063 | 1203 | 7468 | 921 | 0 | 1199534/1199990 | 924 | 1975 | 6847 | 3298 | 247 | 0 |
| lognormal | hsr | 1 Mbit/s | flood | terminal | 43304 | 639 | 920 | 1047 | 0 | - | - | - | 6522 | 804 | 0 | 0/0 | - | - | - | 408 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | flood | shared-nofit | 43026 | 656 | 1036 | 1547 | 3413 | 1007 | 1825 | 2272 | 6800 | 843 | 0 | 1190/1190 | 554 | 1621 | 5161 | 661 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | flood | shared-fit | 43151 | 646 | 963 | 1307 | 26054 | 654 | 1004 | 1448 | 6675 | 820 | 0 | 1186/1190 | 5627 | 14693 | 19783 | 676 | 234 | 0 |
| lognormal | hsr | 1 Mbit/s | flood | separate | 43174 | 654 | 943 | 1072 | 3407 | 740 | 1017 | 1141 | 6652 | 821 | 0 | 1190/1190 | 453 | 1087 | 5387 | 718 | 237 | 22 |
| lognormal | lte-driving | as is | none | terminal | 49826 | 97 | 294 | 4882 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | as is | none | shared-nofit | 49826 | 97 | 294 | 4882 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | as is | none | shared-fit | 49826 | 97 | 293 | 4882 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | as is | none | separate | 49826 | 97 | 296 | 4870 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 249 | 233 | 0 |
| lognormal | lte-driving | as is | progress | shared-nofit | 49826 | 98 | 293 | 5003 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 51 | 126 | 4788 | 256 | 235 | 0 |
| lognormal | lte-driving | as is | progress | shared-fit | 49826 | 98 | 293 | 5020 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 51 | 126 | 4788 | 256 | 235 | 0 |
| lognormal | lte-driving | as is | progress | separate | 49826 | 97 | 299 | 4970 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 39 | 101 | 4943 | 279 | 252 | 0 |
| lognormal | lte-driving | as is | list | shared-nofit | 49826 | 98 | 320 | 5689 | 3827 | 178 | 11749 | 15620 | 0 | - | 0 | 5990/5990 | 55 | 145 | 5743 | 407 | 232 | 0 |
| lognormal | lte-driving | as is | list | shared-fit | 49826 | 94 | 300 | 5417 | 39315 | 93 | 366 | 6879 | 0 | - | 0 | 5977/5990 | 1681 | 11373 | 18906 | 381 | 232 | 0 |
| lognormal | lte-driving | as is | list | separate | 49826 | 97 | 305 | 5500 | 5766 | 103 | 9523 | 15055 | 0 | - | 0 | 5990/5990 | 43 | 107 | 6030 | 402 | 234 | 0 |
| lognormal | lte-driving | as is | large | shared-nofit | 49826 | 98 | 319 | 5876 | 1648 | 2357 | 16265 | 17514 | 0 | - | 0 | 1190/1190 | 71 | 236 | 2606 | 420 | 232 | 0 |
| lognormal | lte-driving | as is | large | shared-fit | 49826 | 96 | 311 | 5103 | 18132 | 93 | 1370 | 11861 | 0 | - | 0 | 1190/1190 | 1636 | 11217 | 16548 | 476 | 232 | 0 |
| lognormal | lte-driving | as is | large | separate | 49826 | 97 | 317 | 5673 | 2045 | 662 | 15436 | 16102 | 0 | - | 0 | 1190/1190 | 60 | 232 | 2606 | 504 | 234 | 0 |
| lognormal | lte-driving | as is | hostile | shared-nofit | 49826 | 158 | 528 | 7492 | 49826 | 158 | 528 | 7492 | 0 | - | 0 | 1199944/1199990 | 120 | 469 | 7693 | 8479 | 235 | 0 |
| lognormal | lte-driving | as is | hostile | shared-fit | 49826 | 93 | 321 | 5642 | 49826 | 93 | 321 | 5642 | 0 | - | 0 | 1196572/1199990 | 1864 | 11596 | 19397 | 1966 | 234 | 0 |
| lognormal | lte-driving | as is | hostile | separate | 49826 | 99 | 394 | 6677 | 49826 | 99 | 394 | 6677 | 0 | - | 0 | 1199906/1199990 | 159 | 569 | 7324 | 5801 | 253 | 0 |
| lognormal | lte-driving | as is | flood | terminal | 49826 | 98 | 304 | 5524 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 736 | 236 | 0 |
| lognormal | lte-driving | as is | flood | shared-nofit | 49826 | 99 | 327 | 6348 | 1671 | 2301 | 16196 | 17499 | 0 | - | 0 | 1190/1190 | 75 | 277 | 2631 | 903 | 236 | 0 |
| lognormal | lte-driving | as is | flood | shared-fit | 49826 | 97 | 305 | 5598 | 28954 | 96 | 665 | 9376 | 0 | - | 0 | 1187/1190 | 5076 | 15070 | 20651 | 903 | 235 | 0 |
| lognormal | lte-driving | as is | flood | separate | 49826 | 99 | 330 | 6195 | 2043 | 689 | 15436 | 16121 | 0 | - | 0 | 1190/1190 | 60 | 232 | 2631 | 990 | 237 | 0 |
| lognormal | lte-driving | 1 Mbit/s | none | terminal | 49826 | 99 | 295 | 4859 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | 1 Mbit/s | none | shared-nofit | 49826 | 99 | 295 | 4859 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | 1 Mbit/s | none | shared-fit | 49826 | 99 | 296 | 4859 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 247 | 232 | 0 |
| lognormal | lte-driving | 1 Mbit/s | none | separate | 49826 | 99 | 294 | 4861 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 249 | 234 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | shared-nofit | 49826 | 100 | 300 | 5044 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 53 | 131 | 4795 | 256 | 235 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | shared-fit | 49826 | 100 | 301 | 5044 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 53 | 130 | 4795 | 256 | 235 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | separate | 49826 | 99 | 301 | 4914 | 0 | - | - | - | 0 | - | 0 | 59990/59990 | 41 | 104 | 4943 | 278 | 252 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | shared-nofit | 49826 | 100 | 325 | 5717 | 4561 | 188 | 10593 | 15539 | 0 | - | 0 | 5990/5990 | 88 | 197 | 6021 | 413 | 232 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | shared-fit | 49826 | 95 | 303 | 5366 | 39496 | 95 | 374 | 6856 | 0 | - | 0 | 5977/5990 | 1715 | 11400 | 18928 | 392 | 232 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | separate | 49826 | 100 | 317 | 5524 | 6512 | 106 | 8751 | 15022 | 0 | - | 0 | 5990/5990 | 76 | 125 | 6037 | 405 | 234 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | shared-nofit | 49826 | 100 | 356 | 5878 | 2223 | 443 | 15729 | 17460 | 0 | - | 0 | 1190/1190 | 195 | 282 | 2606 | 465 | 232 | 1028 |
| lognormal | lte-driving | 1 Mbit/s | large | shared-fit | 49826 | 99 | 333 | 5124 | 18409 | 95 | 1324 | 11792 | 0 | - | 0 | 1190/1190 | 1737 | 11336 | 16662 | 530 | 232 | 4796 |
| lognormal | lte-driving | 1 Mbit/s | large | separate | 49826 | 100 | 348 | 5683 | 2620 | 334 | 15094 | 16058 | 0 | - | 0 | 1190/1190 | 181 | 264 | 2606 | 624 | 235 | 7164 |
| lognormal | lte-driving | 1 Mbit/s | hostile | shared-nofit | 49826 | 350 | 633 | 7694 | 49826 | 350 | 633 | 7694 | 0 | - | 0 | 1199872/1199990 | 315 | 618 | 7843 | 4513 | 235 | 1084 |
| lognormal | lte-driving | 1 Mbit/s | hostile | shared-fit | 49826 | 97 | 346 | 5662 | 49826 | 97 | 346 | 5662 | 0 | - | 0 | 1196424/1199990 | 1986 | 11753 | 19513 | 1673 | 235 | 10017 |
| lognormal | lte-driving | 1 Mbit/s | hostile | separate | 49826 | 158 | 442 | 7211 | 49826 | 158 | 442 | 7211 | 0 | - | 0 | 1199711/1199990 | 401 | 736 | 7952 | 4311 | 253 | 1161 |
| lognormal | lte-driving | 1 Mbit/s | flood | terminal | 49826 | 106 | 315 | 5540 | 0 | - | - | - | 0 | - | 0 | 0/0 | - | - | - | 724 | 235 | 0 |
| lognormal | lte-driving | 1 Mbit/s | flood | shared-nofit | 49826 | 107 | 371 | 6339 | 2252 | 422 | 15654 | 17427 | 0 | - | 0 | 1190/1190 | 203 | 317 | 2631 | 927 | 235 | 427 |
| lognormal | lte-driving | 1 Mbit/s | flood | shared-fit | 49826 | 105 | 329 | 5495 | 28971 | 104 | 705 | 9394 | 0 | - | 0 | 1187/1190 | 5197 | 15099 | 20624 | 953 | 235 | 460 |
| lognormal | lte-driving | 1 Mbit/s | flood | separate | 49826 | 108 | 361 | 6190 | 2616 | 341 | 15047 | 16041 | 0 | - | 0 | 1190/1190 | 182 | 264 | 2631 | 1078 | 238 | 8449 |

## UIHold sweep (shared-fit)

UIStarve 5s. "big" is the UI changes of more than one fragment that the fit let go.

| typist | profile | rate | workload | UIHold | UIStarve | keys | p50 | p95 | p99 | overlap keys | overlap p95 | overlap p99 | UI delay p50 | UI delay p95 | UI delay p99 | big | starved |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| lognormal | lan | as is | none | 500ms | 5s | 49826 | 30 | 40 | 42 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | lan | as is | progress | 0s | 5s | 49826 | 30 | 40 | 42 | 0 | - | - | 15 | 27 | 28 | 0 | 0 |
| lognormal | lan | as is | progress | 250ms | 5s | 49826 | 30 | 40 | 41 | 0 | - | - | 15 | 27 | 28 | 0 | 0 |
| lognormal | lan | as is | progress | 500ms | 5s | 49826 | 30 | 40 | 41 | 0 | - | - | 15 | 27 | 28 | 0 | 0 |
| lognormal | lan | as is | progress | 1s | 5s | 49826 | 30 | 40 | 41 | 0 | - | - | 15 | 27 | 28 | 0 | 0 |
| lognormal | lan | as is | progress | 2s | 5s | 49826 | 30 | 40 | 42 | 0 | - | - | 15 | 27 | 28 | 0 | 0 |
| lognormal | lan | as is | list | 0s | 5s | 49826 | 30 | 40 | 44 | 581 | 59 | 60 | 14 | 27 | 28 | 5990 | 0 |
| lognormal | lan | as is | list | 250ms | 5s | 49826 | 29 | 40 | 45 | 14335 | 40 | 55 | 192 | 1682 | 2777 | 5802 | 0 |
| lognormal | lan | as is | list | 500ms | 5s | 49826 | 29 | 39 | 40 | 38380 | 39 | 40 | 1499 | 9591 | 15230 | 3371 | 0 |
| lognormal | lan | as is | list | 1s | 5s | 49826 | 29 | 39 | 40 | 43688 | 39 | 40 | 3528 | 19816 | 29590 | 2311 | 0 |
| lognormal | lan | as is | list | 2s | 5s | 49826 | 29 | 39 | 40 | 47738 | 39 | 40 | 6471 | 28900 | 43212 | 1291 | 0 |
| lognormal | lan | as is | large | 0s | 5s | 49826 | 30 | 40 | 42 | 118 | 58 | 60 | 15 | 27 | 28 | 1190 | 0 |
| lognormal | lan | as is | large | 250ms | 5s | 49826 | 30 | 40 | 43 | 2985 | 40 | 55 | 222 | 1654 | 2811 | 1190 | 0 |
| lognormal | lan | as is | large | 500ms | 5s | 49826 | 29 | 40 | 42 | 17065 | 39 | 40 | 1498 | 10049 | 14649 | 1130 | 0 |
| lognormal | lan | as is | large | 1s | 5s | 49826 | 29 | 39 | 40 | 27882 | 39 | 40 | 3788 | 19842 | 30231 | 935 | 0 |
| lognormal | lan | as is | large | 2s | 5s | 49826 | 29 | 39 | 40 | 32201 | 39 | 40 | 6043 | 29087 | 42108 | 790 | 0 |
| lognormal | lan | as is | hostile | 0s | 5s | 49826 | 29 | 39 | 40 | 47414 | 39 | 40 | 12 | 71 | 95 | 518089 | 0 |
| lognormal | lan | as is | hostile | 250ms | 5s | 49826 | 29 | 40 | 54 | 49705 | 40 | 54 | 261 | 1760 | 2871 | 23238 | 0 |
| lognormal | lan | as is | hostile | 500ms | 5s | 49826 | 29 | 39 | 40 | 49812 | 39 | 40 | 1620 | 9862 | 15530 | 7925 | 0 |
| lognormal | lan | as is | hostile | 1s | 5s | 49826 | 28 | 39 | 40 | 49823 | 39 | 40 | 3912 | 20250 | 29934 | 3228 | 0 |
| lognormal | lan | as is | hostile | 2s | 5s | 49826 | 29 | 39 | 40 | 49824 | 39 | 40 | 6518 | 29048 | 43542 | 1301 | 0 |
| lognormal | lan | 1 Mbit/s | none | 500ms | 5s | 49826 | 32 | 42 | 44 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | lan | 1 Mbit/s | progress | 0s | 5s | 49826 | 32 | 42 | 43 | 0 | - | - | 16 | 28 | 29 | 0 | 0 |
| lognormal | lan | 1 Mbit/s | progress | 250ms | 5s | 49826 | 32 | 42 | 43 | 0 | - | - | 16 | 28 | 29 | 0 | 0 |
| lognormal | lan | 1 Mbit/s | progress | 500ms | 5s | 49826 | 32 | 42 | 44 | 0 | - | - | 16 | 28 | 29 | 0 | 0 |
| lognormal | lan | 1 Mbit/s | progress | 1s | 5s | 49826 | 32 | 42 | 44 | 0 | - | - | 16 | 28 | 29 | 0 | 0 |
| lognormal | lan | 1 Mbit/s | progress | 2s | 5s | 49826 | 32 | 42 | 44 | 0 | - | - | 16 | 28 | 29 | 0 | 0 |
| lognormal | lan | 1 Mbit/s | list | 0s | 5s | 49826 | 32 | 42 | 69 | 1182 | 79 | 82 | 51 | 62 | 64 | 5990 | 0 |
| lognormal | lan | 1 Mbit/s | list | 250ms | 5s | 49826 | 32 | 42 | 65 | 15000 | 57 | 77 | 228 | 1724 | 2857 | 5796 | 0 |
| lognormal | lan | 1 Mbit/s | list | 500ms | 5s | 49826 | 31 | 41 | 42 | 38485 | 41 | 42 | 1528 | 9605 | 15269 | 3378 | 0 |
| lognormal | lan | 1 Mbit/s | list | 1s | 5s | 49826 | 31 | 41 | 42 | 43720 | 41 | 42 | 3561 | 19853 | 29626 | 2311 | 0 |
| lognormal | lan | 1 Mbit/s | list | 2s | 5s | 49826 | 31 | 41 | 42 | 47754 | 41 | 42 | 6507 | 28935 | 43268 | 1292 | 0 |
| lognormal | lan | 1 Mbit/s | large | 0s | 5s | 49826 | 32 | 42 | 157 | 813 | 303 | 320 | 156 | 168 | 169 | 1190 | 0 |
| lognormal | lan | 1 Mbit/s | large | 250ms | 5s | 49826 | 32 | 42 | 142 | 3646 | 258 | 312 | 364 | 1804 | 2953 | 1190 | 0 |
| lognormal | lan | 1 Mbit/s | large | 500ms | 5s | 49826 | 32 | 42 | 102 | 17337 | 42 | 198 | 1632 | 10191 | 14791 | 1130 | 0 |
| lognormal | lan | 1 Mbit/s | large | 1s | 5s | 49826 | 31 | 42 | 43 | 27953 | 41 | 42 | 3930 | 19984 | 30354 | 934 | 0 |
| lognormal | lan | 1 Mbit/s | large | 2s | 5s | 49826 | 31 | 41 | 42 | 32200 | 41 | 42 | 6161 | 29222 | 42250 | 791 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 0s | 5s | 49826 | 249 | 332 | 341 | 49826 | 332 | 341 | 233 | 320 | 375 | 64788 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 250ms | 5s | 49826 | 35 | 173 | 202 | 49826 | 173 | 202 | 417 | 1890 | 2995 | 23001 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 500ms | 5s | 49826 | 32 | 65 | 203 | 49826 | 65 | 203 | 1760 | 9977 | 15643 | 7929 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 1s | 5s | 49826 | 31 | 42 | 80 | 49826 | 42 | 80 | 4053 | 20396 | 30075 | 3228 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 2s | 5s | 49826 | 31 | 41 | 42 | 49826 | 41 | 42 | 6660 | 29190 | 43684 | 1301 | 0 |
| lognormal | hotel-wifi | as is | none | 500ms | 5s | 49333 | 234 | 705 | 937 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | hotel-wifi | as is | progress | 0s | 5s | 49318 | 238 | 713 | 939 | 0 | - | - | 68 | 496 | 720 | 0 | 0 |
| lognormal | hotel-wifi | as is | progress | 250ms | 5s | 49327 | 235 | 715 | 943 | 0 | - | - | 68 | 495 | 714 | 0 | 0 |
| lognormal | hotel-wifi | as is | progress | 500ms | 5s | 49328 | 239 | 718 | 956 | 0 | - | - | 68 | 495 | 731 | 0 | 0 |
| lognormal | hotel-wifi | as is | progress | 1s | 5s | 49320 | 239 | 721 | 955 | 0 | - | - | 68 | 495 | 721 | 0 | 0 |
| lognormal | hotel-wifi | as is | progress | 2s | 5s | 49324 | 240 | 718 | 950 | 0 | - | - | 68 | 495 | 715 | 0 | 0 |
| lognormal | hotel-wifi | as is | list | 0s | 5s | 49325 | 258 | 821 | 1157 | 6084 | 1250 | 1662 | 87 | 590 | 1479 | 5954 | 0 |
| lognormal | hotel-wifi | as is | list | 250ms | 5s | 49328 | 252 | 816 | 1120 | 11835 | 1036 | 1412 | 294 | 1257 | 2587 | 5930 | 0 |
| lognormal | hotel-wifi | as is | list | 500ms | 5s | 49331 | 243 | 848 | 1207 | 29129 | 936 | 1314 | 800 | 4360 | 7034 | 4819 | 0 |
| lognormal | hotel-wifi | as is | list | 1s | 5s | 49322 | 229 | 709 | 949 | 43690 | 719 | 961 | 3671 | 19113 | 28265 | 2308 | 0 |
| lognormal | hotel-wifi | as is | list | 2s | 5s | 49333 | 233 | 711 | 946 | 47521 | 713 | 948 | 6945 | 29679 | 43395 | 1257 | 0 |
| lognormal | hotel-wifi | as is | large | 0s | 5s | 49327 | 245 | 762 | 1067 | 1763 | 1486 | 2163 | 257 | 818 | 2015 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 250ms | 5s | 49332 | 245 | 760 | 1035 | 2823 | 1266 | 1859 | 442 | 1381 | 2492 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 500ms | 5s | 49334 | 242 | 786 | 1150 | 7833 | 1197 | 1688 | 914 | 4097 | 6958 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 1s | 5s | 49328 | 232 | 716 | 956 | 27731 | 730 | 972 | 4080 | 19746 | 30944 | 942 | 0 |
| lognormal | hotel-wifi | as is | large | 2s | 5s | 49314 | 231 | 712 | 944 | 32772 | 717 | 948 | 6626 | 30480 | 42589 | 778 | 0 |
| lognormal | hotel-wifi | as is | hostile | 0s | 5s | 49307 | 694 | 1551 | 2005 | 49307 | 1551 | 2005 | 609 | 1450 | 2257 | 27114 | 0 |
| lognormal | hotel-wifi | as is | hostile | 250ms | 5s | 49316 | 383 | 1143 | 1584 | 49316 | 1143 | 1584 | 705 | 1828 | 3014 | 16131 | 0 |
| lognormal | hotel-wifi | as is | hostile | 500ms | 5s | 49321 | 291 | 1077 | 1605 | 49321 | 1077 | 1605 | 1109 | 4621 | 7287 | 9012 | 0 |
| lognormal | hotel-wifi | as is | hostile | 1s | 5s | 49334 | 239 | 736 | 991 | 49334 | 736 | 991 | 4207 | 20159 | 31086 | 3154 | 0 |
| lognormal | hotel-wifi | as is | hostile | 2s | 5s | 49336 | 231 | 715 | 946 | 49336 | 715 | 946 | 7068 | 30508 | 44272 | 1268 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | none | 500ms | 5s | 49322 | 234 | 712 | 949 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | 0s | 5s | 49337 | 242 | 717 | 958 | 0 | - | - | 70 | 497 | 737 | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | 250ms | 5s | 49328 | 242 | 716 | 950 | 0 | - | - | 70 | 495 | 748 | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | 500ms | 5s | 49329 | 240 | 719 | 935 | 0 | - | - | 70 | 496 | 713 | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | 1s | 5s | 49319 | 242 | 717 | 947 | 0 | - | - | 69 | 495 | 700 | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | progress | 2s | 5s | 49324 | 240 | 713 | 940 | 0 | - | - | 70 | 494 | 755 | 0 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | 0s | 5s | 49328 | 265 | 826 | 1150 | 6421 | 1224 | 1618 | 116 | 592 | 1451 | 5955 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | 250ms | 5s | 49335 | 260 | 838 | 1165 | 12356 | 1084 | 1494 | 312 | 1307 | 2459 | 5931 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | 500ms | 5s | 49329 | 251 | 868 | 1266 | 29882 | 965 | 1402 | 828 | 4384 | 7286 | 4800 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | 1s | 5s | 49322 | 236 | 720 | 949 | 43891 | 729 | 956 | 3734 | 19429 | 29267 | 2287 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | list | 2s | 5s | 49326 | 233 | 715 | 945 | 47589 | 717 | 947 | 6992 | 30804 | 44598 | 1248 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 0s | 5s | 49333 | 257 | 798 | 1140 | 2140 | 1629 | 2202 | 281 | 854 | 2116 | 1190 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 250ms | 5s | 49321 | 257 | 808 | 1186 | 3444 | 1443 | 1825 | 491 | 1458 | 2471 | 1190 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 500ms | 5s | 49328 | 256 | 827 | 1263 | 8951 | 1274 | 1759 | 1019 | 4486 | 7661 | 1189 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 1s | 5s | 49332 | 237 | 726 | 974 | 27306 | 731 | 983 | 4035 | 18715 | 28173 | 947 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 2s | 5s | 49331 | 235 | 716 | 966 | 32799 | 728 | 977 | 6687 | 29537 | 41857 | 779 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 0s | 5s | 49306 | 844 | 1733 | 2223 | 49306 | 1733 | 2223 | 753 | 1651 | 2507 | 20645 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 250ms | 5s | 49317 | 461 | 1319 | 1814 | 49317 | 1319 | 1814 | 874 | 2078 | 3316 | 13660 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 500ms | 5s | 49323 | 329 | 1229 | 1754 | 49322 | 1229 | 1754 | 1300 | 4840 | 7578 | 8095 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 1s | 5s | 49327 | 245 | 739 | 999 | 49327 | 739 | 999 | 4277 | 20847 | 31056 | 3148 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 2s | 5s | 49333 | 238 | 721 | 965 | 49333 | 721 | 965 | 7111 | 29819 | 44080 | 1272 | 0 |
| lognormal | train | as is | none | 500ms | 5s | 46551 | 879 | 1989 | 2492 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | train | as is | progress | 0s | 5s | 46541 | 883 | 2010 | 2514 | 0 | - | - | 300 | 2331 | 16613 | 0 | 0 |
| lognormal | train | as is | progress | 250ms | 5s | 46529 | 873 | 2008 | 2513 | 0 | - | - | 300 | 2438 | 16928 | 0 | 0 |
| lognormal | train | as is | progress | 500ms | 5s | 46508 | 870 | 1985 | 2483 | 0 | - | - | 300 | 2215 | 16459 | 0 | 0 |
| lognormal | train | as is | progress | 1s | 5s | 46522 | 885 | 2010 | 2492 | 0 | - | - | 300 | 2423 | 16397 | 0 | 0 |
| lognormal | train | as is | progress | 2s | 5s | 46553 | 879 | 2009 | 2492 | 0 | - | - | 298 | 2491 | 17963 | 0 | 0 |
| lognormal | train | as is | list | 0s | 5s | 46492 | 1026 | 2605 | 3458 | 16091 | 3154 | 3883 | 419 | 3128 | 16559 | 5718 | 0 |
| lognormal | train | as is | list | 250ms | 5s | 46477 | 1010 | 2560 | 3371 | 23355 | 2899 | 3671 | 799 | 4119 | 18125 | 5547 | 0 |
| lognormal | train | as is | list | 500ms | 5s | 46450 | 984 | 2614 | 3422 | 29078 | 2843 | 3595 | 1161 | 5323 | 19776 | 4990 | 0 |
| lognormal | train | as is | list | 1s | 5s | 46512 | 937 | 2633 | 3502 | 37115 | 2762 | 3616 | 2060 | 9444 | 22411 | 3526 | 0 |
| lognormal | train | as is | list | 2s | 5s | 46510 | 880 | 2025 | 2554 | 45139 | 2033 | 2559 | 8092 | 34052 | 50052 | 1164 | 0 |
| lognormal | train | as is | large | 0s | 5s | 46482 | 928 | 2230 | 2960 | 3715 | 3335 | 4002 | 573 | 2657 | 14688 | 1182 | 0 |
| lognormal | train | as is | large | 250ms | 5s | 46509 | 926 | 2279 | 3074 | 4981 | 3347 | 3960 | 849 | 3216 | 14193 | 1181 | 0 |
| lognormal | train | as is | large | 500ms | 5s | 46501 | 922 | 2241 | 2980 | 6186 | 3124 | 3862 | 1049 | 4342 | 19022 | 1180 | 0 |
| lognormal | train | as is | large | 1s | 5s | 46453 | 932 | 2375 | 3288 | 12889 | 3083 | 4104 | 1938 | 9057 | 20956 | 1164 | 0 |
| lognormal | train | as is | large | 2s | 5s | 46507 | 891 | 2034 | 2556 | 32211 | 2089 | 2600 | 7687 | 33547 | 49321 | 752 | 0 |
| lognormal | train | as is | hostile | 0s | 5s | 46246 | 1637 | 3205 | 4123 | 46246 | 3205 | 4123 | 1407 | 4203 | 17733 | 11578 | 0 |
| lognormal | train | as is | hostile | 250ms | 5s | 46365 | 1256 | 2890 | 3659 | 46365 | 2890 | 3659 | 1557 | 5097 | 18754 | 8085 | 0 |
| lognormal | train | as is | hostile | 500ms | 5s | 46395 | 1161 | 2903 | 3764 | 46395 | 2903 | 3764 | 1765 | 6170 | 21352 | 6266 | 0 |
| lognormal | train | as is | hostile | 1s | 5s | 46431 | 1031 | 2885 | 3782 | 46431 | 2885 | 3782 | 2431 | 10057 | 23969 | 3963 | 0 |
| lognormal | train | as is | hostile | 2s | 5s | 46488 | 896 | 2047 | 2602 | 46488 | 2047 | 2602 | 8103 | 33233 | 46542 | 1160 | 0 |
| lognormal | train | 1 Mbit/s | none | 500ms | 5s | 46561 | 884 | 2008 | 2489 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | train | 1 Mbit/s | progress | 0s | 5s | 46535 | 882 | 2010 | 2505 | 0 | - | - | 300 | 2194 | 16643 | 0 | 0 |
| lognormal | train | 1 Mbit/s | progress | 250ms | 5s | 46542 | 881 | 2014 | 2525 | 0 | - | - | 300 | 2336 | 17213 | 0 | 0 |
| lognormal | train | 1 Mbit/s | progress | 500ms | 5s | 46525 | 878 | 2015 | 2520 | 0 | - | - | 302 | 2338 | 16550 | 0 | 0 |
| lognormal | train | 1 Mbit/s | progress | 1s | 5s | 46540 | 874 | 1992 | 2482 | 0 | - | - | 298 | 2303 | 16573 | 0 | 0 |
| lognormal | train | 1 Mbit/s | progress | 2s | 5s | 46530 | 881 | 2004 | 2504 | 0 | - | - | 302 | 2272 | 16635 | 0 | 0 |
| lognormal | train | 1 Mbit/s | list | 0s | 5s | 46501 | 1036 | 2659 | 3466 | 16454 | 3171 | 4009 | 447 | 3438 | 18480 | 5707 | 0 |
| lognormal | train | 1 Mbit/s | list | 250ms | 5s | 46444 | 1024 | 2571 | 3400 | 23729 | 2900 | 3746 | 805 | 4203 | 17398 | 5541 | 0 |
| lognormal | train | 1 Mbit/s | list | 500ms | 5s | 46438 | 1004 | 2648 | 3429 | 30481 | 2863 | 3603 | 1225 | 5567 | 20455 | 4963 | 0 |
| lognormal | train | 1 Mbit/s | list | 1s | 5s | 46473 | 942 | 2639 | 3481 | 37138 | 2762 | 3584 | 2027 | 9912 | 23796 | 3530 | 0 |
| lognormal | train | 1 Mbit/s | list | 2s | 5s | 46516 | 892 | 2044 | 2597 | 45255 | 2052 | 2602 | 7965 | 33839 | 48626 | 1162 | 0 |
| lognormal | train | 1 Mbit/s | large | 0s | 5s | 46510 | 956 | 2306 | 3147 | 4074 | 3558 | 4186 | 650 | 2898 | 14361 | 1182 | 0 |
| lognormal | train | 1 Mbit/s | large | 250ms | 5s | 46508 | 949 | 2325 | 3119 | 5256 | 3383 | 4344 | 909 | 3368 | 19981 | 1179 | 0 |
| lognormal | train | 1 Mbit/s | large | 500ms | 5s | 46486 | 948 | 2363 | 3221 | 6879 | 3347 | 4133 | 1134 | 4495 | 17685 | 1180 | 0 |
| lognormal | train | 1 Mbit/s | large | 1s | 5s | 46501 | 940 | 2441 | 3426 | 12894 | 3200 | 4013 | 2010 | 9220 | 23379 | 1160 | 0 |
| lognormal | train | 1 Mbit/s | large | 2s | 5s | 46522 | 885 | 2024 | 2604 | 32177 | 2077 | 2685 | 7798 | 32727 | 48340 | 770 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 0s | 5s | 46254 | 1741 | 3350 | 4123 | 46249 | 3350 | 4123 | 1504 | 4473 | 18559 | 10331 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 250ms | 5s | 46401 | 1302 | 3045 | 4003 | 46401 | 3045 | 4003 | 1640 | 5153 | 19675 | 7475 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 500ms | 5s | 46391 | 1207 | 3017 | 3871 | 46391 | 3017 | 3871 | 1847 | 6386 | 20842 | 6033 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 1s | 5s | 46436 | 1053 | 3004 | 3905 | 46434 | 3004 | 3905 | 2570 | 9866 | 21034 | 3819 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 2s | 5s | 46519 | 899 | 2106 | 2709 | 46519 | 2106 | 2709 | 8158 | 34053 | 50159 | 1169 | 0 |
| lognormal | hsr | as is | none | 500ms | 5s | 43295 | 635 | 917 | 1046 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | hsr | as is | progress | 0s | 5s | 43274 | 638 | 918 | 1057 | 0 | - | - | 323 | 583 | 5552 | 0 | 0 |
| lognormal | hsr | as is | progress | 250ms | 5s | 43246 | 637 | 922 | 1047 | 0 | - | - | 323 | 589 | 5587 | 0 | 0 |
| lognormal | hsr | as is | progress | 500ms | 5s | 43344 | 637 | 922 | 1054 | 0 | - | - | 323 | 589 | 5664 | 0 | 0 |
| lognormal | hsr | as is | progress | 1s | 5s | 43256 | 638 | 922 | 1050 | 0 | - | - | 324 | 589 | 5597 | 0 | 0 |
| lognormal | hsr | as is | progress | 2s | 5s | 43305 | 640 | 924 | 1059 | 0 | - | - | 324 | 593 | 5662 | 0 | 0 |
| lognormal | hsr | as is | list | 0s | 5s | 42763 | 677 | 1156 | 1546 | 11704 | 1436 | 1896 | 366 | 1189 | 5956 | 5875 | 0 |
| lognormal | hsr | as is | list | 250ms | 5s | 42713 | 673 | 1200 | 1591 | 21443 | 1350 | 1813 | 620 | 2588 | 6862 | 5697 | 0 |
| lognormal | hsr | as is | list | 500ms | 5s | 43205 | 644 | 976 | 1295 | 35409 | 996 | 1335 | 1866 | 9914 | 15115 | 3374 | 0 |
| lognormal | hsr | as is | list | 1s | 5s | 43332 | 632 | 923 | 1069 | 39333 | 927 | 1073 | 4361 | 20917 | 32424 | 2174 | 0 |
| lognormal | hsr | as is | list | 2s | 5s | 43311 | 637 | 920 | 1059 | 41997 | 921 | 1060 | 7502 | 31157 | 46253 | 1205 | 0 |
| lognormal | hsr | as is | large | 0s | 5s | 43132 | 646 | 977 | 1327 | 2832 | 1570 | 2025 | 435 | 1433 | 5437 | 1190 | 0 |
| lognormal | hsr | as is | large | 250ms | 5s | 43100 | 648 | 988 | 1360 | 5010 | 1519 | 2069 | 731 | 2706 | 5891 | 1190 | 0 |
| lognormal | hsr | as is | large | 500ms | 5s | 43220 | 641 | 951 | 1245 | 15109 | 1051 | 1503 | 2023 | 10243 | 14415 | 1143 | 0 |
| lognormal | hsr | as is | large | 1s | 5s | 43270 | 635 | 924 | 1073 | 24922 | 932 | 1101 | 4482 | 19760 | 31862 | 937 | 0 |
| lognormal | hsr | as is | large | 2s | 5s | 43309 | 634 | 919 | 1063 | 29544 | 927 | 1076 | 7100 | 30387 | 43193 | 776 | 0 |
| lognormal | hsr | as is | hostile | 0s | 5s | 40464 | 962 | 1814 | 2281 | 40464 | 1814 | 2281 | 745 | 1918 | 6542 | 16602 | 0 |
| lognormal | hsr | as is | hostile | 250ms | 5s | 41992 | 741 | 1495 | 2078 | 41991 | 1495 | 2078 | 1005 | 3164 | 7477 | 10470 | 0 |
| lognormal | hsr | as is | hostile | 500ms | 5s | 42980 | 655 | 1060 | 1609 | 42980 | 1060 | 1609 | 2249 | 10770 | 16846 | 5782 | 0 |
| lognormal | hsr | as is | hostile | 1s | 5s | 43257 | 638 | 930 | 1102 | 43257 | 930 | 1102 | 4725 | 20796 | 31085 | 2938 | 0 |
| lognormal | hsr | as is | hostile | 2s | 5s | 43254 | 637 | 922 | 1075 | 43254 | 922 | 1075 | 7592 | 30946 | 44833 | 1213 | 0 |
| lognormal | hsr | 1 Mbit/s | none | 500ms | 5s | 43318 | 637 | 920 | 1041 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | 0s | 5s | 43258 | 639 | 921 | 1044 | 0 | - | - | 325 | 591 | 5546 | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | 250ms | 5s | 43241 | 639 | 924 | 1052 | 0 | - | - | 325 | 592 | 5628 | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | 500ms | 5s | 43261 | 640 | 926 | 1060 | 0 | - | - | 324 | 591 | 5719 | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | 1s | 5s | 43248 | 641 | 922 | 1052 | 0 | - | - | 324 | 588 | 5593 | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | progress | 2s | 5s | 43299 | 640 | 924 | 1056 | 0 | - | - | 325 | 592 | 5665 | 0 | 0 |
| lognormal | hsr | 1 Mbit/s | list | 0s | 5s | 42726 | 684 | 1163 | 1536 | 11921 | 1428 | 1861 | 376 | 1208 | 5963 | 5867 | 0 |
| lognormal | hsr | 1 Mbit/s | list | 250ms | 5s | 42701 | 678 | 1220 | 1620 | 21691 | 1369 | 1831 | 629 | 2679 | 6579 | 5677 | 0 |
| lognormal | hsr | 1 Mbit/s | list | 500ms | 5s | 43184 | 650 | 984 | 1317 | 35539 | 1002 | 1359 | 1956 | 10386 | 15812 | 3343 | 0 |
| lognormal | hsr | 1 Mbit/s | list | 1s | 5s | 43220 | 639 | 926 | 1066 | 39146 | 930 | 1073 | 4252 | 19979 | 30103 | 2204 | 0 |
| lognormal | hsr | 1 Mbit/s | list | 2s | 5s | 43261 | 639 | 925 | 1060 | 41987 | 926 | 1061 | 7498 | 30978 | 45276 | 1199 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 0s | 5s | 43037 | 660 | 1033 | 1492 | 3272 | 1802 | 2235 | 520 | 1576 | 5524 | 1190 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 250ms | 5s | 43004 | 652 | 1031 | 1515 | 5330 | 1634 | 2185 | 804 | 2799 | 5866 | 1190 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 500ms | 5s | 43155 | 648 | 975 | 1384 | 15711 | 1147 | 1652 | 2148 | 10729 | 15952 | 1136 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 1s | 5s | 43210 | 642 | 930 | 1078 | 24539 | 941 | 1101 | 4551 | 20285 | 30912 | 943 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 2s | 5s | 43242 | 641 | 927 | 1072 | 29474 | 930 | 1078 | 7111 | 29738 | 43054 | 778 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 0s | 5s | 39460 | 1102 | 1977 | 2443 | 39460 | 1977 | 2443 | 888 | 2102 | 6870 | 14539 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 250ms | 5s | 41405 | 787 | 1641 | 2223 | 41405 | 1641 | 2223 | 1151 | 3339 | 7290 | 9548 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 500ms | 5s | 42792 | 673 | 1148 | 1727 | 42792 | 1148 | 1727 | 2345 | 10687 | 17454 | 5284 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 1s | 5s | 43235 | 646 | 947 | 1152 | 43235 | 947 | 1152 | 4873 | 21651 | 32828 | 2916 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 2s | 5s | 43213 | 642 | 934 | 1093 | 43213 | 934 | 1093 | 7676 | 31315 | 45058 | 1218 | 0 |
| lognormal | lte-driving | as is | none | 500ms | 5s | 49826 | 97 | 293 | 4882 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | lte-driving | as is | progress | 0s | 5s | 49826 | 98 | 292 | 5020 | 0 | - | - | 51 | 126 | 4788 | 0 | 0 |
| lognormal | lte-driving | as is | progress | 250ms | 5s | 49826 | 98 | 296 | 5003 | 0 | - | - | 51 | 127 | 4785 | 0 | 0 |
| lognormal | lte-driving | as is | progress | 500ms | 5s | 49826 | 98 | 293 | 5020 | 0 | - | - | 51 | 126 | 4788 | 0 | 0 |
| lognormal | lte-driving | as is | progress | 1s | 5s | 49826 | 98 | 295 | 5020 | 0 | - | - | 51 | 127 | 4788 | 0 | 0 |
| lognormal | lte-driving | as is | progress | 2s | 5s | 49826 | 98 | 294 | 5003 | 0 | - | - | 51 | 126 | 4788 | 0 | 0 |
| lognormal | lte-driving | as is | list | 0s | 5s | 49826 | 98 | 317 | 5690 | 3833 | 11731 | 15647 | 55 | 156 | 6037 | 5893 | 0 |
| lognormal | lte-driving | as is | list | 250ms | 5s | 49826 | 97 | 316 | 5771 | 18212 | 2084 | 12131 | 284 | 2428 | 7772 | 5618 | 0 |
| lognormal | lte-driving | as is | list | 500ms | 5s | 49826 | 94 | 300 | 5417 | 39315 | 366 | 6879 | 1681 | 11373 | 18906 | 3261 | 0 |
| lognormal | lte-driving | as is | list | 1s | 5s | 49826 | 93 | 297 | 5302 | 44003 | 330 | 6003 | 3731 | 19853 | 29607 | 2281 | 0 |
| lognormal | lte-driving | as is | list | 2s | 5s | 49826 | 92 | 295 | 4986 | 47823 | 298 | 5216 | 6717 | 28437 | 43445 | 1276 | 0 |
| lognormal | lte-driving | as is | large | 0s | 5s | 49826 | 98 | 322 | 5876 | 1654 | 16236 | 17512 | 71 | 236 | 2606 | 1190 | 0 |
| lognormal | lte-driving | as is | large | 250ms | 5s | 49826 | 97 | 317 | 5673 | 4644 | 12084 | 16562 | 315 | 2297 | 4156 | 1188 | 0 |
| lognormal | lte-driving | as is | large | 500ms | 5s | 49826 | 96 | 311 | 5103 | 18132 | 1370 | 11861 | 1636 | 11217 | 16548 | 1119 | 0 |
| lognormal | lte-driving | as is | large | 1s | 5s | 49826 | 95 | 308 | 5065 | 28165 | 507 | 9135 | 3886 | 19774 | 29996 | 942 | 0 |
| lognormal | lte-driving | as is | large | 2s | 5s | 49826 | 94 | 301 | 4931 | 32644 | 449 | 8709 | 6251 | 28689 | 42320 | 795 | 0 |
| lognormal | lte-driving | as is | hostile | 0s | 5s | 49826 | 158 | 524 | 7454 | 49826 | 524 | 7454 | 119 | 467 | 7654 | 93295 | 0 |
| lognormal | lte-driving | as is | hostile | 250ms | 5s | 49826 | 95 | 376 | 7105 | 49826 | 376 | 7105 | 389 | 2617 | 8948 | 21382 | 0 |
| lognormal | lte-driving | as is | hostile | 500ms | 5s | 49826 | 93 | 321 | 5642 | 49826 | 321 | 5642 | 1864 | 11596 | 19397 | 7556 | 0 |
| lognormal | lte-driving | as is | hostile | 1s | 5s | 49826 | 92 | 314 | 5606 | 49826 | 314 | 5606 | 4088 | 20406 | 30213 | 3150 | 0 |
| lognormal | lte-driving | as is | hostile | 2s | 5s | 49826 | 92 | 296 | 5124 | 49826 | 296 | 5124 | 6747 | 28694 | 43798 | 1284 | 0 |
| lognormal | lte-driving | 1 Mbit/s | none | 500ms | 5s | 49826 | 99 | 296 | 4859 | 0 | - | - | - | - | - | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | 0s | 5s | 49826 | 100 | 302 | 5044 | 0 | - | - | 53 | 129 | 4788 | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | 250ms | 5s | 49826 | 100 | 303 | 5044 | 0 | - | - | 53 | 131 | 4788 | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | 500ms | 5s | 49826 | 100 | 301 | 5044 | 0 | - | - | 53 | 130 | 4795 | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | 1s | 5s | 49826 | 100 | 303 | 5044 | 0 | - | - | 53 | 130 | 4782 | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | progress | 2s | 5s | 49826 | 100 | 303 | 5044 | 0 | - | - | 53 | 129 | 4788 | 0 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | 0s | 5s | 49826 | 100 | 326 | 5735 | 4565 | 10593 | 15539 | 88 | 197 | 6037 | 5894 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | 250ms | 5s | 49826 | 99 | 321 | 5716 | 18895 | 2005 | 11965 | 314 | 2469 | 7976 | 5619 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | 500ms | 5s | 49826 | 95 | 303 | 5366 | 39496 | 374 | 6856 | 1715 | 11400 | 18928 | 3258 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | 1s | 5s | 49826 | 95 | 298 | 5250 | 44039 | 327 | 6017 | 3767 | 19912 | 29620 | 2281 | 0 |
| lognormal | lte-driving | 1 Mbit/s | list | 2s | 5s | 49826 | 94 | 296 | 4991 | 47850 | 299 | 5208 | 6754 | 28457 | 43479 | 1275 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 0s | 5s | 49826 | 100 | 355 | 5878 | 2198 | 15741 | 17460 | 195 | 282 | 2606 | 1190 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 250ms | 5s | 49826 | 100 | 351 | 5679 | 5130 | 11150 | 16435 | 432 | 2468 | 4293 | 1188 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 500ms | 5s | 49826 | 99 | 333 | 5124 | 18409 | 1324 | 11792 | 1737 | 11336 | 16662 | 1119 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 1s | 5s | 49826 | 97 | 309 | 5103 | 28210 | 543 | 9483 | 3967 | 19922 | 30102 | 941 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 2s | 5s | 49826 | 96 | 307 | 4894 | 32684 | 467 | 8500 | 6374 | 28813 | 42435 | 794 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 0s | 5s | 49826 | 350 | 631 | 7740 | 49826 | 631 | 7740 | 315 | 616 | 7824 | 44915 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 250ms | 5s | 49826 | 109 | 447 | 6965 | 49826 | 447 | 6965 | 542 | 2691 | 9048 | 18562 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 500ms | 5s | 49826 | 97 | 346 | 5662 | 49826 | 346 | 5662 | 1986 | 11753 | 19513 | 7522 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 1s | 5s | 49826 | 96 | 313 | 5605 | 49826 | 313 | 5605 | 4221 | 20568 | 30328 | 3138 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 2s | 5s | 49826 | 94 | 299 | 5066 | 49826 | 299 | 5066 | 6883 | 28805 | 43895 | 1282 | 0 |

## UIStarve sweep (shared-fit)

UIHold 500ms. "starved" is the changes that went by rule 5 of ui.md §3.5.

| typist | profile | rate | workload | UIHold | UIStarve | keys | p50 | p95 | p99 | overlap keys | overlap p95 | overlap p99 | UI delay p50 | UI delay p95 | UI delay p99 | big | starved |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| lognormal | lan | as is | large | 500ms | 1s | 49826 | 29 | 40 | 41 | 17001 | 39 | 40 | 1490 | 9890 | 14252 | 1131 | 0 |
| lognormal | lan | as is | large | 500ms | 2s | 49826 | 30 | 40 | 41 | 17003 | 39 | 40 | 1498 | 9890 | 14252 | 1131 | 0 |
| lognormal | lan | as is | large | 500ms | 5s | 49826 | 29 | 40 | 42 | 17065 | 39 | 40 | 1498 | 10049 | 14649 | 1130 | 0 |
| lognormal | lan | as is | large | 500ms | 10s | 49826 | 29 | 40 | 41 | 17030 | 39 | 40 | 1486 | 10049 | 14649 | 1130 | 0 |
| lognormal | lan | as is | hostile | 500ms | 1s | 49826 | 29 | 39 | 40 | 49811 | 39 | 40 | 1613 | 9812 | 15410 | 7933 | 0 |
| lognormal | lan | as is | hostile | 500ms | 2s | 49826 | 29 | 39 | 40 | 49812 | 39 | 40 | 1613 | 9863 | 15661 | 7934 | 0 |
| lognormal | lan | as is | hostile | 500ms | 5s | 49826 | 29 | 39 | 40 | 49812 | 39 | 40 | 1620 | 9862 | 15530 | 7925 | 0 |
| lognormal | lan | as is | hostile | 500ms | 10s | 49826 | 29 | 39 | 40 | 49817 | 39 | 40 | 1621 | 9880 | 15553 | 7924 | 0 |
| lognormal | lan | as is | flood | 500ms | 1s | 49826 | 19 | 28 | 33 | 20394 | 28 | 33 | 2080 | 11130 | 16445 | 1107 | 833 |
| lognormal | lan | as is | flood | 500ms | 2s | 49826 | 19 | 28 | 33 | 22573 | 28 | 34 | 2730 | 11376 | 18671 | 1095 | 753 |
| lognormal | lan | as is | flood | 500ms | 5s | 49826 | 19 | 28 | 34 | 26167 | 28 | 34 | 4397 | 13412 | 20399 | 1047 | 510 |
| lognormal | lan | as is | flood | 500ms | 10s | 49826 | 19 | 28 | 34 | 27186 | 28 | 34 | 3983 | 15270 | 21551 | 915 | 256 |
| lognormal | lan | 1 Mbit/s | large | 500ms | 1s | 49826 | 32 | 42 | 102 | 17422 | 42 | 199 | 1672 | 10191 | 14791 | 1130 | 0 |
| lognormal | lan | 1 Mbit/s | large | 500ms | 2s | 49826 | 32 | 42 | 106 | 17371 | 42 | 201 | 1640 | 10032 | 14395 | 1131 | 0 |
| lognormal | lan | 1 Mbit/s | large | 500ms | 5s | 49826 | 32 | 42 | 102 | 17337 | 42 | 198 | 1632 | 10191 | 14791 | 1130 | 0 |
| lognormal | lan | 1 Mbit/s | large | 500ms | 10s | 49826 | 32 | 42 | 104 | 17334 | 42 | 199 | 1672 | 10032 | 14395 | 1131 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 500ms | 1s | 49826 | 32 | 65 | 202 | 49826 | 65 | 202 | 1755 | 9958 | 15526 | 7934 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 500ms | 2s | 49826 | 32 | 65 | 202 | 49826 | 65 | 202 | 1760 | 9997 | 15668 | 7927 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 500ms | 5s | 49826 | 32 | 65 | 203 | 49826 | 65 | 203 | 1760 | 9977 | 15643 | 7929 | 0 |
| lognormal | lan | 1 Mbit/s | hostile | 500ms | 10s | 49826 | 31 | 63 | 202 | 49826 | 63 | 202 | 1762 | 10000 | 15680 | 7927 | 0 |
| lognormal | lan | 1 Mbit/s | flood | 500ms | 1s | 49826 | 30 | 45 | 57 | 20681 | 44 | 96 | 2255 | 10999 | 16859 | 1108 | 885 |
| lognormal | lan | 1 Mbit/s | flood | 500ms | 2s | 49826 | 29 | 45 | 54 | 23115 | 44 | 73 | 2947 | 11515 | 18849 | 1095 | 794 |
| lognormal | lan | 1 Mbit/s | flood | 500ms | 5s | 49826 | 28 | 44 | 47 | 27315 | 43 | 47 | 5150 | 14015 | 20550 | 1037 | 552 |
| lognormal | lan | 1 Mbit/s | flood | 500ms | 10s | 49826 | 28 | 42 | 47 | 27643 | 41 | 47 | 4322 | 15475 | 21702 | 904 | 267 |
| lognormal | hotel-wifi | as is | large | 500ms | 1s | 49331 | 244 | 777 | 1105 | 7995 | 1111 | 1575 | 889 | 4382 | 6911 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 500ms | 2s | 49321 | 245 | 773 | 1129 | 7717 | 1173 | 1619 | 888 | 4042 | 6997 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 500ms | 5s | 49334 | 242 | 786 | 1150 | 7833 | 1197 | 1688 | 914 | 4097 | 6958 | 1190 | 0 |
| lognormal | hotel-wifi | as is | large | 500ms | 10s | 49329 | 245 | 775 | 1105 | 8190 | 1105 | 1538 | 918 | 4508 | 6901 | 1190 | 0 |
| lognormal | hotel-wifi | as is | hostile | 500ms | 1s | 49320 | 288 | 1048 | 1541 | 49320 | 1048 | 1541 | 1106 | 4662 | 7605 | 9003 | 0 |
| lognormal | hotel-wifi | as is | hostile | 500ms | 2s | 49323 | 288 | 1075 | 1605 | 49323 | 1075 | 1605 | 1118 | 4602 | 7273 | 8950 | 0 |
| lognormal | hotel-wifi | as is | hostile | 500ms | 5s | 49321 | 291 | 1077 | 1605 | 49321 | 1077 | 1605 | 1109 | 4621 | 7287 | 9012 | 0 |
| lognormal | hotel-wifi | as is | hostile | 500ms | 10s | 49320 | 285 | 1044 | 1525 | 49320 | 1044 | 1525 | 1115 | 4779 | 7804 | 8949 | 0 |
| lognormal | hotel-wifi | as is | flood | 500ms | 1s | 49329 | 249 | 785 | 1111 | 12347 | 995 | 1469 | 1763 | 5317 | 7590 | 1188 | 977 |
| lognormal | hotel-wifi | as is | flood | 500ms | 2s | 49327 | 244 | 779 | 1103 | 16197 | 924 | 1408 | 2639 | 6298 | 9083 | 1188 | 925 |
| lognormal | hotel-wifi | as is | flood | 500ms | 5s | 49338 | 241 | 767 | 1067 | 25466 | 810 | 1198 | 5337 | 8631 | 11097 | 1175 | 745 |
| lognormal | hotel-wifi | as is | flood | 500ms | 10s | 49326 | 239 | 738 | 1031 | 26301 | 765 | 1121 | 3961 | 13008 | 15684 | 836 | 349 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 500ms | 1s | 49328 | 254 | 830 | 1318 | 8505 | 1358 | 1888 | 1003 | 4181 | 7083 | 1189 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 500ms | 2s | 49326 | 256 | 831 | 1284 | 8792 | 1309 | 1835 | 1014 | 4554 | 7194 | 1189 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 500ms | 5s | 49328 | 256 | 827 | 1263 | 8951 | 1274 | 1759 | 1019 | 4486 | 7661 | 1189 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | large | 500ms | 10s | 49332 | 253 | 829 | 1270 | 8657 | 1307 | 1768 | 1005 | 4616 | 7031 | 1190 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 500ms | 1s | 49323 | 330 | 1215 | 1778 | 49323 | 1215 | 1778 | 1312 | 5120 | 8020 | 8050 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 500ms | 2s | 49322 | 335 | 1205 | 1774 | 49322 | 1205 | 1774 | 1294 | 4791 | 7680 | 8143 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 500ms | 5s | 49323 | 329 | 1229 | 1754 | 49322 | 1229 | 1754 | 1300 | 4840 | 7578 | 8095 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | hostile | 500ms | 10s | 49318 | 333 | 1205 | 1733 | 49318 | 1205 | 1733 | 1299 | 4795 | 7620 | 8122 | 0 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | 500ms | 1s | 49329 | 263 | 847 | 1305 | 13267 | 1196 | 1737 | 1859 | 5739 | 8680 | 1186 | 981 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | 500ms | 2s | 49327 | 259 | 836 | 1260 | 16205 | 1064 | 1598 | 2690 | 6376 | 8622 | 1189 | 916 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | 500ms | 5s | 49331 | 257 | 800 | 1192 | 25666 | 863 | 1409 | 5390 | 9132 | 11957 | 1166 | 735 |
| lognormal | hotel-wifi | 1 Mbit/s | flood | 500ms | 10s | 49337 | 252 | 775 | 1088 | 25962 | 814 | 1210 | 3774 | 12805 | 15853 | 846 | 346 |
| lognormal | train | as is | large | 500ms | 1s | 46513 | 930 | 2297 | 3114 | 6777 | 3240 | 3962 | 1137 | 4813 | 18109 | 1179 | 0 |
| lognormal | train | as is | large | 500ms | 2s | 46489 | 924 | 2276 | 3074 | 6429 | 3189 | 4050 | 1036 | 4922 | 18865 | 1179 | 0 |
| lognormal | train | as is | large | 500ms | 5s | 46501 | 922 | 2241 | 2980 | 6186 | 3124 | 3862 | 1049 | 4342 | 19022 | 1180 | 0 |
| lognormal | train | as is | large | 500ms | 10s | 46505 | 926 | 2326 | 3134 | 6955 | 3226 | 3933 | 1140 | 4458 | 18188 | 1180 | 0 |
| lognormal | train | as is | hostile | 500ms | 1s | 46425 | 1165 | 2931 | 3853 | 46425 | 2931 | 3853 | 1753 | 5955 | 19011 | 6234 | 0 |
| lognormal | train | as is | hostile | 500ms | 2s | 46384 | 1158 | 2927 | 3835 | 46384 | 2927 | 3835 | 1758 | 6215 | 20723 | 6279 | 0 |
| lognormal | train | as is | hostile | 500ms | 5s | 46395 | 1161 | 2903 | 3764 | 46395 | 2903 | 3764 | 1765 | 6170 | 21352 | 6266 | 0 |
| lognormal | train | as is | hostile | 500ms | 10s | 46415 | 1157 | 2938 | 3792 | 46410 | 2939 | 3792 | 1765 | 6235 | 19156 | 6236 | 0 |
| lognormal | train | as is | flood | 500ms | 1s | 46471 | 930 | 2306 | 3147 | 10751 | 3016 | 3915 | 1917 | 5683 | 19665 | 1178 | 911 |
| lognormal | train | as is | flood | 500ms | 2s | 46485 | 931 | 2276 | 3064 | 14273 | 2763 | 3852 | 2828 | 7029 | 20614 | 1173 | 878 |
| lognormal | train | as is | flood | 500ms | 5s | 46469 | 922 | 2286 | 3101 | 23162 | 2548 | 3496 | 5500 | 9320 | 25825 | 1169 | 744 |
| lognormal | train | as is | flood | 500ms | 10s | 46521 | 906 | 2177 | 2861 | 23463 | 2358 | 3138 | 3201 | 13541 | 28116 | 798 | 387 |
| lognormal | train | 1 Mbit/s | large | 500ms | 1s | 46497 | 954 | 2337 | 3160 | 6879 | 3292 | 3999 | 1145 | 4824 | 19108 | 1179 | 0 |
| lognormal | train | 1 Mbit/s | large | 500ms | 2s | 46468 | 942 | 2352 | 3217 | 6959 | 3366 | 4095 | 1163 | 4741 | 19093 | 1180 | 0 |
| lognormal | train | 1 Mbit/s | large | 500ms | 5s | 46486 | 948 | 2363 | 3221 | 6879 | 3347 | 4133 | 1134 | 4495 | 17685 | 1180 | 0 |
| lognormal | train | 1 Mbit/s | large | 500ms | 10s | 46506 | 937 | 2397 | 3241 | 7036 | 3348 | 4104 | 1144 | 4640 | 18801 | 1180 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 500ms | 1s | 46454 | 1225 | 3017 | 3869 | 46449 | 3016 | 3862 | 1831 | 6342 | 20271 | 6087 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 500ms | 2s | 46431 | 1208 | 2970 | 3814 | 46431 | 2970 | 3814 | 1846 | 6222 | 19874 | 6040 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 500ms | 5s | 46391 | 1207 | 3017 | 3871 | 46391 | 3017 | 3871 | 1847 | 6386 | 20842 | 6033 | 0 |
| lognormal | train | 1 Mbit/s | hostile | 500ms | 10s | 46373 | 1209 | 3027 | 3923 | 46373 | 3027 | 3923 | 1860 | 6429 | 21998 | 6013 | 0 |
| lognormal | train | 1 Mbit/s | flood | 500ms | 1s | 46481 | 939 | 2338 | 3137 | 11108 | 3025 | 3842 | 2067 | 6195 | 20921 | 1179 | 916 |
| lognormal | train | 1 Mbit/s | flood | 500ms | 2s | 46481 | 945 | 2345 | 3215 | 14485 | 2911 | 3788 | 2876 | 7145 | 20122 | 1177 | 864 |
| lognormal | train | 1 Mbit/s | flood | 500ms | 5s | 46469 | 938 | 2269 | 3111 | 23102 | 2528 | 3478 | 5557 | 9383 | 22202 | 1171 | 734 |
| lognormal | train | 1 Mbit/s | flood | 500ms | 10s | 46476 | 916 | 2189 | 2845 | 22740 | 2352 | 3188 | 2944 | 13174 | 28231 | 820 | 364 |
| lognormal | hsr | as is | large | 500ms | 1s | 43189 | 641 | 953 | 1212 | 15006 | 1038 | 1466 | 2048 | 10128 | 14818 | 1146 | 0 |
| lognormal | hsr | as is | large | 500ms | 2s | 43223 | 643 | 956 | 1261 | 15106 | 1069 | 1553 | 1920 | 10307 | 14478 | 1137 | 0 |
| lognormal | hsr | as is | large | 500ms | 5s | 43220 | 641 | 951 | 1245 | 15109 | 1051 | 1503 | 2023 | 10243 | 14415 | 1143 | 0 |
| lognormal | hsr | as is | large | 500ms | 10s | 43217 | 641 | 955 | 1262 | 15660 | 1063 | 1554 | 1999 | 10316 | 15220 | 1138 | 0 |
| lognormal | hsr | as is | hostile | 500ms | 1s | 42981 | 654 | 1044 | 1603 | 42981 | 1044 | 1603 | 2260 | 10772 | 17486 | 5742 | 0 |
| lognormal | hsr | as is | hostile | 500ms | 2s | 42998 | 650 | 1044 | 1552 | 42998 | 1044 | 1552 | 2245 | 10610 | 15710 | 5746 | 0 |
| lognormal | hsr | as is | hostile | 500ms | 5s | 42980 | 655 | 1060 | 1609 | 42980 | 1060 | 1609 | 2249 | 10770 | 16846 | 5782 | 0 |
| lognormal | hsr | as is | hostile | 500ms | 10s | 43045 | 655 | 1057 | 1566 | 43045 | 1057 | 1566 | 2215 | 10355 | 15543 | 5791 | 0 |
| lognormal | hsr | as is | flood | 500ms | 1s | 43244 | 639 | 943 | 1200 | 19488 | 985 | 1420 | 2868 | 11862 | 16186 | 1096 | 852 |
| lognormal | hsr | as is | flood | 500ms | 2s | 43200 | 640 | 948 | 1243 | 21017 | 999 | 1430 | 3445 | 11794 | 18018 | 1105 | 816 |
| lognormal | hsr | as is | flood | 500ms | 5s | 43202 | 639 | 945 | 1197 | 26074 | 972 | 1319 | 5525 | 14086 | 19947 | 1038 | 651 |
| lognormal | hsr | as is | flood | 500ms | 10s | 43226 | 636 | 927 | 1095 | 25991 | 941 | 1157 | 5302 | 16144 | 20222 | 813 | 360 |
| lognormal | hsr | 1 Mbit/s | large | 500ms | 1s | 43139 | 650 | 982 | 1373 | 14979 | 1170 | 1708 | 2135 | 9519 | 14949 | 1145 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 500ms | 2s | 43071 | 650 | 979 | 1388 | 15083 | 1162 | 1696 | 2009 | 10281 | 15130 | 1141 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 500ms | 5s | 43155 | 648 | 975 | 1384 | 15711 | 1147 | 1652 | 2148 | 10729 | 15952 | 1136 | 0 |
| lognormal | hsr | 1 Mbit/s | large | 500ms | 10s | 43141 | 650 | 983 | 1371 | 15259 | 1164 | 1662 | 2037 | 9808 | 14202 | 1144 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 500ms | 1s | 42900 | 670 | 1123 | 1684 | 42900 | 1123 | 1684 | 2366 | 10400 | 14754 | 5256 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 500ms | 2s | 42879 | 669 | 1141 | 1761 | 42879 | 1141 | 1761 | 2375 | 10732 | 16048 | 5251 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 500ms | 5s | 42792 | 673 | 1148 | 1727 | 42792 | 1148 | 1727 | 2345 | 10687 | 17454 | 5284 | 0 |
| lognormal | hsr | 1 Mbit/s | hostile | 500ms | 10s | 42823 | 672 | 1145 | 1697 | 42823 | 1145 | 1697 | 2351 | 10700 | 16464 | 5290 | 0 |
| lognormal | hsr | 1 Mbit/s | flood | 500ms | 1s | 43078 | 646 | 964 | 1351 | 19456 | 1061 | 1628 | 2963 | 11971 | 18060 | 1110 | 864 |
| lognormal | hsr | 1 Mbit/s | flood | 500ms | 2s | 43110 | 645 | 966 | 1329 | 21537 | 1029 | 1561 | 3641 | 12715 | 17273 | 1094 | 805 |
| lognormal | hsr | 1 Mbit/s | flood | 500ms | 5s | 43151 | 646 | 963 | 1307 | 26054 | 1004 | 1448 | 5627 | 14693 | 19783 | 1032 | 629 |
| lognormal | hsr | 1 Mbit/s | flood | 500ms | 10s | 43254 | 644 | 942 | 1153 | 26064 | 960 | 1257 | 5499 | 16823 | 21082 | 798 | 363 |
| lognormal | lte-driving | as is | large | 500ms | 1s | 49826 | 96 | 314 | 5079 | 18113 | 1356 | 11861 | 1636 | 11220 | 16548 | 1118 | 0 |
| lognormal | lte-driving | as is | large | 500ms | 2s | 49826 | 96 | 310 | 5121 | 18174 | 1488 | 11965 | 1632 | 11220 | 16548 | 1118 | 0 |
| lognormal | lte-driving | as is | large | 500ms | 5s | 49826 | 96 | 311 | 5103 | 18132 | 1370 | 11861 | 1636 | 11217 | 16548 | 1119 | 0 |
| lognormal | lte-driving | as is | large | 500ms | 10s | 49826 | 96 | 311 | 5103 | 18185 | 1350 | 11839 | 1636 | 11220 | 16548 | 1118 | 0 |
| lognormal | lte-driving | as is | hostile | 500ms | 1s | 49826 | 93 | 320 | 5664 | 49826 | 320 | 5664 | 1860 | 11579 | 19350 | 7559 | 0 |
| lognormal | lte-driving | as is | hostile | 500ms | 2s | 49826 | 93 | 321 | 5664 | 49826 | 321 | 5664 | 1860 | 11568 | 19348 | 7559 | 0 |
| lognormal | lte-driving | as is | hostile | 500ms | 5s | 49826 | 93 | 321 | 5642 | 49826 | 321 | 5642 | 1864 | 11596 | 19397 | 7556 | 0 |
| lognormal | lte-driving | as is | hostile | 500ms | 10s | 49826 | 93 | 323 | 5657 | 49826 | 323 | 5657 | 1864 | 11559 | 19390 | 7558 | 0 |
| lognormal | lte-driving | as is | flood | 500ms | 1s | 49826 | 97 | 314 | 5598 | 21494 | 1100 | 11011 | 2335 | 11654 | 19315 | 1102 | 905 |
| lognormal | lte-driving | as is | flood | 500ms | 2s | 49826 | 97 | 308 | 5606 | 24227 | 911 | 10394 | 2983 | 12714 | 19845 | 1085 | 836 |
| lognormal | lte-driving | as is | flood | 500ms | 5s | 49826 | 97 | 305 | 5598 | 28954 | 665 | 9376 | 5076 | 15070 | 20651 | 1024 | 623 |
| lognormal | lte-driving | as is | flood | 500ms | 10s | 49826 | 97 | 304 | 5553 | 29530 | 457 | 8509 | 5264 | 16375 | 22679 | 830 | 343 |
| lognormal | lte-driving | 1 Mbit/s | large | 500ms | 1s | 49826 | 99 | 330 | 5103 | 18398 | 1417 | 11861 | 1736 | 11336 | 16662 | 1119 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 500ms | 2s | 49826 | 99 | 333 | 5121 | 18382 | 1329 | 11792 | 1736 | 11342 | 16662 | 1119 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 500ms | 5s | 49826 | 99 | 333 | 5124 | 18409 | 1324 | 11792 | 1737 | 11336 | 16662 | 1119 | 0 |
| lognormal | lte-driving | 1 Mbit/s | large | 500ms | 10s | 49826 | 99 | 331 | 5103 | 18422 | 1326 | 11792 | 1737 | 11342 | 16662 | 1119 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 500ms | 1s | 49826 | 97 | 346 | 5662 | 49826 | 346 | 5662 | 1991 | 11838 | 19512 | 7512 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 500ms | 2s | 49826 | 97 | 344 | 5664 | 49826 | 344 | 5664 | 1993 | 11841 | 19593 | 7514 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 500ms | 5s | 49826 | 97 | 346 | 5662 | 49826 | 346 | 5662 | 1986 | 11753 | 19513 | 7522 | 0 |
| lognormal | lte-driving | 1 Mbit/s | hostile | 500ms | 10s | 49826 | 97 | 343 | 5676 | 49826 | 343 | 5676 | 1991 | 11764 | 19505 | 7519 | 0 |
| lognormal | lte-driving | 1 Mbit/s | flood | 500ms | 1s | 49826 | 106 | 342 | 5506 | 21730 | 1112 | 10902 | 2434 | 11971 | 17839 | 1099 | 908 |
| lognormal | lte-driving | 1 Mbit/s | flood | 500ms | 2s | 49826 | 106 | 336 | 5560 | 24385 | 930 | 10396 | 3075 | 12735 | 19925 | 1085 | 833 |
| lognormal | lte-driving | 1 Mbit/s | flood | 500ms | 5s | 49826 | 105 | 329 | 5495 | 28971 | 705 | 9394 | 5197 | 15099 | 20624 | 1022 | 618 |
| lognormal | lte-driving | 1 Mbit/s | flood | 500ms | 10s | 49826 | 105 | 321 | 5493 | 29177 | 473 | 7099 | 5254 | 16464 | 22769 | 828 | 342 |
