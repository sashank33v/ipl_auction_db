# Milestone 7 frontend handoff

Backend baseline 6E commit f245908ff86eb559950f236e62efbbeae4b351d6; 6F cleanup requires local regression. Frontend framework/visual design are separate decisions; no frontend code is included. Use [REST](api/REST.md), [WebSocket](websocket/PROTOCOL.md), [architecture](architecture/BACKEND.md) and [database](database/INTEGRITY.md) as actual contracts. Do not implement endpoints from historical README proposals.

| Screen / order | API / state |
|---|---|
| 7.1 app shell + auth | /health, /auth/register, /auth/login, /auth/me, /auth/logout |
| 7.2 lobby | rooms list/create/join, room info, participants, franchise selection |
| 7.3 host preparation | queue preview/order/shuffle, create auction, connect WS, start |
| 7.4 live auction | AUCTION_STATE, bid controls, timer, teams/purses/squads, skip votes, presence |
| 7.5 host controls + recovery | pause/resume/recover, connection loss, stale requests, busy retry |
| 7.6 unsold mini-auctions | open, nominate <=6/team, lock, start, state, all franchises bid |
| 7.7 results | host complete valid idle auction, read frozen results, no live writes |
| 7.8 acceptance | 4–10 participants, reconnect, mobile responsive, error states, real backend end-to-end |

Use one shared authenticated API client, one live socket per room/user, normalized entities by UUID and explicit connection generation. Snapshot is server authority, events drive animations/history but do not override snapshot. Keep bid input decimal strings; server minimum/increment authoritative. Generate request ID once per logical bid, retain for ambiguous retry. No optimistic purse deduction/sale. Countdown based on server clock; handle null current player/transition, PAUSED/RECOVERING. Snapshot updates with unchanged sequence still carry presence; avoid stale socket messages. Do not block host-disconnected auction. Only members view rooms; only host sees host actions, but server still decides. For offline state disable live commands until fresh snapshot. Results are frozen; no editing. Avoid fictitious admin mutation UI. Keep portraits optional and legally permitted, fallback UI; assets/manifest local, do not upload protected imagery or logos without rights.

Acceptance evidence: two+ actual browsers, 4 and 10 member room checks, unique franchise selection, bid/skip conflicts, invalid inputs, timeout/reconnect, session expiry, duplicate request, paused timer, host recovery, mini-auction, completed results and responsive UI. Use disposable DB/server and test credentials. 6E measured bounded service/actor/live stress, not sustained production capacity. Production HTTPS cookies, reverse proxy and sustained load remain deployment work.
