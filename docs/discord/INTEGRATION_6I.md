# 6I — Discord companion (backend implementation candidate)

## Baseline and boundaries

Based on inspected main commit `5903b7e17c5dd0e38726cb09a9a5bc2f3757db5d` (6G). 6H validation is pending in the user's other checkout. This package adds a standalone Go service, migration 000011, an optional authenticated loopback presence endpoint, tests and docs. The existing router receives one registration; no replacement of realtime handler, room feed, timer, transactions, 6H instrumentation, monitoring paths, `.env`, assets or dependencies. Run in a separate Git worktree, not the active stress checkout. No remote GitHub write or real Discord API mutation was performed during package creation.

### Intentional design decisions

- Website Create Room remains authoritative. The frontend calls `POST /discord/rooms/{room}/enable` as an optional second step; failure must not undo room creation. Existing room participant count and host-join behavior remain unchanged. The frontend itself is not implemented in this milestone.
- One Discord guild managed by the operator. Two persistent logical slots per host, database quota serialized by host row lock. Use unused slot first, then archived slot; new room gets new generation, fresh category and 5 channels. No server-wide invitation grants private group access.
- Users explicitly consent to OAuth2 `identify guilds.join`. Link is bound to current Arena session and single-use expiring state. No access or refresh tokens persisted. Discord identity mapping is one-to-one; unlink deactivates the mapping, permission removal is asynchronous, and re-linking the same identity is supported. Changing identity or deleting a reserved identity mapping requires operator-reviewed cleanup after revocation. Never delete a mapping while its old private channels still grant access.
- Dedicated private guild, normal players must have no privileged roles. Discord owner and administrators can bypass channel permissions; no app can hide channels from them. This implementation uses direct per-member permission overwrites (no generated roles). Three bot-only dashboards, text and voice for linked participants, archive read-only. Membership screening must be completed. Host moderation blocks/restores access in their own room only; no guild bans, kicks, role grants, or auction-side moderation.
- Room generation is retired before reassignment. Worker locks old managed channels, deletes only known generation resources and confirms their absence before updating the slot. Unexpected child, renamed/moved resources, duplicate names, missing permission or API failures prevent reuse; operator must investigate. Old Discord messages/chat are deleted with channels, not copied into PostgreSQL. Core auction records remain; archive table stores final dashboard summary. Never manually add channels or move/rename managed categories. Do not change guild ID for an existing binding database.
- Dashboard reads are repeatable-read SQL projections; existing bid-limit and skip-state helpers are reused. Current player/role/country/category/base/lead/minimum/increment/deadline, pool/category progress, upcoming main or mini queue, skip votes, franchise purchases with price, purse and squad counts, presence overlay, recent committed events and terminal state. Commentary is a bounded rule-based rolling preview, not an exactly-once event ledger or generated AI text. Actual auction operations stay on website. Public HTTPS player portraits only from configured origin. Unknown presence shown when bridge unavailable; absence in a successful registry read means disconnected. No voice recording, scraping chat, LLM, Redis, Kafka or new library.
- Separate loopback service, 4-connection PostgreSQL pool, 1 worker protected by a DB advisory lock, sequential bounded reconciliation, conservative rate limiter and 429 cooldown, no blind automatic mutation retry. Stable dashboard messages with digest suppression and deterministic nonce/footer recovery. Discord updates are best-effort and can lag (scan delay, number of rooms, rate limits). Revocation and archive deletion cannot be guaranteed during Discord outage; operators must treat a failed reconciliation as an access-security incident and manually revoke affected permissions if necessary. Ordinary group access cannot be reassigned until cleanup completes. Already-read/saved content cannot be erased from participant devices.
- Current design does not implement slash commands, voice auctioneer, DM alerts/watchlists, CSV/PDF generation, or automatic award analytics. Those are enhancements, not prerequisites for core companion. No public bot deployment or distributed multi-instance support proven.

## Install without interrupting 6H

From original checkout, use a separate worktree only. Choose a new path/branch if already exists. Do not force reset local work.

```bash
cd ~/Arena
git worktree add -b feature/6i-discord "$HOME/Arena-6i" 5903b7e17c5dd0e38726cb09a9a5bc2f3757db5d
cd ~/Arena-6i
python3 ~/Downloads/arena-6i/install.py --repo "$PWD" --check
python3 ~/Downloads/arena-6i/install.py --repo "$PWD"
bash scripts/check_discord6i.sh
```

After 6H results pass, commit the reviewed 6I changes on this branch and merge/cherry-pick into 6H branch, resolving the small router registration alongside the existing observability middleware. Do not overwrite the router. Do not apply migration 11 to a database under a running 6H stress test. `monitoring/monitor` is untouched.

## Setup a dedicated test Discord server

1. Create a Discord application and bot in Developer Portal. Install in **your disposable dedicated guild**, not a public community. Disable public installation unless desired. Set redirect URI exactly to `DISCORD_PUBLIC_ORIGIN/discord/oauth/callback`. Use OAuth2 Authorization Code scope `identify guilds.join` for each account. Bot permission integer is **305253393** (computed from the flags used by code). Bot needs Create Invite, Manage Channels, Manage Roles, View Channels, Send Messages, Embed Links, Attach Files, Read Message History, Connect, Speak and Use Voice Activity. Do not give Administrator. It does not set Manage Roles channel overwrites (Discord forbids that for non-admin channel creation). Keep `@everyone` restricted: disable Create Invite, Manage Channels/Roles/Messages/Webhooks/Guild, kicks/bans/mute/deafen/move, Mention Everyone, Create Public/Private Threads, Send in Threads, Use Application Commands, Administrator. Do not assign privileged roles to ordinary participants. Owner/admin bypass is unavoidable. Test using two normal Discord accounts and an outsider, not owner/admin for privacy assertions.
2. Keep bot token, OAuth client secret, presence secret, database credentials outside repo. Copy `docs/discord/discord.env.example` to `$HOME/.arena-discord.env` with mode 600 and edit privately. Use a fresh migrated disposable PostgreSQL DB for both the core server and companion. Set test ports separately from 6H. Do not share same Discord guild between independent fixture DBs; generations and worker lock are per DB, not cross-DB.
3. Apply migration `000011_discord_companion` using your existing migration tool with version bookkeeping on the isolated DB, starting at clean version 10. Confirm version 11 and dirty=false. Do NOT manually run SQL without updating migration history; do NOT run down casually (metadata needed to retire channels).
4. Build and preflight:

```bash
cd ~/Arena-6i
cp docs/discord/discord.env.example "$HOME/.arena-discord.env"  # only first time
chmod 600 "$HOME/.arena-discord.env"
# edit the file securely, fill all placeholders
export DISCORD_ENV_FILE="$HOME/.arena-discord.env"
go build -o /tmp/arena-discord6i ./backend/cmd/discord6i
/tmp/arena-discord6i --preflight
```

Preflight is read-only. Verify app ID/token match, guild membership, bot guild permissions, restricted @everyone role and channel listing. No server mutation. Then run `/tmp/arena-discord6i` from a separate terminal. Configure core `DISCORD_PRESENCE_SECRET` to same random 32+ character value (optional); use your existing root `.env` or exported variables on the *separate test core server only*, and point `DISCORD_CORE_URL` to it. No secret may appear in a URL or browser response.

### Same-origin routing

For actual browser linking, route `/discord/*` to `http://127.0.0.1:8895` via your frontend dev proxy/reverse proxy, and existing API routes to the core server. Preserve cookies, Origin header and paths. Register redirect using the external origin, not an internal address. `ipl_session` uses Path=/ and SameSite=Lax in existing core. Ensure frontend and API share that origin in production; do not expose companion `/metrics` or core `/internal/discord6i/*` via public proxy. Disable query-string logging on OAuth callback to avoid recording short-lived codes/state. Direct curl requests can use loopback with the correct Origin header. Frontend integration belongs to milestone 7.

## API contract (core session cookie required)

| Method | Path | Behavior |
|---|---|---|
| GET | `/discord/health` | DB health; does not prove bot connectivity |
| POST | `/discord/oauth/start` | Returns `authorize_url`; navigate in browser |
| GET | `/discord/oauth/callback` | OAuth state/session validation, joins guild with consent, links identity |
| POST | `/discord/unlink` | Deactivate linked identity; eventual permission revocation |
| POST | `/discord/rooms/{room}/enable` | Host-only, 202 provisioning, idempotent while room active, 409 quota/terminal |
| GET | `/discord/rooms/{room}` | Host/member-only; DISABLED/PROVISIONING/READY/ARCHIVED/RETIRED, linked, access_granted, host_slots_used, optional discord_url |
| POST | `/discord/rooms/{room}/members/{user}/block` | Host-only Discord access restriction for existing member |
| POST | `/discord/rooms/{room}/members/{user}/unblock` | Host-only restore desired access |

All POSTs require exact `Origin` configured in env. No user/host identity or Discord channel ID accepted from client body. Room UUID validated. Access link is a Discord channel deep link, not a public invite; return only after worker records applied access. API errors sanitized; room and core bidding continue on failure. Account link status does not mean private access. If guest has left the guild, restart OAuth link with same account and complete screening.

## Test plan (one local command plus live acceptance)

```bash
bash scripts/check_discord6i.sh
# For DB tests only, create a separate fresh local *_test DB, version 11, zero users/rooms.
# Set IPL_6I_TEST_DATABASE_URL securely (never paste into chat).
bash scripts/check_discord6i.sh --db
```

The opt-in test directly inserts disabled fixture accounts and rooms, races 3 slot allocations, validates access, moderation, OAuth single-use binding, and simulates confirmed cleanup in metadata. It does not call Discord. Fixture DB is intentionally retained. Do not reuse the DB for browser smoke. Standalone subset covers overwrite flags, resource collision/rename fail-closed, rendering, mention safety and 429 handling. No real Discord or PostgreSQL integration test executed in generation environment.

### Live smoke: curl / Postman

Use existing app REST routes to register/login, create rooms, join, assign teams. Use four normal accounts for an auction, plus a nonmember; create three host-owned rooms for quota test. Save test cookie jars with mode 600. Postman: import or login against core, retain cookies for same host; set `Origin` header to configured external origin; use `{{companion}}`, `{{room}}`, `{{user}}` variables. For OAuth, use actual browser with same-origin proxy; don't paste OAuth codes/tokens into ChatGPT or Postman logs.

```bash
BASE=http://127.0.0.1:8895
ORIGIN=http://localhost:3000
# ROOM_ID: real existing room, HOST_JAR/AGENT_JAR/OUTSIDER_JAR: local cookie files
curl -sS "$BASE/discord/health"
curl -sS -b "$HOST_JAR" -H "Origin: $ORIGIN" -X POST "$BASE/discord/rooms/$ROOM_ID/enable"
curl -sS -b "$HOST_JAR" "$BASE/discord/rooms/$ROOM_ID"
curl -sS -b "$AGENT_JAR" "$BASE/discord/rooms/$ROOM_ID"
curl -sS -b "$OUTSIDER_JAR" -w '\n%{http_code}\n' "$BASE/discord/rooms/$ROOM_ID"
curl -sS -b "$OUTSIDER_JAR" -H "Origin: $ORIGIN" -X POST -w '\n%{http_code}\n' "$BASE/discord/rooms/$ROOM_ID/enable"
curl -sS "$BASE/metrics"
```

Expected: health 200; host enable 202; status transitions; unauthorized read/enable 403; missing cookie 401; POST wrong origin 403; third active slot 409. Each participant must link their own Discord identity in browser via `/discord/oauth/start` POST then navigate to authorize_url, callback returns linked. Wait for access_granted and open deep link. Use separate real non-admin accounts to check isolation, not owner/admin. Verify only bot can send in three dashboard channels; text chat and voice work for linked member. Bid/skip/pause/reconnect on website; confirm Discord reflects committed changes and timer, purse, sold/unsold and presence. Verify host-only block/unblock, unlink, wrong-room denial, two simultaneous rooms, no access by unrelated guild user. Finish or cancel a room, verify archive read-only, request third room, verify old channels actually removed and new IDs/history clean before granting new members. Stop/restart companion during active auction; auction continues. Simulate Discord outage in disposable setup (stop worker/network), ensure website works; inspect failures and eventual reconciliation, manually revoke stale access if necessary. Keep raw test results and screenshots (no secrets). No full 6H endurance rerun required until integrated validation gate.

## Monitoring and operational limits

`GET http://127.0.0.1:8895/metrics` local Prometheus text metrics: `arena_discord_cycles_total`, `arena_discord_failures_total`, `arena_discord_provisioned_total`, `arena_discord_reused_total`, `arena_discord_message_writes_total`, `arena_discord_permission_writes_total`, `arena_discord_last_success_unixtime`. Add optional scrape target only after current 6H validation; do not overwrite monitoring/monitor config. On Linux host-network stack use local 8895. Example queries `rate(arena_discord_failures_total[5m])`, `rate(arena_discord_message_writes_total[5m])`, `time()-arena_discord_last_success_unixtime`. Last success zero before successful slot; gate alert on enabled rooms. Service logs omit tokens, request payloads and callback URLs. Single process only. Discord rate limits and service downtime can delay updates and permission changes. Use dedicated guild and manual emergency revocation. Channel permissions alone do not guarantee immediate disconnect from an already-connected Discord voice session; test that explicitly and use operator controls if needed. Database role hardening to permit only core reads and Discord-table writes is recommended for production (separate least-privilege DB user, test it). No new performance claims until tested.

Official references: https://docs.discord.com/developers/resources/guild (channel creation, guild member addition); https://docs.discord.com/developers/resources/channel (modify channel and permissions); https://docs.discord.com/developers/topics/permissions ; https://docs.discord.com/developers/topics/oauth2 ; https://docs.discord.com/developers/topics/rate-limits .
