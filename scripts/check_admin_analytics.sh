#!/usr/bin/env bash
set -euo pipefail
umask 077

BASE="${ARENA_BASE_URL:-http://localhost:9888}"
[[ "$BASE" == "http://localhost:9888" || "$BASE" == "http://127.0.0.1:9888" ]] || { echo "STOP: use isolated QA port 9888"; exit 1; }
ADMIN="${1:?Provide administrator curl cookie file}"
USER="${2:?Provide normal-user curl cookie file}"

test -f "$ADMIN"
test -f "$USER"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

check() {
    local expected="$1"
    shift
    local code

    code=$(curl -sS --max-time 10 \
        -o "$TMP/body" -w '%{http_code}' "$@")

    if [ "$code" != "$expected" ]; then
        echo "FAIL: expected HTTP $expected, received $code"
        exit 1
    fi

    echo "PASS: HTTP $expected"
}

echo "Unauthenticated access"
check 401 "$BASE/admin/analytics"
check 401 "$BASE/admin/analytics/overview"
check 401 "$BASE/admin/analytics/live"
check 401 -X POST "$BASE/activity/heartbeat"

echo "Normal user cannot access admin resources"
check 403 -b "$USER" "$BASE/admin/analytics"
check 403 -b "$USER" "$BASE/admin/analytics/overview"
check 403 -b "$USER" "$BASE/admin/analytics/live"
check 403 -b "$USER" "$BASE/admin/analytics/app.js"
check 403 -b "$USER" "$BASE/admin/analytics/styles.css"

echo "Authenticated activity tracking"
check 204 -b "$USER" -X POST "$BASE/activity/heartbeat"

echo "Administrator access"
check 200 -b "$ADMIN" "$BASE/admin/analytics"
grep -q 'Arena Admin' "$TMP/body"

check 200 -b "$ADMIN" "$BASE/admin/analytics/app.js"
check 200 -b "$ADMIN" "$BASE/admin/analytics/styles.css"

check 200 -b "$ADMIN" "$BASE/admin/analytics/overview?days=7"
cp "$TMP/body" "$TMP/overview.json"

check 200 -b "$ADMIN" "$BASE/admin/analytics/live"
cp "$TMP/body" "$TMP/live.json"

check 400 -b "$ADMIN" "$BASE/admin/analytics/overview?days=91"

python3 - "$TMP" <<'PY'
import json,sys,pathlib

root=pathlib.Path(sys.argv[1])
overview=json.loads((root/"overview.json").read_text())
live=json.loads((root/"live.json").read_text())

assert overview["timezone"]=="Asia/Kolkata"
data=overview["data"]

assert len(data["daily"])==7
assert len(data["franchises"])==10

cohort=data["cohort"]
assert cohort["registered"] >= cohort["joined"] >= cohort["played"] >= cohort["bid"]
assert live["online_estimate"] >= live["socket_users"]
assert live["socket_connections"] >= live["socket_users"]
assert data["d1_eligible"] >= data["d1_returned"]

print("PASS: Analytics response contracts")
print("PASS: Registration cohort consistency")
print("PASS: Live presence consistency")
PY

echo "FINAL: ADMIN ANALYTICS SMOKE PASSED"
