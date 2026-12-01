# IPL Auction Arena — 6G code review and 6H integration decision

Reviewed commit: [`5903b7e17c5dd0e38726cb09a9a5bc2f3757db5d`](https://github.com/sashank33v/ipl_auction_db/commit/5903b7e17c5dd0e38726cb09a9a5bc2f3757db5d).

## Decision

Keep current 6G. The committed code implements shared room feeds, per-feed outbox subscriptions, repeatable-read snapshots, bounded contiguous replay, separate participant presence copies, per-socket auth, bounded timer scheduler and cleanup. The user reports all four local workloads passed. No mandatory auction code rewrite identified within the reviewed changes. Do not apply the earlier 6G recovery ZIP. Production capacity, actual database query savings and universal speedup are not established.

## Evidence

Inputs: uploaded Pasted markdown(5).md (ends at section 12), original 6F combined-results.json, recovered library file 6g-combined-results.json. The latter provides exact latency and process samples omitted from the pasted report. CPU means for 6G computed from same-PID adjacent sample deltas, using summed CPU seconds divided by summed wall time; no cross-restart delta. 6F values retained from original normalized report. All rates are configured targets, not measured sustained throughput.

| Workload | 6F requests | 6G requests | 6F seconds | 6G seconds | 6F mean CPU % | 6G mean CPU % | 6F RSS MiB | 6G RSS MiB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| quick | 1,655 | 1,670 | 165.61 | 162.09 | 5.97 | 4.89 | 22.40 | 22.63 |
| heavy | 3,321 | 3,382 | 165.89 | 162.75 | 7.35 | 6.92 | 22.35 | 23.15 |
| extreme | 6,170 | 6,219 | 166.49 | 163.51 | 10.42 | 8.90 | 23.04 | 23.14 |
| endurance | 150,151 | 151,288 | 2015.71 | 2048.03 | 20.62 | 19.11 | 30.67 | 31.97 |

All four workloads in each version PASS, zero reported HTTP 5xx/background errors/WS violations, 120/120 database checks, 11,820 contiguous events across four runs, 1,629 main player settlements and 3 mini-auction/completion workflows in endurance. 3 simultaneous rooms with 4/5/6 users, not 12 simultaneous rooms. Total HTTP requests 161,297 → 162,559.

## Latency comparisons (ms; positive change = worse)

| Workload | Operation | 6F P95 | 6G P95 | Change | 6F P99 | 6G P99 | 6F/6G sample count |
|---|---|---:|---:|---:|---:|---:|---:|
| quick | background_read | 12.49 | 11.60 | -7.1% | 27.68 | 25.14 | 1125/1125 |
| quick | duplicate_burst | 46.60 | 87.71 | +88.2% | 50.44 | 94.56 | 48/48 |
| quick | rival_bid | 100.84 | 70.80 | -29.8% | 100.84 | 70.80 | 12/12 |
| quick | skip | 100.74 | 20.62 | -79.5% | 133.89 | 27.69 | 39/39 |
| quick | bid | 36.60 | 17.32 | -52.7% | 36.60 | 17.32 | 6/6 |
| quick | GET room-players | 10.83 | 8.62 | -20.3% | 21.49 | 16.81 | 258/273 |
| quick | GET auctions | 11.62 | 11.02 | -5.2% | 16.48 | 17.51 | 21/21 |
| heavy | background_read | 12.14 | 13.14 | +8.2% | 23.58 | 36.93 | 2777/2837 |
| heavy | duplicate_burst | 27.32 | 56.81 | +107.9% | 28.04 | 69.47 | 48/48 |
| heavy | rival_bid | 119.43 | 31.59 | -73.6% | 119.43 | 31.59 | 12/12 |
| heavy | skip | 31.84 | 79.75 | +150.5% | 49.14 | 110.04 | 39/39 |
| heavy | bid | 24.17 | 64.34 | +166.2% | 24.17 | 64.34 | 6/6 |
| heavy | GET room-players | 9.88 | 8.85 | -10.4% | 16.26 | 36.92 | 272/273 |
| heavy | GET auctions | 7.02 | 13.38 | +90.6% | 9.67 | 41.60 | 21/21 |
| extreme | background_read | 11.65 | 19.07 | +63.8% | 35.78 | 54.38 | 5652/5675 |
| extreme | duplicate_burst | 36.57 | 60.66 | +65.9% | 60.61 | 76.64 | 48/48 |
| extreme | rival_bid | 125.31 | 47.96 | -61.7% | 125.31 | 47.96 | 12/12 |
| extreme | skip | 104.69 | 128.91 | +23.1% | 110.55 | 147.68 | 39/39 |
| extreme | bid | 42.08 | 88.14 | +109.4% | 42.08 | 88.14 | 6/6 |
| extreme | GET room-players | 8.44 | 16.57 | +96.4% | 13.03 | 65.77 | 246/272 |
| extreme | GET auctions | 11.70 | 16.01 | +36.8% | 14.44 | 23.10 | 21/21 |
| endurance | background_read | 29.15 | 48.61 | +66.8% | 68.00 | 100.91 | 139540/140663 |
| endurance | duplicate_burst | 23.97 | 49.07 | +104.7% | 35.48 | 53.69 | 48/48 |
| endurance | rival_bid | 151.02 | 25.99 | -82.8% | 151.02 | 25.99 | 12/12 |
| endurance | skip | 113.55 | 88.79 | -21.8% | 188.24 | 156.38 | 7947/7947 |
| endurance | bid | 55.50 | 63.36 | +14.2% | 113.95 | 95.02 | 273/273 |
| endurance | GET room-players | 28.22 | 26.07 | -7.6% | 52.33 | 55.84 | 1890/1908 |
| endurance | GET auctions | 51.05 | 73.70 | +44.4% | 80.39 | 130.13 | 241/237 |

Competing bid improvements are encouraging but only 12 samples per workload. Duplicate bursts are 48 samples; P95 changes are noisy. Background reads have much larger sample counts; extreme and endurance regressions deserve investigation. Endurance GET auctions P95 rose 51.05 → 73.70 ms (44.4%), even though GET room-players P95 decreased. Smart Skip improved in endurance; CPU reduced moderately; RSS slightly increased. No causal claim about DB contention or polling without telemetry.

## Required vs optional

| Item | Decision | Reason |
|---|---|---|
| Existing 6G source | Keep | All planned functional gates passed; source matches intended design. |
| Actual room feed telemetry | Required for 6H | Distinguish DB pulls from publication and coalescing; no invented cache-hit counter. |
| Combined authorization and timer admission timing/counts | Required for 6H | Quantify two newly introduced paths and scheduling pressure. |
| Exact 6G baseline | Required for 6H | Compare instrumentation overhead separately from 6F-to-6G changes. |
| SQL indexes, Smart Skip rewrite, connection pool resizing | Defer | Need query/pool evidence; avoid changing tested engine blindly. |
| Whole replay-batch deadline, idle completed feed tuning, >4-room/saturated scheduler tests | Optional hardening / further tests | Existing per-frame deadlines and fallback polling work; no failure in supplied tests, which cover 3 rooms only. |
| Redis/Kafka/external broker | Skip | No demonstrated requirement at current scale. |

## Compatibility review

Original 6H installer anchors in main.go, router.go, manager.go and auction_engine_service.go are still valid. It does not replace the 6G scheduler or realtime feed, but it leaves the actual feed/auth/scheduler hooks unconnected and defaults to 6F comparison. Revised installer adds only targeted hooks in room_feed.go, presence_repository.go and timer_scheduler.go, with seven blob checks and no full-file replacements. Existing realtime_handler.go, realtime_repository.go, tests, migrations, env, assets and other files untouched. Dashboard is now 29 panels; new categories are required in scrape gate. Historical 6F comparison does not trigger primary performance REVIEW by itself.

## Verification boundary

GitHub source inspection and all insertion anchors verified, standalone Go telemetry race tests passed three repetitions, baseline consistency checks, synthetic comparator tests, config syntax and dashboard layout checked. Full Go 1.26 compile, Docker, pgx integration, runtime metrics, and actual 6G+6H stress tests must run on user checkout. No code pushed or applied to GitHub. No new measured performance outcome.
