# Premium Discord Visual Upgrade

## Scope

Discord companion only. No auction rules, database migration,
website frontend or financial transactions changed.

## Live desk

Existing authoritative fields, records, Smart Skip, category
progress and replay controls are preserved.

My Team Preview opens a private franchise view directly
from the live-auction dashboard.

## Franchise public cards

Compact native embed metrics replace full purchase dumps.
The latest confirmed purchase appears separately.

Franchise logo and latest player portrait are supported.
Large stadium artwork is no longer attached to every card.

Each franchise card has a native squad/purchase button.

## Private War Room

- My Team Preview: dynamic paginated player-card PNG.
- My Purchases: authoritative purchase history.
- Purchased player profiles: individual player photo.
- Role filtering and pagination.
- Playing XI: selected owned players on a cricket pitch.
- Spending analysis: actual confirmed purchases by role.
- Compare Franchises: current room franchise comparison.
- Home Stadium: original artwork on demand.

All graphics are generated from the current room projection.
They are attachments, not embedded HTML applications.

A missing photo produces an explicit placeholder.
Text and controls remain available when graphics fail.

## Security

Existing actor, generation, room, channel and source-message
authorization remains mandatory.

New public team controls bind to their exact persisted team
message keys. Private sessions retain the original source key.

No bid or auction-control mutation is exposed.
Private view expiry remains ten minutes.
Archived rooms cannot use the XI planner.

## Compatibility

Uses golang.org/x/image for bounded WebP decoding,
font rendering and image scaling. No browser or image AI
service is needed on the server.

Existing logo, player photo and stadium assets are reused.
No jerseys are introduced.

## Verification

Run the existing P1/P2/P3/P7/P8 checks with the newly built
companion binary, using the intended disposable QA database.

Manual acceptance:

1. Open live-auction and use My Team Preview.
2. Inspect all compact public franchise cards.
3. Click a team card's View Squad & Purchases.
4. Verify private responses and player-card graphics.
5. Select roles and navigate through all available pages.
6. Inspect purchase prices and individual player profiles.
7. Select owned players in Playing XI and inspect the pitch.
8. Verify oversize, duplicate and unowned XI selections fail.
9. Inspect Spending Analysis and Compare Franchises.
10. Open Home Stadium on demand.
11. Test another linked member, an unlinked member and expiry.
12. Verify commentary, chat and voice remain unchanged.
13. Confirm archived-room permissions remain enforced.

Native Discord embeds have layout restrictions. The PNG
graphics are static; native controls request updated views.

This is a presentation-layer upgrade, not a new auction engine.
