# 6J — Admin Analytics (main-based core release candidate)

Main baseline `a5673092322d84ccd55e15c6f91c8ef7470f948e`. Do not merge Discord to install this patch. The original seven dashboard sections are adapted from the supplied builder; an optional eighth Discord section reports aggregate database state when Discord tables and grants exist. No new auction commands, core transaction changes, Discord client, new credentials for Discord or player dataset changes.

## Independent migration (important)
Core migration 10 remains unchanged. Do **not** put analytics migration 13 in `backend/migrations` before Discord 11/12 are applied: a single migration version tracker would skip 11/12 later. Analytics uses `backend/analytics/migrations/000001_analytics.up.sql`, explicitly run once as the database owner. Its own `arena_analytics.schema_version` is the ledger. No DDL touches core tables. Rollback is explicitly scoped to the analytics schema; it deletes collected analytics and must not be run without backup/approval. Core migration commands never manage this schema.

## Disposable QA deployment (never use live DB for first test)
Use a clean core v10 test database or restored disposable v12 QA DB. Confirm the name ends in `_test` and core migrations are clean. Use the existing isolated QA core on port 9888, with its own runtime `.env`. Stop the QA core before rebuilding. Never resume a live auction.

Example from repo root, replacing `YOUR_TEST_DB` with the verified disposable database name:

```bash
QA_DB=YOUR_TEST_DB
[[ "$QA_DB" == *_test ]] || { echo 'STOP: not a test DB'; exit 1; }
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$QA_DB" < backend/analytics/migrations/000001_analytics.up.sql
sudo -u postgres psql -X -d "$QA_DB"
```

Inside psql (use a fresh unique role per environment; check `\du` first):

```sql
CREATE ROLE arena_analytics_qa LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
\password arena_analytics_qa
\q
```

Run grant script with an absolute or readable repo path (postgres OS user must be able to read the SQL file; piping avoids home permissions):

```bash
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$QA_DB" -v analytics_role=arena_analytics_qa < backend/analytics/grant_runtime.sql
```

If you already have Discord migrations 11/12 in the disposable DB, optionally run the same command with `backend/analytics/grant_discord_read.sql` instead. Never grant access to Discord OAuth state, IDs or tokens. Do not grant broad `ALL` or `SELECT ON ALL TABLES`. If PostgreSQL grants CREATE on public schema to PUBLIC, startup refuses analytics; use a disposable DB with restricted PUBLIC schema ACL, not a global production privilege change.

Set `ARENA_ADMIN_ANALYTICS_ENABLED=true` and `ARENA_ADMIN_ANALYTICS_DATABASE_URL` to the new restricted role connection URL in the QA core runtime environment (not checked into git, not the original DATABASE_URL). Use the same database and connection endpoint as core. Do not share passwords/DSNs. Leave disabled in production until QA passes. Missing or invalid grants/schema disable analytics rather than halt the core; check startup logs. Pool max 2. Queries are time-limited; heavy historical scans can still compete for PostgreSQL CPU/I/O, so run load tests before rollout. This version deliberately adds no indexes to core tables.

## Endpoints
- GET `/admin/analytics` embedded admin page and `/app.js`, `/styles.css` under same prefix; authenticated administrator only.
- GET `/admin/analytics/overview?days=7` or `?from=YYYY-MM-DD&to=YYYY-MM-DD` (inclusive IST dates, max 90 days).
- GET `/admin/analytics/live` (5s cache); optional `discord` data omitted if unavailable.
- POST `/activity/heartbeat` authenticated user only, existing origin middleware, rate-limited analytics writes. Frontend helper `docs/frontend/arena-activity.js` is not automatically integrated into the user's future frontend.

Open the page on the **same configured public origin** that routes `/admin/analytics/*` to the core and carries the existing session cookie. For local QA browser proxy, add an authenticated passthrough of `/admin/analytics` and its subpaths if missing; alternatively use localhost:9888 with a valid cookie for that host. Do not expose the backend directly to the public Internet. Existing `Auth` and `AdminOnly` apply on each request, including assets. The built-in page is not a login UI. Promote only a dedicated disposable account to administrator using the existing `users.is_admin` field, do not alter production roles. CSV export contains aggregate daily data only.

## Validation
Run `go build ./...`, `go vet ./...`, `go test -race ./... -count=1` with Go 1.26 and real dependencies. Use disposable DB credentials only in explicitly opted-in integration tests. Run `bash scripts/check_admin_analytics.sh ADMIN_COOKIE_FILE NORMAL_COOKIE_FILE` with curl cookie jars from separate QA accounts (files chmod 600). The script checks 401/403/200/204, range bounds and response contracts. Test disabled flag returns 404 when using valid session. Test read-only role rejects core UPDATE/DELETE in disposable DB. Validate migration rollback on separate disposable copy. Confirm 4/10-player concurrency, Smart Skip, recovery, and Discord synchronization under analytics polling before production.

## Limitations
Observed activity, not precise physical presence. Started auction membership is not proof of a bid. Presence registry is single-process. No full historical backfill. Activity and per-minute samples retained 120 days, with bounded hourly cleanup; historical core counts can change after deletion. New frontend must wire heartbeat; HTTP recent sessions and socket presence work without it. Current report uses current franchise registry. D1 only; D7/D30, durable cross-user admin audit, multi-instance presence and pre-aggregated scale-out are next milestones. Optional Discord metrics are DB counts, not network rate-limit or gateway metrics. Go build/race, SQL application, permission tests, and real UI QA must pass on the user environment before rollout.
