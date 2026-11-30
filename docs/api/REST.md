# REST contract — backend 6F

Source baseline: `f245908ff86eb559950f236e62efbbeae4b351d6`; actual router and handlers, not the older product proposal. 6F keeps route paths unchanged. Base locally `http://localhost:8888`; no `/api` prefix. JSON success bodies; most failures are plain text from `http.Error` (some auth handlers may return JSON). Check status and content type before decoding. UUIDs are strings. Currency values are decimal strings in crores; do not send JS floating-point values. Timestamps are RFC3339; nullable fields can be null. Array responses may be null depending on repository implementation; normalize safely. Preserve trailing slash on collection endpoints.

## Authentication and errors

`fetch(url, {credentials: 'include'})` for browser calls. Server authenticates `ipl_session` HttpOnly, SameSite=Lax cookie, Secure when production; login issues it, logout clears/revokes it. Do not store token in JS. `FRONTEND_URL` must match actual browser origin. For JSON writes use `Content-Type: application/json`. Auth is not a bearer-token API. Register is 5 requests/minute/IP; login 10/minute/IP. Most authenticated REST calls have 30s timeout; WS excluded. Admin GET routes require current DB permission `is_admin` (not a separate login).

| Status | Client handling |
|---|---|
| 400 | Invalid data; correct request |
| 401 | Session absent/expired; return to login |
| 403 | Permission or origin denied |
| 404 | Missing resource or hidden room; avoid enumeration |
| 409 | Conflict / stale state / disconnected live session; refresh and inspect |
| 429 | Auth rate limit; honor Retry-After |
| 503 | Queue busy or presence unavailable; bounded retry, same bid request ID |
| 500 | Server error; show safe message, refresh state |

## Public and auth

| Method/path | Request | Success |
|---|---|---|
| GET `/health` | — | 200 `{status:"healthy"}` liveness |
| GET/HEAD `/assets/players/{filename}` | allowed lowercase WebP filename | image/webp, 404 if missing |
| POST `/auth/register` | `username,email,password` | 201 `{message,user}` |
| POST `/auth/login` | `email,password` | 200 `{message,user}` + cookie |
| POST `/auth/logout` | empty | 200 message; clears cookie |
| GET `/auth/me` | cookie | 200 user object |

User object: `id,username,email,is_admin`. Register requires a valid email (max 254 bytes), username max 50 Unicode code points, password 8–72 bytes. Login returns the session; registration alone does not create it.

## Lobby (authenticated)

| Method/path | Request / restriction | Success |
|---|---|---|
| POST `/rooms/` | `{name,max_participants}`; 4–10 | 201 `{message,room}` |
| GET `/rooms/` | user's accessible rooms | 200 `{count,rooms}` |
| GET `/rooms/{id}` | member access | 200 `{room}` |
| PUT `/rooms/{id}` | host; waiting; `{name,max_participants}` | 200 `{message,room}` |
| DELETE `/rooms/{id}` | host; waiting restrictions | 200 `{message,room_id}` |
| POST `/rooms/join` | `{room_code}` uppercase 12-hex code; existing member may rejoin | 200 `{message,participant}` |
| GET `/rooms/{id}/participants` | member | 200 `{count,participants}` |
| GET `/participants/{id}` | member | 200 `{participant}` |
| POST `/teams/` | `{room_id,franchise_code}`; own team | 201 `{message,team}` |
| GET `/teams/{id}` | member | 200 `{team}` |
| GET `/rooms/{roomID}/teams` | member | 200 `{count,teams}` |
| GET `/rooms/{roomID}/participants/{participantID}/team` | member | 200 `{team}` |
| POST `/rooms/{roomID}/auction` | host | 201 auction |
| POST `/auctions/{roomID}` | same create alias; prefer room route | 201 auction |
| GET `/rooms/{roomID}/auction` | member | 200 auction |
| POST `/rooms/{roomID}/auction/start` | host; waiting; >=4 members all assigned franchises | 200 auction |

Room creation also accepts fixed rule fields `starting_purse:"120.00",min_squad_size:18,max_squad_size:25,max_overseas_players:8,min_bid_increment:"0.10"` or omits them; other values rejected. `min_bid_increment` is compatibility metadata, not the live tier increment. Franchise codes: CSK, DC, GT, KKR, LSG, MI, PBKS, RR, RCB, SRH. Distinguish room code, room ID, participant ID, user ID, team ID and auction ID. `room.host_user_id` identifies host.

## Player pool and squads

| Method/path | Request / restriction | Success |
|---|---|---|
| GET `/players/` | authenticated | `{count,players}` |
| GET `/players/{id}` | master player ID | `{player}` |
| GET `/admin/players/` | admin | `{count,players}` |
| GET `/admin/players/{id}` | admin | `{player}` |
| POST `/rooms/players` | legacy host-only waiting-room add; `{room_id,player_id}`; not frontend default | 201 `{message,room_id,player_id}` |
| GET `/room-players/{id}` | room player ID | room player |
| GET `/rooms/{roomID}/players` | member | room-player array |
| GET `/rooms/{roomID}/players/status/{status}` | member | room-player array |
| GET `/rooms/{roomID}/players/category/{category}` | member | available RoomPlayerQueueItem array |
| POST `/rooms/{roomID}/players/queue` | host, WAITING; `{}` or category options | `{count,players}` |
| GET `/rooms/{roomID}/squads` | member | squad-row array |
| GET `/teams/{teamID}/squad` | member | squad-row array |
| GET `/squads/{id}` | member | squad row |

All GET/queue successes 200. Master writes absent; migration 000009 protects data. `category_order` is a complete permutation of MARQUEE, CAPPED_BATTER, CAPPED_BOWLER, CAPPED_ALL_ROUNDER, CAPPED_WICKETKEEPER, UNCAPPED_BATTER, UNCAPPED_BOWLER, UNCAPPED_ALL_ROUNDER, UNCAPPED_WICKETKEEPER, ASSOCIATE_ALL_ROUNDER; `shuffle_categories` is optional unique subset. Default `{}` works. Queue preparation and start enforce 543 eligible players; never call legacy manual add in normal UI. Room player `id` is not master `player_id`. `profile_image_url` may be empty or unavailable; use a local permitted fallback in UI.

## Live auction (authenticated member)

All suffixes below append to `/auctions/{auctionID}` except the explicitly marked standalone bid lookup. **Presence required** on every POST in this table; establish socket with matching `ipl_session` first. Host-only controls also verify host. Admission before disconnect may finish. GET requires auth/membership but not a live socket.

| Method/suffix | Request | Success (200) |
|---|---|---|
| GET (no suffix) | — | auction |
| GET `/bids` | — | bid array |
| GET `/bids/request/{requestID}` | — | bid |
| GET `/bids/{id}` (standalone absolute path) | bid ID | bid |
| POST `/bids` | `{room_player_id,bid_amount,request_id}` | bid |
| POST `/skip` | `{room_player_id,round_number,expected_cancel_used}` | `{skip_votes,outcome}` |
| POST `/skip/cancel` | `{room_player_id,round_number}` | `{skip_votes,outcome}` |
| POST `/pause` | host; empty | auction |
| POST `/resume` | host; empty | auction |
| POST `/recover/resume` | host; empty | `{status:"ACTIVE"}` |
| POST `/unsold/open` | host; `{}` or empty | unsold round state |
| POST `/unsold/nominate` | `{room_player_id}` | unsold round state |
| POST `/unsold/lock` | host; `{}` or empty | unsold round state |
| POST `/unsold/start` | host; `{}` or empty | unsold round state |
| GET `/unsold/rounds/{roundNumber}/state` | round >=2 | unsold round state |
| GET `/unsold/rounds/{roundNumber}` | — | nomination array |
| GET `/unsold/rounds/{roundNumber}/teams/{teamID}` | — | nomination array |
| GET `/events/{sequenceNumber}` | positive sequence | event |
| GET `/events?after=0` | after >=0; required; max 100 returned | event array |
| POST `/complete` | host; `{}` or empty | frozen results |
| GET `/results` | completed auction | frozen results |

Bid example: `{"room_player_id":"<room-player-uuid>","bid_amount":"2.00","request_id":"<unique-uuid>"}`. Use `crypto.randomUUID()` once per logical bid; retry same player, team (derived by server), and amount with same ID, even when response was lost. New bid needs new ID. Opening equals base; later bids >= server `minimum_next_bid` (dynamic tier). No client-supplied identity. Skip expected_cancel_used is mandatory for cast; use the member's current state from snapshot. Cancel once per player/round; second skip is irreversible. Never assume host can unilaterally skip a player. See WS contract.

## Response field reference

- Room: `id,room_code,host_user_id,name,status,max_participants,starting_purse,min_squad_size,max_squad_size,max_overseas_players,min_bid_increment`.
- Participant: `id,room_id,user_id,joined_at,connection_status` (live registry overlays status on participant lists and snapshots; do not treat persisted column as live authority).
- Team: `id,room_id,participant_id,franchise_code,franchise_name,remaining_purse,created_at`.
- Player: `id,full_name,country,role,is_overseas,base_price,profile_image_url,is_active`.
- RoomPlayer: `id,room_id,player_id,full_name,profile_image_url,auction_category,auction_sequence` (nullable), `base_price,status,created_at,updated_at`.
- RoomPlayerQueueItem (category GET): `room_player_id,room_id,player_id,full_name,country,role,is_overseas,base_price,auction_category,status,auction_sequence,profile_image_url`; note the ID field differs from RoomPlayer.
- Auction: `id,room_id,status,current_player_id,current_bid,current_bidder_team_id,timer_started_at,timer_deadline_at,current_round_number,round_type,paused_at,last_controlled_by,started_at,completed_at,created_at,updated_at`. Nullable pointers except required identity/status/round/timestamps created/updated.
- Bid: `id,auction_id,room_player_id,team_id,bid_amount,request_id,bid_sequence,created_at`.
- Squad row: `id,room_id,team_id,room_player_id,purchase_price,acquired_at`.
- Event: `id,auction_id,sequence_number,event_type,payload,created_at` (REST event naming differs from WS envelope).
- Nomination: `id,auction_id,room_player_id,team_id,round_number,nominated_at`.
- Unsold state: `auction_id,round_number,phase,opened_at,locked_at,started_at,completed_at,queue,nominations,pool`. Phases NOMINATING → LOCKED → RUNNING → COMPLETED. Queue entries `room_player_id,position,revealed_at,outcome`; pool entries `room_player_id,team_ids`.
- Frozen results: `auction_id,room_id,status,completed_at,starting_purse,total_players,sold_count,unsold_count,teams,unsold_players`. Team results include `team_id,franchise_code,franchise_name,remaining_purse,spent,squad_size,overseas_count,squad`. Player result fields `room_player_id,player_id,full_name,country,role,is_overseas,profile_image_url,base_price` plus `purchase_price` on squad entries. Do not recompute from live master data.
