#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
# Normal tests must not discover any live database fixtures.
env -u IPL_TEST_DATABASE_URL -u IPL_OUTBOX_TEST_DATABASE_URL -u IPL_6E_TEST_DATABASE_URL -u IPL_6E_LIVE_BASE -u IPL_6I_TEST_DATABASE_URL go build ./...
env -u IPL_TEST_DATABASE_URL -u IPL_OUTBOX_TEST_DATABASE_URL -u IPL_6E_TEST_DATABASE_URL -u IPL_6E_LIVE_BASE -u IPL_6I_TEST_DATABASE_URL go vet ./...
env -u IPL_TEST_DATABASE_URL -u IPL_OUTBOX_TEST_DATABASE_URL -u IPL_6E_TEST_DATABASE_URL -u IPL_6E_LIVE_BASE -u IPL_6I_TEST_DATABASE_URL go test -race ./... -count=1
go test -race -v ./backend/internal/discord6i -run '^Test6I(Permissions|ResourceRecovery|Render|HTTP429|Config)$' -count=10
if [[ ${1:-} == --db ]]; then
  : "${IPL_6I_TEST_DATABASE_URL:?Set fresh migrated local *_test DSN securely}"
  IPL_6I_ALLOW_FIXTURES=1 go test -race -v ./backend/internal/discord6i -run '^Test6IStoreIntegration$' -count=1 -timeout=1m
fi
printf 'PASS: requested local checks; live Discord acceptance is separate.\n'
