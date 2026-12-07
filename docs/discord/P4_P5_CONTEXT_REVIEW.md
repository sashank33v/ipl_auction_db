# P4 and P5 — review against the built P0–P3 architecture

This is a review and implementation contract, not a claim that P4/P5 are implemented. It uses the current state/projection/renderer, P1 durable event journal, P2 attachment/cache layer, P3 read-only interaction engine, and previously approved War Room prototype. Real auction behavior remains server-authoritative. The prototype's simulated bids/settlement buttons are not production Discord controls. No extra channels; use the existing live-auction, franchises, commentary, auction-chat and auction-voice channels.

## P4 — Premium Live Auction
| Required UI | Existing source | Required implementation/guard |
|---|---|---|
| Current nomination/player hero | State.Current + player metadata and P2 existing photo resolver | Make player name, role, country, category, base and overseas indicator readable at a glance; use default-player.webp if needed. Logo/stadium only; no jersey. |
| Leading team, current bid, next minimum, increment | State.Bid/Leader/Next/Increment, auction.BidLimits | Display precise ₹ crore values; never compute next bid independently or offer bid controls. |
| Countdown/status/round | State.Status, Deadline, Round, RoundType, UnsoldPhase | Native Discord timestamp only for active deadline; pause/recovering/completed display explicit state and no fake countdown. |
| Bid battle tracker | auction_events + current nomination | Current State.Events reads only latest 40. Query full committed BID_ACCEPTED history scoped to current auction AND nomination interval/round; don't mix repeat unsold nominations. Deduplicate by sequence. Show compact recent bid ladder plus total distinct bidders/accepted bids; no inferred intent. |
| Pool and category progress | State.Players/Order/Status/Category, State.UnsoldUpcoming | Use exact queue order and round-specific semantics. Distinguish current, settled and remaining; handle unsold mini-auction without treating main pool AVAILABLE as its queue. |
| Smart Skip | State.Skip + members; P3 private Smart Skip button | Show required/voted/remaining and participant codes, without vote/cancel actions. |
| Public records | squads joined to room_players/players/teams; committed events for chronology | Overall top 10 and category top 5, numeric price ordering, deterministic ties, correct exact auction category (not broad role), acquisition and spending leaderboard. Add category selector in same channel. No extra records channel. |
| Presence | Worker.presence, State.Presence | Show UNKNOWN rather than fabricated disconnects if presence is unavailable; distinct Arena presence from Discord voice/chat. |
| Celebrations and event stream | P1 journal + P2 celebration classifier | Use event sequence and committed outcome; do not repeat historical records on restart, keep append-only delivery independent of coalesced public panel edits. |

Recommended native layout: one concise live hero with current player thumbnail and active deadline, then compact bid/queue/progress fields and read-only controls. Secondary details (record categories, long bid history) private on-demand views. Retain classic embeds/action rows until a deliberate Components V2 migration; do not mix Components V2-only layout with existing embed payloads. Respect Discord limits and existing attachment hashes. P4 gate: test WAITING, reveal/no bid, multi-bid, sold, unsold, skip votes, unsold round, PAUSED/RECOVERING, COMPLETED, 4/10 members and long histories; verify no core mutation and no cross-room disclosure.

## P5 — Franchise War Room
| Required UI | Existing source | Required implementation/guard |
|---|---|---|
| Own-team dominant identity | Team.User from room_participants; P3 linked identity and My franchise control | Resolve the viewer's own franchise server-side. Public overview stays public-to-room; own emphasis in a private view. Use original logo + stadium + colors; custom jerseys explicitly deferred. |
| Purchase cards and compact list | Team.Purchases with Player fields and Price | Reuse existing photos; exact price and role/nationality/overseas, no invented stats. Native Discord text/card pagination instead of impossible CSS grid in classic embeds. |
| Roles/filter/player profile | Player.Role, Country, Category, Base, Status, Image | Map real role enums; use stable room-player ID selection; detail and filter privately, preserve access checks on every click. |
| Purse and squad analytics | Team.Purse, Purchases, Overseas; State.MinSquad/MaxSquad/MaxOverseas | Exact decimal spend from purchases; avoid using hardcoded purse if actual configuration differs. Domestic count = purchases minus overseas; minimum squad remaining, budget and role balance advisory only. |
| Rival views and comparison | State.Teams, P3 selector and compare | Allow other franchises in the same room only; no private data from unrelated rooms. Add sorted investment and squad comparison, purchase timeline using actual acquired_at/event sequence. |
| Manual personal XI | Owned squad; no existing P3 XI storage | Personal planning only; max 11 unique owned players, max 4 overseas, at least 1 wicketkeeper for valid XI; advisory role balance. Never change core squad or auction state. Decide bounded companion-owned state/expiry or explicit session-only planning before implementation. Scope it to user + room + generation, with reauthorization each action. |
| Purchased player history | squads.acquired_at + auction_events | Current purchase order is retained but timestamp not exposed by State; add a dedicated read-only projection field/query when implementing timeline. Compute bid counts only from full relevant event interval, not latest 40. |

P5 gate: no-team, empty team, 18–25-player squad, 8 overseas, 25-player pagination, all role filters, own/rival isolation, expired/stale interaction, max XI and keeper/overseas validation, new-generation cleanup, archived read-only room. Include mobile visual review and both four-/ten-participant rooms. Private XI planning is the only proposed stateful feature and must never use core write credentials.

## Cross-milestone decisions
- P3 provides generation-bound view controls, a private response path and reusable authorization, not P4/P5 premium renderers.
- Existing P1 journal event accounting must stay durable; P4/P5 query authoritative committed tables instead of treating the latest 40-event display as a complete history.
- All ten existing original logo/stadium files stay local. Existing player assets and default image unchanged. Jerseys explicitly skipped until the user's customized assets are supplied. Do not browse/generate new player portraits.
- P6 human-style commentary, P7 chat/voice, P8 cleanup/security, and P9 stress/visual/celebration playback remain separate gates; do not claim visual acceptance based on attachment metadata alone.
