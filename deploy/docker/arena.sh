#!/usr/bin/env bash
set -Eeuo pipefail
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
state="$HOME/.arena-docker-local"
[[ -f "$state/compose.env" ]] || { echo 'Run bash deploy/docker/prepare.sh first.' >&2; exit 1; }
# Fixed project name prevents affecting RecallEngine or the original host services.
exec docker compose --project-name arena-f12-local --env-file "$state/compose.env" -f "$root/deploy/docker/compose.yaml" "$@"
