# P10 — Release candidate and operational handoff

This is release engineering, not additional auction behavior. P0–P9 code, migration 12, five channels, two slots per host, read-only architecture and external credentials remain unchanged. The release contains the companion binary and build evidence; it does not include the database, player media, `.env`, bot token, DSN, core binary or frontend. Run from the matching clean checkout so local logo/stadium overrides resolve; the core must serve existing player photos. Do not move player symlinks or change guild/DB bindings.

## Candidate gates

1. Commit P8/P9 and P10 changes. Inspect `git status --short` and diff before committing. No credentials or unrelated files.
2. From `~/Arena-6i`, run `bash scripts/build_discord6i_p10.sh`. Requires Linux, Git, Go 1.26-compatible toolchain/dependencies, Python 3, GNU coreutils. Default output `~/arena-discord-releases/<full commit SHA>/`. Tests and `go vet`, project build, repeated companion race tests and benchmarks must pass. Opt-in fixtures disabled. The output is a release candidate only; existing processes remain untouched. Existing candidates are never overwritten. `SHA256SUMS` detects corruption, not malicious replacement/signature authenticity. The build log may contain local paths; review before sharing.
3. Verify candidate: `REL="$HOME/arena-discord-releases/$(git rev-parse HEAD)"; bash scripts/verify_discord6i_p10.sh "$REL"`.
4. Preserve the previous known-good `/tmp/arena-discord6i-p89` executable; record its SHA-256 and source commit. Back up the DB using established operator procedures before a real production rollout (not needed merely to build a candidate). No schema migration required for P10. Do not restore the live database simply to roll back a companion binary.
5. Existing P89 process: stop gracefully with Ctrl+C in its terminal. Do not stop the core or resume the recovering auction. From repo root launch the candidate using the same existing restricted config:

```bash
cd ~/Arena-6i
REL="$HOME/arena-discord-releases/$(git rev-parse HEAD)"
DISCORD_ENV_FILE="$HOME/.arena-discord-live.env" \
DISCORD_DATABASE_URL="$(cat "$HOME/.arena-discord-p1.dsn")" \
"$REL/arena-discord6i"
```

6. In separate terminal, identify PID (`pgrep -af 'arena-discord6i'`; inspect exact candidate path, do not print environment). Run:

```bash
cd ~/Arena-6i
REL="$HOME/arena-discord-releases/$(git rev-parse HEAD)"
bash scripts/check_discord6i_p10.sh "$REL" <COMPANION_PID>
```

Replace the placeholder with the numeric PID. This Linux check confirms candidate process binary/cwd before and after P89 smoke, P1/P2/P3/P7/P8 checks and stable metrics. It does not prove port ownership in a hostile local environment. Do not run a second companion or reuse a guild across fixture DBs. Local smoke assumes core 8888/companion 8895, the existing restricted DSN, and current configured guild. No auction actions are issued. Run `--preflight` separately if deployment guild/config changes; do not change a bound guild on existing DB.

## Rollback

If the candidate does not start, fails integrity/live gates, or causes new reconciliation/event failures, stop only the candidate gracefully, inspect sanitized logs, verify retained P89 binary/checksum and restart it from the matching checkout with the same restricted config. P10 changes scripts/docs only, so P89 runtime assets/schema are unchanged. Re-run `bash scripts/check_discord6i_p89.sh`. Never automatically reset Git, migrate down, delete channels, change DSN/guild or resume the recovering auction. If permission revocation is delayed by outage, manually restrict affected Discord access as operator; existing voice users may need manual disconnect. Do not log or expose tokens, DSNs or OAuth query strings.

## Production sign-off (human evidence required)

Use `P10_ACCEPTANCE.md` as an evidence template; copy outside repo, record exact candidate SHA, timestamps, sanitized evidence, reviewer and environment. Do not mark pending rows PASS based on metadata only. Complete the disposable database fixture and all acceptance cases in `P8_P9_LIFECYCLE_QA.md`. A previous reconciliation failure needs root-cause review even when later cycles stabilize. Production target must use least privilege, HTTPS same-origin routing and private metrics; verify core/companion separately. No end-to-end throughput or Discord SLA is implied by microbenchmarks. P10 is not a frontend integration or public multi-instance deployment.
