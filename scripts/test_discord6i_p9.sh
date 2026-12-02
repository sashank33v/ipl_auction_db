#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
# No DB fixtures are run by default; no Discord credentials needed.
unset IPL_6I_ALLOW_FIXTURES IPL_6I_TEST_DATABASE_URL
go test -race ./backend/internal/discord6i -count=3 -timeout=5m
go test ./backend/internal/discord6i -run '^$' -bench 'Benchmark(P6Narration|P9ACL10Members)$' -benchmem -benchtime=1s -count=3
printf '%s\n' 'PASS: repeated companion unit/race suite and benchmark collection (not an end-to-end load test).'
