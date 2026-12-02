#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
[[ $(git branch --show-current) == feature/6i-discord ]]
export DISCORD_ENV_FILE="${DISCORD_ENV_FILE:-$HOME/.arena-discord-live.env}"
export DISCORD_DATABASE_URL="${DISCORD_DATABASE_URL:-$(cat "$HOME/.arena-discord-p1.dsn")}"
bin=${DISCORD6I_CHECK_BINARY:-/tmp/arena-discord6i-p89}
[[ $bin == /* ]] || { echo "STOP: check binary must be an absolute path"; exit 1; }
[[ -x $bin ]]
curl -fsS --max-time 5 http://127.0.0.1:8888/health; echo
curl -fsS --max-time 5 http://127.0.0.1:8895/discord/health; echo
# Stable observations on different cycles; no reset of cumulative failure history.
python3 - <<'PY'
import time, urllib.request
url='http://127.0.0.1:8895/metrics'
versions={'gateway_ready':1,'commentary_engine_version':6,'war_room_version':5,'communication_version':7,'lifecycle_version':8,'qa_version':9}
required=['cycles_total','failures_total','event_failures_total','event_rate_limits_total','events_pending','last_success_unixtime','cycle_duration_milliseconds','cycle_max_milliseconds','slot_duration_milliseconds','slot_max_milliseconds']
previous=None
end=time.monotonic()+180
while time.monotonic()<end:
    try:
        with urllib.request.urlopen(url,timeout=5) as r:
            m={k.removeprefix('arena_discord_'):int(v) for k,v in (l.split() for l in r.read().decode().splitlines() if l.startswith('arena_discord_'))}
    except (OSError,ValueError) as e:
        previous=None; time.sleep(3); continue
    if any(k not in m for k in required) or any(m.get(k)!=v for k,v in versions.items() if k!='gateway_ready'):
        raise SystemExit('STOP: expected P5-P9 companion metrics missing')
    failures=tuple(m[k] for k in ['failures_total','event_failures_total','event_rate_limits_total'])
    if m.get('gateway_ready')==1 and m['events_pending']==0 and 0<=time.time()-m['last_success_unixtime']<=90:
        if previous and previous[1]==failures and m['cycles_total']>previous[0] and m['last_success_unixtime']>previous[2]:
            for k in required: print(f'arena_discord_{k} {m[k]}')
            print('PASS: two fresh stable observations; no new reconciliation/event failures or rate limits')
            break
        if previous is None or failures!=previous[1] or m['cycles_total']<previous[0]: previous=(m['cycles_total'],failures,m['last_success_unixtime'])
    else: previous=None
    time.sleep(3)
else: raise SystemExit('STOP: companion did not stabilize; inspect logs')
PY
"$bin" --p1-check
"$bin" --p2-check
"$bin" --p3-check
"$bin" --p7-check
"$bin" --p8-check
printf '%s\n' 'PASS: P8 persistent lifecycle and P9 live infrastructure smoke; P1-P7 regression metadata checked.' 'NOT a full acceptance pass: disposable room reuse, ordinary participant ACLs, populated XI/profile, fresh commentary, celebration visuals and full auction load still require testing. Keep recovering auction unchanged.'
