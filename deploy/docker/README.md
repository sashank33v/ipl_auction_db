# F12 Docker foundation (local isolated validation)

Baseline: ARENA main ff9f323. Additive files only. Does not change existing Go/JS, `.env`, original PostgreSQL, existing Docker projects or live Discord. The `gateway`, `core`, `ai` and optional `discord` containers share one network namespace, preserving current hard-coded loopback service boundaries. PostgreSQL is a separate persistent service. Only `127.0.0.1:13000` is published. All services remain separately restartable; if gateway is recreated, recreate the namespace-sharing services as a group. Never scale core or Discord to multiple replicas under the current application contract.

## Start

1. `cd ~/Arena`; inspect the added deploy/docker files.
2. `bash deploy/docker/prepare.sh` (read-only source DB export, source migration 12 and 543 pool checked; files stored privately in ~/.arena-docker-local). Original and enhanced assets are copied as regular files; authorized assets only. No source users, sessions, rooms, Discord records or provider secrets are exported. No analytics rows are copied. Initial restore is pre-data, catalogue, post-data. Fresh fixture roles are distinct. Original DB is never the target.
3. `bash deploy/docker/arena.sh config --quiet` (do not print the expanded Compose config, since it contains private passwords).
4. `bash deploy/docker/arena.sh up -d --build postgres gateway core ai`.
5. `bash deploy/docker/arena.sh ps`; `bash deploy/docker/smoke.sh`.
6. Open http://localhost:13000 (not 127.0.0.1, which does not match the configured browser Origin). Register four new fixture accounts in separate browser profiles, join a room, choose four teams, start an auction and confirm bids, settlement, reload/reconnect, images and AI. Do not reuse production user credentials.

## Optional dedicated Discord test

The `discord-test` profile is deliberately off by default. Create a distinct test application/bot/guild, set exact callback http://localhost:13000/discord/oauth/callback, and edit ~/.arena-docker-local/discord-test.env privately. Never use the live guild/bot with a fresh database. The existing startup VerifyBoundary is still mandatory. Run `bash deploy/docker/arena.sh --profile discord-test run --rm --no-deps discord /usr/local/bin/discord --preflight` and `bash deploy/docker/arena.sh --profile discord-test run --rm --no-deps discord /usr/local/bin/discord --p1-check` before starting `bash deploy/docker/arena.sh --profile discord-test up -d discord`. If a grant is missing, inspect the restricted-role contract; never grant superuser or full core writes. The role grant candidate requires runtime verification. No real Discord test was run during package generation.

## Stop and inspect

`bash deploy/docker/arena.sh ps` and `bash deploy/docker/arena.sh logs --tail=80 core ai postgres gateway` (review logs locally before sharing; do not share secrets). `bash deploy/docker/arena.sh --profile discord-test down` stops only this project and retains its DB volume. Never add `-v`, use `docker system prune`, or stop unrelated containers. A failed initial DB restore may leave a partial volume; report logs before trying again. Do not blindly remove volumes. The exported fixture can be regenerated only intentionally.

## Limitations and production gates

This is the first runnable Docker candidate, not a completed cloud deployment. Docker daemon is unavailable in the packaging environment; Docker build, PostgreSQL restoration and runtime tests have not run there. Go base image follows project Go 1.26.11; availability must be confirmed during build. Analytics is explicitly disabled in this fresh fixture until separate read-only role grants/schema version are validated. Existing Google OAuth, SMTP and cloud AI credentials intentionally not copied, so those integrations need private configuration and tests. External Discord is an opt-in isolated test. All four service binaries are built; existing source functionality is not deleted.

Core AuthRateLimit uses RemoteAddr and deliberately ignores forwarding headers. Behind Nginx all forwarded users currently share the loopback bucket. This is safe but too restrictive for public use; a validated trusted-proxy client-IP design (with no direct core port) is a blocking production task, not silently bypassed. Proxy same-origin cookie and WS handshakes require browser validation. Gateway only forwards documented routes, blocks internal/metrics and strips query strings from access logs. Local APP_ENV=development and loopback HTTP are NOT production settings; configure HTTPS, secure cookies, external OAuth redirects and provider-approved hosting before exposing anything. A managed PostgreSQL deployment needs TLS, least-privilege roles and capacity testing; local Compose postgres uses private Docker networking. Free-host 512 MiB feasibility must be measured and provider runtime/card/domain terms verified before choosing production topology. A single-container adaptation may be necessary. No promise of free always-on production capacity. Do not publish licensed player/team assets without authorization.
