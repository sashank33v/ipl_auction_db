#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
[[ $(git branch --show-current) == feature/6i-discord ]]
export DISCORD_ENV_FILE="$HOME/.arena-discord-live.env"
export DISCORD_DATABASE_URL="$(cat "$HOME/.arena-discord-p1.dsn")"
bin=/tmp/arena-discord6i-p7
[[ -x $bin ]]
curl -fsS --max-time 5 http://127.0.0.1:8888/health; echo
curl -fsS --max-time 5 http://127.0.0.1:8895/discord/health; echo
metrics=$(curl -fsS --max-time 5 http://127.0.0.1:8895/metrics)
for expected in 'arena_discord_gateway_ready 1' 'arena_discord_commentary_engine_version 6' 'arena_discord_war_room_version 5' 'arena_discord_communication_version 7'; do
  grep -Fx "$expected" <<< "$metrics"
done
"$bin" --p1-check
"$bin" --p2-check
"$bin" --p3-check
"$bin" --p7-check
printf '%s\n' 'PASS: P7 metadata and desired/applied ACL checks; P1-P6 version and panel regressions checked.' 'Manual acceptance still required: ordinary linked member text/voice, outsider denial, and block/unblock in a disposable room. Do not resume the recovering auction.'
