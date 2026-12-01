#!/usr/bin/env bash
# Run once after 6G+6H installation. No existing database writes/drops.
set -euo pipefail
umask 077
repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"
package=${ARENA_STRESS_PACKAGE:-$HOME/Downloads/arena-multiroom}
py=${ARENA_STRESS_PYTHON:-$HOME/.venvs/arena-stress/bin/python}
runner="$package/stress_multiroom.py"
: "${IPL_STRESS_DATABASE_URL:?Export your existing local disposable DSN securely}"
[[ -x "$py" && -f "$runner" && -f "$package/create_test_db.sh" && -f .env ]] || { echo 'Missing existing stress runner, venv, DB bootstrap or root .env'; exit 2; }
if grep -Fq "cwd=self.repo/'backend'" "$runner" || grep -Fq 'PGDATABASE=dsn' "$runner"; then echo 'Use the locally fixed stress runner; do not re-extract the old ZIP'; exit 2; fi
export ARENA_BASE_DSN="$IPL_STRESS_DATABASE_URL"
"$py" - <<'PY'
import os,socket
from urllib.parse import urlsplit
u=urlsplit(os.environ['ARENA_BASE_DSN'])
assert u.scheme in ('postgres','postgresql') and u.hostname in ('localhost','127.0.0.1') and u.path.startswith('/ipl_auction_stress_') and u.path.endswith('_test') and u.query in ('','sslmode=disable'),'Expected local disposable stress database URL'
import requests,websocket
for p in (8891,9464):
    with socket.socket() as s:
        if s.connect_ex(('127.0.0.1',p))==0:raise SystemExit(f'Port {p} occupied: stop only your test process; do not attach to a running server')
PY
mkdir -p "$HOME/arena-stress-results" monitoring/monitor/runtime/logs
batch=$(mktemp -d "$HOME/arena-stress-results/6h-$(date +%Y%m%d-%H%M%S)-XXXXXX")
export ARENA_OBSERVABILITY=1 ARENA_METRICS_PORT=9464
export ARENA_REQUEST_LOG="$repo/monitoring/monitor/runtime/logs/requests.jsonl"
export IPL_STRESS_ALLOW_FIXTURES=1
printf 'Batch directory: %s\n' "$batch"
date +%s > "$batch/start_epoch.txt"
git rev-parse HEAD > "$batch/head.txt"
git diff --no-ext-diff --stat > "$batch/working-tree-stat.txt"
go version > "$batch/go-version.txt"
sha256sum "$runner" > "$batch/runner.sha256"
go build -o "$batch/arena-server" ./backend/cmd/server/
go vet ./...
env -u ARENA_OBSERVABILITY -u ARENA_REQUEST_LOG -u IPL_TEST_DATABASE_URL -u IPL_OUTBOX_TEST_DATABASE_URL -u IPL_6E_TEST_DATABASE_URL -u IPL_6E_LIVE_BASE go test -race ./...
# Bootstrap before starting workloads. This source script creates fresh DBs, never drops data.
sudo -v
labels=(quick heavy extreme endurance); rates=(2 5 10 5); dbs=()
for label in "${labels[@]}"; do
  export STRESS_DB="ipl_auction_stress_$(date +%s%N)_test"
  dbs+=("$STRESS_DB")
  bash "$package/create_test_db.sh" 2>&1 | tee "$batch/$label-setup.log"
done
printf 'test\tdatabase\texit_code\n' > "$batch/run-status.tsv"
failed=0
for i in "${!labels[@]}"; do
  label=${labels[$i]}; export STRESS_DB=${dbs[$i]}
  IPL_STRESS_DATABASE_URL=$("$py" - <<'PY'
import os
from urllib.parse import urlsplit,urlunsplit
u=urlsplit(os.environ['ARENA_BASE_DSN']);print(urlunsplit(u._replace(path='/'+os.environ['STRESS_DB'])))
PY
)
  export IPL_STRESS_DATABASE_URL
  args=(); [[ $label != endurance ]] || args+=(--full)
  # Runner demands output path absent, so use a separate telemetry dir during the run.
  capture="$batch/$label-telemetry"; stop="$batch/$label.stop"
  "$py" scripts/collect_telemetry_6h.py "$capture" "$stop" & collector=$!
  trap 'touch "$stop"; wait "$collector" 2>/dev/null || true' EXIT
  if "$py" "$runner" --repo "$repo" --binary "$batch/arena-server" --port 8891 --read-rate "${rates[$i]}" --output "$batch/$label" "${args[@]}" 2>&1 | tee "$batch/$label.log"; then rc=0; else rc=$?; failed=1; fi
  touch "$stop"; if ! wait "$collector"; then failed=1; fi; trap - EXIT
  mkdir -p "$batch/$label"; cp -a "$capture/." "$batch/$label/"
  printf '%s\t%s\t%s\n' "$label" "$STRESS_DB" "$rc" >> "$batch/run-status.tsv"
done
unset ARENA_BASE_DSN
base=${ARENA_COMPARISON_BASELINE:-$repo/docs/observability/6g-baseline.json}
rc=0
"$py" scripts/compare_performance_6h.py --baseline "$base" --batch "$batch" --require-telemetry || rc=$?
# Historical comparison is informative; primary gate uses the matched 6G-only baseline.
secondary=0
"$py" scripts/compare_performance_6h.py --baseline "$repo/docs/observability/6f-baseline.json" --batch "$batch" --require-telemetry --report-name comparison-vs-6f.md || secondary=$?
if [[ $secondary != 0 && $secondary != 3 ]]; then failed=1; fi
printf '\nReports: %s\n' "$batch"
if [[ ${ARENA_VERIFY_STACK:-1} == 1 ]]; then
  "$py" scripts/verify_stack_6h.py "$batch" || failed=1
else
  echo 'Stack verification explicitly skipped; core telemetry only.'
fi
[[ $failed == 0 ]] || exit 1
exit "$rc"
