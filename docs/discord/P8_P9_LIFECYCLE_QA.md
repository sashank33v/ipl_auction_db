# P8/P9 — Lifecycle hardening and QA gates

## P8 implementation

Based on P7 integrated source (P5/P7 patches applied over P6 archive). The existing two-slot allocation, generation-specific channels, archive behavior and read-only core permissions are retained. No new migration, guild privileges, auction endpoint or configuration changes.

- Channel creation must confirm the exact returned ID format, name, type, parent and initial bot-only ACL. Duplicate/invalid IDs in channel inventory fail closed. Before retirement, remove access ledger grants, lock category and children, then re-list to verify the same identities and exact locked ACLs before deleting. After deletion, re-list to confirm absence, including resources recovered from a lost creation acknowledgement. Failed cleanup prevents slot reuse. Concurrent manual Discord changes between verification and deletion remain outside atomic control; do not manually modify managed resources.
- Store writes check affected row count. Access replacement and reuse lock the generation row; nonempty access grants cannot be acknowledged during CLEANING and reuse cannot purge an active generation. This protects persistent metadata, not instantaneous external ACL revocation. A remote Discord operation already in flight cannot be atomically cancelled by a PostgreSQL update. Existing P3 authorization rejects CLEANING and degraded slots.
- `--p8-check` uses one repeatable-read read-only transaction: per-host quota, slot freshness, ownership/archive status/history, unique channel identities, authorized access ledger, complete mapped event delivery and delivery batch receipts. Deleted core rooms or a changing lifecycle can make audit fail; investigate or rerun after stable state. P7 check separately verifies actual live ACLs; no DB-only assertion can prove real remote deletion.

## P9 implementation

- REST serialization now supports cancellation while waiting behind another request, without weakening request pacing or 429 cooldown. Offline stress checks 128 concurrent cancelled waiters behind an intentionally stalled local HTTP request; none reach the mock server. Existing 429 header and permission receipt tests are retained. Cycle/slot last and maximum duration metrics (milliseconds) are process-lifetime observations, not percentiles or service-level guarantees.
- `test_discord6i_p9.sh` runs the whole companion package three times under the race detector and collects ACL and commentary benchmarks. Fixture env vars are cleared to ensure default tests cannot mutate a DB. Results depend on host and must be reviewed, no fabricated latency threshold. `check_discord6i_p89.sh` checks healthy core and companion, two stable observations with no new failures/rate limits, P1/P2/P3/P7 and P8. No auction events are generated. It requires the existing local ports and restricted DSN; if using other ports adapt the script locally. Audit CLI requests are GET-only except P1 zero-row denial probes rolled back by the existing implementation.

## Disposable DB fixture (explicit opt-in, no live guild)

Use a freshly migrated local database whose name ends in `_test`, version 12 clean, with zero users and rooms. Use a separate fixture-owner DSN, NOT the live restricted DSN. Existing fixture test validates these preconditions and deliberately leaves fixture records. Do not point it at the recovering auction DB. Use new empty database for each repetition. Test covers concurrent host quota, stale generation source auth, moderation, OAuth replay, archive/cleanup, event batch/cursor integrity, and now stale access/resource/ready and active reuse rejection.

```bash
IPL_6I_ALLOW_FIXTURES=1 IPL_6I_TEST_DATABASE_URL="$P9_FIXTURE_DSN" \
  go test -race -v ./backend/internal/discord6i -run '^Test6IStoreIntegration$' -count=1 -timeout=5m
```

## Real acceptance matrix — separate disposable room/guild, never the recovering room

Use ordinary linked accounts A/B and outsider C; owner/admin bypass cannot prove privacy. Independent fixture databases must use separate Discord guilds. Do not change live DSN or guild to run fixtures.

| Test | Required observation |
|---|---|
| Concurrent room enables | Two slots per host, third active enable rejected; different host has independent quota |
| Complete/cancel room | Historical panels readable for eligible members; chat send and new voice join denied |
| Reuse archived slot | Old category and all five children absent before new generation; no old member grants or stale interactions |
| Unlink/block/relink/unblock | Ordinary member access revoked then restored only after valid reconciliation; outsider denied; dashboard writes denied |
| Interrupted cleanup/Discord 429 | No premature slot reuse; recover on retry; no duplicate channel or event delivery; operator handles ambiguous events |
| Fresh P6 commentary | New nominations, bids, sales and unsold events delivered once; restart at mid-battle; no fabricated facts |
| P5 populated squad | Player details, acquisition order, pagination, role filters; 11 owned players, <=4 overseas, keeper required; private and preview-only |
| P4 active visuals | Current player and crest, countdown, bid battle, upcoming pool, smart skip and sale celebration; inspect desktop/mobile |
| P7 ordinary communication | Text and voice work for same-room participants only; actual outsider denial; operator may need to manually disconnect existing voice users |
| Load | Disposable 4- and 10-participant auctions, 543-player replay, concurrent controls, repeated restart; collect cycle/slot time, core latency, event lag and 429s; compare to baseline, record limits |

No acceptance case may alter the existing recovering auction. P8/P9 package is not full production sign-off. Full Go 1.26 build, integration fixture and real Discord/performance/visual acceptance must be performed on the user's system. Offline testing uses actual stdlib-compatible source subset with extracted Slot declaration, not a complete application build.
