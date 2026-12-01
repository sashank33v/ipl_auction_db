# IPL Auction Arena — 6H Observability & Performance Validation (6G-compatible revision)

**Delivery:** supersedes the original `arena-6h.zip`. Target: GitHub main `5903b7e17c5dd0e38726cb09a9a5bc2f3757db5d` (the user's committed shared-room-feed 6G, NOT the earlier recovery patch). All seven target Go blob fingerprints and edit anchors verified through GitHub. The installer refuses dirty working trees, mismatched fingerprints/anchors, symlinks, and existing payload files. It performs narrow instrumentation edits, not full-file source replacement. No schema changes, additional modules, auction-rule/API changes, player assets, `.env` changes or GitHub writes. The user-reported 6G build, race and four stress workloads passed; full 6H build and runtime validation remain local gates. Discord remains 6I.

## 1. Architecture and coverage

```text
REST / WebSocket -> existing Chi/auth/handlers -> existing 6G engine
                 |                              | actor / timer hooks
                 +----------- bounded telemetry +
                              |
                       127.0.0.1:9464/metrics <- Prometheus :19090
                              |                          |
                     sanitized JSON file             Grafana :13000
                              |                          |
                         Alloy :19445 -> Loki :13100 ----+
```

| File/path | Purpose |
|---|---|
| `backend/internal/observability/metrics.go` | Counter/gauge/histogram exposition, concurrency-safe metrics, private independent listener, bounded DB collection |
| `realtime.go` | Actual shared-feed DB pulls, explicit refresh wait, authorization, active feeds, queued/coalesced notifications, timer admission |
| `http.go` | HTTP status/route-template latency, separate WebSocket hijack/session counters, preserves HTTP/1 Hijacker/Flusher/ReaderFrom |
| `db.go` | pgx pool counters and connection gauges, pending/failed outbox counts and oldest pending age, 2-second query deadline every 15s |
| `process_linux.go`, `process_other.go` | Linux process CPU/RSS/peak RSS, no external exporter required; portable fallback |
| `logs.go` | Optional sanitized JSON REST log; bounded queue (2048), nonblocking enqueue, 20 MiB current + one rotated file |
| `metrics_test.go` | Histogram, disabled mode, bounded labels, HTTP/1 upgrade, race and scrape tests |
| `install.py` | Seven fingerprint-guarded Go instrumentation edits; copies only new files |
| `monitoring/6h/` | Compose, Prometheus rules, Grafana 29-panel dashboard and datasources, Loki and Alloy config |
| `scripts/run_validation_6h.sh` | Rebuild, vet/race tests, create four fresh DBs, run identical stress targets and full lifecycle, scrape evidence, comparison and stack verification |
| `scripts/compare_performance_6h.py` | Correctness gates, latency/RSS comparisons and review flags |
| `scripts/collect_telemetry_6h.py`, `verify_stack_6h.py` | Scrape proof per workload, Grafana provisioning, Prometheus data, alert rules and Loki log verification |
| `docs/observability/6f-baseline.json` | Original 6F numerical baseline; verified against original combined-results.json |
| `docs/observability/6g-baseline.json` | Actual post-6G numerical baseline normalized from 6g-combined-results.json; local paths, raw process samples and fixture IDs omitted |

### Semantics / limitations

- REST latency is end-to-end server middleware duration, not network/client latency. Status is the emitted HTTP status. Route labels are registered Chi templates, never raw paths, UUIDs, cookies, query strings, headers or request bodies. Non-hijacked `/ws/` requests are counted separately; hijacked handlers are excluded from REST latency. The active WS gauge measures hijacked handlers, not authenticated room presence. WS session time is transport handler lifetime, not frame latency.
- Actor latency covers `Manager.Do`, including queue wait and execution; in-flight is **not** queue length. `busy` identifies `ErrBusy` on that path; other business errors are not necessarily server faults. Timer latency covers `Advance` execution, not scheduler deadline lateness. CPU percent uses one logical core as 100%; RSS is Linux process-only. Prometheus histograms are bucket estimates, unlike the exact client percentiles in the stress report.
- Collector uses existing pgx pool, one short indexed read every 15s, no transaction writes. It contributes a small amount of DB load and its own acquisition counts. On collection failure, gauges disappear and `arena_db_collection_success=0`; no invented zero values. Metrics listener only binds 127.0.0.1. Startup bind failure disables telemetry but leaves the auction backend operating. Default off. No public API metrics route.
- Request logs are optional and best effort, separated from the existing application stdout logs. Do not forward stdout indiscriminately: existing logger may include raw paths. Queue overflow increments a counter; process shutdown or rotation may lose final log lines. Do not use as durable audit trail. Prometheus alerts are local rules displayed in Prometheus/Grafana; no external notifications/Alertmanager credentials configured. Loki single-node retention is 72h; Prometheus retention 7d/1GB; monitor volume space. No external telemetry, no paid cloud services. These pinned example image tags are not an assertion of current patch/security status; review/update them before production.
- Actual 6G instrumentation is wired into `room_feed.go`, `presence_repository.go` and `timer_scheduler.go`. `arena_feed_pull_duration_seconds` counts actual completed feed DB calls (`snapshot`, `unchanged`, `error`), not hypothetical cache hits. `arena_feed_fresh_duration_seconds` measures explicit fresh-request wait. `arena_feed_notifications_total` counts queued versus coalesced notifications (not lost durable events or actual WS writes). `arena_socket_authorization_duration_seconds` measures the combined session/membership query, with bounded outcomes. `arena_timer_admission_total` distinguishes admitted, duplicate and saturated attempts; saturation is not a failed auction. `arena_feed_active` counts running feed workers. Feed and scheduler logic remains the existing committed implementation. No per-socket send latency, exact actor queue depth, exact settlement deadline lag, tracing, database server-wide CPU/RSS or production HTTPS claim.

## 2. Install after 6G is committed and locally verified

Stop live/test auction servers safely. Do not start 6H against a dirty 6G working tree. Review files and commit only your intended 6G source (never `.env` or credentials), then:

```bash
cd ~/Arena
unzip -q ~/Downloads/arena-6h-revised.zip -d ~/Downloads
python3 ~/Downloads/arena-6h-revised/install.py --repo "$PWD" --check
python3 ~/Downloads/arena-6h-revised/install.py --repo "$PWD"
git diff --check
go build ./...
go vet ./...
env -u IPL_TEST_DATABASE_URL -u IPL_OUTBOX_TEST_DATABASE_URL -u IPL_6E_TEST_DATABASE_URL -u IPL_6E_LIVE_BASE go test -race ./...
```

Do not run the install twice. `--check` reads and formats prospective edits without modifying the tree. If any anchor mismatch occurs, stop. Do not force overwrite the 6G version. The edits below are matched to the actual committed 6G source. If another commit changes any targeted file, stop and review the mismatch rather than bypassing fingerprints. If you already applied the old 6H package, do not install this revision over it; retain your work and reconcile first.

- `backend/cmd/server/main.go`: import `github.com/sashank33v/ipl_auction_db/backend/internal/observability`; after `ctx` and `db` exist (`defer stop()`), call `observability.Start(ctx, db)`.
- `backend/internal/api/router.go`: import same package, add `r.Use(observability.HTTP(func(req *http.Request) string { if rc := chi.RouteContext(req.Context()); rc != nil { return rc.RoutePattern() }; return "" }))` immediately after RequestID and before recovery/auth/CORS middleware. Do not pass raw paths.
- `backend/internal/rooms/manager.go`: make existing `Do` error return named `obsErr` (same Go method signature), add `obsStart := observability.BeginActor()` and `defer func(){observability.EndActor(obsStart, obsErr == ErrBusy, obsErr != nil)}()` at entry. Do not change the actor's ordering or queue policy.
- `backend/internal/services/auction_engine_service.go`: name existing `Advance` returns `obsTransition string, obsErr error`, add `obsStart := observability.BeginTimer()` and `defer func(){observability.EndTimer(obsStart, obsTransition != "", obsErr != nil)}()` at entry. Preserve all worker scheduling and transaction logic.
- `backend/internal/handlers/room_feed.go`: record pull duration/outcome, fresh wait, feed worker lifecycle and exact queued/coalesced notification counts. The existing one-slot select is unchanged in behavior; the counters distinguish actual decisions. No replacement feed, changes to replay history or altered poll intervals.
- `backend/internal/repository/presence_repository.go`: time `SocketAuthorized` and label allowed/denied/error without changing its SQL or authorization result.
- `backend/internal/services/timer_scheduler.go`: count accepted, duplicate and saturated admission decisions without changing worker cap, deduplication or scheduling order.
- The `realtime_handler.go` and `realtime_repository.go` committed 6G files are **untouched**. No recovery patch is needed. No changes to auction skip SQL or database indexes are included without profiling evidence.

## 3. Start local monitoring stack

Linux Docker Engine + Compose v2 required. Host network is intentional for locally running Go server and explicitly loopback listeners, not a production Compose template. The ports 13000, 19090, 13100, 19095, 19445, 9464 must be free. Existing unrelated containers/volumes are never stopped. The wrapper generates a unique local Grafana admin password (ignored runtime directory, mode 0600) only on first use; retain it. Docker privileged users can inspect container environment; keep the machine local/trusted. Password applies to first Grafana initialization; existing Grafana volume retains prior password. Do not expose these services over a public interface.

```bash
cd ~/Arena
bash monitoring/6h/stack.sh check
bash monitoring/6h/stack.sh up
bash monitoring/6h/stack.sh ps
```

Open http://127.0.0.1:13000, user `admin`, password from `monitoring/6h/runtime/grafana-password` (read locally; don't paste in chat). Select **IPL Auction Arena → IPL Auction Arena — 6H Observability**. Dashboard uses automatically provisioned `arena-prom` and `arena-loki`. Prometheus UI: http://127.0.0.1:19090/alerts. The exporter-down alert is expected when the managed test server stops. `bash monitoring/6h/stack.sh down` stops only this project and retains volumes. `check` performs config validation using image binaries and may pull images. If an image tag is unavailable, use a reviewed compatible version with the `ARENA_*_IMAGE` overrides; do not blindly upgrade. Real Docker execution was not available in generation environment.

## 4. Run all four workloads and validate in one command

Use the same local terminal with your existing `IPL_STRESS_DATABASE_URL` exported securely. The script checks it is a local disposable `ipl_auction_stress_*_test` DB URL, never prints the password, uses your existing fixed runner and fresh databases with migration 10 and 543 master players. It does not use old binaries. It builds the latest checked-out code and never deletes existing data. Existing `.env` is read by the app, overridden with test DSN and dedicated port 8891 by the runner. Prometheus listens at 9464 for test server metrics. The script retains all four databases/reports and records the Git HEAD, source diff stat, Go version and runner SHA. For a clean audit, commit reviewed 6H code first or retain the exact diff with the report. Full tests use real timers; the script runs sequentially and continues to later workloads after runner failures. A failed setup/build is an intentional stop. Avoid running other performance-heavy applications during comparison.

```bash
cd ~/Arena
bash scripts/run_validation_6h.sh
```

By default it verifies the real Docker monitoring pipeline after workloads. If only testing core metrics without stack, explicitly run `ARENA_VERIFY_STACK=0 bash scripts/run_validation_6h.sh` and mark stack verification pending. Docker services consume resources, so compare with a similar stack state if isolating overhead. The default primary gate uses the embedded **6G-only baseline**. The same new reports are also compared against 6F in `comparison-vs-6f.md` for historical context, not a second run. To override the primary comparison with another verified 6G-only baseline:

```bash
ARENA_COMPARISON_BASELINE=/absolute/path/to/6g-combined-results.json bash scripts/run_validation_6h.sh
```

6F baseline: 161,297 HTTP requests, zero HTTP 5xx, 120 integrity checks, 4 PASS. Endurance P95 background read 29.15ms, duplicate 23.97ms, competing bid 151.02ms, skip 113.55ms, regular bid 55.50ms, peak Go RSS 30.67MiB. Same 4/5/6 participants and 30/75/150 configured background reads/s, 75 in full mode. Compare actual measured request counts too; configured pacing targets are not independent throughput measurements. Full run settles 1,629 main-player auctions and 3 mini-auction/completion workflows. No speedup claim until local results exist. 6G endurance: 151,288 requests, background-read P95 48.61ms, duplicate-bid P95 49.07ms, competing-bid P95 25.99ms, Smart Skip P95 88.79ms, regular-bid P95 63.36ms, peak RSS 31.97MiB. Baseline 6F vs 6G+6H conflates both changes. The primary 6G comparison is more relevant for observability overhead, but hardware/load/stack conditions may still differ. CPU mean is computed using elapsed intervals of samples with the same PID; no cross-restart delta. All CPU percentages are per logical core, not whole system.

### Outputs and acceptance

`~/arena-stress-results/6h-.../` contains quick/heavy/extreme/endurance reports, logs, telemetry snapshots, telemetry.json, combined-results.json, comparison.md, stack-verification.json (when enabled), run-status.tsv and source provenance. Exit 0 means correctness and telemetry checks passed and no proposed performance review threshold triggered; exit 1 means failure, exit 3 means review thresholds triggered, not auction failure. Hard gate all planned room checks, zero 5xx, no background/WS errors, exact topology and full lifecycle, sampled metrics for each run, valid latency/resource samples. Local provisional review flags: P95 >30% AND >5ms worse for metrics with ≥100 samples in both runs; peak RSS >50% AND >10MiB worse. Competing bids and duplicate burst short-sample results are descriptive; repeat those for robust comparisons. CPU and elapsed time descriptive, not acceptance caps. No invented production SLA. If any flag appears, profile, re-run same workload and review before declaring 6H done. All six additional shared-feed/auth/scheduler metric categories are now required in per-workload scrape evidence. Historical comparison performance flags are informational, while a primary comparison REVIEW returns exit 3. Both comparison correctness gates must pass. Small duplicate/competing samples (48/12) are descriptive and not automatic hard failures. A single run is not a controlled repeated benchmark.

## 5. Manual smoke (curl and Postman)

During the managed run, in another terminal (or an intentionally launched disposable development server with ARENA_OBSERVABILITY=1 and ARENA_REQUEST_LOG set):

```bash
curl -fsS http://127.0.0.1:8891/health
curl -fsS http://127.0.0.1:9464/metrics | grep -E '^arena_(http_request_duration_seconds_count|ws_active|db_collection_success|db_pool_acquired|outbox_pending|process_resident_memory_bytes)'
curl -fsSG http://127.0.0.1:19090/api/v1/query --data-urlencode 'query=up{job="arena"}'
curl -fsS http://127.0.0.1:13100/ready
curl -fsSG http://127.0.0.1:13100/loki/api/v1/query_range --data-urlencode 'query={job="arena-requests"}' --data-urlencode 'limit=5'
```

Expected: health 200, metrics text and health counter; up=1 while app running; successful DB collector after first sample; WS active >0 during live room connections; actor/timer series appear after commands; Loki logs contain route template/status/duration and no secrets. After server exit metrics connection should fail and `up` eventually 0. On the public app port `/metrics` should not be exposed (404 or auth denial). Use same GET URLs in Postman, no auth header needed for loopback telemetry, URL query parameters on Params tab. Do not create additional fixtures while benchmarking. If running smoke outside benchmarks, verify real authorized WS upgrade using existing test cookies and normal room URL. Verify `/metrics` is reachable only locally. Grafana Explore select Arena Loki, query `{job="arena-requests"} | json`; check dashboard during auction, and widen time range for completed runs. Test alert expressions in Prometheus without deliberately corrupting the DB. Never expose Loki, Prometheus or metrics listener publicly.

## 6. Evidence and verification status

Revised standalone stdlib telemetry race tests passed three repetitions on Go 1.23.2 (pgx-dependent db.go excluded). All seven exact target Git blob IDs and all insertion anchor counts verified against commit 5903b7e. YAML/JSON/Python/shell syntax and non-overlapping 29-panel dashboard layout checks passed. Both baselines passed the comparison schema/correctness checks; synthetic comparator checks returned PASS for equal baseline, REVIEW for historical regressions, FAIL for missing feed telemetry. No full post-6G Go 1.26 application build or Docker/PostgreSQL test was performed here; local preflight, actual compile, live telemetry and full stress run remain required. No actual new performance measurements were generated. No actual code was pushed or applied to the user's repo. Keep the actual 6G changes intact. Final commit after verification, e.g. `feat: add arena observability and performance regression validation`.

Config references (for reviewed local configurations): https://grafana.com/docs/loki/latest/configure/examples/configuration-examples/ ; https://grafana.com/docs/alloy/latest/reference/components/loki/loki.source.file/ ; https://grafana.com/docs/grafana/latest/datasources/prometheus/configure/ .
