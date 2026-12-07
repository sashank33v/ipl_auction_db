# ARENA — The Owners' Table | Frontend

Browser client for the private IPL fantasy auction. The approved broadcast design is the visual reference; original player photographs, franchise logos, stadiums and banners are reused. The Go/Chi/PostgreSQL backend remains authoritative. This directory consolidates the F1–F10 frontend work; root backend README and backend docs are independent and must be preserved.

## Run locally

Requirements: existing Arena backend/database configuration, Python 3, Node.js 18+ for tests, and original media installed locally. No npm installation is required for the current static browser client.

Terminal 1 (project root contains `.env`):

```bash
cd ~/Arena
go run ./backend/cmd/server/
```

Terminal 2:

```bash
cd ~/Arena/frontend-arena
python3 -m http.server 3000 --bind 127.0.0.1
```

Open `http://localhost:3000/`. `src/config.js` defaults to API origin `http://localhost:8888`; backend `FRONTEND_URL` must be `http://localhost:3000`. Do not open `index.html` using file://. Do not expose a database DSN, cookie, Discord secret, or private presence endpoint to browser JavaScript. Production requires HTTPS/WSS and a proper static server; Python's development server is not production hosting.

```bash
curl -i http://localhost:8888/health
curl -I http://localhost:8888/assets/players/cameron-green.webp
curl -I http://localhost:3000/assets/teams/mi.webp
cd ~/Arena/frontend-arena
npm run check
npm test
```

## Features and source map

- `index.html`, `styles.css`, `src/app.js`: responsive broadcast home, auth, room lobby, live auction (Standard/Focus/Immersive initial variants), player catalogue, War Room, mini-auctions, results, archive and settings.
- `src/config.js`, `src/api.js`, `src/live.js`: exact REST paths, HttpOnly session cookie via credentialed fetch, restricted player URLs, decimal-string currency, one WebSocket per user/room, server deadline, sequence recovery, request IDs and bid reconciliation. No optimistic settlement or purse deductions.
- `src/featured-roster.js`, `src/companion.js`: saved roster metadata, dynamic ten-player home showcase, optional desktop companion with ARENA presence and activity; manual Discord channel link, no browser access to private bot bridge. Actual voice and chat remain in Discord. Mobile shortcut only.
- `src/war-room.js`: squad, finances, comparison and temporary private XI planning (owned players only, 11 players max, 4 overseas max, wicketkeeper required for valid XI, distinct captain and vice).
- `src/mini-auction.js`: six nominations per franchise per round, shared pool, host lock/start, confirmed queue only after server starts.
- `src/results.js`: completion precheck and immutable server results/archives, no fabricated winner or ratings.
- `src/experience.js`: opt-in Web Audio cues, volume, mute, local preferences, reduced motion. Synthetic audio, not actual stadium/hammer recordings. M toggles mute, not bid.
- `src/catalogue.js`: pre-queue 543-entry scouting preview from saved roster with unambiguous server price matches, authoritative room queue after preparation, immutable results after completion. Grid/table, pagination (24 items), status/role/nationality/category/franchise filters, decimal sorting, profiles. Preview is not a guarantee of current eligibility or queue order. Missing metadata and historical categories remain unavailable. Refresh catalogue to synchronize last-known room statuses; current nomination and confirmed purchases use fresh snapshots where available.
- `tests/`: Node contract tests. Browser fixture tests are not real multiplayer integration. `tools/prepare_portraits.py` optionally produces display-only portrait cutouts; `tools/cleanup_repo.py` performs scoped cleanup.

## Asset provisioning and Git hygiene

Active player assets: `backend/assets/players/*.webp` (or existing configured `PLAYER_ASSET_DIR`). Current local pack contains 474 portraits + one fallback. Keep the same filenames and original identities; do not change DB image paths. The enhanced copies and original backup are local data. Use your `ARENA_Approved_Design_Asset_Pack` archive to provision the directory on a fresh clone; enhancement is optional. Validate existing mapping before use. Never overwrite original media or use a self-referencing symlink. The frontend uses `profile_image_url` from the backend. F10.2 live portraits use full-frame display copies under `frontend-arena/assets/portraits/stage-full-v2/`; the backend original is the fallback. Legacy background-removal cutouts are no longer used for the live hero. Existing `frontend-arena/assets/default-avatar.webp` remains.

Team media: `frontend-arena/assets/{teams,stadiums,banners}/{mi,csk,rcb,kkr,srh,rr,dc,pbks,lsg,gt}.webp`. These are copies derived from `backend/assets/discord6i/{CODE}/{logo,stadium,banner}.png`. Reuse authorized originals; do not change Discord assets, include jerseys in UI, or imply official affiliation. Keep frontend team assets and artwork with frontend source if rights permit; otherwise provision separately. Review asset rights before public deployment.

One consolidated frontend README replaces the F2–F9 phase documents. Run cleanup from repo root:

```bash
python3 frontend-arena/tools/cleanup_repo.py --local-player-assets
python3 frontend-arena/tools/cleanup_repo.py --local-player-assets --apply
git status --short --untracked-files=all
```

The script moves only exact phase README names to a timestamped home backup and appends narrow ignore rules. `--local-player-assets` also ignores the active player directory (fresh clones must provision it separately). Omitting the flag leaves the active set eligible for Git tracking. Existing tracked entries are NOT untracked or reset by ignore rules. Do not blindly use `git add .`, `git clean`, or `git rm -r --cached .`. Inspect staged/untracked changes first. No media files are deleted. Root README, backend README, project docs, `.env`, database and Discord source are unchanged. Retain your asset archive and original photographs outside source control. For rollback restore backup README files and the previous ignore file from the printed home folder (review other local changes before restoring).

## Actual multiplayer acceptance (F10 — local test, not yet certified)

Use an isolated disposable test database/server (never your production/completed rooms). Confirm the backend migration version and test environment separately before creating any test data. Keep existing config safe. Four different browser profiles/accounts, then repeat with ten; tabs sharing one session are not distinct owners.

1. Auth: register/login, refresh session, sign out, unauthorized access, origin and cookie handling. `GET /auth/me`, `GET /rooms/` before login should be 401. After login 200; preserve cookies, never send bearer tokens in place of session.
2. Create room (4 or 10 owners), join code, unique franchises, host-only queue prep and start. Before preparing, open Player Catalogue: saved 543 entries, actual matched base prices, search/grid/table/profile and pagination. After queue prep verify room pool against `GET /rooms/{roomID}/players` and full 543 eligible entries. Ready/presence in waiting lobby may require manual refresh.
3. Live: one WebSocket `/ws/auctions/{auctionID}`; fresh `AUCTION_STATE`. Test first bid equals base, tiered next bid from backend (0.05/0.10/0.25 Cr), 15s opening, 7s rolling, server SOLD/UNSOLD, 3s transition. Simultaneous rival bids, duplicate command IDs, stale confirmations, purse/reserve/squad/overseas restrictions. Verify purse and squads only change after confirmed outcomes.
4. Smart Skip + cancellation, host pause/resume, network disconnect/reconnect and uncertain bid lookup. Recovery with backend restart only in disposable test environment. Verify no commands during stale state and no local settlement. Existing `scripts/check_integrity_6e.sh` can be run if present, with its documented test DSN/config only.
5. War Room: real purchases, filters, comparison, XI validation. Mini-auction: after all main players settle, max six nominations/team, duplicate rejection, lock/start, dedup pool, actual queue. Completion: only host and backend validation, all rounds done, 18–25 players/team, max 8 overseas, purse reconciled, frozen results, archive read-only.
6. Experience: companion toggle without socket restart; Discord manual link and actual bot workflow checked separately. Opt-in audio, reduced motion, no stale sound bursts. Visual review at 320/390/768/1024/1366/1440/1648 CSS pixels. Check actual assets, focus, labels, overflow and usability. Compare approved designs; exact visual fidelity not guaranteed.
7. cURL/Postman: use base `http://localhost:8888`, `Origin: http://localhost:3000` for writes, JSON bodies, and cookie jar. POST `/auth/login` with email/password then GET `/auth/me`, `/rooms/`, `/players/`, `/rooms/{roomID}/players`, `/rooms/{roomID}/squads`, `/auctions/{auctionID}/bids`, and `/auctions/{auctionID}/results` when completed. Live write commands require matching session presence via WebSocket. Do not send a second bid over REST when already submitted through WS. Use backend `docs/api/REST.md` and `docs/websocket/PROTOCOL.md` when present for current contract. Never paste actual credentials or cookie contents into logs/screenshots.

## Limitations

The F10 patch focuses on catalogue and repository hygiene. Node unit tests and isolated browser fixture checks do not certify real Go integration or production readiness. Four/ten-player live tests, exact reference fidelity, full Light/System themes, complete accessibility audit, elaborate ceremonies, real voice indicators and production performance remain open. The approved 38-experience specification is not fully implemented. No backend, `.env`, schema, auction rules or Discord secrets were modified by this patch.

## F10.1 — Waiting-room fixes

The cumulative F10.1 client includes Settings, Archive and Player Catalogue for authenticated room members, regardless of host role. In WAITING, every member may change their own franchise to an available one, or release it and select another. `PUT /rooms/{roomID}/franchise` requires the current expected team ID and franchise code plus the desired code (`""` explicitly releases). Session identity and membership are verified server-side. The room row is locked in the same transaction as selection/start; after start, changes are forbidden. The change retains team ID and purse; release removes only a pristine unstarted team. No database migration. Discord behavior with pre-start team changes has not been integration tested.

The host can click Start when at least four members each hold a different franchise, within capacity. If the queue is not prepared, the client prepares the full queue with the chosen category order, then creates and starts the auction. Non-hosts see waiting status, not host controls. Waiting-room REST refresh runs every 4 seconds while visible, with queue refresh at most every 15 seconds; once started, the existing WebSocket takes over. A player catalogue preview remains available before queue preparation. Footer build identifier: F10.1.

### Local regression

Use disposable rooms/test database, four independent sessions. Build with `go build ./backend/cmd/server/` from project root (or `go build -o /tmp/arena-f10.1-server ./backend/cmd/server/` to avoid a binary in the repository). Run `go test ./backend/internal/services ./backend/internal/handlers ./backend/internal/api` with existing test configuration; `npm run check && npm test` in frontend-arena. Verify occupied team rejects, direct switch preserves team ID and purse, released team is selectable by another owner, stale expected selection is rejected, and start is blocked with an unassigned participant. Start as host without manually preparing queue, confirm others automatically enter, then verify all franchise changes rejected. Repeat with ten owners and concurrent claims / start-versus-release. Verify catalogue/settings on every session. Never paste session cookies or credentials. These are local acceptance steps, not completed backend integration tests.

## F10.2 — Full-frame live player presentation

From the repository root run `python3 frontend-arena/tools/prepare_stage_portraits.py` to copy the **current active** WebP player assets byte-for-byte into the ignored stage display directory. If using a custom `PLAYER_ASSET_DIR`, pass `--source` with that directory. The tool refreshes changed copies and leaves source images and old cutouts untouched. No image resampling, synthetic details, background removal or extra dependencies. If a display copy is missing, the browser falls back to the backend-served original, then the existing default avatar. Re-run the script after changing the active photos. The stage preserves the entire supplied frame with `object-fit: contain`; already-cropped or blurry source images cannot be reconstructed by CSS. Thumbnails are unchanged. A modest stage size increase and compact console alignment improve layout. Build identifier F10.2. No backend/schema changes. Run `npm run check && npm test`; then hard-refresh all four browser profiles when no auction is running. Actual live integration remains a local acceptance test.

## F10.2 — Live player framing and quick custom bidding

After applying F10.2 to F10.1, run `python3 frontend-arena/tools/prepare_stage_portraits.py` from the repository root. The script copies the active enhanced WebP files byte-for-byte into `frontend-arena/assets/portraits/stage-full-v2/`. No original or enhanced images are altered. The live hero no longer prefers the earlier background-erased cutouts. Missing copies fall back to the original backend URL. The stage uses contain framing and no dark mask. Existing source blur or cropping cannot be restored by layout or byte-for-byte copies. Generated portraits should stay ignored by Git; run `git check-ignore frontend-arena/assets/portraits/stage-full-v2/cameron-green.webp` to verify.

Custom bid now opens an inline editor, with synchronized slider (0.01 Cr steps), exact amount and minimum/+0.25/+0.50/+1.00 presets. No review modal below the user's personal confirmation threshold. Above that threshold, the existing explicit confirmation is required and shows remaining time. The timer continues unchanged. The opening bid must equal base price. Drafts are tied to the auction, connection generation, round and current nomination, and are invalidated when the lot changes. The server's minimum and purse bound the controls; server still enforces reserve, squad and overseas rules. Existing bid receipts report server acceptance or rejection. No automatic bid on slider movement, no retry of an uncertain bid. Server timer and backend unchanged.

Validation: `npm run check` and `npm test` (52 tests) passed in the patch build environment. Browser fixture navigation was blocked by environment policy; UI and real multiplayer tests are still required locally. Verify a direct custom raise below your budget (with another team leading), confirmation above budget, a rival raising the minimum while editing, expiry, and a new player while editing. Never apply or reload during an important live auction. The optional browser fixture requires Python Playwright and Chromium; the normal client needs neither.

## F10.3 — Fast bidding, direct recovery and actual Discord room access

Requires F10.2 (including previous F10.1 backend franchise selection). This patch touches only the frontend and its local static serving tool. It uses the existing separate `backend/cmd/discord6i` service; no new database migrations, token exposure or core auction restart.

**Fast bidding:** minimum bid always visible, four one-tap raises based on the authoritative minimum (+0.25/+0.50/+1/+2 Cr), exact text and +/-0.05 Cr controls, synchronized range slider, direct custom submit. Presets display the actual total amount and send that exact displayed amount, not a recalculated higher amount. Above the configured personal budget a confirmation is still required. Opening bid fixed at base price; controls disabled while leading, skipping, expired, stale or pending. Server reserve and squad constraints remain authoritative. A new lot invalidates drafts; higher minimum refreshes a stale valid draft. No slider movement sends a bid. No changes to timers. Recovery shows an explicit host-only resume action.

**Discord:** the old generic `discord.com/channels/@me` fallback is removed. Lobby and live panel fetch `/discord/rooms/{roomID}`. Host may choose Enable Discord (existing two-slot quota); each member can optionally link with Discord OAuth in a separate tab. Once server reports linked and access_granted with a valid private room URL, the Open room Discord link appears. The existing worker reconciles permissions and provisions channels. This is intentional account-linked access, not a shared public invite. No voice presence is inferred. Failure or missing sidecar never gates auction start/bidding/recovery. No browser bot secrets. The sidecar must use the same Arena database (with existing restricted Discord role and migrations 11/12), not an old test database.

Local setup, with the core server left running:

1. Stop only the old Python static frontend process, then from `~/Arena/frontend-arena` run `python3 tools/serve_arena.py` (localhost:3000, forwards only supported `/discord/` routes to 127.0.0.1:8895). If your sidecar uses a different port, pass `--discord-port PORT`. This local server is not a production server.
2. Check `curl -sS http://127.0.0.1:8895/discord/health`. If not running, use your existing configured Discord env file and restricted DSN with `go run ./backend/cmd/discord6i/` from project root. Do not reuse a test database DSN, elevate permissions or paste secrets. For this frontend origin the sidecar needs `DISCORD_PUBLIC_ORIGIN=http://localhost:3000` and `DISCORD_REDIRECT_URI=http://localhost:3000/discord/oauth/callback`, and that exact callback registered in the Discord developer portal. Existing values are not modified by this patch. If you already use a different registered origin, configure the corresponding reverse proxy instead. Sidecar can be restarted independently, if needed. Its health endpoint checks database connectivity, not actual Discord permissions.
3. Check `curl -sS http://localhost:3000/discord/health`. Hard refresh browser profiles only between auctions. As host, enter lobby and enable Discord if disabled. Each distinct ARENA user must link a distinct Discord account; OAuth callback displays JSON status linked, return to ARENA and refresh the Discord status. Open room Discord after access is granted. If provisioning fails, inspect sidecar logs without sharing secrets. Do not use a public invite to bypass private channel authorization.
4. `npm run check && npm test` (55 tests); `python3 tests/discord_proxy_test.py` (fake upstream verifies forwarding, route restriction and static serving while sidecar is unavailable). `python3 tests/browser_fast_deck_test.py` optional local fixture with Playwright and Chromium; browser navigation was blocked by the build environment, so browser fixture and actual bid acceptance remain unverified. Actual four/ten-user Go/Discord regression must be run locally. Test Discord unavailable during a disposable auction by stopping only the sidecar and checking bidding continues. Do not restart the core to test Discord. Full production readiness, verified voice presence, and the outstanding visual/accessibility audit remain open.
