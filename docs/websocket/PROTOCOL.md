# WebSocket protocol — backend 6F

Endpoint `ws://localhost:8888/ws/auctions/{auctionID}` (production WSS). Cookie `ipl_session` and membership required; browser Origin must equal `FRONTEND_URL`. Non-browser absent Origin allowed with valid session. Connect after host creates auction, before start if possible. One active connection per room/user: new connection replaces old and old cleanup cannot remove replacement. Presence is server-controlled and session-bound, not a persisted online flag. Never open multiple competing sockets for the same room/user.

## Wire format

Client sends text JSON `{ "type": "COMMAND", "payload": {} }`. Unknown fields rejected by strict decoder; 8 KiB read limit. Commands are not durable events. Server envelope has `type,room_id,auction_id,timestamp,payload` and optional `event_id,sequence`. `AUCTION_STATE` has sequence but no event_id; only committed events have both. No client-specified sequence or identity needed.

| Client type | Payload | Immediate reply |
|---|---|---|
| REQUEST_SNAPSHOT | omit | AUCTION_STATE |
| BID_PLACE | `room_player_id,bid_amount,request_id` | BID_RESULT or BID_REJECTED |
| SKIP_VOTE | `room_player_id,round_number,expected_cancel_used` | SKIP_VOTE_RESULT or ERROR |
| CANCEL_SKIP | `room_player_id,round_number` | SKIP_VOTE_RESULT or ERROR |
| HOST_PAUSE | `{}` | CONTROL_RESULT or ERROR |
| HOST_RESUME | `{}` | CONTROL_RESULT or ERROR |
| HOST_END | `{}` | COMPLETION_RESULT or ERROR |
| HOST_START_UNSOLD_ROUND | `{}` | UNSOLD_RESULT or ERROR |
| UNSOLD_NOMINATE | `room_player_id` | UNSOLD_RESULT or ERROR |
| HOST_LOCK_UNSOLD_NOMINATIONS | `{}` | UNSOLD_RESULT or ERROR |
| HOST_START_UNSOLD_AUCTION | `{}` | UNSOLD_RESULT or ERROR |

Host role verified server-side. Start and crash recovery resume are REST-only; `HOST_START_AUCTION`, `HOST_SKIP`, `HOST_FINISH_UNSOLD_ROUND` are NOT supported. See REST contract for bodies. BID_RESULT payload `request_id,accepted,bid`; BID_REJECTED may contain `request_id,status,message`. CONTROL_RESULT `command,accepted,auction`; UNSOLD_RESULT `command,accepted,round`. SKIP_VOTE_RESULT is `{skip_votes,outcome}`. ERROR payload can contain `command,status,message`; malformed commands may instead close the socket. Direct command result does not advance event cursor.

## Snapshot

`AUCTION_STATE.payload`: `participants,skip_votes,minimum_next_bid,bid_increment,auction,room_status,server_time,sequence,current_room_player,current_player,teams,squads,last_event,unsold_round`. Nullable pointers: skip votes, current player, current room player, last event, unsold round, bid hints. Participant status CONNECTED/DISCONNECTED; registry snapshot can change without durable event. Team purse and squad rows authoritative. There are no separate PURSE_UPDATED/SQUAD_UPDATED events. `auction.current_player_id` refers to room-player ID, not master-player ID.

Skip votes: `room_player_id,round_number,total_members,vote_count,required_votes,remaining_votes,highest_bidder_team_id,highest_bid,members`. Member fields `participant_id,team_id,username,voted,cancel_used,required`. Required votes exclude current highest bidder; highest bidder's skip does not withdraw bid. No bids + unanimous skip => UNSOLD. Leading bid + all required skips => SOLD. A skipped bidder must cancel before a new bid; cancellation available once per player/round. Use latest state rather than client-side speculation.

## Durable events and cursor

Known committed names include `PLAYER_REVEALED` (database `PLAYER_NOMINATED`), `BID_ACCEPTED`, `PLAYER_SOLD`, `PLAYER_UNSOLD`, `AUCTION_PAUSED`, `AUCTION_RESUMED`, `SKIP_VOTE_CAST`, `SKIP_VOTE_CANCELLED`, `UNSOLD_ROUND_OPENED`, `UNSOLD_PLAYER_NOMINATED`, `UNSOLD_NOMINATIONS_LOCKED`, `UNSOLD_AUCTION_STARTED`, `UNSOLD_ROUND_COMPLETED`, `AUCTION_COMPLETED`. Treat event payloads as type-specific; forward-compatible unknown event types should trigger snapshot refresh rather than crash UI. Example accepted bid envelope:

```json
{"type":"BID_ACCEPTED","room_id":"<uuid>","auction_id":"<uuid>","event_id":"<uuid>","sequence":42,"timestamp":"2026-11-30T12:00:00Z","payload":{"auction_id":"<uuid>","room_id":"<uuid>","room_player_id":"<uuid>","team_id":"<uuid>","amount":"2.00","timer_seconds":7,"timer_deadline_at":"2026-11-30T12:00:07Z"}}
```

First snapshot sets cursor. For each durable event, ignore duplicates <= cursor; advance only contiguous events; on gap request full snapshot. Apply a fresh authoritative snapshot even if sequence unchanged (presence/timer metadata can change); ignore snapshots older than applied cursor for the same connection. Use connection generation to discard messages from replaced sockets. After reconnect reset from first snapshot. Replay <=100 contiguous events between snapshots; on gap or larger backlog server sends snapshot instead. Snapshot is a replacement, not an extra event. No guarantee of exactly-once socket delivery. PUBLISHED outbox means notification dispatched, not client ACK.

## Timer and reconnection

Render countdown using server_time and timer_deadline_at with a monotonic local elapsed clock; PAUSED freezes remaining at deadline minus paused_at, RECOVERING disables commands until host REST resume. No local settlement. 15s opening, 7s rolling, 3s transition; show SOLD/UNSOLD only after server outcome. Dynamic increments use server hints, not fixed room metadata. A newly accepted bid may immediately settle if vote threshold changes.

Server pings every 15s, read/pong deadline 40s, writes 5s; normal browser WebSocket responds to protocol ping automatically. Outbox hints plus fallback poll every 500ms; forced refresh ~2s subject to network/DB latency. If disconnected disable live controls, show reconnect status, retry with capped backoff/jitter (frontend recommendation), stop on auth loss or explicit leave. After snapshot, resolve uncertain bid using GET `/auctions/{auctionID}/bids/request/{requestID}` or retry exact bid ID. Host disconnect does not pause the auction. Recovery on process start moves ACTIVE to RECOVERING, preserves bid/player; deliberate PAUSED survives; host resume excludes downtime and supplies fresh appropriate interval. Live REST commands need matching session socket; initial snapshot readiness is the client admission gate. Presence changes may not be instantaneous; a command admitted before disconnect can complete.


## 6G internal delivery architecture

The public WebSocket envelope and commands are unchanged.
Committed state is distributed through a shared room feed.
Slow consumers use bounded replay or an authoritative snapshot.
Clients must continue handling sequence gaps and reconnect snapshots.
