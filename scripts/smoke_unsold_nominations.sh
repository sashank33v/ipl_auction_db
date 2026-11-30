#!/usr/bin/env bash
# TEST ONLY: create an isolated room, then fast-forward only its remaining
# main-pool players using a guarded SQL fixture. Never run on production.
set -euo pipefail
: "${BASE:?set BASE}" "${TEST_DIR:?set TEST_DIR}"
[[ ${ALLOW_TEST_FIXTURE:-} == 1 ]] || { echo 'Set ALLOW_TEST_FIXTURE=1 for a disposable local test environment.' >&2; exit 1; }
DB_NAME=${DB_NAME:-ipl_auction_arena}
BASE=${BASE%/}
[[ $BASE == http://localhost:* || $BASE == http://127.0.0.1:* ]] || { echo 'Local test server required'; exit 1; }
for tool in curl jq sudo; do command -v "$tool" >/dev/null; done
sudo -v
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# Reuse the tested queue setup; it creates a NEW room and leaves it PAUSED.
BASE="$BASE" TEST_DIR="$TEST_DIR" bash scripts/smoke_queue_controls.sh | tee "$work/setup"
room=$(awk '/^5B test room: /{print $4}' "$work/setup")
auction=$(awk '/^5B test auction: /{print $4}' "$work/setup")
[[ $room =~ ^[0-9a-f-]{36}$ && $auction =~ ^[0-9a-f-]{36}$ ]] || exit 1
path="/auctions/$auction/unsold"
request(){
  local who=$1 method=$2 endpoint=$3 expected=$4 actual;shift 4
  actual=$(curl -sS --max-time 15 -X "$method" -b "$TEST_DIR/$who.cookie" -o "$work/body" -w '%{http_code}' "$BASE$endpoint" "$@")
  [[ $actual == "$expected" ]] || { echo "FAIL $who $endpoint expected $expected got $actual"; cat "$work/body"; exit 1; }
  echo "PASS: $who $method $endpoint HTTP $actual"
}
nominate(){ request "$1" POST "$path/nominate" "$3" -H 'Content-Type: application/json' --data-binary "$(jq -nc --arg p "$2" '{room_player_id:$p}')"; }
request host POST "/auctions/$auction/resume" 200
request host POST "$path/open" 409
request agent1 POST "$path/open" 403
request host POST "/auctions/$auction/pause" 200
# Guard both IDs and state; abort the transaction if anything does not match.
# This deliberately skips actual settlement for this fixture only. No fake
# bids, squads, or settlement events are created. All other rooms untouched.
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$DB_NAME" -v room="$room" -v auction="$auction" <<'SQL'
BEGIN;
SELECT id FROM auctions WHERE id=:'auction' AND room_id=:'room' FOR UPDATE;
SELECT 1 / CASE WHEN EXISTS(SELECT 1 FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=:'auction' AND a.room_id=:'room' AND a.status='PAUSED' AND a.round_type='MAIN' AND a.current_bid IS NULL AND a.current_bidder_team_id IS NULL AND r.status='IN_PROGRESS' AND r.name LIKE '5B queue smoke %') AND NOT EXISTS(SELECT 1 FROM bids WHERE auction_id=:'auction') THEN 1 ELSE 0 END AS fixture_guard;
UPDATE room_players SET status='UNSOLD',updated_at=clock_timestamp() WHERE room_id=:'room' AND status IN ('AVAILABLE','IN_AUCTION');
UPDATE auctions SET current_player_id=NULL,current_bid=NULL,current_bidder_team_id=NULL,timer_started_at=NULL,timer_deadline_at=NULL WHERE id=:'auction' AND room_id=:'room';
COMMIT;
SQL
request host POST "/auctions/$auction/resume" 200
request host GET "/rooms/$room/players" 200
mapfile -t players < <(jq -r '.[] | select(.status=="UNSOLD") | .id' "$work/body")
[[ ${#players[@]} == 543 ]]
request agent1 POST "$path/open" 403
request host POST "$path/open" 200
jq -e '.round_number==2 and .phase=="NOMINATING" and (.pool|length)==0' "$work/body" >/dev/null
request host POST "$path/open" 409
nominate agent1 "${players[0]}" 200
nominate agent1 "${players[0]}" 409
nominate agent1 00000000-0000-0000-0000-000000000000 400
nominate agent2 "${players[0]}" 200
for i in 1 2 3 4 5; do nominate agent1 "${players[$i]}" 200; done
nominate agent1 "${players[6]}" 409
# All members see the same nominations and combined pool.
request agent1 GET "$path/rounds/2/state" 200
jq -e '(.nominations|length)==7 and (.pool|length)==6 and ([.pool[]|select((.team_ids|length)==2)]|length)==1' "$work/body" >/dev/null
cp "$work/body" "$work/rr"
request agent2 GET "$path/rounds/2/state" 200
cmp "$work/body" "$work/rr"
echo 'PASS: seven nominations, six unique players, shared candidate retains both teams'
request agent1 POST "$path/lock" 403
request host POST "$path/lock" 200
jq -e '.phase=="LOCKED" and .locked_at!=null and (.nominations|length)==7' "$work/body" >/dev/null
nominate agent2 "${players[6]}" 409
request host POST "$path/lock" 409
request host GET "/auctions/$auction" 200
jq -e '.status=="ACTIVE" and .round_type=="UNSOLD" and .current_round_number==2 and .current_player_id==null and .timer_deadline_at==null' "$work/body" >/dev/null
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -P pager=off -d "$DB_NAME" -v auction="$auction" <<'SQL'
SELECT event_type,count(*) FROM auction_events WHERE auction_id=:'auction' AND event_type IN ('UNSOLD_ROUND_OPENED','UNSOLD_PLAYER_NOMINATED','UNSOLD_NOMINATIONS_LOCKED') GROUP BY event_type ORDER BY event_type;
SELECT 1 / CASE WHEN (SELECT count(*) FROM unsold_nominations WHERE auction_id=:'auction')=7 AND (SELECT count(*) FROM auction_events WHERE auction_id=:'auction' AND event_type IN ('UNSOLD_ROUND_OPENED','UNSOLD_PLAYER_NOMINATED','UNSOLD_NOMINATIONS_LOCKED'))=9 AND (SELECT count(*) FROM outbox_events WHERE auction_id=:'auction' AND event_type IN ('UNSOLD_ROUND_OPENED','UNSOLD_PLAYER_NOMINATED','UNSOLD_NOMINATIONS_LOCKED'))=9 THEN 1 ELSE 0 END AS persistence_guard;
SQL
echo 'UNSOLD NOMINATION SMOKE TEST PASSED (isolated auction left LOCKED)'
echo "5C test room: $room"
echo "5C test auction: $auction"
