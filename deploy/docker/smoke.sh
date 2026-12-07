#!/usr/bin/env bash
set -Eeuo pipefail
cd "$(dirname -- "${BASH_SOURCE[0]}")/../.."
base=http://localhost:13000
work=$(mktemp -d); trap 'rm -rf -- "$work"' EXIT
status() { local expect="$1" path="$2"; shift 2; local got; got=$(curl -sS --max-time 15 -o "$work/body" -w '%{http_code}' "$@" "$base$path"); [[ "$got" == "$expect" ]] || { printf 'FAIL %s expected %s got %s\n' "$path" "$expect" "$got"; return 1; }; printf 'PASS %s %s\n' "$path" "$got"; }
status 200 /; status 200 /health; status 200 /ai/health
status 200 /src/config.js; grep -Fq 'API_ORIGIN = window.location.origin' "$work/body"
status 200 /auth/options
status 401 /auth/me
status 404 /internal/discord6i/presence/00000000-0000-0000-0000-000000000000
status 404 /metrics
status 404 /ai/not-allowed
status 404 /discord/not-allowed
status 404 /.env
status 200 /ai/chat -H "Origin: $base" -H 'Content-Type: application/json' --data '{"question":"What are the ARENA auction rules?","cloud_consent":false}'
python3 - "$work/body" <<'PY'
import json,sys
x=json.load(open(sys.argv[1])); assert x['source']=='local' and x['answer']; print('PASS local AI answer')
PY
code=$(curl -sS --max-time 10 -o "$work/body" -w '%{http_code}' "$base/discord/health")
[[ "$code" == 503 || "$code" == 200 ]]; printf 'Discord health %s (503 expected when test profile disabled)\n' "$code"
bash deploy/docker/arena.sh exec -T postgres psql -XAt -v ON_ERROR_STOP=1 -U postgres -d arena_docker -c 'SELECT count(*) FROM public.players WHERE is_active AND is_auction_eligible' | grep -qx 543
printf 'PASS 543 eligible players\n'
printf 'Base smoke complete; browser/WebSocket, Discord test guild, OAuth, SMTP, analytics, cloud AI and production hosting are separate gates.\n'
