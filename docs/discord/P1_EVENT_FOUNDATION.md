# 6I-P1 — Read-only architecture and event foundation

Target baseline: local `feature/6i-discord`, commit `8273294464d0450a2317d7a74f1373d4b9e822ae`. The original renderer, existing OAuth, core server, Discord resource mappings, presence endpoint, channel permissions and five-channel design remain intact. No paid AI, new channel, or auction command. New event messages are factual; the advanced P6 commentary engine is intentionally not part of this milestone.

## Application

Stop only the companion on 8895 using Ctrl+C in its terminal; leave core on 8888 running and the auction in RECOVERING. Unzip the package outside the worktree and execute `bash apply.sh`. The installer checks branch/HEAD, clean staged state, the exact source hashes and allowed changes. It runs Go build/vet/race, repeated companion tests, takes a private database dump, applies migration 12 transactionally on the named local test DB, creates an independent restricted role, writes a private DSN file (0600), verifies core write denial and projections, and exercises the store on a new disposable database. The fixture DB/role are retained for audit; never use them as the live database. No existing database is dropped. The original env is unchanged. No automatic git commit or push.

Start the upgraded companion:

```bash
cd ~/Arena-6i
DISCORD_ENV_FILE="$HOME/.arena-discord-live.env" \
DISCORD_DATABASE_URL="$(cat "$HOME/.arena-discord-p1.dsn")" \
/tmp/arena-discord6i-p1
```

In another terminal `cd ~/Arena-6i && bash scripts/check_discord6i_p1.sh`. Do not resume the auction. The smoke test compares current mapped authoritative events with the journal and acknowledgements and checks server health. For Postman: GET `http://127.0.0.1:8888/health`, GET `http://127.0.0.1:8895/discord/health`, GET `http://127.0.0.1:8895/metrics`; no auth required for these local health endpoints. For the existing authenticated status endpoint GET `/discord/rooms/{room}` use the existing Arena session cookie without sharing it. No auction mutation tests against live DB.

## Architecture and semantics

- The same repeatable-read/read-only projection remains the source of the latest dashboard snapshot. Presence remains a GET-only loopback route. Companion SQL credentials cannot mutate core auction tables; startup refuses roles with inherited elevated privileges, schema/database creation, core table/column writes, ownership, or accessible user-defined security-definer functions. The role can write only companion metadata; it has limited user/session read columns. Existing core DB credentials are not altered. Host slot allocation uses a namespaced transaction advisory lock rather than core row locks; worker revalidates membership and room lifecycle.
- `discord6i_event_cursors`: latest captured sequence per slot generation + auction. `discord6i_event_queue`: unique source event ID/sequence, payload, rendered factual line and acknowledgement time. `discord6i_event_batches`: immutable delivery body, range, target channel, attempt and acknowledgement. Capture transaction advances only over contiguous sequences, with limit 250 per cycle; source events are append-only and not claimed from the core outbox. Committed events before P1 are backfilled from sequence 1 for existing mapped auctions. The original rolling summary stays as a separate recent-event view, so historical facts may appear both in summary and feed.
- Delivery is chronological and one outstanding immutable batch per auction. Normally one event/message; backlog above eight events compacts up to eight into a catch-up message. A definitive 429 retains the batch and uses existing client cooldown; transport/5xx/uncertain success retains attempted marker. Recovery checks bot-authored message history up to 2,000 messages and verifies deterministic marker. If absent, fail closed: no automatic resend, no silent event loss, explicit pending state. This may require operator review and block subsequent events; exactly-once delivery is not claimed. A deleted/replaced channel with an unresolved batch also blocks until reviewed. Never clear an attempt just to force progress. P1 does not supply automatic repair for these edge cases. A verified existing marker can be acknowledged automatically on subsequent cycles. Core auction operation is unaffected. The worker is single-instance per DB/guild and capture is attempted before Discord preflight; prolonged external API stalls can delay the next capture but core retains the events.
- Old generation journal rows are removed only during existing verified resource cleanup/reuse; archive selection rejects outstanding or uncaptured events. P1 journal is a delivery ledger for current mapped generations, not permanent audit history. Core event history is untouched. There is no new voice or interaction feature in P1.

## Recovery

If installation fails, keep output and private backup. Do not reset or clean the worktree, and do not roll back migrations casually. The known P0 code can be restored via targeted checkout from commit 8273294 (only changed paths listed in manifest), with original companion DSN. Migration 12 is additive so P0 can run with it, but do not run P0 if a pending P1 journal must be preserved through slot reuse. Ask for a tailored rollback before restarting P0. No DB restore has been performed on the live test DB; the private dump is for disaster recovery, not routine rollback. Never share the DSN, dumps or credentials.

## Validation status when packaged

Reconstructed P0 companion files from the original ZIP and three applied fixes, matched against the reported P0 audit. `gofmt` parsed all changed Go files; isolated standard-library event text tests passed using the real baseline renderer and state types. Shell syntax checks passed. Full project compilation and database/Discord acceptance cannot be run in the packaging environment: installed Go 1.23.2, project requires 1.26.0, dependency/toolchain downloads blocked, no live PostgreSQL/Discord connection. The local installer and smoke checks are mandatory completion gates. Fixture test covers 270 events, 250-row page boundary, repeated capture, durable batch after re-read, duplicate ACK rejection and sequence-gap rollback; marker recovery unit test covers correct bot identity and false marker author. External Discord outage, live restart with pending messages, and P6 editorial diversity remain additional integration/quality validation.
