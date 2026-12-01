#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
umask 077
mkdir -p runtime/positions runtime/logs
if [[ ! -f runtime/grafana-password ]]; then
  python3 - <<'PY'
import secrets,os
fd=os.open('runtime/grafana-password',os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o600)
with os.fdopen(fd,'w') as f:f.write(secrets.token_urlsafe(24)+'\n')
PY
fi
export ARENA_UID=$(id -u) ARENA_GID=$(id -g)
export ARENA_GRAFANA_PASSWORD=$(<runtime/grafana-password)
case "${1:-up}" in
  up) docker compose -p arena6h config --quiet; docker compose -p arena6h up -d; printf 'Grafana: http://127.0.0.1:13000 (admin; password in %s/runtime/grafana-password)\n' "$PWD" ;;
  down) docker compose -p arena6h down ;; # volumes kept
  ps) docker compose -p arena6h ps ;;
  check) docker compose -p arena6h config --quiet; docker compose -p arena6h run --rm --no-deps --entrypoint /bin/promtool prometheus check config /etc/prometheus/prometheus.yml; docker compose -p arena6h run --rm --no-deps alloy validate /etc/alloy/config.alloy; docker compose -p arena6h run --rm --no-deps loki -config.file=/etc/loki/config.yaml -verify-config=true ;;
  *) echo 'Usage: stack.sh up|down|ps|check'; exit 2;;
esac
