#!/usr/bin/env bash
# Disposable local test only. Reuse 5C's guarded fixture, then real mini-auction timers.
set -euo pipefail
: "${BASE:?set BASE}" "${TEST_DIR:?set TEST_DIR}"
[[ ${ALLOW_TEST_FIXTURE:-} == 1 ]] || { echo 'Local disposable fixture opt-in required' >&2; exit 1; }
BASE=${BASE%/}
[[ $BASE == http://localhost:* || $BASE == http://127.0.0.1:* ]] || exit 1
DB_NAME=${DB_NAME:-ipl_auction_arena}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# Cut 5C fixture before opening the nomination round. Do not alter original script.
sed '/^mapfile -t players /q' scripts/smoke_unsold_nominations.sh > "$work/setup.sh"
cat >> "$work/setup.sh" <<'SETUP'
[[ ${#players[@]} == 543 ]]
printf 'FIXTURE_ROOM=%s\nFIXTURE_AUCTION=%s\nFIXTURE_FIRST=%s\nFIXTURE_SECOND=%s\n' "$room" "$auction" "${players[0]}" "${players[1]}"
SETUP
bash "$work/setup.sh" | tee "$work/setup.log"
room=$(sed -n 's/^FIXTURE_ROOM=//p' "$work/setup.log")
auction=$(sed -n 's/^FIXTURE_AUCTION=//p' "$work/setup.log")
first=$(sed -n 's/^FIXTURE_FIRST=//p' "$work/setup.log")
second=$(sed -n 's/^FIXTURE_SECOND=//p' "$work/setup.log")
for id in "$room" "$auction" "$first" "$second"; do [[ $id =~ ^[0-9a-f-]{36}$ ]]; done
path="/auctions/$auction/unsold"
echo "5D room=$room auction=$auction"
request(){
 local who=$1 method=$2 endpoint=$3 expected=$4 status;shift 4
 status=$(curl -sS --max-time 10 -X "$method" -b "$TEST_DIR/$who.cookie" -o "$work/body" -w '%{http_code}' "$BASE$endpoint" "$@")
 if [[ $status != "$expected" ]];then echo "FAIL $who $method $endpoint: $status expected $expected";cat "$work/body";exit 1;fi
 echo "PASS $who $method $endpoint: $status"
}
nominate(){ request "$1" POST "$path/nominate" "$3" -H 'Content-Type: application/json' --data-binary "$(jq -nc --arg p "$2" '{room_player_id:$p}')"; }
request host POST "$path/open" 200
request host POST "$path/start" 409
nominate agent1 "$first" 200
nominate agent2 "$first" 200
nominate agent1 "$second" 200
request host POST "$path/lock" 200
request agent3 POST "$path/start" 403
request host POST "$path/start" 200
jq -e --arg first "$first" --arg second "$second" '.phase=="RUNNING" and (.queue|length)==2 and .queue[0].room_player_id==$first and .queue[1].room_player_id==$second' "$work/body" >/dev/null
# The first timer is 15s; poll with a bounded timeout, then place a real bid as a non-nominator.
await_player(){
 local target=$1
 for ((i=0;i<60;i++));do
  curl -fsS --max-time 5 -b "$TEST_DIR/host.cookie" "$BASE/auctions/$auction" > "$work/state"
  if jq -e --arg p "$target" '.status=="ACTIVE" and .current_player_id==$p' "$work/state" >/dev/null;then return 0;fi
  sleep 0.5
 done
 echo "FAIL: reveal timeout $target";exit 1
}
await_player "$first"
request host GET "/rooms/$room/players" 200
price=$(jq -er --arg p "$first" '.[]|select(.id==$p)|.base_price' "$work/body")
req=$(python3 -c 'import uuid;print(uuid.uuid4())')
request agent3 POST "/auctions/$auction/bids" 200 -H 'Content-Type: application/json' --data-binary "$(jq -nc --arg p "$first" --arg a "$price" --arg r "$req" '{room_player_id:$p,bid_amount:$a,request_id:$r}')"
# No bid for the second player: let real server timer expire.
await_player "$second"
complete=0
for ((i=0;i<80;i++));do
 curl -fsS --max-time 5 -b "$TEST_DIR/host.cookie" "$BASE$path/rounds/2/state" > "$work/state"
 if jq -e '.phase=="COMPLETED"' "$work/state" >/dev/null;then complete=1;break;fi
 sleep 0.5
done
[[ $complete == 1 ]]
jq -e --arg first "$first" --arg second "$second" '(.queue|length)==2 and .queue[0].room_player_id==$first and .queue[0].outcome=="SOLD" and .queue[1].room_player_id==$second and .queue[1].outcome=="UNSOLD" and .completed_at!=null' "$work/state" >/dev/null
cat "$work/state" | jq '{phase,queue}'
# Verify winner, purchase price, purse and one durable result per queue entry.
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -P pager=off -d "$DB_NAME" -v auction="$auction" -v room="$room" -v first="$first" -v price="$price" <<'SQL'
SELECT 1 / CASE WHEN EXISTS(SELECT 1 FROM squads s JOIN teams t ON t.id=s.team_id JOIN room_participants rp ON rp.id=t.participant_id JOIN users u ON u.id=rp.user_id JOIN rooms r ON r.id=t.room_id WHERE s.room_player_id=:'first' AND s.room_id=:'room' AND u.username='agent3' AND s.purchase_price=:'price'::numeric AND t.remaining_purse=r.starting_purse-s.purchase_price) AND (SELECT count(*) FROM squads WHERE room_id=:'room')=1 AND (SELECT count(*) FROM auction_events WHERE auction_id=:'auction' AND event_type='UNSOLD_ROUND_COMPLETED')=1 AND (SELECT count(*) FROM outbox_events WHERE auction_id=:'auction' AND event_type='UNSOLD_ROUND_COMPLETED')=1 THEN 1 ELSE 0 END AS settlement_guard;
SQL
request host POST "$path/open" 200
jq -e '.round_number==3 and .phase=="NOMINATING"' "$work/body" >/dev/null
nominate agent1 "$first" 400
nominate agent1 "$second" 200
echo '5D MINI-AUCTION SMOKE PASSED (round 3 left NOMINATING)'
echo "5D test room: $room"
echo "5D test auction: $auction"
